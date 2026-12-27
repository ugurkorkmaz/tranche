package liquidity_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestCheckConservation(t *testing.T) {
	balanced := liquidity.ConservationInput{
		PoolID:          testPoolA,
		Period:          3,
		Currency:        "TRY",
		Scale:           2,
		OpeningCash:     100,
		CashIn:          50,
		ReserveUsed:     20,
		BridgeDrawn:     30,
		ExitsPaid:       10,
		Payouts:         120,
		BridgeRepaid:    20,
		BridgeFeesPaid:  5,
		ReserveRefilled: 15,
		ClosingCash:     30,
	}
	report, err := liquidity.CheckConservation(balanced)
	if err != nil {
		t.Fatalf("balanced conservation: %v", err)
	}
	if !report.Balanced || report.Difference != 0 || report.Payouts != 120 ||
		report.BridgeDrawn != 30 || report.BridgeRepaid != 20 ||
		report.BridgeFeesPaid != 5 || report.ExitsPaid != 10 {
		t.Errorf("balanced report = %+v", report)
	}

	drifted := balanced
	drifted.ClosingCash = 31
	report, err = liquidity.CheckConservation(drifted)
	if !errors.Is(err, liquidity.ErrConservationDrift) {
		t.Fatalf("drift error = %v, want ErrConservationDrift", err)
	}
	if report.Balanced || report.Difference != -1 {
		t.Errorf("drift report = %+v, want balanced=false difference=-1", report)
	}

	negative := balanced
	negative.Payouts = -1
	if _, err := liquidity.CheckConservation(negative); !errors.Is(err, liquidity.ErrInvalidInput) {
		t.Fatalf("negative input error = %v, want ErrInvalidInput", err)
	}
	badCurrency := balanced
	badCurrency.Currency = "try"
	if _, err := liquidity.CheckConservation(badCurrency); !errors.Is(err, liquidity.ErrInvalidInput) {
		t.Fatalf("bad currency error = %v, want ErrInvalidInput", err)
	}
}

