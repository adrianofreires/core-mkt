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
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the accesses in the portal (EM-94), where the client writes passwords and nobody reads one: no function here
// opens a secret, or says whether there is a note.

// What the team hears of the client. package notices has the texts.
const (
	noticeSent    sdk.NoticeKind = "access_sent"
	noticeChanged sdk.NoticeKind = "access_changed"
	noticeErased  sdk.NoticeKind = "access_erased"
)

// Outside is the accesses for a contact, inside a transaction of theirs: see [modules.Registry.AsContact].
type Outside struct {
	tx   *sql.Tx
	reg  *modules.Registry
	who  modules.Who
	keys *vault.KeyRing
	res  *modules.Resource
}

// Out returns sdk.ErrNotFound for whoever does not see the area, and while the server does not use the vault. keys may be nil
// for what only reads.
func Out(tx *sql.Tx, reg *modules.Registry, who modules.Who, keys *vault.KeyRing) (*Outside, error) {
	if !Opens(reg, who.Principal) {
		return nil, sdk.ErrNotFound
	}

	return &Outside{tx, reg, who, keys, reg.Core(Kind)}, nil
}

// Opens reports whether a contact sees the area. A link to approve something never does.
func Opens(reg *modules.Registry, p *auth.Principal) bool {
	return p.ActorType == sdk.ActorClientUser && p.SeesArea(auth.AreaAccesses) && reg.OpensArea(auth.AreaAccesses)
}

// OutAsk is what the agency asked for, as the client reads it.
type OutAsk struct {
	What string    `json:"what"`
	Note string    `json:"note"`
	At   time.Time `json:"at"`
}

// Who sent the last password of an access.
const (
	ByYou     = "you"
	ByContact = "contact"
	ByAgency  = "agency"
)

// OutAccess is an access as its client sees it: enough to know which account it is.
type OutAccess struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
	Way  string `json:"way"`
	// Username is only a part of it.
	Username string `json:"username"`
	// Kept says that the agency has it now.
	Kept  bool       `json:"kept"`
	Since *time.Time `json:"since"`
	// By says who sent it, and Name of whom, when it is another contact.
	By     string            `json:"by"`
	ByName string            `json:"byName"`
	Ask    *OutAsk           `json:"ask"`
	Custom []sdk.CustomValue `json:"custom"`
}

// masked is the start of a user, and the domain of an e-mail.
func masked(user string) string {
	if user == "" {
		return ""
	}
	name, domain, _ := strings.Cut(user, "@")
	letters := []rune(name)
	if domain != "" {
		domain = "@" + domain
	}

	return string(letters[:min(2, len(letters)/2)]) + "•••••" + domain
}

func (o *Outside) p() *auth.Principal { return o.who.Principal }

// List returns what the client sees, by name: what the agency has, and what it asked for.
func (o *Outside) List(ctx context.Context) ([]OutAccess, error) { return o.list(ctx, "") }

