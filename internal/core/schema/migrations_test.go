package schema

import (
	"fmt"
	"strings"
	"testing"
)

func TestEmbeddedCoreMigrationsLoadInOrder(t *testing.T) {
	ms, err := Migrations()
	if err != nil {
		t.Fatalf("Migrations() error: %v", err)
	}
	if len(ms) != 54 {
		t.Fatalf("got %d core migrations, want 54", len(ms))
	}

	wantVersions := []string{"0001", "0002", "0003", "0004", "0005", "0006", "0007", "0008", "0009", "0010", "0011", "0012", "0013", "0014", "0015", "0016", "0017", "0018", "0019", "0020", "0021", "0022", "0023", "0024", "0025", "0026", "0027", "0028", "0029", "0030", "0031", "0032"}
	for i, want := range wantVersions {
		if ms[i].ModuleID != ModuleID {
			t.Errorf("migration[%d].ModuleID = %q, want %q", i, ms[i].ModuleID, ModuleID)
		}
		if ms[i].Version != want {
			t.Errorf("migration[%d].Version = %q, want %q", i, ms[i].Version, want)
		}
		if strings.TrimSpace(ms[i].UpSQL) == "" {
			t.Errorf("migration[%d] UpSQL is empty", i)
		}
	}
}

func TestCoreMigrationsEnforceForcedRLSAndZeroPublicDDL(t *testing.T) {
	ms, err := Migrations()
	if err != nil {
		t.Fatalf("Migrations() error: %v", err)
	}

	var combined strings.Builder
	for _, m := range ms {
		combined.WriteString(m.UpSQL)
		combined.WriteString("\n")
	}
	sqlText := combined.String()

	if strings.Contains(strings.ToLower(sqlText), "create table public.") {
		t.Fatal("core migrations must never create tables in schema public")
	}

	rlsTables := []string{
		"core.tenants",
		"core.tenant_domains",
		"core.tenant_modules",
		"core.tenant_logos",
		"core.roles",
		"core.role_permissions",
		"core.parties",
		"core.party_roles",
		"core.party_relationships",
		"core.memberships",
		"core.portal_policy_values",
		"core.audit_logs",
		"core.outbox_events",
		"core.user_sessions",
		"core.handoff_tokens",
		"core.tenant_secrets",
		"core.guest_links",
		"core.guest_sessions",
		"core.users",
		"core.user_credentials",
		"core.party_assignments",
		"core.legal_identifiers",
		"core.invitations",
		"core.password_resets",
	}

	for _, tbl := range rlsTables {
		enableStmt := fmt.Sprintf("ALTER TABLE %s ENABLE ROW LEVEL SECURITY;", tbl)
		forceStmt := fmt.Sprintf("ALTER TABLE %s FORCE ROW LEVEL SECURITY;", tbl)
		if !strings.Contains(sqlText, enableStmt) {
			t.Errorf("missing %q in core migrations", enableStmt)
		}
		if !strings.Contains(sqlText, forceStmt) {
			t.Errorf("missing %q in core migrations", forceStmt)
		}
	}
}
