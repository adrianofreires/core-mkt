// Package accesses keeps how the agency enters the accounts of its clients (EM-85): the addresses and the users as they
// are, and the passwords, the notes, and the secret custom fields encrypted, each one on its own.
//
// The policies show these tables to nobody. Every function here first asks the database, as the person, which clients
// they see, and only then reads or writes as the system, with who may see each access in the query itself. A password
// leaves this package only through [Store.Reveal], which writes who saw it in the same transaction. The caller checks
// CanSeeAccesses, or CanKeepAccesses where it says so, and that the server uses the vault.
package accesses

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Kind is the kind of record, whose custom fields are of [custom.SecretKey].
const Kind = "access"

// namespace ties an encrypted value to this table.
const namespace = "core.client_access"

// How the agency enters an account.
const (
	Password   = "password"
	Invitation = "invitation"
)

// The secrets of every access. Those of custom fields have the ID of the field.
const (
	SlotPassword = "password"
	SlotNote     = "note"
)

// What there is of an access. One that waits for the client, or whose password the client took back, opens nothing.
const (
	Kept      = "kept"
	Waiting   = "waiting"
	StateGone = "erased"
)

// Kinds are what an access opens.
var Kinds = []string{"social", "ads", "site", "hosting", "domain", "email", "server", "other"}

// Resource gives the accesses their custom fields, and nothing else: an access has no list, no search, no export, and no
// import. on reports whether the server uses the vault.
func Resource(on func() bool) *modules.Resource {
	return &modules.Resource{
		Module: modules.CoreID, Registers: true, Unlisted: true,
		Allow: func(p *auth.Principal) bool { return on() && p.CanSeeAccesses() },
		Area:  auth.AreaAccesses, On: on,
		Resource: sdk.Resource{
			Kind: Kind, Path: "accesses", Icon: sdk.IconPerson, Read: "core.accesses.read", Write: "core.accesses.write",
			// Only so that no custom field takes the name of one of these.
			Form: func(context.Context, sdk.Tx, sdk.Target) (fields []sdk.Field, err error) {
				for _, name := range []string{"name", "kind", "url", "host", "port", "username", "password", "second_factor", "note"} {
					fields = append(fields, sdk.Field{Name: name, Label: "core.access." + name})
				}

				return fields, nil
			},
		},
	}
}

// Viewer is someone who may be chosen to see an access.
type Viewer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Access is how the agency enters an account. It has no secret.
type Access struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Way  string `json:"way"`
	URL  string `json:"url"`
	Host string `json:"host"`
	// Port is 0 without one.
	Port     int    `json:"port"`
	Username string `json:"username"`
	Holder   string `json:"holder"`
	// SecondFactor says who receives the code.
	SecondFactor string `json:"secondFactor"`
	// OnlySome says that only People and the owners see it.
	OnlySome bool     `json:"onlySome"`
	People   []Viewer `json:"people"`
	// Since is when the password came, or nil.
	Since *time.Time `json:"since"`
	// Kept are the secrets that it has, by their slots.
	Kept []string `json:"kept"`
	// Exposed are the names of those who know the password and may no longer see it.
	Exposed []string `json:"exposed"`

	State string `json:"state"`
	// InPortal says that the client sees that it exists.
	InPortal bool `json:"inPortal"`
	// Ask is what waits for the client, or nil.
	Ask *Ask `json:"ask"`
	// Theirs is what the client did last with it, or nil when it was the agency.
	Theirs *Theirs `json:"theirs"`

	Custom []sdk.CustomValue `json:"custom"`
}

// Store reads and writes accesses inside a transaction of the person.
type Store struct {
	tx   sdk.Tx
	raw  *sql.Tx
	who  modules.Who
	res  *modules.Resource
	keys *vault.KeyRing
}

// In returns the accesses for a transaction of [modules.Registry]. keys may be nil for what only reads the list.
func In(tx sdk.Tx, reg *modules.Registry, keys *vault.KeyRing) *Store {
	raw, who := modules.Core(tx)

	return &Store{tx, raw, who, reg.Core(Kind), keys}
}

