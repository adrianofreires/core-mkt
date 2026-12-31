// Package corrections has the data of a company as its contacts read it in the portal, what they ask the agency to correct,
// and the answer (EM-117).
//
// A contact never changes a client: they ask, and somebody of the team who may edit it decides about each field. The policies
// show the tables to nobody, so every function here first knows that the person sees the client, and only then reads as the
// system.
package corrections

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Key names the data of a client, whose ID is that of the client, in the notices of the contacts.
	Key = "core.company"
	// Path is the page of the portal.
	Path = portal.Path + "/" + auth.AreaCompany

	clientKind = "client"
	noticeKind = "company_asked"
	maxNote    = 1000
	maxWhy     = 500
	nobody     = "core.company.no_value"
	address    = "address"
)

// text is a field of a client that a contact reads. The parts of an address are one field for whoever reads it.
type text struct {
	name, group string
	max         int
	of          func(*clients.Params) *string
}

var texts = []text{
	{"name", "name", 160, func(c *clients.Params) *string { return &c.Name }},
	{"legalName", "legalName", 160, func(c *clients.Params) *string { return &c.LegalName }},
	{"document", "document", 40, func(c *clients.Params) *string { return &c.Document }},
	{"email", "email", 254, func(c *clients.Params) *string { return &c.Email }},
	{"phone", "phone", 40, func(c *clients.Params) *string { return &c.Phone }},
	{"website", "website", clients.MaxWebsite, func(c *clients.Params) *string { return &c.Website }},
	{"postalCode", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.PostalCode }},
	{"street", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.Street }},
	{"number", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.Number }},
	{"extra", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.Extra }},
	{"district", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.District }},
	{"city", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.City }},
	{"region", address, clients.MaxAddress, func(c *clients.Params) *string { return &c.Address.Region }},
}

// textsOf are those that a client has: a person has no legal name.
func textsOf(c *clients.Params) []text {
	return slices.DeleteFunc(slices.Clone(texts), func(t text) bool { return t.name == "legalName" && c.Kind == clients.Person })
}

// groupOf is the field that shows what is wrong with a part of it.
func groupOf(name string) string {
	for _, t := range texts {
		if t.name == name {
			return t.group
		}
	}

	return name
}

// wants is what a contact asked for: the texts by their names, and the custom fields by the names of their inputs.
type wants struct {
	Text   map[string]string `json:"text,omitempty"`
	Custom sdk.Values        `json:"custom,omitempty"`
}

// on returns the client with what the contact wants, of the fields that take chooses.
func (w wants) on(now clients.Params, take func(group string) bool) clients.Params {
	for _, t := range textsOf(&now) {
		if value, asked := w.Text[t.name]; asked && take(t.group) {
			*t.of(&now) = value
		}
	}

	return now
}

// Field is a field as both sides read it. A custom one has a Title, and any other the key of a text.
type Field struct {
	Name  string   `json:"name"`
	Label string   `json:"label,omitempty"`
	Title string   `json:"title,omitempty"`
	Cell  sdk.Cell `json:"cell"`
	// Wanted is what the client asked for, or nil when they did not, or when it already is so.
	Wanted *sdk.Cell `json:"wanted,omitzero"`
}

// sheet is the data of a client, inside a transaction of whoever sees them.
type sheet struct {
	tx     *sql.Tx
	reg    *modules.Registry
	who    modules.Who
	res    *modules.Resource
	client *clients.Client
	custom []modules.OutField
}

func open(ctx context.Context, tx *sql.Tx, reg *modules.Registry, who modules.Who, client string) (*sheet, error) {
	s := &sheet{tx: tx, reg: reg, who: who, res: reg.Core(clientKind)}
	if err := rls.AsSystem(ctx, tx, func() error {
		found, err := clients.Details(ctx, tx, who.Principal, client)
		s.client = found[client]

		return err
	}); err != nil {
		return nil, err
	}
	if s.client == nil {
		return nil, sdk.ErrNotFound
	}
	var err error
	s.custom, err = reg.FieldsWith(ctx, tx, who, s.res, client)

	return s, err
}

