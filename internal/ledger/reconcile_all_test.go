package ledger_test

import (
	"context"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

func TestReconcileAll(t *testing.T) {
	pool, _ := openLedgerTestPool(t)
	ctx := context.Background()

	reconcile := func() ([]ledger.ReconciliationReport, error) {
		t.Helper()
		var reports []ledger.ReconciliationReport
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			reports, err = ledger.ReconcileAll(ctx, tx)
			return err
		})
		return reports, err
	}

	empty, err := reconcile()
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty reconcile = %+v err=%v", empty, err)
	}

	firstAt := time.Date(2030, 1, 15, 10, 0, 0, 0, time.UTC)
	secondAt := time.Date(2030, 1, 16, 10, 0, 0, 0, time.UTC)
	inputs := []ledger.PostTransactionInput{
		{
			IdempotencyKey: "reconcile-all-try-1",
			TransactionInput: ledger.TransactionInput{
				Description: "first TRY posting",
				Currency:    "TRY",
				Scale:       2,
				ReasonCode:  "FUNDED_BY_RESERVE",
				OccurredAt:  &firstAt,
				Postings: []ledger.PostingInput{
					{AccountCode: "pool_cash", Debit: 1000},
					{AccountCode: "org_fee_revenue", Credit: 1000},
				},
			},
		},
		{
			IdempotencyKey: "reconcile-all-try-2",
			TransactionInput: ledger.TransactionInput{
				Description: "second TRY posting",
				Currency:    "TRY",
				Scale:       2,
				ReasonCode:  "FUNDED_BY_RESERVE",
				OccurredAt:  &secondAt,
				Postings: []ledger.PostingInput{
					{AccountCode: "pool_cash", Debit: 500},
					{AccountCode: "org_fee_revenue", Credit: 500},
				},
			},
		},
		{
			IdempotencyKey: "reconcile-all-usd-1",
			TransactionInput: ledger.TransactionInput{
				Description: "USD posting",
				Currency:    "USD",
				Scale:       2,
				ReasonCode:  "FUNDED_BY_RESERVE",
				OccurredAt:  &firstAt,
				Postings: []ledger.PostingInput{
					{AccountCode: "pool_cash", Debit: 250},
					{AccountCode: "org_fee_revenue", Credit: 250},
				},
			},
		},
	}
	for i, input := range inputs {
		if err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.PostTransaction(ctx, tx, input)
			return err
		}); err != nil {
			t.Fatalf("post transaction %d: %v", i, err)
		}
	}

	reports, err := reconcile()
	if err != nil {
		t.Fatalf("reconcile all: %v", err)
	}
	if len(reports) != 2 {
		t.Fatalf("reports len = %d, want 2", len(reports))
	}
	if reports[0].Period.Currency != "TRY" || reports[1].Period.Currency != "USD" {
		t.Errorf("currency order = %s, %s", reports[0].Period.Currency, reports[1].Period.Currency)
	}
	tryReport := reports[0]
	if !tryReport.Balanced || tryReport.TotalDebit != 1500 || tryReport.TotalCredit != 1500 {
		t.Errorf("TRY report = %+v", tryReport)
	}
	if !tryReport.Period.Start.Equal(firstAt) || !tryReport.Period.End.Equal(secondAt.Add(time.Microsecond)) {
		t.Errorf("TRY period = %+v", tryReport.Period)
	}
	usdReport := reports[1]
	if !usdReport.Balanced || usdReport.TotalDebit != 250 || usdReport.TotalCredit != 250 {
		t.Errorf("USD report = %+v", usdReport)
	}
	if !usdReport.Period.Start.Equal(firstAt) || !usdReport.Period.End.Equal(firstAt.Add(time.Microsecond)) {
		t.Errorf("USD period = %+v", usdReport.Period)
	}
	if _, err := ledger.ReconcileAll(ctx, nil); err == nil {
		t.Fatal("nil transaction error = nil, want error")
	}
}
