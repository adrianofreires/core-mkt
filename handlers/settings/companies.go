package settings

import (
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	clientpages "github.com/adrianofreires/core-mkt/handlers/clients"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/companies"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// listed is a company in the list, without the personal data of who signs for it.
type listed struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	LegalName string `json:"legalName"`
	Document  string `json:"document"`
	// Label is the key of the name of the document.
	Label    string `json:"label"`
	Default  bool   `json:"default"`
	Archived bool   `json:"archived"`
	// Missing is how much of what a contract may need nobody wrote.
	Missing int      `json:"missing"`
	Signing []string `json:"signing"`
}

// Companies lists those of the agency. Most agencies have one, whose form is then the page itself.
func Companies(r *web.Request) *web.Response {
	principal, all, err := companiesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	switch len(all) {
	case 0:
		return showCompany(r, principal, nil, false)
	case 1:
		return showCompany(r, principal, &all[0], false)
	}
	lines := make([]listed, len(all))
	for i, one := range all {
		lines[i] = listed{
			ID: one.ID, Name: one.Name, LegalName: one.LegalName, Document: one.Document, Label: "core.clients.document",
			Default: one.Default, Archived: one.Archived, Missing: one.Missing(), Signing: []string{},
		}
		if pack := services.From(r.Context()).Modules.PackFor(principal, one.Country); pack != nil {
			if document := pack.Document(clients.Organization); document != nil {
				lines[i].Label = document.Label
			}
		}
		for _, signer := range one.Signing() {
			lines[i].Signing = append(lines[i].Signing, signer.Name)
		}
	}

	return page.Settings(r, "SettingsCompanies", "core.settings.companies", inertia.Props{"companies": lines})
}

// CreateCompany has the form of a new company.
func CreateCompany(r *web.Request) *web.Response {
	principal, all, err := companiesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return showCompany(r, principal, nil, len(all) > 0)
}

// Company has the form of a company, and who answers for it.
func Company(r *web.Request) *web.Response {
	principal, all, err := companiesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(all, func(c companies.Company) bool { return c.ID == r.PathValue("company") })
	if at < 0 {
		return web.Abort(http.StatusNotFound)
	}

	return showCompany(r, principal, &all[at], len(all) > 1)
}

func companiesOf(r *web.Request) (*auth.Principal, []companies.Company, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return nil, nil, err
	}
	all, err := companyStore(r).List(r, principal)

	return principal, all, err
}

// showCompany has the form of a company, or of a new one. listed says that there is a list to go back to.
func showCompany(r *web.Request, p *auth.Principal, one *companies.Company, listed bool) *web.Response {
	agency, err := store(r).Agency(r, p)
	if err != nil {
		return web.Fail(err)
	}
	packs, err := clientpages.PacksOf(r)
	if err != nil {
		return web.Fail(err)
	}
	team, err := companyStore(r).Team(r, p)
	if err != nil {
		return web.Fail(err)
	}
	registry, uses := services.From(r.Context()).Modules, []companies.Use{}
	start := map[string]string{"name": "", "country": registry.Home(p, agency.Country)}
	if one != nil {
		pack := registry.PackFor(p, one.Country)
		uses = one.Uses(pack != nil && pack.IdentityCard != "")
	} else if !listed {
		start["name"] = agency.Name
	}

	return page.Settings(r, "SettingsCompany", "core.settings.companies", inertia.Props{
		"company": one, "listed": listed, "start": start, "uses": uses, "team": append([]companies.Colleague{}, team...),
		"packs": packs, "countries": clients.Countries, "maxRecords": companies.MaxRecords,
	})
}

func companyStore(r *web.Request) *companies.Store { return companies.NewStore(db.From(r).Pool()) }

func companyInput(r *web.Request) (companies.Details, error) {
	var fields companies.Details
	at := &fields.Address
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Name, rule.Max(companies.MaxName)),
		rule.Field(&fields.LegalName, rule.Max(companies.MaxName)),
		rule.Field(&fields.Country, rule.In(clients.Countries...)),
		rule.Field(&fields.Document, rule.Max(companies.MaxDocument)),
		rule.Field(&fields.Email, rule.Email, rule.Max(companies.MaxEmail)),
		rule.Field(&fields.Phone, rule.Max(companies.MaxPhone)),
		rule.Field(&at.Street, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Number, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Extra, rule.Max(clients.MaxAddress)),
		rule.Field(&at.District, rule.Max(clients.MaxAddress)),
		rule.Field(&at.City, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Region, rule.Max(clients.MaxAddress)),
		rule.Field(&at.PostalCode, rule.Max(clients.MaxAddress)),
	)

	return fields, err
}

// checkCompany writes the numbers of a company as its country does, and refuses one that does not check.
func checkCompany(r *web.Request, p *auth.Principal, now, before *companies.Details) error {
	numbers := func(d *companies.Details) *clients.Params {
		if d == nil {
			return nil
		}

		return &clients.Params{Kind: clients.Organization, Country: d.Country, Document: d.Document, Address: d.Address}
	}
	checked := numbers(now)
	if invalid := services.From(r.Context()).Modules.CheckNumbers(p, checked, numbers(before)); len(invalid) > 0 {
		return records.Refused(invalid)
	}
	now.Document, now.Address = checked.Document, checked.Address

	return nil
}

