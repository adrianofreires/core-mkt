// Package records has the screens of the modules' records: the list, one record, and its form. The
// module says what they show (sdk.Resource), and the pages here are the same for all of them.
package records

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/comments"
	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// maxQuery is the longest search or filter that a list accepts.
const maxQuery = 100

// maxChosen is how many values of one filter a list reads.
const maxChosen = 100

// pages answers for one kind of record.
type pages struct{ *modules.Resource }

// Routes adds the screens of every module, for whoever signed in. A person who may not read a kind of
// record, or whose agency turned the module off, gets 404.
func Routes(route *routing.Router, registry *modules.Registry) {
	route.Post(FiltersPath, storeFilter(registry))
	route.Delete(FiltersPath+"/{filter}", destroyFilter)
	route.Get(papers.LogosPath+"/{checksum}", paperLogo)
	for _, resource := range registry.Resources() {
		p := pages{resource}
		route.Middleware(allowed{resource}).Group(func(route *routing.Router) {
			if resource.Inside == "" {
				route.Get(p.path(), p.index(""))
			}
			for _, list := range resource.Lists {
				route.Get(resource.SidePath(list), p.index(list.Name))
			}
			if resource.Overview != nil {
				route.Get(p.path()+"/overview", p.overview) // Says by itself for whom it is.
			}
			if resource.Reports != nil {
				route.Get(resource.ReportsPath(), p.reports) // As above.
				if resource.Reports.File != nil {
					route.Get(resource.ReportsPath()+"/file", p.fileLook)
					route.Timeout(importTime).Post(resource.ReportsPath()+"/file", p.reportFile)
				}
			}
			p.askRoutes(route)
			if resource.Matching != nil {
				route.Get(p.path()+"/ids", p.ids)
				route.Post(p.path()+"/bulk", p.many) // Checks the permission of each change.
				route.Post(p.path()+"/bulk/find", p.bulkFind)
			}
			if resource.ExportMany != nil {
				route.Post(p.path()+"/bulk-export", p.exportMany)
			}
			if resource.Import != nil {
				p.importRoutes(route)
			}
			if resource.Statement != nil {
				p.statementRoutes(route)
			}
			if resource.Ready != nil {
				p.readyRoutes(route)
			}
			if resource.Module == modules.CoreID {
				return
			}
			if resource.StatusEditor != nil {
				route.Get(page.StatusesPath(p.Resource), p.statuses) // Checks its own permission.
				route.Put(page.StatusesPath(p.Resource), p.saveStatuses)
			}
			if resource.ListEditor != nil {
				route.Get(page.ListPath(p.Resource), p.names) // Checks its own permission.
				route.Put(page.ListPath(p.Resource), p.saveNames)
			}
			if resource.Library != nil {
				p.libraryRoutes(route)
			}
			if resource.Board != nil {
				route.Post(p.path()+"/{record}/move", p.move)
			}
			route.Get(p.path()+"/{record}", p.show)
			if resource.Wholes != nil {
				route.Get(p.path()+"/{record}/wholes", p.wholes)
			}
			// Each of these has its own permission, which change checks.
			route.Post(p.path()+"/{record}/actions/{action}", p.run)
			if resource.SetStatus != nil {
				route.Put(p.path()+"/{record}/status", p.setStatus)
			}
			if resource.Inline {
				route.Patch(p.path()+"/{record}", p.patch)
			}
			if resource.Delete != nil {
				route.Delete(p.path()+"/{record}", p.delete)
			}
			if resource.Review != nil { // The module says who may do each one.
				route.Post(p.path()+"/{record}/versions", p.putVersion)
				route.Post(p.path()+"/{record}/decisions", p.decide)
				if resource.Review.Client != nil {
					p.toClient(route)
				}
			}
			if resource.Paper != nil {
				p.paperRoutes(route)
				p.signingRoutes(route)
			}
			if resource.Export != nil {
				route.Get(p.path()+"/{record}/export", p.export)
			}
			if resource.ForClient != nil {
				route.Get(p.path()+"/{record}/for-client", p.forClient)
			}
			if resource.Paying != nil {
				p.payRoutes(route)
			}
			if resource.Gathers != nil {
				return
			}
			route.Middleware(middleware.RequireModule{Permission: resource.Write}).Group(func(route *routing.Router) {
				route.Post(p.path(), p.store)
				if resource.Copy != nil {
					route.Post(p.path()+"/{record}/copy", p.copyNow)
				}
				if resource.Inline {
					return
				}
				route.Get(p.path()+"/new", p.create)
				route.Get(p.path()+"/{record}/edit", p.edit)
				route.Put(p.path()+"/{record}", p.update)
				if p.copies() && resource.Copy == nil {
					route.Get(p.path()+"/{record}/copy", p.copy)
					route.Post(p.path()+"/{record}/copy", p.storeCopy)
				}
			})
		})
	}
}

