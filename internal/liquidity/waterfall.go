package liquidity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

// scopeClosePeriodPeriod keys the durable per-(pool, period) close claim so
// different caller idempotency keys cannot close the same period twice.
const scopeClosePeriodPeriod = "liquidity.close_period.period"

// ClosePeriodInput closes one pool period and applies the liquidity waterfall.
type ClosePeriodInput struct {
	IdempotencyKey   string
	PoolID           string
	Period           int32
	Currency         string
	Scale            int32
	PolicyVersion    string
	OpeningCash      int64
	CashIn           int64
	ExitsPaid        int64
	SlipDeltaPeriods int32
	MaxSlipCount     int32
	FacilityID       string
	MaxBridgeFeeBps  int32
	BridgeDueOn      string
}

// ConservationInput contains the period cash flow components checked for
// zero-tolerance conservation.
type ConservationInput struct {
	PoolID                string
	Period                int32
	Currency              string
	Scale                 int32
	OpeningCash           int64
	CashIn                int64
	ReserveUsed           int64
	BridgeDrawn           int64
	ExitsPaid             int64
	ExitWithheldToReserve int64
	Payouts               int64
	BridgeRepaid          int64
	BridgeFeesPaid        int64
	ReserveRefilled       int64
	ClosingCash           int64
}

// ConservationReport is the zero-tolerance period cash conservation report.
type ConservationReport struct {
	PoolID                string `json:"pool_id"`
	Period                int32  `json:"period"`
	Currency              string `json:"currency"`
	Scale                 int32  `json:"scale"`
	OpeningCash           int64  `json:"opening_cash"`
	CashIn                int64  `json:"cash_in"`
	ReserveUsed           int64  `json:"reserve_used"`
	BridgeDrawn           int64  `json:"bridge_drawn"`
	ExitsPaid             int64  `json:"exits_paid"`
	ExitWithheldToReserve int64  `json:"exit_withheld_to_reserve"`
	Payouts               int64  `json:"payouts"`
	BridgeRepaid          int64  `json:"bridge_repaid"`
	BridgeFeesPaid        int64  `json:"bridge_fees_paid"`
	ReserveRefilled       int64  `json:"reserve_refilled"`
	ClosingCash           int64  `json:"closing_cash"`
	Difference            int64  `json:"difference"`
	Balanced              bool   `json:"balanced"`
}

// ClosePeriodResult reports allocations, slips, tranches, and conservation for
// one closed period.
type ClosePeriodResult struct {
	Replayed              bool               `json:"-"`
	PoolID                string             `json:"pool_id"`
	Period                int32              `json:"period"`
	Currency              string             `json:"currency"`
	Scale                 int32              `json:"scale"`
	PolicyVersion         string             `json:"policy_version"`
	OpeningCash           int64              `json:"opening_cash"`
	CashIn                int64              `json:"cash_in"`
	ExitsPaid             int64              `json:"exits_paid"`
	ExitWithheldToReserve int64              `json:"exit_withheld_to_reserve"`
	ReserveUsed           int64              `json:"reserve_used"`
	ReserveRefilled       int64              `json:"reserve_refilled"`
	BridgeDrawn           int64              `json:"bridge_drawn"`
	BridgeRepaid          int64              `json:"bridge_repaid"`
	BridgeFeesPaid        int64              `json:"bridge_fees_paid"`
	Payouts               int64              `json:"payouts"`
	ClosingCash           int64              `json:"closing_cash"`
	Funded                []pool.Allocation  `json:"funded_allocations"`
	Rebalanced            []pool.Allocation  `json:"rebalanced_allocations"`
	Slipped               []pool.Allocation  `json:"slipped_allocations"`
	Held                  []pool.Allocation  `json:"held_allocations"`
	SlipEvents            []SlipEvent        `json:"slip_events"`
	BridgeTranches        []BridgeTranche    `json:"bridge_tranches"`
	Conservation          ConservationReport `json:"conservation"`
}

