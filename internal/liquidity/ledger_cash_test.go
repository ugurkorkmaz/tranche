package liquidity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestLegacyPoolBaselineFailClosed(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	const legacyPoolID = "eeeeeeee-0000-0000-0000-000000000001"

	if _, err := db.Exec(ctx, `
		INSERT INTO pool.pools (
			id, code, name, currency, amount_scale, delivery_strategy, status, policy_version
		)
		VALUES ($1::uuid, 'LEGACY-1', 'Legacy pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')`,
		legacyPoolID); err != nil {
		t.Fatalf("seed legacy pool: %v", err)
	}

	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "legacy-close-uninitialized",
			PoolID:           legacyPoolID,
			Period:           1,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "v1",
			SlipDeltaPeriods: 1,
		})
		return err
	})
	if !errors.Is(err, ledger.ErrPoolLedgerNotInitialized) {
		t.Fatalf("legacy close error = %v, want ErrPoolLedgerNotInitialized", err)
	}

	err = database.WithModuleTx(ctx, db, database.Ledger, func(tx *database.ModuleTx) error {
		_, err := ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
			IdempotencyKey: "legacy-generic-system-post",
			TransactionInput: ledger.TransactionInput{
				Description: "generic system posting",
				Currency:    "TRY",
				Scale:       2,
				ReasonCode:  "TEST",
				Postings: []ledger.PostingInput{
					{AccountCode: "pool_cash", Debit: 100},
					{AccountCode: "opening_balance_equity", Credit: 100},
				},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrSystemAccountRequiresDomainContext) {
		t.Fatalf("generic system posting error = %v, want ErrSystemAccountRequiresDomainContext", err)
	}

	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey: "legacy-baseline-bad-account",
			PoolID:         legacyPoolID,
			Currency:       "TRY",
			Scale:          2,
			PolicyVersion:  "v1",
			OpeningPeriod:  1, ConfirmOpeningTrialBalance: true,
			ActorRef: "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 100},
				{AccountCode: "org_fee_revenue", Credit: 100},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrInvalidInput) {
		t.Fatalf("non balance-sheet baseline error = %v, want ErrInvalidInput", err)
	}

	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey: "legacy-baseline-unbalanced",
			PoolID:         legacyPoolID,
			Currency:       "TRY",
			Scale:          2,
			PolicyVersion:  "v1",
			OpeningPeriod:  1, ConfirmOpeningTrialBalance: true,
			ActorRef: "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 100},
				{AccountCode: "opening_balance_equity", Credit: 90},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrUnbalancedTransaction) {
		t.Fatalf("unbalanced baseline error = %v, want ErrUnbalancedTransaction", err)
	}
	assertLiquidityCount(t, ctx, db, "rejected baseline state row", 0,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, legacyPoolID)

	var baseline ledger.Transaction
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		baseline, err = ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey: "legacy-baseline-1",
			PoolID:         legacyPoolID,
			Currency:       "TRY",
			Scale:          2,
			PolicyVersion:  "v1",
			OpeningPeriod:  1, ConfirmOpeningTrialBalance: true,
			ActorRef: "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 1000},
				{AccountCode: "opening_balance_equity", Credit: 1000},
			},
		})
		return err
	})
	if err != nil {
		t.Fatalf("initialize baseline: %v", err)
	}
	if baseline.ID == "" || len(baseline.Entries) != 2 {
		t.Fatalf("baseline transaction = %+v", baseline)
	}
	assertLiquidityCount(t, ctx, db, "baseline attribution", 1,
		`SELECT count(*) FROM ledger.transaction_attributions
		 WHERE pool_id = $1::uuid AND period = 1 AND kind = 'BASELINE'`, legacyPoolID)
	assertLiquidityCount(t, ctx, db, "baseline audit log", 1,
		`SELECT count(*) FROM runtime.audit_logs
		 WHERE action = 'POOL_LEDGER_BASELINE_INITIALIZED' AND entity_id = $1::uuid`, legacyPoolID)

	var replay ledger.Transaction
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey: "legacy-baseline-1",
			PoolID:         legacyPoolID,
			Currency:       "TRY",
			Scale:          2,
			PolicyVersion:  "v1",
			OpeningPeriod:  1, ConfirmOpeningTrialBalance: true,
			ActorRef: "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 1000},
				{AccountCode: "opening_balance_equity", Credit: 1000},
			},
		})
		return err
	})
	if err != nil || replay.ID != baseline.ID {
		t.Fatalf("baseline replay = %+v err=%v", replay, err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey: "legacy-baseline-2",
			PoolID:         legacyPoolID,
			Currency:       "TRY",
			Scale:          2,
			PolicyVersion:  "v1",
			OpeningPeriod:  1, ConfirmOpeningTrialBalance: true,
			ActorRef: "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 500},
				{AccountCode: "opening_balance_equity", Credit: 500},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrPoolLedgerAlreadyInitialized) {
		t.Fatalf("second baseline error = %v, want ErrPoolLedgerAlreadyInitialized", err)
	}

	err = database.WithModuleTx(ctx, db, database.Ledger, func(tx *database.ModuleTx) error {
		_, err := ledger.ReverseTransaction(ctx, tx, ledger.ReverseTransactionInput{
			IdempotencyKey: "legacy-baseline-reverse",
			TransactionID:  baseline.ID,
		})
		return err
	})
	if !errors.Is(err, ledger.ErrPoolAttributedReversalUnsupported) {
		t.Fatalf("baseline reversal error = %v, want ErrPoolAttributedReversalUnsupported", err)
	}

	var result liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "legacy-close-1",
			PoolID:           legacyPoolID,
			Period:           1,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "v1",
			SlipDeltaPeriods: 1,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close initialized legacy pool: %v", err)
	}
	if result.OpeningCash != 1000 || result.CashIn != 0 || result.ClosingCash != 1000 ||
		!result.Conservation.Balanced {
		t.Errorf("legacy close result = %+v conservation=%+v", result, result.Conservation)
	}
	assertLiquidityCount(t, ctx, db, "legacy open period", 1,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 2`, legacyPoolID)
}

func createCashQuota(
	t *testing.T,
	ctx context.Context,
	db *pgxpool.Pool,
	poolID, quotaNo string,
	target, installment int64,
	count, feeBps, targetPeriod int32,
) pool.Quota {
	t.Helper()
	var quota pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:      "cash-quota-" + quotaNo,
			PoolID:              poolID,
			QuotaNo:             quotaNo,
			ParticipantID:       "11111111-1111-1111-1111-111111111111",
			TargetAmount:        target,
			InstallmentAmount:   installment,
			InstallmentCount:    count,
			TargetPeriod:        targetPeriod,
			DeliveryStrategy:    pool.DeliveryStrategySequential,
			PolicyVersion:       "v1",
			ParticipationFeeBps: feeBps,
		})
		if err != nil {
			return err
		}
		quota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "cash-quota-active-" + quotaNo,
			QuotaID:        created.ID,
			TargetState:    pool.QuotaStateActive,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create cash quota %s: %v", quotaNo, err)
	}
	return quota
}

func TestPaymentDerivedCashAndAttributionPeriod(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	parentPool := createWaterfallPool(t, ctx, db, "CASH-PAY")
	quota := createCashQuota(t, ctx, db, parentPool.ID, "CASH-Q1", 3000, 1000, 3, 1000, 1)
	paidAt := time.Date(2030, 2, 5, 9, 30, 0, 0, time.UTC)
	var payment pool.RecordPaymentResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		payment, err = pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
			IdempotencyKey: "cash-pay-1",
			QuotaID:        quota.ID,
			PeriodNo:       2,
			PaidAt:         &paidAt,
			PolicyVersion:  "v1",
			Reference:      "CASH-PAY-1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("record payment: %v", err)
	}
	if payment.Payment.PeriodNo != 2 || payment.Payment.Amount != 1000 ||
		payment.Payment.FeeAmount != 100 || payment.Payment.TotalAmount != 1100 {
		t.Fatalf("payment = %+v", payment.Payment)
	}
	assertLiquidityCount(t, ctx, db, "payment attribution uses open period", 1,
		`SELECT count(*) FROM ledger.transaction_attributions
		 WHERE transaction_id = $1::uuid AND period = 1 AND kind = 'QUOTA_PAYMENT'`,
		payment.Payment.LedgerTransactionID)
	assertLiquidityCount(t, ctx, db, "payment row retains schedule period", 1,
		`SELECT count(*) FROM pool.payments WHERE id = $1::uuid AND period_no = 2`,
		payment.Payment.ID)

	reject := liquidity.ClosePeriodInput{
		IdempotencyKey:   "cash-close-legacy-fields",
		PoolID:           parentPool.ID,
		Period:           1,
		Currency:         "TRY",
		Scale:            2,
		PolicyVersion:    "v1",
		OpeningCash:      1,
		SlipDeltaPeriods: 1,
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ClosePeriod(ctx, tx, reject)
		return err
	})
	if !errors.Is(err, liquidity.ErrInvalidInput) {
		t.Fatalf("non-zero legacy cash field error = %v, want ErrInvalidInput", err)
	}
	assertLiquidityCount(t, ctx, db, "rejected close key rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		liquidity.ScopeClosePeriod, "cash-close-legacy-fields")

	closeInput := liquidity.ClosePeriodInput{
		IdempotencyKey:   "cash-close-1",
		PoolID:           parentPool.ID,
		Period:           1,
		Currency:         "TRY",
		Scale:            2,
		PolicyVersion:    "v1",
		SlipDeltaPeriods: 1,
	}
	var first liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = liquidity.ClosePeriod(ctx, tx, closeInput)
		return err
	})
	if err != nil {
		t.Fatalf("close period 1: %v", err)
	}
	if first.OpeningCash != 0 || first.CashIn != 1100 || first.ClosingCash != 1100 ||
		first.Conservation.CashIn != 1100 || !first.Conservation.Balanced {
		t.Errorf("period 1 close = %+v conservation=%+v", first, first.Conservation)
	}
	var replay liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = liquidity.ClosePeriod(ctx, tx, closeInput)
		return err
	})
	if err != nil || !replay.Replayed || replay.CashIn != 1100 {
		t.Fatalf("same-period replay = %+v err=%v", replay, err)
	}
	otherKey := closeInput
	otherKey.IdempotencyKey = "cash-close-1-other-key"
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = liquidity.ClosePeriod(ctx, tx, otherKey)
		return err
	})
	if err != nil || !replay.Replayed || replay.ClosingCash != 1100 {
		t.Fatalf("cross-key same-period replay = %+v err=%v", replay, err)
	}

	skipInput := closeInput
	skipInput.IdempotencyKey = "cash-close-skip"
	skipInput.Period = 3
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ClosePeriod(ctx, tx, skipInput)
		return err
	})
	if !errors.Is(err, liquidity.ErrPeriodNotOpen) {
		t.Fatalf("out-of-order close error = %v, want ErrPeriodNotOpen", err)
	}

	period2Input := closeInput
	period2Input.IdempotencyKey = "cash-close-2"
	period2Input.Period = 2
	var second liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		second, err = liquidity.ClosePeriod(ctx, tx, period2Input)
		return err
	})
	if err != nil {
		t.Fatalf("close period 2: %v", err)
	}
	if second.OpeningCash != 1100 || second.CashIn != 0 || second.ClosingCash != 1100 ||
		!second.Conservation.Balanced {
		t.Errorf("period 2 close = %+v conservation=%+v", second, second.Conservation)
	}
	assertLiquidityCount(t, ctx, db, "open period after two closes", 1,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 3`, parentPool.ID)
}

