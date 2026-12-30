package modules

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the Core asks of a Country Pack (EM-84). The Core knows no country: without a pack for that of a
// client, its document and its postal code are any text.

// Pack is a Country Pack of this installation.
type Pack struct {
	// ID is that of its module.
	ID string
	sdk.Country
}

func (r *Registry) addPack(m module) error {
	pack, ok := m.Module.(sdk.CountryPack)
	if !ok {
		return nil
	}
	added := &Pack{m.manifest.ID, pack.Country()}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("modules: %s: "+format, append([]any{added.ID}, args...)...)
	}
	switch {
	case m.manifest.Kind != sdk.ModuleKindCountryPack:
		return fail("only a %s has a country", sdk.ModuleKindCountryPack)
	case !slices.Contains(clients.Countries, added.Code):
		return fail("%q is not a country", added.Code)
	case r.packOf(added.Code) != nil:
		return fail("%s already has the country %s", r.packOf(added.Code).ID, added.Code)
	}
	needed, of := []string{added.key("settings_about")}, map[sdk.ClientKind]bool{}
	if added.Looks() {
		needed = append(needed, added.key("lookups_about"), added.key("lookups_note"))
	}
	for _, format := range added.Formats() {
		if format.Label != added.ID+".format."+format.Kind() || !custom.Kind(added.ID+"."+format.Kind()).Local() {
			return fail("the format %q has to be named %s.format.<kind>", format.Label, added.ID)
		}
		if _, right := format.Check(format.Example); !right {
			return fail("the example of %s does not check", format.Label)
		}
		needed = append(needed, format.Label, format.Label+"_about", format.Label+"_wrong", format.Label+"_kept")
		if format.Lookup != nil {
			needed = append(needed, format.Label+"_find", format.Label+"_switch", format.Label+"_missing")
		}
	}
	for _, document := range added.Documents {
		if document.Of != sdk.Organization && document.Of != sdk.Individual || of[document.Of] {
			return fail("%s has to be of one kind of client, which has no other document", document.Label)
		}
		of[document.Of], needed = true, append(needed, document.Label+"_notice")
	}
	if code := added.PostalCode; code != nil && code.Lookup != nil {
		needed = append(needed, code.Label+"_filled", code.Label+"_partial")
	}
	if card := added.IdentityCard; card != "" {
		needed = append(needed, card, card+"_issuer", card+"_issuer_help")
	}
	if deals := added.Deals; deals != nil {
		if !slices.Contains(clients.Currencies, deals.Currency) {
			return fail("%q is not a currency", deals.Currency)
		}
		if deals.Foreign != "" {
			needed = append(needed, deals.Foreign)
		}
	}
	for _, place := range added.SignPlaces {
		if !placeRe.MatchString(place) || place == sdk.SignSeveral || slices.Contains(signPlaces, place) {
			return fail("%q cannot be a place to sign", place)
		}
		needed = append(needed, added.ID+".sign."+place)
	}
	if err := added.checkIndices(); err != nil {
		return fail("%w", err)
	}
	if added.Indices != nil {
		for _, name := range indexTexts {
			needed = append(needed, added.ID+".index."+name)
		}
	}
	for _, law := range added.Laws {
		needed = append(needed, added.ID+".law_"+law, added.ID+".law_"+law+"_about")
	}
	holidays, err := added.checkHolidays()
	if err != nil {
		return fail("%w", err)
	}
	needed = append(needed, holidays...)
	for _, key := range needed {
		if !r.texts.Has(key) {
			return fmt.Errorf("%w: %s: %s is missing from lang/%s.json", ErrTexts, added.ID, key, i18n.Source)
		}
	}
	r.packs = append(r.packs, added)

	return nil
}

func (p *Pack) key(name string) string { return p.ID + ".module." + name }

// Looks reports whether the pack searches something outside.
func (p *Pack) Looks() bool { return len(p.switches()) > 0 }

// Formats are all of them: those of the documents, and that of the postal code.
func (p *Pack) Formats() (all []sdk.Format) {
	for _, document := range p.Documents {
		all = append(all, document.Format)
	}
	if p.PostalCode != nil {
		all = append(all, *p.PostalCode)
	}

	return all
}

// Format returns one by its name, such as cnpj, or nil.
func (p *Pack) Format(kind string) *sdk.Format {
	all := p.Formats()
	at := slices.IndexFunc(all, func(format sdk.Format) bool { return format.Kind() == kind })
	if at < 0 {
		return nil
	}

	return &all[at]
}

// Document returns that of a kind of client, or nil.
func (p *Pack) Document(of clients.Kind) *sdk.LegalDocument {
	at := slices.IndexFunc(p.Documents, func(document sdk.LegalDocument) bool { return string(document.Of) == string(of) })
	if at < 0 {
		return nil
	}

	return &p.Documents[at]
}

