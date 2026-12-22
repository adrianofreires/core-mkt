package runtimebridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRuntimeBridgeServesAllShimsWithStrictHeaders(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/runtime/react.js", "/runtime/jsx-runtime.js", "/runtime/ui-kit.js"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
			t.Fatalf("GET %s Content-Type = %q, want application/javascript", path, ct)
		}
		if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
			t.Fatalf("GET %s X-Content-Type-Options = %q, want nosniff", path, nosniff)
		}
		if !strings.Contains(rec.Body.String(), "window.__ERP_HOST__") {
			t.Fatalf("GET %s body does not reference window.__ERP_HOST__", path)
		}
	}

	// Unknown runtime path must return 404.
	req := httptest.NewRequest(http.MethodGet, "/runtime/unknown.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /runtime/unknown.js = %d, want 404", rec.Code)
	}
}