func TestExitWithheldConservationAndReserve(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	parentPool := createWaterfallPool(t, ctx, db, "CASH-EXIT")
	configureWaterfallReserve(t, ctx, db, parentPool.ID, 100, 0)
	quota := createCashQuota(t, ctx, db, parentPool.ID, "EXIT-Q1", 3000, 1000, 3, 0, 1)
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
			IdempotencyKey: "exit-pay-1",
			QuotaID:        quota.ID,
			PeriodNo:       1,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("record payment: %v", err)
	}
	var exit pool.Exit
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		exit, err = pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, pool.RequestExitInput{
			IdempotencyKey:     "exit-request-1",
			QuotaID:            quota.ID,
			SettlementMode:     pool.SettlementModeInstallments,
			InstallmentTrigger: pool.InstallmentTriggerFixedDate,
			MaxMonths:          1,
			PrincipalBase:      1000,
			WithheldAmount:     200,
			SettlementAmount:   800,
			PolicyVersion:      "v1",
			FirstDueOn:         "2030-02-01",
		})
		return err
	})
	if err != nil {
		t.Fatalf("request exit: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		exit, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
			IdempotencyKey: "exit-settle-1",
			ExitID:         exit.ID,
			InstallmentNo:  1,
		})
		return err
	})
	if err != nil {
		t.Fatalf("settle exit: %v", err)
	}
	if exit.State != pool.ExitStateSettled {
		t.Fatalf("exit state = %s, want SETTLED", exit.State)
	}
	reserve := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
	if reserve.AvailableAmount != 200 || reserve.TargetAmount != 100 {
		t.Errorf("reserve after withheld = %+v, want available 200 target 100", reserve)
	}
	balances := mustPoolLedgerBalances(t, ctx, db, parentPool.ID)
	if balances.PoolCash != 0 || balances.ReserveBuffer != 200 ||
		balances.PoolRetainedSurplus != 200 || balances.ParticipantSavings != 0 {
		t.Errorf("ledger balances after exit = %+v", balances)
	}

	var result liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "exit-close-1",
			PoolID:           parentPool.ID,
			Period:           1,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "v1",
			SlipDeltaPeriods: 1,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close after exit: %v", err)
	}
	if result.OpeningCash != 0 || result.CashIn != 1000 || result.ExitsPaid != 800 ||
		result.ExitWithheldToReserve != 200 || result.ClosingCash != 0 ||
		result.ReserveRefilled != 0 || result.Conservation.ExitWithheldToReserve != 200 ||
		!result.Conservation.Balanced {
		t.Errorf("exit close result = %+v conservation=%+v", result, result.Conservation)
	}
	reserveAfter := mustGetWaterfallReserve(t, ctx, db, parentPool.ID)
	if reserveAfter.AvailableAmount != 200 {
		t.Errorf("reserve after close = %d, want 200", reserveAfter.AvailableAmount)
	}
	balancesAfter := mustPoolLedgerBalances(t, ctx, db, parentPool.ID)
	if balancesAfter.PoolCash != 0 || balancesAfter.ReserveBuffer != 200 {
		t.Errorf("ledger balances after close = %+v", balancesAfter)
	}
}

