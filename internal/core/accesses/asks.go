package accesses

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the team does about the accesses in the portal (EM-94): it asks the client for one, or for another
// password, and decides which ones the client sees.

// What an ask is about.
const (
	AskSend   = "send"
	AskChange = "change"
)

const (
	maxAskNote = 500
	// askAgain keeps somebody from sending the same e-mail many times in a row.
	askAgain = time.Hour
	// undoFor is how long a canceled ask may come back.
	undoFor = time.Hour
)

// Ask is what waits for the client.
type Ask struct {
	What string    `json:"what"`
	Note string    `json:"note"`
	At   time.Time `json:"at"`
	// By is the name of who asked, and may be empty.
	By       string   `json:"by"`
	Contacts []string `json:"contacts"`
	// Unready are those of Contacts who still need a second factor before they can send anything.
	Unready []string `json:"unready"`
}

// Theirs is something that a contact of the client did.
type Theirs struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	Deed Deed      `json:"deed"`
}

// askOf is the [Ask] of an access a.
const askOf = `COALESCE((
	SELECT json_build_object('what', q.what, 'note', q.note, 'at', q.asked_at,
		'by', COALESCE((SELECT u.full_name FROM core.memberships m JOIN core.users u ON u.id = m.user_id WHERE m.tenant_id = q.tenant_id AND m.id = q.asked_by), ''),
		'contacts', COALESCE((SELECT json_agg(k.display_name ORDER BY LOWER(k.display_name), k.id) FROM core.parties k
			WHERE k.tenant_id = q.tenant_id AND k.id = ANY(q.contacts) AND k.deleted_at IS NULL), '[]'::json),
		'unready', COALESCE((SELECT json_agg(k.display_name ORDER BY LOWER(k.display_name), k.id) FROM core.parties k
			JOIN core.portal_accesses o ON o.tenant_id = k.tenant_id AND o.contact_id = k.id AND o.party_id = a.party_id
			JOIN core.memberships m ON m.tenant_id = o.tenant_id AND m.id = o.membership_id
			WHERE k.tenant_id = q.tenant_id AND k.id = ANY(q.contacts) AND k.deleted_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = m.tenant_id AND f.user_id = m.user_id)), '[]'::json))
	FROM core.client_access_asks q WHERE q.tenant_id = a.tenant_id AND q.access_id = a.id AND q.canceled_at IS NULL), 'null'::json)::text`

// doneByClient is the last thing that changed what opens an access a, when it was the client: [Theirs].
const doneByClient = `COALESCE((
	SELECT CASE WHEN d.actor_type = 'client_user' THEN json_build_object('name', COALESCE(u.full_name, ''), 'at', d.created_at, 'deed', d.deed) END
	FROM (SELECT * FROM core.client_access_log l WHERE l.tenant_id = a.tenant_id AND l.access_id = a.id
			AND l.deed IN ('stored', 'password_changed', 'invited', 'erased', 'uninvited') ORDER BY l.id DESC LIMIT 1) d
	LEFT JOIN core.users u ON u.id = d.user_id), 'null'::json)::text`

// AskParams is the form of an ask. The first ones are only of an access that does not exist yet.
type AskParams struct {
	Name     string
	Kind     string
	URL      string
	OnlySome bool
	// People are memberships.
	People []string
	// Contacts are who hears of it. Every contact who sees the area may answer.
	Contacts []string
	Note     string
}

// Askable are the contacts of a client who may be asked: those who see the accesses in the portal now.
func (s *Store) Askable(ctx context.Context, client string, door portal.Door) ([]portal.Reader, error) {
	readers, _, err := (&portal.Store{Door: door}).Readers(ctx, s.raw, s.p(), client, auth.AreaAccesses)

	return append([]portal.Reader{}, readers...), err
}

// Contact is someone of the client, for the form of an ask.
type Contact struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Sees says that they see the accesses in the portal, and so may be asked.
	Sees bool `json:"sees"`
}

// Contacts are those of a client, the main one first.
func (s *Store) Contacts(ctx context.Context, client string, door portal.Door) ([]Contact, error) {
	readers, err := s.Askable(ctx, client, door)
	if err != nil {
		return nil, err
	}
	rows, err := s.raw.QueryContext(ctx, `
		SELECT k.id::text, k.display_name FROM core.party_relationships r
		JOIN core.parties k ON k.tenant_id = r.tenant_id AND k.id = r.source_party_id AND k.deleted_at IS NULL
		WHERE r.tenant_id = $1 AND r.target_party_id = $2 AND r.relation_type = 'contact_of' ORDER BY r.is_primary DESC, LOWER(k.display_name), k.id`, s.p().TenantID, client)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *Contact) error {
		if err := row.Scan(&one.ID, &one.Name); err != nil {
			return err
		}
		one.Sees = slices.ContainsFunc(readers, func(reader portal.Reader) bool { return reader.Contact == one.ID })

		return nil
	})

	return append([]Contact{}, all...), err
}

