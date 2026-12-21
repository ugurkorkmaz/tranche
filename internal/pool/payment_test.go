package pool_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestQuotaPayments(t *testing.T) {
	poolDB, _ := openPoolTestPool(t)
	ctx := context.Background()

	createPoolInput := pool.CreatePoolInput{
		IdempotencyKey:   "pay-pool-1",
		Code:             "PAY-POOL-1",
		Name:             "Payment pool",
		Currency:         "TRY",
		Scale:            2,
		DeliveryStrategy: pool.DeliveryStrategySequential,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	}
	var createdPool pool.Pool
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.CreatePool(ctx, tx, createPoolInput)
		return err
	}); err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: "pay-pool-activate",
			PoolID:         createdPool.ID,
		})
		return err
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}

	createQuota := func(no string) pool.Quota {
		t.Helper()
		var quota pool.Quota
		if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			quota, err = pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
				IdempotencyKey:    "pay-quota-" + no,
				PoolID:            createdPool.ID,
				QuotaNo:           no,
				ParticipantID:     "11111111-1111-1111-1111-111111111111",
				TargetAmount:      12000,
				InstallmentAmount: 1000,
				InstallmentCount:  12,
				TargetPeriod:      3,
				DeliveryStrategy:  pool.DeliveryStrategySequential,
				PolicyVersion:     "v1",
			})
			return err
		}); err != nil {
			t.Fatalf("create quota %s: %v", no, err)
		}
		if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			quota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: "pay-quota-active-" + no,
				QuotaID:        quota.ID,
				TargetState:    pool.QuotaStateActive,
			})
			return err
		}); err != nil {
			t.Fatalf("activate quota %s: %v", no, err)
		}
		return quota
	}
	quota := createQuota("PAY-Q-1")
	paidAt := time.Date(2030, 2, 5, 9, 30, 0, 0, time.UTC)
	firstInput := pool.RecordPaymentInput{
		IdempotencyKey: "payment-1",
		QuotaID:        quota.ID,
		PeriodNo:       1,
		PaidAt:         &paidAt,
		Reference:      "BANK-001",
	}
	var first pool.RecordPaymentResult
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		first, err = pool.RecordPayment(ctx, tx, firstInput)
		return err
	}); err != nil {
		t.Fatalf("record first payment: %v", err)
	}

	t.Run("payment updates schedule, quota, and ledger atomically", func(t *testing.T) {
		if first.Payment.ID == "" || first.Payment.LedgerTransactionID == "" {
			t.Fatalf("payment = %+v, want ids", first.Payment)
		}
		if first.Payment.PeriodNo != 1 || first.Payment.Amount != 1000 ||
			first.Payment.Currency != "TRY" || first.Payment.Scale != 2 ||
			first.Payment.PolicyVersion != "v1" || first.Payment.ReasonCode != "QUOTA_PAYMENT" ||
			first.Payment.Reference != "BANK-001" || !first.Payment.PaidAt.Equal(paidAt) ||
			first.Payment.ScheduleID != first.Schedule.ID {
			t.Errorf("payment = %+v", first.Payment)
		}
		if first.Quota.PaidAmount != 1000 || first.Quota.State != pool.QuotaStateActive {
			t.Errorf("quota after payment = %+v", first.Quota)
		}
		if first.Schedule.Status != "PAID" || first.Schedule.PeriodNo != 1 ||
			first.Schedule.PaidAt == nil || !first.Schedule.PaidAt.Equal(paidAt) {
			t.Errorf("schedule after payment = %+v", first.Schedule)
		}
		assertPoolCount(t, ctx, poolDB, "payments", 1, `SELECT count(*) FROM pool.payments`)
		assertPoolCount(t, ctx, poolDB, "paid schedules", 1,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid AND status = 'PAID'`, quota.ID)

		var transaction ledger.Transaction
		if err := database.WithModuleTx(ctx, poolDB, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			transaction, err = ledger.GetTransaction(ctx, tx, first.Payment.LedgerTransactionID)
			return err
		}); err != nil {
			t.Fatalf("load ledger transaction: %v", err)
		}
		if transaction.ReasonCode != "QUOTA_PAYMENT" || transaction.PolicyVersion != "v1" ||
			transaction.Reference != "BANK-001" || transaction.Currency != "TRY" ||
			transaction.Scale != 2 || !transaction.OccurredAt.Equal(paidAt) {
			t.Errorf("ledger transaction = %+v", transaction)
		}
		if len(transaction.Entries) != 2 {
			t.Fatalf("ledger entries = %+v, want 2", transaction.Entries)
		}
		debit, credit := transaction.Entries[0], transaction.Entries[1]
		if debit.AccountCode != "pool_cash" || debit.Debit != 1000 || debit.Credit != 0 {
			t.Errorf("debit entry = %+v, want pool_cash debit 1000", debit)
		}
		if credit.AccountCode != "participant_savings" || credit.Credit != 1000 || credit.Debit != 0 {
			t.Errorf("credit entry = %+v, want participant_savings credit 1000", credit)
		}
	})

	t.Run("replay returns stored payment and conflict rolls back", func(t *testing.T) {
		var replay pool.RecordPaymentResult
		if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			replay, err = pool.RecordPayment(ctx, tx, firstInput)
			return err
		}); err != nil {
			t.Fatalf("replay payment: %v", err)
		}
		if !replay.Replayed || replay.Payment.ID != first.Payment.ID ||
			replay.Quota.PaidAmount != 1000 || replay.Schedule.Status != "PAID" {
			t.Errorf("replay = %+v", replay)
		}
		assertPoolCount(t, ctx, poolDB, "payments after replay", 1, `SELECT count(*) FROM pool.payments`)
		assertPoolCount(t, ctx, poolDB, "ledger transactions after replay", 1,
			`SELECT count(*) FROM ledger.transactions WHERE idempotency_scope = $1`, pool.ScopeRecordPayment)

		conflict := firstInput
		conflict.PeriodNo = 2
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.RecordPayment(ctx, tx, conflict)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflict error = %v, want ErrIdempotencyConflict", err)
		}
		assertPoolCount(t, ctx, poolDB, "paid schedules after conflict", 1,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid AND status = 'PAID'`, quota.ID)
	})

	t.Run("second payment defaults paid time and policy version", func(t *testing.T) {
		var second pool.RecordPaymentResult
		if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			second, err = pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-2",
				QuotaID:        quota.ID,
				PeriodNo:       2,
			})
			return err
		}); err != nil {
			t.Fatalf("record second payment: %v", err)
		}
		if second.Quota.PaidAmount != 2000 || second.Payment.PolicyVersion != "v1" ||
			second.Payment.PaidAt.IsZero() || second.Schedule.Status != "PAID" {
			t.Errorf("second payment = %+v", second)
		}
	})

	t.Run("already paid schedule and missing schedule are rejected", func(t *testing.T) {
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-duplicate-schedule",
				QuotaID:        quota.ID,
				PeriodNo:       1,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("already paid error = %v, want ErrInvalidTransition", err)
		}
		assertPoolCount(t, ctx, poolDB, "duplicate payment idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeRecordPayment, "payment-duplicate-schedule")
		assertPoolCount(t, ctx, poolDB, "payments after duplicate schedule", 2, `SELECT count(*) FROM pool.payments`)

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-missing-period",
				QuotaID:        quota.ID,
				PeriodNo:       99,
			})
			return err
		})
		if !errors.Is(err, pool.ErrScheduleNotFound) {
			t.Fatalf("missing schedule error = %v, want ErrScheduleNotFound", err)
		}
	})

	t.Run("cancelled schedule and pending quota are rejected", func(t *testing.T) {
		if _, err := poolDB.Exec(ctx, `
			UPDATE pool.schedules SET status = 'CANCELLED', updated_at = now()
			WHERE quota_id = $1::uuid AND period_no = 3`, quota.ID); err != nil {
			t.Fatalf("cancel schedule: %v", err)
		}
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-cancelled-schedule",
				QuotaID:        quota.ID,
				PeriodNo:       3,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("cancelled schedule error = %v, want ErrInvalidTransition", err)
		}

		pendingQuota := createQuota("PAY-Q-PENDING")
		if _, err := poolDB.Exec(ctx, `
			UPDATE pool.quotas SET state = 'PENDING', updated_at = now() WHERE id = $1::uuid`,
			pendingQuota.ID); err != nil {
			t.Fatalf("reset quota to pending: %v", err)
		}
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-pending-quota",
				QuotaID:        pendingQuota.ID,
				PeriodNo:       1,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("pending quota error = %v, want ErrInvalidTransition", err)
		}
	})

	t.Run("paying a delinquent quota restores active state", func(t *testing.T) {
		if _, err := poolDB.Exec(ctx, `
			UPDATE pool.quotas SET state = 'DELINQUENT', updated_at = now() WHERE id = $1::uuid`,
			quota.ID); err != nil {
			t.Fatalf("mark quota delinquent: %v", err)
		}
		var result pool.RecordPaymentResult
		if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			result, err = pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
				IdempotencyKey: "payment-delinquent",
				QuotaID:        quota.ID,
				PeriodNo:       4,
			})
			return err
		}); err != nil {
			t.Fatalf("pay delinquent quota: %v", err)
		}
		if result.Quota.State != pool.QuotaStateActive || result.Quota.PaidAmount != 3000 {
			t.Errorf("delinquent quota after payment = %+v", result.Quota)
		}
	})

	t.Run("payment rows are immutable", func(t *testing.T) {
		if _, err := poolDB.Exec(ctx, `UPDATE pool.payments SET amount = 1 WHERE id = $1::uuid`, first.Payment.ID); err == nil {
			t.Fatal("updating a payment row succeeded, want immutability error")
		}
	})
}
