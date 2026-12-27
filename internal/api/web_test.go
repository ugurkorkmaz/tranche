package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithCORS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	handler := withCORS([]string{"https://app.example.com", "https://admin.example.com"}, next)

	t.Run("preflight allowed origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/v1/pools", nil)
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("preflight status = %d, want 204", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Errorf("allow origin = %q", got)
		}
		if !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "POST") {
			t.Errorf("allow methods = %q", rec.Header().Get("Access-Control-Allow-Methods"))
		}
		headers := rec.Header().Get("Access-Control-Allow-Headers")
		if !strings.Contains(headers, "Authorization") || !strings.Contains(headers, "Content-Type") {
			t.Errorf("allow headers = %q", headers)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Origin") {
			t.Errorf("vary = %q", rec.Header().Get("Vary"))
		}
	})

	t.Run("actual request allowed origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "https://app.example.com")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
			t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Errorf("allow origin = %q", got)
		}
	})

	t.Run("disallowed origin gets no CORS headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("allow origin = %q, want empty", got)
		}
		preflight := httptest.NewRequest(http.MethodOptions, "/v1/pools", nil)
		preflight.Header.Set("Origin", "https://evil.example")
		preflightRec := httptest.NewRecorder()
		handler.ServeHTTP(preflightRec, preflight)
		if preflightRec.Code != http.StatusNoContent || preflightRec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("disallowed preflight = %d %q", preflightRec.Code, preflightRec.Header().Get("Access-Control-Allow-Origin"))
		}
	})

	t.Run("wildcard allows any origin", func(t *testing.T) {
		wildcard := withCORS([]string{"*"}, next)
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "https://anything.example")
		rec := httptest.NewRecorder()
		wildcard.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://anything.example" {
			t.Errorf("allow origin = %q", got)
		}
	})
}

func TestParseCORSOrigins(t *testing.T) {
	origins, err := parseCORSOrigins(" https://app.example.com/, https://admin.example.com,https://app.example.com ")
	if err != nil {
		t.Fatalf("parse valid origins: %v", err)
	}
	if len(origins) != 2 || origins[0] != "https://app.example.com" || origins[1] != "https://admin.example.com" {
		t.Errorf("origins = %#v", origins)
	}
	for _, raw := range []string{"", "app.example.com", "https://app.example.com/path", "ftp://example.com", "https://user:pass@example.com"} {
		if _, err := parseCORSOrigins(raw); err == nil {
			t.Errorf("parseCORSOrigins(%q) error = nil, want error", raw)
		}
	}
	wildcard, err := parseCORSOrigins("*")
	if err != nil || len(wildcard) != 1 || wildcard[0] != "*" {
		t.Errorf("wildcard = %#v err=%v", wildcard, err)
	}
}
