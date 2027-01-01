package modules

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/companies"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the text of a record needs from the registry to be signed (EM-108). The steps are in the package
// signings.

// signPlaces are where people sign in any country.
var signPlaces = []string{"paper", "service", "other"}

var placeRe = regexp.MustCompile(`^[a-z]{2,20}$`)

func (r *request) SignPlaces() []sdk.Option {
	places := []sdk.Option{}
	for _, place := range signPlaces {
		places = append(places, sdk.Option{Value: place, Label: r.SignPlace(place)})
	}
	for _, pack := range r.reg.Packs(r.who.Principal) {
		for _, place := range pack.SignPlaces {
			// The last one is for whatever has no name.
			places = slices.Insert(places, len(places)-1, sdk.Option{Value: place, Label: r.SignPlace(place)})
		}
	}

	return places
}

// SignPlace also knows the places of packs that the agency turned off, because a signature stays.
func (r *request) SignPlace(place string) string {
	if place == sdk.SignSeveral || place == papers.ByLink || place == papers.BySystem || slices.Contains(signPlaces, place) {
		return "core.signing.place_" + place
	}
	for _, pack := range r.reg.packs {
		if slices.Contains(pack.SignPlaces, place) {
			return pack.ID + ".sign." + place
		}
	}

	return "core.signing.place_other"
}

func (r *request) MayRelease(ctx context.Context, ended string) (bool, error) {
	if !r.who.Principal.IsOwner() || r.who.Principal.IsPreview {
		return false, nil
	}

	return papers.MayGo(ctx, r.tx, r.tenant(), ended)
}

func (r *request) ReleaseSigned(ctx context.Context, kind, id, ended string) error {
	if may, err := r.MayRelease(ctx, ended); err != nil || !may {
		return cmp.Or(err, sdk.ErrNotFound)
	}

	return r.paperOf(kind, id).Release(ctx, r.tx, r.who.Principal, ended)
}

// AfterSigner runs fn as the agency, for who signs a record by themselves: they have a link or a turn, which the caller has
// checked, and maybe no account. The module hears of it from the Core, and never from them. member is who sent the record,
// who may have left since. tx is of the system (EM-111).
func (r *Registry) AfterSigner(ctx context.Context, tx *sql.Tx, tenant, member, ip string, res *Resource, fn func(tx sdk.Tx) error) error {
	return r.asAgency(ctx, tx, tenant, member, "", ip, res, func(run *request) error {
		if err := fn(run); err != nil {
			return err
		}

		return run.leave(ctx)
	})
}

// asAgency runs fn with everything that a module lets the agency do, in the name of a member, for somebody outside whom the
// caller has checked. Without a language, it is that of the agency. tx is of the system.
func (r *Registry) asAgency(ctx context.Context, tx *sql.Tx, tenant, member, language, ip string, res *Resource, fn func(run *request) error) error {
	on, err := r.enabled(ctx, tx, tenant)
	if err != nil {
		return err
	}
	m, ok := r.find(res.Module)
	if !ok || !slices.Contains(on, res.Module) {
		return sdk.ErrNotFound
	}
	p := &auth.Principal{TenantID: tenant, MembershipID: member, ActorType: sdk.ActorAgencyMember, DataScope: auth.DataScope(sdk.DataScopeAll), Permissions: map[string]struct{}{}}
	for _, key := range m.manifest.Permissions.Agency {
		p.Permissions[key] = struct{}{}
	}
	locale := ""
	if err := tx.QueryRowContext(ctx, `
		SELECT m.user_id::text, t.default_locale FROM core.memberships m JOIN core.tenants t ON t.id = m.tenant_id WHERE m.tenant_id = $1 AND m.id = $2`, tenant, member).Scan(&p.UserID, &locale); err != nil {
		return err
	}
	run := r.inside(tx, Who{Principal: p, Locale: cmp.Or(language, locale), IP: ip}, res.Module)
	run.chore = true

	return rls.AsPerson(ctx, tx, p.ToTenantContext(), func() error { return fn(run) })
}

// PeopleOf returns who signs a record: those of the agency, of the client, and the witnesses.
func PeopleOf(ctx context.Context, tx sdk.Tx, res *Resource, id string) ([]papers.Person, error) {
	r := tx.(*request)
	s, err := r.sidesOf(ctx, res, id)
	if err != nil {
		return nil, err
	}
	who, err := r.signers(ctx, r.paperOf(res.Kind, id), s)
	all := []papers.Person{}
	for _, one := range slices.Concat(who.Agency, who.Client, who.Witness) {
		person := papers.Person{Side: one.Side, Name: one.Name, Job: one.Job, Email: one.Email, Document: one.Document}
		switch {
		case one.Side == papers.Agency && s.company != nil:
			person.For = cmp.Or(s.company.LegalName, s.company.Name)
			if at := slices.IndexFunc(s.company.Signers, func(other companies.Signer) bool { return other.ID == one.Signer }); at >= 0 && !s.company.Signers[at].Gone {
				person.Member = s.company.Signers[at].Member
			}
		case one.Side == papers.Client && s.party != nil && one.Name != s.party.Name:
			person.For = cmp.Or(s.party.LegalName, s.party.Name)
		}
		all = append(all, person)
	}

	return all, err
}

// Keep writes a page as a version keeps it: what is in the document, and nothing that somebody would use to change it.
func (page PaperPage) Keep() ([]byte, error) {
	page.Client, page.Edits, page.Manages, page.Look.Logo, page.Look.Keep = nil, false, false, "", 0
	page.Signers.Contacts, page.Signers.Colleagues, page.Signers.Format = []clients.Representative{}, []PaperColleague{}, nil

	return json.Marshal(page)
}

// closedPaper is the text as it was on the day when somebody prepared it to sign, whatever changed in the registrations.
func (r *request) closedPaper(ctx context.Context, of papers.Of, about *sdk.PaperAbout) (*PaperPage, error) {
	kept, err := of.Page(ctx, r.tx, about.Version)
	if err != nil {
		return nil, err
	}
	page := &PaperPage{}
	if err := json.Unmarshal(kept, page); err != nil {
		return nil, fmt.Errorf("modules: read a version of a text: %w", err)
	}
	now, err := papers.LookOf(ctx, r.tx, r.tenant())
	page.State, page.Locked, page.Version, page.Look.Logo = about.State, about.Locked, about.Version, now.Logo

	return page, err
}

// SignedPaper returns the PDF of a version, always the same file. Number zero is the one that the record has now, and the file
// is nil for a record whose text nobody closed.
func SignedPaper(ctx context.Context, tx sdk.Tx, res *Resource, id string, number int) (code string, file []byte, err error) {
	r := tx.(*request)
	if res.Paper == nil || !res.Paper.Sees(r) {
		return "", nil, sdk.ErrNotFound
	}
	about, err := res.Paper.About(ctx, r, id)
	if err != nil {
		return "", nil, err
	}
	if number = cmp.Or(number, about.Version); number == 0 {
		return about.Code, nil, nil
	}
	file, err = r.paperOf(res.Kind, id).File(ctx, r.tx, number)

	return about.Code, file, err
}

// InLanguage is the text of a key in the language of a document.
func InLanguage(tx sdk.Tx, locale, key string, values map[string]any) (string, error) {
	return tx.(*request).reg.texts.Translate(locale, key, values)
}
