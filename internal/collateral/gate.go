package collateral

import (
	"context"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

// Gate implements pool.CollateralGate using the collateral schema.
type Gate struct{}

var _ pool.CollateralGate = Gate{}

// NewGate returns the collateral gate implementation.
func NewGate() Gate {
	return Gate{}
}

// VerifyTransferCollateral requires pledged active lien coverage for delivered
// quota transfers and moves pledged collateral ownership to the receiver.
func (Gate) VerifyTransferCollateral(ctx context.Context, tx *database.Tx, input pool.CollateralCheckInput) error {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return err
	}
	open, err := hasUnresolvedDefault(ctx, collateralTx, input.Quota.ID)
	if err != nil {
		return err
	}
	if open {
		return fmt.Errorf("%w: quota %s has an unresolved default", ErrDefaultInProgress, input.Quota.ID)
	}
	if input.Quota.State == pool.QuotaStateDelivered {
		if err := requireLienCoverage(ctx, collateralTx, input.Pool.ID, input.Quota, input.Quota.TargetAmount); err != nil {
			return err
		}
	}
	if _, err := collateralTx.Exec(ctx, `
		UPDATE collaterals
		SET participant_id = $2::uuid, updated_at = now()
		WHERE quota_id = $1::uuid
		  AND state = 'PLEDGED'
		  AND participant_id <> $2::uuid`,
		input.Quota.ID, input.ToParticipantID); err != nil {
		return fmt.Errorf("collateral: move pledged collateral to transferee: %w", err)
	}
	return nil
}

// VerifyDeliveryCollateral requires pledged active lien coverage for the
// accelerated delivery amount.
func (Gate) VerifyDeliveryCollateral(ctx context.Context, tx *database.Tx, input pool.DeliveryCollateralCheckInput) error {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return err
	}
	if input.Amount <= 0 {
		return fmt.Errorf("%w: delivery amount must be positive", ErrInvalidInput)
	}
	open, err := hasUnresolvedDefault(ctx, collateralTx, input.Quota.ID)
	if err != nil {
		return err
	}
	if open {
		return fmt.Errorf("%w: quota %s has an unresolved default", ErrDefaultInProgress, input.Quota.ID)
	}
	return requireLienCoverage(ctx, collateralTx, input.Pool.ID, input.Quota, input.Amount)
}

// VerifyExitCollateral blocks early exit while default, active liens, or
// unreleased collateral remain.
func (Gate) VerifyExitCollateral(ctx context.Context, tx *database.Tx, input pool.ExitCollateralCheckInput) error {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return err
	}
	open, err := hasUnresolvedDefault(ctx, collateralTx, input.Quota.ID)
	if err != nil {
		return err
	}
	if open {
		return fmt.Errorf("%w: quota %s has an unresolved default", ErrCollateralBlocked, input.Quota.ID)
	}
	var activeLiens int
	if err := collateralTx.QueryRow(ctx, `
		SELECT count(*)
		FROM liens l
		JOIN collaterals c ON c.id = l.collateral_id
		WHERE c.quota_id = $1::uuid
		  AND l.status = 'ACTIVE'`, input.Quota.ID).Scan(&activeLiens); err != nil {
		return fmt.Errorf("collateral: count quota active liens: %w", err)
	}
	if activeLiens > 0 {
		return fmt.Errorf("%w: quota %s has %d active liens", ErrCollateralBlocked, input.Quota.ID, activeLiens)
	}
	var openCollaterals int
	if err := collateralTx.QueryRow(ctx, `
		SELECT count(*)
		FROM collaterals
		WHERE quota_id = $1::uuid
		  AND state NOT IN ('RELEASED', 'LIQUIDATED')`, input.Quota.ID).Scan(&openCollaterals); err != nil {
		return fmt.Errorf("collateral: count quota open collaterals: %w", err)
	}
	if openCollaterals > 0 {
		return fmt.Errorf(
			"%w: quota %s has %d unclosed collaterals",
			ErrCollateralBlocked, input.Quota.ID, openCollaterals,
		)
	}
	return nil
}

func hasUnresolvedDefault(ctx context.Context, collateralTx *database.ModuleTx, quotaID string) (bool, error) {
	var open bool
	if err := collateralTx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM defaults
			WHERE quota_id = $1::uuid AND state <> 'RESOLVED'
		)`, quotaID).Scan(&open); err != nil {
		return false, fmt.Errorf("collateral: check unresolved defaults: %w", err)
	}
	return open, nil
}

func requireLienCoverage(
	ctx context.Context,
	collateralTx *database.ModuleTx,
	poolID string,
	quota pool.Quota,
	required int64,
) error {
	var coverage int64
	if err := collateralTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(l.amount), 0)::bigint
		FROM collaterals c
		JOIN liens l ON l.collateral_id = c.id
		WHERE c.quota_id = $1::uuid
		  AND c.state = 'PLEDGED'
		  AND c.currency = $2
		  AND c.amount_scale = $3
		  AND l.status = 'ACTIVE'
		  AND l.pool_id = $4::uuid`,
		quota.ID, quota.Currency, quota.Scale, poolID).Scan(&coverage); err != nil {
		return fmt.Errorf("collateral: sum quota active lien coverage: %w", err)
	}
	if coverage < required {
		return fmt.Errorf(
			"%w: quota %s has coverage %d, requires %d",
			ErrCollateralRequired, quota.ID, coverage, required,
		)
	}
	return nil
}
