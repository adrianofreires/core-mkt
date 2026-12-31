package portal

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	corefiles "github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the agency showed of its work: projects, tasks, the conversation about each one, and their files
// (EM-90). Everything is read in a transaction of the contact, so the policies decide, and not these pages.

// MessagesPath receives what a contact writes, and FilesPath what they send.
const (
	MessagesPath = Path + "/messages"
	FilesPath    = Path + "/files"
)

const (
	perPage   = 30
	inside    = 200
	atHome    = 6
	maxSearch = 100
)

// works is a kind of record in the portal. Texts is the prefix of its texts.
type works struct {
	Path  string `json:"path"`
	Texts string `json:"texts"`
	Holds bool   `json:"holds"`
	// Papers says that they are documents, with a page of their own.
	Papers bool `json:"papers,omitzero"`
	// Group is where the menu has them, and Waiting how many wait for the person.
	Group   string `json:"group"`
	Waiting int    `json:"waiting,omitzero"`
}

// The groups of the menu that have records of modules (EM-115). What waits for an answer is never inside a group.
const (
	groupAnswers = "answers"
	groupWork    = "work"
	groupMoney   = "money"
)

func worksOf(res *modules.Resource) works {
	one := works{Path: Path + "/" + res.Portal.Path, Texts: res.Key(res.Module, ""), Holds: res.Portal.Holds != "", Papers: res.Portal.Papers, Group: groupWork}
	if one.Papers {
		one.Group = groupMoney
	}

	return one
}

func registry(r *web.Request) *modules.Registry { return services.From(r.Context()).Modules }

func whoOf(r *web.Request) (modules.Who, error) {
	if in, ok := guest.InsideOf(r.Context()); ok {
		return modules.Who{Principal: in.Principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, nil
	}
	p, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func talks(r *web.Request) *showing.Store {
	return &showing.Store{DB: db.From(r).Pool(), Reg: registry(r), Door: services.From(r.Context()).Portal, Links: records.Signings(r)}
}

// read runs fn as the contact.
func read(r *web.Request, fn func(ctx context.Context, tx *sql.Tx, who modules.Who) error) error {
	who, err := whoOf(r)
	if err != nil {
		return err
	}

	return registry(r).AsContact(r.Context(), db.From(r).Pool(), who, true, func(ctx context.Context, tx *sql.Tx) error { return fn(ctx, tx, who) })
}

// menuOf has the pages of the work that the contact reaches.
func menuOf(r *web.Request, p *auth.Principal) (menu []works, err error) {
	menu = []works{}
	if !p.SeesArea(auth.AreaProjects) && !p.SeesArea(auth.AreaApprovals) && !p.SeesArea(auth.AreaContracts) && !p.SeesArea(auth.AreaBrand) {
		return menu, nil
	}

	return menu, read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		// What waits for the client comes first.
		approvals, err := registry(r).AllAnswered(ctx, tx, who)
		if err != nil {
			return err
		}
		for _, res := range approvals {
			turns, err := turnsOf(ctx, tx, r, who, res)
			if err != nil {
				return err
			}
			one := approvalsOf(r, res)
			one.Waiting = len(turns)
			menu = append(menu, one)
		}
		all, err := registry(r).InPortal(ctx, tx, who)
		for _, res := range all {
			menu = append(menu, worksOf(res))
		}
		if hasFiles(p, approvals, all) {
			menu = append(menu, works{Path: FilesPath, Texts: filesTexts, Group: groupWork})
		}

		return err
	})
}

// some is a part of the first page.
type some struct {
	works
	*sdk.PortalList
}

// homeWorks has the open work, on the first page.
func homeWorks(r *web.Request) (all []some, err error) {
	all = []some{}
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil || !p.SeesArea(auth.AreaProjects) {
		return all, err
	}

	return all, read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		kinds, err := registry(r).InPortal(ctx, tx, who)
		if err != nil {
			return err
		}
		for _, res := range kinds {
			if res.Portal.Papers { // Only what waits for the person is on the first page: see documentsAtHome.
				continue
			}
			list, err := registry(r).ListOut(ctx, tx, who, res, sdk.PortalQuery{Limit: atHome})
			if err != nil {
				return err
			}
			all = append(all, some{worksOf(res), list})
		}

		return nil
	})
}

// failed answers with the page of what does not exist for whatever the contact may not reach.
func failed(r *web.Request, err error) *web.Response {
	if errors.Is(err, sdk.ErrNotFound) {
		return Missing(r)
	}

	return web.Fail(err)
}

// Works lists what the client sees of a kind of record.
func Works(r *web.Request) *web.Response {
	res := registry(r).PortalAt(r.PathValue("kind"))
	if res == nil {
		if res := registry(r).Answered(r.PathValue("kind")); res != nil {
			return approvals(r, res)
		}

		return Missing(r)
	}
	if res.Portal.Papers {
		return documents(r, res)
	}
	asked := r.URL.Query()
	query := sdk.PortalQuery{Search: strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(asked.Get("search"), "\x00", ""), "")), Done: asked.Get("done") == "1", After: asked.Get("after"), Limit: perPage}
	if query.After != "" && !sdk.IsID(query.After) {
		return Missing(r)
	}
	if utf8.RuneCountInString(query.Search) > maxSearch {
		query.Search = string([]rune(query.Search)[:maxSearch])
	}
	query.Every = res.Portal.Holds != ""
	var list *sdk.PortalList
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) (err error) {
		list, err = registry(r).ListOut(ctx, tx, who, res, query)

		return err
	}); err != nil {
		return failed(r, err)
	}

	return page.Render(r, "PortalWorks", res.Key(res.Module, "portal_title"), inertia.Props{
		"kind": worksOf(res), "list": list, "search": query.Search, "done": query.Done, "after": query.After,
	})
}