func TestClosePeriodWaterfallOrder(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	parentPool := createWaterfallPool(t, ctx, db, "WF-ORDER")
	for i := 1; i <= 4; i++ {
		quota := createWaterfallQuota(t, ctx, db, parentPool.ID, fmt.Sprintf("QO-%d", i), 3)
		createWaterfallAllocation(t, ctx, db, quota, 3, 1000, fmt.Sprintf("order-%d", i))
	}
	configureWaterfallReserve(t, ctx, db, parentPool.ID, 2000, 200)
	facility := createWaterfallFacility(t, ctx, db, "BR-ORDER", 500, 100)
	advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)
	recordWaterfallPayment(t, ctx, db, parentPool.ID, 300, "order")

	input := liquidity.ClosePeriodInput{
		IdempotencyKey:   "close-order-1",
		PoolID:           parentPool.ID,
		Period:           3,
		Currency:         "TRY",
		Scale:            2,
		PolicyVersion:    "close-v1",
		SlipDeltaPeriods: 1,
		MaxSlipCount:     2,
		MaxBridgeFeeBps:  1000,
	}
	var result liquidity.ClosePeriodResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.ClosePeriod(ctx, tx, input)
		return err
	})
	if err != nil {
		t.Fatalf("close period: %v", err)
	}

	if len(result.Funded) != 1 || len(result.Slipped) != 2 ||
		len(result.Held) != 1 || len(result.SlipEvents) != 2 ||
		len(result.BridgeTranches) != 1 {
		t.Fatalf(
			"waterfall counts funded=%d slipped=%d held=%d slip_events=%d tranches=%d, want 1/2/1/2/1",
			len(result.Funded), len(result.Slipped), len(result.Held),
			len(result.SlipEvents), len(result.BridgeTranches),
		)
	}
	funded := result.Funded[0]
	if funded.State != pool.AllocationStateFundedByHybridBridge ||
		funded.Plan.ReasonCode != liquidity.ReasonCodeFundedByHybridBridge ||
		funded.Plan.PolicyVersion != "close-v1" ||
		funded.Plan.FundingMix.Cash != 300 ||
		funded.Plan.FundingMix.Reserve != 200 ||
		funded.Plan.FundingMix.Bridge != 500 ||
		funded.Plan.FundingMix.Slipped != 0 || funded.Plan.FundingMix.Hold != 0 {
		t.Errorf("funded allocation = %+v", funded)
	}
	if result.ReserveUsed != 200 || result.BridgeDrawn != 500 ||
		result.Payouts != 1000 || result.ClosingCash != 0 ||
		result.ReserveRefilled != 0 || result.BridgeRepaid != 0 || result.BridgeFeesPaid != 0 {
		t.Errorf("waterfall totals = %+v", result)
	}
	tranche := result.BridgeTranches[0]
	if tranche.ID == "" || tranche.FacilityID != facility.ID || tranche.PoolID != parentPool.ID ||
		tranche.PrincipalAmount != 500 || tranche.OutstandingAmount != 500 ||
		tranche.FeeAmount != 5 || tranche.FeePaid != 0 ||
		tranche.State != liquidity.BridgeTrancheStateDrawn ||
		tranche.PolicyVersion != "close-v1" {
		t.Errorf("drawn bridge tranche = %+v", tranche)
	}
	for _, slipped := range result.Slipped {
		if slipped.State != pool.AllocationStateSlippedRescheduled ||
			slipped.Plan.ReasonCode != liquidity.ReasonCodeSlippedRescheduled ||
			slipped.Plan.PolicyVersion != "close-v1" ||
			slipped.Plan.FundingMix.Slipped != 1000 ||
			slipped.Plan.FundingMix.Cash != 0 || slipped.Plan.FundingMix.Hold != 0 {
			t.Errorf("slipped allocation = %+v", slipped)
		}
		quota := mustGetWaterfallQuota(t, ctx, db, slipped.QuotaID)
		if quota.TargetPeriod != 4 || quota.State != pool.QuotaStateRescheduled {
			t.Errorf("slipped quota = %+v, want target_period 4 and RESCHEDULED", quota)
		}
	}
	for _, slip := range result.SlipEvents {
		if slip.FromPeriod != 3 || slip.ToPeriod != 4 || slip.SlippedAmount != 1000 ||
			slip.Currency != "TRY" || slip.Scale != 2 ||
			slip.ReasonCode != liquidity.ReasonCodeSlippedRescheduled ||
			slip.PolicyVersion != "close-v1" {
			t.Errorf("slip event = %+v", slip)
		}
	}
	held := result.Held[0]
	if held.State != pool.AllocationStateOnHold ||
		held.Plan.ReasonCode != liquidity.ReasonCodeOnHold ||
		held.Plan.PolicyVersion != "close-v1" ||
		held.Plan.FundingMix.Hold != 1000 || held.Plan.FundingMix.Cash != 0 {
		t.Errorf("held allocation = %+v", held)
	}
	heldQuota := mustGetWaterfallQuota(t, ctx, db, held.QuotaID)
	if heldQuota.TargetPeriod != 3 || heldQuota.State != pool.QuotaStateActive {
		t.Errorf("held quota = %+v, want target_period 3 and ACTIVE", heldQuota)
	}
	if !result.Conservation.Balanced || result.Conservation.Difference != 0 ||
		result.Conservation.ReserveUsed != 200 || result.Conservation.BridgeDrawn != 500 ||
		result.Conservation.Payouts != 1000 || result.Conservation.CashIn != 300 {
		t.Errorf("conservation = %+v", result.Conservation)
	}
	reserve := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
	if reserve.AvailableAmount != 0 || reserve.TargetAmount != 2000 {
		t.Errorf("reserve after waterfall = %+v", reserve)
	}
	assertLiquidityCount(t, ctx, db, "period 3 slip events", 2,
		`SELECT count(*) FROM liquidity.slip_events WHERE pool_id = $1::uuid`, parentPool.ID)
	assertLiquidityCount(t, ctx, db, "period 3 bridge tranches", 1,
		`SELECT count(*) FROM liquidity.bridge_tranches WHERE pool_id = $1::uuid`, parentPool.ID)

	var replay liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = liquidity.ClosePeriod(ctx, tx, input)
		return err
	})
	if err != nil {
		t.Fatalf("replay close period: %v", err)
	}
	if !replay.Replayed || replay.Payouts != result.Payouts ||
		len(replay.Funded) != 1 || len(replay.Slipped) != 2 || len(replay.Held) != 1 {
		t.Errorf("close replay = %+v", replay)
	}
	assertLiquidityCount(t, ctx, db, "slip events after replay", 2,
		`SELECT count(*) FROM liquidity.slip_events WHERE pool_id = $1::uuid`, parentPool.ID)
	assertLiquidityCount(t, ctx, db, "tranches after replay", 1,
		`SELECT count(*) FROM liquidity.bridge_tranches WHERE pool_id = $1::uuid`, parentPool.ID)

	conflicting := input
	conflicting.MaxSlipCount = 1
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ClosePeriod(ctx, tx, conflicting)
		return err
	})
	if !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting close error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestClosePeriodCrossKeyIdempotency(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	closePeriod := func(t *testing.T, input liquidity.ClosePeriodInput) (liquidity.ClosePeriodResult, error) {
		t.Helper()
		var result liquidity.ClosePeriodResult
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = liquidity.ClosePeriod(ctx, tx, input)
			return err
		})
		return result, err
	}

	t.Run("same payload with another key replays without reapplying cash", func(t *testing.T) {
		parentPool := createWaterfallPool(t, ctx, db, "WF-CROSS-SAME")
		quota := createWaterfallQuota(t, ctx, db, parentPool.ID, "QCS-1", 3)
		allocation := createWaterfallAllocation(t, ctx, db, quota, 3, 600, "cross-same")
		configureWaterfallReserve(t, ctx, db, parentPool.ID, 2000, 0)
		advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)
		recordWaterfallPayment(t, ctx, db, parentPool.ID, 1000, "cross-same")

		base := liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-cross-same-1",
			PoolID:           parentPool.ID,
			Period:           3,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-v1",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  1000,
		}
		first, err := closePeriod(t, base)
		if err != nil {
			t.Fatalf("first close: %v", err)
		}
		if first.Replayed || first.Payouts != 600 || first.ReserveRefilled != 400 {
			t.Fatalf("first close = %+v, want payouts 600 and reserve refill 400", first)
		}

		secondInput := base
		secondInput.IdempotencyKey = "close-cross-same-2"
		second, err := closePeriod(t, secondInput)
		if err != nil {
			t.Fatalf("replay close with different key: %v", err)
		}
		if !second.Replayed || second.Payouts != first.Payouts ||
			second.ReserveRefilled != first.ReserveRefilled ||
			second.ClosingCash != first.ClosingCash ||
			len(second.Funded) != len(first.Funded) {
			t.Errorf("cross-key replay = %+v, want replay of %+v", second, first)
		}
		reserve := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
		if reserve.AvailableAmount != 400 {
			t.Errorf("reserve available after replay = %d, want 400 (cash applied once)", reserve.AvailableAmount)
		}
		funded := mustGetWaterfallAllocation(t, ctx, db, allocation.ID)
		if funded.State != pool.AllocationStateFundedByReserve ||
			funded.Plan.FundingMix.Cash != 600 || funded.Plan.FundingMix.Reserve != 0 {
			t.Errorf("allocation after replay = %+v", funded)
		}
		assertLiquidityCount(t, ctx, db, "cross-key close idempotency rows", 2,
			`SELECT count(*) FROM ledger.idempotency_keys
			WHERE scope = $1 AND idempotency_key LIKE 'close-cross-same-%'`,
			liquidity.ScopeClosePeriod)

		reusedKey := base
		reusedKey.Period = 4
		if _, err := closePeriod(t, reusedKey); !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Errorf("caller key reused for different period error = %v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("different payload with another key conflicts without applying cash", func(t *testing.T) {
		parentPool := createWaterfallPool(t, ctx, db, "WF-CROSS-DIFF")
		quota := createWaterfallQuota(t, ctx, db, parentPool.ID, "QCD-1", 3)
		allocation := createWaterfallAllocation(t, ctx, db, quota, 3, 600, "cross-diff")
		configureWaterfallReserve(t, ctx, db, parentPool.ID, 2000, 0)
		advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)
		recordWaterfallPayment(t, ctx, db, parentPool.ID, 1000, "cross-diff")

		base := liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-cross-diff-1",
			PoolID:           parentPool.ID,
			Period:           3,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-v1",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  1000,
		}
		first, err := closePeriod(t, base)
		if err != nil {
			t.Fatalf("first close: %v", err)
		}
		if first.Replayed || first.Payouts != 600 || first.ReserveRefilled != 400 {
			t.Fatalf("first close = %+v, want payouts 600 and reserve refill 400", first)
		}

		conflicting := base
		conflicting.IdempotencyKey = "close-cross-diff-2"
		conflicting.MaxSlipCount = 1
		if _, err := closePeriod(t, conflicting); !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("different payload cross-key error = %v, want ErrIdempotencyConflict", err)
		}
		reserve := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
		if reserve.AvailableAmount != 400 {
			t.Errorf("reserve available after conflict = %d, want 400 (cash applied once)", reserve.AvailableAmount)
		}
		funded := mustGetWaterfallAllocation(t, ctx, db, allocation.ID)
		if funded.State != pool.AllocationStateFundedByReserve ||
			funded.Plan.FundingMix.Cash != 600 || funded.Plan.FundingMix.Reserve != 0 {
			t.Errorf("allocation after conflict = %+v", funded)
		}
		assertLiquidityCount(t, ctx, db, "conflicting caller key rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeClosePeriod, "close-cross-diff-2")
	})
}

