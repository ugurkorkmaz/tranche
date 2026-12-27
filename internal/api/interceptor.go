package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

type txContextKey struct{}

type requestInfoKey struct{}

type requestInfo struct {
	requestID      string
	idempotencyKey string
	method         string
}

var readOnlyMethods = map[string]bool{
	"/tranche.ledger.v1.LedgerService/GetTransaction":             true,
	"/tranche.ledger.v1.LedgerService/ListAccounts":               true,
	"/tranche.pool.v1.PoolService/GetPool":                        true,
	"/tranche.pool.v1.PoolService/ListPools":                      true,
	"/tranche.pool.v1.PoolService/GetQuota":                       true,
	"/tranche.pool.v1.PoolService/ListQuotas":                     true,
	"/tranche.pool.v1.PoolService/ListSchedules":                  true,
	"/tranche.pool.v1.PoolService/GetDraw":                        true,
	"/tranche.pool.v1.PoolService/GetAllocation":                  true,
	"/tranche.pool.v1.PoolService/ListAllocations":                true,
	"/tranche.pool.v1.PoolService/GetExit":                        true,
	"/tranche.pool.v1.PoolService/GetTransfer":                    true,
	"/tranche.pool.v1.PoolService/GetCampaign":                    true,
	"/tranche.pool.v1.PoolService/ListCampaigns":                  true,
	"/tranche.liquidity.v1.LiquidityService/GetLiquidityPosition": true,
	"/tranche.liquidity.v1.LiquidityService/ListBridgeFacilities": true,
	"/tranche.collateral.v1.CollateralService/GetCollateral":      true,
	"/tranche.collateral.v1.CollateralService/ListCollaterals":    true,
	"/tranche.collateral.v1.CollateralService/ListLiens":          true,
	"/tranche.collateral.v1.CollateralService/GetDefault":         true,
	"/tranche.collateral.v1.CollateralService/ListDefaults":       true,
	"/tranche.policy.v1.PolicyService/ListSigningKeys":            true,
	"/tranche.policy.v1.PolicyService/GetPolicy":                  true,
	"/tranche.policy.v1.PolicyService/GetPolicyBinding":           true,
	"/tranche.policy.v1.PolicyService/ListPolicyBindings":         true,
	"/tranche.pool.v1.PoolService/GetParticipationFeeSummary":     true,
	"/tranche.policy.v1.PolicyService/ListEvalTraces":             true,
	"/tranche.runtime.v1.RuntimeService/GetVirtualClock":          true,
	"/tranche.runtime.v1.RuntimeService/ListBranches":             true,
	"/tranche.runtime.v1.RuntimeService/GetSimRun":                true,
	"/tranche.runtime.v1.RuntimeService/GetOutboxEvent":           true,
	"/tranche.runtime.v1.RuntimeService/ListAuditLogs":            true,
}

// IsMutationMethod reports whether a full gRPC method name is a mutation and
// therefore requires an idempotency_key.
func IsMutationMethod(fullMethod string) bool {
	if strings.HasPrefix(fullMethod, "/grpc.health.v1.Health/") {
		return false
	}
	return !readOnlyMethods[fullMethod]
}

// WithTx stores the coordinator transaction in the request context.
func WithTx(ctx context.Context, tx *database.Tx) context.Context {
	return context.WithValue(ctx, txContextKey{}, tx)
}

// TxFromContext returns the coordinator transaction stored by the interceptor.
func TxFromContext(ctx context.Context) (*database.Tx, bool) {
	tx, ok := ctx.Value(txContextKey{}).(*database.Tx)
	return tx, ok && tx != nil
}

// RequestIDFromContext returns the request id extracted from incoming metadata.
func RequestIDFromContext(ctx context.Context) string {
	info, _ := ctx.Value(requestInfoKey{}).(requestInfo)
	return info.requestID
}

// IdempotencyKeyFromContext returns the mutation idempotency key.
func IdempotencyKeyFromContext(ctx context.Context) string {
	info, _ := ctx.Value(requestInfoKey{}).(requestInfo)
	return info.idempotencyKey
}

func incomingRequestID(ctx context.Context) string {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get("x-request-id"); len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
	}
	return ""
}

func idempotencyKeyFromRequest(req any) string {
	message, ok := req.(proto.Message)
	if !ok || message == nil {
		return ""
	}
	reflected := message.ProtoReflect()
	field := reflected.Descriptor().Fields().ByName("idempotency_key")
	if field == nil {
		return ""
	}
	return strings.TrimSpace(reflected.Get(field).String())
}

// InterceptorConfig configures the API unary interceptor chain.
type InterceptorConfig struct {
	DB       *pgxpool.Pool
	Timeout  time.Duration
	Auth     Authenticator
	DemoMode bool
}

// UnaryServerInterceptor is the compatibility wrapper with auth disabled.
func UnaryServerInterceptor(db *pgxpool.Pool, timeout time.Duration) grpc.UnaryServerInterceptor {
	return NewUnaryInterceptor(InterceptorConfig{DB: db, Timeout: timeout, DemoMode: true})
}

// NewUnaryInterceptor authenticates (when enabled), authorizes roles and demo
// mode, validates mutation idempotency keys, runs each call in a coordinator
// transaction, and maps domain errors to gRPC statuses.
func NewUnaryInterceptor(cfg InterceptorConfig) grpc.UnaryServerInterceptor {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if strings.HasPrefix(info.FullMethod, "/grpc.health.v1.Health/") {
			return handler(ctx, req)
		}
		requestID := incomingRequestID(ctx)
		if cfg.DB == nil {
			return nil, MapError(fmt.Errorf("api: database pool is nil"), requestID, "")
		}
		rawIdempotencyKey := idempotencyKeyFromRequest(req)
		if IsDemoMethod(info.FullMethod) && !cfg.DemoMode {
			return nil, MapError(ErrDemoDisabled, requestID, rawIdempotencyKey)
		}
		if cfg.Auth != nil {
			token, err := bearerTokenFromContext(ctx)
			if err != nil {
				return nil, MapError(err, requestID, "")
			}
			identity, err := cfg.Auth.Authenticate(ctx, token)
			if err != nil {
				return nil, MapError(err, requestID, "")
			}
			ctx = WithIdentity(ctx, identity)
			if err := AuthorizeMethod(identity, info.FullMethod, cfg.DemoMode); err != nil {
				return nil, MapError(err, requestID, rawIdempotencyKey)
			}
		}
		idempotencyKey := ""
		if IsMutationMethod(info.FullMethod) {
			if rawIdempotencyKey == "" {
				return nil, missingIdempotencyKeyError(requestID)
			}
			idempotencyKey = rawIdempotencyKey
		}
		ctx = context.WithValue(ctx, requestInfoKey{}, requestInfo{
			requestID:      requestID,
			idempotencyKey: idempotencyKey,
			method:         info.FullMethod,
		})
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		var response any
		err := database.WithTx(ctx, cfg.DB, func(tx *database.Tx) error {
			txCtx := WithTx(ctx, tx)
			var handlerErr error
			response, handlerErr = handler(txCtx, req)
			return handlerErr
		})
		if err != nil {
			return nil, MapError(err, requestID, idempotencyKey)
		}
		return response, nil
	}
}