// file is what a contact knows of a file. By is empty for one of the team, where the agency does not say who works on what.
type file struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	By        string `json:"by"`
	Client    bool   `json:"client"`
	At        string `json:"at"`
	State     string `json:"state"`
	Why       string `json:"why,omitempty"`
	Thumbnail string `json:"thumbnail,omitempty"`
}

// Work is the page of one record.
func Work(r *web.Request) *web.Response {
	reg := registry(r)
	res, id := reg.PortalAt(r.PathValue("kind")), r.PathValue("record")
	if res == nil {
		if res := reg.Answered(r.PathValue("kind")); res != nil {
			return approval(r, res, id)
		}

		return Missing(r)
	}
	if res.Portal.Papers {
		return document(r, res, id)
	}
	props := inertia.Props{"kind": worksOf(res), "inside": nil, "holder": nil, "talk": nil, "files": nil}
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		item, err := reg.OpenOut(ctx, tx, who, res, id)
		if err != nil {
			return err
		}
		item.Text = sdk.Rich(item.Text)
		props["item"] = item
		if props["custom"], err = reg.CustomOut(ctx, tx, who, res, id); err != nil {
			return err
		}
		if inner := reg.Inward(res); inner != nil {
			list, err := reg.ListOut(ctx, tx, who, inner, sdk.PortalQuery{Within: id, Every: true, Limit: inside})
			if err != nil {
				return err
			}
			props["inside"] = some{worksOf(inner), list}
		}
		if holder := reg.Outward(res); holder != nil {
			props["holder"] = worksOf(holder)
		}
		if res.Portal.Crowd == nil {
			return nil
		}
		rules, err := portal.RulesOf(ctx, tx, who.Principal.TenantID)
		if err != nil {
			return err
		}
		if props["talk"], err = talks(r).Out(ctx, tx, who, res.ListKey(), id, rules, records.Asked(r, "messages")); err != nil {
			return err
		}
		props["files"], err = folder(ctx, tx, r, who, res, id, rules)

		return err
	}); err != nil {
		return failed(r, err)
	}
	opened(r, res.ListKey(), id)

	return page.Render(r, "PortalWork", res.Key(res.Module, "portal_title"), props)
}

func fileOf(f corefiles.File, rules portal.Rules) file {
	one := file{f.ID, f.Kind, f.Name, f.Size, f.By, f.Client, f.At, f.State, f.Why, f.Thumbnail}
	if !f.Client && !rules.Names {
		one.By = ""
	}

	return one
}

func folder(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, res *modules.Resource, id string, rules portal.Rules) (map[string]any, error) {
	store := files.StoreOf(r)
	found, err := store.Out(ctx, tx, who, res.ListKey(), id)
	if err != nil {
		return nil, err
	}
	list := make([]file, len(found))
	for i, f := range found {
		list[i] = fileOf(f, rules)
	}
	limit, accepts, err := store.LimitsOut(ctx, tx, who)

	return map[string]any{
		"at": FilesPath, "key": res.Portal.Path, "id": id, "files": list, "sends": rules.Uploads && len(accepts) > 0, "limit": limit, "accepts": append([]string{}, accepts...),
		"scanned": store.Disk.Antivirus != nil,
	}, err
}

// Answer receives what a contact writes about a record.
func Answer(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Kind string  `json:"kind"`
		ID   string  `json:"id"`
		Text *string `json:"text"` // The framework turns an empty text into null.
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	text := ""
	if fields.Text != nil {
		text = strings.ToValidUTF8(*fields.Text, "")
	}
	err = talks(r).Answer(r.Context(), who, registry(r).PortalAt(fields.Kind), fields.ID, text)
	if refused, ok := errors.AsType[*showing.Refused](err); ok {
		return form.RefuseField(r, "message", refused.Key, refused.Values)
	}
	if err != nil {
		return failed(r, err)
	}
	message, err := form.Text(r, "core.portal.message_sent", nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}

// said answers the script that sends a file.
func said(r *web.Request, answer *web.Response, err error) *web.Response {
	if refused, ok := errors.AsType[*corefiles.Refused](err); ok {
		message, err := form.Text(r, refused.Key, refused.Values)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]string{"message": message}).WithStatus(http.StatusUnprocessableEntity)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return answer
}

// StartFile answers where the browser of a contact sends a file.
func StartFile(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Key  string  `json:"key"`
		ID   string  `json:"id"`
		Name *string `json:"name"`
		Size int64   `json:"size"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	name := ""
	if fields.Name != nil {
		name = *fields.Name
	}
	sending, err := files.StoreOf(r).StartOut(r.Context(), who, registry(r).PortalAt(fields.Key), fields.ID, name, fields.Size)

	return said(r, web.JSON(sending), err)
}

// FileSent says that the storage has the whole file.
func FileSent(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if !sdk.IsID(r.PathValue("file")) {
		return web.Abort(http.StatusNotFound)
	}

	return said(r, web.NoContent(), files.StoreOf(r).SentOut(r.Context(), who, r.PathValue("file")))
}

// OpenFile goes to the storage, which saves the file.
func OpenFile(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if !sdk.IsID(r.PathValue("file")) {
		return Missing(r)
	}
	address, err := files.StoreOf(r).OpenOut(r.Context(), who, r.PathValue("file"))
	if err != nil {
		return failed(r, err)
	}

	return web.Redirect(address).WithHeader("Cache-Control", "no-store").WithHeader("Referrer-Policy", "no-referrer")
}
