package portal

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/brand"
	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	corebrand "github.com/adrianofreires/core-mkt/internal/core/brand"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	corefiles "github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has every file that a contact sees, on one page (EM-116). The page opens nothing: a file is there only because
// the contact reaches it on another page, and its address is the one of that page, which checks everything again.

const (
	filesTexts  = "core.portal_files."
	brandSource = "brand"
	filesAtHome = 3
	mostPlaces  = 100
)

// shelved is a file of that page.
type shelved struct {
	file
	Open string `json:"open"`
	// Of is the name of the record, At where it is, and Source its kind.
	Of     string `json:"of"`
	Page   string `json:"page"`
	Source string `json:"source"`
	// Mark is what happened to the version that has it: turn, waits, changes, approved, or old.
	Mark string `json:"mark,omitempty"`
}

// source is a place where files come from. Name and One are keys of texts.
type source struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	One   string `json:"one"`
	// Texts is the prefix of the texts of a kind with approvals.
	Texts string `json:"texts,omitempty"`
}

// destination is a record that takes files from the client.
type destination struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Items []spot `json:"items"`
	More  bool   `json:"more"`
}

type spot struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// shelf is what the contact reaches.
type shelf struct {
	places   []corefiles.Place
	lent     []corefiles.Lent
	sources  []source
	answered map[string]*modules.Resource
	takes    []*modules.Resource
}

// hasFiles reports whether the page exists for a contact, who reaches these kinds of records.
func hasFiles(p *auth.Principal, approvals, works []*modules.Resource) bool {
	return p.SeesArea(auth.AreaBrand) || len(approvals) > 0 || slices.ContainsFunc(works, func(res *modules.Resource) bool { return res.Portal.Exchanges() })
}

// shelfOf finds the records with files, each one as the contact.
func shelfOf(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, view *brand.View) (*shelf, error) {
	reg, store := registry(r), files.StoreOf(r)
	s := &shelf{answered: map[string]*modules.Resource{}}
	works, err := reg.InPortal(ctx, tx, who)
	if err != nil {
		return nil, err
	}
	approvals, err := reg.AllAnswered(ctx, tx, who)
	if err != nil {
		return nil, err
	}
	if !hasFiles(who.Principal, approvals, works) {
		return nil, sdk.ErrNotFound
	}
	for _, res := range works {
		if !res.Portal.Exchanges() {
			continue
		}
		s.takes = append(s.takes, res)
		s.sources = append(s.sources, source{Value: res.Portal.Path, Name: res.Key(res.Module, "portal_title"), One: res.Key(res.Module, "one")})
		ids, err := store.Shown(ctx, tx, who, res.ListKey())
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			continue
		}
		list, err := reg.ListOut(ctx, tx, who, res, sdk.PortalQuery{IDs: ids, Every: true, Limit: len(ids)})
		if err != nil {
			return nil, err
		}
		for _, item := range list.Items {
			s.places = append(s.places, corefiles.Place{Source: res.Portal.Path, Key: res.ListKey(), Record: item.ID, Title: item.Title})
		}
	}
	for _, res := range approvals {
		path := res.Review.Client.Path
		s.answered[path] = res
		s.sources = append(s.sources, source{Value: path, Name: res.Key(res.Module, "portal_title"), One: res.Key(res.Module, "one"), Texts: res.Key(res.Module, "")})
		went, err := theirs(r).Went(ctx, tx, who, res)
		if err != nil {
			return nil, err
		}
		for _, one := range went {
			s.lent = append(s.lent, corefiles.Lent{Place: corefiles.Place{Source: path, Key: res.ListKey(), Record: one.Record, Title: one.Title}, ID: one.File, At: one.At})
		}
	}
	if view == nil {
		return s, nil
	}
	s.sources = append(s.sources, source{Value: brandSource, Name: "core.client_brand.tab", One: "core.client_brand.tab"})
	names, places := map[corebrand.Section]string{}, view.Brand.Places()
	for _, one := range view.Files.Files {
		section := places[one.ID]
		if names[section] == "" {
			if names[section], err = form.Text(r, "core.client_brand."+string(section), nil); err != nil {
				return nil, err
			}
		}
		s.lent = append(s.lent, corefiles.Lent{Place: corefiles.Place{Source: brandSource, Key: clients.BrandKey, Record: view.Files.ID, Title: names[section]}, ID: one.ID})
	}

	return s, nil
}

// put writes the files as the page shows them.
func (s *shelf) put(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, rules portal.Rules, found []corefiles.OnShelf) ([]shelved, error) {
	list, versions := []shelved{}, map[string]map[string]string{}
	for _, f := range found {
		if s.answered[f.Source] != nil {
			if versions[f.Source] == nil {
				versions[f.Source] = map[string]string{}
			}
			versions[f.Source][f.ID] = f.Place.Record
		}
	}
	marks := map[string]string{}
	for path, of := range versions {
		some, err := theirs(r).Marks(ctx, tx, who, s.answered[path], of)
		if err != nil {
			return nil, err
		}
		for id, mark := range some {
			marks[id] = mark
		}
	}
	for _, f := range found {
		one := shelved{
			file: fileOf(f.File, rules), Of: f.Title, Source: f.Source, Mark: marks[f.ID],
			Page: Path + "/" + f.Source + "/" + f.Place.Record, Open: FilesPath + "/" + f.ID + "/open?save",
		}
		switch {
		case f.Source == brandSource:
			one.Page, one.Open = brand.PortalPath, brand.PortalPath+"/files/"+f.ID+"/open?save"
		case s.answered[f.Source] != nil:
			one.Open = one.Page + "/files/" + f.ID + "/open?download"
		}
		list = append(list, one)
	}

	return list, nil
}

