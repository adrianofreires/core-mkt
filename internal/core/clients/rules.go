package clients

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MaxAddress and MaxWebsite are the longest values of each part of an address and of a site.
const (
	MaxAddress = 160
	MaxWebsite = 300
)

// Demand is something that an agency may ask of every new client.
type Demand struct {
	// Name is that of the rule, and of the field that shows the error.
	Name string
	// Label is the text with what is missing.
	Label string
	// Fields are those of the form that carry it.
	Fields []string
	// lacks is the condition, on a party p, of a client without it, and empty returns the Fields that nobody filled.
	lacks string
	empty func(Params) []string
}

// Demands are all of them, in the order of the screens.
var Demands = []Demand{
	{"document", "core.clients.document", []string{"document"},
		`NOT EXISTS (SELECT 1 FROM core.legal_identifiers d WHERE d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary)`,
		func(c Params) []string { return blank("document", c.Document) }},
	{"email", "core.clients.email", []string{"email"}, `COALESCE(p.primary_email, '') = ''`,
		func(c Params) []string { return blank("email", c.Email) }},
	{"phone", "core.clients.phone", []string{"phone"}, `COALESCE(p.primary_phone, '') = ''`,
		func(c Params) []string { return blank("phone", c.Phone) }},
	{"address", "core.clients.address", []string{"street", "city"},
		`NOT EXISTS (SELECT 1 FROM core.party_addresses a WHERE a.tenant_id = p.tenant_id AND a.party_id = p.id AND a.label = 'main' AND a.street <> '' AND a.city <> '')`,
		func(c Params) []string { return blank("street", c.Address.Street, "city", c.Address.City) }},
	{"group", "core.client.groups", []string{"groups"},
		`NOT EXISTS (SELECT 1 FROM core.client_group_links l WHERE l.tenant_id = p.tenant_id AND l.party_id = p.id)`,
		func(c Params) []string { return blank("groups", strings.Join(c.Groups, "")) }},
}

// blank returns the names of the values that are empty, from pairs of both.
func blank(pairs ...string) (names []string) {
	for pair := range slices.Chunk(pairs, 2) {
		if pair[1] == "" {
			names = append(names, pair[0])
		}
	}

	return names
}

// Rules are how the form of a new client starts, and what it has to have.
type Rules struct {
	// Kind is organization, person, or empty for the usual one.
	Kind string `json:"kind"`
	// Country is ISO 3166-1 alpha-2, or empty for that of the agency.
	Country string `json:"country"`
	// Required are names of Demands.
	Required []string `json:"required"`
}

// Asks are the demands of the agency.
func (r Rules) Asks() []Demand {
	return slices.DeleteFunc(slices.Clone(Demands), func(d Demand) bool { return !slices.Contains(r.Required, d.Name) })
}

// Unmet returns the fields that a client has to fill, by the rules of the agency. What it already lacked before does not
// count, so that a client from before the rule can still change. id is empty for a new client.
func Unmet(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, now Params) (fields []string, err error) {
	rules, err := ReadRules(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	var before Client
	if id != "" {
		if err := before.find(ctx, tx, p, id); err != nil {
			return nil, err
		}
	}
	now = now.clean()
	for _, demand := range rules.Asks() {
		if id == "" || len(demand.empty(before.Params)) == 0 {
			fields = append(fields, demand.empty(now)...)
		}
	}

	return fields, nil
}

// ReadRules returns the rules of the agency. Without any group, nobody can meet the one about them, so it does not count.
func ReadRules(ctx context.Context, tx *sql.Tx, p *auth.Principal) (r Rules, err error) {
	var text string
	var grouped bool
	if err := tx.QueryRowContext(ctx, `
		SELECT client_rules::text, EXISTS (SELECT 1 FROM core.client_groups g WHERE g.tenant_id = t.id)
		FROM core.tenants t WHERE id = $1`, p.TenantID).Scan(&text, &grouped); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return r, err
	}
	required := []string{}
	for _, demand := range r.Asks() {
		if grouped || demand.Name != "group" {
			required = append(required, demand.Name)
		}
	}
	r.Required = required

	return r, nil
}

// Rules returns the rules of the agency.
func (s *Store) Rules(ctx context.Context, p *auth.Principal) (r Rules, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		r, err = ReadRules(ctx, tx, p)

		return err
	})

	return r, err
}

