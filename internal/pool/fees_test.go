package pool_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestCalculateParticipationFee(t *testing.T) {
	cases := []struct {
		name     string
		target   int64
		fixed    int64
		bps      int32
		expected int64
	}{
		{"zero", 1200000, 0, 0, 0},
		{"fixed only", 1200000, 50000, 0, 50000},
		{"percent only", 1200000, 0, 200, 24000},
		{"combined", 1200000, 50000, 200, 74000},
		{"half up rounding", 101, 0, 50, 1},
		{"round down below half", 99, 0, 50, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pool.CalculateParticipationFee(tc.target, tc.fixed, tc.bps)
			if err != nil {
				t.Fatalf("calculate fee: %v", err)
			}
			if got != tc.expected {
				t.Fatalf("fee = %d, want %d", got, tc.expected)
			}
		})
	}
	if _, err := pool.CalculateParticipationFee(0, 0, 100); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("zero target error = %v, want ErrInvalidFee", err)
	}
	if _, err := pool.CalculateParticipationFee(1000, -1, 0); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("negative fixed error = %v, want ErrInvalidFee", err)
	}
	if _, err := pool.CalculateParticipationFee(1000, 0, 10001); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("bps above cap error = %v, want ErrInvalidFee", err)
	}
	if _, err := pool.CalculateParticipationFee(math.MaxInt64, 0, 1); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("overflow error = %v, want ErrInvalidFee", err)
	}
}

func TestDistributeParticipationFee(t *testing.T) {
	fees, err := pool.DistributeParticipationFee(29000, 12)
	if err != nil {
		t.Fatalf("distribute fee: %v", err)
	}
	var sum int64
	for i, fee := range fees {
		if i < 8 && fee != 2417 {
			t.Errorf("fee[%d] = %d, want 2417", i, fee)
		}
		if i >= 8 && fee != 2416 {
			t.Errorf("fee[%d] = %d, want 2416", i, fee)
		}
		sum += fee
	}
	if sum != 29000 {
		t.Fatalf("fee sum = %d, want 29000", sum)
	}
	if _, err := pool.DistributeParticipationFee(-1, 2); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("negative fee error = %v, want ErrInvalidFee", err)
	}
	if _, err := pool.DistributeParticipationFee(10, 0); !errors.Is(err, pool.ErrInvalidFee) {
		t.Errorf("zero count error = %v, want ErrInvalidFee", err)
	}
}