// brandOf is the brand that the contact sees, or nil.
func brandOf(r *web.Request) (*brand.View, error) {
	who, err := whoOf(r)
	if err != nil || !who.Principal.SeesArea(auth.AreaBrand) {
		return nil, err
	}

	return brand.Theirs(r)
}

// Files is the page.
func Files(r *web.Request) *web.Response {
	asked := r.URL.Query()
	q := corefiles.ShelfQuery{
		Search: strings.TrimSpace(plain(new(asked.Get("search")))), Source: asked.Get("from"), Kind: asked.Get("kind"), By: asked.Get("by"), After: asked.Get("after"), Limit: perPage,
	}
	if utf8.RuneCountInString(q.Search) > maxSearch {
		q.Search = string([]rune(q.Search)[:maxSearch])
	}
	if q.After != "" && !sdk.IsID(q.After) || q.Kind != "" && !slices.Contains(corefiles.ShelfKinds, q.Kind) || q.By != "" && q.By != "client" && q.By != "agency" {
		return Missing(r)
	}
	view, err := brandOf(r)
	if err != nil {
		return failed(r, err)
	}
	props := inertia.Props{"sending": nil, "asked": map[string]string{"search": q.Search, "from": q.Source, "kind": q.Kind, "by": q.By, "after": q.After}}
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		s, err := shelfOf(ctx, tx, r, who, view)
		if err != nil {
			return err
		}
		if q.Source != "" && !slices.ContainsFunc(s.sources, func(one source) bool { return one.Value == q.Source }) {
			return sdk.ErrNotFound
		}
		rules, err := portal.RulesOf(ctx, tx, who.Principal.TenantID)
		if err != nil {
			return err
		}
		store := files.StoreOf(r)
		found, err := store.OnShelf(ctx, tx, who, s.places, s.lent, q)
		if err != nil {
			return err
		}
		list, err := s.put(ctx, tx, r, who, rules, found.Files)
		if err != nil {
			return err
		}
		pending, err := s.put(ctx, tx, r, who, rules, found.Pending)
		if err != nil {
			return err
		}
		props["files"] = map[string]any{
			"list": list, "more": found.More, "pending": pending, "sources": s.sources, "both": found.Mine && found.Ours,
			"some": len(found.Sources) > 0, "has": found.Sources,
			"kinds": slices.DeleteFunc(slices.Clone(corefiles.ShelfKinds), func(kind string) bool { return !slices.Contains(found.Kinds, kind) }),
		}
		to, err := s.sending(ctx, tx, r, who, rules)
		if to != nil {
			props["sending"] = to
		}

		return err
	}); err != nil {
		return failed(r, err)
	}

	return page.Render(r, "PortalAllFiles", filesTexts+"portal_title", props)
}

// sending has the records that take a file from the client, or nil when none does.
func (s *shelf) sending(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, rules portal.Rules) (map[string]any, error) {
	store := files.StoreOf(r)
	limit, accepts, err := store.LimitsOut(ctx, tx, who)
	if err != nil || !rules.Uploads || len(accepts) == 0 {
		return nil, err
	}
	to := []destination{}
	for _, res := range s.takes {
		list, err := registry(r).ListOut(ctx, tx, who, res, sdk.PortalQuery{Limit: mostPlaces})
		if err != nil {
			return nil, err
		}
		if len(list.Items) == 0 {
			continue
		}
		one := destination{Key: res.Portal.Path, Name: res.Key(res.Module, "portal_title"), More: list.More}
		for _, item := range list.Items {
			one.Items = append(one.Items, spot{item.ID, item.Title})
		}
		to = append(to, one)
	}
	if len(to) == 0 {
		return nil, nil
	}

	return map[string]any{"at": FilesPath, "limit": limit, "accepts": accepts, "scanned": store.Disk.Antivirus != nil, "to": to}, nil
}

// lastFiles has the newest files, on the first page. It is empty for whoever has no page of files.
func lastFiles(r *web.Request, view *brand.View) (list []shelved, sources []source, err error) {
	list, sources = []shelved{}, []source{}
	err = read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		s, err := shelfOf(ctx, tx, r, who, view)
		if err != nil {
			return err
		}
		rules, err := portal.RulesOf(ctx, tx, who.Principal.TenantID)
		if err != nil {
			return err
		}
		found, err := files.StoreOf(r).OnShelf(ctx, tx, who, s.places, s.lent, corefiles.ShelfQuery{Limit: filesAtHome})
		if err != nil {
			return err
		}
		sources = append(sources, s.sources...)
		list, err = s.put(ctx, tx, r, who, rules, found.Files)

		return err
	})
	if errors.Is(err, sdk.ErrNotFound) {
		err = nil
	}

	return list, sources, err
}
