package modules

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/companies"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file puts together the text of a record that becomes a document, such as a contract (EM-104): the module says
// between whom it is and what it has, and the Core adds what it knows about the two sides and who signs.
//
// Everything here first asks the module, as the person, and only then reads the rest as the system. Whoever may read the
// text of a contract reads the client and the company that are in it, because the text says them.

// PaperPage is a text with the values of its fields.
type PaperPage struct {
	papers.Text
	// Title, Code, and State are those of the record.
	Title string `json:"title"`
	Code  string `json:"code"`
	State string `json:"state"`
	// Locale is the language of the text, which is that of the agency.
	Locale  string           `json:"locale"`
	Fields  []sdk.PaperField `json:"fields"`
	Look    papers.Look      `json:"look"`
	Signers PaperSigners     `json:"signers"`
	// Client is the other side, or nil for a record without one.
	Client *PaperParty `json:"client"`
	Edits  bool        `json:"edits"`
	// Locked is the key of why nobody changes the text, or is empty.
	Locked string `json:"locked,omitempty"`
	// Version is the one that people sign or signed, which has a PDF of its own, or zero.
	Version int `json:"version,omitempty"`
	// Manages says that the person changes the companies of the agency.
	Manages bool `json:"manages"`
	// Agency is the name for the top of a page without a logo, and Clause how the heading of a clause starts, with
	// {number} in the place of its number.
	Agency string `json:"agency"`
	Clause string `json:"clause"`
}

// PaperSigners is who signs a text, and who else might.
type PaperSigners struct {
	Agency  []papers.Signer `json:"agency"`
	Client  []papers.Signer `json:"client"`
	Witness []papers.Signer `json:"witness"`
	// Wants says that the agency has witnesses, and that nobody chose who signs this one.
	Wants bool `json:"wants"`
	// AgencySigns says that somebody of the agency signs too, whoever it is.
	AgencySigns bool `json:"agencySigns"`
	// Company is with whom the agency signs. Its Colleagues and the Contacts of the client are the choices.
	Company    string                   `json:"company"`
	Colleagues []PaperColleague         `json:"colleagues"`
	Contacts   []clients.Representative `json:"contacts"`
	// Document is the key of the name of the document of a person where the client is.
	Document string `json:"document"`
	// Format is how that document is written, or nil in a country without a pack.
	Format *sdk.LegalDocument `json:"format"`
}

// PaperColleague may sign for a company of the agency.
type PaperColleague struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position string `json:"position"`
	Expired  bool   `json:"expired"`
}