// CheckConservation compares period cash sources and uses with zero tolerance.
func CheckConservation(input ConservationInput) (ConservationReport, error) {
	if err := validateMoney("cash", input.Currency, input.Scale, 0, true); err != nil {
		return ConservationReport{}, err
	}
	negatives := []struct {
		name  string
		value int64
	}{
		{"opening_cash", input.OpeningCash},
		{"cash_in", input.CashIn},
		{"reserve_used", input.ReserveUsed},
		{"bridge_drawn", input.BridgeDrawn},
		{"exits_paid", input.ExitsPaid},
		{"exit_withheld_to_reserve", input.ExitWithheldToReserve},
		{"payouts", input.Payouts},
		{"bridge_repaid", input.BridgeRepaid},
		{"bridge_fees_paid", input.BridgeFeesPaid},
		{"reserve_refilled", input.ReserveRefilled},
		{"closing_cash", input.ClosingCash},
	}
	for _, item := range negatives {
		if item.value < 0 {
			return ConservationReport{}, fmt.Errorf("%w: %s must not be negative", ErrInvalidInput, item.name)
		}
	}
	var sources, uses int64
	for _, value := range []int64{input.OpeningCash, input.CashIn, input.ReserveUsed, input.BridgeDrawn} {
		var err error
		sources, err = safeAdd("conservation sources", sources, value)
		if err != nil {
			return ConservationReport{}, err
		}
	}
	for _, value := range []int64{
		input.ExitsPaid, input.ExitWithheldToReserve, input.Payouts, input.BridgeRepaid,
		input.BridgeFeesPaid, input.ReserveRefilled, input.ClosingCash,
	} {
		var err error
		uses, err = safeAdd("conservation uses", uses, value)
		if err != nil {
			return ConservationReport{}, err
		}
	}
	report := ConservationReport{
		PoolID:                input.PoolID,
		Period:                input.Period,
		Currency:              input.Currency,
		Scale:                 input.Scale,
		OpeningCash:           input.OpeningCash,
		CashIn:                input.CashIn,
		ReserveUsed:           input.ReserveUsed,
		BridgeDrawn:           input.BridgeDrawn,
		ExitsPaid:             input.ExitsPaid,
		ExitWithheldToReserve: input.ExitWithheldToReserve,
		Payouts:               input.Payouts,
		BridgeRepaid:          input.BridgeRepaid,
		BridgeFeesPaid:        input.BridgeFeesPaid,
		ReserveRefilled:       input.ReserveRefilled,
		ClosingCash:           input.ClosingCash,
		Difference:            sources - uses,
		Balanced:              sources == uses,
	}
	if !report.Balanced {
		return report, fmt.Errorf(
			"%w: sources %d, uses %d, difference %d",
			ErrConservationDrift, sources, uses, report.Difference,
		)
	}
	return report, nil
}