// fields are all of them, with what the client wants.
func (s *sheet) fields(ctx context.Context, w wants) ([]Field, error) {
	now := s.client.Params
	next := w.on(now, func(string) bool { return true })
	all := []Field{}
	for _, one := range []struct {
		name, label string
		cell        func(*clients.Params) string
	}{
		{"name", "core.clients.name", func(c *clients.Params) string { return c.Name }},
		{"legalName", "core.clients.legal_name", func(c *clients.Params) string { return c.LegalName }},
		{"document", s.documentLabel(), func(c *clients.Params) string { return c.Document }},
		{"email", "core.clients.email", func(c *clients.Params) string { return c.Email }},
		{"phone", "core.clients.phone", func(c *clients.Params) string { return c.Phone }},
		{"website", "core.clients.website", func(c *clients.Params) string { return c.Website }},
		{address, "core.clients.address", func(c *clients.Params) string { return c.Address.Line() }},
	} {
		if one.name == "legalName" && now.Kind == clients.Person {
			continue
		}
		field := Field{Name: one.name, Label: one.label, Cell: cellOf(one.cell(&now))}
		if slices.ContainsFunc(texts, func(t text) bool { return t.group == one.name && *t.of(&now) != *t.of(&next) }) {
			wanted := cellOf(one.cell(&next))
			field.Wanted = &wanted
		}
		all = append(all, field)
	}
	_, cells, _, err := s.reg.WantedOut(ctx, s.tx, s.who, s.res, s.client.ID, w.Custom)
	if err != nil {
		return nil, err
	}
	for _, one := range s.custom {
		field := Field{Name: one.Name, Title: one.Title, Cell: one.Cell}
		if wanted, asked := cells[one.Name]; asked {
			field.Wanted = &wanted
		}
		all = append(all, field)
	}

	return all, nil
}

// asked are the names of the fields that a request is about, also when it already is as they want.
func (s *sheet) asked(w wants) []string {
	names := []string{}
	for _, t := range textsOf(&s.client.Params) {
		if _, has := w.Text[t.name]; has && !slices.Contains(names, t.group) {
			names = append(names, t.group)
		}
	}
	for _, one := range s.custom {
		if w.Custom.Has(one.Name) {
			names = append(names, one.Name)
		}
	}

	return names
}

func (s *sheet) documentLabel() string {
	if pack := s.reg.PackFor(s.who.Principal, s.client.Country); pack != nil {
		if document := pack.Document(s.client.Kind); document != nil {
			return document.Label
		}
	}

	return "core.clients.document"
}

func cellOf(value string) sdk.Cell {
	if value == "" {
		return sdk.NoValue(nobody)
	}

	return sdk.TextCell(value)
}

// fingerprint changes with anything that a contact confirms.
func (s *sheet) fingerprint() string {
	said := []string{}
	for _, t := range textsOf(&s.client.Params) {
		said = append(said, t.name, *t.of(&s.client.Params))
	}
	for _, one := range s.custom {
		if len(one.Value) > 0 {
			said = append(append(said, one.Name), one.Value...)
		}
	}
	text, _ := json.Marshal(said) // Texts always become JSON.
	sum := sha256.Sum256(text)

	return hex.EncodeToString(sum[:])
}

// Checked says who confirmed the data as it is now. By is empty for a contact who is no longer there.
type Checked struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