// SaveRules changes the rules. The caller checks CanManageAgency.
func (s *Store) SaveRules(ctx context.Context, p *auth.Principal, r Rules, ip string) error {
	switch {
	case r.Kind != "" && r.Kind != string(Organization) && r.Kind != string(Person):
		return &sdk.FieldError{Field: "kind", Key: "core.form.choose"}
	case r.Country != "" && !slices.Contains(Countries, r.Country):
		return &sdk.FieldError{Field: "country", Key: "core.form.choose"}
	}
	required := []string{}
	for _, demand := range r.Asks() {
		required = append(required, demand.Name)
	}
	r.Required = required

	return s.changeSettings(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		before, err := ReadRules(ctx, tx, p)
		if err != nil {
			return err
		}
		if before.Kind == r.Kind && before.Country == r.Country && slices.Equal(before.Required, r.Required) {
			return nil
		}
		text, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.tenants SET client_rules = $2::jsonb, updated_at = NOW() WHERE id = $1`, p.TenantID, string(text)); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.client_rules.changed", "tenant", p.TenantID, ip, map[string]any{
			"kind": auth.Change{From: before.Kind, To: r.Kind}, "country": auth.Change{From: before.Country, To: r.Country},
			"required": auth.Change{From: before.Required, To: r.Required},
		})
	})
}

// Missing returns the texts of what each of these clients lacks. Without IDs, it looks at every client that p sees.
func (r Rules) Missing(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids ...string) (map[string][]string, error) {
	missing := map[string][]string{}
	for _, demand := range r.Asks() {
		rows, err := tx.QueryContext(ctx, `
			SELECT p.id::text FROM core.parties p
			WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND (CARDINALITY($2::uuid[]) = 0 OR p.id = ANY($2::uuid[]))
			  AND EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client')
			  AND `+demand.lacks, p.TenantID, append([]string{}, ids...))
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		if err != nil {
			return nil, err
		}
		for _, id := range found {
			missing[id] = append(missing[id], demand.Label)
		}
	}

	return missing, nil
}

// Lacking counts the active clients that do not meet each of Demands, by its name.
func (s *Store) Lacking(ctx context.Context, p *auth.Principal) (map[string]int, error) {
	found := map[string]int{}
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		for _, demand := range Demands {
			var count int
			if err := tx.QueryRowContext(ctx, `
				SELECT count(*) FROM core.parties p
				WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND p.status = 'active'
				  AND EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client')
				  AND `+demand.lacks, p.TenantID).Scan(&count); err != nil {
				return err
			}
			found[demand.Name] = count
		}

		return nil
	})

	return found, err
}

// check refuses what no form offers. A client may keep a currency that the agency no longer uses, which comes in had.
func (params Params) check(ctx context.Context, tx *sql.Tx, p *auth.Principal, had ...string) error {
	refuse := func(field string) error { return &sdk.FieldError{Field: field, Key: "core.form.choose"} }
	switch {
	case params.Locale != "" && !slices.Contains(i18n.Core().Locales(), params.Locale):
		return refuse("locale")
	case params.Website != "" && !IsWebsite(params.Website):
		return &sdk.FieldError{Field: "website", Key: "core.form.link"}
	}
	if params.Currency != "" {
		all, err := currencies.Of(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		if !slices.Contains(currencies.With(all, had...), params.Currency) {
			return refuse("currency")
		}
	}
	if len(params.Groups) > 0 {
		if _, err := namesOfGroups(ctx, tx, p, params.Groups); err != nil {
			return err
		}
	}
	if params.TimeZone != "" {
		return auth.CheckTimeZone(ctx, tx, params.TimeZone)
	}

	return nil
}

// CleanWebsite adds the start that people leave out of an address.
func CleanWebsite(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "://") {
		return text
	}

	return "https://" + text
}

// IsWebsite reports whether a text is an address that a page may link to.
func IsWebsite(text string) bool {
	at, err := url.Parse(text)

	return err == nil && (at.Scheme == "http" || at.Scheme == "https") && strings.Contains(strings.Trim(at.Host, "."), ".") &&
		at.User == nil && len(text) <= MaxWebsite && !strings.ContainsAny(text, " \t\n<>\"")
}
