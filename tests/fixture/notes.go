// Package fixture has modules that exist only in tests. Like any module, they use nothing but the SDK.
package fixture

import (
	"context"
	"io/fs"
	"testing/fstest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Module is a module that a test can change.
type Module struct {
	Declared sdk.Manifest
	SQL      []sdk.Migration
	Texts    map[string]string // Contents by locale.
	Fixed    bool
	OnEnable func(ctx context.Context, tenantID string) error
}

func (m *Module) Manifest() sdk.Manifest { return m.Declared }

func (m *Module) Migrations() []sdk.Migration { return m.SQL }

func (m *Module) Translations() fs.FS {
	files := fstest.MapFS{}
	for locale, texts := range m.Texts {
		files["lang/"+locale+".json"] = &fstest.MapFile{Data: []byte(texts)}
	}

	return files
}

func (m *Module) OnTenantEnable(ctx context.Context, tenantID string) error {
	if m.OnEnable == nil {
		return nil
	}

	return m.OnEnable(ctx, tenantID)
}

// Notes is a module with one table.
func Notes() *Module {
	return &Module{
		Declared: sdk.Manifest{
			ID: "notes", Version: "0.1.0", CoreSDKVersion: sdk.Version, Kind: sdk.ModuleKindDomain,
			License: "LicenseRef-Core-MKT", UIMode: sdk.UIModeDeclarative,
			Permissions:    sdk.PermissionsManifest{Agency: []string{"notes.read", "notes.write"}, Portal: []string{"notes.portal.read"}},
			PortalPolicies: []sdk.PortalPolicyDef{{Key: "notes.portal.enabled", DescriptionKey: "notes.portal_policy.enabled"}},
		},
		SQL: []sdk.Migration{{ModuleID: "notes", Version: "0001", Name: "notes", UpSQL: `
			CREATE TABLE notes (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
				body TEXT NOT NULL
			);
			ALTER TABLE notes ENABLE ROW LEVEL SECURITY;
			ALTER TABLE notes FORCE ROW LEVEL SECURITY;
			CREATE POLICY notes_tenant ON notes FOR ALL TO erp_app
				USING (tenant_id = core.rls_tenant_id()) WITH CHECK (tenant_id = core.rls_tenant_id());`}},
		Texts: map[string]string{
			"en": `{
				"notes.module.name": "Notes", "notes.module.description": "Short texts for the team.",
				"notes.permissions.read": "View notes", "notes.permissions.write": "Write notes",
				"notes.permissions.portal_read": "View shared notes", "notes.portal_policy.enabled": "Show notes"}`,
			"pt-BR": `{
				"notes.module.name": "Anotações", "notes.module.description": "Textos curtos para a equipe.",
				"notes.permissions.read": "Ver anotações", "notes.permissions.write": "Escrever anotações",
				"notes.permissions.portal_read": "Ver anotações compartilhadas", "notes.portal_policy.enabled": "Mostrar anotações"}`,
		},
	}
}

// Reminders is a module that requires Notes, and has no translation to Portuguese.
func Reminders() *Module {
	return &Module{
		Declared: sdk.Manifest{
			ID: "reminders", Version: "0.1.0", CoreSDKVersion: sdk.Version, Kind: sdk.ModuleKindDomain,
			License: "LicenseRef-Core-MKT", UIMode: sdk.UIModeDeclarative, Requires: []string{"notes"},
		},
		Texts: map[string]string{"en": `{"reminders.module.name": "Reminders", "reminders.module.description": "Notes with a date."}`},
	}
}