func (o *Outside) list(ctx context.Context, only string) (all []OutAccess, err error) {
	err = rls.AsSystem(ctx, o.tx, func() error {
		rows, err := o.tx.QueryContext(ctx, `
			SELECT a.id::text, a.name, a.kind, a.url, a.way, a.username, a.state = 'kept', a.password_since,
				COALESCE(d.actor_type, ''), COALESCE(d.user_id::text, ''), COALESCE(u.full_name, ''), COALESCE(q.what, ''), COALESCE(q.note, ''), q.asked_at
			FROM core.client_accesses a
			LEFT JOIN core.client_access_asks q ON q.tenant_id = a.tenant_id AND q.access_id = a.id AND q.canceled_at IS NULL
			LEFT JOIN LATERAL (SELECT l.actor_type, l.user_id FROM core.client_access_log l WHERE l.tenant_id = a.tenant_id AND l.access_id = a.id
				AND l.deed IN ('stored', 'password_changed', 'invited') ORDER BY l.id DESC LIMIT 1) d ON TRUE
			LEFT JOIN core.users u ON u.id = d.user_id
			WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.in_portal AND (a.state = 'kept' OR q.access_id IS NOT NULL) AND ($3 = '' OR a.id::text = $3)
			ORDER BY LOWER(a.name), a.id`, o.p().TenantID, o.p().PartyID, only)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, a *OutAccess) error {
			var actor, user, name string
			var ask OutAsk
			var at *time.Time
			if err := row.Scan(&a.ID, &a.Name, &a.Kind, &a.URL, &a.Way, &a.Username, &a.Kept, &a.Since, &actor, &user, &name, &ask.What, &ask.Note, &at); err != nil {
				return err
			}
			a.Username = masked(a.Username)
			switch {
			case !a.Kept:
			case actor != string(sdk.ActorClientUser):
				a.By = ByAgency
			case user == o.p().UserID:
				a.By = ByYou
			default:
				a.By, a.ByName = ByContact, name
			}
			if at != nil {
				ask.At, a.Ask = *at, &ask
			}

			return nil
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("accesses: list for the client: %w", err)
	}
	for i := range all {
		if all[i].Custom, err = o.reg.CustomOut(ctx, o.tx, o.who, o.res, all[i].ID); err != nil {
			return nil, err
		}
	}

	return append([]OutAccess{}, all...), nil
}

// Asks are the open ones, for the first page.
func (o *Outside) Asks(ctx context.Context) ([]OutAccess, error) {
	all, err := o.List(ctx)

	return slices.DeleteFunc(all, func(a OutAccess) bool { return a.Ask == nil }), err
}

// OutForm is what the form of the portal has besides the fields that every access has.
type OutForm struct {
	Kinds []string `json:"kinds"`
	// Invite is the account that the client invites, or empty: then every access needs a password.
	Invite string `json:"invite"`
	// Custom are the fields that the agency lets the client fill in, by the ID of each access that waits, and of a new one
	// without any.
	Custom map[string][]sdk.Field `json:"custom"`
	// Secrets are those that the client only writes.
	Secrets []SecretField `json:"secrets"`
}

// Form returns that of all, which [Outside.List] returned.
func (o *Outside) Form(ctx context.Context, all []OutAccess) (*OutForm, error) {
	form := &OutForm{Kinds: Kinds, Custom: map[string][]sdk.Field{}}
	var err error
	if form.Invite, err = o.invite(ctx); err != nil {
		return nil, err
	}
	if form.Secrets, err = o.secretFields(ctx); err != nil {
		return nil, err
	}
	for _, a := range append([]OutAccess{{}}, all...) {
		if a.ID != "" && (a.Ask == nil || a.Ask.What != AskSend) {
			continue
		}
		if form.Custom[a.ID], err = o.reg.FormOut(ctx, o.tx, o.who, o.res, a.ID); err != nil {
			return nil, err
		}
	}

	return form, nil
}

func (o *Outside) invite(ctx context.Context) (account string, err error) {
	err = rls.AsSystem(ctx, o.tx, func() error {
		return o.tx.QueryRowContext(ctx, `SELECT portal_invite FROM core.tenants WHERE id = $1`, o.p().TenantID).Scan(&account)
	})

	return account, err
}

func (o *Outside) secretFields(ctx context.Context) ([]SecretField, error) {
	fields, err := custom.Fields(ctx, o.tx, o.p().TenantID, custom.SecretKey)
	all := []SecretField{}
	for _, field := range custom.SecretOut(fields) {
		all = append(all, SecretField{field.ID, field.Name, field.Help, field.Kind == custom.Long, field.Required, field.Width})
	}

	return all, err
}

// SendParams is what the client fills in. Name, Kind, and URL are only of an access that nobody asked for.
type SendParams struct {
	Name, Kind, URL, Way, Username, SecondFactor string
	Custom                                       sdk.Values
	// Secrets are by their slots.
	Secrets map[string]string
}

// ErrDone says that somebody did it first, or that the agency does not ask any more.
var ErrDone = &sdk.FieldError{Field: "form", Key: "core.portal_accesses.done"}

// writes finds an access that the client sees and holds it.
func (o *Outside) writes(ctx context.Context, id string) (*OutAccess, error) {
	if o.p().IsPreview || !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}
	err := rls.AsSystem(ctx, o.tx, func() error {
		var still bool

		return o.tx.QueryRowContext(ctx, `SELECT TRUE FROM core.client_accesses WHERE tenant_id = $1 AND party_id = $2 AND id = $3 AND in_portal FOR UPDATE`,
			o.p().TenantID, o.p().PartyID, id).Scan(&still)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sdk.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	all, err := o.list(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 { // It is there, and there is nothing to do with it any more.
		return nil, ErrDone
	}

	return &all[0], nil
}

// Send gives the agency an access that it asked for, or another one without an ID: by an invitation, which says that the
// client made it, or with a password. It returns what is wrong with the form instead, if anything.
func (o *Outside) Send(ctx context.Context, id string, params SendParams) (invalid []modules.Invalid, err error) {
	if o.p().IsPreview {
		return nil, sdk.ErrNotFound
	}
	// The agency does not make a field secret, or take it from the portal, while this saves.
	if err := custom.Lock(ctx, o.tx, o.p().TenantID, custom.SecretKey); err != nil {
		return nil, err
	}
	for _, text := range []*string{&params.Name, &params.URL, &params.Username, &params.SecondFactor} {
		*text = strings.TrimSpace(*text)
	}
	params.URL = clients.CleanWebsite(params.URL)
	form, wrong := &OutAccess{}, problems{}
	if id != "" {
		if form, err = o.writes(ctx, id); err != nil {
			return nil, err
		}
		if form.Ask == nil || form.Ask.What != AskSend {
			return nil, ErrDone
		}
		params.Name = form.Name
	} else {
		wrong.refuse(params.Name == "", "name", "core.form.required", nil)
		wrong.long("name", params.Name, maxName)
		wrong.refuse(!slices.Contains(Kinds, params.Kind), "kind", "core.form.choose", nil)
		wrong.long("url", params.URL, maxURL)
		wrong.refuse(params.URL != "" && !address(params.URL), "url", "core.access.url_invalid", nil)
	}
	holder, err := o.invite(ctx)
	if err != nil {
		return nil, err
	}
	fields, err := o.secretFields(ctx)
	if err != nil {
		return nil, err
	}
	var values sdk.Values
	if params.Way == Password {
		holder = ""
		wrong.refuse(params.Username == "", "username", "core.form.required", nil)
		wrong.long("username", params.Username, maxText)
		wrong.long("secondFactor", params.SecondFactor, maxFactor)
		wrong.refuse(params.Secrets[SlotPassword] == "", "secrets.password", "core.form.required", nil)
		wrong.long("secrets.password", params.Secrets[SlotPassword], maxPassword)
		wrong.long("secrets.note", params.Secrets[SlotNote], maxNote)
		for _, field := range fields {
			most := maxText
			if field.Long {
				most = maxNote
			}
			wrong.refuse(field.Required && params.Secrets[field.ID] == "", "secrets."+field.ID, "core.form.required", nil)
			wrong.long("secrets."+field.ID, params.Secrets[field.ID], most)
		}
		inputs, err := o.reg.FormOut(ctx, o.tx, o.who, o.res, id)
		if err != nil {
			return nil, err
		}
		var also []modules.Invalid
		values, also = modules.CheckForm(inputs, params.Custom)
		wrong = append(wrong, also...)
	} else {
		params.Username, params.SecondFactor, params.Secrets = "", "", nil
		wrong.refuse(params.Way != Invitation || holder == "", "way", "core.form.choose", nil)
	}
	if len(wrong) > 0 {
		return wrong, nil
	}

	deed := Stored
	if params.Way == Invitation {
		deed = Invited
	}
	fresh := id == ""
	if fresh {
		id = sdk.NewID()
	}
	if err := rls.AsSystem(ctx, o.tx, func() error {
		if fresh {
			if _, err := o.tx.ExecContext(ctx, `
				INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way, url, state, in_portal, created_by) VALUES ($1, $2, $3, $4, $5, 'password', $6, 'waiting', TRUE, $7)`,
				id, o.p().TenantID, o.p().PartyID, params.Name, params.Kind, params.URL, o.p().UserID); err != nil {
				return err
			}
		}
		// What another password opened does not stay behind this one.
		if _, err := o.tx.ExecContext(ctx, `DELETE FROM core.client_access_secrets WHERE tenant_id = $1 AND access_id = $2`, o.p().TenantID, id); err != nil {
			return err
		}
		_, err := o.tx.ExecContext(ctx, `
			UPDATE core.client_accesses SET state = 'kept', way = $3::text, username = $4, second_factor = $5, holder = $6, updated_at = NOW(), updated_by = $7,
				password_since = CASE WHEN $3::text = 'password' THEN CLOCK_TIMESTAMP() END
			WHERE tenant_id = $1 AND id = $2`, o.p().TenantID, id, params.Way, params.Username, params.SecondFactor, holder, o.p().UserID)

		return err
	}); err != nil {
		return nil, fmt.Errorf("accesses: send from the portal: %w", err)
	}
	slots := []string{SlotPassword, SlotNote}
	for _, field := range fields {
		slots = append(slots, field.ID)
	}
	for _, slot := range slots { // What is not one of these came from nowhere.
		if value := params.Secrets[slot]; value != "" {
			if err := seal(ctx, o.tx, o.keys, o.p().TenantID, id, slot, value); err != nil {
				return nil, err
			}
		}
	}
	if values != nil {
		if err := o.reg.SaveOut(ctx, o.tx, o.who, o.res, id, values); err != nil {
			return nil, err
		}
	}

	return nil, o.done(ctx, id, deed, noticeSent)
}

// Change keeps another password of an access that the agency has, and returns its name. The one before is gone.
func (o *Outside) Change(ctx context.Context, id, password string) (name string, invalid []modules.Invalid, err error) {
	access, err := o.kept(ctx, id, Password)
	if err != nil {
		return "", nil, err
	}
	wrong := problems{}
	wrong.refuse(password == "", "secrets.password", "core.form.required", nil)
	wrong.long("secrets.password", password, maxPassword)
	if len(wrong) > 0 {
		return "", wrong, nil
	}
	if err := rls.AsSystem(ctx, o.tx, func() error {
		_, err := o.tx.ExecContext(ctx, `
			UPDATE core.client_accesses SET password_since = CLOCK_TIMESTAMP(), updated_at = NOW(), updated_by = $3 WHERE tenant_id = $1 AND id = $2`, o.p().TenantID, id, o.p().UserID)

		return err
	}); err != nil {
		return "", nil, fmt.Errorf("accesses: change from the portal: %w", err)
	}
	if err := seal(ctx, o.tx, o.keys, o.p().TenantID, id, SlotPassword, password); err != nil {
		return "", nil, err
	}

	return access.Name, nil, o.done(ctx, id, PasswordChanged, noticeChanged)
}

// Erase takes the password of an access back, with everything else that is secret in it, and returns its name.
func (o *Outside) Erase(ctx context.Context, id string) (string, error) {
	return o.takeBack(ctx, id, Password, Erased)
}

// Uninvite says that the client took the agency out of an account.
func (o *Outside) Uninvite(ctx context.Context, id string) (string, error) {
	return o.takeBack(ctx, id, Invitation, Uninvited)
}

func (o *Outside) takeBack(ctx context.Context, id, way string, deed Deed) (string, error) {
	access, err := o.kept(ctx, id, way)
	if err != nil {
		return "", err
	}
	if err := rls.AsSystem(ctx, o.tx, func() error {
		if _, err := o.tx.ExecContext(ctx, `DELETE FROM core.client_access_secrets WHERE tenant_id = $1 AND access_id = $2`, o.p().TenantID, id); err != nil {
			return err
		}
		_, err := o.tx.ExecContext(ctx, `
			UPDATE core.client_accesses SET state = 'erased', password_since = NULL, updated_at = NOW(), updated_by = $3 WHERE tenant_id = $1 AND id = $2`,
			o.p().TenantID, id, o.p().UserID)

		return err
	}); err != nil {
		return "", fmt.Errorf("accesses: take back from the portal: %w", err)
	}

	return access.Name, o.done(ctx, id, deed, noticeErased)
}

func (o *Outside) kept(ctx context.Context, id, way string) (*OutAccess, error) {
	access, err := o.writes(ctx, id)
	if err != nil {
		return nil, err
	}
	if !access.Kept || access.Way != way {
		return nil, ErrDone
	}

	return access, nil
}

// done writes in the record what the client did, tells the team, and closes the ask.
func (o *Outside) done(ctx context.Context, id string, deed Deed, notice sdk.NoticeKind) error {
	p := o.p()

	return rls.AsSystem(ctx, o.tx, func() error {
		e := entry{client: p.PartyID, id: id, deed: deed, actor: string(sdk.ActorClientUser), user: p.UserID, ip: o.who.IP}
		if err := o.tx.QueryRowContext(ctx, `SELECT name, only_some FROM core.client_accesses WHERE tenant_id = $1 AND id = $2`, p.TenantID, id).Scan(&e.name, &e.onlySome); err != nil {
			return err
		}
		if err := write(ctx, o.tx, p.TenantID, e); err != nil {
			return err
		}
		to, err := circle(ctx, o.tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if _, err := o.tx.ExecContext(ctx, `DELETE FROM core.client_access_asks WHERE tenant_id = $1 AND access_id = $2`, p.TenantID, id); err != nil {
			return err
		}

		return modules.Leave(ctx, o.tx, p.TenantID, modules.CoreID, modules.Told{Actor: p.MembershipID, Events: []modules.Event{
			{Module: modules.CoreID, Event: sdk.Event{Notice: notice, Kind: clientKind, ID: p.PartyID, To: to}},
		}})
	})
}

// clientKind is the kind of record that the notices are about. They never name the access.
const clientKind = "client"
