package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestUUIDv7FormatAndUniqueness(t *testing.T) {
	id1, err := NewUUIDv7()
	if err != nil {
		t.Fatalf("NewUUIDv7() error: %v", err)
	}
	id2, err := NewUUIDv7()
	if err != nil {
		t.Fatalf("NewUUIDv7() second call error: %v", err)
	}
	if len(id1) != 36 || id1[14] != '7' {
		t.Fatalf("unexpected UUIDv7 format: %q", id1)
	}
	if id1 == id2 {
		t.Fatalf("generated duplicate UUIDv7: %q", id1)
	}
}

func TestPasswordHasherHashAndVerify(t *testing.T) {
	// Use lower cost inside unit test for speed; production defaults to DefaultPBKDF2Iterations (600,000).
	hasher := NewPasswordHasher(10000)
	encoded, err := hasher.Hash("SuperSecret!2026")
	if err != nil {
		t.Fatalf("Hash() error: %v", err)
	}
	if !strings.HasPrefix(encoded, "$pbkdf2-sha256$i=10000$") {
		t.Fatalf("unexpected encoded hash format: %q", encoded)
	}
	if !hasher.Verify("SuperSecret!2026", encoded) {
		t.Fatal("Verify() returned false for valid password")
	}
	if hasher.Verify("WrongPassword", encoded) {
		t.Fatal("Verify() returned true for wrong password")
	}
	if hasher.Verify("SuperSecret!2026", encoded+"tampered") {
		t.Fatal("Verify() returned true for tampered hash")
	}
}

