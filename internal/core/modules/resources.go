package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Resource is a kind of record with the module that has it.
type Resource struct {
	sdk.Resource
	Module string
	// Allow also decides who reads a kind of record of the Core, or is nil. Permission is never enough for
	// it alone, except where Read is empty.
	Allow func(*auth.Principal) bool
	// StartsElsewhere hides the button that creates a record from its list: a contact begins on the page of
	// its client.
	StartsElsewhere bool
	// May also decides who runs each of Bulk, by its name, or is nil.
	May func(p *auth.Principal, action string) bool
	// Pages are those that share a page of the menu with the list, for the person, or is nil. Heading is the key
	// of their title.
	Pages   func(p *auth.Principal) []Page
	Heading string
	// Listed takes the place of List, or is nil. It also returns what the page shows beside the records, which
	// the browser knows by the kind of record.
	Listed func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, any, error)
	// Lacks returns the keys of what each of these records should have and does not, by ID, or nil when the agency asks
	// for nothing. Without IDs, it looks at every one that the person sees. The list shows it with the required custom
	// fields.
	Lacks func(ctx context.Context, tx sdk.Tx, ids ...string) (map[string][]string, error)
	// Counts returns how much is in the other Pages, by their path, or is nil.
	Counts func(ctx context.Context, tx sdk.Tx) (map[string]int, error)
	// Registers gives custom fields to a kind of record of the Core that nobody imports.
	Registers bool
	// Unlisted is a kind of record of the Core that has custom fields and nothing else here: no list, no search, no
	// export, no import, and no address. Its own code shows it.
	Unlisted bool
	// Area is a part of the portal that only a kind of record of the Core has, and On reports whether the server has it at all
	// (EM-94). Without On it always does.
	Area string
	On   func() bool
	// Audits reports that Bulk records its own changes in the audit trail.
	Audits bool
	base   base
}

// Page is one of [Resource.Pages]. Label is the key of its name.
type Page struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	// Count is how much is there, or nil.
	Count *int `json:"count,omitempty"`
}

// share gives the same page of the menu to the kinds of records of a module that are Under another one.
func (r *Registry) share() error {
	for _, first := range r.resources {
		lists := []*Resource{first}
		for _, other := range r.resources {
			if other.Module == first.Module && other.Under == first.Kind {
				lists = append(lists, other)
			}
		}
		if first.Under != "" {
			at := slices.IndexFunc(r.resources, func(other *Resource) bool { return other.Module == first.Module && other.Kind == first.Under })
			if at < 0 || r.resources[at].Under != "" || first.Inside != "" || r.resources[at].Inside != "" {
				return fmt.Errorf("modules: %s is under %q, which is no list of the menu", first.ListKey(), first.Under)
			}
		}
		if len(lists) == 1 && len(first.Lists) == 0 {
			continue
		}
		sums := first.Overview
		if sums != nil && sums.First == "" {
			sums = nil
		}
		pages := func(p *auth.Principal) (seen []Page) {
			if sums != nil && first.Allows(p) && p.HasPermission(sums.First) && sdk.DataScope(p.DataScope) == sdk.DataScopeAll {
				seen = append(seen, Page{Path: first.OverviewPath(), Label: first.Key(first.Module, "overview_title")})
			}
			for _, one := range lists {
				if one.Allows(p) {
					seen = append(seen, Page{Path: "/app/" + one.Path, Label: one.Key(one.Module, "title")})
					for _, side := range one.Lists {
						seen = append(seen, Page{Path: one.SidePath(side), Label: one.Key(one.Module, side.Name+"_title")})
					}
				}
			}
			if first.Reports != nil && first.Allows(p) && p.HasPermission(first.Reports.Need) && sdk.DataScope(p.DataScope) == sdk.DataScopeAll {
				seen = append(seen, Page{Path: first.ReportsPath(), Label: first.Key(first.Module, "reports_title")})
			}
			if len(seen) < 2 {
				return nil
			}

			return seen
		}
		for _, one := range lists {
			one.Pages, one.Heading = pages, one.Module+".module.name"
		}
	}

	return nil
}

