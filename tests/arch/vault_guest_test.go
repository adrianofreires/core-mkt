package arch_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestVaultAEADAndGuestLinksAntiUnfurlingPostgres(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 4)
	controlDB := openControlDB(t)
	ctx := context.Background()

	if _, err := schema.ApplyCore(ctx, migDB); err != nil {
		t.Fatalf("schema.ApplyCore failed: %v", err)
	}

	// 1. Verify all 3 new M1.4 tables have ENABLE + FORCE ROW LEVEL SECURITY in pg_class.
	for _, tbl := range []string{"tenant_secrets", "guest_links", "guest_sessions"} {
		var enabled, forced bool
		if err := migDB.QueryRowContext(ctx, `
			SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'core' AND c.relname = $1 AND c.relkind = 'r'
		`, tbl).Scan(&enabled, &forced); err != nil {
			t.Fatalf("core.%s missing: %v", tbl, err)
		}
		if !enabled || !forced {
			t.Fatalf("core.%s RLS = (enabled=%v, forced=%v), want (true, true)", tbl, enabled, forced)
		}
	}

	const (
		tenantA        = "01940000-0000-7000-8000-000000000401"
		tenantB        = "01940000-0000-7000-8000-000000000402"
		domainAgency   = "01940000-0000-7000-8000-000000000411"
		domainPortal   = "01940000-0000-7000-8000-000000000412"
		userAdminA     = "01940000-0000-7000-8000-000000000421"
		userClientA    = "01940000-0000-7000-8000-000000000422"
		roleAdminA     = "01940000-0000-7000-8000-000000000431"
		rolePortalA    = "01940000-0000-7000-8000-000000000432"
		partyVisibleA  = "01940000-0000-7000-8000-000000000441"
		partyHiddenA   = "01940000-0000-7000-8000-000000000442"
		memberAdminA   = "01940000-0000-7000-8000-000000000451"
		memberClientA  = "01940000-0000-7000-8000-000000000452"
		policyValGuest = "01940000-0000-7000-8000-000000000461"
		resourceID1    = "01940000-0000-7000-8000-000000000471"
	)

	cleanup := func() {
		for _, tid := range []string{tenantA, tenantB} {
			tctx := sdk.WithTenantContext(context.Background(), sdk.TenantContext{
				TenantID:  tid,
				ActorType: sdk.ActorAgencyMember,
				DataScope: sdk.DataScopeAll,
			})
			_ = rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.guest_sessions WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.guest_links WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_secrets WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.portal_policy_values WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.memberships WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.role_permissions WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.roles WHERE tenant_id = $1`, tid)
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.parties WHERE tenant_id = $1`, tid)
				return nil
			})
		}
		_ = rls.WithControlPlaneTx(context.Background(), controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(txCtx, `UPDATE core.tenants SET primary_agency_domain_id = NULL, primary_portal_domain_id = NULL WHERE id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_domains WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenants WHERE id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.users WHERE id IN ($1, $2)`, userAdminA, userClientA)
			return nil
		})
	}
	cleanup()
	t.Cleanup(cleanup)

	// 2. Provision tenants, domains, and users.
	err := rls.WithControlPlaneTx(ctx, controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenants (id, slug, display_name, status) VALUES
				($1, 'm14-agency-a', 'M14 Agency A', 'active'),
				($2, 'm14-agency-b', 'M14 Agency B', 'active')
		`, tenantA, tenantB); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, tls_status) VALUES
				($1, $3, 'erp.m14.coremkt.test',    'agency_only', 'custom_domain', 'verified', 'active'),
				($2, $3, 'portal.m14.coremkt.test', 'portal_only', 'custom_domain', 'verified', 'active')
		`, domainAgency, domainPortal, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.users (id, email, full_name) VALUES
				($1, 'admin@m14.coremkt.test',  'M14 Admin'),
				($2, 'client@m14.coremkt.test', 'M14 Client')
		`, userAdminA, userClientA); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("provision M1.4 fixtures: %v", err)
	}

	ctxAgencyA := sdk.WithTenantContext(ctx, sdk.TenantContext{TenantID: tenantA, ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	err = rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, is_system) VALUES
				($1, $3, 'agency_admin',  'core.roles.agency_admin',  'agency', TRUE),
				($2, $3, 'portal_member', 'core.roles.portal_member', 'portal', TRUE)
		`, roleAdminA, rolePortalA, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES
				($1, $2, 'core.secrets.manage',     'agency'),
				($1, $2, 'core.guest_links.manage', 'agency'),
				($1, $3, 'core.portal.access',      'portal')
		`, tenantA, roleAdminA, rolePortalA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility) VALUES
				($1, $3, 'organization', 'Confidential Brand Alpha', 'client_visible'),
				($2, $3, 'organization', 'Internal Prospect',        'internal_only')
		`, partyVisibleA, partyHiddenA, tenantA); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id, data_scope) VALUES
				($1, $3, $4, 'agency_member', 'agency', NULL, $6, 'all'),
				($2, $3, $5, 'client_user',   'portal', $8,   $7, 'own_only')
		`, memberAdminA, memberClientA, tenantA, userAdminA, userClientA, roleAdminA, rolePortalA, partyVisibleA); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed tenant A data: %v", err)
	}

	stepUpNow := time.Now().UTC()
	adminActor := &auth.Principal{
		TenantID:         tenantA,
		UserID:           userAdminA,
		MembershipID:     memberAdminA,
		ActorType:        sdk.ActorAgencyMember,
		ActorScope:       auth.ActorScopeAgency,
		DataScope:        auth.DataScopeAll,
		StepUpVerifiedAt: &stepUpNow,
		Permissions: map[string]struct{}{
			vault.PermissionSecretsManage:    {},
			guest.PermissionGuestLinksManage: {},
		},
	}

	// =========================================================================
	// PART A: Tenant Secrets Vault (AEAD Envelope Encryption + Rotation + RLS)
	// =========================================================================
	kekV1 := make([]byte, vault.AES256KeySize)
	kekV2 := make([]byte, vault.AES256KeySize)
	_, _ = rand.Read(kekV1)
	_, _ = rand.Read(kekV2)

	ringV1, err := vault.NewKeyRing("v1", map[string][]byte{"v1": kekV1})
	if err != nil {
		t.Fatalf("NewKeyRing v1: %v", err)
	}
	vStore := vault.NewStore(appDB, ringV1)

	secretPlain := []byte("smtp_live_secret_password_98765")
	meta, err := vStore.Put(ctx, adminActor, "core.smtp", "password", secretPlain, vault.WriteOptions{
		RequireStepUp: true,
		IPAddress:     "127.0.0.1",
		RequestID:     "req-m14-1",
	})
	if err != nil {
		t.Fatalf("vault.Put failed: %v", err)
	}
	if !meta.Configured || meta.KEKID != "v1" || meta.KeyVersion != 1 {
		t.Fatalf("unexpected secret metadata: %+v", meta)
	}

	// Write-only list metadata succeeds for agency.
	list, err := vStore.ListMetadata(ctx, adminActor, "core.smtp")
	if err != nil || len(list) != 1 || list[0].SecretKey != "password" {
		t.Fatalf("ListMetadata got (%+v, %v)", list, err)
	}

	// Internal runtime decryption returns exact plaintext while String() stays redacted.
	val, err := vStore.GetForRuntime(ctx, tenantA, "core.smtp", "password")
	if err != nil {
		t.Fatalf("GetForRuntime failed: %v", err)
	}
	if val.String() != "[REDACTED]" {
		t.Fatalf("SecretValue.String() leaked: %q", val.String())
	}
	if !bytes.Equal(val.Bytes(), secretPlain) {
		t.Fatalf("decrypted secret mismatch")
	}
	val.Zero()

	// Cross-tenant isolation: Tenant B MUST see 0 secrets and ErrSecretNotFound.
	if _, err := vStore.GetForRuntime(ctx, tenantB, "core.smtp", "password"); !errors.Is(err, vault.ErrSecretNotFound) {
		t.Fatalf("Tenant B GetForRuntime err=%v, want ErrSecretNotFound", err)
	}

	// RLS actor guard: client_user MUST see 0 rows in core.tenant_secrets.
	ctxClientA := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:     tenantA,
		ActorType:    sdk.ActorClientUser,
		MembershipID: memberClientA,
		PartyID:      partyVisibleA,
	})
	err = rls.WithTenantTx(ctxClientA, appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		var cnt int
		if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.tenant_secrets`).Scan(&cnt); err != nil {
			return err
		}
		if cnt != 0 {
			t.Fatalf("VAULT LEAK: client_user saw %d core.tenant_secrets rows, want 0", cnt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("client_user tenant_secrets check failed: %v", err)
	}

	// Portal Preview cannot mutate secrets (both Go guard and PostgreSQL RLS).
	previewActor := *adminActor
	previewActor.IsPreview = true
	if _, err := vStore.Put(ctx, &previewActor, "core.smtp", "password", []byte("hacked"), vault.WriteOptions{}); !errors.Is(err, auth.ErrPreviewReadOnly) {
		t.Fatalf("preview vault.Put err=%v, want ErrPreviewReadOnly", err)
	}

	// KEK Rotation v1 -> v2 re-wraps DEKs and preserves exact plaintext.
	ringV2, err := vault.NewKeyRing("v2", map[string][]byte{"v1": kekV1, "v2": kekV2})
	if err != nil {
		t.Fatalf("NewKeyRing v2: %v", err)
	}
	vStoreV2 := vault.NewStore(appDB, ringV2)
	rotated, err := vStoreV2.RotateTenantKEK(ctx, adminActor, vault.WriteOptions{RequireStepUp: true})
	if err != nil {
		t.Fatalf("RotateTenantKEK failed: %v", err)
	}
	if rotated != 1 {
		t.Fatalf("RotateTenantKEK rotated %d secrets, want 1", rotated)
	}

	listAfterRot, err := vStoreV2.ListMetadata(ctx, adminActor, "core.smtp")
	if err != nil || len(listAfterRot) != 1 || listAfterRot[0].KEKID != "v2" || listAfterRot[0].KeyVersion != 2 || listAfterRot[0].RotatedAt == nil {
		t.Fatalf("unexpected post-rotation metadata: %+v (err=%v)", listAfterRot, err)
	}
	valAfterRot, err := vStoreV2.GetForRuntime(ctx, tenantA, "core.smtp", "password")
	if err != nil || !bytes.Equal(valAfterRot.Bytes(), secretPlain) {
		t.Fatalf("post-rotation GetForRuntime mismatch: err=%v", err)
	}
	valAfterRot.Zero()

	// =========================================================================
	// PART B: Guest Links (/g/*) — Policy, Anti-Unfurling, OTP, RLS, Revocation
	// =========================================================================
	gSvc := guest.NewService(appDB)
	maxOne := 1

	// B1. Closed-by-default: creating a guest link before enabling core.guest_links.enabled MUST fail.
	_, err = gSvc.CreateLink(ctx, adminActor, guest.CreateLinkRequest{
		PartyID:        partyVisibleA,
		ModuleID:       "approvals",
		ResourceType:   "creative",
		ResourceID:     resourceID1,
		AllowedActions: []string{"view", "approve"},
		RequireOTP:     true,
		OTPChannel:     "email",
		MaxUses:        &maxOne,
	})
	if !errors.Is(err, guest.ErrGuestPolicyDisabled) {
		t.Fatalf("closed-by-default CreateLink err=%v, want ErrGuestPolicyDisabled", err)
	}

	// B2. Enable core.guest_links.enabled for Tenant A, which is not enough, and for its client, and create the OTP-protected link (max_uses=1).
	err = rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `
			INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled)
			VALUES ($1, $2, 'core.guest_links.enabled', NULL, TRUE)
		`, policyValGuest, tenantA)
		return err
	})
	if err != nil {
		t.Fatalf("enable core.guest_links.enabled: %v", err)
	}
	if _, err := gSvc.CreateLink(ctx, adminActor, guest.CreateLinkRequest{
		PartyID: partyVisibleA, ModuleID: "approvals", ResourceType: "creative", ResourceID: resourceID1, AllowedActions: []string{"view"},
	}); !errors.Is(err, guest.ErrGuestPolicyDisabled) {
		t.Fatalf("a link without the choice of the client: %v, want ErrGuestPolicyDisabled", err)
	}
	if err := rls.WithTenantTx(ctxAgencyA, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled)
			VALUES ($1, $2, 'core.guest_links.enabled', $3, TRUE)`, sdk.NewID(), tenantA, partyVisibleA)
		return err
	}); err != nil {
		t.Fatalf("enable core.guest_links.enabled for the client: %v", err)
	}

	createdLink, err := gSvc.CreateLink(ctx, adminActor, guest.CreateLinkRequest{
		PartyID:          partyVisibleA,
		ModuleID:         "approvals",
		ResourceType:     "creative",
		ResourceID:       resourceID1,
		AllowedActions:   []string{"view", "approve"},
		RequireOTP:       true,
		OTPChannel:       "email",
		OTPRecipientHint: "c***@alpha.test",
		MaxUses:          &maxOne,
		TTL:              time.Hour,
	})
	if err != nil {
		t.Fatalf("CreateLink failed: %v", err)
	}

	resolver := tenancy.NewPostgresResolver(appDB)
	gatePipeline := tenancy.Middleware(tenancy.MiddlewareConfig{Resolver: resolver})(
		guest.NewGateHandler(guest.GateHandlerConfig{
			Service: gSvc,
		}),
	)

	// B3. Anti-unfurling: GET /g/{token} on portal_only domain leaks ZERO brand/client data and leaves use_count = 0.
	reqGet := httptest.NewRequest(http.MethodGet, "https://portal.m14.coremkt.test/g/"+createdLink.RawToken, nil)
	reqGet.Host = "portal.m14.coremkt.test"
	recGet := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /g/{token} status = %d, want 200", recGet.Code)
	}
	if strings.Contains(recGet.Body.String(), "Confidential Brand Alpha") || strings.Contains(recGet.Body.String(), "M14 Agency A") {
		t.Fatalf("ANTI-UNFURLING LEAK: GET /g/{token} exposed brand/tenant metadata")
	}

	// Agency-only domain MUST reject /g/{token} with 404.
	reqAgencyGuest := httptest.NewRequest(http.MethodGet, "https://erp.m14.coremkt.test/g/"+createdLink.RawToken, nil)
	reqAgencyGuest.Host = "erp.m14.coremkt.test"
	recAgencyGuest := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recAgencyGuest, reqAgencyGuest)
	if recAgencyGuest.Code != http.StatusNotFound {
		t.Fatalf("GET /g/{token} on agency_only domain = %d, want 404", recAgencyGuest.Code)
	}

	// B4. Confirm use_count is STILL 0 after unfurling GET.
	var useCount int
	if err := rls.WithTenantTx(ctxAgencyA, appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(txCtx, `SELECT use_count FROM core.guest_links WHERE id = $1`, createdLink.ID).Scan(&useCount)
	}); err != nil {
		t.Fatalf("read use_count: %v", err)
	}
	if useCount != 0 {
		t.Fatalf("use_count after GET = %d, want 0", useCount)
	}

	// B5. POST without OTP returns 401 + X-Guest-OTP-Required: true (use_count stays 0).
	reqNoOTP := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/"+createdLink.RawToken+"/enter", nil)
	reqNoOTP.Host = "portal.m14.coremkt.test"
	recNoOTP := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recNoOTP, reqNoOTP)
	if recNoOTP.Code != http.StatusUnauthorized || recNoOTP.Header().Get("X-Guest-OTP-Required") != "true" {
		t.Fatalf("POST without OTP = (%d, header=%q), want (401, true)", recNoOTP.Code, recNoOTP.Header().Get("X-Guest-OTP-Required"))
	}

	// B6. Issue OTP, fail once with wrong code (otp_attempts increments to 1), then succeed with valid OTP.
	challenge, err := gSvc.IssueOTP(ctx, tenantA, createdLink.RawToken)
	if err != nil || len(challenge.Code) != 6 {
		t.Fatalf("IssueOTP failed: challenge=%+v err=%v", challenge, err)
	}

	wrongForm := url.Values{"otp_code": {"000000"}}
	if challenge.Code == "000000" {
		wrongForm.Set("otp_code", "999999")
	}
	reqWrongOTP := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/"+createdLink.RawToken+"/enter", strings.NewReader(wrongForm.Encode()))
	reqWrongOTP.Host = "portal.m14.coremkt.test"
	reqWrongOTP.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recWrongOTP := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recWrongOTP, reqWrongOTP)
	if recWrongOTP.Code != http.StatusUnauthorized {
		t.Fatalf("POST wrong OTP status = %d, want 401", recWrongOTP.Code)
	}

	var otpAttempts int
	if err := rls.WithTenantTx(ctxAgencyA, appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(txCtx, `SELECT otp_attempts, use_count FROM core.guest_links WHERE id = $1`, createdLink.ID).Scan(&otpAttempts, &useCount)
	}); err != nil {
		t.Fatalf("read otp_attempts: %v", err)
	}
	if otpAttempts != 1 || useCount != 0 {
		t.Fatalf("after wrong OTP: (otp_attempts=%d, use_count=%d), want (1, 0)", otpAttempts, useCount)
	}

	// Valid OTP establishes host-locked guest cookie and consumes use_count -> 1.
	okForm := url.Values{"otp_code": {challenge.Code}}
	reqOK := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/"+createdLink.RawToken+"/enter", strings.NewReader(okForm.Encode()))
	reqOK.Host = "portal.m14.coremkt.test"
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOK := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("POST valid OTP status = %d, want 200 (body=%q)", recOK.Code, recOK.Body.String())
	}
	cookies := recOK.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != guest.DefaultGuestCookieName {
		t.Fatalf("missing guest session cookie: %+v", cookies)
	}
	guestCookie := cookies[0]

	// B7. Second entry attempt MUST fail with 404 (max_uses=1 exhausted).
	reqSecond := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/"+createdLink.RawToken+"/enter", strings.NewReader(okForm.Encode()))
	reqSecond.Host = "portal.m14.coremkt.test"
	reqSecond.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recSecond := httptest.NewRecorder()
	gatePipeline.ServeHTTP(recSecond, reqSecond)
	if recSecond.Code != http.StatusNotFound {
		t.Fatalf("exhausted link POST status = %d, want 404", recSecond.Code)
	}

	// B8. Authenticated guest session executes real RLS queries: sees ONLY its 1 client_visible party and 0 secrets.
	resourcePipeline := tenancy.Middleware(tenancy.MiddlewareConfig{Resolver: resolver})(
		guest.SessionMiddleware(guest.SessionMiddlewareConfig{Authenticator: gSvc})(
			guest.RequireAction("approve")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var partiesCnt, secretsCnt int
				if err := rls.WithTenantTx(r.Context(), appDB, &sql.TxOptions{ReadOnly: true}, func(txCtx context.Context, tx *sql.Tx) error {
					if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&partiesCnt); err != nil {
						return err
					}
					return tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM core.tenant_secrets`).Scan(&secretsCnt)
				}); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				if partiesCnt != 1 || secretsCnt != 0 {
					t.Errorf("guest RLS saw (parties=%d, secrets=%d), want (1, 0)", partiesCnt, secretsCnt)
				}
				w.WriteHeader(http.StatusOK)
			})),
		),
	)

	reqRes := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/resource/approve", nil)
	reqRes.Host = "portal.m14.coremkt.test"
	reqRes.AddCookie(guestCookie)
	recRes := httptest.NewRecorder()
	resourcePipeline.ServeHTTP(recRes, reqRes)
	if recRes.Code != http.StatusOK {
		t.Fatalf("guest session resource approve status = %d, want 200 (body=%q)", recRes.Code, recRes.Body.String())
	}

	// B9. Revoking the guest link immediately invalidates the active guest session.
	if err := gSvc.RevokeLink(ctx, adminActor, createdLink.ID, "127.0.0.1", "req-revoke-1"); err != nil {
		t.Fatalf("RevokeLink failed: %v", err)
	}
	reqAfterRevoke := httptest.NewRequest(http.MethodPost, "https://portal.m14.coremkt.test/g/resource/approve", nil)
	reqAfterRevoke.Host = "portal.m14.coremkt.test"
	reqAfterRevoke.AddCookie(guestCookie)
	recAfterRevoke := httptest.NewRecorder()
	resourcePipeline.ServeHTTP(recAfterRevoke, reqAfterRevoke)
	if recAfterRevoke.Code != http.StatusNotFound {
		t.Fatalf("revoked guest session status = %d, want 404", recAfterRevoke.Code)
	}
}