// StoreCompany adds a company.
func StoreCompany(r *web.Request) *web.Response {
	fields, err := companyInput(r)
	if err != nil {
		return web.Fail(err)
	}
	principal, all, err := companiesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := checkCompany(r, principal, &fields, nil); err != nil {
		return records.Failure(r, err)
	}
	id := ""
	if failed := try(r, func(p *auth.Principal) (err error) {
		id, err = companyStore(r).Create(r, p, fields, r.IP())

		return err
	}); failed != nil {
		return failed
	}
	path := page.CompaniesPath
	if len(all) > 0 {
		path += "/" + id
	}

	return form.Done(r, path, "core.companies.created", nil)
}

// UpdateCompany changes a company.
func UpdateCompany(r *web.Request) *web.Response {
	fields, err := companyInput(r)
	if err != nil {
		return web.Fail(err)
	}

	return changeCompany(r, "core.companies.saved", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		if err := checkCompany(r, p, &fields, &one.Details); err != nil {
			return err
		}

		return store.Update(r, p, one.ID, fields, r.IP())
	})
}

// changeCompany runs fn on the company of the route and goes back to its page.
func changeCompany(r *web.Request, done string, fn func(*companies.Store, *auth.Principal, *companies.Company) error) *web.Response {
	principal, all, err := companiesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(all, func(c companies.Company) bool { return c.ID == r.PathValue("company") })
	if at < 0 {
		return web.Abort(http.StatusNotFound)
	}
	path := page.CompaniesPath
	if len(all) > 1 {
		path += "/" + all[at].ID
	}
	if failed := try(r, func(*auth.Principal) error { return fn(companyStore(r), principal, &all[at]) }); failed != nil {
		return failed
	}

	return form.Done(r, path, done, nil)
}

// ChooseCompany makes a company the one that a new contract comes with.
func ChooseCompany(r *web.Request) *web.Response {
	return changeCompany(r, "core.companies.default_changed", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		return store.SetDefault(r, p, one.ID, r.IP())
	})
}

// ArchiveCompany takes a company out of the choices.
func ArchiveCompany(r *web.Request) *web.Response {
	return changeCompany(r, "core.companies.archived", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		return store.SetArchived(r, p, one.ID, true, r.IP())
	})
}

// RestoreCompany brings an archived company back.
func RestoreCompany(r *web.Request) *web.Response {
	return changeCompany(r, "core.companies.restored", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		return store.SetArchived(r, p, one.ID, false, r.IP())
	})
}

// StoreSigner adds someone who answers for a company, and UpdateSigner changes what the agency knows about them.
func StoreSigner(r *web.Request) *web.Response { return saveSigner(r, "") }

// UpdateSigner is [StoreSigner] for someone who is already there.
func UpdateSigner(r *web.Request) *web.Response {
	if !sdk.IsID(r.PathValue("signer")) {
		return web.Abort(http.StatusNotFound)
	}

	return saveSigner(r, r.PathValue("signer"))
}

func saveSigner(r *web.Request, id string) *web.Response {
	var fields companies.SignerDetails
	if err := r.ValidateInto(&fields,
		rule.Field(&fields.Name, rule.Required, rule.Max(companies.MaxName)),
		rule.Field(&fields.Position, rule.Max(companies.MaxText)),
		rule.Field(&fields.Email, rule.Email, rule.Max(companies.MaxEmail)),
		rule.Field(&fields.Document, rule.Max(companies.MaxDocument)),
		rule.Field(&fields.IdentityCard, rule.Max(companies.MaxDocument)),
		rule.Field(&fields.IdentityIssuer, rule.Max(companies.MaxDocument)),
		rule.Field(&fields.Nationality, rule.Max(companies.MaxText)),
		rule.Field(&fields.MaritalStatus, rule.Max(companies.MaxText)),
		rule.Field(&fields.Profession, rule.Max(companies.MaxText)),
		rule.Field(&fields.Address, rule.Max(companies.MaxHome)),
	); err != nil {
		return web.Fail(err)
	}

	return changeCompany(r, "core.companies.signer_saved", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		now := &clients.Params{Kind: clients.Person, Country: one.Country, Document: fields.Document}
		var before *clients.Params
		if at := slices.IndexFunc(one.Signers, func(s companies.Signer) bool { return s.ID == id }); at >= 0 {
			before = &clients.Params{Document: one.Signers[at].Document}
		}
		if invalid := services.From(r.Context()).Modules.CheckNumbers(p, now, before); len(invalid) > 0 {
			return records.Refused(invalid)
		}
		fields.Document = now.Document

		return store.SaveSigner(r, p, one.ID, id, fields, r.IP())
	})
}

// DestroySigner deletes what the agency knows about whoever answers for a company.
func DestroySigner(r *web.Request) *web.Response {
	return changeCompany(r, "core.companies.signer_removed", func(store *companies.Store, p *auth.Principal, one *companies.Company) error {
		return store.RemoveSigner(r, p, one.ID, r.PathValue("signer"), r.IP())
	})
}