func TestBridgeDrawNoDoubleCredit(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	parentPool := createWaterfallPool(t, ctx, db, "CASH-BRIDGE")
	quota := createWaterfallQuota(t, ctx, db, parentPool.ID, "BR-Q1", 1)
	createWaterfallAllocation(t, ctx, db, quota, 1, 1000, "bridge-no-double")
	createWaterfallFacility(t, ctx, db, "BR-NDC", 2000, 100)

	var result liquidity.ClosePeriodResult
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "bridge-close-1",
			PoolID:           parentPool.ID,
			Period:           1,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "v1",
			SlipDeltaPeriods: 1,
			MaxBridgeFeeBps:  1000,
		})
		return err
	})
	if err != nil {
		t.Fatalf("close bridge period: %v", err)
	}
	if len(result.Funded) != 1 || result.BridgeDrawn != 1000 || result.Payouts != 1000 ||
		result.ClosingCash != 0 || !result.Conservation.Balanced {
		t.Fatalf("bridge close result = %+v conservation=%+v", result, result.Conservation)
	}
	balances := mustPoolLedgerBalances(t, ctx, db, parentPool.ID)
	if balances.PoolCash != 0 || balances.BridgePayable != 1000 || balances.ReserveBuffer != 0 {
		t.Errorf("ledger balances after bridge funding = %+v", balances)
	}
	assertLiquidityCount(t, ctx, db, "bridge draw attribution", 1,
		`SELECT count(*) FROM ledger.transaction_attributions
		 WHERE pool_id = $1::uuid AND period = 1 AND kind = 'BRIDGE_DRAW'`, parentPool.ID)
	assertLiquidityCount(t, ctx, db, "allocation payout attribution", 1,
		`SELECT count(*) FROM ledger.transaction_attributions
		 WHERE pool_id = $1::uuid AND period = 1 AND kind = 'ALLOCATION_PAYOUT'`, parentPool.ID)
	var bridgeCredits int64
	if err := db.QueryRow(ctx, `
		SELECT COALESCE(SUM(e.credit - e.debit), 0)::bigint
		FROM ledger.entries e
		JOIN ledger.accounts a ON a.id = e.account_id
		JOIN ledger.transaction_attributions ta ON ta.transaction_id = e.transaction_id
		WHERE ta.pool_id = $1::uuid AND a.code = 'bridge_payable'`, parentPool.ID).Scan(&bridgeCredits); err != nil {
		t.Fatalf("sum bridge payable: %v", err)
	}
	if bridgeCredits != 1000 {
		t.Errorf("bridge_payable credits = %d, want 1000 (no second credit)", bridgeCredits)
	}
	position, err := mustLiquidityPosition(t, ctx, db, parentPool.ID)
	if err != nil {
		t.Fatalf("get liquidity position: %v", err)
	}
	if len(position.BridgeTranches) != 1 || position.BridgeTranches[0].OutstandingAmount != 1000 {
		t.Errorf("persisted bridge tranches = %+v", position.BridgeTranches)
	}
}

