package liquidity

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const slipColumns = `
	id::text, allocation_id::text, pool_id::text, quota_id::text,
	from_period, to_period, slipped_amount::bigint, currency, amount_scale,
	reason_code, policy_version, created_at`

// RecordSlip records one immutable delivery slippage event.
func RecordSlip(ctx context.Context, tx *database.Tx, input RecordSlipInput) (SlipEvent, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return SlipEvent{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return SlipEvent{}, err
	}
	allocationID := strings.TrimSpace(input.AllocationID)
	if err := validateUUID("allocation_id", allocationID); err != nil {
		return SlipEvent{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return SlipEvent{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return SlipEvent{}, err
	}
	if input.FromPeriod <= 0 || input.ToPeriod <= input.FromPeriod {
		return SlipEvent{}, fmt.Errorf(
			"%w: from_period must be positive and to_period must be greater", ErrInvalidSlip,
		)
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("slipped_amount", currency, input.Scale, input.SlippedAmount, true); err != nil {
		return SlipEvent{}, fmt.Errorf("%w: %v", ErrInvalidSlip, err)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return SlipEvent{}, fmt.Errorf("%w: policy_version is required", ErrInvalidSlip)
	}
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = ReasonCodeSlippedRescheduled
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeRecordSlip, key, struct {
		AllocationID  string `json:"allocation_id"`
		PoolID        string `json:"pool_id"`
		QuotaID       string `json:"quota_id"`
		FromPeriod    int32  `json:"from_period"`
		ToPeriod      int32  `json:"to_period"`
		Currency      string `json:"currency"`
		Scale         int32  `json:"scale"`
		SlippedAmount int64  `json:"slipped_amount"`
		PolicyVersion string `json:"policy_version"`
		ReasonCode    string `json:"reason_code"`
	}{
		AllocationID:  allocationID,
		PoolID:        poolID,
		QuotaID:       quotaID,
		FromPeriod:    input.FromPeriod,
		ToPeriod:      input.ToPeriod,
		Currency:      currency,
		Scale:         input.Scale,
		SlippedAmount: input.SlippedAmount,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
	})
	if err != nil {
		return SlipEvent{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[SlipEvent](claim)
		if err != nil {
			return SlipEvent{}, err
		}
		result.Replayed = true
		return result, nil
	}

	event, err := insertSlipEvent(ctx, liquidityTx, SlipEvent{
		AllocationID:  allocationID,
		PoolID:        poolID,
		QuotaID:       quotaID,
		FromPeriod:    input.FromPeriod,
		ToPeriod:      input.ToPeriod,
		SlippedAmount: input.SlippedAmount,
		Currency:      currency,
		Scale:         input.Scale,
		ReasonCode:    reasonCode,
		PolicyVersion: policyVersion,
	})
	if err != nil {
		return SlipEvent{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRecordSlip, key, statusCreated, event); err != nil {
		return SlipEvent{}, err
	}
	return event, nil
}

func insertSlipEvent(ctx context.Context, liquidityTx *database.ModuleTx, event SlipEvent) (SlipEvent, error) {
	if event.ReasonCode == "" {
		event.ReasonCode = ReasonCodeSlippedRescheduled
	}
	inserted, err := scanSlipEvent(liquidityTx.QueryRow(ctx, `
		INSERT INTO slip_events (
			allocation_id, pool_id, quota_id, from_period, to_period,
			slipped_amount, currency, amount_scale, reason_code, policy_version
		)
		VALUES (
			$1::uuid, $2::uuid, $3::uuid, $4, $5,
			$6, $7, $8, $9, $10
		)
		RETURNING `+slipColumns,
		event.AllocationID,
		event.PoolID,
		event.QuotaID,
		event.FromPeriod,
		event.ToPeriod,
		event.SlippedAmount,
		event.Currency,
		event.Scale,
		event.ReasonCode,
		event.PolicyVersion,
	))
	if err != nil {
		return SlipEvent{}, fmt.Errorf("liquidity: insert slip event: %w", err)
	}
	return inserted, nil
}

func scanSlipEvent(row pgx.Row) (SlipEvent, error) {
	var event SlipEvent
	err := row.Scan(
		&event.ID,
		&event.AllocationID,
		&event.PoolID,
		&event.QuotaID,
		&event.FromPeriod,
		&event.ToPeriod,
		&event.SlippedAmount,
		&event.Currency,
		&event.Scale,
		&event.ReasonCode,
		&event.PolicyVersion,
		&event.CreatedAt,
	)
	return event, err
}
