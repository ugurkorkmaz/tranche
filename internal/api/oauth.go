package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
)

const (
	githubOAuthStateCookie = "tranche_oauth_state"
	githubOAuthStatePath   = "/v1/auth/github"
	githubSessionTTL       = 12 * time.Hour
	githubMaxResponseBytes = 1 << 20

	defaultGitHubAuthorizeURL = "https://github.com/login/oauth/authorize"
	defaultGitHubTokenURL     = "https://github.com/login/oauth/access_token"
	defaultGitHubUserURL      = "https://api.github.com/user"
)

// githubOAuthSettings holds validated GitHub OAuth configuration.
type githubOAuthSettings struct {
	clientID     string
	clientSecret string
	redirectURL  string
	frontendURL  string
	authorizeURL string
	tokenURL     string
	userURL      string
	operatorSet  map[string]bool
	adminSet     map[string]bool
	defaultRole  Role
	issuer       string
	audience     string
	hmacSecret   []byte
	httpClient   *http.Client
	now          func() time.Time
}

func newGitHubOAuthSettings(cfg Config) (*githubOAuthSettings, error) {
	clientID := strings.TrimSpace(cfg.GitHubClientID)
	clientSecret := strings.TrimSpace(cfg.GitHubClientSecret)
	redirectURL := strings.TrimSpace(cfg.GitHubRedirectURL)
	frontendURL := strings.TrimRight(strings.TrimSpace(cfg.GitHubFrontendURL), "/")
	operatorLogins := cfg.GitHubOperatorLogins
	adminLogins := cfg.GitHubAdminLogins
	configured := clientID != "" || clientSecret != "" || redirectURL != "" ||
		frontendURL != "" || len(operatorLogins) > 0 || len(adminLogins) > 0
	if !configured {
		return nil, nil
	}
	if clientID == "" || clientSecret == "" || redirectURL == "" || frontendURL == "" {
		return nil, fmt.Errorf(
			"api: TRANCHE_GITHUB_CLIENT_ID, TRANCHE_GITHUB_CLIENT_SECRET, TRANCHE_GITHUB_REDIRECT_URL, and TRANCHE_GITHUB_FRONTEND_URL are all required for GitHub OAuth",
		)
	}
	if strings.ToLower(strings.TrimSpace(cfg.AuthMode)) != AuthModeJWT {
		return nil, fmt.Errorf("api: GitHub OAuth requires TRANCHE_AUTH_MODE=jwt")
	}
	if cfg.JWTHMACSecret == "" && cfg.JWTRSAPublicKey != "" {
		return nil, fmt.Errorf("api: GitHub OAuth requires an HMAC JWT secret to sign sessions")
	}
	if len(cfg.JWTHMACSecret) < 16 {
		return nil, fmt.Errorf("api: GitHub OAuth requires TRANCHE_JWT_HMAC_SECRET with at least 16 bytes")
	}
	if strings.TrimSpace(cfg.JWTIssuer) == "" || strings.TrimSpace(cfg.JWTAudience) == "" {
		return nil, fmt.Errorf("api: GitHub OAuth requires TRANCHE_JWT_ISSUER and TRANCHE_JWT_AUDIENCE")
	}
	if err := validateOAuthURL("TRANCHE_GITHUB_REDIRECT_URL", redirectURL); err != nil {
		return nil, err
	}
	if err := validateOAuthURL("TRANCHE_GITHUB_FRONTEND_URL", frontendURL); err != nil {
		return nil, err
	}
	defaultRoleRaw := strings.ToLower(strings.TrimSpace(cfg.GitHubDefaultRole))
	if defaultRoleRaw == "" {
		defaultRoleRaw = string(RoleMember)
	}
	defaultRole := Role(defaultRoleRaw)
	if roleRank(defaultRole) == 0 {
		return nil, fmt.Errorf("api: invalid TRANCHE_GITHUB_DEFAULT_ROLE %q", cfg.GitHubDefaultRole)
	}
	authorizeURL := strings.TrimSpace(cfg.GitHubAuthorizeURL)
	if authorizeURL == "" {
		authorizeURL = defaultGitHubAuthorizeURL
	}
	tokenURL := strings.TrimSpace(cfg.GitHubTokenURL)
	if tokenURL == "" {
		tokenURL = defaultGitHubTokenURL
	}
	userURL := strings.TrimSpace(cfg.GitHubUserURL)
	if userURL == "" {
		userURL = defaultGitHubUserURL
	}
	operatorSet := make(map[string]bool, len(operatorLogins))
	for _, login := range operatorLogins {
		if trimmed := strings.ToLower(strings.TrimSpace(login)); trimmed != "" {
			operatorSet[trimmed] = true
		}
	}
	adminSet := make(map[string]bool, len(adminLogins))
	for _, login := range adminLogins {
		if trimmed := strings.ToLower(strings.TrimSpace(login)); trimmed != "" {
			adminSet[trimmed] = true
		}
	}
	return &githubOAuthSettings{
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURL:  redirectURL,
		frontendURL:  frontendURL,
		authorizeURL: authorizeURL,
		tokenURL:     tokenURL,
		userURL:      userURL,
		operatorSet:  operatorSet,
		adminSet:     adminSet,
		defaultRole:  defaultRole,
		issuer:       strings.TrimSpace(cfg.JWTIssuer),
		audience:     strings.TrimSpace(cfg.JWTAudience),
		hmacSecret:   []byte(cfg.JWTHMACSecret),
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		now:          time.Now,
	}, nil
}