func (s *sheet) checked(ctx context.Context) (*Checked, error) {
	one := &Checked{}
	err := s.system(ctx, func() error {
		return s.tx.QueryRowContext(ctx, `
			SELECT COALESCE(k.display_name, ''), c.confirmed_at FROM core.client_confirmations c
			LEFT JOIN core.parties k ON k.tenant_id = c.tenant_id AND k.id = c.contact_id AND k.deleted_at IS NULL
			WHERE c.tenant_id = $1 AND c.party_id = $2 AND c.fingerprint = $3`, s.tenant(), s.client.ID, s.fingerprint()).Scan(&one.By, &one.At)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return one, err
}

// request is the last one of a client.
type request struct {
	id, contact, by, note string
	at                    time.Time
	answered              *time.Time
	wants                 wants
	took                  []string
	kept                  []Kept
}

// Kept is a field that stayed as it was, and why, which may be empty.
type Kept struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// request returns nil for a client who never asked. With hold nobody else answers it meanwhile.
func (s *sheet) request(ctx context.Context, hold bool) (*request, error) {
	one, wanted, took, kept := &request{}, "", "", ""
	more := ""
	if hold {
		more = " FOR UPDATE OF q"
	}
	err := s.system(ctx, func() error {
		return s.tx.QueryRowContext(ctx, `
			SELECT q.id::text, COALESCE(q.contact_id::text, ''), COALESCE(k.display_name, ''), q.note, q.asked_at, q.answered_at, q.wants::text, TO_JSON(q.took)::text, q.kept::text
			FROM core.client_corrections q LEFT JOIN core.parties k ON k.tenant_id = q.tenant_id AND k.id = q.contact_id AND k.deleted_at IS NULL
			WHERE q.tenant_id = $1 AND q.party_id = $2`+more, s.tenant(), s.client.ID).
			Scan(&one.id, &one.contact, &one.by, &one.note, &one.at, &one.answered, &wanted, &took, &kept)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return one, errors.Join(err, decode(wanted, &one.wants), decode(took, &one.took), decode(kept, &one.kept))
}

func decode(text string, into any) error {
	if text == "" { // The query failed.
		return nil
	}

	return json.Unmarshal([]byte(text), into)
}

func (s *sheet) tenant() string { return s.who.Principal.TenantID }

func (s *sheet) system(ctx context.Context, fn func() error) error {
	return rls.AsSystem(ctx, s.tx, fn)
}

// Answered reports whether the agency has answered the last request of a client. The caller has checked that the contact sees
// the area. tx is of the system.
func Answered(ctx context.Context, tx *sql.Tx, tenant, client string) (name string, is bool, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT c.display_name FROM core.client_corrections q JOIN core.parties c ON c.tenant_id = q.tenant_id AND c.id = q.party_id
		WHERE q.tenant_id = $1 AND q.party_id = $2 AND q.answered_at IS NOT NULL`, tenant, client).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}

	return name, err == nil, err
}

// Tidy deletes the answers that are too old for anybody to need. tx is of the system.
func Tidy(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM core.client_corrections WHERE tenant_id = $1 AND answered_at < $2`, tenant, now.AddDate(0, 0, -portal.KeptDays))

	return err
}

type problems []modules.Invalid

func (all *problems) refuse(when bool, field, key string, values map[string]any) {
	if when && !slices.ContainsFunc(*all, func(one modules.Invalid) bool { return one.Field == field }) {
		*all = append(*all, modules.Invalid{Field: field, Key: key, Values: values})
	}
}

// check returns what is wrong with a client as somebody wants it: what the country and the agency ask for. It also writes the
// numbers as the country does.
func (s *sheet) check(ctx context.Context, next *clients.Params) (wrong []modules.Invalid, err error) {
	wrong = s.reg.CheckNumbers(s.who.Principal, next, &s.client.Params)
	err = s.system(ctx, func() error {
		missing, err := clients.Unmet(ctx, s.tx, s.who.Principal, s.client.ID, *next)
		for _, field := range missing {
			wrong = append(wrong, modules.Invalid{Field: field, Key: "core.form.required"})
		}

		return err
	})

	return wrong, err
}

func clean(note string) string { return strings.TrimSpace(strings.ReplaceAll(note, "\r\n", "\n")) }
