// Package modules connects the modules compiled into the binary to the Core: it checks them, brings
// the database up to date for them, and lets each agency turn them on and off (ADR-03).
package modules

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/migrator"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Entry is a module of modules.yaml and its code.
type Entry struct {
	ID      string
	Version string
	Module  sdk.Module
	// Fixed is a part of the system: on in every agency, which cannot turn it off.
	Fixed bool
}

// Registry holds the modules of this binary, each one after those it requires.
type Registry struct {
	modules    []module
	nodes      []migrator.ModuleNode
	migrations []sdk.Migration
	texts      *i18n.Catalogs
	resources  []*Resource
	unlisted   []*Resource
	packs      []*Pack
	gateways   []*Gateway
	noPortal   bool        // The server keeps the Client Portal closed: see WithoutPortal.
	door       portal.Door // Who of the clients the server lets in: see Behind.
	offers     PayOffers   // Nil in a binary without the services that receive money: see Charging.
}

type module struct {
	sdk.Module
	manifest sdk.Manifest
	fixed    bool
}

// New checks the modules. An error means that the application must not start. own are the records of the
// Core, which show in the same kind of list.
func New(entries []Entry, own ...*Resource) (*Registry, error) {
	r := &Registry{texts: i18n.Core()}
	byID := make(map[string]module, len(entries))
	for _, entry := range entries {
		m := module{entry.Module, entry.Module.Manifest(), entry.Fixed}
		if err := m.check(entry); err != nil {
			return nil, err
		}
		var err error
		if r.texts, err = r.texts.With(m.manifest.ID, m.Translations()); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTexts, err)
		}
		if err := m.checkTexts(r.texts); err != nil {
			return nil, err
		}
		byID[m.manifest.ID] = m
		r.nodes = append(r.nodes, migrator.ModuleNode{ID: m.manifest.ID, Requires: m.manifest.Requires, Schema: m.manifest.Schema()})
		r.migrations = append(r.migrations, m.Migrations()...)
	}

	order, err := migrator.SortModules(r.nodes)
	if err != nil {
		return nil, err
	}
	for _, id := range order {
		for _, other := range byID[id].manifest.Requires {
			if byID[id].fixed && !byID[other].fixed {
				return nil, fmt.Errorf("modules: %s is fixed, so %s, which it requires, must be fixed too", id, other)
			}
		}
		r.modules = append(r.modules, byID[id])
		if err := r.addResources(byID[id]); err != nil {
			return nil, err
		}
		if err := errors.Join(r.addPack(byID[id]), r.addGateways(byID[id])); err != nil {
			return nil, err
		}
	}
	if err := r.share(); err != nil {
		return nil, err
	}
	for _, resource := range own {
		if err := errors.Join(resource.checkBulk(), resource.checkTalk(), resource.checkFiles(), r.checkKeys(resource)); err != nil {
			return nil, err
		}
		resource.customize()
		if resource.Unlisted {
			r.unlisted = append(r.unlisted, resource)
		} else {
			r.resources = append(r.resources, resource)
		}
	}

	return r, nil
}

func (m module) check(entry Entry) error {
	if err := m.manifest.Validate(); err != nil {
		return err
	}
	if m.manifest.ID != entry.ID || m.manifest.Version != entry.Version {
		return fmt.Errorf("modules: modules.yaml declares %s %s, but the code is %s %s", entry.ID, entry.Version, m.manifest.ID, m.manifest.Version)
	}
	if err := sdk.Supports(m.manifest.CoreSDKVersion); err != nil {
		return fmt.Errorf("modules: %s: %w", entry.ID, err)
	}
	versions := map[string]bool{}
	for _, migration := range m.Migrations() {
		if migration.ModuleID != entry.ID || migration.Version == "" || migration.UpSQL == "" || versions[migration.Version] {
			return fmt.Errorf("modules: %s: the migration %q %q needs the module's id, a version of its own, and SQL", entry.ID, migration.Version, migration.Name)
		}
		versions[migration.Version] = true
	}

	return nil
}

func (m module) checkTexts(texts *i18n.Catalogs) error {
	keys := []string{m.manifest.NameKey(), m.manifest.DescriptionKey()}
	for _, permission := range m.manifest.Permissions.Agency {
		keys = append(keys, m.manifest.PermissionTextKey(permission))
	}
	for _, permission := range m.manifest.Permissions.Portal {
		keys = append(keys, m.manifest.PermissionTextKey(permission))
	}
	for _, policy := range m.manifest.PortalPolicies {
		keys = append(keys, policy.DescriptionKey)
	}
	for _, key := range keys {
		if !texts.Has(key) {
			return fmt.Errorf("%w: %s: %s is missing from lang/%s.json", ErrTexts, m.manifest.ID, key, i18n.Source)
		}
	}

	return nil
}

// ErrTexts is what New returns for a module whose texts are missing or wrong.
var ErrTexts = errors.New("modules: the texts of a module")

// Empty reports that the binary has no modules.
func (r *Registry) Empty() bool { return len(r.modules) == 0 }

// Optional reports that an agency has a module to turn on or off.
func (r *Registry) Optional() bool {
	return slices.ContainsFunc(r.modules, func(m module) bool { return !m.fixed })
}

// Texts returns the catalogs of the Core and of every module.
func (r *Registry) Texts() *i18n.Catalogs { return r.texts }

