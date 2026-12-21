package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"

	poolv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/pool/v1"
	"github.com/ugurkorkmaz/tranche/internal/api"
)

type fakeGitHub struct {
	server *httptest.Server
	logins map[string]string
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	fake := &fakeGitHub{
		logins: map[string]string{
			"code-member": "octo-member",
			"code-ops":    "octo-ops",
			"code-admin":  "octo-admin",
		},
	}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			_ = r.ParseForm()
			if r.FormValue("client_id") != "github-client" ||
				r.FormValue("client_secret") != "github-secret" ||
				r.FormValue("redirect_uri") != "http://localhost:8080/v1/auth/github/callback" {
				http.Error(w, "bad client", http.StatusUnauthorized)
				return
			}
			code := r.FormValue("code")
			login, ok := fake.logins[code]
			if !ok {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":             "bad_verification_code",
					"error_description": "bad code",
				})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "gh-token-" + login,
				"token_type":   "bearer",
				"scope":        "read:user",
			})
		case "/user":
			auth := r.Header.Get("Authorization")
			login := strings.TrimPrefix(auth, "Bearer gh-token-")
			if login == auth || login == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":      login,
				"id":         123,
				"name":       strings.ToUpper(login),
				"avatar_url": "https://avatars.example/" + login,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func oauthConfig(githubURL string) api.Config {
	return api.Config{
		AuthMode:             api.AuthModeJWT,
		JWTIssuer:            testJWTIssuer,
		JWTAudience:          testJWTAudience,
		JWTHMACSecret:        testJWTSecret,
		GitHubClientID:       "github-client",
		GitHubClientSecret:   "github-secret",
		GitHubRedirectURL:    "http://localhost:8080/v1/auth/github/callback",
		GitHubFrontendURL:    "http://localhost:3000",
		GitHubOperatorLogins: []string{"Octo-Ops"},
		GitHubAdminLogins:    []string{"octo-admin"},
		GitHubDefaultRole:    "member",
		GitHubAuthorizeURL:   githubURL + "/login/oauth/authorize",
		GitHubTokenURL:       githubURL + "/login/oauth/access_token",
		GitHubUserURL:        githubURL + "/user",
	}
}

type noRedirectClient struct {
	client *http.Client
}

func newNoRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func TestGitHubOAuthFlowAndRoleMapping(t *testing.T) {
	db, _ := openAPITestPool(t)
	fake := newFakeGitHub(t)
	cfg := oauthConfig(fake.server.URL)
	server, conn := startCoreAPIServer(t, db, cfg)

	// Client config advertises GitHub login.
	configResp, err := http.Get("http://" + server.HTTPAddr() + "/v1/client-config")
	if err != nil {
		t.Fatalf("get client config: %v", err)
	}
	var clientConfig struct {
		GitHubOAuthEnabled bool   `json:"github_oauth_enabled"`
		GitHubLoginURL     string `json:"github_login_url"`
	}
	if err := json.NewDecoder(configResp.Body).Decode(&clientConfig); err != nil {
		t.Fatalf("decode client config: %v", err)
	}
	_ = configResp.Body.Close()
	if !clientConfig.GitHubOAuthEnabled || clientConfig.GitHubLoginURL != "/v1/auth/github/login" {
		t.Fatalf("client config = %+v", clientConfig)
	}

	httpClient := newNoRedirectClient()
	auth, err := api.NewAuthenticator(cfg)
	if err != nil {
		t.Fatalf("new authenticator: %v", err)
	}
	poolClient := poolv1.NewPoolServiceClient(conn)
	cases := []struct {
		code     string
		login    string
		expected api.Role
	}{
		{"code-member", "octo-member", api.RoleMember},
		{"code-ops", "octo-ops", api.RoleOperator},
		{"code-admin", "octo-admin", api.RoleAdmin},
	}
	for _, tc := range cases {
		t.Run(tc.login, func(t *testing.T) {
			loginResp, err := httpClient.Get("http://" + server.HTTPAddr() + "/v1/auth/github/login")
			if err != nil {
				t.Fatalf("login: %v", err)
			}
			if loginResp.StatusCode != http.StatusFound {
				t.Fatalf("login status = %d, want 302", loginResp.StatusCode)
			}
			location, err := url.Parse(loginResp.Header.Get("Location"))
			if err != nil {
				t.Fatalf("parse login location: %v", err)
			}
			if !strings.HasPrefix(location.String(), fake.server.URL+"/login/oauth/authorize") {
				t.Fatalf("authorize location = %s", location)
			}
			query := location.Query()
			if query.Get("client_id") != "github-client" ||
				query.Get("redirect_uri") != "http://localhost:8080/v1/auth/github/callback" ||
				query.Get("scope") != "read:user" || query.Get("state") == "" {
				t.Fatalf("authorize query = %v", query)
			}
			var stateCookie *http.Cookie
			for _, cookie := range loginResp.Cookies() {
				if cookie.Name == "tranche_oauth_state" {
					stateCookie = cookie
				}
			}
			if stateCookie == nil || stateCookie.Value != query.Get("state") || !stateCookie.HttpOnly {
				t.Fatalf("state cookie = %+v", stateCookie)
			}
			_ = loginResp.Body.Close()

			callbackURL := "http://" + server.HTTPAddr() +
				"/v1/auth/github/callback?code=" + url.QueryEscape(tc.code) +
				"&state=" + url.QueryEscape(query.Get("state"))
			callbackReq, _ := http.NewRequest(http.MethodGet, callbackURL, nil)
			callbackReq.AddCookie(stateCookie)
			callbackResp, err := httpClient.Do(callbackReq)
			if err != nil {
				t.Fatalf("callback: %v", err)
			}
			if callbackResp.StatusCode != http.StatusFound {
				t.Fatalf("callback status = %d, want 302", callbackResp.StatusCode)
			}
			returned, err := url.Parse(callbackResp.Header.Get("Location"))
			if err != nil {
				t.Fatalf("parse callback location: %v", err)
			}
			_ = callbackResp.Body.Close()
			if !strings.HasPrefix(returned.String(), "http://localhost:3000#access_token=") {
				t.Fatalf("callback location = %s", returned)
			}
			fragment, err := url.ParseQuery(returned.Fragment)
			if err != nil {
				t.Fatalf("parse fragment: %v", err)
			}
			token := fragment.Get("access_token")
			if token == "" {
				t.Fatalf("callback fragment = %q", returned.Fragment)
			}
			identity, err := auth.Authenticate(context.Background(), token)
			if err != nil {
				t.Fatalf("authenticate issued token: %v", err)
			}
			if identity.Subject != tc.login || identity.HighestRole() != tc.expected {
				t.Fatalf("identity = %+v, want login=%s role=%s", identity, tc.login, tc.expected)
			}
			authCtx := metadata.AppendToOutgoingContext(
				context.Background(), "authorization", "Bearer "+token,
			)
			if _, err := poolClient.ListCampaigns(authCtx, &poolv1.ListCampaignsRequest{}); err != nil {
				t.Fatalf("authenticated API call: %v", err)
			}
		})
	}

	// Member token cannot call operator-only campaign mutation.
	memberToken := runOAuthLoginForTest(t, server.HTTPAddr(), httpClient, "code-member")
	memberCtx := metadata.AppendToOutgoingContext(
		context.Background(), "authorization", "Bearer "+memberToken,
	)
	_, err = poolClient.CreateCampaign(memberCtx, campaignCreateRequest(
		"oauth-member-create", "OAUTH-CAM", poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
	))
	requireGRPCDetail(t, err, codes.PermissionDenied, "PERMISSION_DENIED")

	// Invalid state and failed GitHub exchange redirect with auth_error.
	stateResp, err := httpClient.Get("http://" + server.HTTPAddr() + "/v1/auth/github/callback?code=code-member&state=wrong")
	if err != nil {
		t.Fatalf("invalid state callback: %v", err)
	}
	assertOAuthErrorRedirect(t, stateResp)
	errResp, err := httpClient.Get("http://" + server.HTTPAddr() + "/v1/auth/github/login")
	if err != nil {
		t.Fatalf("exchange error login: %v", err)
	}
	errLocation, _ := url.Parse(errResp.Header.Get("Location"))
	stateFromLoc := errLocation.Query().Get("state")
	var errStateCookie *http.Cookie
	for _, cookie := range errResp.Cookies() {
		if cookie.Name == "tranche_oauth_state" {
			errStateCookie = cookie
		}
	}
	_ = errResp.Body.Close()
	failReq, _ := http.NewRequest(
		http.MethodGet,
		"http://"+server.HTTPAddr()+"/v1/auth/github/callback?code=missing-code&state="+url.QueryEscape(stateFromLoc),
		nil,
	)
	failReq.AddCookie(errStateCookie)
	failResp, err := httpClient.Do(failReq)
	if err != nil {
		t.Fatalf("failed exchange callback: %v", err)
	}
	assertOAuthErrorRedirect(t, failResp)
}