func TestClosePeriodInternalFundingAndReserveRefill(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	parentPool := createWaterfallPool(t, ctx, db, "WF-INTERNAL")
	quota := createWaterfallQuota(t, ctx, db, parentPool.ID, "QI-1", 3)
	allocation := createWaterfallAllocation(t, ctx, db, quota, 3, 1000, "internal-1")
	seedWaterfallOpeningCash(t, ctx, db, parentPool.ID, 2000)
	advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)
	configureWaterfallReserve(t, ctx, db, parentPool.ID, 5000, 0)
	recordWaterfallPayment(t, ctx, db, parentPool.ID, 1000, "internal")
	settleWaterfallExit(t, ctx, db, parentPool.ID, 500, "internal")

	input := liquidity.ClosePeriodInput{
		IdempotencyKey:   "close-internal-1",
		PoolID:           parentPool.ID,
		Period:           3,
		Currency:         "TRY",
		Scale:            2,
		PolicyVersion:    "close-internal",
		SlipDeltaPeriods: 1,
		MaxSlipCount:     0,
		MaxBridgeFeeBps:  0,
	}
	var result liquidity.ClosePeriodResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.ClosePeriod(ctx, tx, input)
		return err
	})
	if err != nil {
		t.Fatalf("close internal period: %v", err)
	}
	if len(result.Funded) != 1 || len(result.Slipped) != 0 || len(result.Held) != 0 ||
		len(result.BridgeTranches) != 0 || len(result.SlipEvents) != 0 {
		t.Fatalf("internal close result = %+v", result)
	}
	funded := result.Funded[0]
	if funded.ID != allocation.ID || funded.State != pool.AllocationStateFundedByReserve ||
		funded.Plan.ReasonCode != liquidity.ReasonCodeFundedByReserve ||
		funded.Plan.PolicyVersion != "close-internal" ||
		funded.Plan.FundingMix.Cash != 1000 || funded.Plan.FundingMix.Reserve != 0 ||
		funded.Plan.FundingMix.Bridge != 0 {
		t.Errorf("cash-funded allocation = %+v", funded)
	}
	if result.ReserveUsed != 0 || result.ReserveRefilled != 1500 ||
		result.Payouts != 1000 || result.ClosingCash != 0 || result.ExitsPaid != 500 {
		t.Errorf("internal close totals = %+v", result)
	}
	if !result.Conservation.Balanced || result.Conservation.Difference != 0 ||
		result.Conservation.OpeningCash != 2000 || result.Conservation.CashIn != 1000 ||
		result.Conservation.ExitsPaid != 500 || result.Conservation.ReserveRefilled != 1500 {
		t.Errorf("internal conservation = %+v", result.Conservation)
	}
	reserve := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
	if reserve.AvailableAmount != 1500 || reserve.TargetAmount != 5000 {
		t.Errorf("reserve after refill = %+v", reserve)
	}
	loadedQuota := mustGetWaterfallQuota(t, ctx, db, quota.ID)
	if loadedQuota.TargetPeriod != 3 || loadedQuota.State != pool.QuotaStateActive {
		t.Errorf("quota after internal funding = %+v", loadedQuota)
	}
}

