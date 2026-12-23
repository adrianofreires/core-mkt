package arch_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestDomainTenancyMiddlewareWithPostgresRLS(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 4)
	controlDB := openControlDB(t)
	ctx := context.Background()

	if _, err := schema.ApplyCore(ctx, migDB); err != nil {
		t.Fatalf("schema.ApplyCore failed: %v", err)
	}

	const (
		tenantA          = "01940000-0000-7000-8000-000000000201"
		tenantB          = "01940000-0000-7000-8000-000000000202"
		domainABoth      = "01940000-0000-7000-8000-000000000211"
		domainAAgency    = "01940000-0000-7000-8000-000000000212"
		domainAPortal    = "01940000-0000-7000-8000-000000000213"
		domainAPending   = "01940000-0000-7000-8000-000000000214"
		domainAPendingTL = "01940000-0000-7000-8000-000000000215"
		domainBSuspended = "01940000-0000-7000-8000-000000000216"
		partyA           = "01940000-0000-7000-8000-000000000221"
		partyB           = "01940000-0000-7000-8000-000000000222"
	)

	cleanup := func() {
		for _, tid := range []string{tenantA, tenantB} {
			tctx := sdk.WithTenantContext(context.Background(), sdk.TenantContext{
				TenantID:  tid,
				ActorType: sdk.ActorAgencyMember,
				DataScope: sdk.DataScopeAll,
			})
			_ = rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
				_, _ = tx.ExecContext(txCtx, `DELETE FROM core.parties WHERE tenant_id = $1`, tid)
				return nil
			})
		}
		_ = rls.WithControlPlaneTx(context.Background(), controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(txCtx, `UPDATE core.tenants SET primary_agency_domain_id = NULL, primary_portal_domain_id = NULL WHERE id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenant_domains WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
			_, _ = tx.ExecContext(txCtx, `DELETE FROM core.tenants WHERE id IN ($1, $2)`, tenantA, tenantB)
			return nil
		})
	}
	cleanup()
	t.Cleanup(cleanup)

	// Provision Tenant A (active, 5 domains across scopes/states) and Tenant B (suspended).
	err := rls.WithControlPlaneTx(ctx, controlDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenants (id, slug, display_name, status, default_locale, default_currency, branding) VALUES
				($1, 'm12-alpha', 'Alpha Studio', 'active',    'pt-BR', 'BRL', '{"accent":"#19EFC7"}'::jsonb),
				($2, 'm12-beta',  'Beta Frozen',  'suspended', 'en',    'USD', '{}'::jsonb)
		`, tenantA, tenantB); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, tls_status) VALUES
				($1, $7, 'both.m12.coremkt.test',      'both',        'platform_subdomain', 'verified', 'active'),
				($2, $7, 'erp.m12.coremkt.test',       'agency_only', 'custom_domain',      'verified', 'active'),
				($3, $7, 'portal.m12.coremkt.test',    'portal_only', 'custom_domain',      'verified', 'active'),
				($4, $7, 'unverified.m12.coremkt.test','both',        'custom_domain',      'pending',  'active'),
				($5, $7, 'notls.m12.coremkt.test',     'both',        'custom_domain',      'verified', 'pending'),
				($6, $8, 'suspended.m12.coremkt.test', 'both',        'custom_domain',      'verified', 'active')
		`, domainABoth, domainAAgency, domainAPortal, domainAPending, domainAPendingTL, domainBSuspended, tenantA, tenantB); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `
			UPDATE core.tenants SET primary_agency_domain_id = $1, primary_portal_domain_id = $2 WHERE id = $3
		`, domainAAgency, domainAPortal, tenantA); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("provision M1.2 tenants failed: %v", err)
	}

	// Seed one party in Tenant A and one in Tenant B to prove end-to-end middleware -> RLS isolation.
	for _, seed := range []struct{ tid, pid, name string }{
		{tenantA, partyA, "Alpha Client"},
		{tenantB, partyB, "Beta Client"},
	} {
		sctx := sdk.WithTenantContext(ctx, sdk.TenantContext{TenantID: seed.tid, ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
		if err := rls.WithTenantTx(sctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(txCtx, `INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility) VALUES ($1, $2, 'organization', $3, 'client_visible')`, seed.pid, seed.tid, seed.name)
			return err
		}); err != nil {
			t.Fatalf("seed party for %s failed: %v", seed.tid, err)
		}
	}

	resolver := tenancy.NewPostgresResolver(appDB)

	// Handler executes a real RLS-protected query using the tenant resolved by middleware.
	mw := tenancy.Middleware(tenancy.MiddlewareConfig{
		Resolver:           resolver,
		TrustForwardedHost: false,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		surface, _ := tenancy.SurfaceFromContext(r.Context())
		if surface == tenancy.SurfaceHealth {
			w.WriteHeader(http.StatusOK)
			return
		}
		rt, err := tenancy.MustFromContext(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Bind request to RLS transaction as agency_member and ensure only this tenant's party is visible.
		tc := rt.NewTenantContext(sdk.ActorAgencyMember)
		tc.DataScope = sdk.DataScopeAll
		txCtx := sdk.WithTenantContext(r.Context(), tc)
		var partyCount int
		if err := rls.WithTenantTx(txCtx, appDB, &sql.TxOptions{ReadOnly: true}, func(innerCtx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(innerCtx, `SELECT COUNT(*) FROM core.parties`).Scan(&partyCount)
		}); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if partyCount != 1 {
			t.Errorf("host %s saw %d parties inside RLS tx, want 1", rt.Hostname, partyCount)
		}

		w.Header().Set("X-Resolved-Slug", rt.Slug)
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name       string
		host       string
		path       string
		fwdHost    string
		wantStatus int
		wantSlug   string
	}{
		// Health probe without valid domain
		{"healthz bypass", "127.0.0.1:8080", "/healthz", "", http.StatusOK, ""},

		// 'both' domain allows every surface
		{"both agency", "both.m12.coremkt.test", "/app/dashboard", "", http.StatusOK, "m12-alpha"},
		{"both portal", "BOTH.M12.COREMKT.TEST:443", "/portal/home", "", http.StatusOK, "m12-alpha"},
		{"both guest", "both.m12.coremkt.test", "/g/tok-123", "", http.StatusOK, "m12-alpha"},
		{"both api", "both.m12.coremkt.test", "/api/v1/parties", "", http.StatusOK, "m12-alpha"},
		{"both webhook", "both.m12.coremkt.test", "/webhooks/in/stripe", "", http.StatusOK, "m12-alpha"},
		{"both runtime", "both.m12.coremkt.test", "/runtime/react.js", "", http.StatusOK, "m12-alpha"},

		// 'agency_only' blocks portal and guest
		{"agency_only allows app", "erp.m12.coremkt.test", "/app/projects", "", http.StatusOK, "m12-alpha"},
		{"agency_only allows api", "erp.m12.coremkt.test", "/api/v1/parties", "", http.StatusOK, "m12-alpha"},
		{"agency_only allows webhook", "erp.m12.coremkt.test", "/webhooks/in/meta", "", http.StatusOK, "m12-alpha"},
		{"agency_only blocks portal", "erp.m12.coremkt.test", "/portal/projects", "", http.StatusNotFound, ""},
		{"agency_only blocks guest", "erp.m12.coremkt.test", "/g/tok-123", "", http.StatusNotFound, ""},

		// 'portal_only' blocks agency, api, webhooks, and path traversal
		{"portal_only allows portal", "portal.m12.coremkt.test", "/portal/approvals", "", http.StatusOK, "m12-alpha"},
		{"portal_only allows guest", "portal.m12.coremkt.test", "/g/tok-123", "", http.StatusOK, "m12-alpha"},
		{"portal_only allows runtime", "portal.m12.coremkt.test", "/runtime/ui-kit.js", "", http.StatusOK, "m12-alpha"},
		{"portal_only blocks app", "portal.m12.coremkt.test", "/app/settings", "", http.StatusNotFound, ""},
		{"portal_only blocks api", "portal.m12.coremkt.test", "/api/v1/parties", "", http.StatusNotFound, ""},
		{"portal_only blocks webhook", "portal.m12.coremkt.test", "/webhooks/in/stripe", "", http.StatusNotFound, ""},
		{"portal_only blocks traversal", "portal.m12.coremkt.test", "/portal/../app/settings", "", http.StatusNotFound, ""},

		// Anti-spoofing 404 cases
		{"unverified domain 404", "unverified.m12.coremkt.test", "/app/dashboard", "", http.StatusNotFound, ""},
		{"pending TLS domain 404", "notls.m12.coremkt.test", "/app/dashboard", "", http.StatusNotFound, ""},
		{"suspended tenant 404", "suspended.m12.coremkt.test", "/app/dashboard", "", http.StatusNotFound, ""},
		{"unknown domain 404", "does-not-exist.coremkt.test", "/app/dashboard", "", http.StatusNotFound, ""},
		{"spoofed X-Forwarded-Host ignored", "evil.coremkt.test", "/app/dashboard", "erp.m12.coremkt.test", http.StatusNotFound, ""},
	}

	var baseline404Body string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://"+tc.host+tc.path, nil)
			req.Host = tc.host
			if tc.fwdHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.fwdHost)
			}
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantSlug != "" && rec.Header().Get("X-Resolved-Slug") != tc.wantSlug {
				t.Fatalf("X-Resolved-Slug = %q, want %q", rec.Header().Get("X-Resolved-Slug"), tc.wantSlug)
			}
			if tc.wantStatus == http.StatusNotFound {
				if baseline404Body == "" {
					baseline404Body = rec.Body.String()
				} else if rec.Body.String() != baseline404Body {
					t.Fatalf("404 body mismatch: got %q, baseline %q", rec.Body.String(), baseline404Body)
				}
			}
		})
	}

	// Verify dev option WithAllowPendingTLS allows verified domain with pending TLS, while still blocking unverified domains.
	devResolver := tenancy.NewPostgresResolver(appDB, tenancy.WithAllowPendingTLS())
	if _, err := devResolver.ResolveHost(ctx, "notls.m12.coremkt.test"); err != nil {
		t.Fatalf("WithAllowPendingTLS should resolve verified domain with pending TLS, got: %v", err)
	}
	if _, err := devResolver.ResolveHost(ctx, "unverified.m12.coremkt.test"); err != tenancy.ErrTenantNotFound {
		t.Fatalf("WithAllowPendingTLS must still reject unverified domain, got: %v", err)
	}
}