// Ask asks the client for an access, which exists from then on and waits, or for another password of one that exists. It
// returns what is wrong with the form instead, if anything. The caller checks CanKeepAccesses.
func (s *Store) Ask(ctx context.Context, client, id string, params AskParams, door portal.Door) ([]modules.Invalid, error) {
	params.Name, params.URL = strings.TrimSpace(params.Name), clients.CleanWebsite(strings.TrimSpace(params.URL))
	params.Note = strings.TrimSpace(strings.ReplaceAll(params.Note, "\r\n", "\n"))
	readers, err := s.Askable(ctx, client, door)
	if err != nil {
		return nil, err
	}
	params.Contacts = slices.DeleteFunc(slices.Clone(params.Contacts), func(contact string) bool {
		return !slices.ContainsFunc(readers, func(one portal.Reader) bool { return one.Contact == contact })
	})
	people, err := s.audience(ctx, Params{OnlySome: params.OnlySome, People: params.People})
	if err != nil {
		return nil, err
	}
	invalid := problems{}
	invalid.refuse(len(params.Contacts) == 0, "contacts", "core.access.ask_nobody", nil)
	invalid.long("note", params.Note, maxAskNote)
	if id == "" {
		invalid.refuse(params.Name == "", "name", "core.form.required", nil)
		invalid.long("name", params.Name, maxName)
		invalid.refuse(!slices.Contains(Kinds, params.Kind), "kind", "core.form.choose", nil)
		invalid.long("url", params.URL, maxURL)
		invalid.refuse(params.URL != "" && !address(params.URL), "url", "core.access.url_invalid", nil)
		invalid.refuse(params.OnlySome && len(people) == 0, "people", "core.access.nobody", nil)
	}
	if len(invalid) > 0 {
		return invalid, nil
	}

	what := AskSend
	access := &Access{ID: id, Name: params.Name, OnlySome: params.OnlySome}
	if id == "" {
		if _, _, err := s.inSight(ctx, client); err != nil {
			return nil, err
		}
		access.ID = sdk.NewID()
	} else if access, err = s.lock(ctx, client, id, "FOR UPDATE"); err != nil {
		return nil, err
	} else if access.State == Kept {
		if access.Way != Password { // An invitation has nothing to change.
			return nil, sdk.ErrNotFound
		}
		what = AskChange
	}
	if err := s.asSystem(ctx, func() error {
		tenant := s.p().TenantID
		if id == "" {
			if _, err := s.raw.ExecContext(ctx, `
				INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way, url, only_some, state, in_portal, created_by, updated_by)
				VALUES ($1, $2, $3, $4, $5, 'password', $6, $7, 'waiting', TRUE, $8, $8)`,
				access.ID, tenant, client, params.Name, params.Kind, params.URL, params.OnlySome, s.p().UserID); err != nil {
				return err
			}
			if _, err := s.raw.ExecContext(ctx, `
				INSERT INTO core.client_access_people (tenant_id, access_id, membership_id) SELECT $1, $2, UNNEST($3::uuid[])`, tenant, access.ID, people); err != nil {
				return err
			}
		} else if _, err := s.raw.ExecContext(ctx, `UPDATE core.client_accesses SET in_portal = TRUE WHERE tenant_id = $1 AND id = $2`, tenant, id); err != nil {
			return err
		}
		_, err := s.raw.ExecContext(ctx, `
			INSERT INTO core.client_access_asks (tenant_id, access_id, what, contacts, note, asked_by) VALUES ($1, $2, $3, $4::uuid[], $5, $6)
			ON CONFLICT (tenant_id, access_id) DO UPDATE SET what = EXCLUDED.what, contacts = EXCLUDED.contacts, note = EXCLUDED.note,
				asked_by = EXCLUDED.asked_by, asked_at = NOW(), canceled_at = NULL`, tenant, access.ID, what, params.Contacts, params.Note, s.p().MembershipID)

		return err
	}); err != nil {
		return nil, fmt.Errorf("accesses: ask the client: %w", err)
	}

	return nil, s.tell(ctx, client, access, params.Contacts)
}