func TestParticipationFeeCampaignQuotaPaymentAndSummary(t *testing.T) {
	poolDB, _ := openPoolTestPool(t)
	ctx := context.Background()

	var campaign pool.Campaign
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		campaign, err = pool.CreateCampaign(ctx, tx, pool.CreateCampaignInput{
			IdempotencyKey:        "fee-campaign-1",
			Code:                  "FEE-CAM-1",
			Name:                  "Fee campaign",
			ProductType:           "SAVINGS",
			Currency:              "TRY",
			Scale:                 2,
			TermMonths:            12,
			InstallmentAmount:     100000,
			TargetAmount:          1200000,
			TargetPeriod:          3,
			DeliveryStrategy:      pool.DeliveryStrategySequential,
			ReserveTarget:         500000,
			BridgeCap:             5000000,
			ParticipationFeeFixed: 5000,
			ParticipationFeeBps:   200,
			PolicyVersion:         "v1",
		})
		return err
	}); err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	if campaign.ParticipationFeeFixed != 5000 || campaign.ParticipationFeeBps != 200 ||
		campaign.ParticipationFeeTotal != 29000 {
		t.Fatalf("campaign fees = %+v", campaign)
	}
	if _, err := pool.CreateCampaign(ctx, func() *database.Tx { return nil }(), pool.CreateCampaignInput{}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Errorf("nil tx error = %v, want ErrInvalidInput", err)
	}

	var createdPool pool.Pool
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "fee-pool-1",
			Code:             "FEE-POOL-1",
			Name:             "Fee pool",
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "v1",
			StartsOn:         "2030-01-31",
		})
		if err != nil {
			return err
		}
		createdPool, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: "fee-pool-activate",
			PoolID:         createdPool.ID,
		})
		return err
	}); err != nil {
		t.Fatalf("create and activate pool: %v", err)
	}

	var quota pool.Quota
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		quota, err = pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:        "fee-quota-1",
			PoolID:                createdPool.ID,
			QuotaNo:               "FEE-Q-1",
			ParticipantID:         "11111111-1111-1111-1111-111111111111",
			TargetAmount:          1200000,
			InstallmentAmount:     100000,
			InstallmentCount:      12,
			TargetPeriod:          3,
			DeliveryStrategy:      pool.DeliveryStrategySequential,
			PolicyVersion:         "v1",
			ParticipationFeeFixed: 5000,
			ParticipationFeeBps:   200,
		})
		if err != nil {
			return err
		}
		quota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "fee-quota-active",
			QuotaID:        quota.ID,
			TargetState:    pool.QuotaStateActive,
		})
		return err
	}); err != nil {
		t.Fatalf("create quota: %v", err)
	}
	if quota.ParticipationFeeFixed != 5000 || quota.ParticipationFeeBps != 200 ||
		quota.ParticipationFeeTotal != 29000 || quota.FeePaidAmount != 0 {
		t.Fatalf("quota fees = %+v", quota)
	}

	var schedules []pool.Schedule
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		schedules, err = pool.ListSchedules(ctx, tx, quota.ID)
		return err
	}); err != nil {
		t.Fatalf("list schedules: %v", err)
	}
	if len(schedules) != 12 {
		t.Fatalf("schedule count = %d, want 12", len(schedules))
	}
	var feeSum int64
	for i, schedule := range schedules {
		if i == 0 && schedule.FeeAmount != 2417 {
			t.Errorf("first schedule fee = %d, want 2417", schedule.FeeAmount)
		}
		if i == 11 && schedule.FeeAmount != 2416 {
			t.Errorf("last schedule fee = %d, want 2416", schedule.FeeAmount)
		}
		feeSum += schedule.FeeAmount
	}
	if feeSum != 29000 {
		t.Fatalf("schedule fee sum = %d, want 29000", feeSum)
	}

	payInput := pool.RecordPaymentInput{
		IdempotencyKey: "fee-payment-1",
		QuotaID:        quota.ID,
		PeriodNo:       1,
		Reference:      "FEE-BANK-1",
	}
	var first pool.RecordPaymentResult
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		first, err = pool.RecordPayment(ctx, tx, payInput)
		return err
	}); err != nil {
		t.Fatalf("record payment: %v", err)
	}
	if first.Payment.Amount != 100000 || first.Payment.FeeAmount != 2417 ||
		first.Payment.TotalAmount != 102417 {
		t.Fatalf("payment amounts = %+v", first.Payment)
	}
	if first.Quota.PaidAmount != 100000 || first.Quota.FeePaidAmount != 2417 {
		t.Fatalf("quota after payment = %+v", first.Quota)
	}
	var transaction ledger.Transaction
	if err := database.WithModuleTx(ctx, poolDB, database.Ledger, func(tx *database.ModuleTx) error {
		var err error
		transaction, err = ledger.GetTransaction(ctx, tx, first.Payment.LedgerTransactionID)
		return err
	}); err != nil {
		t.Fatalf("load ledger transaction: %v", err)
	}
	if len(transaction.Entries) != 3 {
		t.Fatalf("ledger entries = %+v, want 3", transaction.Entries)
	}
	entries := map[string]ledger.Entry{}
	for _, entry := range transaction.Entries {
		entries[entry.AccountCode] = entry
	}
	if cash := entries["pool_cash"]; cash.Debit != 102417 || cash.Credit != 0 {
		t.Errorf("pool_cash entry = %+v", cash)
	}
	if savings := entries["participant_savings"]; savings.Credit != 100000 || savings.Debit != 0 {
		t.Errorf("participant_savings entry = %+v", savings)
	}
	if revenue := entries["org_fee_revenue"]; revenue.Credit != 2417 || revenue.Debit != 0 {
		t.Errorf("org_fee_revenue entry = %+v", revenue)
	}

	// Replay does not double-post or double-collect.
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		replay, err := pool.RecordPayment(ctx, tx, payInput)
		if err != nil {
			return err
		}
		if !replay.Replayed || replay.Payment.ID != first.Payment.ID ||
			replay.Quota.FeePaidAmount != 2417 {
			t.Errorf("replay = %+v", replay)
		}
		return nil
	}); err != nil {
		t.Fatalf("replay payment: %v", err)
	}
	assertPoolCount(t, ctx, poolDB, "fee payments", 1,
		`SELECT count(*) FROM pool.payments WHERE quota_id = $1::uuid`, quota.ID)

	var summary []pool.ParticipationFeeSummary
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		var err error
		summary, err = pool.GetParticipationFeeSummary(ctx, tx, createdPool.ID)
		return err
	}); err != nil {
		t.Fatalf("fee summary: %v", err)
	}
	if len(summary) != 1 {
		t.Fatalf("summary rows = %+v, want 1", summary)
	}
	item := summary[0]
	if item.Currency != "TRY" || item.Scale != 2 || item.ExpectedFee != 29000 ||
		item.CollectedFee != 2417 || item.OutstandingFee != 26583 ||
		item.CollectedInstallments != 100000 || item.TotalCollected != 102417 ||
		item.QuotaCount != 1 {
		t.Fatalf("summary = %+v", item)
	}
	if err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
		_, err := pool.GetParticipationFeeSummary(ctx, tx, "not-a-uuid")
		return err
	}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Errorf("invalid pool filter error = %v, want ErrInvalidInput", err)
	}
}