// allowed answers 404 to whoever does not read a kind of record, or whose agency turned its module off.
type allowed struct{ resource *modules.Resource }

func (a allowed) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || !a.resource.Allows(p) {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// MenuItem is a page of a module in the sidebar.
type MenuItem struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// Label is the key of its text.
	Label string   `json:"label"`
	Icon  sdk.Icon `json:"icon"`
	// Covers has the addresses of the kinds of records that are inside this one, whose pages belong to it too.
	Covers []string `json:"covers,omitempty"`
}

// Menu lists the kinds of records that a person reads.
func Menu(registry *modules.Registry, principal *auth.Principal) []MenuItem {
	items := []MenuItem{}
	for _, resource := range registry.Resources() {
		if resource.Module == modules.CoreID || resource.Inside != "" || !resource.Allows(principal) {
			continue
		}
		one, first := item(resource), true
		if resource.Pages != nil { // One place for all of them, which opens the first that the person reads.
			one.Label = resource.Heading
			for at, shared := range resource.Pages(principal) {
				if at == 0 && resource.Overview != nil && shared.Path == resource.OverviewPath() {
					one.Path = shared.Path
				}
				first = first && (at > 0 || shared.Path == one.Path)
				one.Covers = append(one.Covers, shared.Path)
			}
		}
		for _, other := range registry.Resources() {
			if other.Inside != "" && other.Module == resource.Module && other.Inside == resource.Kind {
				one.Covers = append(one.Covers, pages{other}.path())
			}
		}
		if first {
			items = append(items, one)
		}
	}

	return items
}

// Make is a kind of record of a module that a person may create from any page.
type Make struct {
	Path  string   `json:"path"`
	Label string   `json:"label"`
	Icon  sdk.Icon `json:"icon"`
	// Inline opens a drawer over the list, or over the tab of a client. The others have a page of their own.
	Inline   bool `json:"inline"`
	OfClient bool `json:"ofClient"`
}

// Makes returns them: in each module, first the small ones, which people create all the time.
func Makes(registry *modules.Registry, principal *auth.Principal) []Make {
	small, all := map[string]int{}, []Make{}
	for _, res := range registry.Resources() {
		if res.Module == modules.CoreID || res.StartsElsewhere || res.Inside != "" || res.Under != "" || !res.Allows(principal) || !principal.HasPermission(res.Write) {
			continue
		}
		one := Make{pages{res}.path(), res.Key(res.Module, "one"), res.Icon, res.Inline, res.OfClient}
		at, known := small[res.Module]
		if !known {
			at = len(all)
		}
		if res.Inline {
			all = slices.Insert(all, at, one)
			at++
		} else {
			all = append(all, one)
		}
		small[res.Module] = at
	}

	return all
}

func item(resource *modules.Resource) MenuItem {
	return MenuItem{ID: resource.Path, Path: pages{resource}.path(), Label: resource.Key(resource.Module, "title"), Icon: resource.Icon}
}

// here is the same kind of record as this server has it: without its portal, while that is closed.
func (p pages) here(r *web.Request) pages {
	return pages{services.From(r.Context()).Modules.Current(p.Resource)}
}

func (p pages) path() string { return "/app/" + p.Path }

func (p pages) key(name string) string { return p.Key(p.Module, name) }

// writes is the permission to change a record. The module checks a record that may be the person's own.
func (p pages) writes() string {
	if p.Own {
		return ""
	}

	return p.Write
}

