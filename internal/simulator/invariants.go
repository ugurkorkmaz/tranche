package simulator

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

type periodChecks struct {
	conservation  bool
	ledgerBalance bool
	idempotency   bool
}

type periodCheckInput struct {
	period       int32
	periodStart  time.Time
	periodEnd    time.Time
	currency     string
	scale        int32
	closeResult  liquidity.ClosePeriodResult
	closeInput   liquidity.ClosePeriodInput
	firstPayment *paymentReplay
}

// verifyPeriod checks zero-tolerance cash conservation, ledger balance for
// the period window, and idempotent replay of the period's payment and close
// commands. The first failed check stops the run with period and account.
func verifyPeriod(ctx context.Context, db *pgxpool.Pool, input periodCheckInput) (periodChecks, error) {
	var checks periodChecks
	conservation := input.closeResult.Conservation
	if !conservation.Balanced || conservation.Difference != 0 {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "conservation",
			Account: "pool_cash",
			Detail: fmt.Sprintf(
				"balanced=%t difference=%d",
				conservation.Balanced, conservation.Difference,
			),
		}
	}
	checks.conservation = true

	var report ledger.ReconciliationReport
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		report, err = ledger.ReconcilePeriod(ctx, ledgerTx, ledger.Period{
			Start:    input.periodStart,
			End:      input.periodEnd,
			Currency: input.currency,
			Scale:    input.scale,
		})
		return err
	})
	if err != nil {
		account := "pool_cash"
		var reconciliationErr *ledger.ReconciliationError
		if errors.As(err, &reconciliationErr) && len(reconciliationErr.Issues) > 0 &&
			reconciliationErr.Issues[0].AccountCode != "" {
			account = reconciliationErr.Issues[0].AccountCode
		}
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "ledger_balance",
			Account: account,
			Detail:  err.Error(),
		}
	}
	if !report.Balanced || report.TotalDebit != report.TotalCredit {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "ledger_balance",
			Account: "pool_cash",
			Detail: fmt.Sprintf(
				"balanced=%t total_debit=%d total_credit=%d",
				report.Balanced, report.TotalDebit, report.TotalCredit,
			),
		}
	}
	checks.ledgerBalance = true

	if input.firstPayment != nil {
		var replay pool.RecordPaymentResult
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.RecordPayment(ctx, tx, input.firstPayment.input)
			return err
		})
		if err != nil {
			return checks, &InvariantFailure{
				Period:  input.period,
				Check:   "idempotency",
				Account: "pool_cash",
				Detail:  fmt.Sprintf("payment replay failed: %v", err),
			}
		}
		if !replay.Replayed ||
			replay.Payment.ID != input.firstPayment.paymentID ||
			replay.Payment.LedgerTransactionID != input.firstPayment.ledgerTxID {
			return checks, &InvariantFailure{
				Period:  input.period,
				Check:   "idempotency",
				Account: "pool_cash",
				Detail:  "payment replay returned a different result",
			}
		}
	}
	var closeReplay liquidity.ClosePeriodResult
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		closeReplay, err = liquidity.ClosePeriod(ctx, tx, input.closeInput)
		return err
	})
	if err != nil {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "idempotency",
			Account: "pool_cash",
			Detail:  fmt.Sprintf("close-period replay failed: %v", err),
		}
	}
	if !closeReplay.Replayed ||
		closeReplay.ClosingCash != input.closeResult.ClosingCash ||
		closeReplay.Payouts != input.closeResult.Payouts ||
		closeReplay.Conservation.Difference != 0 {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "idempotency",
			Account: "pool_cash",
			Detail:  "close-period replay returned a different result",
		}
	}
	var (
		balances ledger.PoolAccountBalances
		position liquidity.LiquidityPosition
	)
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		balances, err = ledger.PoolLedgerBalances(ctx, ledgerTx, input.closeInput.PoolID)
		if err != nil {
			return err
		}
		position, err = liquidity.GetLiquidityPosition(ctx, tx, input.closeInput.PoolID)
		return err
	})
	if err != nil {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "ledger_reconciliation",
			Account: "pool_cash",
			Detail:  fmt.Sprintf("load ledger balances: %v", err),
		}
	}
	var expectedReserve, expectedBridge int64
	if position.Reserve != nil {
		expectedReserve = position.Reserve.AvailableAmount
	}
	for _, tranche := range position.BridgeTranches {
		switch tranche.State {
		case liquidity.BridgeTrancheStateDrawn,
			liquidity.BridgeTrancheStatePartiallyRepaid,
			liquidity.BridgeTrancheStateOverdueEscalated:
			expectedBridge += tranche.OutstandingAmount
		}
	}
	if balances.PoolCash != input.closeResult.ClosingCash ||
		balances.ReserveBuffer != expectedReserve ||
		balances.BridgePayable != expectedBridge {
		return checks, &InvariantFailure{
			Period:  input.period,
			Check:   "ledger_reconciliation",
			Account: "pool_cash",
			Detail: fmt.Sprintf(
				"pool_cash ledger=%d closing=%d reserve ledger=%d persisted=%d bridge ledger=%d outstanding=%d",
				balances.PoolCash, input.closeResult.ClosingCash,
				balances.ReserveBuffer, expectedReserve,
				balances.BridgePayable, expectedBridge,
			),
		}
	}
	checks.idempotency = true
	return checks, nil
}
