package collateral

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const collateralColumns = `
	id::text, quota_id::text, participant_id::text, collateral_type,
	COALESCE(description, ''), appraised_value::bigint, currency, amount_scale,
	state, policy_version, COALESCE(branch_id::text, ''), created_at, updated_at`

const valuationColumns = `
	id::text, collateral_id::text, appraised_value::bigint,
	currency, amount_scale, source, valued_at, created_at`

// CreateCollateral registers a collateral record. A positive initial appraisal
// starts PLEDGED; a zero appraisal starts PENDING_APPRAISAL.
func CreateCollateral(ctx context.Context, tx *database.Tx, input CreateCollateralInput) (Collateral, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return Collateral{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Collateral{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Collateral{}, err
	}
	participantID := strings.TrimSpace(input.ParticipantID)
	if err := validateUUID("participant_id", participantID); err != nil {
		return Collateral{}, err
	}
	collateralType := strings.TrimSpace(input.CollateralType)
	if collateralType == "" {
		return Collateral{}, fmt.Errorf("%w: collateral_type is required", ErrInvalidInput)
	}
	description := strings.TrimSpace(input.Description)
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("appraised_value", currency, input.Scale, input.AppraisedValue, true); err != nil {
		return Collateral{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return Collateral{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	branchID := strings.TrimSpace(input.BranchID)
	if branchID != "" {
		if err := validateUUID("branch_id", branchID); err != nil {
			return Collateral{}, err
		}
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateCollateral, key, struct {
		QuotaID        string `json:"quota_id"`
		ParticipantID  string `json:"participant_id"`
		CollateralType string `json:"collateral_type"`
		Description    string `json:"description,omitempty"`
		Currency       string `json:"currency"`
		Scale          int32  `json:"scale"`
		AppraisedValue int64  `json:"appraised_value"`
		PolicyVersion  string `json:"policy_version"`
		BranchID       string `json:"branch_id,omitempty"`
	}{
		QuotaID:        quotaID,
		ParticipantID:  participantID,
		CollateralType: collateralType,
		Description:    description,
		Currency:       currency,
		Scale:          input.Scale,
		AppraisedValue: input.AppraisedValue,
		PolicyVersion:  policyVersion,
		BranchID:       branchID,
	})
	if err != nil {
		return Collateral{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Collateral](claim)
		if err != nil {
			return Collateral{}, err
		}
		result.Replayed = true
		return result, nil
	}

	state := StatePledged
	if input.AppraisedValue == 0 {
		state = StatePendingAppraisal
	}
	collateral, err := scanCollateral(collateralTx.QueryRow(ctx, `
		INSERT INTO collaterals (
			quota_id, participant_id, collateral_type, description,
			appraised_value, currency, amount_scale, state,
			policy_version, branch_id
		)
		VALUES (
			$1::uuid, $2::uuid, $3, NULLIF($4, ''),
			$5, $6, $7, $8,
			$9, NULLIF($10, '')::uuid
		)
		RETURNING `+collateralColumns,
		quotaID, participantID, collateralType, description,
		input.AppraisedValue, currency, input.Scale, state,
		policyVersion, branchID,
	))
	if err != nil {
		return Collateral{}, fmt.Errorf("collateral: insert collateral: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateCollateral, key, statusCreated, collateral); err != nil {
		return Collateral{}, err
	}
	return collateral, nil
}

// GetCollateral loads one collateral and its valuation history.
func GetCollateral(ctx context.Context, tx *database.Tx, collateralID string) (GetCollateralResult, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return GetCollateralResult{}, err
	}
	collateralID = strings.TrimSpace(collateralID)
	if err := validateUUID("collateral_id", collateralID); err != nil {
		return GetCollateralResult{}, err
	}
	collateral, err := scanCollateral(collateralTx.QueryRow(ctx, `
		SELECT `+collateralColumns+`
		FROM collaterals
		WHERE id = $1::uuid`, collateralID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return GetCollateralResult{}, fmt.Errorf("%w: %s", ErrCollateralNotFound, collateralID)
		}
		return GetCollateralResult{}, fmt.Errorf("collateral: load collateral: %w", err)
	}

	rows, err := collateralTx.Query(ctx, `
		SELECT `+valuationColumns+`
		FROM valuations
		WHERE collateral_id = $1::uuid
		ORDER BY valued_at, id`, collateralID)
	if err != nil {
		return GetCollateralResult{}, fmt.Errorf("collateral: list valuations: %w", err)
	}
	defer rows.Close()
	valuations := make([]CollateralValuation, 0)
	for rows.Next() {
		valuation, err := scanValuation(rows)
		if err != nil {
			return GetCollateralResult{}, fmt.Errorf("collateral: scan valuation: %w", err)
		}
		valuations = append(valuations, valuation)
	}
	if err := rows.Err(); err != nil {
		return GetCollateralResult{}, fmt.Errorf("collateral: iterate valuations: %w", err)
	}
	return GetCollateralResult{Collateral: collateral, Valuations: valuations}, nil
}

// ListCollateralsByQuota returns collaterals for a quota ordered by creation time and id.
func ListCollateralsByQuota(ctx context.Context, tx *database.Tx, quotaID string) ([]Collateral, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return nil, err
	}
	quotaID = strings.TrimSpace(quotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return nil, err
	}
	rows, err := collateralTx.Query(ctx, `
		SELECT `+collateralColumns+`
		FROM collaterals
		WHERE quota_id = $1::uuid
		ORDER BY created_at, id`, quotaID)
	if err != nil {
		return nil, fmt.Errorf("collateral: list collaterals: %w", err)
	}
	defer rows.Close()
	collaterals := make([]Collateral, 0)
	for rows.Next() {
		collateral, err := scanCollateral(rows)
		if err != nil {
			return nil, fmt.Errorf("collateral: scan collateral: %w", err)
		}
		collaterals = append(collaterals, collateral)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("collateral: iterate collaterals: %w", err)
	}
	return collaterals, nil
}

// RecordValuation appends an immutable valuation and updates the collateral
// appraised value. A positive valuation promotes PENDING_APPRAISAL to PLEDGED.
func RecordValuation(ctx context.Context, tx *database.Tx, input RecordValuationInput) (CollateralValuation, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return CollateralValuation{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return CollateralValuation{}, err
	}
	collateralID := strings.TrimSpace(input.CollateralID)
	if err := validateUUID("collateral_id", collateralID); err != nil {
		return CollateralValuation{}, err
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("appraised_value", currency, input.Scale, input.AppraisedValue, true); err != nil {
		return CollateralValuation{}, err
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		return CollateralValuation{}, fmt.Errorf("%w: source is required", ErrInvalidInput)
	}
	if input.ValuedAt.IsZero() {
		return CollateralValuation{}, fmt.Errorf("%w: valued_at is required", ErrInvalidInput)
	}
	valuedAt := input.ValuedAt.UTC()

	claim, err := claimCommand(ctx, ledgerTx, ScopeRecordValuation, key, struct {
		CollateralID   string    `json:"collateral_id"`
		Currency       string    `json:"currency"`
		Scale          int32     `json:"scale"`
		AppraisedValue int64     `json:"appraised_value"`
		Source         string    `json:"source"`
		ValuedAt       time.Time `json:"valued_at"`
	}{
		CollateralID:   collateralID,
		Currency:       currency,
		Scale:          input.Scale,
		AppraisedValue: input.AppraisedValue,
		Source:         source,
		ValuedAt:       valuedAt,
	})
	if err != nil {
		return CollateralValuation{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[CollateralValuation](claim)
		if err != nil {
			return CollateralValuation{}, err
		}
		result.Replayed = true
		return result, nil
	}

	collateral, err := loadCollateral(ctx, collateralTx, collateralID, true)
	if err != nil {
		return CollateralValuation{}, err
	}
	if collateral.Currency != currency || collateral.Scale != input.Scale {
		return CollateralValuation{}, fmt.Errorf(
			"%w: currency/scale %s/%d does not match collateral %s/%d",
			ErrInvalidInput, currency, input.Scale, collateral.Currency, collateral.Scale,
		)
	}
	switch collateral.State {
	case StatePendingAppraisal, StatePledged, StateDefaultTriggered, StateEnforcement:
	default:
		return CollateralValuation{}, fmt.Errorf(
			"%w: collateral %s is %s and cannot be revalued",
			ErrInvalidTransition, collateral.ID, collateral.State,
		)
	}
	var stale bool
	if err := collateralTx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM valuations
			WHERE collateral_id = $1::uuid AND valued_at > $2
		)`, collateral.ID, valuedAt).Scan(&stale); err != nil {
		return CollateralValuation{}, fmt.Errorf("collateral: check latest valuation: %w", err)
	}
	if stale {
		return CollateralValuation{}, fmt.Errorf(
			"%w: valuation valued_at %s is older than the latest valuation for collateral %s",
			ErrInvalidInput, valuedAt.Format(time.RFC3339Nano), collateral.ID,
		)
	}
	var activeTotal int64
	if err := collateralTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0)::bigint
		FROM liens
		WHERE collateral_id = $1::uuid AND status = 'ACTIVE'`, collateral.ID).Scan(&activeTotal); err != nil {
		return CollateralValuation{}, fmt.Errorf("collateral: sum active liens: %w", err)
	}
	if input.AppraisedValue < activeTotal {
		return CollateralValuation{}, fmt.Errorf(
			"%w: collateral %s active liens total %d exceed appraised value %d",
			ErrLienExceedsValue, collateral.ID, activeTotal, input.AppraisedValue,
		)
	}
	newState := collateral.State
	if collateral.State == StatePendingAppraisal && input.AppraisedValue > 0 {
		if !CanTransitionCollateralState(collateral.State, StatePledged) {
			return CollateralValuation{}, fmt.Errorf(
				"%w: collateral %s cannot move from %s to %s",
				ErrInvalidTransition, collateral.ID, collateral.State, StatePledged,
			)
		}
		newState = StatePledged
	}

	valuation, err := scanValuation(collateralTx.QueryRow(ctx, `
		INSERT INTO valuations (
			collateral_id, appraised_value, currency, amount_scale, source, valued_at
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6)
		RETURNING `+valuationColumns,
		collateral.ID, input.AppraisedValue, currency, input.Scale, source, valuedAt,
	))
	if err != nil {
		return CollateralValuation{}, fmt.Errorf("collateral: insert valuation: %w", err)
	}
	if _, err := collateralTx.Exec(ctx, `
		UPDATE collaterals
		SET appraised_value = $2, state = $3, updated_at = now()
		WHERE id = $1::uuid`,
		collateral.ID, input.AppraisedValue, newState); err != nil {
		return CollateralValuation{}, fmt.Errorf("collateral: update collateral valuation: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRecordValuation, key, statusCreated, valuation); err != nil {
		return CollateralValuation{}, err
	}
	return valuation, nil
}

// ReleaseCollateral moves PLEDGED collateral to RELEASED when no active liens remain.
func ReleaseCollateral(ctx context.Context, tx *database.Tx, input ReleaseCollateralInput) (Collateral, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return Collateral{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Collateral{}, err
	}
	collateralID := strings.TrimSpace(input.CollateralID)
	if err := validateUUID("collateral_id", collateralID); err != nil {
		return Collateral{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeReleaseCollateral, key, struct {
		CollateralID string `json:"collateral_id"`
	}{CollateralID: collateralID})
	if err != nil {
		return Collateral{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Collateral](claim)
		if err != nil {
			return Collateral{}, err
		}
		result.Replayed = true
		return result, nil
	}

	collateral, err := loadCollateral(ctx, collateralTx, collateralID, true)
	if err != nil {
		return Collateral{}, err
	}
	openDefault, err := hasUnresolvedDefault(ctx, collateralTx, collateral.QuotaID)
	if err != nil {
		return Collateral{}, err
	}
	if openDefault {
		return Collateral{}, fmt.Errorf(
			"%w: collateral %s quota %s has an unresolved default",
			ErrCollateralBlocked, collateral.ID, collateral.QuotaID,
		)
	}
	if !CanTransitionCollateralState(collateral.State, StateReleased) {
		return Collateral{}, fmt.Errorf(
			"%w: collateral %s cannot move from %s to %s",
			ErrInvalidTransition, collateral.ID, collateral.State, StateReleased,
		)
	}
	var activeLiens int
	if err := collateralTx.QueryRow(ctx, `
		SELECT count(*)
		FROM liens
		WHERE collateral_id = $1::uuid AND status = 'ACTIVE'`, collateral.ID).Scan(&activeLiens); err != nil {
		return Collateral{}, fmt.Errorf("collateral: count active liens: %w", err)
	}
	if activeLiens > 0 {
		return Collateral{}, fmt.Errorf("%w: collateral %s has %d active liens", ErrActiveLiens, collateral.ID, activeLiens)
	}
	updated, err := scanCollateral(collateralTx.QueryRow(ctx, `
		UPDATE collaterals
		SET state = $2, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+collateralColumns,
		collateral.ID, StateReleased))
	if err != nil {
		return Collateral{}, fmt.Errorf("collateral: release collateral: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeReleaseCollateral, key, statusOK, updated); err != nil {
		return Collateral{}, err
	}
	return updated, nil
}

func loadCollateral(ctx context.Context, collateralTx *database.ModuleTx, collateralID string, forUpdate bool) (Collateral, error) {
	query := `
		SELECT ` + collateralColumns + `
		FROM collaterals
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	collateral, err := scanCollateral(collateralTx.QueryRow(ctx, query, collateralID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Collateral{}, fmt.Errorf("%w: %s", ErrCollateralNotFound, collateralID)
		}
		return Collateral{}, fmt.Errorf("collateral: load collateral: %w", err)
	}
	return collateral, nil
}

func scanCollateral(row pgx.Row) (Collateral, error) {
	var collateral Collateral
	err := row.Scan(
		&collateral.ID,
		&collateral.QuotaID,
		&collateral.ParticipantID,
		&collateral.CollateralType,
		&collateral.Description,
		&collateral.AppraisedValue,
		&collateral.Currency,
		&collateral.Scale,
		&collateral.State,
		&collateral.PolicyVersion,
		&collateral.BranchID,
		&collateral.CreatedAt,
		&collateral.UpdatedAt,
	)
	return collateral, err
}

func scanValuation(row pgx.Row) (CollateralValuation, error) {
	var valuation CollateralValuation
	err := row.Scan(
		&valuation.ID,
		&valuation.CollateralID,
		&valuation.AppraisedValue,
		&valuation.Currency,
		&valuation.Scale,
		&valuation.Source,
		&valuation.ValuedAt,
		&valuation.CreatedAt,
	)
	return valuation, err
}
