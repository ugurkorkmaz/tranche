package liquidity

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

const (
	facilityColumns = `
		id::text, code, provider_name, currency, amount_scale,
		cap_amount::bigint, fee_bps, status, policy_version,
		created_at, updated_at`
	trancheColumns = `
		id::text, facility_id::text, pool_id::text,
		principal_amount::bigint, outstanding_amount::bigint,
		fee_amount::bigint, fee_paid::bigint,
		currency, amount_scale, state, COALESCE(due_on::text, ''),
		policy_version, reason_code, opened_at, repaid_at,
		created_at, updated_at`
)

// CreateBridgeFacility registers an active bridge credit facility.
func CreateBridgeFacility(ctx context.Context, tx *database.Tx, input CreateBridgeFacilityInput) (BridgeFacility, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return BridgeFacility{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return BridgeFacility{}, err
	}
	code := strings.TrimSpace(input.Code)
	providerName := strings.TrimSpace(input.ProviderName)
	if code == "" || providerName == "" {
		return BridgeFacility{}, fmt.Errorf("%w: code and provider_name are required", ErrInvalidInput)
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("cap_amount", currency, input.Scale, input.CapAmount, false); err != nil {
		return BridgeFacility{}, err
	}
	if input.FeeBps < 0 || input.FeeBps > 100000 {
		return BridgeFacility{}, fmt.Errorf("%w: fee_bps must be between 0 and 100000", ErrInvalidInput)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return BridgeFacility{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateBridgeFacility, key, struct {
		Code          string `json:"code"`
		ProviderName  string `json:"provider_name"`
		Currency      string `json:"currency"`
		Scale         int32  `json:"scale"`
		CapAmount     int64  `json:"cap_amount"`
		FeeBps        int32  `json:"fee_bps"`
		PolicyVersion string `json:"policy_version"`
	}{
		Code:          code,
		ProviderName:  providerName,
		Currency:      currency,
		Scale:         input.Scale,
		CapAmount:     input.CapAmount,
		FeeBps:        input.FeeBps,
		PolicyVersion: policyVersion,
	})
	if err != nil {
		return BridgeFacility{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[BridgeFacility](claim)
		if err != nil {
			return BridgeFacility{}, err
		}
		result.Replayed = true
		return result, nil
	}

	facility, err := scanBridgeFacility(liquidityTx.QueryRow(ctx, `
		INSERT INTO bridge_facilities (
			code, provider_name, currency, amount_scale,
			cap_amount, fee_bps, status, policy_version
		)
		VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $7)
		RETURNING `+facilityColumns,
		code, providerName, currency, input.Scale, input.CapAmount, input.FeeBps, policyVersion,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return BridgeFacility{}, fmt.Errorf("%w: %s", ErrBridgeFacilityExists, code)
		}
		return BridgeFacility{}, fmt.Errorf("liquidity: create bridge facility: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateBridgeFacility, key, statusCreated, facility); err != nil {
		return BridgeFacility{}, err
	}
	return facility, nil
}

// GetBridgeFacility loads one bridge facility by id.
func GetBridgeFacility(ctx context.Context, tx *database.Tx, facilityID string) (BridgeFacility, error) {
	liquidityTx, err := liquidityReadScope(tx)
	if err != nil {
		return BridgeFacility{}, err
	}
	facilityID = strings.TrimSpace(facilityID)
	if err := validateUUID("facility_id", facilityID); err != nil {
		return BridgeFacility{}, err
	}
	return loadBridgeFacility(ctx, liquidityTx, facilityID, false)
}

// OpenBridgeTranche opens an available tranche under an active facility while
// keeping committed principal within the facility cap.
func OpenBridgeTranche(ctx context.Context, tx *database.Tx, input OpenBridgeTrancheInput) (BridgeTranche, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return BridgeTranche{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return BridgeTranche{}, err
	}
	facilityID := strings.TrimSpace(input.FacilityID)
	if err := validateUUID("facility_id", facilityID); err != nil {
		return BridgeTranche{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return BridgeTranche{}, err
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("principal_amount", currency, input.Scale, input.PrincipalAmount, false); err != nil {
		return BridgeTranche{}, err
	}
	dueOn, err := parseOptionalDate("due_on", input.DueOn)
	if err != nil {
		return BridgeTranche{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)

	claim, err := claimCommand(ctx, ledgerTx, ScopeOpenBridgeTranche, key, struct {
		FacilityID      string `json:"facility_id"`
		PoolID          string `json:"pool_id"`
		Currency        string `json:"currency"`
		Scale           int32  `json:"scale"`
		PrincipalAmount int64  `json:"principal_amount"`
		DueOn           string `json:"due_on,omitempty"`
		PolicyVersion   string `json:"policy_version,omitempty"`
	}{
		FacilityID:      facilityID,
		PoolID:          poolID,
		Currency:        currency,
		Scale:           input.Scale,
		PrincipalAmount: input.PrincipalAmount,
		DueOn:           dueOn,
		PolicyVersion:   policyVersion,
	})
	if err != nil {
		return BridgeTranche{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[BridgeTranche](claim)
		if err != nil {
			return BridgeTranche{}, err
		}
		result.Replayed = true
		return result, nil
	}

	facility, err := loadBridgeFacility(ctx, liquidityTx, facilityID, true)
	if err != nil {
		return BridgeTranche{}, err
	}
	tranche, err := openTrancheCore(
		ctx, liquidityTx, facility, poolID, currency, input.Scale,
		input.PrincipalAmount, dueOn, policyVersion,
	)
	if err != nil {
		return BridgeTranche{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeOpenBridgeTranche, key, statusCreated, tranche); err != nil {
		return BridgeTranche{}, err
	}
	return tranche, nil
}

func openTrancheCore(
	ctx context.Context,
	liquidityTx *database.ModuleTx,
	facility BridgeFacility,
	poolID, currency string,
	scale int32,
	principal int64,
	dueOn, policyVersion string,
) (BridgeTranche, error) {
	if facility.Status != BridgeFacilityStatusActive {
		return BridgeTranche{}, fmt.Errorf(
			"%w: facility %s is %s", ErrBridgeFacilityNotActive, facility.ID, facility.Status,
		)
	}
	if facility.Currency != currency || facility.Scale != scale {
		return BridgeTranche{}, fmt.Errorf(
			"%w: currency/scale %s/%d does not match facility %s/%d",
			ErrInvalidInput, currency, scale, facility.Currency, facility.Scale,
		)
	}
	if policyVersion == "" {
		policyVersion = facility.PolicyVersion
	}
	if policyVersion == "" {
		return BridgeTranche{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	committed, err := committedBridgePrincipal(ctx, liquidityTx, facility.ID)
	if err != nil {
		return BridgeTranche{}, err
	}
	if committed > facility.CapAmount || principal > facility.CapAmount-committed {
		return BridgeTranche{}, fmt.Errorf(
			"%w: facility %s cap %d has %d remaining, requested %d",
			ErrBridgeCapExceeded, facility.ID, facility.CapAmount,
			facility.CapAmount-committed, principal,
		)
	}
	tranche, err := scanBridgeTranche(liquidityTx.QueryRow(ctx, `
		INSERT INTO bridge_tranches (
			facility_id, pool_id, principal_amount, outstanding_amount,
			currency, amount_scale, state, due_on,
			policy_version, reason_code
		)
		VALUES (
			$1::uuid, $2::uuid, $3, 0,
			$4, $5, 'AVAILABLE', NULLIF($6, '')::date,
			$7, $8
		)
		RETURNING `+trancheColumns,
		facility.ID, poolID, principal,
		currency, scale, dueOn,
		policyVersion, ReasonCodeFundedByHybridBridge,
	))
	if err != nil {
		return BridgeTranche{}, fmt.Errorf("liquidity: open bridge tranche: %w", err)
	}
	return tranche, nil
}

func committedBridgePrincipal(ctx context.Context, liquidityTx *database.ModuleTx, facilityID string) (int64, error) {
	var committed int64
	if err := liquidityTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(principal_amount), 0)::bigint
		FROM bridge_tranches
		WHERE facility_id = $1::uuid
		  AND state IN ('AVAILABLE', 'DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')`,
		facilityID).Scan(&committed); err != nil {
		return 0, fmt.Errorf("liquidity: sum committed bridge principal: %w", err)
	}
	return committed, nil
}

// GetBridgeTranche loads one bridge tranche by id.
func GetBridgeTranche(ctx context.Context, tx *database.Tx, trancheID string) (BridgeTranche, error) {
	liquidityTx, err := liquidityReadScope(tx)
	if err != nil {
		return BridgeTranche{}, err
	}
	trancheID = strings.TrimSpace(trancheID)
	if err := validateUUID("tranche_id", trancheID); err != nil {
		return BridgeTranche{}, err
	}
	return loadBridgeTranche(ctx, liquidityTx, trancheID, false)
}

// DrawBridgeTranche moves an available tranche to DRAWN and sets its full
// principal as outstanding.
func DrawBridgeTranche(ctx context.Context, tx *database.Tx, input DrawBridgeTrancheInput) (BridgeTranche, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return BridgeTranche{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return BridgeTranche{}, err
	}
	trancheID := strings.TrimSpace(input.TrancheID)
	if err := validateUUID("tranche_id", trancheID); err != nil {
		return BridgeTranche{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeDrawBridgeTranche, key, struct {
		TrancheID string `json:"tranche_id"`
	}{TrancheID: trancheID})
	if err != nil {
		return BridgeTranche{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[BridgeTranche](claim)
		if err != nil {
			return BridgeTranche{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var poolID string
	err = liquidityTx.QueryRow(ctx, `
		SELECT pool_id::text FROM bridge_tranches WHERE id = $1::uuid`, trancheID).Scan(&poolID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BridgeTranche{}, fmt.Errorf("%w: %s", ErrBridgeTrancheNotFound, trancheID)
		}
		return BridgeTranche{}, fmt.Errorf("liquidity: load tranche pool: %w", err)
	}
	if _, err := pool.LockPool(ctx, tx, poolID); err != nil {
		return BridgeTranche{}, err
	}
	if _, err := ledger.LockPoolLedger(ctx, ledgerTx, poolID); err != nil {
		return BridgeTranche{}, err
	}
	updated, err := drawTrancheCore(ctx, liquidityTx, trancheID)
	if err != nil {
		return BridgeTranche{}, err
	}
	if _, err := ledger.PostPoolTransactionInCommand(
		ctx, ledgerTx, ScopeDrawBridgeTranche, key, poolID, ledger.KindBridgeDraw,
		ledger.TransactionInput{
			Reference:     "bridge-draw:" + trancheID,
			Description:   "Bridge tranche draw " + trancheID,
			Currency:      updated.Currency,
			Scale:         updated.Scale,
			PolicyVersion: updated.PolicyVersion,
			ReasonCode:    ReasonCodeFundedByHybridBridge,
			Postings: []ledger.PostingInput{
				{AccountCode: "pool_cash", Debit: updated.PrincipalAmount},
				{AccountCode: "bridge_payable", Credit: updated.PrincipalAmount},
			},
		},
	); err != nil {
		return BridgeTranche{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeDrawBridgeTranche, key, statusOK, updated); err != nil {
		return BridgeTranche{}, err
	}
	return updated, nil
}

func drawTrancheCore(ctx context.Context, liquidityTx *database.ModuleTx, trancheID string) (BridgeTranche, error) {
	tranche, err := loadBridgeTranche(ctx, liquidityTx, trancheID, true)
	if err != nil {
		return BridgeTranche{}, err
	}
	if tranche.State != BridgeTrancheStateAvailable ||
		!CanTransitionBridgeTrancheState(tranche.State, BridgeTrancheStateDrawn) {
		return BridgeTranche{}, fmt.Errorf(
			"%w: tranche %s is %s", ErrBridgeTrancheNotAvailable, tranche.ID, tranche.State,
		)
	}
	facility, err := loadBridgeFacility(ctx, liquidityTx, tranche.FacilityID, false)
	if err != nil {
		return BridgeTranche{}, err
	}
	if facility.Status != BridgeFacilityStatusActive {
		return BridgeTranche{}, fmt.Errorf(
			"%w: facility %s is %s", ErrBridgeFacilityNotActive, facility.ID, facility.Status,
		)
	}
	fee, err := calculateBridgeFee(tranche.PrincipalAmount, facility.FeeBps)
	if err != nil {
		return BridgeTranche{}, err
	}
	updated, err := scanBridgeTranche(liquidityTx.QueryRow(ctx, `
		UPDATE bridge_tranches
		SET state = $2,
		    outstanding_amount = principal_amount,
		    fee_amount = $3,
		    fee_paid = 0,
		    opened_at = now(),
		    reason_code = $4,
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+trancheColumns,
		tranche.ID, BridgeTrancheStateDrawn, fee, ReasonCodeFundedByHybridBridge))
	if err != nil {
		return BridgeTranche{}, fmt.Errorf("liquidity: draw bridge tranche: %w", err)
	}
	return updated, nil
}

func calculateBridgeFee(principal int64, feeBps int32) (int64, error) {
	if feeBps <= 0 || principal <= 0 {
		return 0, nil
	}
	if principal > math.MaxInt64/int64(feeBps) {
		return 0, fmt.Errorf("%w: bridge fee calculation overflows int64", ErrInvalidInput)
	}
	return principal * int64(feeBps) / 10000, nil
}

// RepayBridgeTranche applies a partial or full repayment to a drawn tranche.
func RepayBridgeTranche(ctx context.Context, tx *database.Tx, input RepayBridgeTrancheInput) (BridgeTranche, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return BridgeTranche{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return BridgeTranche{}, err
	}
	trancheID := strings.TrimSpace(input.TrancheID)
	if err := validateUUID("tranche_id", trancheID); err != nil {
		return BridgeTranche{}, err
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("amount", currency, input.Scale, input.Amount, false); err != nil {
		return BridgeTranche{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)

	claim, err := claimCommand(ctx, ledgerTx, ScopeRepayBridgeTranche, key, struct {
		TrancheID     string `json:"tranche_id"`
		Currency      string `json:"currency"`
		Scale         int32  `json:"scale"`
		Amount        int64  `json:"amount"`
		PolicyVersion string `json:"policy_version,omitempty"`
	}{
		TrancheID:     trancheID,
		Currency:      currency,
		Scale:         input.Scale,
		Amount:        input.Amount,
		PolicyVersion: policyVersion,
	})
	if err != nil {
		return BridgeTranche{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[BridgeTranche](claim)
		if err != nil {
			return BridgeTranche{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var poolID string
	err = liquidityTx.QueryRow(ctx, `
		SELECT pool_id::text FROM bridge_tranches WHERE id = $1::uuid`, trancheID).Scan(&poolID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BridgeTranche{}, fmt.Errorf("%w: %s", ErrBridgeTrancheNotFound, trancheID)
		}
		return BridgeTranche{}, fmt.Errorf("liquidity: load tranche pool: %w", err)
	}
	if _, err := pool.LockPool(ctx, tx, poolID); err != nil {
		return BridgeTranche{}, err
	}
	if _, err := ledger.LockPoolLedger(ctx, ledgerTx, poolID); err != nil {
		return BridgeTranche{}, err
	}
	tranche, err := loadBridgeTranche(ctx, liquidityTx, trancheID, true)
	if err != nil {
		return BridgeTranche{}, err
	}
	if tranche.Currency != currency || tranche.Scale != input.Scale {
		return BridgeTranche{}, fmt.Errorf(
			"%w: currency/scale %s/%d does not match tranche %s/%d",
			ErrInvalidInput, currency, input.Scale, tranche.Currency, tranche.Scale,
		)
	}
	updated, err := applyTrancheRepayment(ctx, liquidityTx, tranche, input.Amount, policyVersion)
	if err != nil {
		return BridgeTranche{}, err
	}
	if _, err := ledger.PostPoolTransactionInCommand(
		ctx, ledgerTx, ScopeRepayBridgeTranche, key, poolID, ledger.KindBridgeRepayment,
		ledger.TransactionInput{
			Reference:     "bridge-repay:" + trancheID,
			Description:   "Bridge tranche repayment " + trancheID,
			Currency:      updated.Currency,
			Scale:         updated.Scale,
			PolicyVersion: updated.PolicyVersion,
			ReasonCode:    ReasonCodeBridgeRepayment,
			Postings: []ledger.PostingInput{
				{AccountCode: "bridge_payable", Debit: input.Amount},
				{AccountCode: "pool_cash", Credit: input.Amount},
			},
		},
	); err != nil {
		return BridgeTranche{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRepayBridgeTranche, key, statusOK, updated); err != nil {
		return BridgeTranche{}, err
	}
	return updated, nil
}

func applyTrancheRepayment(
	ctx context.Context,
	liquidityTx *database.ModuleTx,
	tranche BridgeTranche,
	amount int64,
	policyVersion string,
) (BridgeTranche, error) {
	switch tranche.State {
	case BridgeTrancheStateDrawn, BridgeTrancheStatePartiallyRepaid, BridgeTrancheStateOverdueEscalated:
	default:
		return BridgeTranche{}, fmt.Errorf(
			"%w: tranche %s is %s", ErrBridgeTrancheNotDrawn, tranche.ID, tranche.State,
		)
	}
	if amount > tranche.OutstandingAmount {
		return BridgeTranche{}, fmt.Errorf(
			"%w: amount %d exceeds outstanding %d", ErrBridgeOverpayment, amount, tranche.OutstandingAmount,
		)
	}
	newOutstanding := tranche.OutstandingAmount - amount
	targetState := BridgeTrancheStatePartiallyRepaid
	if newOutstanding == 0 {
		targetState = BridgeTrancheStateRepaid
	}
	if !CanTransitionBridgeTrancheState(tranche.State, targetState) {
		return BridgeTranche{}, fmt.Errorf(
			"%w: tranche %s cannot move from %s to %s",
			ErrInvalidTransition, tranche.ID, tranche.State, targetState,
		)
	}
	if policyVersion == "" {
		policyVersion = tranche.PolicyVersion
	}
	updated, err := scanBridgeTranche(liquidityTx.QueryRow(ctx, `
		UPDATE bridge_tranches
		SET outstanding_amount = $2,
		    state = $3,
		    repaid_at = CASE WHEN $3 = $4 THEN now() ELSE NULL END,
		    policy_version = $5,
		    reason_code = $6,
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+trancheColumns,
		tranche.ID,
		newOutstanding,
		targetState,
		BridgeTrancheStateRepaid,
		policyVersion,
		ReasonCodeBridgeRepayment,
	))
	if err != nil {
		return BridgeTranche{}, fmt.Errorf("liquidity: repay bridge tranche: %w", err)
	}
	return updated, nil
}

func payBridgeFee(
	ctx context.Context,
	liquidityTx *database.ModuleTx,
	tranche BridgeTranche,
	amount int64,
	policyVersion string,
) (BridgeTranche, error) {
	if amount <= 0 || tranche.FeePaid+amount > tranche.FeeAmount {
		return BridgeTranche{}, fmt.Errorf("%w: invalid bridge fee payment", ErrInvalidInput)
	}
	if policyVersion == "" {
		policyVersion = tranche.PolicyVersion
	}
	updated, err := scanBridgeTranche(liquidityTx.QueryRow(ctx, `
		UPDATE bridge_tranches
		SET fee_paid = fee_paid + $2,
		    policy_version = $3,
		    reason_code = $4,
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+trancheColumns,
		tranche.ID, amount, policyVersion, ReasonCodeBridgeRepayment))
	if err != nil {
		return BridgeTranche{}, fmt.Errorf("liquidity: pay bridge fee: %w", err)
	}
	return updated, nil
}

func loadBridgeFacility(ctx context.Context, liquidityTx *database.ModuleTx, facilityID string, forUpdate bool) (BridgeFacility, error) {
	query := `
		SELECT ` + facilityColumns + `
		FROM bridge_facilities
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	facility, err := scanBridgeFacility(liquidityTx.QueryRow(ctx, query, facilityID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BridgeFacility{}, fmt.Errorf("%w: %s", ErrBridgeFacilityNotFound, facilityID)
		}
		return BridgeFacility{}, fmt.Errorf("liquidity: load bridge facility: %w", err)
	}
	return facility, nil
}

func loadBridgeTranche(ctx context.Context, liquidityTx *database.ModuleTx, trancheID string, forUpdate bool) (BridgeTranche, error) {
	query := `
		SELECT ` + trancheColumns + `
		FROM bridge_tranches
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	tranche, err := scanBridgeTranche(liquidityTx.QueryRow(ctx, query, trancheID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BridgeTranche{}, fmt.Errorf("%w: %s", ErrBridgeTrancheNotFound, trancheID)
		}
		return BridgeTranche{}, fmt.Errorf("liquidity: load bridge tranche: %w", err)
	}
	return tranche, nil
}

func scanBridgeFacility(row pgx.Row) (BridgeFacility, error) {
	var facility BridgeFacility
	err := row.Scan(
		&facility.ID,
		&facility.Code,
		&facility.ProviderName,
		&facility.Currency,
		&facility.Scale,
		&facility.CapAmount,
		&facility.FeeBps,
		&facility.Status,
		&facility.PolicyVersion,
		&facility.CreatedAt,
		&facility.UpdatedAt,
	)
	return facility, err
}
