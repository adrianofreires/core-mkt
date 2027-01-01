package corrections

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what a contact does. Everyone who sees the area sees the request of the others, because there is one at a time.

// Outside is the data of a company for one of its contacts, inside a transaction of [modules.Registry.AsContact].
type Outside struct{ *sheet }

// Out returns sdk.ErrNotFound for whoever does not see the area. A link to approve something never does.
func Out(ctx context.Context, tx *sql.Tx, reg *modules.Registry, who modules.Who) (*Outside, error) {
	p := who.Principal
	if p.ActorType != sdk.ActorClientUser || !p.SeesArea(auth.AreaCompany) {
		return nil, sdk.ErrNotFound
	}
	s, err := open(ctx, tx, reg, who, p.PartyID)
	if err != nil {
		return nil, err
	}

	return &Outside{s}, nil
}

// Page is what the portal shows.
type Page struct {
	Fields []Field `json:"fields"`
	Form   *Form   `json:"form"`
	// Seen goes back with a confirmation, so that nobody confirms what they did not read.
	Seen    string   `json:"seen"`
	Asked   *Asked   `json:"asked"`
	Answer  *Answer  `json:"answer"`
	Checked *Checked `json:"checked"`
}

// Form is how the fields start in the form.
type Form struct {
	Values map[string]string `json:"values"`
	Custom []sdk.Field       `json:"custom"`
	Pack   *Pack             `json:"pack"`
}

// Pack is what the form needs of the country of the client.
type Pack struct {
	Code       string              `json:"code"`
	Documents  []sdk.LegalDocument `json:"documents"`
	PostalCode *sdk.Format         `json:"postalCode"`
	Regions    []string            `json:"regions"`
}

// Asked is a request that waits for the agency.
type Asked struct {
	ID    string    `json:"id"`
	By    string    `json:"by"`
	Yours bool      `json:"yours"`
	At    time.Time `json:"at"`
	Note  string    `json:"note"`
	Count int       `json:"count"`
}

// Answer is what the agency did with a request. The names are those of the fields that the page has.
type Answer struct {
	At   time.Time `json:"at"`
	Took []string  `json:"took"`
	Kept []Kept    `json:"kept"`
}

// Page reads everything.
func (o *Outside) Page(ctx context.Context) (*Page, error) {
	page := &Page{Seen: o.fingerprint()}
	one, err := o.request(ctx, false)
	if err != nil {
		return nil, err
	}
	if page.Checked, err = o.checked(ctx); err != nil {
		return nil, err
	}
	w := wants{}
	switch {
	case one == nil:
	case one.answered == nil:
		w = one.wants
		page.Asked = &Asked{one.id, one.by, one.contact == o.who.Principal.ContactID, one.at, one.note, len(o.asked(w))}
	case page.Checked == nil || page.Checked.At.Before(*one.answered):
		page.Answer = &Answer{*one.answered, one.took, one.kept}
	}
	if page.Fields, err = o.fields(ctx, w); err != nil {
		return nil, err
	}
	page.Form, err = o.form(ctx)

	return page, err
}

func (o *Outside) form(ctx context.Context) (form *Form, err error) {
	form = &Form{Values: map[string]string{}}
	for _, t := range textsOf(&o.client.Params) {
		form.Values[t.name] = *t.of(&o.client.Params)
	}
	if pack := o.reg.PackFor(o.who.Principal, o.client.Country); pack != nil {
		documents := slices.DeleteFunc(slices.Clone(pack.Documents), func(one sdk.LegalDocument) bool { return string(one.Of) != string(o.client.Kind) })
		form.Pack = &Pack{pack.Code, documents, pack.PostalCode, pack.Regions}
	}
	form.Custom, err = o.reg.FormOut(ctx, o.tx, o.who, o.res, o.client.ID)

	return form, err
}

// Params is what a contact sends: only the fields that they changed.
type Params struct {
	Text   map[string]string
	Custom sdk.Values
	Note   string
}

// ErrDone says that there is another request, or none any more.
var ErrDone = &sdk.FieldError{Field: "form", Key: "core.company.done"}