// PaperParty is the client of a text, or who is not a client yet.
type PaperParty struct {
	ID        string          `json:"id"`
	Lead      bool            `json:"lead"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	LegalName string          `json:"legalName"`
	Country   string          `json:"country"`
	Document  string          `json:"document"`
	Email     string          `json:"email"`
	Phone     string          `json:"phone"`
	Address   clients.Address `json:"address"`
	// Edits reports whether the person may write what is missing.
	Edits bool `json:"edits"`
	// Label is the key of the name of the document of the client, and Format how it is written.
	Label  string             `json:"label"`
	Format *sdk.LegalDocument `json:"format"`
}

func (r *Resource) checkPaper() error {
	if p := r.Paper; p != nil && (p.Tab == "" || p.Sees == nil || p.About == nil || p.Changed == nil || r.Briefs == nil) {
		return errors.New("Paper needs Tab, Sees, About, Changed, and Briefs")
	} else if p != nil && p.Signing != nil && (p.Signing.Tab == "" || p.Signing.Lock == nil || p.Signing.Steps == nil || p.Signing.Done == nil) {
		return errors.New("Signing needs Tab, Lock, Steps, and Done")
	} else if p != nil && p.Signing != nil && p.Signing.Send != "" && (p.Signing.Hears == nil || !slices.Contains(r.Notices, sdk.NoticeStatus)) {
		return errors.New("a Signing with Send needs Hears, and Notices with sdk.NoticeStatus")
	}

	return nil
}

func (r *request) paperOf(kind, id string) papers.Of {
	return papers.Of{Tenant: r.tenant(), Key: r.entity(kind), ID: id}
}

// Written returns the text of a record of the module.
func (r *request) Written(ctx context.Context, kind, id string) (string, error) {
	now, err := r.paperOf(kind, id).Read(ctx, r.tx)

	return now.Body, err
}

// Write gives a record of the module a text, whatever it has.
func (r *request) Write(ctx context.Context, kind, id, text string) error {
	_, err := r.paperOf(kind, id).Save(ctx, r.tx, r.who.Principal, text, -1)

	return err
}

func (r *request) InWords(minor int64, currency string) string {
	for _, pack := range r.reg.Packs(r.who.Principal) {
		if pack.Deals != nil && pack.Deals.InWords != nil {
			if words := pack.Deals.InWords(minor, currency, r.who.Locale); words != "" {
				return words
			}
		}
	}

	return ""
}

// EarlyAdjustment asks each Country Pack of the agency.
func (r *request) EarlyAdjustment(since, on string) string {
	for _, pack := range r.reg.Packs(r.who.Principal) {
		if pack.Deals != nil && pack.Deals.Early != nil {
			if key := pack.Deals.Early(since, on); key != "" {
				return key
			}
		}
	}

	return ""
}

// inAgencys is this request in the language of the agency, which is that of its documents.
func (r *request) inAgencys(ctx context.Context) (*request, error) {
	other := *r
	err := r.tx.QueryRowContext(ctx, `SELECT default_locale FROM core.tenants WHERE id = $1`, r.tenant()).Scan(&other.who.Locale)

	return &other, err
}

// sides are what the Core knows about who a text is between.
type sides struct {
	about    *sdk.PaperAbout
	party    *clients.Client
	lead     bool
	contacts []clients.Representative
	company  *companies.Company
	// country is that of the client, or of the agency when nobody chose one.
	country string
	// knows reports whether the person sees the client by themselves, and not only in the text.
	knows bool
}

func (r *request) sidesOf(ctx context.Context, res *Resource, id string) (s sides, err error) {
	if res.Paper == nil || id != "" && !res.Paper.Sees(r) { // Without an ID, there is nothing to hide.
		return s, sdk.ErrNotFound
	}
	inAgencys, err := r.inAgencys(ctx)
	if err != nil {
		return s, err
	}
	if s.about, err = res.Paper.About(ctx, inAgencys, id); err != nil {
		return s, err
	}
	if s.country, err = r.country(ctx); err != nil {
		return s, err
	}
	if s.company, err = companies.OfPaper(ctx, r.tx, r.tenant(), s.about.Company); err != nil || s.about.Client == "" {
		return s, err
	}
	p := r.who.Principal
	if p.CanSeeClients() {
		_, _, err := clients.Anyone(ctx, r.tx, p, s.about.Client)
		if s.knows = err == nil; err != nil && !errors.Is(err, auth.ErrNotFound) {
			return s, err
		}
	}

	return s, rls.AsSystem(ctx, r.tx, func() error {
		if s.party, s.lead, err = clients.Anyone(ctx, r.tx, p, s.about.Client); err != nil {
			return err
		}
		s.country = cmp.Or(s.party.Country, s.country)
		s.contacts, err = clients.Representatives(ctx, r.tx, p, s.about.Client)

		return err
	})
}

// signers completes those that somebody chose with those that the two sides usually have. Someone of another company, or of
// a client that the record had before, does not sign.
func (r *request) signers(ctx context.Context, of papers.Of, s sides) (all PaperSigners, err error) {
	all = PaperSigners{Agency: []papers.Signer{}, Client: []papers.Signer{}, Witness: []papers.Signer{}, Colleagues: []PaperColleague{}, Contacts: []clients.Representative{}}
	settings, err := papers.SignSettingsOf(ctx, r.tx, r.tenant())
	if err != nil {
		return all, err
	}
	chosen, agency := []papers.Signer{}, settings.Agency
	all.Wants = settings.Witness
	if of.ID != "" {
		if chosen, err = of.Signers(ctx, r.tx); err != nil {
			return all, err
		}
		said, signs, err := of.Sides(ctx, r.tx)
		if err != nil {
			return all, err
		}
		if said {
			agency, all.Wants = signs, false
		}
	}
	all.AgencySigns = agency
	colleague := func(one companies.Signer) papers.Signer {
		return papers.Signer{Side: papers.Agency, Signer: one.ID, Name: one.Name, Job: one.Position, Email: one.Email, Document: one.Document}
	}
	for _, one := range chosen {
		switch one.Side {
		case papers.Witness:
			all.Witness = append(all.Witness, one)
		case papers.Client:
			if s.party != nil && one.Party == s.party.ID {
				all.Client = append(all.Client, one)
			}
		case papers.Agency:
			if s.company == nil {
				continue
			}
			if at := slices.IndexFunc(s.company.Signers, func(other companies.Signer) bool { return other.ID == one.Signer }); at >= 0 {
				all.Agency = append(all.Agency, colleague(s.company.Signers[at]))
			}
		}
	}
	if s.company != nil {
		all.Company = s.company.Name
		for _, one := range s.company.Signers {
			all.Colleagues = append(all.Colleagues, PaperColleague{one.ID, one.Name, one.Position, one.Expired})
		}
		if len(all.Agency) == 0 && agency {
			for _, one := range s.company.Signing() {
				all.Agency = append(all.Agency, colleague(one))
			}
		}
	}
	all.Document, all.Format = r.documentOf(s.country, clients.Person), r.formatOf(s.country, clients.Person)
	if s.party == nil {
		return all, nil
	}
	if s.knows {
		all.Contacts = append(all.Contacts, s.contacts...)
	}
	if len(all.Client) > 0 {
		return all, nil
	}
	if s.party.Kind == clients.Person { // Who signs for themselves.
		all.Client = append(all.Client, papers.Signer{Side: papers.Client, Party: s.party.ID, Name: s.party.Name, Email: s.party.Email, Document: s.party.Document})
	} else if at := slices.IndexFunc(s.contacts, func(one clients.Representative) bool { return one.Main }); at >= 0 {
		one := s.contacts[at]
		all.Client = append(all.Client, papers.Signer{Side: papers.Client, Party: s.party.ID, Contact: one.ID, Name: one.Name, Job: one.Job, Email: one.Email, Document: one.Document})
	}

	return all, nil
}

// formatOf is how a country writes the document of a person or of a company, or nil.
func (r *request) formatOf(country string, of clients.Kind) *sdk.LegalDocument {
	if pack := r.reg.PackFor(r.who.Principal, country); pack != nil {
		return pack.Document(of)
	}

	return nil
}

// documentOf is the key of the name of a document in a country.
func (r *request) documentOf(country string, of clients.Kind) string {
	if document := r.formatOf(country, of); document != nil {
		return document.Label
	}
	if of == clients.Person {
		return "core.companies.person_document"
	}

	return "core.clients.document"
}

const (
	groupClient = "core.paper.group_client"
	groupAgency = "core.paper.group_agency"
	groupSigns  = "core.paper.group_signatures"
	groupCustom = "core.fields.title"

	// fieldSigns is the place where everyone signs.
	fieldSigns = "paper.signatures"
)

// paperFields are those that the Core has, and those of the module between them.
func (r *request) paperFields(ctx context.Context, res *Resource, id string, s sides, who PaperSigners, used []string) (fields []sdk.PaperField, err error) {
	first := func(all []papers.Signer) papers.Signer {
		if len(all) == 0 {
			return papers.Signer{}
		}

		return all[0]
	}
	home, err := r.country(ctx)
	if err != nil {
		return nil, err
	}

	party, kind := s.party, clients.Organization
	if party == nil {
		party = &clients.Client{}
	} else {
		kind = party.Kind
	}
	address := ""
	if party.Address.Street != "" { // A city alone is no address for a contract.
		address = party.Address.Line()
	}
	signer := first(who.Client)
	for _, one := range []sdk.PaperField{
		{Name: "client.name", Label: "core.paper.client_name", Value: cmp.Or(party.LegalName, party.Name)},
		{Name: "client.trade", Label: "core.paper.client_trade", Value: party.Name},
		{Name: "client.document", Label: "core.paper.client_document", Of: r.documentOf(s.country, kind), Value: party.Document},
		{Name: "client.address", Label: "core.paper.client_address", Value: address},
		{Name: "client.email", Label: "core.paper.client_email", Value: party.Email},
		{Name: "client.phone", Label: "core.paper.client_phone", Value: party.Phone},
		{Name: "client.signer", Label: "core.paper.client_signer", Value: signer.Name, Where: sdk.PaperSigners},
		{Name: "client.signer_position", Label: "core.paper.client_signer_position", Value: signer.Job, Where: sdk.PaperSigners},
		{Name: "client.signer_document", Label: "core.paper.client_signer_document", Of: r.documentOf(s.country, clients.Person), Value: signer.Document, Where: sdk.PaperSigners},
	} {
		one.Group, one.Where = groupClient, cmp.Or(one.Where, sdk.PaperClient)
		if s.party != nil && s.party.Kind == clients.Person && one.Name == "client.signer_position" {
			one.Unused = "core.paper.unused_person"
		}
		fields = append(fields, one)
	}

	company := s.company
	if company == nil {
		company = &companies.Company{Details: companies.Details{Country: home}}
	}
	// Who answers for the agency is in the text also when only the client signs it.
	agency := first(who.Agency).Signer
	if signing := company.Signing(); agency == "" && len(signing) > 0 {
		agency = signing[0].ID
	}
	pack := r.reg.PackFor(r.who.Principal, company.Country)
	seen := map[string]bool{}
	for _, use := range r.usesOf(company, pack, agency) {
		if seen[use.Name] {
			continue
		}
		seen[use.Name] = true
		one := sdk.PaperField{Name: "agency." + use.Name, Group: groupAgency, Value: use.Value, Where: sdk.PaperCompany, Label: "core.companies.use_" + use.Name}
		switch use.Name {
		case "document":
			one.Of = r.documentOf(company.Country, clients.Organization)
		case "signer_document":
			one.Of = r.documentOf(company.Country, clients.Person)
		case "identity_card":
			one.Of = pack.IdentityCard
		}
		fields = append(fields, one)
	}

	fields = append(fields, s.about.Fields...)
	fields = append(fields, sdk.PaperField{Name: fieldSigns, Label: "core.paper.signatures", Group: groupSigns, Block: true, Signs: r.places(s, who), Where: sdk.PaperSigners})

	own, err := r.paperCustom(ctx, res, "record", id, sdk.PaperRecord, true, used)
	if err != nil {
		return nil, err
	}
	of := ""
	if s.party != nil && !s.lead {
		of = s.party.ID
	}
	theirs, err := r.paperCustom(ctx, r.reg.Core("client"), "client", of, sdk.PaperClient, s.knows || s.party == nil, used)

	return slices.Concat(fields, own, theirs), err
}

// usesOf is what a company says in a contract that one person signs. Without anybody, the names are there, empty.
func (r *request) usesOf(company *companies.Company, pack *Pack, signer string) []companies.Use {
	at := slices.IndexFunc(company.Signers, func(one companies.Signer) bool { return one.ID == signer })
	one := companies.Signer{}
	if at >= 0 {
		one = company.Signers[at]
	}
	one.Signs, one.Expired = true, false // Somebody chose them for this one.
	alone := *company
	alone.Signers = []companies.Signer{one}

	return alone.Uses(pack != nil && pack.IdentityCard != "")
}

// paperCustom offers the custom fields of a kind of record. One that only some people see never goes in a text, and of a
// client that the person does not see, only those that the text already uses.
func (r *request) paperCustom(ctx context.Context, res *Resource, prefix, id, where string, knows bool, used []string) (fields []sdk.PaperField, err error) {
	if res == nil || !res.Customs() {
		return nil, nil
	}
	c, err := r.as(res).customs(ctx, res)
	if err != nil {
		return nil, err
	}
	c.seen = slices.DeleteFunc(slices.Clone(c.seen), func(field custom.Field) bool {
		return field.Restricted || !knows && !slices.Contains(used, prefix+"."+field.ID)
	})
	values := map[string][]string{}
	if id != "" && len(c.seen) > 0 {
		found, err := custom.Read(ctx, r.tx, r.tenant(), res.ListKey(), id)
		if err != nil {
			return nil, err
		}
		values = found[id]
		if err := c.lookUp(ctx, values); err != nil {
			return nil, err
		}
	}
	c.who.Locale = r.who.Locale
	for _, field := range c.seen {
		text, err := c.text(field, values[field.ID], true)
		if err != nil {
			return nil, err
		}
		fields = append(fields, sdk.PaperField{Name: prefix + "." + field.ID, Text: field.Name, Group: groupCustom, Value: text, Where: where})
	}

	return fields, nil
}

// places are where each one signs, with the client after the agency, and the witnesses at the end.
func (r *request) places(s sides, who PaperSigners) (places []sdk.PaperSign) {
	said := func(key, value string) string {
		if value == "" {
			return ""
		}
		label, _ := r.Text(key, nil) // Of the Core or of a pack, which checkKeys has seen.

		return label + " " + value
	}
	add := func(one papers.Signer, country, side string) {
		about := slices.DeleteFunc([]string{one.Job, said(r.documentOf(country, clients.Person), one.Document), side}, func(line string) bool { return line == "" })
		places = append(places, sdk.PaperSign{Name: one.Name, About: about})
	}
	for _, one := range who.Agency {
		add(one, s.company.Country, cmp.Or(s.company.LegalName, s.company.Name))
	}
	for _, one := range who.Client {
		side := cmp.Or(s.party.LegalName, s.party.Name)
		if s.party.Kind == clients.Person && one.Name == s.party.Name {
			side = ""
		}
		add(one, s.country, side)
	}
	witness, _ := r.Text("core.paper.witness", nil)
	for _, one := range who.Witness {
		add(one, s.country, witness)
	}

	return places
}

// PaperOf returns the text of a record with the values of its fields, or [sdk.ErrNotFound]. Without an ID, it has what a
// template needs: the fields, without values, and the letterhead.
func PaperOf(ctx context.Context, tx sdk.Tx, res *Resource, id string) (*PaperPage, error) {
	r := tx.(*request)
	s, err := r.sidesOf(ctx, res, id)
	if err != nil {
		return nil, err
	}
	of := r.paperOf(res.Kind, id)
	if s.about.Version > 0 {
		return r.closedPaper(ctx, of, s.about)
	}
	page := &PaperPage{Title: s.about.Title, Code: s.about.Code, State: s.about.State, Edits: r.Can(res.Write) && s.about.Locked == "", Locked: s.about.Locked, Manages: r.who.Principal.CanManageAgency()}
	if id != "" {
		if page.Text, err = of.Read(ctx, r.tx); err != nil {
			return nil, err
		}
	}
	if page.Signers, err = r.signers(ctx, of, s); err != nil {
		return nil, err
	}
	inAgencys, err := r.inAgencys(ctx)
	if err != nil {
		return nil, err
	}
	page.Locale = inAgencys.who.Locale
	if page.Fields, err = inAgencys.paperFields(ctx, res, id, s, page.Signers, sdk.PaperFields(page.Body)); err != nil {
		return nil, err
	}
	if page.Look, err = papers.LookOf(ctx, r.tx, r.tenant()); err != nil {
		return nil, err
	}
	if page.Clause, err = inAgencys.Text("core.paper.clause", map[string]any{"number": "{number}"}); err != nil {
		return nil, err
	}
	if s.party != nil {
		page.Client = r.presentParty(res, s)
	}
	if !page.Edits { // What the others only need to choose.
		page.Signers.Contacts, page.Signers.Colleagues = []clients.Representative{}, []PaperColleague{}
	}

	return page, r.tx.QueryRowContext(ctx, `SELECT display_name FROM core.tenants WHERE id = $1`, r.tenant()).Scan(&page.Agency)
}

func (r *request) presentParty(res *Resource, s sides) *PaperParty {
	edits := s.knows && r.who.Principal.CanEditClients()
	if s.lead {
		edits = r.Can(res.Write)
	}
	one := &PaperParty{ID: s.party.ID, Lead: s.lead, Kind: string(s.party.Kind), Name: s.party.Name, Country: s.country, Edits: edits, Label: r.documentOf(s.country, s.party.Kind), Format: r.formatOf(s.country, s.party.Kind)}
	if edits { // For the others, the fields of the text already have what is theirs to know.
		one.LegalName, one.Document, one.Email, one.Phone, one.Address = s.party.LegalName, s.party.Document, s.party.Email, s.party.Phone, s.party.Address
	}

	return one
}

// changing returns the two sides of a record whose text the person may change.
func (r *request) changing(ctx context.Context, res *Resource, id string) (sides, error) {
	if !r.Can(res.Write) || r.who.Principal.IsPreview {
		return sides{}, sdk.ErrNotFound
	}

	s, err := r.sidesOf(ctx, res, id)
	if err == nil && s.about.Locked != "" {
		err = &sdk.FieldError{Field: "text", Key: s.about.Locked}
	}

	return s, err
}

// SavePaper gives a record the text that somebody wrote after reading that of seen, or below zero to write over any. It answers
// [sdk.Changed] when the text is another one now.
func SavePaper(ctx context.Context, tx sdk.Tx, res *Resource, id, text string, seen int) error {
	r := tx.(*request)
	if _, err := r.changing(ctx, res, id); err != nil {
		return err
	}
	changed, err := r.paperOf(res.Kind, id).Save(ctx, r.tx, r.who.Principal, text, seen)
	if errors.Is(err, papers.ErrChanged) {
		return &sdk.Changed{Key: "core.paper.changed_meanwhile"}
	}
	if err != nil || !changed {
		return err
	}

	return res.Paper.Changed(ctx, r, id, "text")
}

// PaperVersions returns the texts that people saved for a record.
func PaperVersions(ctx context.Context, tx sdk.Tx, res *Resource, id string) ([]papers.Version, error) {
	r := tx.(*request)
	if _, err := r.sidesOf(ctx, res, id); err != nil {
		return nil, err
	}

	return r.paperOf(res.Kind, id).Versions(ctx, r.tx)
}

// PaperModels returns the texts that may take the place of that of a record.
func PaperModels(ctx context.Context, tx sdk.Tx, res *Resource, id string) ([]sdk.PaperModel, error) {
	r := tx.(*request)
	if _, err := r.changing(ctx, res, id); err != nil || res.Paper.Models == nil {
		return nil, err
	}

	return res.Paper.Models(ctx, r)
}

// SaveSigners chooses who signs. A person of the client keeps what somebody wrote about them for the next documents, when
// whoever writes it may change the client.
func SaveSigners(ctx context.Context, tx sdk.Tx, res *Resource, id string, sent []papers.Signer) (invalid []Invalid, err error) {
	r := tx.(*request)
	s, err := r.changing(ctx, res, id)
	if err != nil {
		return nil, err
	}
	of := r.paperOf(res.Kind, id)
	before, err := r.signers(ctx, of, s)
	if err != nil {
		return nil, err
	}
	all, counts := []papers.Signer{}, map[string]int{}
	for _, one := range sent {
		one.Name, one.Job, one.Email, one.Document = strings.TrimSpace(one.Name), strings.TrimSpace(one.Job), strings.TrimSpace(one.Email), strings.TrimSpace(one.Document)
		at := one.Side + "." + string(rune('0'+min(counts[one.Side], 9)))
		counts[one.Side]++
		refuse := func(field, key string) { invalid = append(invalid, Invalid{Field: at + "." + field, Key: key}) }
		switch one.Side {
		case papers.Agency:
			if s.company == nil || !slices.ContainsFunc(s.company.Signers, func(other companies.Signer) bool { return other.ID == one.Signer }) {
				return nil, &sdk.FieldError{Field: "signers", Key: "core.form.choose"}
			}
			all = append(all, papers.Signer{Side: papers.Agency, Signer: one.Signer})

			continue
		case papers.Client:
			if s.party == nil || one.Contact != "" && !slices.ContainsFunc(s.contacts, func(other clients.Representative) bool { return other.ID == one.Contact }) {
				return nil, &sdk.FieldError{Field: "signers", Key: "core.form.choose"}
			}
			one.Party = s.party.ID
		case papers.Witness:
			one.Contact = ""
		default:
			return nil, sdk.ErrNotFound
		}
		one.Signer = ""
		if one.Name == "" {
			refuse("name", "core.form.required")
		}
		for name, text := range map[string]string{"name": one.Name, "job": one.Job} {
			if len([]rune(text)) > clients.MaxAddress {
				refuse(name, "core.form.too_long")
				invalid[len(invalid)-1].Values = map[string]any{"max": clients.MaxAddress}
			}
		}
		if one.Email != "" {
			if problem := checkContact(sdk.FieldEmail, one.Email); problem != "" || len(one.Email) > 254 {
				refuse("email", "core.form.email")
			}
		}
		if problem := r.personalNumber(s.country, &one, before); problem != "" {
			refuse("document", problem)
		}
		all = append(all, one)
	}
	if counts[papers.Agency] > papers.MaxSigners || counts[papers.Client] > papers.MaxSigners || counts[papers.Witness] > papers.MaxWitnesses {
		return nil, &sdk.FieldError{Field: "signers", Key: "core.form.choose"}
	}
	if len(invalid) > 0 {
		return invalid, nil
	}
	if err := of.SaveSigners(ctx, r.tx, r.who.Principal, all); err != nil {
		return nil, err
	}
	if s.knows && !s.lead && r.who.Principal.CanEditClients() {
		for _, one := range all {
			if one.Contact == "" {
				continue
			}
			kind := ""
			if pack := r.reg.PackFor(r.who.Principal, s.country); pack != nil && pack.Document(clients.Person) != nil {
				kind = pack.Document(clients.Person).Kind()
			}
			now := clients.Representative{ID: one.Contact, Job: one.Job, Document: one.Document}
			if err := clients.SaveRepresentative(ctx, r.tx, r.who.Principal, s.party.ID, s.country, now, kind, r.who.IP); err != nil {
				return nil, err
			}
		}
	}

	return nil, res.Paper.Changed(ctx, r, id, "signers")
}

// personalNumber checks the document of who signs, and writes it as its country does. One that was already there may stay.
func (r *request) personalNumber(country string, one *papers.Signer, before PaperSigners) (problem string) {
	if sdk.NumberKey(one.Document) == "" {
		one.Document = ""

		return ""
	}
	pack := r.reg.PackFor(r.who.Principal, country)
	if pack == nil || pack.Document(clients.Person) == nil {
		if len([]rune(one.Document)) > maxNumber {
			return "core.paper.document_long"
		}

		return ""
	}
	document := pack.Document(clients.Person)
	written, right := document.Check(one.Document)
	if right {
		one.Document = written

		return ""
	}
	for _, other := range slices.Concat(before.Client, before.Witness) {
		if sdk.NumberKey(other.Document) == sdk.NumberKey(one.Document) {
			return ""
		}
	}

	return document.Label + "_wrong"
}

// PartyChange is what somebody wrote about the client of a text, to complete it. Nil, as an empty text arrives, leaves it as
// it is.
type PartyChange struct {
	Kind      *string          `json:"kind"`
	Name      *string          `json:"name"`
	LegalName *string          `json:"legalName"`
	Country   *string          `json:"country"`
	Document  *string          `json:"document"`
	Email     *string          `json:"email"`
	Phone     *string          `json:"phone"`
	Address   *clients.Address `json:"address"`
}

// SaveParty completes the client of a text, or who is not one yet, in their own registration.
func SaveParty(ctx context.Context, tx sdk.Tx, res *Resource, id string, change PartyChange) (invalid []Invalid, err error) {
	r := tx.(*request)
	s, err := r.changing(ctx, res, id)
	if err != nil {
		return nil, err
	}
	if s.party == nil || !r.presentParty(res, s).Edits {
		return nil, sdk.ErrNotFound
	}
	p := r.who.Principal
	before := s.party
	if !s.lead { // With its tags and groups, which stay.
		if before, err = clients.Get(ctx, r.tx, p, s.party.ID); err != nil {
			return nil, err
		}
	}
	now := before.Params
	for from, to := range map[*string]*string{change.Name: &now.Name, change.LegalName: &now.LegalName, change.Country: &now.Country, change.Document: &now.Document, change.Email: &now.Email, change.Phone: &now.Phone} {
		if from != nil {
			*to = strings.TrimSpace(*from)
		}
	}
	if change.Kind != nil && (*change.Kind == string(clients.Person) || *change.Kind == string(clients.Organization)) {
		now.Kind = clients.Kind(*change.Kind)
	}
	if change.Address != nil {
		now.Address = *change.Address
	}
	if now.Country == "" && (change.Document != nil || change.Address != nil) { // The one whose names the person has just read.
		now.Country = s.country
	}
	refuse := func(field, key string) { invalid = append(invalid, Invalid{Field: field, Key: key}) }
	if now.Name == "" {
		refuse("name", "core.form.required")
	}
	if now.Country != "" && !slices.Contains(clients.Countries, now.Country) {
		refuse("country", "core.form.choose")
	}
	if now.Email != "" && now.Email != before.Email && checkContact(sdk.FieldEmail, now.Email) != "" {
		refuse("email", "core.form.email")
	}
	if now.Phone != "" && now.Phone != before.Phone && checkContact(sdk.FieldPhone, now.Phone) != "" {
		refuse("phone", "core.form.phone")
	}
	at := now.Address
	for name, text := range map[string]string{
		"name": now.Name, "legalName": now.LegalName, "document": now.Document, "street": at.Street, "number": at.Number, "extra": at.Extra, "district": at.District, "city": at.City, "region": at.Region, "postalCode": at.PostalCode,
	} {
		if len([]rune(text)) > clients.MaxAddress {
			invalid = append(invalid, Invalid{name, "core.form.too_long", map[string]any{"max": clients.MaxAddress}})
		}
	}
	if invalid = append(invalid, r.reg.CheckNumbers(p, &now, &before.Params)...); len(invalid) > 0 {
		return invalid, nil
	}
	if s.lead {
		return nil, clients.UpdateLead(ctx, r.tx, p, before.ID, now, r.who.IP)
	}

	return nil, clients.Update(ctx, r.tx, p, before.ID, now, r.who.IP)
}

func (r *request) Signers(ctx context.Context, kind, id string) ([]sdk.Signatory, error) {
	res := r.reg.byKey(r.entity(kind))
	if res == nil {
		return nil, fmt.Errorf("modules: %s has no records %q", r.module, kind)
	}
	who, err := PeopleOf(ctx, r, res, id)
	all := []sdk.Signatory{}
	for _, one := range who {
		all = append(all, sdk.Signatory{Side: one.Side, Name: one.Name, For: one.For})
	}

	return all, err
}

func (r *request) TakeLead(ctx context.Context, id string) (bool, error) {
	return clients.TakeLead(ctx, r.tx, r.who.Principal, id, r.who.IP)
}

// Leads lists who is not a client yet.
func (r *request) Leads(ctx context.Context) ([]sdk.Client, error) {
	if !r.who.Principal.CanSeeClients() {
		return nil, nil
	}
	rows, err := r.tx.QueryContext(ctx, selectClients+` AND p.status = 'active' AND pr.lead ORDER BY LOWER(p.display_name), p.id`, r.tenant())

	return sdk.Collect(rows, err, scanClient)
}

func (r *request) AddLead(ctx context.Context, who sdk.Prospect) (string, error) {
	params := clients.Params{Kind: clients.Organization, Name: strings.TrimSpace(who.Name), Email: strings.TrimSpace(who.Email), Document: strings.TrimSpace(who.Document)}
	if params.Email != "" && checkContact(sdk.FieldEmail, params.Email) != "" {
		return "", &sdk.FieldError{Field: "email", Key: "core.form.email"}
	}
	home, err := r.country(ctx)
	if err != nil {
		return "", err
	}
	params.Country = home
	if sdk.NumberKey(params.Document) != "" {
		if err := FromFile(ctx, r, &params); err != nil {
			return "", err
		}
		if pack := r.reg.PackFor(r.who.Principal, home); pack != nil && len(pack.Documents) > 0 && params.DocumentKind == "" {
			return "", &sdk.FieldError{Field: "document", Key: "core.leads.document_wrong"}
		}
		same, err := clients.SameDocument(ctx, r.tx, r.who.Principal, params.Document)
		if err != nil {
			return "", err
		}
		if same != "" {
			// Only who sees that client learns that it exists.
			known, err := r.ClientsByID(ctx, same)
			if err != nil {
				return "", err
			}
			if one := known[same]; one.Href != "" {
				return "", &sdk.FieldError{Field: "document", Key: "core.leads.is_client", Values: map[string]any{"name": one.Name}}
			}
		}
	}

	return clients.CreateLead(ctx, r.tx, r.who.Principal, params, r.who.IP)
}

func (r *request) DropLead(ctx context.Context, ids ...string) error {
	return clients.DropLeads(ctx, r.tx, r.who.Principal, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })...)
}

// withPaper gives the text of a template what its editor needs.
func (r *request) withPaper(ctx context.Context, res *Resource, fields []sdk.Field) ([]sdk.Field, error) {
	at := slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Kind == sdk.FieldPaper })
	if at < 0 {
		return fields, nil
	}
	page, err := PaperOf(ctx, r, res, "")
	if err != nil {
		return nil, err
	}
	fields = slices.Clone(fields)
	fields[at].Source = "/app/" + res.Path // Of the records whose data the preview may have.
	fields[at].Paper = &sdk.PaperForm{Fields: page.Fields, Look: page.Look, Agency: page.Agency, Clause: page.Clause, Locale: page.Locale}

	return fields, nil
}

// PaperLetter is the text of a record ready for the paper, in the language of the agency.
func PaperLetter(ctx context.Context, tx sdk.Tx, res *Resource, id string) (*paper.Letter, error) {
	page, err := PaperOf(ctx, tx, res, id)
	if err != nil {
		return nil, err
	}

	return LetterOf(ctx, tx, page)
}

// LetterOf is a page of [PaperOf] ready for the paper.
func LetterOf(ctx context.Context, tx sdk.Tx, page *PaperPage) (*paper.Letter, error) {
	r, err := tx.(*request).inAgencys(ctx)
	if err != nil {
		return nil, err
	}
	look := page.Look
	letter := &paper.Letter{
		Sheet: paper.Sheet{Agency: page.Agency, Lang: page.Locale, Made: time.Now()},
		Title: page.Title, Code: page.Code, Body: page.Body, Fields: map[string]paper.Filled{},
		Place: look.Place, EveryPage: look.EveryPage, Justified: look.Justified, Footer: look.Footer, Numbers: look.Numbers, Clause: page.Clause,
	}
	if letter.Page, err = r.Text("core.records.paper_page", map[string]any{"page": "{page}", "pages": "{pages}"}); err != nil {
		return nil, err
	}
	if page.State != "" {
		if letter.State, err = r.Text(page.State, nil); err != nil {
			return nil, err
		}
	}
	for _, field := range page.Fields {
		name := field.Text
		if name == "" {
			values := map[string]any{}
			if field.Of != "" {
				if values["name"], err = r.Text(field.Of, nil); err != nil {
					return nil, err
				}
			}
			if name, err = r.Text(field.Label, values); err != nil {
				return nil, err
			}
		}
		letter.Fields[field.Name] = paper.Filled{PaperField: field, Name: name}
	}
	letter.Logo, letter.Symbol, err = papers.Images(ctx, r.tx, r.tenant())

	return letter, err
}