// queryOf reads the search and the filters of a list from the address. A filter may come more than once,
// and one that comes empty has no values.
func queryOf(r *web.Request) sdk.ListQuery {
	query := sdk.ListQuery{Filters: map[string][]string{}}
	for name, values := range r.URL.Query() {
		chosen := []string{}
		for _, value := range values {
			// Bytes: enough for any search of maxQuery characters.
			if value = clean(value); value != "" && len(value) <= maxQuery*4 && len(chosen) < maxChosen {
				chosen = append(chosen, value)
			}
		}
		first := ""
		if len(chosen) > 0 {
			first = chosen[0]
		}
		switch name {
		case "tab":
			query.Tab = first
		case "list":
			query.List = first
		case sdk.TemplateField, "new", "view", "at", "by", "talk", "comment": // Of the page, and not filters.
		case "search":
			query.Search = strings.TrimSpace(first)
		case "after":
			if sdk.IsID(first) {
				query.After = first
			}
		default:
			query.Filters[name] = chosen
		}
	}

	return query
}

// listing reads a page of the list and, when the person opened it, the drawer that creates a record.
func (p pages) listing(ctx context.Context, tx sdk.Tx, r *web.Request, with map[string]string, list bool, side string) (inertia.Props, error) {
	statuses, err := p.StatusesIn(ctx, tx)
	if err != nil {
		return nil, err
	}
	props := inertia.Props{"statuses": statuses}
	if props["workdays"], err = tx.Calendar(ctx); err != nil {
		return nil, err
	}
	if list {
		query := queryOf(r)
		query.With, query.View, query.List = with, p.viewOf(r.URL.Query().Get("view")), side
		page, summary, err := p.list(ctx, tx, query)
		if err != nil {
			return nil, err
		}
		if summary != nil {
			props["summary"] = summary
		}
		props["list"], props["search"], props["laterPage"], props["with"] = page, query.Search, query.After != "", with
		if side == "" { // The filters that people save are of the first list.
			if err := p.saved(ctx, tx, props); err != nil {
				return nil, err
			}
		}
		rows := []*sdk.Row{}
		for i := range page.Rows {
			rows = append(rows, &page.Rows[i])
		}
		if err := errors.Join(p.countComments(ctx, tx, rows...), p.countTime(ctx, tx, rows...), p.covers(ctx, r, tx, rows), p.inPortal(ctx, tx, r, rows...)); err != nil {
			return nil, err
		}
		if err := p.boardOf(ctx, tx, r, &query, props); err != nil {
			return nil, err
		}
	}
	if p.Inline && tx.Can(p.Write) && r.URL.Query().Get("new") == "1" {
		target := sdk.Target{Operation: sdk.Create, With: maps.Clone(with)}
		p.refill(&target, r.URL.Query())
		fields, err := p.Form(ctx, tx, target)
		if err != nil {
			return nil, err
		}
		props["form"] = fields
		if err := p.tray(ctx, r, tx, props); err != nil {
			return nil, err
		}
	}

	return props, nil
}

// list returns a page of records, and what the Core shows beside its own.
func (p pages) list(ctx context.Context, tx sdk.Tx, query sdk.ListQuery) (*sdk.List, any, error) {
	if p.Listed != nil {
		return p.Listed(ctx, tx, query)
	}
	page, err := p.List(ctx, tx, query)

	return page, nil, err
}

// index is the page of the list, or of one of its [sdk.Resource.Lists].
func (p pages) index(side string) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response { return p.listed(r, side) }
}

func (p pages) listed(r *web.Request, side string) *web.Response {
	var props inertia.Props
	var counts map[string]int
	var shared []modules.Page
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if shared, err = services.From(r.Context()).Modules.PagesIn(ctx, tx, p.Resource); err != nil {
			return err
		}
		if p.Counts != nil {
			if counts, err = p.Counts(ctx, tx); err != nil {
				return err
			}
		}
		if props, err = p.listing(ctx, tx, r, nil, true, side); err != nil || side != "" {
			if props != nil {
				props["side"] = side
			}

			return err
		}
		if p.Overview != nil && p.Overview.First == "" && p.Overview.Sees(tx) {
			props["overview"] = p.OverviewPath()
		}
		if who, failed := whoOf(r); err == nil && failed == nil && p.Compares(who.Principal) && p.Statement.Sees(tx) {
			props["statement"] = p.statementPath()
		}
		if who, failed := whoOf(r); err == nil && failed == nil && p.Prepares(who.Principal) && p.Ready.Sees(tx) {
			count, month, failed := p.Ready.Waiting(ctx, tx)
			if failed != nil {
				return failed
			}
			props["ready"] = map[string]any{"path": p.readyPath(), "count": count, "month": month}
		}

		return err
	}, func(who modules.Who) *web.Response {
		if p.Pages != nil {
			for i := range shared {
				if count, ok := counts[shared[i].Path]; ok {
					shared[i].Count = &count
				}
			}
			if props["heading"] = p.Heading; len(shared) > 0 {
				props["pages"] = shared
			}
		}

		return p.render(r, who, "RecordList", props)
	})
}

