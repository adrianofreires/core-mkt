package tenancy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestNormalizeHost(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"alpha.coremkt.test", "alpha.coremkt.test"},
		{"ALPHA.COREMKT.TEST:443", "alpha.coremkt.test"},
		{"Portal.Agency-01.com.br.", "portal.agency-01.com.br"},
		{"agency.localhost:8080", "agency.localhost"},
	}

	for _, tc := range valid {
		got, err := NormalizeHost(tc.in)
		if err != nil {
			t.Errorf("NormalizeHost(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"localhost",
		"127.0.0.1",
		"127.0.0.1:8080",
		"[::1]:8080",
		"alpha.coremkt.test:0",
		"alpha.coremkt.test:99999",
		"alpha.coremkt.test:abc",
		"alpha.coremkt.test, beta.coremkt.test",
		"alpha.coremkt.test/path",
		"user@alpha.coremkt.test",
		"-bad.coremkt.test",
		"bad-.coremkt.test",
		"double..dot.test",
		"under_score.coremkt.test",
		"bad\r\nheader.test",
	}

	for _, raw := range invalid {
		if got, err := NormalizeHost(raw); err == nil {
			t.Errorf("NormalizeHost(%q) succeeded with %q, want error", raw, got)
		}
	}
}

func TestClassifyRoutePreventsPathTraversal(t *testing.T) {
	cases := []struct {
		path string
		want RouteSurface
	}{
		{"/up", SurfaceHealth},
		{"/ready", SurfaceHealth},
		{"/", SurfaceRoot},
		{"/app", SurfaceAgency},
		{"/app/clients/123", SurfaceAgency},
		{"/auth/agency/login", SurfaceAgency},
		{"/portal", SurfacePortal},
		{"/portal/approvals/99", SurfacePortal},
		{"/auth/portal/login", SurfacePortal},
		{"/g/abc123token", SurfaceGuest},
		{"/api/v1/parties", SurfaceAPI},
		{"/webhooks/in/asaas", SurfaceWebhook},
		{"/runtime/react.js", SurfaceRuntime},
		{"/build/assets/app.js", SurfacePublicAsset},
		{"/i18n/abc/pt-BR.json", SurfacePublicAsset},
		{"/favicon.ico", SurfacePublicAsset},
		// Traversal bypass attempts MUST resolve to their true target surface.
		{"/portal/../app/settings", SurfaceAgency},
		{"/g/../../api/v1/secrets", SurfaceAPI},
		{"/app/../portal/home", SurfacePortal},
		{"//app/dashboard", SurfaceAgency},
		{"/unknown-page", SurfaceOther},
	}

	for _, tc := range cases {
		if got := ClassifyRoute(tc.path); got != tc.want {
			t.Errorf("ClassifyRoute(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestIsSurfaceAllowedMatrix(t *testing.T) {
	type matrixCase struct {
		scope   HostScope
		surface RouteSurface
		allowed bool
	}

	cases := []matrixCase{
		// both allows every surface
		{HostScopeBoth, SurfaceRoot, true},
		{HostScopeBoth, SurfaceAgency, true},
		{HostScopeBoth, SurfacePortal, true},
		{HostScopeBoth, SurfaceGuest, true},
		{HostScopeBoth, SurfaceAPI, true},
		{HostScopeBoth, SurfaceWebhook, true},
		{HostScopeBoth, SurfaceRuntime, true},

		// agency_only blocks portal and guest
		{HostScopeAgencyOnly, SurfaceRoot, true},
		{HostScopeAgencyOnly, SurfaceAgency, true},
		{HostScopeAgencyOnly, SurfaceAPI, true},
		{HostScopeAgencyOnly, SurfaceWebhook, true},
		{HostScopeAgencyOnly, SurfaceRuntime, true},
		{HostScopeAgencyOnly, SurfacePortal, false},
		{HostScopeAgencyOnly, SurfaceGuest, false},

		// portal_only blocks agency, api, and inbound webhooks
		{HostScopePortalOnly, SurfaceRoot, true},
		{HostScopePortalOnly, SurfacePortal, true},
		{HostScopePortalOnly, SurfaceGuest, true},
		{HostScopePortalOnly, SurfaceRuntime, true},
		{HostScopePortalOnly, SurfaceAgency, false},
		{HostScopePortalOnly, SurfaceAPI, false},
		{HostScopePortalOnly, SurfaceWebhook, false},

		// unknown scope fails closed
		{HostScope("invalid"), SurfaceRoot, false},
	}

	for _, tc := range cases {
		if got := IsSurfaceAllowed(tc.scope, tc.surface); got != tc.allowed {
			t.Errorf("IsSurfaceAllowed(%q, %q) = %v, want %v", tc.scope, tc.surface, got, tc.allowed)
		}
	}
}

type stubResolver struct {
	tenants map[string]*ResolvedTenant
	err     error
	calls   int
}

func (s *stubResolver) ResolveHost(_ context.Context, host string) (*ResolvedTenant, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	rt, ok := s.tenants[host]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return rt, nil
}

func TestMiddlewareEnforcesAntiSpoofingAndScope(t *testing.T) {
	portalTenant := &ResolvedTenant{
		TenantID:  "01940000-0000-7000-8000-000000000001",
		Slug:      "agency-alpha",
		Status:    "active",
		Hostname:  "portal.alpha.test",
		HostScope: HostScopePortalOnly,
	}
	agencyTenant := &ResolvedTenant{
		TenantID:  "01940000-0000-7000-8000-000000000001",
		Slug:      "agency-alpha",
		Status:    "active",
		Hostname:  "erp.alpha.test",
		HostScope: HostScopeAgencyOnly,
	}

	res := &stubResolver{
		tenants: map[string]*ResolvedTenant{
			"portal.alpha.test": portalTenant,
			"erp.alpha.test":    agencyTenant,
		},
	}

	var capturedTenant *ResolvedTenant
	var capturedSurface RouteSurface
	handler := Middleware(MiddlewareConfig{
		Resolver:           res,
		TrustForwardedHost: false,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedTenant, _ = FromContext(r.Context())
		capturedSurface, _ = SurfaceFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	// 1. The liveness probe bypasses resolver completely (even with raw IP Host from Docker/K8s probe).
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/up", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/up status = %d, want 200", rec.Code)
	}
	if res.calls != 0 {
		t.Fatalf("/up called resolver %d times, want 0", res.calls)
	}
	if capturedSurface != SurfaceHealth {
		t.Fatalf("/up surface = %q, want %q", capturedSurface, SurfaceHealth)
	}

	// 2. Allowed portal route injects ResolvedTenant, sets Vary: Host, and supports NewTenantContext.
	req = httptest.NewRequest(http.MethodGet, "https://portal.alpha.test/portal/dashboard", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("portal route status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("Vary") != "Host" {
		t.Fatalf("Vary header = %q, want Host", rec.Header().Get("Vary"))
	}
	if capturedTenant == nil || capturedTenant.TenantID != portalTenant.TenantID {
		t.Fatalf("capturedTenant = %+v, want %s", capturedTenant, portalTenant.TenantID)
	}
	if capturedTenant.DefaultSurface() != SurfacePortal {
		t.Fatalf("portal_only DefaultSurface() = %q, want %q", capturedTenant.DefaultSurface(), SurfacePortal)
	}
	tc := capturedTenant.NewTenantContext(sdk.ActorClientUser)
	if tc.TenantID != portalTenant.TenantID || tc.ActorType != sdk.ActorClientUser {
		t.Fatalf("NewTenantContext mismatch: %+v", tc)
	}

	// 3. Out-of-scope route on portal_only AND unknown host MUST return identical 404 body (anti-fingerprinting).
	reqOutOfScope := httptest.NewRequest(http.MethodGet, "https://portal.alpha.test/app/billing", nil)
	recOutOfScope := httptest.NewRecorder()
	handler.ServeHTTP(recOutOfScope, reqOutOfScope)

	reqUnknown := httptest.NewRequest(http.MethodGet, "https://nonexistent.attacker.test/app/billing", nil)
	recUnknown := httptest.NewRecorder()
	handler.ServeHTTP(recUnknown, reqUnknown)

	if recOutOfScope.Code != http.StatusNotFound || recUnknown.Code != http.StatusNotFound {
		t.Fatalf("status codes = (%d, %d), want (404, 404)", recOutOfScope.Code, recUnknown.Code)
	}
	if recOutOfScope.Body.String() != recUnknown.Body.String() {
		t.Fatalf("anti-spoofing leak: out-of-scope body %q differs from unknown host body %q", recOutOfScope.Body.String(), recUnknown.Body.String())
	}

	// 4. Spoofed X-Forwarded-Host MUST be ignored when TrustForwardedHost is false.
	reqSpoof := httptest.NewRequest(http.MethodGet, "https://evil.attacker.test/app/dashboard", nil)
	reqSpoof.Header.Set("X-Forwarded-Host", "erp.alpha.test")
	recSpoof := httptest.NewRecorder()
	handler.ServeHTTP(recSpoof, reqSpoof)
	if recSpoof.Code != http.StatusNotFound {
		t.Fatalf("spoofed X-Forwarded-Host returned %d, want 404", recSpoof.Code)
	}

	// 5. Path traversal attempt on portal_only MUST return 404.
	reqTraversal := httptest.NewRequest(http.MethodGet, "https://portal.alpha.test/portal/../app/settings", nil)
	recTraversal := httptest.NewRecorder()
	handler.ServeHTTP(recTraversal, reqTraversal)
	if recTraversal.Code != http.StatusNotFound {
		t.Fatalf("traversal on portal_only returned %d, want 404", recTraversal.Code)
	}

	// 6. Unexpected database error MUST fail closed with 503.
	errHandler := Middleware(MiddlewareConfig{
		Resolver: &stubResolver{err: errors.New("connection refused")},
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	reqDBErr := httptest.NewRequest(http.MethodGet, "https://erp.alpha.test/app/dashboard", nil)
	recDBErr := httptest.NewRecorder()
	errHandler.ServeHTTP(recDBErr, reqDBErr)
	if recDBErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("resolver infra error status = %d, want 503", recDBErr.Code)
	}
}