func (r *Registry) packOf(country string) *Pack {
	at := slices.IndexFunc(r.packs, func(pack *Pack) bool { return pack.Code == country })
	if at < 0 {
		return nil
	}

	return r.packs[at]
}

// Packs are those that the agency of the person turned on.
func (r *Registry) Packs(p *auth.Principal) []*Pack {
	return slices.DeleteFunc(slices.Clone(r.packs), func(pack *Pack) bool {
		return !r.inUse(p, pack.ID)
	})
}

// inUse reports whether the agency of the person uses a module.
func (r *Registry) inUse(p *auth.Principal, module string) bool {
	return slices.Contains(p.Modules, module) || slices.Contains(r.fixed(), module)
}

// PackFor returns the pack of a country, or nil when the agency of the person has none.
func (r *Registry) PackFor(p *auth.Principal, country string) *Pack {
	if pack := r.packOf(country); pack != nil && slices.Contains(r.Packs(p), pack) {
		return pack
	}

	return nil
}

// Home is the country where a client of the agency is, when nobody says it: that of the agency or, when it never said its
// own and turned on a single pack, the one of that pack.
func (r *Registry) Home(p *auth.Principal, agency string) string {
	if packs := r.Packs(p); agency == "" && len(packs) == 1 {
		return packs[0].Code
	}

	return agency
}

// formatOf returns the format of a custom field, or nil when the agency does not use the pack that has it.
func (r *Registry) formatOf(p *auth.Principal, kind custom.Kind) *sdk.Format {
	for _, pack := range r.Packs(p) {
		if id, name, _ := strings.Cut(string(kind), "."); pack.ID == id {
			return pack.Format(name)
		}
	}

	return nil
}

// LocalKinds are the kinds of custom field that the packs of the agency bring.
func (r *Registry) LocalKinds(p *auth.Principal) (kinds []LocalKind) {
	for _, pack := range r.Packs(p) {
		for _, format := range pack.Formats() {
			kinds = append(kinds, LocalKind{custom.Kind(pack.ID + "." + format.Kind()), pack.ID + ".module.name"})
		}
	}

	return kinds
}

// LocalKind is a kind of custom field of a country. Group is the key of the name of its module.
type LocalKind struct {
	Kind  custom.Kind `json:"kind"`
	Group string      `json:"group"`
}

// CheckNumbers checks the document and the postal code of a client with the pack of its country, and writes them as that
// country does. A number that was already wrong before may stay as it was: before is nil for a new client.
func (r *Registry) CheckNumbers(p *auth.Principal, now, before *clients.Params) (wrong []Invalid) {
	pack := r.PackFor(p, now.Country)
	if pack == nil {
		return nil
	}
	if before == nil {
		before = &clients.Params{}
	}
	check := func(field string, format sdk.Format, text *string, was string) bool {
		key := sdk.NumberKey(*text)
		if key == "" {
			return false
		}
		written, ok := format.Check(*text)
		switch {
		case key == sdk.NumberKey(was): // Nobody touched it, so it is not a change either.
		case ok:
			*text = written
		default:
			wrong = append(wrong, Invalid{Field: field, Key: format.Label + "_wrong"})
		}

		return ok
	}
	if document := pack.Document(now.Kind); document != nil && check("document", document.Format, &now.Document, before.Document) {
		now.DocumentKind = document.Kind()
	}
	if pack.PostalCode != nil {
		check("postalCode", *pack.PostalCode, &now.Address.PostalCode, before.Address.PostalCode)
	}

	return wrong
}

// PackColumns has what the packs of the agency know about the columns of a file with clients: the names of the one with
// the document, and the formats of the documents and of the postal codes, by country. The empty country is that of the
// agency, and only for documents: a postal code alone may be of anywhere.
func PackColumns(ctx context.Context, tx sdk.Tx) (words []string, documents, postal map[string][]sdk.Format, err error) {
	r := tx.(*request)
	documents, postal = map[string][]sdk.Format{}, map[string][]sdk.Format{}
	home, err := r.country(ctx)
	for _, pack := range r.reg.Packs(r.who.Principal) {
		words = append(words, pack.Words...)
		for _, document := range pack.Documents {
			documents[pack.Code] = append(documents[pack.Code], document.Format)
		}
		if pack.Code == home {
			documents[""] = documents[pack.Code]
		}
		if pack.PostalCode != nil {
			postal[pack.Code] = []sdk.Format{*pack.PostalCode}
		}
	}

	return words, documents, postal, err
}

// country is where a client is when nobody says it, or empty.
func (r *request) country(ctx context.Context) (code string, err error) {
	err = r.tx.QueryRowContext(ctx, `SELECT COALESCE(country_code, '') FROM core.tenants WHERE id = $1`, r.tenant()).Scan(&code)

	return r.reg.Home(r.who.Principal, code), err
}

