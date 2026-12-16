package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The route table must register without conflicts, keep unknown API paths as JSON 404s and
// leave everything else to the web UI.
func TestRoutes(t *testing.T) {
	h := (&Server{}).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("unknown API path: %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/somewhere", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST to the UI: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/learnings", nil))
	if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound { // 404 when the UI is not built
		t.Fatalf("UI path: %d", rec.Code)
	}
}