func (r *Registry) find(id string) (module, bool) {
	for _, m := range r.modules {
		if m.manifest.ID == id {
			return m, true
		}
	}

	return module{}, false
}

// Migrate runs the pending migrations of the modules and then registers their permissions. It needs
// the login of the migrator, after the Core's own migrations.
func (r *Registry) Migrate(ctx context.Context, db *sql.DB) (int, error) {
	if r.Empty() {
		return 0, nil
	}
	applied, err := (migrator.Runner{}).Apply(ctx, db, r.nodes, r.migrations)
	if err != nil {
		return applied, err
	}
	if err := r.register(ctx, db); err != nil {
		return applied, fmt.Errorf("modules: register permissions: %w", err)
	}

	return applied, nil
}

// Pending counts what Migrate still has to do. It only reads, so the application role can call it.
func (r *Registry) Pending(ctx context.Context, db *sql.DB) (int, error) {
	if r.Empty() {
		return 0, nil
	}
	pending, err := migrator.Pending(ctx, db, r.migrations)
	if err != nil {
		return 0, err
	}
	schemas := make([]string, len(r.nodes))
	for i, node := range r.nodes {
		schemas[i] = node.Schema
	}
	unshared, err := migrator.Unshared(ctx, db, schemas)
	if err != nil {
		return 0, err
	}
	var unregistered int
	c := r.catalog()
	err = db.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM UNNEST($1::text[]) k (key) WHERE NOT EXISTS (SELECT 1 FROM core.permissions p WHERE p.key = k.key))
		     + (SELECT count(*) FROM core.permissions p WHERE p.always_on <> (p.module_id = ANY(COALESCE($3::text[], '{}'))))
		     + (SELECT count(*) FROM UNNEST($2::text[]) k (key) WHERE NOT EXISTS (SELECT 1 FROM core.portal_policy_definitions d WHERE d.policy_key = k.key))`,
		c.permissions.keys, c.policies.keys, r.fixed()).Scan(&unregistered)
	if err != nil {
		return 0, fmt.Errorf("modules: read the permissions: %w", err)
	}

	return pending + unshared + unregistered, nil
}

// columns are the rows of a catalog, as the arrays that UNNEST takes.
type columns struct{ keys, modules, scopes, texts []string }

func (c *columns) add(key, moduleID, scope, text string) {
	c.keys, c.modules = append(c.keys, key), append(c.modules, moduleID)
	c.scopes, c.texts = append(c.scopes, scope), append(c.texts, text)
}

type catalog struct{ permissions, policies columns }

func (r *Registry) catalog() (c catalog) {
	for _, m := range r.modules {
		id := m.manifest.ID
		for _, key := range m.manifest.Permissions.Agency {
			c.permissions.add(key, id, "agency", m.manifest.PermissionTextKey(key))
		}
		for _, key := range m.manifest.Permissions.Portal {
			c.permissions.add(key, id, "portal", m.manifest.PermissionTextKey(key))
		}
		for _, policy := range m.manifest.PortalPolicies {
			c.policies.add(policy.Key, id, "", policy.DescriptionKey)
		}
	}

	return c
}

// fixed lists the modules that are always on.
func (r *Registry) fixed() (ids []string) {
	for _, m := range r.modules {
		if m.fixed {
			ids = append(ids, m.manifest.ID)
		}
	}

	return ids
}

// register adds the new permissions to the catalog and gives those of the agency to the owners of
// every agency, who hold them all. Other roles change only when someone changes them.
func (r *Registry) register(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { err = cmp.Or(err, ignoreDone(tx.Rollback())) }()

	c := r.catalog()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
		SELECT key, module_id, FALSE, text FROM UNNEST($1::text[], $2::text[], $3::text[]) p (key, module_id, text)
		ON CONFLICT (policy_key) DO NOTHING`, c.policies.keys, c.policies.modules, c.policies.texts); err != nil {
		return err
	}
	added, err := tx.ExecContext(ctx, `
		INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
		SELECT key, module_id, scope, text, FALSE FROM UNNEST($1::text[], $2::text[], $3::text[], $4::text[]) p (key, module_id, scope, text)
		ON CONFLICT (key) DO NOTHING`, c.permissions.keys, c.permissions.modules, c.permissions.scopes, c.permissions.texts)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.permissions SET always_on = NOT always_on
		WHERE always_on <> (module_id = ANY(COALESCE($1::text[], '{}')))`, r.fixed()); err != nil {
		return err
	}
	if n, err := added.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return tx.Commit()
	}

	// FORCE ROW LEVEL SECURITY hides the roles of every agency from their owner, erp_migrator, and the
	// INSERT would succeed without a single row. Nobody else can read the tables until the commit.
	for _, statement := range []string{
		`ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY`,
		`ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY`,
		`INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
		 SELECT r.tenant_id, r.id, p.key, p.actor_scope
		 FROM core.roles r JOIN core.permissions p ON p.actor_scope = r.actor_scope
		 WHERE r.slug = 'owner' AND r.is_system AND r.actor_scope = 'agency' AND r.deleted_at IS NULL AND p.module_id <> 'core'
		 ON CONFLICT DO NOTHING`,
		`ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY`,
		`ALTER TABLE core.roles FORCE ROW LEVEL SECURITY`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func ignoreDone(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}

	return err
}