// Ask leaves a request for the agency, and changes nothing else. It returns what is wrong with the form instead, if anything.
func (o *Outside) Ask(ctx context.Context, params Params) ([]modules.Invalid, error) {
	p, now := o.who.Principal, o.client.Params
	if p.IsPreview {
		return nil, sdk.ErrNotFound
	}
	wrong, sent, next := problems{}, wants{Text: map[string]string{}}, now
	for _, t := range textsOf(&now) {
		value, has := params.Text[t.name]
		if !has {
			continue
		}
		value = strings.TrimSpace(value)
		if t.name == "website" {
			value = clients.CleanWebsite(value)
		}
		if t.name == "document" && clients.DocumentKey(value) == "" {
			value = ""
		}
		wrong.refuse(utf8.RuneCountInString(value) > t.max, t.name, "core.form.too_long", map[string]any{"max": t.max})
		*t.of(&next) = value
	}
	wrong.refuse(next.Name == "", "name", "core.form.required", nil)
	wrong.refuse(next.Website != now.Website && next.Website != "" && !clients.IsWebsite(next.Website), "website", "core.form.link", nil)
	if next.Email != "" && next.Email != now.Email {
		at, err := mail.ParseAddress(next.Email)
		wrong.refuse(err != nil || at.Address != next.Email, "email", "core.form.email", nil)
	}
	also, err := o.check(ctx, &next)
	if err != nil {
		return nil, err
	}
	for _, one := range also {
		wrong.refuse(true, one.Field, one.Key, one.Values)
	}
	for _, t := range textsOf(&now) {
		if value := *t.of(&next); value != *t.of(&now) {
			sent.Text[t.name] = value
		}
	}
	if sent.Custom, _, also, err = o.reg.WantedOut(ctx, o.tx, o.who, o.res, o.client.ID, params.Custom); err != nil {
		return nil, err
	}
	wrong = append(wrong, also...)
	note := clean(params.Note)
	wrong.refuse(utf8.RuneCountInString(note) > maxNote, "note", "core.form.too_long", map[string]any{"max": maxNote})
	wrong.refuse(len(wrong) == 0 && len(sent.Text)+len(sent.Custom) == 0 && note == "", "form", "core.company.nothing", nil)
	if len(wrong) > 0 {
		return wrong, nil
	}
	wanted, err := json.Marshal(sent)
	if err != nil {
		return nil, err
	}

	return nil, o.system(ctx, func() error {
		saved, err := o.tx.ExecContext(ctx, `
			INSERT INTO core.client_corrections (tenant_id, party_id, id, contact_id, wants, note) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6)
			ON CONFLICT (tenant_id, party_id) DO UPDATE SET id = EXCLUDED.id, contact_id = EXCLUDED.contact_id, wants = EXCLUDED.wants, note = EXCLUDED.note,
				asked_at = NOW(), answered_at = NULL, answered_by = NULL, took = '{}', kept = '[]'
			WHERE client_corrections.answered_at IS NOT NULL`, p.TenantID, o.client.ID, sdk.NewID(), p.ContactID, string(wanted), note)
		if err := once(saved, err); err != nil {
			return err
		}
		to, err := Circle(ctx, o.tx, p.TenantID, o.client.ID)
		if err != nil {
			return err
		}
		if err := auth.AuditBy(ctx, o.tx, p, "core.company.asked", "party", o.client.ID, o.who.IP); err != nil {
			return err
		}

		return modules.Leave(ctx, o.tx, p.TenantID, modules.CoreID, modules.Told{Actor: p.MembershipID, Events: []modules.Event{
			{Module: modules.CoreID, Event: sdk.Event{Notice: noticeKind, Kind: clientKind, ID: o.client.ID, To: to}},
		}})
	})
}

// once refuses a change that found nothing to change.
func once(done sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("corrections: save: %w", err)
	}
	if count, err := done.RowsAffected(); err != nil || count > 0 {
		return err
	}

	return ErrDone
}

// Cancel takes a request back before the agency answers it.
func (o *Outside) Cancel(ctx context.Context, id string) error {
	p := o.who.Principal
	if p.IsPreview || !sdk.IsID(id) {
		return sdk.ErrNotFound
	}

	return o.system(ctx, func() error {
		done, err := o.tx.ExecContext(ctx, `DELETE FROM core.client_corrections WHERE tenant_id = $1 AND party_id = $2 AND id = $3 AND answered_at IS NULL`, p.TenantID, o.client.ID, id)
		if err := once(done, err); err != nil {
			return err
		}
		if err := auth.AuditBy(ctx, o.tx, p, "core.company.canceled", "party", o.client.ID, o.who.IP); err != nil {
			return err
		}

		return live.Tell(ctx, o.tx, p.TenantID, modules.CoreID)
	})
}

// Confirm says that everything is right, as the contact saw it.
func (o *Outside) Confirm(ctx context.Context, seen string) error {
	p := o.who.Principal
	if p.IsPreview {
		return sdk.ErrNotFound
	}
	one, err := o.request(ctx, false)
	if err != nil {
		return err
	}
	if one != nil && one.answered == nil {
		return ErrDone
	}
	if seen != o.fingerprint() {
		return &sdk.FieldError{Field: "form", Key: "core.company.changed"}
	}

	return o.system(ctx, func() error {
		if _, err := o.tx.ExecContext(ctx, `
			INSERT INTO core.client_confirmations (tenant_id, party_id, contact_id, fingerprint) VALUES ($1, $2, NULLIF($3, '')::uuid, $4)
			ON CONFLICT (tenant_id, party_id) DO UPDATE SET contact_id = EXCLUDED.contact_id, fingerprint = EXCLUDED.fingerprint, confirmed_at = NOW()`,
			p.TenantID, o.client.ID, p.ContactID, seen); err != nil {
			return err
		}
		if err := auth.AuditBy(ctx, o.tx, p, "core.company.confirmed", "party", o.client.ID, o.who.IP); err != nil {
			return err
		}

		return live.Tell(ctx, o.tx, p.TenantID, modules.CoreID)
	})
}

// Circle are who of the team hears of a request: whoever takes care of the client and may change it or, without any of them,
// the owners. tx is of the system.
func Circle(ctx context.Context, tx *sql.Tx, tenant, client string) ([]string, error) {
	type person struct {
		id          string
		owner, near bool
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text, r.is_system, EXISTS (SELECT 1 FROM core.party_assignments w WHERE w.tenant_id = m.tenant_id AND w.party_id = $2 AND w.membership_id = m.id)
		FROM core.memberships m JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.actor_scope = 'agency'
		WHERE m.tenant_id = $1 AND m.status = 'active' AND m.deleted_at IS NULL
			AND 2 = (SELECT count(*) FROM core.role_permissions g WHERE g.tenant_id = r.tenant_id AND g.role_id = r.id AND g.permission_key IN ('core.parties.read', 'core.parties.write'))`,
		tenant, client)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *person) error { return row.Scan(&one.id, &one.owner, &one.near) })
	near, owners := []string{}, []string{}
	for _, one := range all {
		if one.near {
			near = append(near, one.id)
		}
		if one.owner {
			owners = append(owners, one.id)
		}
	}
	if len(near) > 0 {
		return near, err
	}

	return owners, err
}