// ClosePeriod repays bridge debt and fees first, rebalances earlier ON_HOLD
// allocations, funds current period DRAFT allocations in cash -> reserve ->
// bridge order, slips or holds what cannot be funded, refills the reserve from
// leftover cash, and checks period conservation with zero tolerance.
func ClosePeriod(ctx context.Context, tx *database.Tx, input ClosePeriodInput) (ClosePeriodResult, error) {
	ledgerTx, liquidityTx, err := liquidityScopes(tx)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return ClosePeriodResult{}, err
	}
	if input.Period <= 0 {
		return ClosePeriodResult{}, fmt.Errorf("%w: period must be positive", ErrInvalidInput)
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("cash", currency, input.Scale, 0, true); err != nil {
		return ClosePeriodResult{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return ClosePeriodResult{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	if input.OpeningCash != 0 || input.CashIn != 0 || input.ExitsPaid != 0 {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: opening_cash, cash_in, and exits_paid are deprecated and must be zero; close derives cash from the ledger",
			ErrInvalidInput,
		)
	}
	if input.SlipDeltaPeriods <= 0 {
		return ClosePeriodResult{}, fmt.Errorf("%w: slip_delta_periods must be positive", ErrInvalidInput)
	}
	if int64(input.Period)+int64(input.SlipDeltaPeriods) > math.MaxInt32 {
		return ClosePeriodResult{}, fmt.Errorf("%w: slipped period overflows int32", ErrInvalidInput)
	}
	if input.MaxSlipCount < 0 {
		return ClosePeriodResult{}, fmt.Errorf("%w: max_slip_count must not be negative", ErrInvalidInput)
	}
	if input.MaxBridgeFeeBps < 0 || input.MaxBridgeFeeBps > 100000 {
		return ClosePeriodResult{}, fmt.Errorf("%w: max_bridge_fee_bps must be between 0 and 100000", ErrInvalidInput)
	}
	facilityID := strings.TrimSpace(input.FacilityID)
	if facilityID != "" {
		if err := validateUUID("facility_id", facilityID); err != nil {
			return ClosePeriodResult{}, err
		}
	}
	bridgeDueOn, err := parseOptionalDate("bridge_due_on", input.BridgeDueOn)
	if err != nil {
		return ClosePeriodResult{}, err
	}

	hashInput := struct {
		PoolID           string `json:"pool_id"`
		Period           int32  `json:"period"`
		Currency         string `json:"currency"`
		Scale            int32  `json:"scale"`
		PolicyVersion    string `json:"policy_version"`
		OpeningCash      int64  `json:"opening_cash"`
		CashIn           int64  `json:"cash_in"`
		ExitsPaid        int64  `json:"exits_paid"`
		SlipDeltaPeriods int32  `json:"slip_delta_periods"`
		MaxSlipCount     int32  `json:"max_slip_count"`
		FacilityID       string `json:"facility_id,omitempty"`
		MaxBridgeFeeBps  int32  `json:"max_bridge_fee_bps"`
		BridgeDueOn      string `json:"bridge_due_on,omitempty"`
	}{
		PoolID:           poolID,
		Period:           input.Period,
		Currency:         currency,
		Scale:            input.Scale,
		PolicyVersion:    policyVersion,
		OpeningCash:      input.OpeningCash,
		CashIn:           input.CashIn,
		ExitsPaid:        input.ExitsPaid,
		SlipDeltaPeriods: input.SlipDeltaPeriods,
		MaxSlipCount:     input.MaxSlipCount,
		FacilityID:       facilityID,
		MaxBridgeFeeBps:  input.MaxBridgeFeeBps,
		BridgeDueOn:      bridgeDueOn,
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeClosePeriod, key, hashInput)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[ClosePeriodResult](claim)
		if err != nil {
			return ClosePeriodResult{}, err
		}
		result.Replayed = true
		return result, nil
	}
	periodKey := fmt.Sprintf("%s:%d", strings.ToLower(poolID), input.Period)
	periodClaim, err := claimCommand(ctx, ledgerTx, scopeClosePeriodPeriod, periodKey, hashInput)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	if periodClaim.Replay != nil {
		if err := ledger.CompleteIdempotency(ctx, ledgerTx, ScopeClosePeriod, key, periodClaim.Replay.Status, periodClaim.Replay.Body); err != nil {
			return ClosePeriodResult{}, fmt.Errorf("liquidity: complete %s: %w", ScopeClosePeriod, err)
		}
		result, err := replayResult[ClosePeriodResult](periodClaim)
		if err != nil {
			return ClosePeriodResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	parentPool, err := pool.LockPool(ctx, tx, poolID)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	if parentPool.Currency != currency || parentPool.Scale != input.Scale {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: pool currency/scale %s/%d does not match %s/%d",
			ErrInvalidInput, parentPool.Currency, parentPool.Scale, currency, input.Scale,
		)
	}
	poolLedger, err := ledger.LockPoolLedger(ctx, ledgerTx, poolID)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	if poolLedger.OpenPeriod != input.Period {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: pool %s open period is %d, cannot close %d",
			ErrPeriodNotOpen, poolID, poolLedger.OpenPeriod, input.Period,
		)
	}
	if poolLedger.Currency != currency || poolLedger.Scale != input.Scale {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: ledger pool unit %s/%d does not match %s/%d",
			ErrInvalidInput, poolLedger.Currency, poolLedger.Scale, currency, input.Scale,
		)
	}

	var reserve Reserve
	hasReserve := false
	reserve, err = scanReserve(liquidityTx.QueryRow(ctx, `
		SELECT `+reserveColumns+`
		FROM reserves
		WHERE pool_id = $1::uuid
		FOR UPDATE`, poolID))
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return ClosePeriodResult{}, fmt.Errorf("liquidity: load reserve: %w", err)
		}
	} else {
		hasReserve = true
		if reserve.Currency != currency || reserve.Scale != input.Scale {
			return ClosePeriodResult{}, fmt.Errorf(
				"%w: reserve currency/scale %s/%d does not match %s/%d",
				ErrInvalidInput, reserve.Currency, reserve.Scale, currency, input.Scale,
			)
		}
	}

	summary, err := ledger.PoolPeriodSummary(ctx, ledgerTx, poolID, input.Period)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	balances, err := ledger.PoolLedgerBalances(ctx, ledgerTx, poolID)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	var persistedBridgeOutstanding int64
	if err := liquidityTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(outstanding_amount), 0)::bigint
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		  AND state IN ('DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')`, poolID).Scan(
		&persistedBridgeOutstanding,
	); err != nil {
		return ClosePeriodResult{}, fmt.Errorf("liquidity: sum bridge outstanding: %w", err)
	}
	persistedReserve := int64(0)
	if hasReserve {
		persistedReserve = reserve.AvailableAmount
	}
	preClosingCash := summary.OpeningCash + summary.CashIn + summary.BridgeDrawn -
		summary.ExitsPaid - summary.ExitWithheldToReserve - summary.BridgeRepaid - summary.BridgeFeesPaid
	if balances.PoolCash != preClosingCash ||
		balances.ReserveBuffer != persistedReserve ||
		balances.BridgePayable != persistedBridgeOutstanding {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: pool_cash ledger %d want %d, reserve ledger %d want %d, bridge ledger %d want %d",
			ErrLedgerDrift,
			balances.PoolCash, preClosingCash,
			balances.ReserveBuffer, persistedReserve,
			balances.BridgePayable, persistedBridgeOutstanding,
		)
	}

	allocations, err := pool.ListPeriodAllocations(ctx, tx, poolID, input.Period)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	drafts := make([]pool.Allocation, 0)
	for _, allocation := range allocations {
		if allocation.State != pool.AllocationStateDraft {
			continue
		}
		if allocation.Plan.Currency != currency || allocation.Plan.Scale != input.Scale {
			return ClosePeriodResult{}, fmt.Errorf(
				"%w: allocation %s currency/scale %s/%d does not match %s/%d",
				ErrInvalidInput, allocation.ID, allocation.Plan.Currency, allocation.Plan.Scale,
				currency, input.Scale,
			)
		}
		drafts = append(drafts, allocation)
	}

	result := ClosePeriodResult{
		PoolID:                poolID,
		Period:                input.Period,
		Currency:              currency,
		Scale:                 input.Scale,
		PolicyVersion:         policyVersion,
		OpeningCash:           summary.OpeningCash,
		CashIn:                summary.CashIn,
		ExitsPaid:             summary.ExitsPaid,
		ExitWithheldToReserve: summary.ExitWithheldToReserve,
		Funded:                make([]pool.Allocation, 0),
		Rebalanced:            make([]pool.Allocation, 0),
		Slipped:               make([]pool.Allocation, 0),
		Held:                  make([]pool.Allocation, 0),
		SlipEvents:            make([]SlipEvent, 0),
		BridgeTranches:        make([]BridgeTranche, 0),
	}
	cash := preClosingCash
	var (
		reserveUsed     int64
		reserveRefilled int64
		bridgeDrawn     = summary.BridgeDrawn
		bridgeRepaid    = summary.BridgeRepaid
		bridgeFeesPaid  = summary.BridgeFeesPaid
		payouts         int64
	)

	repayable, err := listRepayableTranches(ctx, liquidityTx, poolID)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	for _, tranche := range repayable {
		if cash == 0 {
			break
		}
		updated := tranche
		changed := false
		if updated.FeePaid < updated.FeeAmount {
			pay := minInt64(cash, updated.FeeAmount-updated.FeePaid)
			updated, err = payBridgeFee(ctx, liquidityTx, updated, pay, policyVersion)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			if err := postCloseLedger(ctx, ledgerTx, key, "fee:"+updated.ID, poolID,
				ledger.KindBridgeFee, ReasonCodeBridgeRepayment,
				"Bridge fee payment "+updated.ID,
				[]ledger.PostingInput{
					{AccountCode: "bridge_fee_expense", Debit: pay},
					{AccountCode: "pool_cash", Credit: pay},
				}); err != nil {
				return ClosePeriodResult{}, err
			}
			cash -= pay
			bridgeFeesPaid, err = safeAdd("bridge_fees_paid", bridgeFeesPaid, pay)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			changed = true
		}
		if cash > 0 && updated.OutstandingAmount > 0 && trancheStateIsDrawn(updated.State) {
			repay := minInt64(cash, updated.OutstandingAmount)
			updated, err = applyTrancheRepayment(ctx, liquidityTx, updated, repay, policyVersion)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			if err := postCloseLedger(ctx, ledgerTx, key, "repay:"+updated.ID, poolID,
				ledger.KindBridgeRepayment, ReasonCodeBridgeRepayment,
				"Bridge principal repayment "+updated.ID,
				[]ledger.PostingInput{
					{AccountCode: "bridge_payable", Debit: repay},
					{AccountCode: "pool_cash", Credit: repay},
				}); err != nil {
				return ClosePeriodResult{}, err
			}
			cash -= repay
			bridgeRepaid, err = safeAdd("bridge_repaid", bridgeRepaid, repay)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			changed = true
		}
		if changed {
			result.BridgeTranches = append(result.BridgeTranches, updated)
		}
	}

	onHold, err := pool.ListOnHoldAllocations(ctx, tx, poolID, input.Period)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	for _, allocation := range onHold {
		amount := allocation.Plan.Amount
		if cash < amount {
			continue
		}
		updated, err := pool.UpdateAllocation(ctx, tx, pool.UpdateAllocationInput{
			AllocationID:  allocation.ID,
			FundingMix:    pool.FundingMix{Cash: amount},
			State:         pool.AllocationStateFundedByReserve,
			ReasonCode:    ReasonCodeFundedByReserve,
			PolicyVersion: policyVersion,
			Conditions: appendAllocationCondition(
				allocation.Plan.Conditions,
				ReasonCodeFundedByReserve,
				true,
				"rebalanced_from_on_hold",
			),
		})
		if err != nil {
			return ClosePeriodResult{}, err
		}
		if err := postCloseLedger(ctx, ledgerTx, key, "payout:"+allocation.ID, poolID,
			ledger.KindAllocationPayout, ReasonCodeFundedByReserve,
			"Allocation payout "+allocation.ID,
			[]ledger.PostingInput{
				{AccountCode: "participant_savings", Debit: amount},
				{AccountCode: "pool_cash", Credit: amount},
			}); err != nil {
			return ClosePeriodResult{}, err
		}
		cash -= amount
		payouts, err = safeAdd("payouts", payouts, amount)
		if err != nil {
			return ClosePeriodResult{}, err
		}
		result.Rebalanced = append(result.Rebalanced, updated)
	}

	slipsUsed := int32(0)
	for _, allocation := range drafts {
		amount := allocation.Plan.Amount
		cashUse := minInt64(cash, amount)
		remaining := amount - cashUse
		reserveUse := int64(0)
		if remaining > 0 && hasReserve {
			reserveUse = minInt64(reserve.AvailableAmount, remaining)
			remaining -= reserveUse
		}
		bridgeUse := int64(0)
		var drawnTranche *BridgeTranche
		if remaining > 0 {
			facility, found, err := selectBridgeFacility(
				ctx, liquidityTx, poolID, currency, input.Scale,
				facilityID, input.MaxBridgeFeeBps, remaining,
			)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			if found {
				tranche, err := openTrancheCore(
					ctx, liquidityTx, facility, poolID, currency, input.Scale,
					remaining, bridgeDueOn, policyVersion,
				)
				if err != nil {
					return ClosePeriodResult{}, err
				}
				drawn, err := drawTrancheCore(ctx, liquidityTx, tranche.ID)
				if err != nil {
					return ClosePeriodResult{}, err
				}
				if err := postCloseLedger(ctx, ledgerTx, key, "draw:"+drawn.ID, poolID,
					ledger.KindBridgeDraw, ReasonCodeFundedByHybridBridge,
					"Bridge tranche draw "+drawn.ID,
					[]ledger.PostingInput{
						{AccountCode: "pool_cash", Debit: remaining},
						{AccountCode: "bridge_payable", Credit: remaining},
					}); err != nil {
					return ClosePeriodResult{}, err
				}
				bridgeUse = remaining
				remaining = 0
				drawnTranche = &drawn
			}
		}

		if remaining == 0 {
			cash -= cashUse
			if reserveUse > 0 {
				reserve.AvailableAmount -= reserveUse
				reserveUsed, err = safeAdd("reserve_used", reserveUsed, reserveUse)
				if err != nil {
					return ClosePeriodResult{}, err
				}
			}
			if bridgeUse > 0 {
				bridgeDrawn, err = safeAdd("bridge_drawn", bridgeDrawn, bridgeUse)
				if err != nil {
					return ClosePeriodResult{}, err
				}
				result.BridgeTranches = append(result.BridgeTranches, *drawnTranche)
			}
			state := pool.AllocationStateFundedByReserve
			reason := ReasonCodeFundedByReserve
			if bridgeUse > 0 {
				state = pool.AllocationStateFundedByHybridBridge
				reason = ReasonCodeFundedByHybridBridge
			}
			detail := fmt.Sprintf("cash=%d,reserve=%d,bridge=%d", cashUse, reserveUse, bridgeUse)
			updated, err := pool.UpdateAllocation(ctx, tx, pool.UpdateAllocationInput{
				AllocationID: allocation.ID,
				FundingMix: pool.FundingMix{
					Cash:    cashUse,
					Reserve: reserveUse,
					Bridge:  bridgeUse,
				},
				State:         state,
				ReasonCode:    reason,
				PolicyVersion: policyVersion,
				Conditions:    appendAllocationCondition(allocation.Plan.Conditions, reason, true, detail),
			})
			if err != nil {
				return ClosePeriodResult{}, err
			}
			if err := postCloseLedger(ctx, ledgerTx, key, "payout:"+allocation.ID, poolID,
				ledger.KindAllocationPayout, reason,
				"Allocation payout "+allocation.ID,
				[]ledger.PostingInput{
					{AccountCode: "participant_savings", Debit: amount},
					{AccountCode: "pool_cash", Credit: amount},
				}); err != nil {
				return ClosePeriodResult{}, err
			}
			payouts, err = safeAdd("payouts", payouts, amount)
			if err != nil {
				return ClosePeriodResult{}, err
			}
			result.Funded = append(result.Funded, updated)
			continue
		}

		canSlip := input.MaxSlipCount == 0 || slipsUsed < input.MaxSlipCount
		if canSlip {
			toPeriod := allocation.Plan.Period + input.SlipDeltaPeriods
			event, err := insertSlipEvent(ctx, liquidityTx, SlipEvent{
				AllocationID:  allocation.ID,
				PoolID:        poolID,
				QuotaID:       allocation.QuotaID,
				FromPeriod:    allocation.Plan.Period,
				ToPeriod:      toPeriod,
				SlippedAmount: amount,
				Currency:      currency,
				Scale:         input.Scale,
				ReasonCode:    ReasonCodeSlippedRescheduled,
				PolicyVersion: policyVersion,
			})
			if err != nil {
				return ClosePeriodResult{}, err
			}
			updated, err := pool.UpdateAllocation(ctx, tx, pool.UpdateAllocationInput{
				AllocationID:  allocation.ID,
				FundingMix:    pool.FundingMix{Slipped: amount},
				State:         pool.AllocationStateSlippedRescheduled,
				ReasonCode:    ReasonCodeSlippedRescheduled,
				PolicyVersion: policyVersion,
				Conditions: appendAllocationCondition(
					allocation.Plan.Conditions,
					ReasonCodeSlippedRescheduled,
					true,
					fmt.Sprintf("from_period=%d,to_period=%d", allocation.Plan.Period, toPeriod),
				),
			})
			if err != nil {
				return ClosePeriodResult{}, err
			}
			if _, err := pool.RescheduleQuotaPeriod(ctx, tx, allocation.QuotaID, toPeriod); err != nil {
				return ClosePeriodResult{}, err
			}
			slipsUsed++
			result.Slipped = append(result.Slipped, updated)
			result.SlipEvents = append(result.SlipEvents, event)
			continue
		}

		updated, err := pool.UpdateAllocation(ctx, tx, pool.UpdateAllocationInput{
			AllocationID:  allocation.ID,
			FundingMix:    pool.FundingMix{Hold: amount},
			State:         pool.AllocationStateOnHold,
			ReasonCode:    ReasonCodeOnHold,
			PolicyVersion: policyVersion,
			Conditions: appendAllocationCondition(
				allocation.Plan.Conditions,
				ReasonCodeOnHold,
				false,
				"slip_limit_reached",
			),
		})
		if err != nil {
			return ClosePeriodResult{}, err
		}
		result.Held = append(result.Held, updated)
	}

	if hasReserve && reserve.AvailableAmount < reserve.TargetAmount && cash > 0 {
		refill := minInt64(cash, reserve.TargetAmount-reserve.AvailableAmount)
		reserve.AvailableAmount += refill
		cash -= refill
		reserveRefilled = refill
	}
	if hasReserve && (reserveUsed > 0 || reserveRefilled > 0) {
		if _, err := liquidityTx.Exec(ctx, `
			UPDATE reserves
			SET available_amount = $2, updated_at = now()
			WHERE id = $1::uuid`, reserve.ID, reserve.AvailableAmount); err != nil {
			return ClosePeriodResult{}, fmt.Errorf("liquidity: update reserve balance: %w", err)
		}
	}
	if reserveUsed > 0 {
		if err := postCloseLedger(ctx, ledgerTx, key, "reserve-use", poolID,
			ledger.KindReserveUse, ReasonCodeFundedByReserve,
			"Reserve buffer used in period close",
			[]ledger.PostingInput{
				{AccountCode: "pool_cash", Debit: reserveUsed},
				{AccountCode: "reserve_buffer", Credit: reserveUsed},
			}); err != nil {
			return ClosePeriodResult{}, err
		}
	}
	if reserveRefilled > 0 {
		if err := postCloseLedger(ctx, ledgerTx, key, "reserve-refill", poolID,
			ledger.KindReserveRefill, ReasonCodeFundedByReserve,
			"Reserve buffer refill in period close",
			[]ledger.PostingInput{
				{AccountCode: "reserve_buffer", Debit: reserveRefilled},
				{AccountCode: "pool_cash", Credit: reserveRefilled},
			}); err != nil {
			return ClosePeriodResult{}, err
		}
	}

	report, err := CheckConservation(ConservationInput{
		PoolID:                poolID,
		Period:                input.Period,
		Currency:              currency,
		Scale:                 input.Scale,
		OpeningCash:           summary.OpeningCash,
		CashIn:                summary.CashIn,
		ReserveUsed:           reserveUsed,
		BridgeDrawn:           bridgeDrawn,
		ExitsPaid:             summary.ExitsPaid,
		ExitWithheldToReserve: summary.ExitWithheldToReserve,
		Payouts:               payouts,
		BridgeRepaid:          bridgeRepaid,
		BridgeFeesPaid:        bridgeFeesPaid,
		ReserveRefilled:       reserveRefilled,
		ClosingCash:           cash,
	})
	if err != nil {
		return ClosePeriodResult{}, err
	}
	postBalances, err := ledger.PoolLedgerBalances(ctx, ledgerTx, poolID)
	if err != nil {
		return ClosePeriodResult{}, err
	}
	var postBridgeOutstanding int64
	if err := liquidityTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(outstanding_amount), 0)::bigint
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		  AND state IN ('DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED')`, poolID).Scan(
		&postBridgeOutstanding,
	); err != nil {
		return ClosePeriodResult{}, fmt.Errorf("liquidity: sum bridge outstanding: %w", err)
	}
	postReserve := int64(0)
	if hasReserve {
		postReserve = reserve.AvailableAmount
	}
	if postBalances.PoolCash != cash ||
		postBalances.ReserveBuffer != postReserve ||
		postBalances.BridgePayable != postBridgeOutstanding {
		return ClosePeriodResult{}, fmt.Errorf(
			"%w: after close pool_cash ledger %d want %d, reserve ledger %d want %d, bridge ledger %d want %d",
			ErrLedgerDrift,
			postBalances.PoolCash, cash,
			postBalances.ReserveBuffer, postReserve,
			postBalances.BridgePayable, postBridgeOutstanding,
		)
	}
	if err := ledger.AdvancePoolPeriod(ctx, ledgerTx, poolID, input.Period); err != nil {
		return ClosePeriodResult{}, err
	}
	result.ReserveUsed = reserveUsed
	result.ReserveRefilled = reserveRefilled
	result.BridgeDrawn = bridgeDrawn
	result.BridgeRepaid = bridgeRepaid
	result.BridgeFeesPaid = bridgeFeesPaid
	result.Payouts = payouts
	result.ClosingCash = cash
	result.Conservation = report
	if err := completeCommand(ctx, ledgerTx, ScopeClosePeriod, key, statusOK, result); err != nil {
		return ClosePeriodResult{}, err
	}
	if err := completeCommand(ctx, ledgerTx, scopeClosePeriodPeriod, periodKey, statusOK, result); err != nil {
		return ClosePeriodResult{}, err
	}
	return result, nil
}