// PagesIn are the [Resource.Pages] of a person, without those of a kind that [sdk.Resource.Gathers] nothing yet.
func (r *Registry) PagesIn(ctx context.Context, tx sdk.Tx, res *Resource) ([]Page, error) {
	if res.Pages == nil {
		return nil, nil
	}
	raw, _, who := Inside(tx)
	pages := res.Pages(who.Principal)
	for _, one := range r.resources {
		if one.Gathers == nil || one.Module != res.Module || !one.Allows(who.Principal) {
			continue
		}
		any, err := one.Gathers(ctx, r.Inside(raw, who, one))
		if err != nil {
			return nil, err
		}
		if !any {
			pages = slices.DeleteFunc(pages, func(page Page) bool { return page.Path == "/app/"+one.Path })
		}
	}

	return pages, nil
}

// SidePath is the address of one of [Resource.Lists].
func (r *Resource) SidePath(list sdk.SideList) string { return "/app/" + r.Path + "/" + list.Name }

// OverviewPath is the address of the page of [Resource.Overview].
func (r *Resource) OverviewPath() string { return "/app/" + r.Path + "/overview" }

// ReportsPath is the address of the pages of [Resource.Reports].
func (r *Resource) ReportsPath() string { return "/app/" + r.Path + "/reports" }

// CoreID takes the place of the module for the records of the Core. Their other pages, besides the list,
// have handlers of their own.
const CoreID = "core"

// Allows reports whether a person reads this kind of record.
func (r *Resource) Allows(p *auth.Principal) bool {
	return (r.Module == CoreID && r.Read == "" || p.HasPermission(r.Read)) && (r.Allow == nil || r.Allow(p))
}

// StatusesIn returns the statuses that the agency uses.
func (r *Resource) StatusesIn(ctx context.Context, tx sdk.Tx) ([]sdk.Status, error) {
	if r.StatusesOf == nil {
		return r.Statuses, nil
	}

	return r.StatusesOf(ctx, tx)
}

// Offers reports whether a person may run a change to many of these records.
func (r *Resource) Offers(p *auth.Principal, action sdk.Bulk) bool {
	return (action.Permission == "" || p.HasPermission(action.Permission)) && (r.May == nil || r.May(p, action.Name))
}

// ListKey names the list of these records, for the filters that people save.
func (r *Resource) ListKey() string { return r.Module + "." + r.Kind }

// Who is the person of a request.
type Who struct {
	Principal *auth.Principal
	Locale    string
	IP        string
}

// corePaths are the pages of the Core below /app, which no module may take.
var corePaths = []string{
	"account", "announcements", "brand", "clients", "comments", "contacts", "fields", "edit", "files", "filters", "fonts", "history", "hours", "invitations", "live", "logos", "messages", "modules", "notes", "notices", "photos", "reminders", "roles", "search", "sessions",
	"settings", "team", "to-sign", "two-factor",
}