func TestClosePeriodRepaymentPriority(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	parentPool := createWaterfallPool(t, ctx, db, "WF-REPAY")
	quota3 := createWaterfallQuota(t, ctx, db, parentPool.ID, "QR-1", 3)
	createWaterfallAllocation(t, ctx, db, quota3, 3, 1000, "repay-p3")
	facility := createWaterfallFacility(t, ctx, db, "BR-REPAY", 1000, 1000)
	advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)

	var first liquidity.ClosePeriodResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-repay-p3",
			PoolID:           parentPool.ID,
			Period:           3,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-p3",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  1000,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close period 3: %v", err)
	}
	if len(first.BridgeTranches) != 1 || first.BridgeDrawn != 1000 ||
		first.Payouts != 1000 || first.ClosingCash != 0 {
		t.Fatalf("period 3 close = %+v", first)
	}
	oldTranche := first.BridgeTranches[0]
	if oldTranche.State != liquidity.BridgeTrancheStateDrawn ||
		oldTranche.FacilityID != facility.ID ||
		oldTranche.OutstandingAmount != 1000 || oldTranche.FeeAmount != 100 ||
		oldTranche.FeePaid != 0 {
		t.Fatalf("old tranche after draw = %+v", oldTranche)
	}

	quota4 := createWaterfallQuota(t, ctx, db, parentPool.ID, "QR-2", 4)
	createWaterfallAllocation(t, ctx, db, quota4, 4, 1000, "repay-p4")
	recordWaterfallPayment(t, ctx, db, parentPool.ID, 1200, "repay-p4")
	var second liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		second, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-repay-p4",
			PoolID:           parentPool.ID,
			Period:           4,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-p4",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  1000,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close period 4: %v", err)
	}
	if second.BridgeRepaid != 1000 || second.BridgeFeesPaid != 100 ||
		second.BridgeDrawn != 900 || second.Payouts != 1000 || second.ClosingCash != 0 {
		t.Errorf("period 4 repayment totals = %+v", second)
	}
	if len(second.BridgeTranches) != 2 {
		t.Fatalf("period 4 touched tranches = %d, want 2", len(second.BridgeTranches))
	}
	var repaidTranche, newTranche liquidity.BridgeTranche
	for _, tranche := range second.BridgeTranches {
		if tranche.ID == oldTranche.ID {
			repaidTranche = tranche
		} else {
			newTranche = tranche
		}
	}
	if repaidTranche.State != liquidity.BridgeTrancheStateRepaid ||
		repaidTranche.OutstandingAmount != 0 || repaidTranche.FeePaid != 100 ||
		repaidTranche.RepaidAt == nil {
		t.Errorf("repaid old tranche = %+v", repaidTranche)
	}
	if newTranche.ID == "" || newTranche.State != liquidity.BridgeTrancheStateDrawn ||
		newTranche.PrincipalAmount != 900 || newTranche.OutstandingAmount != 900 ||
		newTranche.FeeAmount != 90 || newTranche.FeePaid != 0 {
		t.Errorf("new tranche for remaining delivery = %+v", newTranche)
	}
	if len(second.Funded) != 1 ||
		second.Funded[0].Plan.FundingMix.Cash != 100 ||
		second.Funded[0].Plan.FundingMix.Bridge != 900 ||
		second.Funded[0].State != pool.AllocationStateFundedByHybridBridge {
		t.Errorf("period 4 funded allocation = %+v", second.Funded)
	}
	if !second.Conservation.Balanced || second.Conservation.Difference != 0 ||
		second.Conservation.CashIn != 1200 || second.Conservation.BridgeDrawn != 900 ||
		second.Conservation.BridgeRepaid != 1000 || second.Conservation.BridgeFeesPaid != 100 ||
		second.Conservation.Payouts != 1000 {
		t.Errorf("period 4 conservation = %+v", second.Conservation)
	}
	storedOld := mustGetWaterfallTranche(t, ctx, db, oldTranche.ID)
	if storedOld.State != liquidity.BridgeTrancheStateRepaid || storedOld.FeePaid != 100 {
		t.Errorf("stored old tranche = %+v", storedOld)
	}
	storedNew := mustGetWaterfallTranche(t, ctx, db, newTranche.ID)
	if storedNew.State != liquidity.BridgeTrancheStateDrawn || storedNew.OutstandingAmount != 900 {
		t.Errorf("stored new tranche = %+v", storedNew)
	}
}

