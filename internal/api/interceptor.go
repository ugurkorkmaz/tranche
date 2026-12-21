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
	"/tranche.pool.v1.PoolService/GetQuota":                       true,
	"/tranche.liquidity.v1.LiquidityService/GetLiquidityPosition": true,
	"/tranche.collateral.v1.CollateralService/GetCollateral":      true,
	"/tranche.policy.v1.PolicyService/ListSigningKeys":            true,
	"/tranche.policy.v1.PolicyService/GetPolicy":                  true,
	"/tranche.runtime.v1.RuntimeService/GetVirtualClock":          true,
	"/tranche.runtime.v1.RuntimeService/ListBranches":             true,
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

// UnaryServerInterceptor validates mutation idempotency keys, runs each call in
// a coordinator transaction, and maps domain errors to gRPC statuses.
func UnaryServerInterceptor(db *pgxpool.Pool, timeout time.Duration) grpc.UnaryServerInterceptor {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if strings.HasPrefix(info.FullMethod, "/grpc.health.v1.Health/") {
			return handler(ctx, req)
		}
		if db == nil {
			return nil, MapError(fmt.Errorf("api: database pool is nil"), incomingRequestID(ctx), "")
		}
		requestID := incomingRequestID(ctx)
		idempotencyKey := ""
		if IsMutationMethod(info.FullMethod) {
			idempotencyKey = idempotencyKeyFromRequest(req)
			if idempotencyKey == "" {
				return nil, missingIdempotencyKeyError(requestID)
			}
		}
		ctx = context.WithValue(ctx, requestInfoKey{}, requestInfo{
			requestID:      requestID,
			idempotencyKey: idempotencyKey,
			method:         info.FullMethod,
		})
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		var response any
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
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
