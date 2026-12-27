package api

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/metadata"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

const (
	// AuthModeDisabled explicitly disables auth for local development.
	AuthModeDisabled = "disabled"
	// AuthModeJWT enables JWT bearer authentication.
	AuthModeJWT = "jwt"
)

var (
	// ErrUnauthenticated means the bearer token is missing or invalid.
	ErrUnauthenticated = errors.New("api: unauthenticated")
	// ErrPermissionDenied means the caller role cannot perform the method.
	ErrPermissionDenied = errors.New("api: permission denied")
	// ErrDemoDisabled means a demo-only method was called with demo mode off.
	ErrDemoDisabled = errors.New("api: demo mode is disabled")
)

// Role is one API authorization role.
type Role string

const (
	// RoleMember is the participant role.
	RoleMember Role = "member"
	// RoleOperator is the operations role.
	RoleOperator Role = "operator"
	// RoleAdmin is the administration role.
	RoleAdmin Role = "admin"
)

// Identity is the authenticated caller.
type Identity struct {
	Subject       string `json:"subject"`
	ParticipantID string `json:"participant_id,omitempty"`
	Roles         []Role `json:"roles"`
}

func roleRank(role Role) int {
	switch role {
	case RoleMember:
		return 1
	case RoleOperator:
		return 2
	case RoleAdmin:
		return 3
	default:
		return 0
	}
}

// HighestRole returns the strongest role held by the identity.
func (i Identity) HighestRole() Role {
	best := Role("")
	bestRank := 0
	for _, role := range i.Roles {
		if rank := roleRank(role); rank > bestRank {
			bestRank = rank
			best = role
		}
	}
	return best
}

// Allows reports whether the identity meets the required role level.
func (i Identity) Allows(required Role) bool {
	requiredRank := roleRank(required)
	if requiredRank == 0 {
		return false
	}
	return roleRank(i.HighestRole()) >= requiredRank
}

// Authenticator validates a bearer token and returns the caller identity.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (Identity, error)
}

type identityContextKey struct{}

// WithIdentity stores the authenticated identity in the request context.
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, identity)
}

// IdentityFromContext returns the authenticated caller identity.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityContextKey{}).(Identity)
	return identity, ok
}

// NewAuthenticator builds the configured authenticator. A nil authenticator
// with nil error means auth is explicitly disabled.
func NewAuthenticator(cfg Config) (Authenticator, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.AuthMode))
	if mode == "" || mode == AuthModeDisabled {
		return nil, nil
	}
	if mode != AuthModeJWT {
		return nil, fmt.Errorf("api: unsupported auth mode %q", cfg.AuthMode)
	}
	if strings.TrimSpace(cfg.JWTIssuer) == "" || strings.TrimSpace(cfg.JWTAudience) == "" {
		return nil, fmt.Errorf("api: jwt issuer and audience are required")
	}
	hasSecret := cfg.JWTHMACSecret != ""
	hasPublicKey := cfg.JWTRSAPublicKey != ""
	if hasSecret == hasPublicKey {
		return nil, fmt.Errorf("api: set exactly one jwt HMAC secret or RSA public key")
	}
	authenticator := &jwtAuthenticator{
		issuer:   strings.TrimSpace(cfg.JWTIssuer),
		audience: strings.TrimSpace(cfg.JWTAudience),
		now:      time.Now,
	}
	if hasSecret {
		if len(cfg.JWTHMACSecret) < 16 {
			return nil, fmt.Errorf("api: jwt HMAC secret must be at least 16 bytes")
		}
		authenticator.algorithm = "HS256"
		authenticator.secret = []byte(cfg.JWTHMACSecret)
		return authenticator, nil
	}
	publicKey, err := parseRSAPublicKey(cfg.JWTRSAPublicKey)
	if err != nil {
		return nil, err
	}
	authenticator.algorithm = "RS256"
	authenticator.publicKey = publicKey
	return authenticator, nil
}

func parseRSAPublicKey(value string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.ReplaceAll(strings.TrimSpace(value), `\n`, "\n")))
	if block == nil {
		return nil, fmt.Errorf("api: jwt public key PEM is invalid")
	}
	if parsed, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if publicKey, ok := parsed.(*rsa.PublicKey); ok {
			return publicKey, nil
		}
		return nil, fmt.Errorf("api: jwt public key is not RSA")
	}
	if publicKey, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return publicKey, nil
	}
	return nil, fmt.Errorf("api: jwt public key is invalid")
}

