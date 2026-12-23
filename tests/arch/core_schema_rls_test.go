package arch_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestCoreSchemaMigrationsApplyAndIdempotent(t *testing.T) {
	migratorURL, _ := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	ctx := context.Background()

	// 1. Apply all Core M1.1 migrations through the serialized topological runner.
	if _, err := schema.ApplyCore(ctx, migDB); err != nil {
		t.Fatalf("schema.ApplyCore failed: %v", err)
	}

	// 2. Re-applying must be idempotent (0 newly applied).
	again, err := schema.ApplyCore(ctx, migDB)
	if err != nil {
		t.Fatalf("idempotent schema.ApplyCore failed: %v", err)
	}
	if again != 0 {
		t.Fatalf("idempotent ApplyCore applied %d migrations, want 0", again)
	}

	// 3. Zero tables in schema public.
	var publicCount int
	if err := migDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_tables WHERE schemaname = 'public'`).Scan(&publicCount); err != nil {
		t.Fatalf("count public tables: %v", err)
	}
	if publicCount != 0 {
		t.Fatalf("expected 0 tables in public, found %d", publicCount)
	}

	// 4. Verify the M1.1 tables exist in core and that all but the two global catalogs have ENABLE + FORCE RLS.
	expectedRLSTables := map[string]bool{
		"tenants":                   true,
		"tenant_domains":            true,
		"tenant_modules":            true,
		"users":                     true,
		"permissions":               false,
		"roles":                     true,
		"role_permissions":          true,
		"parties":                   true,
		"memberships":               true,
		"portal_policy_definitions": false,
		"portal_policy_values":      true,
		"audit_logs":                true,
		"outbox_events":             true,
		"user_sessions":             true,
	}

	for tableName, wantRLS := range expectedRLSTables {
		var rlsEnabled, rlsForced bool
		err := migDB.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'core' AND c.relname = $1 AND c.relkind = 'r'
		`, tableName).Scan(&rlsEnabled, &rlsForced)
		if err != nil {
			t.Fatalf("core.%s missing or unreadable in pg_class: %v", tableName, err)
		}
		if wantRLS && (!rlsEnabled || !rlsForced) {
			t.Fatalf("core.%s RLS state = (enabled=%v, forced=%v), want (true, true)", tableName, rlsEnabled, rlsForced)
		}
	}

	// 5. Verify baseline catalogs were seeded with closed-by-default portal policies.
	var enabledDefaultPolicies int
	if err := migDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM core.portal_policy_definitions WHERE default_enabled = TRUE`).Scan(&enabledDefaultPolicies); err != nil {
		t.Fatalf("check portal_policy_definitions: %v", err)
	}
	if enabledDefaultPolicies != 0 {
		t.Fatalf("found %d portal_policy_definitions with default_enabled=TRUE; all must be closed by default", enabledDefaultPolicies)
	}
}

func TestCoreSchemaMultiTenantRLSIsolationAndPreviewGuard(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 4)
	controlDB := openControlDB(t)
	ctx := context.Background()

	if _, err := schema.ApplyCore(ctx, migDB); err != nil {
		t.Fatalf("schema.ApplyCore failed: %v", err)
	}

	const (
		tenantA       = "01940000-0000-7000-8000-000000000001"
		tenantB       = "01940000-0000-7000-8000-000000000002"
		domainA       = "01940000-0000-7000-8000-000000000011"
		domainB       = "01940000-0000-7000-8000-000000000012"
		userAgencyA   = "01940000-0000-7000-8000-000000000021"
		userClientA1  = "01940000-0000-7000-8000-000000000022"
		roleAgencyA   = "01940000-0000-7000-8000-000000000031"
		rolePortalA   = "01940000-0000-7000-8000-000000000032"
		partyAVisible = "01940000-0000-7000-8000-000000000041"
		partyAIntern  = "01940000-0000-7000-8000-000000000042"
		partyBVisible = "01940000-0000-7000-8000-000000000043"
		memberAgencyA = "01940000-0000-7000-8000-000000000051"
		memberClientA = "01940000-0000-7000-8000-000000000052"
		auditID1      = "01940000-0000-7000-8000-000000000061"
		auditID2      = "01940000-0000-7000-8000-000000000062"
		outboxID1     = "01940000-0000-7000-8000-000000000071"
		outboxID2     = "01940000-0000-7000-8000-000000000072"
		sessionID1    = "01940000-0000-7000-8000-000000000081"
	)

	cleanup := func() {
		// Delete tenant-scoped children first under each tenant context, then remove tenants under control plane.
		for _, tid := range []string{tenantA, tenantB} {
			tctx := sdk.WithTenantContext(context.Background(), sdk.TenantContext{
				TenantID:  tid,
				ActorType: sdk.ActorAgencyMember,
				DataScope: sdk.DataScopeAll,
			})
			_ = rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.user_sessions WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.memberships WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.role_permissions WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.roles WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.portal_policy_values WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.outbox_events WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.parties WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_modules WHERE tenant_id = $1`, tid)
				return nil
			})
		}
		_ = rls.WithControlPlaneTx(context.Background(), controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(txCtx, `UPDATE core.tenants SET primary_agency_domain_id = NULL, primary_portal_domain_id = NULL WHERE id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_domains WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenants WHERE id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.users WHERE id IN ($1, $2)`, userAgencyA, userClientA1)
			return nil
		})
	}
	cleanup()
	t.Cleanup(cleanup)

	// 1. Provision Tenant A and Tenant B via Control Plane TX (using least-privilege erp_app!).
	err := rls.WithControlPlaneTx(ctx, controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenants (id, slug, display_name, default_currency) VALUES
				($1, 'm1-agency-alpha', 'Agency Alpha', 'BRL'),
				($2, 'm1-agency-beta',  'Agency Beta',  'USD')
		`, tenantA, tenantB); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, tls_status) VALUES
				($1, $2, 'alpha.coremkt.test', 'both', 'custom_domain', 'verified', 'active'),
				($3, $4, 'beta.coremkt.test',  'both', 'custom_domain', 'verified', 'active')
		`, domainA, tenantA, domainB, tenantB); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			UPDATE core.tenants SET primary_agency_domain_id = $1, primary_portal_domain_id = $1 WHERE id = $2
		`, domainA, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.users (id, email, full_name) VALUES
				($1, 'owner@alpha.coremkt.test',  'Alice Owner'),
				($2, 'client@brand1.coremkt.test', 'Carlos Client')
		`, userAgencyA, userClientA1); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("control plane provisioning failed: %v", err)
	}

	// 2. Seed Tenant A roles, parties, memberships, audit log, outbox event, and session under Tenant A context.
	ctxAgencyA := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantA,
		ActorType: sdk.ActorAgencyMember,
		DataScope: sdk.DataScopeAll,
		UserID:    userAgencyA,
	})
	err = rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, is_system) VALUES
				($1, $3, 'agency_admin',  'core.roles.agency_admin',  'agency', TRUE),
				($2, $3, 'portal_member', 'core.roles.portal_member', 'portal', TRUE)
		`, roleAgencyA, rolePortalA, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES
				($1, $2, 'core.tenants.manage', 'agency'),
				($1, $3, 'core.portal.access',  'portal')
		`, tenantA, roleAgencyA, rolePortalA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility) VALUES
				($1, $3, 'organization', 'Brand Visible',  'client_visible'),
				($2, $3, 'organization', 'Secret Prospect','internal_only')
		`, partyAVisible, partyAIntern, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id, data_scope) VALUES
				($1, $3, $4, 'agency_member', 'agency', NULL, $6, 'all'),
				($2, $3, $5, 'client_user',   'portal', $7,   $8, 'own_only')
		`, memberAgencyA, memberClientA, tenantA, userAgencyA, userClientA1, roleAgencyA, partyAVisible, rolePortalA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, action, entity_type, entity_id)
			VALUES ($1, $2, 'agency_member', $3, 'party.created', 'party', $4)
		`, auditID1, tenantA, userAgencyA, partyAVisible); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.outbox_events (id, tenant_id, event_name, aggregate_type, aggregate_id, party_id, payload)
			VALUES ($1, $2, 'core.party.created.v1', 'party', $3, $3, '{"ok":true}'::jsonb)
		`, outboxID1, tenantA, partyAVisible); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed tenant A failed: %v", err)
	}
	// Sessions belong to Core: not even the agency admin can write them directly.
	err = rls.WithSystemTx(ctx, appDB, tenantA, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.user_sessions (id, tenant_id, user_id, membership_id, actor_type, hostname, token_hash, expires_at)
			VALUES ($1, $2, $3, $4, 'agency_member', 'alpha.coremkt.test', 'hash-alpha-001', $5)
		`, sessionID1, tenantA, userAgencyA, memberAgencyA, time.Now().Add(time.Hour))
		return err
	})
	if err != nil {
		t.Fatalf("seed session failed: %v", err)
	}

	// Seed Tenant B party under Tenant B context.
	ctxAgencyB := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantB,
		ActorType: sdk.ActorAgencyMember,
		DataScope: sdk.DataScopeAll,
	})
	err = rls.WithTenantTx(ctxAgencyB, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility)
			VALUES ($1, $2, 'organization', 'Beta Brand', 'client_visible')
		`, partyBVisible, tenantB)
		return err
	})
	if err != nil {
		t.Fatalf("seed tenant B failed: %v", err)
	}

	// 3. Structural RBAC scope guard: assigning an 'agency' permission to a 'portal' role MUST FAIL.
	err = rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
			VALUES ($1, $2, 'core.tenants.manage', 'portal')
		`, tenantA, rolePortalA)
		return err
	})
	if err == nil {
		t.Fatal("RBAC SCOPE VIOLATION: agency permission was assigned to a portal role")
	}

	// 4. Unscoped pooled queries MUST fail closed (0 rows on every RLS-protected table).
	for _, tbl := range []string{
		"core.tenants", "core.tenant_domains", "core.parties",
		"core.memberships", "core.roles", "core.outbox_events",
		"core.audit_logs", "core.user_sessions",
	} {
		var count int
		if err := appDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&count); err != nil {
			t.Fatalf("unscoped COUNT(%s) error: %v", tbl, err)
		}
		if count != 0 {
			t.Fatalf("FAIL-CLOSED VIOLATION: unscoped SELECT COUNT(*) FROM %s = %d, want 0", tbl, count)
		}
	}

	// 5. Host lookup transaction sees ONLY the matching host and owning tenant.
	err = rls.WithHostLookupTx(ctx, appDB, "ALPHA.COREMKT.TEST", func(txCtx context.Context, tx *sql.Tx) error {
		var hostCount int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.tenant_domains`).Scan(&hostCount); err != nil {
			return err
		}
		if hostCount != 1 {
			t.Fatalf("host lookup saw %d domains, want 1", hostCount)
		}
		var slug string
		if err := tx.QueryRowContext(txCtx, `SELECT slug FROM core.tenants`).Scan(&slug); err != nil {
			return err
		}
		if slug != "m1-agency-alpha" {
			t.Fatalf("host lookup resolved tenant %q, want m1-agency-alpha", slug)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithHostLookupTx failed: %v", err)
	}

	// 6. Agency A sees both of its parties (visible + internal), 0 rows from Tenant B, and cannot write to Tenant B.
	err = rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&count); err != nil {
			return err
		}
		if count != 2 {
			t.Fatalf("agency A saw %d parties, want 2", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("agency A select failed: %v", err)
	}

	if err := rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.parties (id, tenant_id, kind, display_name)
			VALUES ('01940000-0000-7000-8000-000000000099', $1, 'organization', 'Cross Tenant Leak')
		`, tenantB)
		return err
	}); err == nil {
		t.Fatal("CROSS-TENANT WRITE VIOLATION: agency A inserted into tenant B")
	}

	// 7. Client User A1 sees ONLY Party A1 (client_visible), NEVER Party A2 (internal_only), NEVER audit_logs.
	ctxClientA1 := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:     tenantA,
		ActorType:    sdk.ActorClientUser,
		UserID:       userClientA1,
		MembershipID: memberClientA,
		PartyID:      partyAVisible,
	})
	err = rls.WithTenantTx(ctxClientA1, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		var partyCount int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&partyCount); err != nil {
			return err
		}
		if partyCount != 1 {
			t.Fatalf("client_user saw %d parties, want 1 (only own client_visible party)", partyCount)
		}
		var visibleID string
		if err := tx.QueryRowContext(txCtx, `SELECT id FROM core.parties`).Scan(&visibleID); err != nil {
			return err
		}
		if visibleID != partyAVisible {
			t.Fatalf("client_user saw party %s, want %s", visibleID, partyAVisible)
		}

		// Client user must never read audit_logs.
		var auditCount int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.audit_logs`).Scan(&auditCount); err != nil {
			return err
		}
		if auditCount != 0 {
			t.Fatalf("AUDIT LEAK: client_user saw %d audit_logs, want 0", auditCount)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("client_user select failed: %v", err)
	}

	// 8. Portal Preview (is_preview = true): read fidelity matches client_user, ALL domain writes blocked, hidden audit INSERT allowed.
	ctxPreviewA1 := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:           tenantA,
		ActorType:          sdk.ActorClientUser,
		UserID:             userClientA1,
		MembershipID:       memberClientA,
		PartyID:            partyAVisible,
		IsPreview:          true,
		ImpersonatorUserID: userAgencyA,
	})

	// 8a. Read succeeds with identical client visibility.
	err = rls.WithTenantTx(ctxPreviewA1, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			t.Fatalf("preview saw %d parties, want 1", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("preview read failed: %v", err)
	}

	// 8b. Outbox INSERT during preview MUST fail (no side-effect webhooks/notifications in preview).
	if err := rls.WithTenantTx(ctxPreviewA1, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.outbox_events (id, tenant_id, event_name, aggregate_type, aggregate_id)
			VALUES ($1, $2, 'core.preview.should_fail.v1', 'party', $3)
		`, outboxID2, tenantA, partyAVisible)
		return err
	}); err == nil {
		t.Fatal("PREVIEW WRITE VIOLATION: outbox_events INSERT succeeded while is_preview = true")
	}

	// 8c. Even an agency_member context with IsPreview=true cannot UPDATE or DELETE parties.
	ctxPreviewAgency := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantA,
		ActorType: sdk.ActorAgencyMember,
		DataScope: sdk.DataScopeAll,
		IsPreview: true,
	})
	if err := rls.WithTenantTx(ctxPreviewAgency, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `UPDATE core.parties SET display_name = 'Mutated In Preview' WHERE id = $1`, partyAVisible)
		return err
	}); err == nil {
		t.Fatal("PREVIEW WRITE VIOLATION: parties UPDATE succeeded while is_preview = true")
	}

	err = rls.WithTenantTx(ctxPreviewAgency, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(txCtx, `DELETE FROM core.parties WHERE id = $1`, partyAVisible)
		if err != nil {
			return err
		}
		affected, _ := res.RowsAffected()
		if affected != 0 {
			t.Fatalf("PREVIEW DELETE VIOLATION: deleted %d rows while is_preview = true", affected)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("preview delete check failed unexpectedly: %v", err)
	}

	// 8d. Hidden audit log INSERT succeeds during preview, and UPDATE/DELETE on audit_logs are blocked (append-only).
	err = rls.WithTenantTx(ctxPreviewA1, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, impersonator_user_id, is_preview, action, entity_type, entity_id)
			VALUES ($1, $2, 'client_user', $3, $4, TRUE, 'portal.preview.viewed', 'party', $5)
		`, auditID2, tenantA, userClientA1, userAgencyA, partyAVisible)
		return err
	})
	if err != nil {
		t.Fatalf("hidden preview audit_log INSERT failed: %v", err)
	}

	if err := rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM core.audit_logs WHERE id = $1`, auditID1)
		return err
	}); err == nil {
		t.Fatal("APPEND-ONLY VIOLATION: erp_app was allowed to DELETE from audit_logs")
	}
}
