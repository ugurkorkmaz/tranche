package api_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
)

func TestPoolBaselineAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	_, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()

	poolClient := poolv1.NewPoolServiceClient(conn)
	created, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "baseline-api-pool-1",
		Code:             "BASELINE-API-1",
		Name:             "Baseline API pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := created.Pool.Id
	if _, err := db.Exec(ctx, `
		DELETE FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, poolID); err != nil {
		t.Fatalf("simulate legacy pool without ledger state: %v", err)
	}

	ledgerClient := ledgerv1.NewLedgerServiceClient(conn)
	entries := []*ledgerv1.PoolBaselineEntry{
		{AccountCode: "pool_cash", Debit: 1000},
		{AccountCode: "opening_balance_equity", Credit: 1000},
	}
	_, err = ledgerClient.InitializePoolBaseline(ctx, &ledgerv1.InitializePoolBaselineRequest{
		PoolId:                     poolID,
		IdempotencyKey:             "baseline-api-missing-attestation",
		Entries:                    entries,
		PolicyVersion:              "v1",
		OpeningPeriod:              3,
		ConfirmOpeningTrialBalance: false,
	})
	if err == nil {
		t.Fatal("baseline without trial-balance attestation succeeded")
	}
	if got := status.Code(err); got != codes.InvalidArgument {
		t.Fatalf("missing attestation code = %v, want InvalidArgument (%v)", got, err)
	}
	_, err = ledgerClient.InitializePoolBaseline(ctx, &ledgerv1.InitializePoolBaselineRequest{
		PoolId:                     poolID,
		IdempotencyKey:             "baseline-api-invalid-period",
		Entries:                    entries,
		PolicyVersion:              "v1",
		OpeningPeriod:              0,
		ConfirmOpeningTrialBalance: true,
	})
	if err == nil {
		t.Fatal("baseline with zero opening_period succeeded")
	}
	if got := status.Code(err); got != codes.InvalidArgument {
		t.Fatalf("invalid opening period code = %v, want InvalidArgument (%v)", got, err)
	}

	request := &ledgerv1.InitializePoolBaselineRequest{
		PoolId:                     poolID,
		IdempotencyKey:             "baseline-api-1",
		Entries:                    entries,
		PolicyVersion:              "v1",
		OpeningPeriod:              3,
		ConfirmOpeningTrialBalance: true,
	}
	baseline, err := ledgerClient.InitializePoolBaseline(ctx, request)
	if err != nil {
		t.Fatalf("initialize baseline: %v", err)
	}
	if baseline.Transaction == nil || baseline.Transaction.Id == "" ||
		len(baseline.Transaction.Entries) != 2 {
		t.Fatalf("baseline response = %+v", baseline)
	}
	replay, err := ledgerClient.InitializePoolBaseline(ctx, request)
	if err != nil || replay.Transaction.Id != baseline.Transaction.Id {
		t.Fatalf("baseline replay = %+v err=%v", replay, err)
	}
	conflict := &ledgerv1.InitializePoolBaselineRequest{
		PoolId:                     request.PoolId,
		IdempotencyKey:             request.IdempotencyKey,
		Entries:                    entries,
		PolicyVersion:              request.PolicyVersion,
		OpeningPeriod:              4,
		ConfirmOpeningTrialBalance: true,
	}
	_, err = ledgerClient.InitializePoolBaseline(ctx, conflict)
	requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

	var openPeriod int32
	var baselineID string
	if err := db.QueryRow(ctx, `
		SELECT open_period, COALESCE(baseline_transaction_id::text, '')
		FROM ledger.pool_ledgers WHERE pool_id = $1::uuid`, poolID).Scan(&openPeriod, &baselineID); err != nil {
		t.Fatalf("read pool ledger: %v", err)
	}
	if openPeriod != 3 || baselineID != baseline.Transaction.Id {
		t.Errorf("pool ledger open_period=%d baseline=%s", openPeriod, baselineID)
	}

	liquidityClient := liquidityv1.NewLiquidityServiceClient(conn)
	closed, err := liquidityClient.ClosePeriod(ctx, &liquidityv1.ClosePeriodRequest{
		PoolId: poolID, IdempotencyKey: "baseline-api-close-3", Period: 3,
		Currency:      &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		PolicyVersion: "v1", SlipDeltaPeriods: 1,
	})
	if err != nil {
		t.Fatalf("close opening period 3: %v", err)
	}
	if closed.OpeningCash != 1000 || closed.ClosingCash != 1000 ||
		closed.Conservation == nil || !closed.Conservation.Balanced {
		t.Fatalf("close opening period response = %+v conservation=%+v", closed, closed.Conservation)
	}
	_, err = liquidityClient.ClosePeriod(ctx, &liquidityv1.ClosePeriodRequest{
		PoolId: poolID, IdempotencyKey: "baseline-api-close-2", Period: 2,
		Currency:      &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		PolicyVersion: "v1", SlipDeltaPeriods: 1,
	})
	requireGRPCDetail(t, err, codes.FailedPrecondition, "FAILED_PRECONDITION")
}