func TestClosePeriodOnHoldRebalance(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	parentPool := createWaterfallPool(t, ctx, db, "WF-REBALANCE")
	for i := 1; i <= 2; i++ {
		quota := createWaterfallQuota(t, ctx, db, parentPool.ID, fmt.Sprintf("QH-%d", i), 3)
		createWaterfallAllocation(t, ctx, db, quota, 3, 1000, fmt.Sprintf("rebalance-%d", i))
	}
	advanceWaterfallPeriod(t, ctx, db, parentPool.ID, 3)

	var first liquidity.ClosePeriodResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-rebalance-p3",
			PoolID:           parentPool.ID,
			Period:           3,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-p3",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     1,
			MaxBridgeFeeBps:  100,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close period 3: %v", err)
	}
	if len(first.Slipped) != 1 || len(first.Held) != 1 || len(first.SlipEvents) != 1 ||
		first.Payouts != 0 || first.ClosingCash != 0 {
		t.Fatalf("period 3 slip/hold result = %+v", first)
	}
	held := first.Held[0]
	slipped := first.Slipped[0]
	if held.ID == slipped.ID {
		t.Fatal("held and slipped allocation ids are equal")
	}

	recordWaterfallPayment(t, ctx, db, parentPool.ID, 1000, "rebalance")
	var second liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		second, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-rebalance-p4",
			PoolID:           parentPool.ID,
			Period:           4,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-p4",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  100,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close period 4: %v", err)
	}
	if len(second.Rebalanced) != 1 || second.Rebalanced[0].ID != held.ID ||
		second.Rebalanced[0].State != pool.AllocationStateFundedByReserve ||
		second.Rebalanced[0].Plan.ReasonCode != liquidity.ReasonCodeFundedByReserve ||
		second.Rebalanced[0].Plan.PolicyVersion != "close-p4" ||
		second.Rebalanced[0].Plan.FundingMix.Cash != 1000 ||
		second.Payouts != 1000 || second.ClosingCash != 0 ||
		!second.Conservation.Balanced {
		t.Errorf("period 4 rebalance result = %+v", second)
	}
	heldAfter := mustGetWaterfallAllocation(t, ctx, db, held.ID)
	if heldAfter.State != pool.AllocationStateFundedByReserve ||
		heldAfter.Plan.FundingMix.Cash != 1000 {
		t.Errorf("rebalanced allocation = %+v", heldAfter)
	}
	slippedAfter := mustGetWaterfallAllocation(t, ctx, db, slipped.ID)
	if slippedAfter.State != pool.AllocationStateSlippedRescheduled {
		t.Errorf("slipped allocation after rebalance = %+v, want unchanged SLIPPED_RESCHEDULED", slippedAfter)
	}
	heldQuota := mustGetWaterfallQuota(t, ctx, db, held.QuotaID)
	if heldQuota.TargetPeriod != 3 {
		t.Errorf("held quota target_period = %d, want 3", heldQuota.TargetPeriod)
	}
}