// tell leaves the notice of an ask, and writes in the record that somebody asked.
func (s *Store) tell(ctx context.Context, client string, access *Access, contacts []string) error {
	if err := s.record(ctx, client, access.ID, access.Name, access.OnlySome, Asked); err != nil {
		return err
	}

	return errors.Join(portal.Tell(ctx, s.raw, s.p().TenantID, portal.Heard{
		Client: client, Kind: portal.Access, Event: portal.EventAsked, Key: custom.SecretKey, Record: access.ID, To: contacts, Area: auth.AreaAccesses,
	}), s.fresh(ctx))
}

// fresh tells the open pages of the team.
func (s *Store) fresh(ctx context.Context) error {
	return live.Tell(ctx, s.raw, s.p().TenantID, modules.CoreID)
}

// Remind sends an open ask once more to the contacts who may still answer it.
func (s *Store) Remind(ctx context.Context, client, id string, door portal.Door) error {
	access, err := s.lock(ctx, client, id, "FOR UPDATE")
	if err != nil {
		return err
	}
	if access.Ask == nil {
		return sdk.ErrNotFound
	}
	if time.Since(access.Ask.At) < askAgain {
		return &sdk.FieldError{Field: "form", Key: "core.access.asked_just_now"}
	}
	readers, err := s.Askable(ctx, client, door)
	if err != nil {
		return err
	}
	may := []string{}
	for _, reader := range readers {
		may = append(may, reader.Contact)
	}
	var contacts []string
	if err := s.asSystem(ctx, func() error {
		rows, err := s.raw.QueryContext(ctx, `
			UPDATE core.client_access_asks SET asked_at = NOW() WHERE tenant_id = $1 AND access_id = $2 AND canceled_at IS NULL
			RETURNING ARRAY_TO_STRING(ARRAY(SELECT c::text FROM UNNEST(contacts) c WHERE c = ANY($3::uuid[])), ' ')`, s.p().TenantID, id, may)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, some *string) error { return row.Scan(some) })
		if len(found) == 1 {
			contacts = strings.Fields(found[0])
		}

		return err
	}); err != nil {
		return err
	}
	if len(contacts) == 0 { // Without anybody, Tell would tell everyone.
		return &sdk.FieldError{Field: "form", Key: "core.access.ask_nobody"}
	}

	return s.tell(ctx, client, access, contacts)
}

// Cancel takes an ask back. An access that only waited goes away with it, a while later.
func (s *Store) Cancel(ctx context.Context, client, id string) error {
	access, err := s.lock(ctx, client, id, "FOR UPDATE")
	if err != nil {
		return err
	}
	if access.Ask == nil {
		return sdk.ErrNotFound
	}

	return s.cancel(ctx, client, access)
}

func (s *Store) cancel(ctx context.Context, client string, access *Access) error {
	if err := s.asSystem(ctx, func() error {
		_, err := s.raw.ExecContext(ctx, `UPDATE core.client_access_asks SET canceled_at = NOW() WHERE tenant_id = $1 AND access_id = $2`, s.p().TenantID, access.ID)

		return err
	}); err != nil {
		return fmt.Errorf("accesses: cancel an ask: %w", err)
	}

	return errors.Join(s.record(ctx, client, access.ID, access.Name, access.OnlySome, AskCanceled), s.fresh(ctx))
}

// Put shows an access to the client, or takes it back with whatever was asked about it.
func (s *Store) Put(ctx context.Context, client, id string, out bool) error {
	access, err := s.lock(ctx, client, id, "FOR UPDATE")
	if err != nil || access.InPortal == out {
		return err
	}
	if !out && access.Ask != nil {
		if err := s.cancel(ctx, client, access); err != nil {
			return err
		}
	}
	deed := PutOut
	if !out {
		deed = TakenBack
	}

	return errors.Join(s.put(ctx, id, out), s.record(ctx, client, id, access.Name, access.OnlySome, deed), s.fresh(ctx))
}

func (s *Store) put(ctx context.Context, id string, out bool) error {
	return s.asSystem(ctx, func() error {
		_, err := s.raw.ExecContext(ctx, `UPDATE core.client_accesses SET in_portal = $3 WHERE tenant_id = $1 AND id = $2`, s.p().TenantID, id, out)

		return err
	})
}

