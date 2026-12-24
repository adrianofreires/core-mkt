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
}

// Who is the person of a request.
type Who struct {
	Principal *auth.Principal
	Locale    string
	IP        string
}

// corePaths are the pages of the Core below /app, which no module may take.
var corePaths = []string{"clients", "invitations", "logos", "modules", "roles", "sessions", "team", "two-factor"}

var (
	kindRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	pathRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// Resources returns the screens of every module, in the order of the menu.
func (r *Registry) Resources() []*Resource {
	if r == nil {
		return nil
	}

	return r.resources
}

func (r *Registry) addResources(m module) error {
	provider, ok := m.Module.(sdk.ResourceProvider)
	if !ok {
		return nil
	}
	id := m.manifest.ID
	for _, declared := range provider.Resources() {
		resource := &Resource{declared, id}
		if err := resource.check(m.manifest); err != nil {
			return fmt.Errorf("modules: %s: %s: %w", id, declared.Kind, err)
		}
		if slices.ContainsFunc(r.resources, func(other *Resource) bool {
			return other.Path == resource.Path || other.Module == id && other.Kind == resource.Kind
		}) {
			return fmt.Errorf("modules: %s: another resource has the path or the kind of %s", id, declared.Kind)
		}
		for _, key := range resource.TextKeys(id) {
			if !r.texts.Has(key) {
				return fmt.Errorf("modules: %s: the text %s is missing", id, key)
			}
		}
		r.resources = append(r.resources, resource)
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
	case r.List == nil || r.Show == nil || r.Form == nil || r.Save == nil:
		return errors.New("List, Show, Form, and Save are required")
	case (len(r.Statuses) > 0) != (r.SetStatus != nil), (len(r.Exports) > 0) != (r.Export != nil):
		return errors.New("SetStatus goes with Statuses, and Export with Exports")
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
	for _, action := range r.Actions {
		if action.Run == nil || !kindRe.MatchString(action.Name) {
			return fmt.Errorf("the action %q needs a lowercase name and Run", action.Name)
		}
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

// Read runs fn in a read-only transaction as the person, who needs to read the resource.
func (r *Registry) Read(ctx context.Context, db *sql.DB, who Who, res *Resource, fn func(context.Context, sdk.Tx) error) error {
	return r.run(ctx, db, who, res, true, "", func(ctx context.Context, tx sdk.Tx) (string, error) { return "", fn(ctx, tx) })
}

// Change runs fn in a transaction as the person, who needs to read the resource and also permission,
// unless it is empty. The audit trail records the action on the record whose ID fn returns.
func (r *Registry) Change(ctx context.Context, db *sql.DB, who Who, res *Resource, permission, action string, fn func(context.Context, sdk.Tx) (id string, err error)) error {
	if permission != "" && !who.Principal.HasPermission(permission) {
		return sdk.ErrNotFound
	}

	return r.run(ctx, db, who, res, false, action, fn)
}

func (r *Registry) run(ctx context.Context, db *sql.DB, who Who, res *Resource, readOnly bool, action string, fn func(context.Context, sdk.Tx) (string, error)) error {
	p := who.Principal
	if !p.HasPermission(res.Read) {
		return sdk.ErrNotFound
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), db, &sql.TxOptions{ReadOnly: readOnly}, func(ctx context.Context, tx *sql.Tx) error {
		id, err := fn(ctx, &request{tx, r, res.Module, who})
		if err != nil || action == "" {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, res.Module+"."+res.Kind+"."+action, res.Kind, id, who.IP)
	})
}