func TestClosePeriodRulesAndValidation(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	t.Run("fee cap and insufficient facility cap fall through to slip", func(t *testing.T) {
		feePool := createWaterfallPool(t, ctx, db, "WF-FEE-CAP")
		quota := createWaterfallQuota(t, ctx, db, feePool.ID, "QF-1", 3)
		createWaterfallAllocation(t, ctx, db, quota, 3, 1000, "fee-cap-1")
		createWaterfallFacility(t, ctx, db, "BR-FEE-CAP", 500, 500)
		advanceWaterfallPeriod(t, ctx, db, feePool.ID, 3)

		var result liquidity.ClosePeriodResult
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "close-fee-cap",
				PoolID:           feePool.ID,
				Period:           3,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "close-v1",
				SlipDeltaPeriods: 1,
				MaxSlipCount:     0,
				MaxBridgeFeeBps:  100,
			})
			return err
		})
		if err != nil {
			t.Fatalf("close fee cap period: %v", err)
		}
		if len(result.Slipped) != 1 || result.Slipped[0].Plan.FundingMix.Slipped != 1000 ||
			result.BridgeDrawn != 0 || len(result.BridgeTranches) != 0 ||
			!result.Conservation.Balanced {
			t.Errorf("fee cap waterfall = %+v", result)
		}

		capPool := createWaterfallPool(t, ctx, db, "WF-CAP-LOW")
		capQuota := createWaterfallQuota(t, ctx, db, capPool.ID, "QC-1", 3)
		createWaterfallAllocation(t, ctx, db, capQuota, 3, 1000, "cap-low-1")
		createWaterfallFacility(t, ctx, db, "BR-CAP-LOW", 500, 0)
		advanceWaterfallPeriod(t, ctx, db, capPool.ID, 3)
		recordWaterfallPayment(t, ctx, db, capPool.ID, 100, "cap-low")
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "close-cap-low",
				PoolID:           capPool.ID,
				Period:           3,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "close-v1",
				SlipDeltaPeriods: 1,
				MaxSlipCount:     0,
				MaxBridgeFeeBps:  100000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("close low cap period: %v", err)
		}
		if len(result.Slipped) != 1 || result.BridgeDrawn != 0 ||
			result.ClosingCash != 100 || result.Slipped[0].Plan.FundingMix.Cash != 0 ||
			result.Slipped[0].Plan.FundingMix.Slipped != 1000 ||
			!result.Conservation.Balanced || result.Conservation.ClosingCash != 100 {
			t.Errorf("low cap waterfall = %+v", result)
		}
	})

	t.Run("explicit missing facility rolls back claim and allocation", func(t *testing.T) {
		rollbackPool := createWaterfallPool(t, ctx, db, "WF-ROLLBACK")
		quota := createWaterfallQuota(t, ctx, db, rollbackPool.ID, "QRB-1", 3)
		allocation := createWaterfallAllocation(t, ctx, db, quota, 3, 1000, "rollback-1")
		advanceWaterfallPeriod(t, ctx, db, rollbackPool.ID, 3)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "close-missing-facility",
				PoolID:           rollbackPool.ID,
				Period:           3,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "close-v1",
				SlipDeltaPeriods: 1,
				MaxSlipCount:     0,
				FacilityID:       testMissingUUID,
				MaxBridgeFeeBps:  100000,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeFacilityNotFound) {
			t.Fatalf("missing facility error = %v, want ErrBridgeFacilityNotFound", err)
		}
		assertLiquidityCount(t, ctx, db, "missing facility idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeClosePeriod, "close-missing-facility")
		loaded := mustGetWaterfallAllocation(t, ctx, db, allocation.ID)
		if loaded.State != pool.AllocationStateDraft ||
			loaded.Plan.FundingMix.Hold != 1000 || loaded.Plan.FundingMix.Slipped != 0 {
			t.Errorf("allocation after rollback = %+v, want untouched DRAFT hold plan", loaded)
		}
		loadedQuota := mustGetWaterfallQuota(t, ctx, db, quota.ID)
		if loadedQuota.TargetPeriod != 3 || loadedQuota.State != pool.QuotaStateActive {
			t.Errorf("quota after rollback = %+v, want unchanged", loadedQuota)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		validationPool := createWaterfallPool(t, ctx, db, "WF-VALIDATE")
		base := liquidity.ClosePeriodInput{
			IdempotencyKey:   "close-invalid",
			PoolID:           validationPool.ID,
			Period:           3,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "close-v1",
			SlipDeltaPeriods: 1,
			MaxSlipCount:     0,
			MaxBridgeFeeBps:  1000,
		}
		cases := []struct {
			name   string
			mutate func(*liquidity.ClosePeriodInput)
		}{
			{"invalid pool", func(in *liquidity.ClosePeriodInput) { in.PoolID = "bad" }},
			{"zero period", func(in *liquidity.ClosePeriodInput) { in.Period = 0 }},
			{"bad currency", func(in *liquidity.ClosePeriodInput) { in.Currency = "try" }},
			{"missing policy", func(in *liquidity.ClosePeriodInput) { in.PolicyVersion = "" }},
			{"negative opening cash", func(in *liquidity.ClosePeriodInput) { in.OpeningCash = -1 }},
			{"negative cash in", func(in *liquidity.ClosePeriodInput) { in.CashIn = -1 }},
			{"negative exits paid", func(in *liquidity.ClosePeriodInput) { in.ExitsPaid = -1 }},
			{"exits exceed cash", func(in *liquidity.ClosePeriodInput) { in.ExitsPaid = 1001 }},
			{"zero slip delta", func(in *liquidity.ClosePeriodInput) { in.SlipDeltaPeriods = 0 }},
			{"period overflow", func(in *liquidity.ClosePeriodInput) {
				in.Period = math.MaxInt32
				in.SlipDeltaPeriods = 1
			}},
			{"negative slip limit", func(in *liquidity.ClosePeriodInput) { in.MaxSlipCount = -1 }},
			{"negative max fee", func(in *liquidity.ClosePeriodInput) { in.MaxBridgeFeeBps = -1 }},
			{"large max fee", func(in *liquidity.ClosePeriodInput) { in.MaxBridgeFeeBps = 100001 }},
			{"invalid facility", func(in *liquidity.ClosePeriodInput) { in.FacilityID = "bad" }},
			{"invalid bridge due date", func(in *liquidity.ClosePeriodInput) { in.BridgeDueOn = "2030-13-01" }},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("close-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := liquidity.ClosePeriod(ctx, tx, in)
				return err
			})
			if !errors.Is(err, liquidity.ErrInvalidInput) {
				t.Errorf("%s error = %v, want ErrInvalidInput", tc.name, err)
			}
		}
		assertLiquidityCount(t, ctx, db, "invalid close idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'close-invalid-%'`,
			liquidity.ScopeClosePeriod)
		_, err := liquidity.ClosePeriod(ctx, nil, base)
		if !errors.Is(err, liquidity.ErrInvalidInput) {
			t.Fatalf("nil transaction error = %v, want ErrInvalidInput", err)
		}
	})
}

