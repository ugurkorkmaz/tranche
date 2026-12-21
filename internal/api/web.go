package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
)

type clientConfigResponse struct {
	APIVersion         string `json:"api_version"`
	AuthMode           string `json:"auth_mode"`
	DemoMode           bool   `json:"demo_mode"`
	GitHubOAuthEnabled bool   `json:"github_oauth_enabled"`
	GitHubLoginURL     string `json:"github_login_url,omitempty"`
}

// registerClientConfigRoute serves public, read-only metadata that browser
// clients need before they call authenticated API methods.
func registerClientConfigRoute(mux *runtime.ServeMux, cfg Config) error {
	authMode := strings.ToLower(strings.TrimSpace(cfg.AuthMode))
	if authMode == "" {
		authMode = AuthModeDisabled
	}
	oauthSettings, err := newGitHubOAuthSettings(cfg)
	if err != nil {
		return err
	}
	githubEnabled := oauthSettings != nil
	githubLoginURL := ""
	if githubEnabled {
		githubLoginURL = "/v1/auth/github/login"
	}
	payload, err := json.Marshal(clientConfigResponse{
		APIVersion:         "v1",
		AuthMode:           authMode,
		DemoMode:           cfg.DemoMode,
		GitHubOAuthEnabled: githubEnabled,
		GitHubLoginURL:     githubLoginURL,
	})
	if err != nil {
		return fmt.Errorf("api: encode client config: %w", err)
	}
	if err := mux.HandlePath(http.MethodGet, "/v1/client-config", func(w http.ResponseWriter, _ *http.Request, _ map[string]string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}); err != nil {
		return fmt.Errorf("api: register client config route: %w", err)
	}
	return nil
}

type corsPolicy struct {
	allowAll bool
	allowed  map[string]struct{}
}

func newCORSPolicy(origins []string) corsPolicy {
	policy := corsPolicy{allowed: make(map[string]struct{}, len(origins))}
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin == "*" {
			policy.allowAll = true
			continue
		}
		if origin != "" {
			policy.allowed[origin] = struct{}{}
		}
	}
	return policy
}

func (p corsPolicy) allows(origin string) bool {
	if origin == "" {
		return false
	}
	if p.allowAll {
		return true
	}
	_, ok := p.allowed[origin]
	return ok
}

// withCORS adds CORS headers for allowed browser origins and answers preflight
// requests without passing them to the Gateway.
func withCORS(origins []string, next http.Handler) http.Handler {
	policy := newCORSPolicy(origins)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := policy.allows(origin)
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