func (p pages) show(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{"id": id, "paper": p.Document != nil}
	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		statuses, err := p.StatusesIn(ctx, tx)
		if err != nil {
			return err
		}
		props["statuses"] = statuses
		if props["workdays"], err = tx.Calendar(ctx); err != nil {
			return err
		}
		record, err := p.Show(ctx, tx, id, r.URL.Query().Get("tab"))
		if err != nil {
			return err
		}
		purify(record)
		if err := errors.Join(p.countInRecord(ctx, tx, id, record), p.countFiles(ctx, r, tx, id, record), p.timeInRecord(ctx, tx, id, record)); err != nil {
			return err
		}
		if record.Parent != nil {
			record.Parent.Href = p.parentPath(r, record.Parent)
		}
		if err := p.turnsIn(ctx, tx, r, id, record); err != nil {
			return err
		}
		if len(record.Tabs) == 0 || record.Tab == record.Tabs[0].Name {
			told, err := services.From(r.Context()).Modules.ToldOn(ctx, tx, p.Resource, id)
			if err != nil {
				return err
			}
			record.Panels = slices.Insert(record.Panels, min(1, len(record.Panels)), told...)
		}
		props["record"] = record
		props["exports"] = slices.DeleteFunc(slices.Clone(p.Exports), func(part sdk.Option) bool {
			return slices.Contains(record.Withheld, part.Value)
		})
		if p.Inline && (record.Own || tx.Can(p.Write)) {
			if props["fields"], err = p.Form(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: id}); err != nil {
				return err
			}
		}
		if record.Children != nil {
			if props["children"], err = p.children(ctx, tx, r, who, record); err != nil {
				return err
			}
		}
		if record.Stages != nil {
			if props["stages"], err = p.stages(ctx, tx, r, who, record.Stages); err != nil {
				return err
			}
		}
		if err := p.paperIn(ctx, tx, id, record.Tab, props); err != nil {
			return err
		}
		if err := p.signingIn(ctx, tx, r, id, record.Tab, props); err != nil {
			return err
		}
		if props["beside"], err = p.besides(ctx, tx, r, id); err != nil {
			return err
		}
		if review, err := p.reviewOf(ctx, tx, r, id); err != nil {
			return err
		} else if review != nil {
			props["review"] = review
		}
		if p.Paying != nil && len(record.Tabs) > 0 && record.Tab == record.Tabs[0].Name {
			if props["paying"], err = modules.PayDeskOf(ctx, tx, p.Resource, id); err != nil {
				return err
			}
		}
		props["brand"], err = p.brandOf(ctx, tx, id)

		return err
	}, func(who modules.Who) *web.Response {
		if p.Briefs != nil {
			about, err := notices.Of(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, p.ListKey(), id)
			if err != nil {
				return failure(r, err)
			}
			props["about"] = about
		}
		record := props["record"].(*sdk.Record) // The function above left it.
		if p.Talk != nil && (p.Review != nil || p.Talk.Tab == record.Tab) {
			if props["talk"], err = comments.Of(r, who, p.ListKey(), id); err != nil {
				return failure(r, err)
			}
		}
		if p.Files != nil && p.Files.Tab == record.Tab {
			if props["files"], err = files.StoreOf(r).Of(r.Context(), who, p.ListKey(), id); err != nil {
				return failure(r, err)
			}
		}
		if p.here(r).Portal != nil {
			if props["portal"], err = showing(r).Of(r.Context(), who, p.ListKey(), id, Asked(r, "messages")); err != nil {
				return failure(r, err)
			}
		}
		if err := p.hoursOf(r, who, id, record.Tab, props); err != nil {
			return failure(r, err)
		}

		return p.render(r, who, "Record", props)
	})
}