func TestClosePeriodDriftUnclassifiedAndRollback(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	t.Run("reserve drift rejects close without side effects", func(t *testing.T) {
		parentPool := createWaterfallPool(t, ctx, db, "CASH-DRIFT")
		quota := createWaterfallQuota(t, ctx, db, parentPool.ID, "DRIFT-Q1", 1)
		allocation := createWaterfallAllocation(t, ctx, db, quota, 1, 1000, "drift")
		configureWaterfallReserve(t, ctx, db, parentPool.ID, 500, 0)
		recordWaterfallPayment(t, ctx, db, parentPool.ID, 1000, "drift")
		if _, err := db.Exec(ctx, `
			UPDATE liquidity.reserves SET available_amount = 500 WHERE pool_id = $1::uuid`,
			parentPool.ID); err != nil {
			t.Fatalf("tamper reserve: %v", err)
		}
		var beforeTransactions int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM ledger.transactions`).Scan(&beforeTransactions); err != nil {
			t.Fatalf("count transactions: %v", err)
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "drift-close-1",
				PoolID:           parentPool.ID,
				Period:           1,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "v1",
				SlipDeltaPeriods: 1,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrLedgerDrift) {
			t.Fatalf("drift close error = %v, want ErrLedgerDrift", err)
		}
		assertLiquidityCount(t, ctx, db, "drift close open period", 1,
			`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 1`, parentPool.ID)
		assertLiquidityCount(t, ctx, db, "drift close idempotency", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeClosePeriod, "drift-close-1")
		var afterTransactions int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM ledger.transactions`).Scan(&afterTransactions); err != nil {
			t.Fatalf("count transactions after drift: %v", err)
		}
		if afterTransactions != beforeTransactions {
			t.Errorf("transactions after drift = %d, want %d", afterTransactions, beforeTransactions)
		}
		loaded := mustGetWaterfallAllocation(t, ctx, db, allocation.ID)
		if loaded.State != pool.AllocationStateDraft {
			t.Errorf("allocation after drift = %+v, want DRAFT", loaded)
		}
	})

	t.Run("unclassified system posting rejects close", func(t *testing.T) {
		parentPool := createWaterfallPool(t, ctx, db, "CASH-UNCLASSIFIED")
		recordWaterfallPayment(t, ctx, db, parentPool.ID, 100, "unclassified")
		err := database.WithModuleTx(ctx, db, database.Ledger, func(tx *database.ModuleTx) error {
			if _, err := tx.Exec(ctx, `
				INSERT INTO idempotency_keys (scope, idempotency_key, request_hash)
				VALUES ('test.untagged', 'untagged-1', $1)`, []byte("untagged-hash")); err != nil {
				return err
			}
			var txID string
			if err := tx.QueryRow(ctx, `
				INSERT INTO transactions (
					idempotency_scope, idempotency_key, description, currency, amount_scale, reason_code
				)
				VALUES ('test.untagged', 'untagged-1', 'untagged system posting', 'TRY', 2, 'TEST')
				RETURNING id::text`).Scan(&txID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO entries (
					transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
				)
				SELECT $1::uuid, a.id, CASE WHEN a.code = 'pool_cash' THEN 1 ELSE 2 END,
				       CASE WHEN a.code = 'pool_cash' THEN 50 ELSE 0 END,
				       CASE WHEN a.code = 'opening_balance_equity' THEN 50 ELSE 0 END,
				       'TRY', 2
				FROM accounts a
				WHERE a.code IN ('pool_cash', 'opening_balance_equity')`, txID); err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			t.Fatalf("insert untagged system posting: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "unclassified-close-1",
				PoolID:           parentPool.ID,
				Period:           1,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "v1",
				SlipDeltaPeriods: 1,
			})
			return err
		})
		if !errors.Is(err, ledger.ErrUnclassifiedSystemPosting) {
			t.Fatalf("unclassified posting close error = %v, want ErrUnclassifiedSystemPosting", err)
		}
		assertLiquidityCount(t, ctx, db, "unclassified close open period", 1,
			`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 1`, parentPool.ID)
	})

	t.Run("late failure rolls back close ledger postings", func(t *testing.T) {
		parentPool := createWaterfallPool(t, ctx, db, "CASH-ROLLBACK")
		firstQuota := createWaterfallQuota(t, ctx, db, parentPool.ID, "RB-Q1", 1)
		firstAlloc := createWaterfallAllocation(t, ctx, db, firstQuota, 1, 100, "rollback-first")
		secondQuota := createWaterfallQuota(t, ctx, db, parentPool.ID, "RB-Q2", 1)
		createWaterfallAllocation(t, ctx, db, secondQuota, 1, 500, "rollback-second")
		if _, err := db.Exec(ctx, `
			UPDATE pool.allocations SET created_at = created_at - interval '1 minute'
			WHERE id = $1::uuid`, firstAlloc.ID); err != nil {
			t.Fatalf("order allocations: %v", err)
		}
		recordWaterfallPayment(t, ctx, db, parentPool.ID, 100, "rollback")
		var beforeTransactions int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM ledger.transactions`).Scan(&beforeTransactions); err != nil {
			t.Fatalf("count transactions: %v", err)
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
				IdempotencyKey:   "rollback-close-1",
				PoolID:           parentPool.ID,
				Period:           1,
				Currency:         "TRY",
				Scale:            2,
				PolicyVersion:    "v1",
				SlipDeltaPeriods: 1,
				FacilityID:       testMissingUUID,
				MaxBridgeFeeBps:  1000,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeFacilityNotFound) {
			t.Fatalf("late failure error = %v, want ErrBridgeFacilityNotFound", err)
		}
		assertLiquidityCount(t, ctx, db, "rollback open period", 1,
			`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 1`, parentPool.ID)
		assertLiquidityCount(t, ctx, db, "rollback idempotency keys", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeClosePeriod, "rollback-close-1")
		var afterTransactions int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM ledger.transactions`).Scan(&afterTransactions); err != nil {
			t.Fatalf("count transactions after rollback: %v", err)
		}
		if afterTransactions != beforeTransactions {
			t.Errorf("transactions after rollback = %d, want %d", afterTransactions, beforeTransactions)
		}
		loadedFirst := mustGetWaterfallAllocation(t, ctx, db, firstAlloc.ID)
		if loadedFirst.State != pool.AllocationStateDraft {
			t.Errorf("first allocation after rollback = %+v, want DRAFT", loadedFirst)
		}
		balances := mustPoolLedgerBalances(t, ctx, db, parentPool.ID)
		if balances.PoolCash != 100 {
			t.Errorf("pool_cash ledger after rollback = %d, want 100", balances.PoolCash)
		}
	})
}

func mustPoolLedgerBalances(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string) ledger.PoolAccountBalances {
	t.Helper()
	var balances ledger.PoolAccountBalances
	err := database.WithModuleTx(ctx, db, database.Ledger, func(tx *database.ModuleTx) error {
		var err error
		balances, err = ledger.PoolLedgerBalances(ctx, tx, poolID)
		return err
	})
	if err != nil {
		t.Fatalf("load pool ledger balances: %v", err)
	}
	return balances
}

func mustLiquidityPosition(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID string) (liquidity.LiquidityPosition, error) {
	t.Helper()
	var position liquidity.LiquidityPosition
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		position, err = liquidity.GetLiquidityPosition(ctx, tx, poolID)
		return err
	})
	return position, err
}

func TestLegacyBaselineExplicitOpeningPeriodAndReconciliation(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	const legacyPoolID = "eeeeeeee-0000-0000-0000-000000000002"

	if _, err := db.Exec(ctx, `
		INSERT INTO pool.pools (
			id, code, name, currency, amount_scale, delivery_strategy, status, policy_version
		)
		VALUES ($1::uuid, 'LEGACY-CUTOVER', 'Legacy cutover pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')`,
		legacyPoolID); err != nil {
		t.Fatalf("seed legacy pool: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO liquidity.reserves (
			pool_id, currency, amount_scale, target_amount, available_amount, policy_version
		)
		VALUES ($1::uuid, 'TRY', 2, 200, 200, 'v1')`, legacyPoolID); err != nil {
		t.Fatalf("seed reserve: %v", err)
	}
	var facilityID string
	if err := db.QueryRow(ctx, `
		INSERT INTO liquidity.bridge_facilities (
			code, provider_name, currency, amount_scale, cap_amount, fee_bps, status, policy_version
		)
		VALUES ('LEGACY-BR', 'Legacy Bank', 'TRY', 2, 1000, 0, 'ACTIVE', 'v1')
		RETURNING id::text`).Scan(&facilityID); err != nil {
		t.Fatalf("seed bridge facility: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO liquidity.bridge_tranches (
			facility_id, pool_id, principal_amount, outstanding_amount,
			currency, amount_scale, state, opened_at, policy_version, reason_code
		)
		VALUES ($1::uuid, $2::uuid, 500, 500, 'TRY', 2, 'DRAWN', now(), 'v1', 'FUNDED_BY_HYBRID_BRIDGE')`,
		facilityID, legacyPoolID); err != nil {
		t.Fatalf("seed bridge tranche: %v", err)
	}

	baseInput := ledger.InitializePoolBaselineInput{
		IdempotencyKey:             "cutover-baseline-1",
		PoolID:                     legacyPoolID,
		Currency:                   "TRY",
		Scale:                      2,
		OpeningPeriod:              4,
		ConfirmOpeningTrialBalance: true,
		PolicyVersion:              "v1",
		ActorRef:                   "admin:test",
		Entries: []ledger.PoolBaselineEntry{
			{AccountCode: "pool_cash", Debit: 1000},
			{AccountCode: "reserve_buffer", Debit: 200},
			{AccountCode: "bridge_payable", Credit: 500},
			{AccountCode: "opening_balance_equity", Credit: 700},
		},
	}
	runBaseline := func(input ledger.InitializePoolBaselineInput) (ledger.Transaction, error) {
		var tx ledger.Transaction
		err := database.WithTx(ctx, db, func(txHandle *database.Tx) error {
			var err error
			tx, err = ledger.InitializePoolBaseline(ctx, txHandle, input)
			return err
		})
		return tx, err
	}

	wrongReserve := baseInput
	wrongReserve.IdempotencyKey = "cutover-wrong-reserve"
	wrongReserve.Entries = []ledger.PoolBaselineEntry{
		{AccountCode: "pool_cash", Debit: 1000},
		{AccountCode: "opening_balance_equity", Credit: 1000},
	}
	if _, err := runBaseline(wrongReserve); !errors.Is(err, ledger.ErrBaselineMismatch) {
		t.Fatalf("wrong reserve/bridge baseline error = %v, want ErrBaselineMismatch", err)
	}
	assertLiquidityCount(t, ctx, db, "failed baseline pool ledger", 0,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, legacyPoolID)
	assertLiquidityCount(t, ctx, db, "failed baseline transaction", 0,
		`SELECT count(*) FROM ledger.transactions WHERE idempotency_key = $1`, "cutover-wrong-reserve")
	assertLiquidityCount(t, ctx, db, "failed baseline audit", 0,
		`SELECT count(*) FROM runtime.audit_logs
		 WHERE action = 'POOL_LEDGER_BASELINE_INITIALIZED' AND entity_id = $1::uuid`, legacyPoolID)

	wrongBridge := baseInput
	wrongBridge.IdempotencyKey = "cutover-wrong-bridge"
	wrongBridge.Entries = []ledger.PoolBaselineEntry{
		{AccountCode: "pool_cash", Debit: 1000},
		{AccountCode: "reserve_buffer", Debit: 200},
		{AccountCode: "bridge_payable", Credit: 400},
		{AccountCode: "opening_balance_equity", Credit: 800},
	}
	if _, err := runBaseline(wrongBridge); !errors.Is(err, ledger.ErrBaselineMismatch) {
		t.Fatalf("wrong bridge baseline error = %v, want ErrBaselineMismatch", err)
	}
	assertLiquidityCount(t, ctx, db, "failed bridge baseline state", 0,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, legacyPoolID)

	missingAttestation := baseInput
	missingAttestation.IdempotencyKey = "cutover-no-attestation"
	missingAttestation.ConfirmOpeningTrialBalance = false
	if _, err := runBaseline(missingAttestation); !errors.Is(err, ledger.ErrInvalidInput) {
		t.Fatalf("missing attestation error = %v, want ErrInvalidInput", err)
	}
	invalidPeriod := baseInput
	invalidPeriod.IdempotencyKey = "cutover-invalid-period"
	invalidPeriod.OpeningPeriod = 0
	if _, err := runBaseline(invalidPeriod); !errors.Is(err, ledger.ErrInvalidInput) {
		t.Fatalf("invalid opening period error = %v, want ErrInvalidInput", err)
	}

	baseline, err := runBaseline(baseInput)
	if err != nil {
		t.Fatalf("explicit period baseline: %v", err)
	}
	assertLiquidityCount(t, ctx, db, "baseline attribution at period 4", 1,
		`SELECT count(*) FROM ledger.transaction_attributions
		 WHERE transaction_id = $1::uuid AND pool_id = $2::uuid AND period = 4 AND kind = 'BASELINE'`,
		baseline.ID, legacyPoolID)
	assertLiquidityCount(t, ctx, db, "baseline audit attestation", 1,
		`SELECT count(*) FROM runtime.audit_logs
		 WHERE action = 'POOL_LEDGER_BASELINE_INITIALIZED'
		   AND entity_id = $1::uuid
		   AND actor_ref = 'admin:test'
		   AND metadata->>'opening_period' = '4'
		   AND metadata->>'confirm_opening_trial_balance' = 'true'
		   AND metadata->>'actor_ref' = 'admin:test'`, legacyPoolID)
	assertLiquidityCount(t, ctx, db, "pool ledger open_period 4", 1,
		`SELECT count(*) FROM ledger.pool_ledgers
		 WHERE pool_id = $1::uuid AND open_period = 4 AND baseline_transaction_id = $2::uuid`,
		legacyPoolID, baseline.ID)

	replay, err := runBaseline(baseInput)
	if err != nil || replay.ID != baseline.ID {
		t.Fatalf("baseline replay = %+v err=%v", replay, err)
	}
	conflictingPeriod := baseInput
	conflictingPeriod.OpeningPeriod = 5
	if _, err := runBaseline(conflictingPeriod); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("baseline opening period conflict error = %v, want ErrIdempotencyConflict", err)
	}

	var firstClose liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		firstClose, err = liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
			IdempotencyKey:   "cutover-close-4",
			PoolID:           legacyPoolID,
			Period:           4,
			Currency:         "TRY",
			Scale:            2,
			PolicyVersion:    "v1",
			SlipDeltaPeriods: 1,
		})
		return err
	})
	if err != nil {
		t.Fatalf("first close at opening period 4: %v", err)
	}
	if firstClose.OpeningCash != 1000 || firstClose.CashIn != 0 ||
		firstClose.BridgeRepaid != 500 || firstClose.ClosingCash != 500 ||
		!firstClose.Conservation.Balanced {
		t.Errorf("first close at period 4 = %+v conservation=%+v", firstClose, firstClose.Conservation)
	}
	assertLiquidityCount(t, ctx, db, "open period after close 4", 1,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid AND open_period = 5`, legacyPoolID)
	assertLiquidityCount(t, ctx, db, "no closes before opening period", 0,
		`SELECT count(*) FROM ledger.idempotency_keys
		 WHERE scope = $1 AND idempotency_key LIKE 'cutover-close-%' AND idempotency_key <> 'cutover-close-4'`,
		liquidity.ScopeClosePeriod)
}

func TestBaselineRejectsHistoricalOnHoldAndNewPoolPeriodMismatch(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()
	const legacyPoolID = "eeeeeeee-0000-0000-0000-000000000003"

	if _, err := db.Exec(ctx, `
		INSERT INTO pool.pools (
			id, code, name, currency, amount_scale, delivery_strategy, status, policy_version
		)
		VALUES ($1::uuid, 'LEGACY-ONHOLD', 'Legacy on-hold pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')`,
		legacyPoolID); err != nil {
		t.Fatalf("seed legacy pool: %v", err)
	}
	var quotaID string
	if err := db.QueryRow(ctx, `
		INSERT INTO pool.quotas (
			pool_id, quota_no, participant_id, state, target_amount, paid_amount,
			installment_amount, installment_count, target_period, delivery_strategy,
			currency, amount_scale, policy_version
		)
		VALUES ($1::uuid, 'OLD-Q', gen_random_uuid(), 'ACTIVE', 1000, 0, 1000, 1, 2,
		        'SEQUENTIAL', 'TRY', 2, 'v1')
		RETURNING id::text`, legacyPoolID).Scan(&quotaID); err != nil {
		t.Fatalf("seed historical quota: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO pool.allocations (
			quota_id, pool_id, period, amount, reserve_amount, bridge_amount,
			slipped_amount, hold_amount, currency, amount_scale, state,
			policy_version, reason_code
		)
		VALUES ($1::uuid, $2::uuid, 2, 1000, 0, 0, 0, 1000, 'TRY', 2, 'ON_HOLD', 'v1', 'ON_HOLD')`,
		quotaID, legacyPoolID); err != nil {
		t.Fatalf("seed historical ON_HOLD allocation: %v", err)
	}
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey:             "onhold-baseline",
			PoolID:                     legacyPoolID,
			Currency:                   "TRY",
			Scale:                      2,
			OpeningPeriod:              4,
			ConfirmOpeningTrialBalance: true,
			PolicyVersion:              "v1",
			ActorRef:                   "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 1000},
				{AccountCode: "opening_balance_equity", Credit: 1000},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrBaselineUnresolvedAllocation) {
		t.Fatalf("historical ON_HOLD baseline error = %v, want ErrBaselineUnresolvedAllocation", err)
	}
	assertLiquidityCount(t, ctx, db, "blocked baseline state", 0,
		`SELECT count(*) FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, legacyPoolID)

	newPool := createWaterfallPool(t, ctx, db, "BASE-NEWPERIOD")
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := ledger.InitializePoolBaseline(ctx, tx, ledger.InitializePoolBaselineInput{
			IdempotencyKey:             "new-pool-period-mismatch",
			PoolID:                     newPool.ID,
			Currency:                   "TRY",
			Scale:                      2,
			OpeningPeriod:              3,
			ConfirmOpeningTrialBalance: true,
			PolicyVersion:              "v1",
			ActorRef:                   "admin:test",
			Entries: []ledger.PoolBaselineEntry{
				{AccountCode: "pool_cash", Debit: 1000},
				{AccountCode: "opening_balance_equity", Credit: 1000},
			},
		})
		return err
	})
	if !errors.Is(err, ledger.ErrInvalidInput) {
		t.Fatalf("new pool period mismatch error = %v, want ErrInvalidInput", err)
	}
	assertLiquidityCount(t, ctx, db, "new pool baseline unchanged", 1,
		`SELECT count(*) FROM ledger.pool_ledgers
		 WHERE pool_id = $1::uuid AND open_period = 1 AND baseline_transaction_id IS NULL`,
		newPool.ID)
}