func advanceWaterfallPeriod(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string, target int32) {
	t.Helper()
	for {
		var open int32
		if err := db.QueryRow(ctx, `
			SELECT open_period FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, poolID).Scan(&open); err != nil {
			t.Fatalf("read open period: %v", err)
		}
		if open >= target {
			return
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   fmt.Sprintf("wf-prep-%s-%d", poolID, open),
				PoolID:           poolID,
				Period:           open,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "prep",
				SlipDeltaPeriods: 1,
				MaxSlipCount:     0,
				MaxBridgeFeeBps:  0,
			})
			return err
		})
		if err != nil {
			t.Fatalf("advance pool %s to period %d: %v", poolID, open+1, err)
		}
	}
}

func seedWaterfallOpeningCash(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string, amount int64) {
	t.Helper()
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey:             "wf-opening-" + poolID,
			PoolID:                     poolID,
			Currency:                   "TRY",
			Scale:                      2,
			PolicyVersion:              "v1",
			OpeningPeriod:              1,
			ConfirmOpeningTrialBalance: true,
			ActorRef:                   "test-admin",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: amount},
				{AccountCode: "opening_balance_equity", Credit: amount},
			},
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed opening cash: %v", err)
	}
}

func recordWaterfallPayment(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string, amount int64, key string) {
	t.Helper()
	if amount == 0 {
		return
	}
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		quota, err := pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:    "wf-pay-quota-" + key,
			PoolID:            poolID,
			QuotaNo:           "PAY-" + key,
			ParticipantID:     "11111111-1111-1111-1111-111111111111",
			TargetAmount:      amount,
			InstallmentAmount: amount,
			InstallmentCount:  1,
			TargetPeriod:      1,
			DeliveryStrategy:  pool.DeliveryStrategySequential,
			PolicyVersion:     "v1",
		})
		if err != nil {
			return err
		}
		quota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "wf-pay-active-" + key,
			QuotaID:        quota.ID,
			TargetState:    pool.QuotaStateActive,
		})
		if err != nil {
			return err
		}
		_, err = pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
			IdempotencyKey: "wf-pay-" + key,
			QuotaID:        quota.ID,
			PeriodNo:       1,
			PolicyVersion:  "v1",
			Reference:      "PAY-" + key,
		})
		return err
	})
	if err != nil {
		t.Fatalf("record payment %s: %v", key, err)
	}
}

func settleWaterfallExit(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string, amount int64, key string) {
	t.Helper()
	quota := createWaterfallQuota(t, ctx, db, poolID, "EXIT-"+key, 3)
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = $2 WHERE id = $1::uuid`, quota.ID, amount); err != nil {
		t.Fatalf("set exit quota paid amount: %v", err)
	}
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		exit, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, pool.RequestExitInput{
			IdempotencyKey:     "wf-exit-" + key,
			QuotaID:            quota.ID,
			SettlementMode:     pool.SettlementModeInstallments,
			InstallmentTrigger: pool.InstallmentTriggerFixedDate,
			MaxMonths:          1,
			PrincipalBase:      amount,
			WithheldAmount:     0,
			SettlementAmount:   amount,
			PolicyVersion:      "v1",
			FirstDueOn:         "2030-02-01",
		})
		if err != nil {
			return err
		}
		_, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
			IdempotencyKey: "wf-settle-" + key,
			ExitID:         exit.ID,
			InstallmentNo:  1,
		})
		return err
	})
	if err != nil {
		t.Fatalf("settle exit %s: %v", key, err)
	}
}

func createWaterfallPool(t *testing.T, ctx context.Context, db *pgxpool.Pool, code string) pool.Pool {
	t.Helper()
	var result pool.Pool
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "wf-pool-" + code,
			Code:             code,
			Name:             "Pool " + code,
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "v1",
			StartsOn:         "2030-01-31",
			EndsOn:           "2035-01-31",
		})
		if err != nil {
			return err
		}
		result, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: "wf-activate-" + code,
			PoolID:         created.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create waterfall pool %s: %v", code, err)
	}
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create waterfall policy engine: %v", err)
	}
	bindWaterfallAllocationPolicy(t, ctx, db, engine, result.ID, "wf.alloc."+strings.ToLower(code))
	return result
}

func createWaterfallQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID, quotaNo string, targetPeriod int32) pool.Quota {
	t.Helper()
	var result pool.Quota
	key := "wf-quota-" + poolID + "-" + quotaNo
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:    key,
			PoolID:            poolID,
			QuotaNo:           quotaNo,
			ParticipantID:     "11111111-1111-1111-1111-111111111111",
			TargetAmount:      12000,
			InstallmentAmount: 1000,
			InstallmentCount:  12,
			TargetPeriod:      targetPeriod,
		})
		if err != nil {
			return err
		}
		result, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "wf-q-active-" + created.ID,
			QuotaID:        created.ID,
			TargetState:    pool.QuotaStateActive,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create waterfall quota %s: %v", quotaNo, err)
	}
	return result
}

func createWaterfallAllocation(t *testing.T, ctx context.Context, db *pgxpool.Pool, quota pool.Quota, period int32, amount int64, keySuffix string) pool.Allocation {
	t.Helper()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create waterfall policy engine: %v", err)
	}
	var result pool.Allocation
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
			IdempotencyKey: "wf-alloc-" + keySuffix,
			Plan: pool.AllocationPlan{
				QuotaID:    quota.ID,
				Period:     period,
				Currency:   quota.Currency,
				Scale:      quota.Scale,
				Amount:     amount,
				FundingMix: pool.FundingMix{Hold: amount},
			},
			Actor: waterfallTestActor,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create waterfall allocation %s: %v", keySuffix, err)
	}
	return result
}

func configureWaterfallReserve(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string, target, available int64) {
	t.Helper()
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ConfigureReserve(ctx, tx, liquidity.ConfigureReserveInput{
			IdempotencyKey: "wf-reserve-" + poolID,
			PoolID:         poolID,
			Currency:       "TRY",
			Scale:          2,
			TargetAmount:   target,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("configure reserve: %v", err)
	}
	if available > 0 {
		if _, err := db.Exec(ctx, `
			UPDATE liquidity.reserves
			SET available_amount = $2
			WHERE pool_id = $1::uuid`, poolID, available); err != nil {
			t.Fatalf("set reserve available: %v", err)
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
				IdempotencyKey:             "wf-reserve-baseline-" + poolID,
				PoolID:                     poolID,
				Currency:                   "TRY",
				Scale:                      2,
				PolicyVersion:              "v1",
				OpeningPeriod:              1,
				ConfirmOpeningTrialBalance: true,
				ActorRef:                   "test-admin",
				Entries: []ledger.PoolBaselineEntry{
					{AccountCode: "reserve_buffer", Debit: available},
					{AccountCode: "opening_balance_equity", Credit: available},
				},
			})
			return err
		})
		if err != nil {
			t.Fatalf("seed reserve baseline: %v", err)
		}
	}
}

func createWaterfallFacility(t *testing.T, ctx context.Context, db *pgxpool.Pool, code string, capAmount int64, feeBps int32) liquidity.BridgeFacility {
	t.Helper()
	var result liquidity.BridgeFacility
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.CreateBridgeFacility(ctx, tx, liquidity.CreateBridgeFacilityInput{
			IdempotencyKey: "wf-facility-" + code,
			Code:           code,
			ProviderName:   "Waterfall Bank",
			Currency:       "TRY",
			Scale:          2,
			CapAmount:      capAmount,
			FeeBps:         feeBps,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("create waterfall facility %s: %v", code, err)
	}
	return result
}

func mustGetWaterfallAllocation(t *testing.T, ctx context.Context, db *pgxpool.Pool, allocationID string) pool.Allocation {
	t.Helper()
	var result pool.Allocation
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = pool.GetAllocation(ctx, tx, allocationID)
		return err
	})
	if err != nil {
		t.Fatalf("get allocation %s: %v", allocationID, err)
	}
	return result
}

func mustGetWaterfallQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, quotaID string) pool.Quota {
	t.Helper()
	var result pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = pool.GetQuota(ctx, tx, quotaID)
		return err
	})
	if err != nil {
		t.Fatalf("get quota %s: %v", quotaID, err)
	}
	return result
}

func mustGetWaterfallReserve(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string) liquidity.Reserve {
	t.Helper()
	var result liquidity.Reserve
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.GetReserve(ctx, tx, poolID)
		return err
	})
	if err != nil {
		t.Fatalf("get reserve %s: %v", poolID, err)
	}
	return result
}

func mustGetWaterfallTranche(t *testing.T, ctx context.Context, db *pgxpool.Pool, trancheID string) liquidity.BridgeTranche {
	t.Helper()
	var result liquidity.BridgeTranche
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.GetBridgeTranche(ctx, tx, trancheID)
		return err
	})
	if err != nil {
		t.Fatalf("get tranche %s: %v", trancheID, err)
	}
	return result
}