// children lists the records of another kind in one tab of a record. On the other tabs the person may
// still create one.
func (p pages) children(ctx context.Context, tx sdk.Tx, r *web.Request, who modules.Who, record *sdk.Record) (inertia.Props, error) {
	resource := services.From(r.Context()).Modules.Sibling(p.Resource, record.Children.Kind)
	if resource == nil || !tx.Can(resource.Read) {
		return nil, nil
	}
	child := pages{resource}
	props, err := child.listing(ctx, tx, r, record.Children.With, record.Tab == record.Children.Tab, "")
	if err != nil {
		return nil, err
	}
	all := child.about(r, who)
	maps.Copy(all, props) // Its statuses are those of the agency.
	all["quick"] = record.Children.Quick

	return all, nil
}

func (p pages) parentPath(r *web.Request, parent *sdk.Parent) string {
	resource := services.From(r.Context()).Modules.Sibling(p.Resource, parent.Kind)
	if resource == nil {
		return ""
	}

	return pages{resource}.path() + "/" + parent.ID + "?tab=" + url.QueryEscape(parent.Tab)
}

// purify drops from the texts what could run in the browser, even if a module saved it as it came.
func purify(record *sdk.Record) {
	for i := range record.Panels {
		panel := &record.Panels[i]
		if panel.Kind != sdk.PanelCopy { // Which the page writes as plain text.
			panel.Text = sdk.Rich(panel.Text)
		}
		for j := range panel.Entries {
			switch entry := &panel.Entries[j]; panel.Kind {
			case sdk.PanelNotes:
				entry.Text = sdk.Rich(entry.Text)
			case sdk.PanelLinks:
				entry.Text, _ = sdk.WebAddress(entry.Text)
			}
		}
	}
}

func (p pages) create(r *web.Request) *web.Response { return p.form(r, sdk.Create) }
func (p pages) edit(r *web.Request) *web.Response   { return p.form(r, sdk.Edit) }
func (p pages) copy(r *web.Request) *web.Response   { return p.form(r, sdk.Copy) }

// refill takes from what a person sent the fields that change the others: see sdk.Resource.
func (p pages) refill(target *sdk.Target, sent map[string][]string) {
	if target.Operation != sdk.Create {
		return
	}
	if list := sent["list"]; len(list) > 0 && slices.ContainsFunc(p.Lists, func(one sdk.SideList) bool { return one.Name == list[0] }) {
		target.With = map[string]string{"list": list[0]}
	}
	for _, name := range p.Refills {
		values, ok := sent[name]
		if !ok || len(values) == 0 || len(values[0]) > maxQuery {
			continue
		}
		if target.With == nil {
			target.With = map[string]string{}
		}
		target.With[name] = clean(values[0])
	}
}

func (p pages) form(r *web.Request, operation sdk.Operation) *web.Response {
	target, ok := targetOf(r, operation)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	p.refill(&target, r.URL.Query())

	var fields []sdk.Field
	var title string
	var calendar sdk.WorkCalendar
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if target.ID != "" {
			record, err := p.Show(ctx, tx, target.ID, "")
			if err != nil {
				return err
			}
			title = record.Title
		}
		if calendar, err = tx.Calendar(ctx); err != nil {
			return err
		}
		if err := p.fromClient(ctx, tx, r, &target); err != nil {
			return err
		}
		fields, err = p.Form(ctx, tx, target)

		return err
	}, func(who modules.Who) *web.Response {
		return p.render(r, who, "RecordForm", inertia.Props{
			"operation": operation, "id": target.ID, "title": title, "back": p.around(r, target), "fields": fields, "workdays": calendar,
		})
	})
}

func (p pages) store(r *web.Request) *web.Response     { return p.save(r, sdk.Create) }
func (p pages) update(r *web.Request) *web.Response    { return p.save(r, sdk.Edit) }
func (p pages) storeCopy(r *web.Request) *web.Response { return p.save(r, sdk.Copy) }