func runOAuthLoginForTest(t *testing.T, addr string, client *http.Client, code string) string {
	t.Helper()
	loginResp, err := client.Get("http://" + addr + "/v1/auth/github/login")
	if err != nil {
		t.Fatalf("oauth login: %v", err)
	}
	location, _ := url.Parse(loginResp.Header.Get("Location"))
	var stateCookie *http.Cookie
	for _, cookie := range loginResp.Cookies() {
		if cookie.Name == "tranche_oauth_state" {
			stateCookie = cookie
		}
	}
	_ = loginResp.Body.Close()
	req, _ := http.NewRequest(
		http.MethodGet,
		fmt.Sprintf("http://%s/v1/auth/github/callback?code=%s&state=%s",
			addr, url.QueryEscape(code), url.QueryEscape(location.Query().Get("state"))),
		nil,
	)
	req.AddCookie(stateCookie)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("oauth callback: %v", err)
	}
	defer resp.Body.Close()
	returned, _ := url.Parse(resp.Header.Get("Location"))
	fragment, _ := url.ParseQuery(returned.Fragment)
	return fragment.Get("access_token")
}

func assertOAuthErrorRedirect(t *testing.T, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("oauth error status = %d, want 302", resp.StatusCode)
	}
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse oauth error location: %v", err)
	}
	fragment, _ := url.ParseQuery(location.Fragment)
	if !strings.HasPrefix(location.String(), "http://localhost:3000#auth_error=") ||
		fragment.Get("auth_error") == "" {
		t.Fatalf("oauth error location = %s", location)
	}
	_ = resp.Body.Close()
}

func TestGitHubOAuthConfigValidation(t *testing.T) {
	t.Setenv("TRANCHE_DATABASE_URL", "postgres://example/db")
	t.Setenv("TRANCHE_AUTH_MODE", "jwt")
	t.Setenv("TRANCHE_JWT_ISSUER", testJWTIssuer)
	t.Setenv("TRANCHE_JWT_AUDIENCE", testJWTAudience)
	t.Setenv("TRANCHE_JWT_HMAC_SECRET", testJWTSecret)
	t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "")
	t.Setenv("TRANCHE_GITHUB_CLIENT_ID", "client")
	t.Setenv("TRANCHE_GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("TRANCHE_GITHUB_REDIRECT_URL", "http://localhost:8080/v1/auth/github/callback")
	t.Setenv("TRANCHE_GITHUB_FRONTEND_URL", "http://localhost:3000")
	t.Setenv("TRANCHE_GITHUB_OPERATOR_LOGINS", "Octo-Ops, second-ops, octo-ops")
	t.Setenv("TRANCHE_GITHUB_ADMIN_LOGINS", "octo-admin")
	t.Setenv("TRANCHE_GITHUB_DEFAULT_ROLE", "operator")
	cfg, err := api.ConfigFromEnv()
	if err != nil {
		t.Fatalf("github oauth config: %v", err)
	}
	if cfg.GitHubClientID != "client" || cfg.GitHubClientSecret != "secret" ||
		cfg.GitHubDefaultRole != "operator" ||
		len(cfg.GitHubOperatorLogins) != 2 || cfg.GitHubOperatorLogins[0] != "octo-ops" ||
		cfg.GitHubOperatorLogins[1] != "second-ops" ||
		len(cfg.GitHubAdminLogins) != 1 || cfg.GitHubAdminLogins[0] != "octo-admin" {
		t.Errorf("github config = %+v", cfg)
	}

	t.Setenv("TRANCHE_GITHUB_DEFAULT_ROLE", "owner")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("invalid default role error = nil, want error")
	}
	t.Setenv("TRANCHE_GITHUB_DEFAULT_ROLE", "member")
	t.Setenv("TRANCHE_GITHUB_CLIENT_SECRET", "")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("partial github config error = nil, want error")
	}
	t.Setenv("TRANCHE_GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("TRANCHE_AUTH_MODE", "disabled")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("github oauth without jwt auth error = nil, want error")
	}
}
