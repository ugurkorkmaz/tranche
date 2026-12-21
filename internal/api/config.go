package api

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultCORSOrigins = "http://localhost:3000,http://127.0.0.1:3000"

// Config controls the API server process.
type Config struct {
	DatabaseURL          string
	SimDatabaseURL       string
	GRPCAddr             string
	HTTPAddr             string
	RequestTimeout       time.Duration
	DemoMode             bool
	AuthMode             string
	JWTIssuer            string
	JWTAudience          string
	JWTHMACSecret        string
	JWTRSAPublicKey      string
	CORSAllowedOrigins   []string
	GitHubClientID       string
	GitHubClientSecret   string
	GitHubRedirectURL    string
	GitHubFrontendURL    string
	GitHubOperatorLogins []string
	GitHubAdminLogins    []string
	GitHubDefaultRole    string
	GitHubAuthorizeURL   string
	GitHubTokenURL       string
	GitHubUserURL        string
}

// ConfigFromEnv loads API configuration from environment variables.
func ConfigFromEnv() (Config, error) {
	cfg := Config{
		DatabaseURL:          strings.TrimSpace(os.Getenv("TRANCHE_DATABASE_URL")),
		SimDatabaseURL:       strings.TrimSpace(os.Getenv("TRANCHE_SIM_DATABASE_URL")),
		GRPCAddr:             envOrDefault("TRANCHE_GRPC_ADDR", ":50051"),
		HTTPAddr:             envOrDefault("TRANCHE_HTTP_ADDR", ":8080"),
		RequestTimeout:       15 * time.Second,
		GitHubClientID:       strings.TrimSpace(os.Getenv("TRANCHE_GITHUB_CLIENT_ID")),
		GitHubClientSecret:   strings.TrimSpace(os.Getenv("TRANCHE_GITHUB_CLIENT_SECRET")),
		GitHubRedirectURL:    strings.TrimSpace(os.Getenv("TRANCHE_GITHUB_REDIRECT_URL")),
		GitHubFrontendURL:    strings.TrimSpace(os.Getenv("TRANCHE_GITHUB_FRONTEND_URL")),
		GitHubOperatorLogins: parseLoginList(os.Getenv("TRANCHE_GITHUB_OPERATOR_LOGINS")),
		GitHubAdminLogins:    parseLoginList(os.Getenv("TRANCHE_GITHUB_ADMIN_LOGINS")),
		GitHubDefaultRole:    strings.ToLower(envOrDefault("TRANCHE_GITHUB_DEFAULT_ROLE", string(RoleMember))),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("api: TRANCHE_DATABASE_URL is required")
	}
	if value := strings.TrimSpace(os.Getenv("TRANCHE_REQUEST_TIMEOUT")); value != "" {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("api: invalid TRANCHE_REQUEST_TIMEOUT %q", value)
		}
		cfg.RequestTimeout = duration
	}
	if value := strings.TrimSpace(os.Getenv("TRANCHE_DEMO_MODE")); value != "" {
		demo, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf("api: invalid TRANCHE_DEMO_MODE %q", value)
		}
		cfg.DemoMode = demo
	}
	origins, err := parseCORSOrigins(envOrDefault("TRANCHE_CORS_ORIGINS", defaultCORSOrigins))
	if err != nil {
		return Config{}, err
	}
	cfg.CORSAllowedOrigins = origins
	cfg.AuthMode = strings.ToLower(envOrDefault("TRANCHE_AUTH_MODE", AuthModeDisabled))
	if cfg.AuthMode != AuthModeDisabled && cfg.AuthMode != AuthModeJWT {
		return Config{}, fmt.Errorf("api: invalid TRANCHE_AUTH_MODE %q", cfg.AuthMode)
	}
	if cfg.AuthMode == AuthModeJWT {
		cfg.JWTIssuer = strings.TrimSpace(os.Getenv("TRANCHE_JWT_ISSUER"))
		cfg.JWTAudience = strings.TrimSpace(os.Getenv("TRANCHE_JWT_AUDIENCE"))
		cfg.JWTHMACSecret = strings.TrimSpace(os.Getenv("TRANCHE_JWT_HMAC_SECRET"))
		cfg.JWTRSAPublicKey = strings.ReplaceAll(
			strings.TrimSpace(os.Getenv("TRANCHE_JWT_PUBLIC_KEY_PEM")), `\n`, "\n",
		)
		if cfg.JWTIssuer == "" || cfg.JWTAudience == "" {
			return Config{}, fmt.Errorf("api: TRANCHE_JWT_ISSUER and TRANCHE_JWT_AUDIENCE are required for jwt auth")
		}
		if (cfg.JWTHMACSecret == "") == (cfg.JWTRSAPublicKey == "") {
			return Config{}, fmt.Errorf(
				"api: set exactly one of TRANCHE_JWT_HMAC_SECRET or TRANCHE_JWT_PUBLIC_KEY_PEM for jwt auth",
			)
		}
	}
	if _, err := newGitHubOAuthSettings(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseLoginList(raw string) []string {
	seen := make(map[string]bool)
	logins := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		login := strings.ToLower(strings.TrimSpace(part))
		if login == "" || seen[login] {
			continue
		}
		seen[login] = true
		logins = append(logins, login)
	}
	return logins
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func parseCORSOrigins(raw string) ([]string, error) {
	seen := make(map[string]struct{})
	origins := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin == "" {
			continue
		}
		if origin != "*" {
			parsed, err := url.Parse(origin)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
				parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" ||
				parsed.Fragment != "" || parsed.User != nil {
				return nil, fmt.Errorf("api: invalid CORS origin %q", part)
			}
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	if len(origins) == 0 {
		return nil, fmt.Errorf("api: TRANCHE_CORS_ORIGINS must contain at least one origin")
	}
	return origins, nil
}