func (p pages) save(r *web.Request, operation sdk.Operation) *web.Response {
	target, ok := targetOf(r, operation)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	sent, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	p.refill(&target, sent)
	contents, err := contentsOf(r)
	if err != nil {
		return web.Fail(err)
	}

	var id string
	var outcome modules.Outcome
	action, done := "created", "created"
	switch operation {
	case sdk.Edit:
		action, done = "saved", "saved"
	case sdk.Copy:
		action = "copied"
	}
	return p.change(r, p.Write, action, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		// The same fields that the person saw, with the choices that they have.
		fields, err := p.Form(ctx, tx, target)
		if err != nil {
			return "", err
		}
		values, invalid := modules.CheckForm(fields, sent)
		if len(invalid) > 0 {
			return "", refusal(invalid)
		}
		if id, err = p.Save(ctx, tx, target, values); err != nil {
			return id, err
		}

		return id, p.startReview(ctx, tx, id, contents)
	}, func() *web.Response {
		if p.Inline && p.Review == nil { // Whoever creates one to review wants to see it.
			return p.back(r, outcome, p.key(done), nil)
		}
		if outcome.Key != "" {
			done = outcome.Key
		} else {
			done = p.key(done)
		}

		return p.to(r, web.Redirect(p.path()+"/"+id), outcome, done, outcome.Values)
	})
}

// patch saves only the fields that the person changed on the page of the record.
func (p pages) patch(r *web.Request) *web.Response {
	target, ok := targetOf(r, sdk.Edit)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	sent, seen, err := changeOf(r)
	if err != nil {
		return web.Fail(err)
	}
	target.Seen = seen

	var outcome modules.Outcome
	return p.change(r, p.writes(), "saved", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return p.saveSome(ctx, tx, target, sent)
	}, func() *web.Response { return p.back(r, outcome, "", nil) })
}

// saveSome checks and saves only the fields that someone sent.
func (p pages) saveSome(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values) (string, error) {
	fields, err := p.Form(ctx, tx, target)
	if err != nil {
		return "", err
	}
	values, invalid := modules.CheckSome(fields, sent)
	if len(invalid) > 0 {
		return "", refusal(invalid)
	}

	id, err := p.Save(ctx, tx, target, values)
	if err == nil && p.Review != nil { // Who reviews it may be someone else now.
		err = reviews.Settle(ctx, tx, p.Resource, id)
	}

	return id, err
}

func (p pages) copyNow(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var title string
	var outcome modules.Outcome
	return p.change(r, p.Write, "copied", &outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		title, err = p.Copy(ctx, tx, id)

		return id, err
	}, func() *web.Response { return p.back(r, outcome, p.key("copied"), map[string]any{"name": title}) })
}

// delete takes a record away for good. Its name stays in the audit trail.
func (p pages) delete(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	sent, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	var title string
	var outcome modules.Outcome
	next := p.path()
	return p.change(r, p.Delete.Permission, "deleted", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		record, err := p.Show(ctx, tx, id, "")
		if err != nil {
			return "", err
		}
		if record.Parent != nil {
			next = p.parentPath(r, record.Parent)
		}
		if record.PartOf != nil && record.PartOf.ID != "" {
			next = p.path() + "/" + record.PartOf.ID
		}
		if p.Delete.Skip != nil && sent.Get("skip") != "" && record.Repeating != nil && record.Repeating.Rule != nil {
			if err := p.Delete.Skip(ctx, tx, id); err != nil {
				return "", err
			}
		}
		var code string
		if title, code, err = p.Delete.Run(ctx, tx, id); err != nil {
			return "", err
		}
		if p.Delete.Typed && !strings.EqualFold(strings.TrimSpace(sent.Get("code")), code) {
			return "", &sdk.FieldError{Field: "code", Key: "core.records.delete_code"}
		}
		outcome.Details = map[string]any{"title": title, "code": code}

		return id, nil
	}, func() *web.Response {
		values := map[string]any{"name": title}
		if strings.Contains(r.Header.Get("Referer"), id) { // The page of the record is no more.
			key := p.key("deleted")
			if outcome.Key != "" {
				key, values = outcome.Key, outcome.Values
			}

			return p.to(r, web.Redirect(next), outcome, key, values)
		}

		return p.back(r, outcome, p.key("deleted"), values)
	})
}