// FromFile completes a client of a file, whose numbers the import has checked: the document says whether it is a person
// and, when the row has no country, that it is of the country of the agency.
func FromFile(ctx context.Context, tx sdk.Tx, params *clients.Params) error {
	r := tx.(*request)
	country := params.Country
	if country == "" {
		var err error
		if country, err = r.country(ctx); err != nil {
			return err
		}
	}
	pack := r.reg.PackFor(r.who.Principal, country)
	if pack == nil {
		return nil
	}
	for _, document := range pack.Documents {
		if written, ok := document.Restore(params.Document); ok {
			params.Document, params.DocumentKind = written, document.Kind()
			params.Country, params.Kind = country, clients.Kind(document.Of)

			break
		}
	}

	return nil
}

// WrongDocument is a client whose document does not check.
type WrongDocument struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Document string `json:"document"`
}

// WrongDocuments lists the active clients of the country of a pack whose document does not check, by name.
func (p *Pack) WrongDocuments(ctx context.Context, tx sdk.Tx) ([]WrongDocument, error) {
	type line struct {
		WrongDocument
		kind clients.Kind
	}
	r := tx.(*request)
	rows, err := r.tx.QueryContext(ctx, `
		SELECT p.id::text, p.display_name, d.value, p.kind FROM core.parties p
		JOIN core.legal_identifiers d ON d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary AND d.country_code = p.country_code
		WHERE p.tenant_id = $1 AND p.country_code = $2 AND p.deleted_at IS NULL AND p.status = 'active'
		  AND EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client')
		ORDER BY LOWER(p.display_name), p.id`, r.tenant(), p.Code)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error { return row.Scan(&l.ID, &l.Name, &l.Document, &l.kind) })
	wrong := []WrongDocument{}
	for _, one := range all {
		if document := p.Document(one.kind); document != nil {
			if _, ok := document.Check(one.Document); !ok {
				wrong = append(wrong, one.WrongDocument)
			}
		}
	}

	return wrong, err
}

// packConfig is what an agency chose for a pack, in core.tenant_modules.
type packConfig struct {
	// Off are what nobody searches: kinds of number, and indices.
	Off []string `json:"lookups_off,omitempty"`
	// DaysOn are the keys of the optional holidays that it turned on. DaysOff are those of the holidays on which it works:
	// every year, or in only one, such as christmas:2027.
	DaysOn  []string `json:"holidays_on,omitempty"`
	DaysOff []string `json:"holidays_off,omitempty"`
}

func (p *Pack) config(ctx context.Context, tx *sql.Tx, tenant string) (config packConfig, err error) {
	var text string
	err = tx.QueryRowContext(ctx, `SELECT config::text FROM core.tenant_modules WHERE tenant_id = $1 AND module_id = $2`, tenant, p.ID).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) { // A fixed one.
		return config, nil
	}

	return config, cmp.Or(err, json.Unmarshal([]byte(text), &config))
}

// Lookups are what the agency lets people search: kinds of number, and indices.
func (p *Pack) Lookups(ctx context.Context, tx sdk.Tx) ([]string, error) {
	r := tx.(*request)
	config, err := p.config(ctx, r.tx, r.tenant())
	on := []string{}
	for _, one := range p.switches() {
		if !slices.Contains(config.Off, one) {
			on = append(on, one)
		}
	}

	return on, err
}

// SaveLookups chooses what people may search. It returns auth.ErrNotFound for a module that is off
// or has nothing to look up, and auth.ErrForbidden.
func (r *Registry) SaveLookups(ctx context.Context, db *sql.DB, p *auth.Principal, id string, on []string, ip string) error {
	at := slices.IndexFunc(r.Packs(p), func(pack *Pack) bool { return pack.ID == id && pack.Looks() })
	if at < 0 {
		return auth.ErrNotFound
	}
	pack := r.Packs(p)[at]

	return r.change(ctx, db, p, id, func(ctx context.Context, tx *sql.Tx, _ module, enabled []string) error {
		if !slices.Contains(enabled, id) {
			return auth.ErrNotFound
		}
		before, err := pack.config(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		off := []string{}
		for _, one := range pack.switches() {
			if !slices.Contains(on, one) {
				off = append(off, one)
			}
		}
		if slices.Equal(before.Off, off) {
			return nil
		}
		text, err := json.Marshal(off)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.tenant_modules SET config = jsonb_set(config, '{lookups_off}', $3::jsonb), updated_at = NOW() WHERE tenant_id = $1 AND module_id = $2`,
			p.TenantID, id, string(text)); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.modules.lookups_changed", "module", "", ip, map[string]any{
			"module": id, "off": auth.Change{From: before.Off, To: off},
		})
	})
}