func postCloseLedger(
	ctx context.Context,
	ledgerTx *database.ModuleTx,
	outerKey, suffix, poolID, kind, reasonCode, description string,
	postings []ledger.PostingInput,
) error {
	scope := "liquidity.close_period.ledger"
	key := outerKey + ":" + suffix
	sum := sha256.Sum256([]byte(scope + ":" + key))
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return fmt.Errorf("liquidity: claim close ledger posting %s: %w", suffix, err)
	}
	if claim.Replay != nil {
		return fmt.Errorf("liquidity: unexpected replayed close ledger posting %s", suffix)
	}
	poolLedger, err := ledger.LockPoolLedger(ctx, ledgerTx, poolID)
	if err != nil {
		return err
	}
	posted, err := ledger.PostPoolTransactionInCommand(ctx, ledgerTx, scope, key, poolID, kind, ledger.TransactionInput{
		Description: description,
		Currency:    poolLedger.Currency,
		Scale:       poolLedger.Scale,
		ReasonCode:  reasonCode,
		Postings:    postings,
	})
	if err != nil {
		return err
	}
	body, err := json.Marshal(posted)
	if err != nil {
		return fmt.Errorf("liquidity: encode close ledger posting: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, 201, body); err != nil {
		return fmt.Errorf("liquidity: complete close ledger posting: %w", err)
	}
	return nil
}

