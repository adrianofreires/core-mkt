package guest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

type stubGateService struct {
	confirmCalls int
	lastReq      ConfirmEntryRequest
	result       *ConfirmEntryResult
	err          error
}

func (s *stubGateService) ConfirmEntry(_ context.Context, req ConfirmEntryRequest) (*ConfirmEntryResult, error) {
	s.confirmCalls++
	s.lastReq = req
	if s.err != nil {
		return nil, s.err
	}
	return s.result, nil
}

type stubGuestAuth struct {
	principal *GuestPrincipal
	err       error
}

func (s *stubGuestAuth) AuthenticateGuestSession(_ context.Context, _, _, _ string) (*GuestPrincipal, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.principal, nil
}

func TestAntiUnfurlingGETNeverCallsServiceOrLeaksMetadata(t *testing.T) {
	svc := &stubGateService{}
	handler := NewGateHandler(GateHandlerConfig{Service: svc})

	rt := &tenancy.ResolvedTenant{
		TenantID:    "tenant-1",
		Slug:        "secret-agency",
		DisplayName: "Secret Agency Name",
		Hostname:    "portal.secret.test",
		HostScope:   tenancy.HostScopePortalOnly,
	}

	req := httptest.NewRequest(http.MethodGet, "https://portal.secret.test/g/validToken1234567890", nil)
	req = req.WithContext(tenancy.WithResolvedTenant(req.Context(), rt))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /g/{token} status = %d, want 200", rec.Code)
	}
	if svc.confirmCalls != 0 {
		t.Fatalf("ANTI-UNFURLING VIOLATION: GET invoked ConfirmEntry %d times, want 0", svc.confirmCalls)
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow, noarchive" {
		t.Fatalf("X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q", rec.Header().Get("Referrer-Policy"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	body := rec.Body.String()
	if strings.Contains(body, "Secret Agency Name") || strings.Contains(body, "og:") {
		t.Fatalf("neutral gate leaked tenant or OpenGraph metadata: %s", body)
	}
	if !strings.Contains(body, `action="/g/validToken1234567890/enter"`) {
		t.Fatalf("neutral gate missing POST confirmation form action: %s", body)
	}
}

func TestGatePOSTConfirmationOTPAndCookie(t *testing.T) {
	rt := &tenancy.ResolvedTenant{
		TenantID:  "tenant-1",
		Hostname:  "portal.alpha.test",
		HostScope: tenancy.HostScopePortalOnly,
	}

	// 1. OTP required response
	otpSvc := &stubGateService{err: ErrOTPRequired}
	hOTP := NewGateHandler(GateHandlerConfig{Service: otpSvc})
	req := httptest.NewRequest(http.MethodPost, "https://portal.alpha.test/g/validToken1234567890/enter", nil)
	req = req.WithContext(tenancy.WithResolvedTenant(req.Context(), rt))
	rec := httptest.NewRecorder()
	hOTP.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Guest-OTP-Required") != "true" {
		t.Fatalf("OTP required = (%d, header=%q), want (401, true)", rec.Code, rec.Header().Get("X-Guest-OTP-Required"))
	}

	// 2. Successful confirmation sets host-locked HttpOnly Secure cookie
	okSvc := &stubGateService{
		result: &ConfirmEntryResult{
			RawSessionToken: "guest-sess-raw-token",
			Principal: &GuestPrincipal{
				TenantID:   "tenant-1",
				PartyID:    "party-1",
				ModuleID:   "approvals",
				ResourceID: "res-1",
				ExpiresAt:  time.Now().UTC().Add(time.Hour),
			},
		},
	}
	hOK := NewGateHandler(GateHandlerConfig{Service: okSvc})
	form := url.Values{"otp_code": {"654321"}}
	req = httptest.NewRequest(http.MethodPost, "https://portal.alpha.test/g/validToken1234567890/enter", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(tenancy.WithResolvedTenant(req.Context(), rt))
	rec = httptest.NewRecorder()
	hOK.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST confirm status = %d, want 200", rec.Code)
	}
	if okSvc.lastReq.OTPCode != "654321" {
		t.Fatalf("forwarded OTPCode = %q, want 654321", okSvc.lastReq.OTPCode)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != DefaultGuestCookieName || c.Value != "guest-sess-raw-token" || !c.HttpOnly || !c.Secure || c.Domain != "" || c.Path != "/" {
		t.Fatalf("unexpected guest cookie attributes: %+v", c)
	}
}

func TestGuestSessionMiddlewareAndRequireAction(t *testing.T) {
	gp := &GuestPrincipal{
		SessionID:    "gs-1",
		GuestLinkID:  "gl-1",
		TenantID:     "tenant-1",
		PartyID:      "party-1",
		ModuleID:     "approvals",
		ResourceType: "creative",
		ResourceID:   "res-99",
		Hostname:     "portal.alpha.test",
		AllowedActions: map[string]struct{}{
			"view": {},
		},
	}

	rt := &tenancy.ResolvedTenant{TenantID: "tenant-1", Hostname: "portal.alpha.test", HostScope: tenancy.HostScopePortalOnly}

	mw := SessionMiddleware(SessionMiddlewareConfig{
		Authenticator:     &stubGuestAuth{principal: gp},
		AllowBearerHeader: true,
	})

	viewHandler := mw(RequireAction("view")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tc, err := sdk.MustTenantContext(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if string(tc.ActorType) != "guest_token" || tc.GuestResourceID != "res-99" || tc.GuestModuleID != "approvals" || tc.PartyID != "party-1" {
			t.Errorf("unexpected guest sdk.TenantContext: %+v", tc)
		}
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodGet, "https://portal.alpha.test/g/item", nil)
	req.Header.Set("Authorization", "Bearer guest-sess-raw-token")
	req = req.WithContext(tenancy.WithResolvedTenant(req.Context(), rt))
	rec := httptest.NewRecorder()
	viewHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed action 'view' status = %d, want 200", rec.Code)
	}

	// Unpermitted action 'approve' MUST return anti-leak 404.
	approveHandler := mw(RequireAction("approve")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	req = httptest.NewRequest(http.MethodPost, "https://portal.alpha.test/g/item/approve", nil)
	req.Header.Set("Authorization", "Bearer guest-sess-raw-token")
	req = req.WithContext(tenancy.WithResolvedTenant(req.Context(), rt))
	rec = httptest.NewRecorder()
	approveHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disallowed action 'approve' status = %d, want 404", rec.Code)
	}
}