func TestEvaluatePortalExposureLogicalAND(t *testing.T) {
	client := &Principal{
		TenantID:   "t-1",
		UserID:     "u-client",
		ActorType:  sdk.ActorClientUser,
		ActorScope: ActorScopePortal,
		PartyID:    "party-1",
		Permissions: map[string]struct{}{
			"portal.projects.read": {},
		},
	}

	baseInput := PortalTransparencyInput{
		ModuleID:             "projects",
		ModuleActive:         true,
		PolicyKey:            "projects.portal.enabled",
		PolicyEnabled:        true,
		RequiredPermission:   "portal.projects.read",
		ResourcePartyID:      "party-1",
		ResourceVisibility:   VisibilityClientVisible,
		AncestorVisibilities: []Visibility{VisibilityClientVisible, VisibilityClientVisible},
	}

	if err := EvaluatePortalExposure(client, baseInput); err != nil {
		t.Fatalf("all logical-AND conditions satisfied, got error: %v", err)
	}

	// Failing ANY single gate MUST return uniform ErrNotFound (404 anti-leak).
	failCases := []struct {
		name  string
		mut   func(in *PortalTransparencyInput)
		actor *Principal
	}{
		{"module inactive", func(in *PortalTransparencyInput) { in.ModuleActive = false }, client},
		{"policy disabled", func(in *PortalTransparencyInput) { in.PolicyEnabled = false }, client},
		{"missing permission", func(in *PortalTransparencyInput) { in.RequiredPermission = "portal.invoices.read" }, client},
		{"wrong party_id", func(in *PortalTransparencyInput) { in.ResourcePartyID = "party-other" }, client},
		{"internal_only resource", func(in *PortalTransparencyInput) { in.ResourceVisibility = VisibilityInternalOnly }, client},
		{"internal_only ancestor", func(in *PortalTransparencyInput) {
			in.AncestorVisibilities = []Visibility{VisibilityClientVisible, VisibilityInternalOnly}
		}, client},
		{"nil principal", func(_ *PortalTransparencyInput) {}, nil},
	}

	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput
			tc.mut(&in)
			if err := EvaluatePortalExposure(tc.actor, in); err != ErrNotFound {
				t.Fatalf("got err = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestEvaluateDataScope(t *testing.T) {
	agencyUser := "user-agency-1"
	cases := []struct {
		name  string
		actor *Principal
		rec   RecordOwnership
		want  bool
	}{
		{
			"agency all sees any record",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeAll},
			RecordOwnership{PartyID: "p-99", CreatedByUserID: "other"},
			true,
		},
		{
			"assigned_accounts allows assigned party",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeAssignedAccounts},
			RecordOwnership{PartyID: "p-1", AssignedAccount: true},
			true,
		},
		{
			"assigned_accounts blocks unassigned party",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeAssignedAccounts},
			RecordOwnership{PartyID: "p-2", AssignedAccount: false},
			false,
		},
		{
			"assigned_records allows creator or assignee",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeAssignedRecords},
			RecordOwnership{CreatedByUserID: agencyUser},
			true,
		},
		{
			"assigned_records blocks unrelated record",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeAssignedRecords},
			RecordOwnership{CreatedByUserID: "other", AssignedRecord: false},
			false,
		},
		{
			"own_only allows own record",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScopeOwnOnly},
			RecordOwnership{CreatedByUserID: agencyUser},
			true,
		},
		{
			"client_user always locked to own party",
			&Principal{ActorType: sdk.ActorClientUser, UserID: "u-c1", PartyID: "p-1", DataScope: DataScopeAll},
			RecordOwnership{PartyID: "p-2"},
			false,
		},
		{
			"unknown data_scope fails closed",
			&Principal{ActorType: sdk.ActorAgencyMember, UserID: agencyUser, DataScope: DataScope("invalid")},
			RecordOwnership{PartyID: "p-1", CreatedByUserID: agencyUser, AssignedAccount: true, AssignedRecord: true},
			false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EvaluateDataScope(tc.actor, tc.rec); got != tc.want {
				t.Fatalf("EvaluateDataScope() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSanitizePortalReturnPath(t *testing.T) {
	cases := map[string]string{
		"":                        "/portal",
		"/portal":                 "/portal",
		"/portal/approvals/12":    "/portal/approvals/12",
		"/portal/../app/settings": "/portal",
		"//evil.com/portal":       "/portal",
		"https://evil.com/portal": "/portal",
		"/app/dashboard":          "/portal",
	}
	for raw, want := range cases {
		if got := SanitizePortalReturnPath(raw); got != want {
			t.Errorf("SanitizePortalReturnPath(%q) = %q, want %q", raw, got, want)
		}
	}
}

type stubAuthenticator struct {
	principals map[string]*Principal
}

func (s *stubAuthenticator) AuthenticateSession(_ context.Context, tenantID, hostname, rawToken string) (*Principal, error) {
	p, ok := s.principals[rawToken]
	if !ok || p.TenantID != tenantID {
		return nil, ErrUnauthenticated
	}
	if p.Hostname != hostname {
		return nil, ErrHostnameMismatch
	}
	return p, nil
}

func TestSessionAndPreviewMiddlewares(t *testing.T) {
	now := time.Now().UTC()
	recentStepUp := now.Add(-2 * time.Minute)
	staleStepUp := now.Add(-30 * time.Minute)

	authStub := &stubAuthenticator{
		principals: map[string]*Principal{
			"tok-agency": {
				SessionID:        "s-agency",
				TenantID:         "t-1",
				UserID:           "u-agency",
				MembershipID:     "m-agency",
				ActorType:        sdk.ActorAgencyMember,
				ActorScope:       ActorScopeAgency,
				DataScope:        DataScopeAll,
				Hostname:         "both.alpha.test",
				StepUpVerifiedAt: &recentStepUp,
				Permissions: map[string]struct{}{
					"core.tenants.manage": {},
				},
			},
			"tok-agency-stale": {
				SessionID:        "s-agency-stale",
				TenantID:         "t-1",
				UserID:           "u-agency",
				MembershipID:     "m-agency",
				ActorType:        sdk.ActorAgencyMember,
				ActorScope:       ActorScopeAgency,
				DataScope:        DataScopeAll,
				Hostname:         "both.alpha.test",
				StepUpVerifiedAt: &staleStepUp,
				Permissions: map[string]struct{}{
					"core.tenants.manage": {},
				},
			},
			"tok-preview": {
				SessionID:          "s-preview",
				TenantID:           "t-1",
				UserID:             "u-client",
				MembershipID:       "m-client",
				ActorType:          sdk.ActorClientUser,
				ActorScope:         ActorScopePortal,
				PartyID:            "party-1",
				DataScope:          DataScopeOwnOnly,
				Hostname:           "both.alpha.test",
				IsPreview:          true,
				ImpersonatorUserID: "u-agency",
				Permissions: map[string]struct{}{
					"core.portal.access": {},
				},
			},
		},
	}

	resolved := &tenancy.ResolvedTenant{
		TenantID:  "t-1",
		Slug:      "alpha",
		Status:    "active",
		Hostname:  "both.alpha.test",
		HostScope: tenancy.HostScopeBoth,
	}

	wrap := func(final http.Handler) http.Handler {
		chain := SessionMiddleware(SessionMiddlewareConfig{
			Authenticator:     authStub,
			AllowBearerHeader: true,
		})(PreviewReadOnlyMiddleware(PreviewReadOnlyConfig{
			AllowedPostPaths: []string{"/portal/preview/exit"},
		})(final))

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := tenancy.WithResolvedTenant(r.Context(), resolved)
			ctx = tenancy.WithRouteSurface(ctx, tenancy.ClassifyRoute(r.URL.Path))
			chain.ServeHTTP(w, r.WithContext(ctx))
		})
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := sdk.MustTenantContext(r.Context()); err != nil {
			http.Error(w, "missing sdk tenant context", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// 1. Missing session token -> 401.
	req := httptest.NewRequest(http.MethodGet, "https://both.alpha.test/app/dashboard", nil)
	rec := httptest.NewRecorder()
	wrap(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", rec.Code)
	}

	// 2. Preview session GET /portal/home succeeds with X-Portal-Preview: true.
	req = httptest.NewRequest(http.MethodGet, "https://both.alpha.test/portal/home", nil)
	req.Header.Set("Authorization", "Bearer tok-preview")
	rec = httptest.NewRecorder()
	wrap(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Portal-Preview") != "true" {
		t.Fatalf("preview GET /portal/home = (%d, header=%q), want (200, true)", rec.Code, rec.Header().Get("X-Portal-Preview"))
	}

	// 3. Preview session POST /portal/approvals/1/approve MUST be blocked with 403.
	req = httptest.NewRequest(http.MethodPost, "https://both.alpha.test/portal/approvals/1/approve", nil)
	req.Header.Set("Authorization", "Bearer tok-preview")
	rec = httptest.NewRecorder()
	wrap(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Header().Get("X-Portal-Preview-ReadOnly") != "true" {
		t.Fatalf("preview POST mutation = (%d, header=%q), want (403, true)", rec.Code, rec.Header().Get("X-Portal-Preview-ReadOnly"))
	}

	// 4. Preview session explicit exit POST /portal/preview/exit MUST be allowed.
	req = httptest.NewRequest(http.MethodPost, "https://both.alpha.test/portal/preview/exit", nil)
	req.Header.Set("Authorization", "Bearer tok-preview")
	rec = httptest.NewRecorder()
	wrap(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview exit POST = %d, want 200", rec.Code)
	}

	// 5. Client/Preview session hitting /app/* MUST return 404 anti-leak.
	req = httptest.NewRequest(http.MethodGet, "https://both.alpha.test/app/billing", nil)
	req.Header.Set("Authorization", "Bearer tok-preview")
	rec = httptest.NewRecorder()
	wrap(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("client_user on /app/* = %d, want 404", rec.Code)
	}

	// 6. Client missing permission returns 404 (not 403) per ADR-01 anti-leak.
	req = httptest.NewRequest(http.MethodGet, "https://both.alpha.test/portal/invoices", nil)
	req.Header.Set("Authorization", "Bearer tok-preview")
	rec = httptest.NewRecorder()
	wrap(RequirePermission("portal.invoices.read")(okHandler)).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("client missing perm = %d, want 404", rec.Code)
	}

	// 7. Step-Up enforcement passes for fresh verification and rejects stale verification.
	stepUpHandler := wrap(RequireStepUp(10 * time.Minute)(okHandler))

	req = httptest.NewRequest(http.MethodPost, "https://both.alpha.test/app/secrets", nil)
	req.Header.Set("Authorization", "Bearer tok-agency")
	rec = httptest.NewRecorder()
	stepUpHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh step-up status = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "https://both.alpha.test/app/secrets", nil)
	req.Header.Set("Authorization", "Bearer tok-agency-stale")
	rec = httptest.NewRecorder()
	stepUpHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Header().Get("X-Step-Up-Required") != "true" {
		t.Fatalf("stale step-up = (%d, header=%q), want (403, true)", rec.Code, rec.Header().Get("X-Step-Up-Required"))
	}
}
