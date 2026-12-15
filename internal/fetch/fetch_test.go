package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/archive"
)

type memRecorder struct{ records []archive.Record }

func (m *memRecorder) Write(_ context.Context, r archive.Record) error {
	m.records = append(m.records, r)
	return nil
}

func TestDoArchivesSuccessAndFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "test-agent" {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"title":"INVALID_REQUEST_PARAMETER"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	rec := &memRecorder{}
	c := &Client{Source: "test", HTTP: srv.Client(), UserAgent: "test-agent", Recorder: rec}
	ctx := context.Background()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ok", nil)
	body, err := c.Do(ctx, "ok", map[string]string{"q": "1"}, req)
	if err != nil || string(body) != `{"ok":true}` {
		t.Fatalf("Do = %q, %v", body, err)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/fail", nil)
	_, err = c.Do(ctx, "fail", nil, req)
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusBadRequest {
		t.Fatalf("expected StatusError 400, got %v", err)
	}

	if len(rec.records) != 2 {
		t.Fatalf("archived %d records, want 2", len(rec.records))
	}
	if r := rec.records[1]; r.HTTPStatus != 400 || r.Endpoint != "fail" || len(r.Body) == 0 {
		t.Errorf("failure record incomplete: %+v", r)
	}
}

func TestDoArchivesNetworkErrors(t *testing.T) {
	rec := &memRecorder{}
	c := &Client{Source: "test", HTTP: &http.Client{Timeout: time.Second}, Recorder: rec}
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:1/unreachable", nil)
	if _, err := c.Do(context.Background(), "x", nil, req); err == nil {
		t.Fatal("expected error")
	}
	if len(rec.records) != 1 || rec.records[0].Err == nil || rec.records[0].HTTPStatus != 0 {
		t.Errorf("network error not archived: %+v", rec.records)
	}
}

func TestMinInterval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	c := &Client{Source: "test", HTTP: srv.Client(), MinInterval: 50 * time.Millisecond}
	start := time.Now()
	for range 3 {
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		if _, err := c.Do(context.Background(), "x", nil, req); err != nil {
			t.Fatal(err)
		}
	}
	if el := time.Since(start); el < 100*time.Millisecond {
		t.Errorf("3 requests took %v, want >= 100ms", el)
	}
}