func (p pages) setStatus(r *web.Request) *web.Response {
	var fields struct {
		Status string `json:"status"`
		Seen   string `json:"seen"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Status, rule.Required)); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}

	var title, name string
	var outcome modules.Outcome
	return p.change(r, p.writes(), "status_changed", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		statuses, err := p.StatusesIn(ctx, tx)
		if err != nil {
			return "", err
		}
		at := slices.IndexFunc(statuses, func(status sdk.Status) bool { return status.Value == fields.Status })
		if at < 0 {
			return "", sdk.ErrNotFound
		}
		if name = statuses[at].Text; name == "" {
			if name, err = tx.Text(statuses[at].Label, nil); err != nil {
				return "", err
			}
		}
		title, err = p.SetStatus(ctx, tx, id, fields.Status, clean(fields.Seen))

		return id, err
	}, func() *web.Response {
		return p.back(r, outcome, "core.records.status_saved", map[string]any{"name": title, "status": name})
	})
}

func (p pages) run(r *web.Request) *web.Response {
	id, name := r.PathValue("record"), r.PathValue("action")
	p = p.here(r)
	at := slices.IndexFunc(p.Actions, func(action sdk.Action) bool { return action.Name == name })
	if !sdk.IsID(id) || at < 0 {
		return web.Abort(http.StatusNotFound)
	}
	values, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	action := p.Actions[at]

	var outcome modules.Outcome
	gone := false
	return p.change(r, action.Permission, action.Name, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		if err := action.Run(ctx, tx, id, values); err != nil || action.Name != sdk.Unfollow {
			return id, err
		}
		seen, err := p.Briefs(ctx, tx, []string{id})
		_, sees := seen[id]
		gone = !sees

		return id, err
	}, func() *web.Response {
		if gone { // Following it was all that showed it to the person.
			return form.Done(r, p.path(), p.key(action.Name+"_done"), nil)
		}
		if action.Quiet {
			return p.back(r, outcome, "", nil)
		}

		return p.back(r, outcome, p.key(action.Name+"_done"), nil)
	})
}

// about is what the screens need to know of a kind of record. The browser composes the keys of its texts
// from "texts".
func (p pages) about(r *web.Request, who modules.Who) inertia.Props {
	props := inertia.Props{
		"refills": p.Refills, "path": p.path(), "texts": p.key(""), "statuses": p.Statuses, "canWrite": p.Gathers == nil && who.Principal.HasPermission(p.Write),
		"inline": p.Inline, "copiesAtOnce": p.Copy != nil, "bulk": p.bulks(r, who), "module": p.Module,
		"copies": p.copies(), "looks": p.Look != nil, "reviews": p.Review != nil, "creates": !p.StartsElsewhere && p.Gathers == nil && who.Principal.HasPermission(p.Write),
	}
	if p.Board != nil {
		props["views"] = sdk.Views
	}
	asks := []map[string]any{}
	for _, ask := range p.Asks {
		if who.Principal.HasPermission(ask.Permission) {
			asks = append(asks, map[string]any{"name": ask.Name, "danger": ask.Danger, "looks": ask.Look != nil})
		}
	}
	if len(asks) > 0 {
		props["asks"] = asks
	}
	if p.Imports(who.Principal) {
		props["imports"] = p.importPath()
	}
	if at := slices.IndexFunc(p.Actions, func(action sdk.Action) bool { return action.Name == sdk.Cancel }); at >= 0 && who.Principal.HasPermission(p.Actions[at].Permission) {
		props["cancels"] = true
	}
	if p.Delete != nil && who.Principal.HasPermission(p.Delete.Permission) {
		props["deletion"] = map[string]bool{"typed": p.Delete.Typed}
	}

	return props
}

func (p pages) render(r *web.Request, who modules.Who, component string, props inertia.Props) *web.Response {
	return page.Render(r, component, p.key("title"), p.about(r, who), props)
}

func (p pages) read(r *web.Request, fn func(context.Context, sdk.Tx) error, done func(modules.Who) *web.Response) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, fn); err != nil {
		return failure(r, err)
	}

	return done(who)
}

func (p pages) change(r *web.Request, permission, action string, outcome *modules.Outcome, fn func(context.Context, sdk.Tx) (string, error), done func() *web.Response) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := p.write(r, who, permission, action, outcome, fn); err != nil {
		return failure(r, err)
	}

	return done()
}

func (p pages) write(r *web.Request, who modules.Who, permission, action string, outcome *modules.Outcome, fn func(context.Context, sdk.Tx) (string, error)) error {
	return services.From(r.Context()).Modules.Change(r.Context(), db.From(r).Pool(), who, p.Resource, permission, action, outcome, fn)
}

func whoOf(r *web.Request) (modules.Who, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func targetOf(r *web.Request, operation sdk.Operation) (sdk.Target, bool) {
	id := r.PathValue("record")

	return sdk.Target{Operation: operation, ID: id}, operation == sdk.Create || sdk.IsID(id)
}

// valuesOf reads the fields of a form, each one as a list.
func valuesOf(r *web.Request) (sdk.Values, error) {
	sent, _, err := changeOf(r)

	return sent, err
}

// changeOf also reads what the person saw in the fields that they change. It is nil when they already know
// of the change of someone else, and insist.
func changeOf(r *web.Request) (values, seen sdk.Values, err error) {
	var sent struct {
		// The framework turns an empty text into null.
		Values map[string][]*string `json:"values"`
		Seen   map[string][]*string `json:"seen"`
	}
	if err := r.BindInto(&sent); err != nil {
		return nil, nil, err
	}

	return cleanValues(sent.Values), cleanValues(sent.Seen), nil
}

func cleanValues(sent map[string][]*string) sdk.Values {
	if sent == nil {
		return nil
	}
	fields := sdk.Values{}
	for name, values := range sent {
		fields[name] = []string{} // Sent, even if it is empty now.
		for _, value := range values {
			if value != nil {
				fields[name] = append(fields[name], clean(*value))
			}
		}
	}

	return fields
}

// clean drops what PostgreSQL does not store in a text.
func clean(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
}

// refusal carries every value that a form refused out of the transaction, which ends without changes.
type refusal []modules.Invalid

func (refusal) Error() string { return "records: the form has invalid values" }

// failure answers 404 for what the person may not see, as if it did not exist (ADR-01).
func failure(r *web.Request, err error) *web.Response {
	if invalid, ok := errors.AsType[refusal](err); ok {
		var messages validation.Errors
		for _, one := range invalid {
			message, err := form.Text(r, one.Key, one.Values)
			if err != nil {
				return web.Fail(err)
			}
			messages.Add(one.Field, message)
		}

		return web.InvalidErrors(messages)
	}
	if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
	}
	if changed, ok := errors.AsType[*sdk.Changed](err); ok {
		return form.RefuseField(r, "conflict", changed.Key, changed.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) || errors.Is(err, sdk.ErrOutOfScope) {
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(err)
}

// offer is the button of an sdk.Offer: its text, and the address and the values that it sends.
func (p pages) offer(r *web.Request, offer *sdk.Offer) (map[string]any, error) {
	label, err := form.Text(r, offer.Label, offer.LabelValues)

	address := p.path() + "/" + offer.ID
	if offer.Action == "" {
		return map[string]any{"label": label, "opens": address}, err
	}

	return map[string]any{"label": label, "address": address + "/actions/" + offer.Action, "values": offer.Values, "moves": offer.Moves}, err
}

// back returns to the page where the person was and says what the module chose, or the usual text of
// key. Without either, the page itself shows the change.
func (p pages) back(r *web.Request, outcome modules.Outcome, key string, values map[string]any) *web.Response {
	if outcome.Key != "" {
		key, values = outcome.Key, outcome.Values
	}
	if key == "" {
		return web.Back()
	}

	return p.to(r, web.Back(), outcome, key, values)
}

// to says a text on another page, with the button of the module if there is one.
func (p pages) to(r *web.Request, response *web.Response, outcome modules.Outcome, key string, values map[string]any) *web.Response {
	message, err := form.Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}

	response = response.With("status", message)
	if outcome.Offer == nil {
		return response
	}
	offer, err := p.offer(r, outcome.Offer)
	if err != nil {
		return web.Fail(err)
	}

	return response.With("offer", offer)
}
