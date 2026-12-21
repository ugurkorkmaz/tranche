package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ReconcileAll reconciles every currency and scale present in the ledger over
// its full transaction time range with zero tolerance. Reports are ordered by
// currency and scale. Any drift error is returned together with all reports
// that were computed.
func ReconcileAll(ctx context.Context, tx *database.Tx) ([]ReconciliationReport, error) {
	if tx == nil {
		return nil, fmt.Errorf("ledger: transaction is nil")
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	type bucket struct {
		currency string
		scale    int32
		start    time.Time
		end      time.Time
	}
	rows, err := ledgerTx.Query(ctx, `
		SELECT currency, amount_scale, MIN(occurred_at), MAX(occurred_at)
		FROM transactions
		GROUP BY currency, amount_scale
		ORDER BY currency, amount_scale`)
	if err != nil {
		return nil, fmt.Errorf("ledger: query reconciliation buckets: %w", err)
	}
	buckets := make([]bucket, 0)
	for rows.Next() {
		var item bucket
		if err := rows.Scan(&item.currency, &item.scale, &item.start, &item.end); err != nil {
			rows.Close()
			return nil, fmt.Errorf("ledger: scan reconciliation bucket: %w", err)
		}
		buckets = append(buckets, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("ledger: iterate reconciliation buckets: %w", err)
	}
	rows.Close()

	reports := make([]ReconciliationReport, 0, len(buckets))
	errs := make([]error, 0)
	for _, item := range buckets {
		start := item.start.UTC()
		end := item.end.UTC().Add(time.Microsecond)
		if !start.Before(end) {
			end = start.Add(time.Microsecond)
		}
		report, err := ReconcilePeriod(ctx, ledgerTx, Period{
			Start:    start,
			End:      end,
			Currency: item.currency,
			Scale:    item.scale,
		})
		reports = append(reports, report)
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return reports, errors.Join(errs...)
	}
	return reports, nil
}