type jwtAuthenticator struct {
	issuer    string
	audience  string
	algorithm string
	secret    []byte
	publicKey *rsa.PublicKey
	now       func() time.Time
}

type jwtHeader struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
	KeyID     string `json:"kid"`
}

type jwtClaims struct {
	Subject       string          `json:"sub"`
	ParticipantID string          `json:"participant_id"`
	Issuer        string          `json:"iss"`
	Audience      json.RawMessage `json:"aud"`
	Expires       *float64        `json:"exp"`
	NotBefore     *float64        `json:"nbf"`
	IssuedAt      *float64        `json:"iat"`
	Roles         []string        `json:"roles"`
	Role          string          `json:"role"`
}

// Authenticate verifies a compact JWT bearer token.
func (a *jwtAuthenticator) Authenticate(_ context.Context, token string) (Identity, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Identity{}, fmt.Errorf("%w: bearer token is required", ErrUnauthenticated)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Identity{}, fmt.Errorf("%w: malformed token", ErrUnauthenticated)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Identity{}, fmt.Errorf("%w: malformed token header", ErrUnauthenticated)
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return Identity{}, fmt.Errorf("%w: malformed token header", ErrUnauthenticated)
	}
	if header.Algorithm != a.algorithm {
		return Identity{}, fmt.Errorf("%w: unsupported token algorithm", ErrUnauthenticated)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, fmt.Errorf("%w: malformed token signature", ErrUnauthenticated)
	}
	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))
	switch a.algorithm {
	case "HS256":
		mac := hmac.New(sha256.New, a.secret)
		_, _ = mac.Write([]byte(signingInput))
		if !hmac.Equal(mac.Sum(nil), signature) {
			return Identity{}, fmt.Errorf("%w: invalid token signature", ErrUnauthenticated)
		}
	case "RS256":
		if err := rsa.VerifyPKCS1v15(a.publicKey, crypto.SHA256, digest[:], signature); err != nil {
			return Identity{}, fmt.Errorf("%w: invalid token signature", ErrUnauthenticated)
		}
	default:
		return Identity{}, fmt.Errorf("%w: unsupported token algorithm", ErrUnauthenticated)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Identity{}, fmt.Errorf("%w: malformed token payload", ErrUnauthenticated)
	}
	var claims jwtClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Identity{}, fmt.Errorf("%w: malformed token payload", ErrUnauthenticated)
	}
	now := a.now().Unix()
	if claims.Expires == nil {
		return Identity{}, fmt.Errorf("%w: token exp is required", ErrUnauthenticated)
	}
	if now >= int64(*claims.Expires) {
		return Identity{}, fmt.Errorf("%w: token is expired", ErrUnauthenticated)
	}
	if claims.NotBefore != nil && now < int64(*claims.NotBefore) {
		return Identity{}, fmt.Errorf("%w: token is not valid yet", ErrUnauthenticated)
	}
	if claims.Issuer != a.issuer {
		return Identity{}, fmt.Errorf("%w: token issuer mismatch", ErrUnauthenticated)
	}
	audiences, err := parseAudience(claims.Audience)
	if err != nil || !containsString(audiences, a.audience) {
		return Identity{}, fmt.Errorf("%w: token audience mismatch", ErrUnauthenticated)
	}
	subject := strings.TrimSpace(claims.Subject)
	if subject == "" {
		return Identity{}, fmt.Errorf("%w: token sub is required", ErrUnauthenticated)
	}
	participantID := strings.TrimSpace(claims.ParticipantID)
	if participantID != "" && !isValidUUID(participantID) {
		return Identity{}, fmt.Errorf("%w: token participant_id must be a UUID", ErrUnauthenticated)
	}

	seen := make(map[Role]bool)
	roles := make([]Role, 0)
	addRole := func(raw string) {
		role := Role(strings.ToLower(strings.TrimSpace(raw)))
		if roleRank(role) == 0 || seen[role] {
			return
		}
		seen[role] = true
		roles = append(roles, role)
	}
	for _, raw := range claims.Roles {
		addRole(raw)
	}
	if claims.Role != "" {
		addRole(claims.Role)
	}
	identity := Identity{Subject: subject, ParticipantID: participantID, Roles: roles}
	if identity.Allows(RoleMember) && !identity.Allows(RoleOperator) && participantID == "" {
		return Identity{}, fmt.Errorf("%w: token participant_id is required", ErrUnauthenticated)
	}
	return identity, nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isValidUUID(value string) bool {
	return uuidPattern.MatchString(value)
}