func (s *Store) p() *auth.Principal { return s.who.Principal }

// mayReach is the rule about an access a, for a person whose membership is $2 and who is an owner when $3.
const mayReach = `(NOT a.only_some OR $3 OR EXISTS (SELECT 1 FROM core.client_access_people w
	WHERE w.tenant_id = a.tenant_id AND w.access_id = a.id AND w.membership_id = $2::uuid))`

// asked finds the open ask of an access a.
const asked = `SELECT 1 FROM core.client_access_asks q WHERE q.tenant_id = a.tenant_id AND q.access_id = a.id AND q.canceled_at IS NULL`

// there leaves out what nobody asks for any more and the client never sent. It is deleted soon: see [Tidy].
const there = `(a.state <> 'waiting' OR EXISTS (` + asked + `))`

// inSight returns the clients that the person sees, or only this one, and whether the person is an owner.
func (s *Store) inSight(ctx context.Context, client string) (clients []string, owner bool, err error) {
	if client != "" && !sdk.IsID(client) {
		return nil, false, sdk.ErrNotFound
	}
	rows, err := s.raw.QueryContext(ctx, `
		SELECT p.id::text FROM core.parties p
		JOIN core.party_roles r ON r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client'
		WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND ($2 = '' OR p.id::text = $2)`, s.p().TenantID, client)
	clients, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	if err != nil {
		return nil, false, err
	}
	if client != "" && len(clients) == 0 {
		return nil, false, sdk.ErrNotFound
	}
	err = s.asSystem(ctx, func() error {
		return s.raw.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.roles WHERE tenant_id = $1 AND id::text = $2 AND is_system)`,
			s.p().TenantID, s.p().RoleID).Scan(&owner)
	})

	return append([]string{}, clients...), owner, err
}

func (s *Store) asSystem(ctx context.Context, fn func() error) error {
	return rls.AsSystem(ctx, s.raw, fn)
}

// knows are who had the password of now before their eyes: whoever wrote it, saw it, or copied it. A client may know
// their own.
const knows = `
	SELECT DISTINCT a.id AS access_id, l.user_id FROM core.client_accesses a
	JOIN core.client_access_log l ON l.tenant_id = a.tenant_id AND l.access_id = a.id
	WHERE a.tenant_id = $1 AND a.way = 'password' AND l.actor_type = 'agency_member' AND l.created_at >= a.password_since
		AND l.deed IN ('stored', 'password_changed', 'seen', 'copied')`

// lost says, about the person k.user_id and the access a, that they may no longer see it.
const lost = `NOT EXISTS (
	SELECT 1 FROM core.memberships m JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
	WHERE m.tenant_id = a.tenant_id AND m.user_id = k.user_id AND m.status = 'active' AND m.deleted_at IS NULL
		AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.accesses.read')
		AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.parties.read')
		AND (r.is_system OR NOT a.only_some OR EXISTS (SELECT 1 FROM core.client_access_people w
			WHERE w.tenant_id = a.tenant_id AND w.access_id = a.id AND w.membership_id = m.id)))`

// Count is how many accesses of a client the person sees.
func (s *Store) Count(ctx context.Context, client string) (count int, err error) {
	clients, owner, err := s.inSight(ctx, client)
	if err != nil {
		return 0, err
	}
	err = s.asSystem(ctx, func() error {
		return s.raw.QueryRowContext(ctx, `SELECT count(*) FROM core.client_accesses a WHERE a.tenant_id = $1 AND a.party_id = ANY($4::uuid[]) AND `+there+` AND `+mayReach,
			s.p().TenantID, s.p().MembershipID, owner, clients).Scan(&count)
	})

	return count, err
}

// List returns the accesses of a client that the person sees, by name, or only one of them.
func (s *Store) List(ctx context.Context, client, only string) (all []Access, err error) {
	clients, owner, err := s.inSight(ctx, client)
	if err != nil {
		return nil, err
	}
	err = s.asSystem(ctx, func() error {
		rows, err := s.raw.QueryContext(ctx, `
			SELECT a.id::text, a.name, a.kind, a.way, a.url, a.host, COALESCE(a.port, 0), a.username, a.holder, a.second_factor, a.only_some, a.password_since,
				COALESCE((SELECT json_agg(json_build_object('id', w.membership_id, 'name', u.full_name) ORDER BY LOWER(u.full_name), w.membership_id)
					FROM core.client_access_people w JOIN core.memberships m ON m.tenant_id = w.tenant_id AND m.id = w.membership_id
					JOIN core.users u ON u.id = m.user_id
					WHERE w.tenant_id = a.tenant_id AND w.access_id = a.id AND m.status = 'active' AND m.deleted_at IS NULL), '[]')::text,
				COALESCE((SELECT json_agg(x.slot ORDER BY x.slot) FROM core.client_access_secrets x WHERE x.tenant_id = a.tenant_id AND x.access_id = a.id), '[]')::text,
				COALESCE((SELECT json_agg(u.full_name ORDER BY LOWER(u.full_name)) FROM (`+knows+`) k JOIN core.users u ON u.id = k.user_id
					WHERE k.access_id = a.id AND `+lost+`), '[]')::text,
				a.state, a.in_portal, `+askOf+`, `+doneByClient+`
			FROM core.client_accesses a
			WHERE a.tenant_id = $1 AND a.party_id = ANY($4::uuid[]) AND ($5 = '' OR a.id::text = $5) AND `+there+` AND `+mayReach+`
			ORDER BY LOWER(a.name), a.id`, s.p().TenantID, s.p().MembershipID, owner, clients, only)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, a *Access) error {
			var people, kept, exposed, ask, theirs string
			if err := row.Scan(&a.ID, &a.Name, &a.Kind, &a.Way, &a.URL, &a.Host, &a.Port, &a.Username, &a.Holder, &a.SecondFactor, &a.OnlySome, &a.Since,
				&people, &kept, &exposed, &a.State, &a.InPortal, &ask, &theirs); err != nil {
				return err
			}

			return errors.Join(json.Unmarshal([]byte(people), &a.People), json.Unmarshal([]byte(kept), &a.Kept), json.Unmarshal([]byte(exposed), &a.Exposed),
				json.Unmarshal([]byte(ask), &a.Ask), json.Unmarshal([]byte(theirs), &a.Theirs))
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("accesses: list: %w", err)
	}
	for i := range all {
		values, _, err := modules.CustomValues(ctx, s.tx, s.res, all[i].ID)
		if err != nil {
			return nil, err
		}
		all[i].Custom = append([]sdk.CustomValue{}, values...)
		all[i].Custom = slices.DeleteFunc(all[i].Custom, func(value sdk.CustomValue) bool { return value.Cell.Label == "core.fields.no_value" })
		if !s.p().CanKeepAccesses() { // Whoever only sees it can do nothing about who left.
			all[i].Exposed = []string{}
		}
	}

	return append([]Access{}, all...), nil
}

// Find returns an access of a client that the person sees, or sdk.ErrNotFound.
func (s *Store) Find(ctx context.Context, client, id string) (*Access, error) {
	if !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}
	all, err := s.List(ctx, client, id)
	if err == nil && len(all) == 0 {
		err = sdk.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return &all[0], nil
}

// Viewers are who may be chosen to see an access: everyone with the permission. The owners always see it.
func (s *Store) Viewers(ctx context.Context) (all []Viewer, err error) {
	err = s.asSystem(ctx, func() error {
		rows, err := s.raw.QueryContext(ctx, `
			SELECT m.id::text, u.full_name FROM core.memberships m
			JOIN core.users u ON u.id = m.user_id JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
			WHERE m.tenant_id = $1 AND m.status = 'active' AND m.deleted_at IS NULL AND r.actor_scope = 'agency' AND NOT r.is_system
				AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.accesses.read')
				AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.parties.read')
			ORDER BY LOWER(u.full_name), m.id`, s.p().TenantID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, v *Viewer) error { return row.Scan(&v.ID, &v.Name) })

		return err
	})

	return append([]Viewer{}, all...), err
}

// SecretField is an encrypted custom field, for a form. It says whether there is a value, and never which one.
type SecretField struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Help     string `json:"help"`
	Long     bool   `json:"long"`
	Required bool   `json:"required"`
	Width    int    `json:"width"`
}

// SecretFields are those that the person sees.
func (s *Store) SecretFields(ctx context.Context) ([]SecretField, error) {
	fields, err := modules.SecretFields(ctx, s.tx, s.res)
	all := []SecretField{}
	for _, field := range fields {
		all = append(all, SecretField{field.ID, field.Name, field.Help, field.Kind == custom.Long, field.Required, field.Width})
	}

	return all, err
}

// lock finds an access that the person sees and holds it, so that who saw a password and who changed it have an order.
func (s *Store) lock(ctx context.Context, client, id, how string) (*Access, error) {
	if _, err := s.Find(ctx, client, id); err != nil {
		return nil, err
	}
	err := s.asSystem(ctx, func() error {
		var still bool

		return s.raw.QueryRowContext(ctx, `SELECT TRUE FROM core.client_accesses WHERE tenant_id = $1 AND id = $2 `+how, s.p().TenantID, id).Scan(&still)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sdk.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	// Someone may have changed who sees it while this waited.
	return s.Find(ctx, client, id)
}

// Secret is one of [Revealed].
type Secret struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Revealed is what opens an account.
type Revealed struct {
	Password string `json:"password"`
	Note     string `json:"note"`
	// Fields are the secret custom fields that the person sees.
	Fields []Secret `json:"fields"`
	// OpenedInTheHour counts this time too. It never leaves the server.
	OpenedInTheHour int `json:"-"`
}

// How many times a person opens passwords before the vault reacts. Somebody who works with clients opens a few in a
// day, and whoever takes every password of the agency needs many. The record counts, so a restart forgets nothing.
const (
	// DailyReveals is the most in 24 hours. After it, the person waits.
	DailyReveals = 200
	// RevealsWorthAWarning in one hour tell the owners.
	RevealsWorthAWarning = 40
)

// ErrTooManyReveals says that the person reached [DailyReveals].
var ErrTooManyReveals = errors.New("accesses: too many passwords opened in a day")

// opened counts how many times the person saw or copied a password in the last 24 hours, and in the last one.
func (s *Store) opened(ctx context.Context) (day, hour int, err error) {
	err = s.asSystem(ctx, func() error {
		return s.raw.QueryRowContext(ctx, `
			SELECT count(*), count(*) FILTER (WHERE created_at > NOW() - INTERVAL '1 hour') FROM core.client_access_log
			WHERE tenant_id = $1 AND user_id = $2 AND deed IN ('seen', 'copied') AND created_at > NOW() - INTERVAL '24 hours'`,
			s.p().TenantID, s.p().UserID).Scan(&day, &hour)
	})

	return day, hour, err
}

// Reveal returns the password of an access with everything that is secret in it, and records who saw it, or copied only
// the password. Nobody may have the answer before the transaction ends well.
func (s *Store) Reveal(ctx context.Context, client, id string, copied bool) (*Revealed, error) {
	access, err := s.lock(ctx, client, id, "FOR SHARE")
	if err != nil {
		return nil, err
	}
	if access.Way != Password || access.State != Kept {
		return nil, sdk.ErrNotFound
	}
	fields, err := s.SecretFields(ctx)
	if err != nil {
		return nil, err
	}
	deed := Seen
	if copied {
		deed = Copied
	}
	day, hour, err := s.opened(ctx)
	if err != nil {
		return nil, err
	}
	if day >= DailyReveals {
		return nil, ErrTooManyReveals
	}
	if err := s.record(ctx, client, access.ID, access.Name, access.OnlySome, deed); err != nil {
		return nil, err
	}
	shown := &Revealed{Fields: []Secret{}, OpenedInTheHour: hour + 1}
	if shown.Password, err = s.open(ctx, id, SlotPassword); err != nil || copied {
		return shown, err
	}
	if shown.Note, err = s.open(ctx, id, SlotNote); err != nil {
		return nil, err
	}
	for _, field := range fields {
		if !slices.Contains(access.Kept, field.ID) {
			continue
		}
		value, err := s.open(ctx, id, field.ID)
		if err != nil {
			return nil, err
		}
		shown.Fields = append(shown.Fields, Secret{field.Name, value})
	}

	return shown, nil
}

// open returns a secret, or an empty text when there is none.
func (s *Store) open(ctx context.Context, id, slot string) (string, error) {
	var sealed vault.Envelope
	err := s.asSystem(ctx, func() error {
		return s.raw.QueryRowContext(ctx, `
			SELECT kek_id, wrapped_dek, ciphertext FROM core.client_access_secrets WHERE tenant_id = $1 AND access_id = $2 AND slot = $3`,
			s.p().TenantID, id, slot).Scan(&sealed.KEKID, &sealed.WrappedDEK, &sealed.Ciphertext)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	plain, err := s.keys.Open(s.p().TenantID, namespace, secretKey(id, slot), sealed)
	if err != nil {
		return "", fmt.Errorf("accesses: open a secret: %w", err)
	}
	defer clear(plain)

	return string(plain), nil
}

func (s *Store) seal(ctx context.Context, id, slot, value string) error {
	return seal(ctx, s.raw, s.keys, s.p().TenantID, id, slot, value)
}

// seal keeps a secret encrypted, in the place of the one that was there.
func seal(ctx context.Context, tx *sql.Tx, keys *vault.KeyRing, tenant, id, slot, value string) error {
	sealed, err := keys.Seal(tenant, namespace, secretKey(id, slot), []byte(value))
	if err != nil {
		return fmt.Errorf("accesses: encrypt a secret: %w", err)
	}

	return rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.client_access_secrets (tenant_id, access_id, slot, field_id, kek_id, wrapped_dek, ciphertext)
			VALUES ($1, $2, $3::text, CASE WHEN $3::text NOT IN ('password', 'note') THEN $3::text::uuid END, $4, $5, $6)
			ON CONFLICT (tenant_id, access_id, slot) DO UPDATE SET kek_id = EXCLUDED.kek_id, wrapped_dek = EXCLUDED.wrapped_dek, ciphertext = EXCLUDED.ciphertext`,
			tenant, id, slot, sealed.KEKID, sealed.WrappedDEK, sealed.Ciphertext)

		return err
	})
}

// secretKey ties a secret to its access and to its place there: moved to another row, it does not open.
// deploy/core-mkt and deploy/operator/core-mkt know it too.
func secretKey(id, slot string) string { return id + "." + slot }

// Delete erases an access with its secrets. Its record stays. The caller checks CanKeepAccesses.
func (s *Store) Delete(ctx context.Context, client, id string) error {
	access, err := s.lock(ctx, client, id, "FOR UPDATE")
	if err != nil {
		return err
	}
	if err := s.record(ctx, client, id, access.Name, access.OnlySome, Deleted); err != nil {
		return err
	}
	if err := s.asSystem(ctx, func() error {
		_, err := s.raw.ExecContext(ctx, `DELETE FROM core.client_accesses WHERE tenant_id = $1 AND id = $2`, s.p().TenantID, id)

		return err
	}); err != nil {
		return fmt.Errorf("accesses: delete: %w", err)
	}

	return entity.Forget(ctx, s.raw, s.p().TenantID, custom.SecretKey, id)
}
