package pool

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

// evaluateBoundMutation builds a server-owned v2 policy context from persisted
// pool/quota rows, persisted liquidity and runtime clock state, and the
// proposed request intent, then evaluates the pool operation binding.
func evaluateBoundMutation(
	ctx context.Context,
	tx *database.Tx,
	engine *policy.Engine,
	actor policy.Actor,
	operation string,
	openPeriod int32,
	parentPool Pool,
	quota Quota,
	mutation *policyv1.EvalMutationContext,
) (policy.EvalResult, error) {
	liquidity, err := loadMutationLiquidity(ctx, tx, parentPool.ID, parentPool.Currency, parentPool.Scale)
	if err != nil {
		return policy.EvalResult{}, err
	}
	clock, err := loadMutationClock(ctx, tx, openPeriod)
	if err != nil {
		return policy.EvalResult{}, err
	}
	evalContext := &policyv1.EvalContext{
		Pool: &policyv1.EvalPoolContext{
			PoolId:           parentPool.ID,
			Currency:         &commonv1.CurrencySpec{Currency: parentPool.Currency, Scale: parentPool.Scale},
			DeliveryStrategy: parentPool.DeliveryStrategy,
		},
		Quota: &policyv1.EvalQuotaContext{
			QuotaId:           quota.ID,
			PoolId:            quota.PoolID,
			ParticipantId:     quota.ParticipantID,
			State:             quota.State,
			TargetAmount:      poolMoney(quota.Currency, quota.Scale, quota.TargetAmount),
			PaidAmount:        poolMoney(quota.Currency, quota.Scale, quota.PaidAmount),
			InstallmentAmount: poolMoney(quota.Currency, quota.Scale, quota.InstallmentAmount),
			InstallmentCount:  quota.InstallmentCount,
			TargetPeriod:      quota.TargetPeriod,
		},
		Liquidity: liquidity,
		Clock:     clock,
		Mutation:  mutation,
		Actor: &policyv1.EvalActorContext{
			Subject:       actor.Subject,
			Roles:         append([]string(nil), actor.Roles...),
			ParticipantId: actor.ParticipantID,
		},
	}
	return policy.EvaluateBoundPolicyInCommand(ctx, tx, engine, policy.BoundPolicyEvalInput{
		PoolID:             parentPool.ID,
		Operation:          operation,
		InputSchemaVersion: policy.ContextSchemaVersionV2,
		Context:            evalContext,
		Actor:              actor,
	})
}

func loadMutationLiquidity(
	ctx context.Context,
	tx *database.Tx,
	poolID, currency string,
	scale int32,
) (*policyv1.EvalLiquidityContext, error) {
	liquidityTx, err := tx.Scoped(database.Liquidity)
	if err != nil {
		return nil, err
	}
	var reserveAmount int64
	var reserveCurrency string
	var reserveScale int32
	err = liquidityTx.QueryRow(ctx, `
		SELECT currency, amount_scale, available_amount::bigint
		FROM reserves
		WHERE pool_id = $1::uuid`, poolID).Scan(&reserveCurrency, &reserveScale, &reserveAmount)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("pool: load policy reserve context: %w", err)
	}
	if err == nil && (reserveCurrency != currency || reserveScale != scale) {
		return nil, fmt.Errorf(
			"%w: reserve unit %s/%d does not match pool %s/%d",
			ErrInvalidInput, reserveCurrency, reserveScale, currency, scale,
		)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		reserveAmount = 0
	}

	var bridgeCapacity int64
	if err := liquidityTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(f.cap_amount - COALESCE(c.committed, 0), 0)), 0)::bigint
		FROM bridge_facilities f
		LEFT JOIN (
			SELECT facility_id, SUM(principal_amount)::bigint AS committed
			FROM bridge_tranches
			WHERE state IN ('AVAILABLE', 'DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')
			GROUP BY facility_id
		) c ON c.facility_id = f.id
		WHERE f.status = 'ACTIVE'
		  AND f.currency = $1
		  AND f.amount_scale = $2`, currency, scale).Scan(&bridgeCapacity); err != nil {
		return nil, fmt.Errorf("pool: load policy bridge capacity: %w", err)
	}
	var bridgeOutstanding int64
	if err := liquidityTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(outstanding_amount), 0)::bigint
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		  AND state IN ('DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')`, poolID).Scan(&bridgeOutstanding); err != nil {
		return nil, fmt.Errorf("pool: load policy bridge outstanding: %w", err)
	}
	return &policyv1.EvalLiquidityContext{
		ReserveAvailable:  poolMoney(currency, scale, reserveAmount),
		BridgeCapacity:    poolMoney(currency, scale, bridgeCapacity),
		BridgeOutstanding: poolMoney(currency, scale, bridgeOutstanding),
	}, nil
}

func loadMutationClock(ctx context.Context, tx *database.Tx, openPeriod int32) (*policyv1.EvalClockContext, error) {
	if openPeriod <= 0 {
		return nil, fmt.Errorf("%w: ledger open period is not available", ErrInvalidInput)
	}
	clock, err := runtimepkg.GetVirtualClock(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("pool: load policy clock context: %w", err)
	}
	return &policyv1.EvalClockContext{
		Now:    timestamppb.New(clock.NowAt.UTC()),
		Period: openPeriod,
	}, nil
}