func validateOAuthURL(field, value string) error {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("api: %s must be an http or https URL", field)
	}
	return nil
}

func (g *githubOAuthSettings) roleFor(login string) Role {
	login = strings.ToLower(strings.TrimSpace(login))
	if g.adminSet[login] {
		return RoleAdmin
	}
	if g.operatorSet[login] {
		return RoleOperator
	}
	return g.defaultRole
}

func (g *githubOAuthSettings) registerRoutes(mux *runtime.ServeMux) error {
	if err := mux.HandlePath(http.MethodGet, "/v1/auth/github/login", g.handleLogin); err != nil {
		return fmt.Errorf("api: register GitHub login route: %w", err)
	}
	if err := mux.HandlePath(http.MethodGet, "/v1/auth/github/callback", g.handleCallback); err != nil {
		return fmt.Errorf("api: register GitHub callback route: %w", err)
	}
	return nil
}

func newOAuthState() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (g *githubOAuthSettings) handleLogin(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	state, err := newOAuthState()
	if err != nil {
		http.Error(w, "GitHub girişi başlatılamadı.", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     githubOAuthStateCookie,
		Value:    state,
		Path:     githubOAuthStatePath,
		HttpOnly: true,
		Secure:   strings.HasPrefix(strings.ToLower(g.redirectURL), "https://"),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	authorize, err := url.Parse(g.authorizeURL)
	if err != nil {
		http.Error(w, "GitHub yetkilendirme adresi geçersiz.", http.StatusInternalServerError)
		return
	}
	query := authorize.Query()
	query.Set("client_id", g.clientID)
	query.Set("redirect_uri", g.redirectURL)
	query.Set("scope", "read:user")
	query.Set("state", state)
	query.Set("allow_signup", "true")
	authorize.RawQuery = query.Encode()
	http.Redirect(w, r, authorize.String(), http.StatusFound)
}

type githubTokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

type githubUserResponse struct {
	Login     string `json:"login"`
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

func (g *githubOAuthSettings) handleCallback(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	query := r.URL.Query()
	state := strings.TrimSpace(query.Get("state"))
	cookie, err := r.Cookie(githubOAuthStateCookie)
	if err != nil || state == "" || cookie.Value == "" || !hmac.Equal([]byte(state), []byte(cookie.Value)) {
		g.redirectAuthError(w, r, "GitHub giriş doğrulaması başarısız. Lütfen tekrar deneyin.")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     githubOAuthStateCookie,
		Value:    "",
		Path:     githubOAuthStatePath,
		HttpOnly: true,
		Secure:   strings.HasPrefix(strings.ToLower(g.redirectURL), "https://"),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	if githubError := strings.TrimSpace(query.Get("error")); githubError != "" {
		g.redirectAuthError(w, r, "GitHub erişimi reddedildi.")
		return
	}
	code := strings.TrimSpace(query.Get("code"))
	if code == "" {
		g.redirectAuthError(w, r, "GitHub yetkilendirme kodu gelmedi.")
		return
	}
	accessToken, err := g.exchangeCode(r, code)
	if err != nil {
		g.redirectAuthError(w, r, "GitHub oturumu doğrulanamadı. Lütfen tekrar deneyin.")
		return
	}
	user, err := g.fetchUser(r, accessToken)
	if err != nil || strings.TrimSpace(user.Login) == "" {
		g.redirectAuthError(w, r, "GitHub kullanıcı bilgisi alınamadı.")
		return
	}
	login := strings.ToLower(strings.TrimSpace(user.Login))
	token, err := g.issueToken(login, user.Name, user.AvatarURL)
	if err != nil {
		g.redirectAuthError(w, r, "Oturum anahtarı oluşturulamadı.")
		return
	}
	frontend, err := url.Parse(g.frontendURL)
	if err != nil {
		http.Error(w, "Frontend adresi geçersiz.", http.StatusInternalServerError)
		return
	}
	frontend.Fragment = "access_token=" + token
	http.Redirect(w, r, frontend.String(), http.StatusFound)
}

func (g *githubOAuthSettings) exchangeCode(r *http.Request, code string) (string, error) {
	form := url.Values{}
	form.Set("client_id", g.clientID)
	form.Set("client_secret", g.clientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", g.redirectURL)
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, g.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", "tranche")
	response, err := g.httpClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, githubMaxResponseBytes))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github token status %d", response.StatusCode)
	}
	var token githubTokenResponse
	if err := json.Unmarshal(body, &token); err != nil {
		return "", err
	}
	if token.Error != "" {
		return "", fmt.Errorf("github token error %s: %s", token.Error, token.ErrorDescription)
	}
	if strings.TrimSpace(token.AccessToken) == "" {
		return "", fmt.Errorf("github token response has no access_token")
	}
	return token.AccessToken, nil
}

func (g *githubOAuthSettings) fetchUser(r *http.Request, accessToken string) (githubUserResponse, error) {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, g.userURL, nil)
	if err != nil {
		return githubUserResponse{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "tranche")
	response, err := g.httpClient.Do(request)
	if err != nil {
		return githubUserResponse{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, githubMaxResponseBytes))
	if err != nil {
		return githubUserResponse{}, err
	}
	if response.StatusCode != http.StatusOK {
		return githubUserResponse{}, fmt.Errorf("github user status %d", response.StatusCode)
	}
	var user githubUserResponse
	if err := json.Unmarshal(body, &user); err != nil {
		return githubUserResponse{}, err
	}
	return user, nil
}

func (g *githubOAuthSettings) issueToken(login, name, avatarURL string) (string, error) {
	now := g.now().UTC()
	header := map[string]string{"alg": "HS256", "typ": "JWT"}
	headerBytes, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	claims := struct {
		Subject   string   `json:"sub"`
		Issuer    string   `json:"iss"`
		Audience  string   `json:"aud"`
		Expires   int64    `json:"exp"`
		NotBefore int64    `json:"nbf"`
		IssuedAt  int64    `json:"iat"`
		Roles     []string `json:"roles"`
		Role      string   `json:"role"`
		Name      string   `json:"name,omitempty"`
		AvatarURL string   `json:"avatar_url,omitempty"`
	}{
		Subject:   login,
		Issuer:    g.issuer,
		Audience:  g.audience,
		Expires:   now.Add(githubSessionTTL).Unix(),
		NotBefore: now.Unix(),
		IssuedAt:  now.Unix(),
		Roles:     []string{string(g.roleFor(login))},
		Role:      string(g.roleFor(login)),
		Name:      strings.TrimSpace(name),
		AvatarURL: strings.TrimSpace(avatarURL),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes)
	mac := hmac.New(sha256.New, g.hmacSecret)
	_, _ = mac.Write([]byte(signingInput))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + signature, nil
}

func (g *githubOAuthSettings) redirectAuthError(w http.ResponseWriter, r *http.Request, message string) {
	frontend, err := url.Parse(g.frontendURL)
	if err != nil {
		http.Error(w, message, http.StatusBadRequest)
		return
	}
	frontend.Fragment = "auth_error=" + message
	http.Redirect(w, r, frontend.String(), http.StatusFound)
}

func registerGitHubOAuthRoutes(mux *runtime.ServeMux, cfg Config) error {
	settings, err := newGitHubOAuthSettings(cfg)
	if err != nil {
		return err
	}
	if settings == nil {
		return nil
	}
	return settings.registerRoutes(mux)
}