var (
	kindRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	pathRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// Resources returns the screens of every module, in the order of the menu, without those that are Unlisted.
func (r *Registry) Resources() []*Resource {
	if r == nil {
		return nil
	}

	return r.resources
}

// Core returns a kind of record of the Core, or nil.
func (r *Registry) Core(kind string) *Resource { return r.Sibling(&Resource{Module: CoreID}, kind) }

// Sibling returns another kind of record of the same module, or nil.
func (r *Registry) Sibling(res *Resource, kind string) *Resource {
	return r.which(func(other *Resource) bool { return other.Module == res.Module && other.Kind == kind })
}

// which also finds the kinds of records that [Registry.Resources] leaves out.
func (r *Registry) which(is func(*Resource) bool) *Resource {
	for _, res := range slices.Concat(r.resources, r.unlisted) {
		if is(res) {
			return res
		}
	}

	return nil
}

func (r *Registry) addResources(m module) error {
	provider, ok := m.Module.(sdk.ResourceProvider)
	if !ok {
		return nil
	}
	id := m.manifest.ID
	for _, declared := range provider.Resources() {
		resource := &Resource{Resource: declared, Module: id}
		if err := resource.check(m.manifest); err != nil {
			return fmt.Errorf("modules: %s: %s: %w", id, declared.Kind, err)
		}
		if slices.ContainsFunc(r.resources, func(other *Resource) bool {
			return other.Path == resource.Path || other.Module == id && other.Kind == resource.Kind
		}) {
			return fmt.Errorf("modules: %s: another resource has the path or the kind of %s", id, declared.Kind)
		}
		if err := r.checkKeys(resource); err != nil {
			return err
		}
		resource.inPortal()
		resource.customize()
		r.resources = append(r.resources, resource)
	}
	for _, resource := range r.resources {
		if resource.Inside != "" && resource.Module == id {
			if around := r.Sibling(resource, resource.Inside); around == nil || around.Inside != "" {
				return fmt.Errorf("modules: %s: %s is Inside %q, which is not another kind of the module with a list", id, resource.Kind, resource.Inside)
			}
		}
		if resource.Import == nil || resource.Import.Into == "" {
			continue
		}
		if taker := r.Sibling(resource, resource.Import.Into); taker == nil || taker.Import == nil || taker.Import.Takers == nil {
			return fmt.Errorf("modules: %s: the Into of %s needs an Import with Takers", resource.Module, resource.Kind)
		}
	}

	return nil
}

func (r *Registry) checkKeys(resource *Resource) error {
	for _, key := range resource.TextKeys(resource.Module) {
		if !r.texts.Has(key) {
			return fmt.Errorf("%w: %s: %s is missing", ErrTexts, resource.Module, key)
		}
	}

	return nil
}

func (r *Resource) check(manifest sdk.Manifest) error {
	switch {
	case !kindRe.MatchString(r.Kind):
		return errors.New("the kind must be lowercase, such as project")
	case !pathRe.MatchString(r.Path) || r.Path != r.Module && !strings.HasPrefix(r.Path, r.Module+"-"):
		return fmt.Errorf("the path %q must be the id of the module, or start with it and a hyphen", r.Path)
	case slices.Contains(corePaths, r.Path):
		return fmt.Errorf("the path %q belongs to the Core", r.Path)
	case r.Gathers != nil && (r.Under == "" || r.List == nil || r.Show == nil || r.Form != nil || r.Save != nil || r.Copy != nil || r.Delete != nil || r.Import != nil || r.Inline || r.Own || len(r.Statuses) > 0):
		return errors.New("a kind that Gathers others is Under one of them, with List and Show, and nobody writes its records")
	case r.Gathers != nil:
	case r.List == nil && r.Inside == "" || r.Show == nil || r.Form == nil || r.Save == nil:
		return errors.New("List, Show, Form, and Save are required")
	case r.Inside != "" && (r.List != nil || r.Copy != nil || r.Inline || r.Search != nil || r.Import != nil || r.Matching != nil):
		return errors.New("a kind that is Inside another one has no list, no copy, no search, and no import")
	case r.Review == nil && (len(r.Statuses) > 0) != (r.SetStatus != nil), (len(r.Exports) > 0) != (r.Export != nil), r.Document != nil && r.Export == nil:
		return errors.New("SetStatus goes with Statuses, and Export and Document with Exports")
	case (r.Wholes != nil) != slices.ContainsFunc(r.Actions, func(action sdk.Action) bool { return action.Name == sdk.PartInto }):
		return errors.New("Wholes goes with the action " + sdk.PartInto)
	case r.Import != nil && (r.Import.Fields == nil || r.Import.Known == nil || r.Import.Save == nil || r.Import.Undo == nil):
		return errors.New("Import needs Fields, Known, Save, and Undo")
	case r.Briefs == nil && (len(r.Notices) > 0 || r.Day != nil), slices.ContainsFunc(r.Notices, func(kind sdk.NoticeKind) bool { return !slices.Contains(sdk.NoticeKinds, kind) }):
		return errors.New("Notices and Day need Briefs, and Notices only has kinds of sdk.NoticeKinds")
	case r.Delete != nil && r.Delete.Run == nil:
		return errors.New("Delete needs Run")
	case r.StatusesOf != nil && len(r.Statuses) == 0, r.StatusEditor != nil && (r.StatusesOf == nil || r.StatusEditor.Used == nil || r.StatusEditor.Save == nil):
		return errors.New("StatusesOf goes with Statuses, and StatusEditor with StatusesOf, Used, and Save")
	}
	if err := errors.Join(r.checkList(), r.checkLists(), r.checkLibrary(), r.checkBulk(), r.checkTalk(), r.checkFiles(), r.checkPortal(), r.checkReview(), r.checkPaying(), r.checkTimed(), r.checkAutomation(), r.checkPaper(), r.checkAsks(), r.checkWorks(), r.checkOverview(), r.checkReports(), r.checkStatement(), r.checkReady()); err != nil {
		return err
	}
	icons := []sdk.Icon{r.Icon}
	for _, status := range r.Statuses {
		icons = append(icons, status.Icon)
	}
	for _, icon := range icons {
		if !slices.Contains(sdk.Icons, icon) {
			return fmt.Errorf("the Core has no icon %q", icon)
		}
	}
	permissions := []string{r.Read, r.Write}
	if r.Delete != nil {
		permissions = append(permissions, r.Delete.Permission)
	}
	if r.StatusEditor != nil {
		permissions = append(permissions, r.StatusEditor.Permission)
	}
	if r.ListEditor != nil {
		permissions = append(permissions, r.ListEditor.Permission)
	}
	if r.Library != nil {
		permissions = append(permissions, r.Library.Permission)
	}
	if r.Portal != nil {
		permissions = append(permissions, r.Portal.Permission)
	}
	for _, action := range r.Actions {
		if action.Run == nil || !kindRe.MatchString(action.Name) {
			return fmt.Errorf("the action %q needs a lowercase name and Run", action.Name)
		}
		if action.Permission != "" {
			permissions = append(permissions, action.Permission)
		}
	}
	for _, ask := range r.Asks {
		permissions = append(permissions, ask.Permission)
	}
	if r.Reports != nil {
		for _, ask := range r.Reports.Asks {
			permissions = append(permissions, ask.Permission)
		}
	}
	for _, action := range r.Bulk {
		if action.Permission != "" {
			permissions = append(permissions, action.Permission)
		}
	}
	for _, permission := range permissions {
		if !slices.Contains(manifest.Permissions.Agency, permission) {
			return fmt.Errorf("the manifest does not declare the permission %q", permission)
		}
	}

	return nil
}

func (r *Resource) checkList() error {
	switch list := r.ListEditor; {
	case list == nil:
		return nil
	case !kindRe.MatchString(list.Name) || slices.Contains([]string{"statuses", "ids", "import"}, list.Name) || list.Items == nil || list.Save == nil:
		return errors.New("ListEditor needs a lowercase name of its own, Items, and Save")
	case !slices.Contains(sdk.Icons, list.Icon):
		return fmt.Errorf("the Core has no icon %q", list.Icon)
	}

	return nil
}

// checkLists also refuses the name of another page of the same kind of record.
func (r *Resource) checkLists() error {
	names := []string{"new", "ids", "look", "bulk", "import", "overview", "statement", "ready", "statuses", "templates"}
	if r.ListEditor != nil {
		names = append(names, r.ListEditor.Name)
	}
	for _, list := range r.Lists {
		if !kindRe.MatchString(list.Name) || slices.Contains(names, list.Name) || r.List == nil || r.Inside != "" || r.Inline || r.Board != nil {
			return fmt.Errorf("the list %q needs a lowercase name of its own, and List without Inline or Board", list.Name)
		}
		names = append(names, list.Name)
	}

	return nil
}

func (r *Resource) checkLibrary() error {
	library := r.Library
	switch {
	case library == nil:
		return nil
	case len(library.Shelves) == 0 || library.List == nil || library.Form == nil || library.Save == nil || library.Copy == nil || library.Delete == nil:
		return errors.New("Library needs Shelves, List, Form, Save, Copy, and Delete")
	}
	icons := []sdk.Icon{library.Icon}
	for _, shelf := range library.Shelves {
		if !kindRe.MatchString(shelf.Name) {
			return fmt.Errorf("the shelf %q needs a lowercase name", shelf.Name)
		}
		icons = append(icons, shelf.Icon)
	}
	for _, icon := range icons {
		if !slices.Contains(sdk.Icons, icon) {
			return fmt.Errorf("the Core has no icon %q", icon)
		}
	}

	return nil
}

// checkAsks also looks for two with the same name, because the address of an ask has only it.
func (r *Resource) checkAsks() error {
	names, all := map[string]bool{}, r.Asks
	if r.Reports != nil { // Both share the keys of their texts.
		all = append(slices.Clone(all), r.Reports.Asks...)
	}
	for _, ask := range all {
		if !kindRe.MatchString(ask.Name) || names[ask.Name] || ask.Form == nil || ask.Look == nil && ask.Run == nil || ask.Permission == "" {
			return fmt.Errorf("the ask %q needs a lowercase name of its own, a permission, Form, and Look or Run", ask.Name)
		}
		names[ask.Name] = true
	}

	return nil
}

func (r *Resource) checkTalk() error {
	if r.Talk != nil && (r.Talk.Crowd == nil || r.Briefs == nil) {
		return errors.New("Talk needs Crowd and Briefs")
	}

	return nil
}

func (r *Resource) checkFiles() error {
	if r.Files != nil && (r.Files.Keeps == nil || r.Briefs == nil) {
		return errors.New("Files needs Keeps and Briefs")
	}
	if r.Files != nil && (r.Files.OfClient == nil) != (r.Files.Clients == nil) {
		return errors.New("Files needs OfClient and Clients, or none of them")
	}

	return nil
}

func (r *Resource) checkReview() error {
	if review := r.Review; review != nil {
		if review.Of == nil || review.Moved == nil || review.Reasons == nil || review.Waiting == nil || r.Briefs == nil || r.Talk == nil || r.Files == nil {
			return errors.New("Review needs Of, Moved, Reasons, Waiting, Briefs, Talk, and Files")
		}
		if r.Copy != nil || !r.Inline {
			return errors.New("Review needs Inline, and nobody copies its versions at once")
		}
		for _, kind := range []sdk.NoticeKind{sdk.NoticeAssigned, sdk.NoticeStatus} {
			if !slices.Contains(r.Notices, kind) {
				return fmt.Errorf("Review needs the notice %q", kind)
			}
		}
	}
	if r.Review != nil && r.Review.Client != nil {
		if err := r.checkClientReview(); err != nil {
			return err
		}
	}
	for _, key := range r.Beside {
		if module, kind, ok := strings.Cut(key, "."); !ok || !kindRe.MatchString(module) || !kindRe.MatchString(kind) {
			return fmt.Errorf("Beside needs keys such as projects.task, and not %q", key)
		}
	}

	return nil
}

func (r *Resource) checkOverview() error {
	if r.Overview != nil && (r.Overview.Sees == nil || r.Overview.Read == nil || r.Inside != "") {
		return errors.New("Overview needs Sees, Read, and a list that leads to it")
	}
	if r.Overview != nil && r.Overview.First != "" && r.Under != "" {
		return errors.New("Overview.First is for the kind that has the place in the menu")
	}

	return nil
}

func (r *Resource) checkReports() error {
	if r.Reports == nil {
		return nil
	}
	if r.Reports.Sees == nil || r.Reports.Need == "" || len(r.Reports.Modes) == 0 || r.Inside != "" || r.Under != "" {
		return errors.New("Reports needs Sees, Need, a mode, and the place in the menu")
	}
	if file := r.Reports.File; file != nil {
		if file.Look == nil || file.Read == nil || len(file.Items) == 0 || slices.ContainsFunc(file.Items, func(one sdk.FileItem) bool { return !kindRe.MatchString(one.Name) }) {
			return errors.New("the File of Reports needs Look, Read, and items with lowercase names")
		}
	}
	for _, mode := range r.Reports.Modes {
		if (mode.File != "") && r.Reports.File == nil {
			return fmt.Errorf("the mode %q of Reports has a button, and there is no File", mode.Name)
		}
		if !kindRe.MatchString(mode.Name) || len(mode.Views) == 0 {
			return fmt.Errorf("the mode %q of Reports needs a lowercase name and a page", mode.Name)
		}
		for _, view := range mode.Views {
			if !kindRe.MatchString(view.Name) || view.Read == nil {
				return fmt.Errorf("the page %q of Reports needs a lowercase name and Read", view.Name)
			}
		}
	}

	return nil
}

func (r *Resource) checkBulk() error {
	if (len(r.Bulk) > 0 || r.ExportMany != nil) && r.Matching == nil {
		return errors.New("Bulk and ExportMany need Matching")
	}
	for _, action := range r.Bulk {
		if action.Each == nil || !kindRe.MatchString(action.Name) || action.Name == ExportMany {
			return fmt.Errorf("the change %q needs a lowercase name of its own and Each", action.Name)
		}
		if !slices.Contains(sdk.Icons, action.Icon) {
			return fmt.Errorf("the Core has no icon %q", action.Icon)
		}
	}

	return nil
}

// Read runs fn in a read-only transaction as the person, who needs to read the resource.
func (r *Registry) Read(ctx context.Context, db *sql.DB, who Who, res *Resource, fn func(context.Context, sdk.Tx) error) error {
	return r.run(ctx, db, who, res, true, "", &Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) { return "", fn(ctx, tx) })
}