func listRepayableTranches(ctx context.Context, liquidityTx *database.ModuleTx, poolID string) ([]BridgeTranche, error) {
	rows, err := liquidityTx.Query(ctx, `
		SELECT `+trancheColumns+`
		FROM bridge_tranches
		WHERE pool_id = $1::uuid
		  AND state IN ('DRAWN', 'PARTIALLY_REPAID', 'OVERDUE_ESCALATED', 'REPAID')
		  AND (outstanding_amount > 0 OR fee_paid < fee_amount)
		ORDER BY
			CASE state
				WHEN 'OVERDUE_ESCALATED' THEN 0
				WHEN 'PARTIALLY_REPAID' THEN 1
				WHEN 'DRAWN' THEN 2
				ELSE 3
			END,
			opened_at NULLS FIRST,
			created_at,
			id
		FOR UPDATE`, poolID)
	if err != nil {
		return nil, fmt.Errorf("liquidity: list repayable tranches: %w", err)
	}
	defer rows.Close()
	tranches := make([]BridgeTranche, 0)
	for rows.Next() {
		tranche, err := scanBridgeTranche(rows)
		if err != nil {
			return nil, fmt.Errorf("liquidity: scan repayable tranche: %w", err)
		}
		tranches = append(tranches, tranche)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("liquidity: iterate repayable tranches: %w", err)
	}
	return tranches, nil
}

