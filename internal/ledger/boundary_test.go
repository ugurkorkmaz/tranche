package ledger_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

func postBoundaryTransaction(t *testing.T, pool *pgxpool.Pool, key string, occurred time.Time, amount int64) string {
	t.Helper()
	ctx := context.Background()
	var transactionID string
	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		result, err := ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
			IdempotencyKey: key,
			TransactionInput: ledger.TransactionInput{
				Description:   "boundary transaction " + key,
				Currency:      "TRY",
				Scale:         2,
				PolicyVersion: "v1",
				ReasonCode:    "FUNDED_BY_RESERVE",
				OccurredAt:    &occurred,
				Postings: []ledger.PostingInput{
					{AccountCode: "test_asset", Debit: amount},
					{AccountCode: "test_liability", Credit: amount},
				},
			},
		})
		if err != nil {
			return err
		}
		transactionID = result.Transaction.ID
		return nil
	})
	if err != nil {
		t.Fatalf("post boundary transaction %s: %v", key, err)
	}
	return transactionID
}

func TestReconciliationBoundaries(t *testing.T) {
	pool, _ := openLedgerTestPool(t)
	ctx := context.Background()
	start := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2031, 2, 1, 0, 0, 0, 0, time.UTC)
	postBoundaryTransaction(t, pool, "reconcile-at-start", start, 1000)
	postBoundaryTransaction(t, pool, "reconcile-at-end", end, 500)

	var report ledger.ReconciliationReport
	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		var err error
		report, err = ledger.ReconcilePeriod(ctx, tx, ledger.Period{
			Start:    start,
			End:      end,
			Currency: "TRY",
			Scale:    2,
		})
		return err
	})
	if err != nil {
		t.Fatalf("reconcile boundary period: %v", err)
	}
	if !report.Balanced || report.TotalDebit != 1000 || report.TotalCredit != 1000 {
		t.Fatalf("report = %+v, want balanced totals 1000/1000 (start included, end excluded)", report)
	}
}

func TestSnapshotBoundaries(t *testing.T) {
	pool, _ := openLedgerTestPool(t)
	ctx := context.Background()
	asOf := time.Date(2031, 3, 1, 12, 0, 0, 0, time.UTC)
	atAsOfID := postBoundaryTransaction(t, pool, "snapshot-at-asof", asOf, 2000)
	postBoundaryTransaction(t, pool, "snapshot-after-asof", asOf.Add(time.Second), 900)

	var snapshot ledger.Snapshot
	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		var err error
		snapshot, err = ledger.CreateSnapshot(ctx, tx, ledger.SnapshotInput{
			AsOf:     asOf,
			Currency: "TRY",
			Scale:    2,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create boundary snapshot: %v", err)
	}
	if snapshot.LastTransactionID != atAsOfID {
		t.Fatalf("last_transaction_id = %q, want %q (as_of included, after excluded)", snapshot.LastTransactionID, atAsOfID)
	}
	var payload struct {
		TotalDebit  int64 `json:"total_debit"`
		TotalCredit int64 `json:"total_credit"`
	}
	if err := json.Unmarshal(snapshot.Payload, &payload); err != nil {
		t.Fatalf("decode snapshot payload: %v", err)
	}
	if payload.TotalDebit != 2000 || payload.TotalCredit != 2000 {
		t.Fatalf("payload totals = %d/%d, want 2000/2000 (as_of included, after excluded)", payload.TotalDebit, payload.TotalCredit)
	}
}