// quotaAccessParticipant returns the participant id that quota-scoped operations
// must be restricted to. Enforcement applies to member-only identities; auth-disabled
// requests and operator/admin identities may access any participant's quota.
func quotaAccessParticipant(ctx context.Context) (participantID string, enforced bool, err error) {
	identity, ok := IdentityFromContext(ctx)
	if !ok || identity.Allows(RoleOperator) {
		return "", false, nil
	}
	participantID = strings.TrimSpace(identity.ParticipantID)
	if participantID == "" {
		return "", true, fmt.Errorf("%w: participant_id claim is required", ErrPermissionDenied)
	}
	return participantID, true, nil
}

func requireParticipantAccess(ctx context.Context, ownerParticipantID string) error {
	participantID, enforced, err := quotaAccessParticipant(ctx)
	if err != nil || !enforced {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(ownerParticipantID), participantID) {
		return fmt.Errorf("%w: quota belongs to another participant", ErrPermissionDenied)
	}
	return nil
}

func loadQuotaOwner(ctx context.Context, tx *database.Tx, quotaID string, forUpdate bool) (string, error) {
	quotaID = strings.TrimSpace(quotaID)
	if !isValidUUID(quotaID) {
		return "", fmt.Errorf("%w: quota_id must be a UUID", ErrInvalidInput)
	}
	if tx == nil {
		return "", fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return "", err
	}
	query := `SELECT participant_id::text FROM quotas WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var owner string
	if err := poolTx.QueryRow(ctx, query, quotaID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("%w: %s", pool.ErrQuotaNotFound, quotaID)
		}
		return "", fmt.Errorf("api: load quota owner: %w", err)
	}
	return owner, nil
}

// requireQuotaAccess enforces quota ownership for member tokens on both read
// and mutation paths when auth is enabled.
func requireQuotaAccess(ctx context.Context, tx *database.Tx, quotaID string) error {
	participantID, enforced, err := quotaAccessParticipant(ctx)
	if err != nil || !enforced {
		return err
	}
	owner, err := loadQuotaOwner(ctx, tx, quotaID, false)
	if err != nil {
		return err
	}
	if !strings.EqualFold(owner, participantID) {
		return fmt.Errorf("%w: quota belongs to another participant", ErrPermissionDenied)
	}
	return nil
}

func ownedQuotaSet(ctx context.Context, tx *database.Tx, participantID string) (map[string]bool, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return nil, err
	}
	rows, err := poolTx.Query(ctx, `
		SELECT id::text FROM quotas WHERE participant_id = $1::uuid`, participantID)
	if err != nil {
		return nil, fmt.Errorf("api: list owned quotas: %w", err)
	}
	defer rows.Close()
	owned := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("api: scan owned quota: %w", err)
		}
		owned[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("api: iterate owned quotas: %w", err)
	}
	return owned, nil
}

// allowedQuotaSet returns the member's quota ownership filter when enforcement
// applies. The boolean is false for operator/admin and auth-disabled callers.
func allowedQuotaSet(ctx context.Context, tx *database.Tx) (map[string]bool, bool, error) {
	participantID, enforced, err := quotaAccessParticipant(ctx)
	if err != nil || !enforced {
		return nil, false, err
	}
	owned, err := ownedQuotaSet(ctx, tx, participantID)
	if err != nil {
		return nil, true, err
	}
	return owned, true, nil
}

func parseAudience(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("audience missing")
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, err
	}
	return many, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func bearerTokenFromContext(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", fmt.Errorf("%w: missing authorization metadata", ErrUnauthenticated)
	}
	values := md.Get("authorization")
	if len(values) == 0 {
		return "", fmt.Errorf("%w: missing authorization metadata", ErrUnauthenticated)
	}
	value := strings.TrimSpace(values[0])
	if len(value) < len("bearer ") || !strings.EqualFold(value[:len("bearer ")], "bearer ") {
		return "", fmt.Errorf("%w: authorization must use Bearer scheme", ErrUnauthenticated)
	}
	token := strings.TrimSpace(value[len("bearer "):])
	if token == "" {
		return "", fmt.Errorf("%w: bearer token is required", ErrUnauthenticated)
	}
	return token, nil
}

var methodPermissions = map[string]Role{
	"/tranche.ledger.v1.LedgerService/PostTransaction":        RoleOperator,
	"/tranche.ledger.v1.LedgerService/GetTransaction":         RoleOperator,
	"/tranche.ledger.v1.LedgerService/ListAccounts":           RoleOperator,
	"/tranche.ledger.v1.LedgerService/ReverseTransaction":     RoleOperator,
	"/tranche.ledger.v1.LedgerService/InitializePoolBaseline": RoleAdmin,

	"/tranche.pool.v1.PoolService/CreatePool":            RoleOperator,
	"/tranche.pool.v1.PoolService/GetPool":               RoleMember,
	"/tranche.pool.v1.PoolService/ListPools":             RoleMember,
	"/tranche.pool.v1.PoolService/CreateQuota":           RoleOperator,
	"/tranche.pool.v1.PoolService/GetQuota":              RoleMember,
	"/tranche.pool.v1.PoolService/ListQuotas":            RoleMember,
	"/tranche.pool.v1.PoolService/RunDraw":               RoleOperator,
	"/tranche.pool.v1.PoolService/CreateAllocation":      RoleOperator,
	"/tranche.pool.v1.PoolService/ReviseQuota":           RoleOperator,
	"/tranche.pool.v1.PoolService/RequestExit":           RoleMember,
	"/tranche.pool.v1.PoolService/SettleExitInstallment": RoleOperator,
	"/tranche.pool.v1.PoolService/RecordQuotaPayment":    RoleOperator,
	"/tranche.pool.v1.PoolService/TransferQuota":         RoleMember,

	"/tranche.pool.v1.PoolService/ActivatePool":               RoleOperator,
	"/tranche.pool.v1.PoolService/ClosePool":                  RoleOperator,
	"/tranche.pool.v1.PoolService/TransitionQuotaState":       RoleOperator,
	"/tranche.pool.v1.PoolService/ListSchedules":              RoleMember,
	"/tranche.pool.v1.PoolService/GetDraw":                    RoleMember,
	"/tranche.pool.v1.PoolService/GetAllocation":              RoleMember,
	"/tranche.pool.v1.PoolService/ListAllocations":            RoleMember,
	"/tranche.pool.v1.PoolService/GetExit":                    RoleMember,
	"/tranche.pool.v1.PoolService/GetTransfer":                RoleMember,
	"/tranche.pool.v1.PoolService/CreateCampaign":             RoleOperator,
	"/tranche.pool.v1.PoolService/GetCampaign":                RoleMember,
	"/tranche.pool.v1.PoolService/ListCampaigns":              RoleMember,
	"/tranche.pool.v1.PoolService/UpdateCampaign":             RoleOperator,
	"/tranche.pool.v1.PoolService/ActivateCampaign":           RoleOperator,
	"/tranche.pool.v1.PoolService/ArchiveCampaign":            RoleOperator,
	"/tranche.pool.v1.PoolService/GetParticipationFeeSummary": RoleOperator,

	"/tranche.liquidity.v1.LiquidityService/GetLiquidityPosition": RoleMember,
	"/tranche.liquidity.v1.LiquidityService/ListBridgeFacilities": RoleMember,
	"/tranche.liquidity.v1.LiquidityService/ConfigureReserve":     RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/CreateBridgeFacility": RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/OpenBridgeTranche":    RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/RepayBridgeTranche":   RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/RecordSlip":           RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/DrawBridgeTranche":    RoleOperator,
	"/tranche.liquidity.v1.LiquidityService/ClosePeriod":          RoleOperator,

	"/tranche.collateral.v1.CollateralService/CreateCollateral":    RoleOperator,
	"/tranche.collateral.v1.CollateralService/GetCollateral":       RoleMember,
	"/tranche.collateral.v1.CollateralService/ListCollaterals":     RoleMember,
	"/tranche.collateral.v1.CollateralService/RecordValuation":     RoleOperator,
	"/tranche.collateral.v1.CollateralService/OpenDefault":         RoleOperator,
	"/tranche.collateral.v1.CollateralService/RecordDefaultAction": RoleOperator,
	"/tranche.collateral.v1.CollateralService/CreateLien":          RoleOperator,
	"/tranche.collateral.v1.CollateralService/ListLiens":           RoleMember,
	"/tranche.collateral.v1.CollateralService/ReleaseLien":         RoleOperator,
	"/tranche.collateral.v1.CollateralService/ReleaseCollateral":   RoleOperator,
	"/tranche.collateral.v1.CollateralService/GetDefault":          RoleMember,
	"/tranche.collateral.v1.CollateralService/ListDefaults":        RoleMember,

	"/tranche.policy.v1.PolicyService/RegisterSigningKey":    RoleAdmin,
	"/tranche.policy.v1.PolicyService/ListSigningKeys":       RoleOperator,
	"/tranche.policy.v1.PolicyService/CreatePolicy":          RoleAdmin,
	"/tranche.policy.v1.PolicyService/GetPolicy":             RoleOperator,
	"/tranche.policy.v1.PolicyService/CreatePolicyVersion":   RoleAdmin,
	"/tranche.policy.v1.PolicyService/ActivatePolicyVersion": RoleAdmin,
	"/tranche.policy.v1.PolicyService/Eval":                  RoleOperator,
	"/tranche.policy.v1.PolicyService/ListEvalTraces":        RoleOperator,
	"/tranche.policy.v1.PolicyService/SetPolicyBinding":      RoleAdmin,
	"/tranche.policy.v1.PolicyService/GetPolicyBinding":      RoleOperator,
	"/tranche.policy.v1.PolicyService/ListPolicyBindings":    RoleOperator,

	"/tranche.runtime.v1.RuntimeService/GetVirtualClock":     RoleMember,
	"/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock": RoleOperator,
	"/tranche.runtime.v1.RuntimeService/CreateBranch":        RoleOperator,
	"/tranche.runtime.v1.RuntimeService/ListBranches":        RoleMember,
	"/tranche.runtime.v1.RuntimeService/CreateSimRun":        RoleOperator,
	"/tranche.runtime.v1.RuntimeService/StartSimRun":         RoleOperator,
	"/tranche.runtime.v1.RuntimeService/FinishSimRun":        RoleOperator,
	"/tranche.runtime.v1.RuntimeService/GetSimRun":           RoleMember,
	"/tranche.runtime.v1.RuntimeService/GetOutboxEvent":      RoleOperator,
	"/tranche.runtime.v1.RuntimeService/ListAuditLogs":       RoleOperator,
	"/tranche.runtime.v1.RuntimeService/ReplayOutboxEvent":   RoleOperator,
	"/tranche.runtime.v1.RuntimeService/RunCampaignStudio":   RoleOperator,
}

var demoMethods = map[string]bool{
	"/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock": true,
	"/tranche.runtime.v1.RuntimeService/CreateSimRun":        true,
	"/tranche.runtime.v1.RuntimeService/StartSimRun":         true,
	"/tranche.runtime.v1.RuntimeService/FinishSimRun":        true,
	"/tranche.runtime.v1.RuntimeService/GetSimRun":           true,
	"/tranche.runtime.v1.RuntimeService/RunCampaignStudio":   true,
}

// RequiredRoleForMethod returns the minimum role for a proto method.
func RequiredRoleForMethod(fullMethod string) (Role, bool) {
	role, ok := methodPermissions[fullMethod]
	return role, ok
}

// IsDemoMethod reports whether a method is disabled outside demo mode.
func IsDemoMethod(fullMethod string) bool {
	return demoMethods[fullMethod]
}

// AuthorizeMethod enforces demo gating and the role hierarchy for a method.
func AuthorizeMethod(identity Identity, fullMethod string, demoMode bool) error {
	if IsDemoMethod(fullMethod) && !demoMode {
		return ErrDemoDisabled
	}
	required, ok := methodPermissions[fullMethod]
	if !ok {
		return fmt.Errorf("%w: unknown method %s", ErrPermissionDenied, fullMethod)
	}
	if !identity.Allows(required) {
		return fmt.Errorf("%w: role %s required for %s", ErrPermissionDenied, required, fullMethod)
	}
	return nil
}
