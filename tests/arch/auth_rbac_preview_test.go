package arch_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestAuthSessionsRBACPortalTransparencyAndPreviewPostgres(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 4)
	controlDB := openControlDB(t)
	ctx := context.Background()

	if _, err := schema.ApplyCore(ctx, migDB); err != nil {
		t.Fatalf("schema.ApplyCore failed: %v", err)
	}

	// Verify core.handoff_tokens has ENABLE + FORCE ROW LEVEL SECURITY in pg_class.
	var rlsEnabled, rlsForced bool
	if err := migDB.QueryRowContext(ctx, `
		SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'core' AND c.relname = 'handoff_tokens' AND c.relkind = 'r'
	`).Scan(&rlsEnabled, &rlsForced); err != nil {
		t.Fatalf("core.handoff_tokens missing: %v", err)
	}
	if !rlsEnabled || !rlsForced {
		t.Fatalf("core.handoff_tokens RLS = (enabled=%v, forced=%v), want (true, true)", rlsEnabled, rlsForced)
	}

	const (
		tenantA         = "01940000-0000-7000-8000-000000000301"
		domainAgency    = "01940000-0000-7000-8000-000000000311"
		domainPortal    = "01940000-0000-7000-8000-000000000312"
		userAdmin       = "01940000-0000-7000-8000-000000000321"
		userNoImperson  = "01940000-0000-7000-8000-000000000322"
		userClient      = "01940000-0000-7000-8000-000000000323"
		roleAdmin       = "01940000-0000-7000-8000-000000000331"
		roleOperator    = "01940000-0000-7000-8000-000000000332"
		rolePortal      = "01940000-0000-7000-8000-000000000333"
		partyVisible    = "01940000-0000-7000-8000-000000000341"
		partyOther      = "01940000-0000-7000-8000-000000000342"
		memberAdmin     = "01940000-0000-7000-8000-000000000351"
		memberOperator  = "01940000-0000-7000-8000-000000000352"
		memberClient    = "01940000-0000-7000-8000-000000000353"
		policyValTenant = "01940000-0000-7000-8000-000000000361"
		policyValParty  = "01940000-0000-7000-8000-000000000362"
	)

	cleanup := func() {
		tctx := sdk.WithTenantContext(context.Background(), sdk.TenantContext{
			TenantID:  tenantA,
			ActorType: sdk.ActorAgencyMember,
			DataScope: sdk.DataScopeAll,
		})
		_ = rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.handoff_tokens WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.user_sessions WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.portal_policy_values WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_modules WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.memberships WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.role_permissions WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.roles WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.parties WHERE tenant_id = $1`, tenantA)
			return nil
		})
		_ = rls.WithControlPlaneTx(context.Background(), controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(txCtx, `UPDATE core.tenants SET primary_agency_domain_id = NULL, primary_portal_domain_id = NULL WHERE id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_domains WHERE tenant_id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenants WHERE id = $1`, tenantA)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.users WHERE id IN ($1, $2, $3)`, userAdmin, userNoImperson, userClient)
			return nil
		})
	}
	cleanup()
	t.Cleanup(cleanup)

	// 1. Provision tenant, split agency_only / portal_only domains, and users.
	err := rls.WithControlPlaneTx(ctx, controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenants (id, slug, display_name, status) VALUES ($1, 'm13-agency', 'M13 Agency', 'active')
		`, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, tls_status) VALUES
				($1, $3, 'erp.m13.coremkt.test',    'agency_only', 'custom_domain', 'verified', 'active'),
				($2, $3, 'portal.m13.coremkt.test', 'portal_only', 'custom_domain', 'verified', 'active')
		`, domainAgency, domainPortal, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.users (id, email, full_name) VALUES
				($1, 'admin@m13.coremkt.test',    'Admin M13'),
				($2, 'operator@m13.coremkt.test', 'Operator M13'),
				($3, 'client@m13.coremkt.test',   'Client M13')
		`, userAdmin, userNoImperson, userClient); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("provision M1.3 fixtures failed: %v", err)
	}

	// 2. Seed roles, permissions, parties, memberships, and tenant modules.
	ctxAgency := sdk.WithTenantContext(ctx, sdk.TenantContext{TenantID: tenantA, ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	err = rls.WithTenantTx(ctxAgency, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, default_data_scope, is_system) VALUES
				($1, $4, 'agency_admin',    'core.roles.agency_admin',    'agency', 'all',      TRUE),
				($2, $4, 'agency_operator', 'core.roles.agency_operator', 'agency', 'own_only', FALSE),
				($3, $4, 'portal_member',   'core.roles.portal_member',   'portal', 'own_only', TRUE)
		`, roleAdmin, roleOperator, rolePortal, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES
				($1, $2, 'core.portal.impersonate', 'agency'),
				($1, $2, 'core.parties.read',       'agency'),
				($1, $3, 'core.parties.read',       'agency'),
				($1, $4, 'core.portal.access',      'portal')
		`, tenantA, roleAdmin, roleOperator, rolePortal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility) VALUES
				($1, $3, 'organization', 'Visible Brand', 'client_visible'),
				($2, $3, 'organization', 'Hidden Brand',  'internal_only')
		`, partyVisible, partyOther, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id, data_scope) VALUES
				($1, $4, $5, 'agency_member', 'agency', NULL, $8,  'all'),
				($2, $4, $6, 'agency_member', 'agency', NULL, $9,  'own_only'),
				($3, $4, $7, 'client_user',   'portal', $11,  $10, 'own_only')
		`, memberAdmin, memberOperator, memberClient, tenantA, userAdmin, userNoImperson, userClient, roleAdmin, roleOperator, rolePortal, partyVisible); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed M1.3 tenant data failed: %v", err)
	}
	// Only a client has a portal (EM-89).
	err = rls.WithSystemTx(ctx, appDB, tenantA, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `INSERT INTO core.party_roles (tenant_id, party_id, role_type) VALUES ($1, $2, 'client')`, tenantA, partyVisible)
		return err
	})
	if err != nil {
		t.Fatalf("make the brand a client: %v", err)
	}

	sessions := auth.NewSessionStore(appDB)
	previewSvc := auth.NewPreviewService(appDB, sessions)
	portalEval := auth.NewPostgresPortalEvaluator(appDB)

	// 3. Create agency admin & operator sessions bound to erp.m13.coremkt.test.
	adminToken, adminSess, err := sessions.CreateSession(ctx, auth.CreateSessionParams{
		TenantID:     tenantA,
		UserID:       userAdmin,
		MembershipID: memberAdmin,
		ActorType:    sdk.ActorAgencyMember,
		Hostname:     "erp.m13.coremkt.test",
		AuthMethod:   auth.AuthMethodPassword,
	})
	if err != nil {
		t.Fatalf("CreateSession(admin) failed: %v", err)
	}

	opToken, _, err := sessions.CreateSession(ctx, auth.CreateSessionParams{
		TenantID:     tenantA,
		UserID:       userNoImperson,
		MembershipID: memberOperator,
		ActorType:    sdk.ActorAgencyMember,
		Hostname:     "erp.m13.coremkt.test",
		AuthMethod:   auth.AuthMethodPassword,
	})
	if err != nil {
		t.Fatalf("CreateSession(operator) failed: %v", err)
	}

	// 3a. Hostname mismatch: agency session token MUST be rejected on portal.m13.coremkt.test.
	if _, err := sessions.AuthenticateSession(ctx, tenantA, "portal.m13.coremkt.test", adminToken); !errors.Is(err, auth.ErrHostnameMismatch) {
		t.Fatalf("AuthenticateSession cross-host got err=%v, want ErrHostnameMismatch", err)
	}

	adminPrincipal, err := sessions.AuthenticateSession(ctx, tenantA, "erp.m13.coremkt.test", adminToken)
	if err != nil {
		t.Fatalf("AuthenticateSession(admin) failed: %v", err)
	}
	if !adminPrincipal.HasPermission(auth.PermissionPortalImpersonate) {
		t.Fatal("adminPrincipal missing core.portal.impersonate permission")
	}

	opPrincipal, err := sessions.AuthenticateSession(ctx, tenantA, "erp.m13.coremkt.test", opToken)
	if err != nil {
		t.Fatalf("AuthenticateSession(operator) failed: %v", err)
	}

	// 3b. Step-Up verification updates session and passes HasRecentStepUp.
	if adminPrincipal.HasRecentStepUp(time.Now().UTC(), 10*time.Minute) {
		t.Fatal("new session should not have step-up verified before MarkStepUpVerified")
	}
	if err := sessions.MarkStepUpVerified(ctx, tenantA, adminSess.ID); err != nil {
		t.Fatalf("MarkStepUpVerified failed: %v", err)
	}
	adminPrincipal, err = sessions.AuthenticateSession(ctx, tenantA, "erp.m13.coremkt.test", adminToken)
	if err != nil || !adminPrincipal.HasRecentStepUp(time.Now().UTC(), 10*time.Minute) {
		t.Fatalf("expected recent step-up after MarkStepUpVerified, err=%v", err)
	}

	// 4. Cross-domain Portal Preview handoff flow:
	// 4a. Operator without core.portal.impersonate MUST fail.
	if _, err := previewSvc.IssueHandoff(ctx, opPrincipal, auth.IssueHandoffRequest{
		TargetPartyID:  partyVisible,
		TargetHostname: "portal.m13.coremkt.test",
	}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("operator IssueHandoff err=%v, want ErrForbidden", err)
	}

	// 4b. Admin issues handoff targeting portal.m13.coremkt.test.
	handoff, err := previewSvc.IssueHandoff(ctx, adminPrincipal, auth.IssueHandoffRequest{
		TargetPartyID:  partyVisible,
		TargetHostname: "portal.m13.coremkt.test",
		ReturnPath:     "/portal/approvals",
	})
	if err != nil {
		t.Fatalf("admin IssueHandoff failed: %v", err)
	}

	// 4c. Redeeming on wrong hostname MUST fail (and NOT consume the token).
	if _, err := previewSvc.RedeemHandoff(ctx, tenantA, "erp.m13.coremkt.test", handoff.RawToken, "127.0.0.1", "test-agent"); !errors.Is(err, auth.ErrHandoffInvalid) {
		t.Fatalf("RedeemHandoff on wrong host err=%v, want ErrHandoffInvalid", err)
	}

	// 4d. Redeeming on portal.m13.coremkt.test succeeds and mints a read-only preview session.
	redeemed, err := previewSvc.RedeemHandoff(ctx, tenantA, "portal.m13.coremkt.test", handoff.RawToken, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("RedeemHandoff on portal host failed: %v", err)
	}
	if !redeemed.Session.IsPreview || redeemed.Session.ImpersonatorUserID != userAdmin || redeemed.ReturnPath != "/portal/approvals" {
		t.Fatalf("unexpected redeemed preview session: %+v", redeemed)
	}

	// 4e. Single-use enforcement: redeeming the exact same token again MUST fail.
	if _, err := previewSvc.RedeemHandoff(ctx, tenantA, "portal.m13.coremkt.test", handoff.RawToken, "127.0.0.1", "test-agent"); !errors.Is(err, auth.ErrHandoffInvalid) {
		t.Fatalf("second RedeemHandoff err=%v, want ErrHandoffInvalid", err)
	}

	// 5. Authenticate preview session and confirm zero last_active_at mutation + RLS read fidelity + write lock.
	var initialLastActive time.Time
	if err := rls.WithSystemTx(ctx, appDB, tenantA, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(txCtx, `SELECT last_active_at FROM core.user_sessions WHERE id = $1`, redeemed.Session.ID).Scan(&initialLastActive)
	}); err != nil {
		t.Fatalf("read initial preview last_active_at: %v", err)
	}

	time.Sleep(15 * time.Millisecond)

	previewPrincipal, err := sessions.AuthenticateSession(ctx, tenantA, "portal.m13.coremkt.test", redeemed.RawSessionToken)
	if err != nil {
		t.Fatalf("AuthenticateSession(preview) failed: %v", err)
	}
	if !previewPrincipal.IsPreview || previewPrincipal.ActorType != sdk.ActorClientUser || previewPrincipal.PartyID != partyVisible {
		t.Fatalf("unexpected previewPrincipal: %+v", previewPrincipal)
	}

	var afterLastActive time.Time
	if err := rls.WithSystemTx(ctx, appDB, tenantA, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(txCtx, `SELECT last_active_at FROM core.user_sessions WHERE id = $1`, redeemed.Session.ID).Scan(&afterLastActive)
	}); err != nil {
		t.Fatalf("read post-auth preview last_active_at: %v", err)
	}
	if !afterLastActive.Equal(initialLastActive) {
		t.Fatalf("PREVIEW SIDE-EFFECT VIOLATION: last_active_at changed from %v to %v", initialLastActive, afterLastActive)
	}

	// 6. Real PostgresPortalEvaluator: closed by default, tenant override, party-specific override.
	checkReq := auth.PortalCheckRequest{
		ModuleID:           "core",
		PolicyKey:          "core.portal.show_assignees",
		RequiredPermission: "core.portal.access",
		ResourcePartyID:    partyVisible,
		ResourceVisibility: auth.VisibilityClientVisible,
	}
	if err := portalEval.CheckPortalExposure(ctx, previewPrincipal, checkReq); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("closed-by-default portal check got err=%v, want ErrNotFound", err)
	}

	// Enable tenant-wide policy -> now allowed.
	err = rls.WithTenantTx(ctxAgency, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled)
			VALUES ($1, $2, 'core.portal.show_assignees', NULL, TRUE)
		`, policyValTenant, tenantA)
		return err
	})
	if err != nil {
		t.Fatalf("enable tenant-wide portal policy: %v", err)
	}
	if err := portalEval.CheckPortalExposure(ctx, previewPrincipal, checkReq); err != nil {
		t.Fatalf("tenant-wide enabled portal check failed: %v", err)
	}

	// Disable specifically for partyVisible -> party override wins -> back to 404.
	err = rls.WithTenantTx(ctxAgency, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled)
			VALUES ($1, $2, 'core.portal.show_assignees', $3, FALSE)
		`, policyValParty, tenantA, partyVisible)
		return err
	})
	if err != nil {
		t.Fatalf("insert party-specific portal policy override: %v", err)
	}
	if err := portalEval.CheckPortalExposure(ctx, previewPrincipal, checkReq); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("party-disabled override got err=%v, want ErrNotFound", err)
	}

	// 7. Full HTTP pipeline: tenancy.Middleware -> session -> auth.PreviewReadOnlyMiddleware.
	resolver := tenancy.NewPostgresResolver(appDB)
	pipeline := tenancy.Middleware(tenancy.MiddlewareConfig{Resolver: resolver})(
		withSession(sessions, redeemed.RawSessionToken)(
			auth.PreviewReadOnlyMiddleware(auth.PreviewReadOnlyConfig{
				AllowedPostPaths: []string{"/portal/preview/exit"},
			})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var visibleParties int
				if err := rls.WithTenantTx(r.Context(), appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
					return tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&visibleParties)
				}); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				if visibleParties != 1 {
					t.Errorf("preview HTTP request saw %d parties via RLS, want 1", visibleParties)
				}
				w.WriteHeader(http.StatusOK)
			})),
		),
	)

	reqGet := httptest.NewRequest(http.MethodGet, "https://portal.m13.coremkt.test/portal/approvals", nil)
	reqGet.Host = "portal.m13.coremkt.test"
	recGet := httptest.NewRecorder()
	pipeline.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("HTTP GET preview status = %d, want 200 (body=%q)", recGet.Code, recGet.Body.String())
	}

	reqPost := httptest.NewRequest(http.MethodPost, "https://portal.m13.coremkt.test/portal/approvals/1/approve", nil)
	reqPost.Host = "portal.m13.coremkt.test"
	recPost := httptest.NewRecorder()
	pipeline.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusForbidden {
		t.Fatalf("HTTP POST preview mutation status = %d, want 403", recPost.Code)
	}

	// 8. Verify hidden audit trail recorded preview events, and revoke sessions immediately.
	var previewAuditCount int
	if err := rls.WithTenantTx(ctxAgency, appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(txCtx, `
			SELECT COUNT(*)
			FROM core.audit_logs
			WHERE tenant_id = $1
			  AND action IN ('portal.preview.handoff_issued', 'portal.preview.started')
			  AND impersonator_user_id = $2
		`, tenantA, userAdmin).Scan(&previewAuditCount)
	}); err != nil {
		t.Fatalf("count preview audit logs: %v", err)
	}
	if previewAuditCount != 2 {
		t.Fatalf("found %d preview audit_logs entries, want 2", previewAuditCount)
	}

	// Immediate revocation of preview session + RevokeAllUserSessions for admin.
	if err := sessions.RevokeSession(ctx, tenantA, redeemed.Session.ID); err != nil {
		t.Fatalf("RevokeSession(preview) failed: %v", err)
	}
	if _, err := sessions.AuthenticateSession(ctx, tenantA, "portal.m13.coremkt.test", redeemed.RawSessionToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("revoked preview session auth err=%v, want ErrSessionRevoked", err)
	}

	revokedCount, err := sessions.RevokeAllUserSessions(ctx, tenantA, userAdmin)
	if err != nil {
		t.Fatalf("RevokeAllUserSessions failed: %v", err)
	}
	if revokedCount != 1 {
		t.Fatalf("RevokeAllUserSessions revoked %d sessions, want 1", revokedCount)
	}
	if _, err := sessions.AuthenticateSession(ctx, tenantA, "erp.m13.coremkt.test", adminToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("revoked admin session auth err=%v, want ErrSessionRevoked", err)
	}
}

// withSession authenticates every request with token, as the application's middleware does.
func withSession(sessions *auth.SessionStore, token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenant, err := tenancy.MustFromContext(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			p, err := sessions.AuthenticateSession(r.Context(), tenant.TenantID, tenant.Hostname, token)
			if err != nil || !p.AllowedOnSurface(tenancy.ClassifyRoute(r.URL.Path)) {
				http.NotFound(w, r)
				return
			}
			ctx := sdk.WithTenantContext(auth.WithPrincipal(r.Context(), p), p.ToTenantContext())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
