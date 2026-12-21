package liquidity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const reserveColumns = `
	id::text, pool_id::text, currency, amount_scale,
	target_amount::bigint, available_amount::bigint,
	policy_version, created_at, updated_at`

// ConfigureReserve sets the target amount for a pool reserve. Reconfiguring an
// existing reserve keeps its available balance and rejects currency changes.
func ConfigureReserve(ctx context.Context, tx *database.Tx, input ConfigureReserveInput) (Reserve, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return Reserve{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Reserve{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Reserve{}, err
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("target_amount", currency, input.Scale, input.TargetAmount, true); err != nil {
		return Reserve{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return Reserve{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeConfigureReserve, key, struct {
		PoolID        string `json:"pool_id"`
		Currency      string `json:"currency"`
		Scale         int32  `json:"scale"`
		TargetAmount  int64  `json:"target_amount"`
		PolicyVersion string `json:"policy_version"`
	}{
		PoolID:        poolID,
		Currency:      currency,
		Scale:         input.Scale,
		TargetAmount:  input.TargetAmount,
		PolicyVersion: policyVersion,
	})
	if err != nil {
		return Reserve{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Reserve](claim)
		if err != nil {
			return Reserve{}, err
		}
		result.Replayed = true
		return result, nil
	}

	reserve, err := scanReserve(liquidityTx.QueryRow(ctx, `
		INSERT INTO reserves (
			pool_id, currency, amount_scale, target_amount, available_amount, policy_version
		)
		VALUES ($1::uuid, $2, $3, $4, 0, $5)
		ON CONFLICT (pool_id) DO UPDATE
		SET target_amount = EXCLUDED.target_amount,
		    policy_version = EXCLUDED.policy_version,
		    updated_at = now()
		WHERE reserves.currency = EXCLUDED.currency
		  AND reserves.amount_scale = EXCLUDED.amount_scale
		RETURNING `+reserveColumns,
		poolID, currency, input.Scale, input.TargetAmount, policyVersion,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Reserve{}, fmt.Errorf(
				"%w: reserve currency or scale cannot change for pooled reserve %s", ErrInvalidInput, poolID,
			)
		}
		return Reserve{}, fmt.Errorf("liquidity: configure reserve: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeConfigureReserve, key, statusOK, reserve); err != nil {
		return Reserve{}, err
	}
	return reserve, nil
}

// GetReserve loads the configured reserve for one pool.
func GetReserve(ctx context.Context, tx *database.Tx, poolID string) (Reserve, error) {
	liquidityTx, err := liquidityReadScope(tx)
	if err != nil {
		return Reserve{}, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Reserve{}, err
	}
	reserve, err := scanReserve(liquidityTx.QueryRow(ctx, `
		SELECT `+reserveColumns+`
		FROM reserves
		WHERE pool_id = $1::uuid`, poolID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Reserve{}, fmt.Errorf("%w: %s", ErrReserveNotFound, poolID)
		}
		return Reserve{}, fmt.Errorf("liquidity: load reserve: %w", err)
	}
	return reserve, nil
}

// GetLiquidityPosition loads a pool reserve (when present) and its bridge tranches.
func GetLiquidityPosition(ctx context.Context, tx *database.Tx, poolID string) (LiquidityPosition, error) {
	liquidityTx, err := liquidityReadScope(tx)
	if err != nil {
		return LiquidityPosition{}, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return LiquidityPosition{}, err
	}
	position := LiquidityPosition{BridgeTranches: make([]BridgeTranche, 0)}

	reserve, err := scanReserve(liquidityTx.QueryRow(ctx, `
		SELECT `+reserveColumns+`
		FROM reserves
		WHERE pool_id = $1::uuid`, poolID))
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return LiquidityPosition{}, fmt.Errorf("liquidity: load reserve: %w", err)
		}
	} else {
		position.Reserve = &reserve
	}

	rows, err := liquidityTx.Query(ctx, `
		SELECT `+trancheColumns+`
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		ORDER BY created_at, id`, poolID)
	if err != nil {
		return LiquidityPosition{}, fmt.Errorf("liquidity: list bridge tranches: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		tranche, err := scanBridgeTranche(rows)
		if err != nil {
			return LiquidityPosition{}, fmt.Errorf("liquidity: scan bridge tranche: %w", err)
		}
		position.BridgeTranches = append(position.BridgeTranches, tranche)
	}
	if err := rows.Err(); err != nil {
		return LiquidityPosition{}, fmt.Errorf("liquidity: iterate bridge tranches: %w", err)
	}
	return position, nil
}

func liquidityReadScope(tx *database.Tx) (*database.ModuleTx, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	liquidityTx, err := tx.Scoped(database.Liquidity)
	if err != nil {
		return nil, err
	}
	return liquidityTx, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanReserve(row rowScanner) (Reserve, error) {
	var reserve Reserve
	err := row.Scan(
		&reserve.ID,
		&reserve.PoolID,
		&reserve.Currency,
		&reserve.Scale,
		&reserve.TargetAmount,
		&reserve.AvailableAmount,
		&reserve.PolicyVersion,
		&reserve.CreatedAt,
		&reserve.UpdatedAt,
	)
	return reserve, err
}

func scanBridgeTranche(row rowScanner) (BridgeTranche, error) {
	var (
		tranche  BridgeTranche
		openedAt sql.NullTime
		repaidAt sql.NullTime
	)
	err := row.Scan(
		&tranche.ID,
		&tranche.FacilityID,
		&tranche.PoolID,
		&tranche.PrincipalAmount,
		&tranche.OutstandingAmount,
		&tranche.FeeAmount,
		&tranche.FeePaid,
		&tranche.Currency,
		&tranche.Scale,
		&tranche.State,
		&tranche.DueOn,
		&tranche.PolicyVersion,
		&tranche.ReasonCode,
		&openedAt,
		&repaidAt,
		&tranche.CreatedAt,
		&tranche.UpdatedAt,
	)
	if err != nil {
		return BridgeTranche{}, err
	}
	if openedAt.Valid {
		opened := openedAt.Time
		tranche.OpenedAt = &opened
	}
	if repaidAt.Valid {
		repaid := repaidAt.Time
		tranche.RepaidAt = &repaid
	}
	return tranche, nil
}