// Undo brings back what [Store.Cancel] or [Store.Put] has just taken from the portal.
func (s *Store) Undo(ctx context.Context, client, id string) error {
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}
	seen, owner, err := s.inSight(ctx, client)
	if err != nil {
		return err
	}
	access := &Access{ID: id}
	var restored int64
	err = s.asSystem(ctx, func() error {
		if err := s.raw.QueryRowContext(ctx, `
			SELECT a.name, a.only_some, a.in_portal FROM core.client_accesses a
			WHERE a.tenant_id = $1 AND a.id = $5 AND a.party_id = ANY($4::uuid[]) AND `+mayReach+` FOR UPDATE`,
			s.p().TenantID, s.p().MembershipID, owner, seen, id).Scan(&access.Name, &access.OnlySome, &access.InPortal); err != nil {
			return err
		}
		changed, err := s.raw.ExecContext(ctx, `
			UPDATE core.client_access_asks SET canceled_at = NULL WHERE tenant_id = $1 AND access_id = $2 AND canceled_at > NOW() - make_interval(secs => $3)`,
			s.p().TenantID, id, undoFor.Seconds())
		if err != nil {
			return err
		}
		restored, err = changed.RowsAffected()

		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return sdk.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !access.InPortal {
		if err := errors.Join(s.put(ctx, id, true), s.record(ctx, client, id, access.Name, access.OnlySome, PutOut)); err != nil {
			return err
		}
	}
	if restored > 0 {
		if err := s.record(ctx, client, id, access.Name, access.OnlySome, Asked); err != nil {
			return err
		}
	}

	return s.fresh(ctx)
}

// Tidy deletes the accesses that waited for a client whom nobody asks any more. tx is of the system.
func Tidy(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT a.party_id::text, a.id::text, a.name, a.only_some FROM core.client_accesses a
		LEFT JOIN core.client_access_asks q ON q.tenant_id = a.tenant_id AND q.access_id = a.id
		WHERE a.tenant_id = $1 AND a.state = 'waiting' AND (q.access_id IS NULL OR q.canceled_at < $2) FOR UPDATE OF a`, tenant, now.Add(-undoFor))
	gone, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *entry) error { return row.Scan(&e.client, &e.id, &e.name, &e.onlySome) })
	if err != nil {
		return err
	}
	for _, e := range gone {
		e.deed, e.actor = Deleted, "agency_member"
		if err := write(ctx, tx, tenant, e); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.client_accesses WHERE tenant_id = $1 AND id = $2`, tenant, e.id); err != nil {
			return err
		}
		if err := entity.Forget(ctx, tx, tenant, custom.SecretKey, e.id); err != nil {
			return err
		}
	}

	return nil
}

// Hears are what the notices of a contact say about some accesses now.
type Hears struct {
	Name string
	// What is AskSend or AskChange, or empty once the client has done it.
	What string
}

// HearsOf returns those that the client still sees, by their IDs. The caller has checked that the contact sees the area. tx is of the system.
func HearsOf(ctx context.Context, tx *sql.Tx, tenant, client string, ids ...string) (map[string]Hears, error) {
	type one struct {
		id string
		Hears
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id::text, a.name, COALESCE(q.what, '') FROM core.client_accesses a
		LEFT JOIN core.client_access_asks q ON q.tenant_id = a.tenant_id AND q.access_id = a.id
		WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.id = ANY($3::uuid[]) AND a.in_portal AND q.canceled_at IS NULL AND (q.what IS NOT NULL OR a.state = 'kept')`,
		tenant, client, ids)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, o *one) error { return row.Scan(&o.id, &o.Name, &o.What) })
	found := map[string]Hears{}
	for _, o := range all {
		found[o.id] = o.Hears
	}

	return found, err
}

// circle are who of the team hears what the client did with an access: who asked, and whoever takes care of the client, of
// those who may see it. Without any of them, the owners do. tx is of the system.
func circle(ctx context.Context, tx *sql.Tx, tenant, id string) ([]string, error) {
	type person struct {
		id    string
		owner bool
		near  bool
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text, r.is_system, EXISTS (SELECT 1 FROM core.client_access_asks q WHERE q.tenant_id = a.tenant_id AND q.access_id = a.id AND q.asked_by = m.id)
			OR EXISTS (SELECT 1 FROM core.party_assignments w WHERE w.tenant_id = a.tenant_id AND w.party_id = a.party_id AND w.membership_id = m.id)
		FROM core.client_accesses a JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.status = 'active' AND m.deleted_at IS NULL
		JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.actor_scope = 'agency'
		WHERE a.tenant_id = $1 AND a.id = $2
			AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.accesses.read')
			AND EXISTS (SELECT 1 FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key = 'core.parties.read')
			AND (r.is_system OR NOT a.only_some OR EXISTS (SELECT 1 FROM core.client_access_people w WHERE w.tenant_id = a.tenant_id AND w.access_id = a.id AND w.membership_id = m.id))`,
		tenant, id)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *person) error { return row.Scan(&p.id, &p.owner, &p.near) })
	near, owners := []string{}, []string{}
	for _, p := range all {
		if p.near {
			near = append(near, p.id)
		}
		if p.owner {
			owners = append(owners, p.id)
		}
	}
	if len(near) == 0 {
		return owners, err
	}

	return near, err
}