// Outcome is what a change leaves for whoever asked for it.
type Outcome struct {
	// Key is the text that the module chose with sdk.Tx.Say, or empty.
	Key    string
	Values map[string]any
	// Offer goes beside that text, or is nil.
	Offer *sdk.Offer
	// Details go to the audit trail. They must not hold secrets.
	Details map[string]any
}

// Change runs fn in a transaction as the person, who needs to read the resource and also permission,
// unless it is empty. The audit trail records the action on the record whose ID fn returns.
func (r *Registry) Change(ctx context.Context, db *sql.DB, who Who, res *Resource, permission, action string, outcome *Outcome, fn func(context.Context, sdk.Tx) (id string, err error)) error {
	if permission != "" && !who.Principal.HasPermission(permission) {
		return sdk.ErrNotFound
	}

	return r.run(ctx, db, who, res, false, action, outcome, fn)
}

func (r *Registry) run(ctx context.Context, db *sql.DB, who Who, res *Resource, readOnly bool, action string, outcome *Outcome, fn func(context.Context, sdk.Tx) (string, error)) error {
	p := who.Principal
	if !res.Allows(p) {
		return sdk.ErrNotFound
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), db, &sql.TxOptions{ReadOnly: readOnly}, func(ctx context.Context, tx *sql.Tx) error {
		run := &request{tx: tx, reg: r, module: res.Module, who: who, told: &[]Event{}, Outcome: outcome}
		id, err := fn(ctx, run)
		if err != nil || action == "" {
			return err
		}
		if err := run.leave(ctx); err != nil {
			return err
		}

		if outcome.Details == nil {
			outcome.Details = map[string]any{}
		}

		return auth.AuditChange(ctx, tx, p, res.Module+"."+res.Kind+"."+action, res.Kind, id, who.IP, outcome.Details)
	})
}