func selectBridgeFacility(
	ctx context.Context,
	liquidityTx *database.ModuleTx,
	poolID, currency string,
	scale int32,
	facilityID string,
	maxFeeBps int32,
	needed int64,
) (BridgeFacility, bool, error) {
	if facilityID != "" {
		facility, err := loadBridgeFacility(ctx, liquidityTx, facilityID, true)
		if err != nil {
			return BridgeFacility{}, false, err
		}
		if facility.Status != BridgeFacilityStatusActive {
			return BridgeFacility{}, false, fmt.Errorf(
				"%w: facility %s is %s", ErrBridgeFacilityNotActive, facility.ID, facility.Status,
			)
		}
		if facility.Currency != currency || facility.Scale != scale {
			return BridgeFacility{}, false, fmt.Errorf(
				"%w: currency/scale %s/%d does not match facility %s/%d",
				ErrInvalidInput, currency, scale, facility.Currency, facility.Scale,
			)
		}
		if facility.FeeBps > maxFeeBps {
			return BridgeFacility{}, false, nil
		}
		remaining, err := bridgeFacilityRemaining(ctx, liquidityTx, facility)
		if err != nil {
			return BridgeFacility{}, false, err
		}
		if remaining < needed {
			return BridgeFacility{}, false, nil
		}
		return facility, true, nil
	}

	rows, err := liquidityTx.Query(ctx, `
		SELECT id::text
		FROM bridge_facilities
		WHERE status = 'ACTIVE'
		  AND currency = $1
		  AND amount_scale = $2
		  AND fee_bps <= $3
		ORDER BY fee_bps, code, id`, currency, scale, maxFeeBps)
	if err != nil {
		return BridgeFacility{}, false, fmt.Errorf("liquidity: list bridge facilities: %w", err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return BridgeFacility{}, false, fmt.Errorf("liquidity: scan bridge facility id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return BridgeFacility{}, false, fmt.Errorf("liquidity: iterate bridge facilities: %w", err)
	}
	rows.Close()

	for _, id := range ids {
		facility, err := loadBridgeFacility(ctx, liquidityTx, id, true)
		if err != nil {
			return BridgeFacility{}, false, err
		}
		if facility.Status != BridgeFacilityStatusActive {
			continue
		}
		remaining, err := bridgeFacilityRemaining(ctx, liquidityTx, facility)
		if err != nil {
			return BridgeFacility{}, false, err
		}
		if remaining >= needed {
			return facility, true, nil
		}
	}
	return BridgeFacility{}, false, nil
}

func bridgeFacilityRemaining(ctx context.Context, liquidityTx *database.ModuleTx, facility BridgeFacility) (int64, error) {
	committed, err := committedBridgePrincipal(ctx, liquidityTx, facility.ID)
	if err != nil {
		return 0, err
	}
	if committed >= facility.CapAmount {
		return 0, nil
	}
	return facility.CapAmount - committed, nil
}

func trancheStateIsDrawn(state string) bool {
	switch state {
	case BridgeTrancheStateDrawn, BridgeTrancheStatePartiallyRepaid, BridgeTrancheStateOverdueEscalated:
		return true
	default:
		return false
	}
}

func appendAllocationCondition(
	existing []pool.AllocationCondition,
	code string,
	satisfied bool,
	detail string,
) []pool.AllocationCondition {
	conditions := make([]pool.AllocationCondition, 0, len(existing)+1)
	conditions = append(conditions, existing...)
	conditions = append(conditions, pool.AllocationCondition{
		Code:      code,
		Satisfied: satisfied,
		Detail:    detail,
	})
	return conditions
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func safeAdd(label string, a, b int64) (int64, error) {
	if b < 0 || a < 0 {
		return 0, fmt.Errorf("%w: %s must not be negative", ErrInvalidInput, label)
	}
	if a > math.MaxInt64-b {
		return 0, fmt.Errorf("%w: %s overflows int64", ErrInvalidInput, label)
	}
	return a + b, nil
}
