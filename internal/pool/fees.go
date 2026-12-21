package pool

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const maxParticipationFeeBps = 10000

var (
	// ErrInvalidFee means participation fee terms are invalid.
	ErrInvalidFee = errors.New("pool: invalid participation fee")
)

// ParticipationFeeSummary aggregates participation fee totals for one
// currency and scale.
type ParticipationFeeSummary struct {
	Currency              string `json:"currency"`
	Scale                 int32  `json:"scale"`
	ExpectedFee           int64  `json:"expected_fee"`
	CollectedFee          int64  `json:"collected_fee"`
	OutstandingFee        int64  `json:"outstanding_fee"`
	CollectedInstallments int64  `json:"collected_installments"`
	TotalCollected        int64  `json:"total_collected"`
	QuotaCount            int32  `json:"quota_count"`
}

// CalculateParticipationFee returns the total participation fee for a quota:
// fixed amount plus percentage of the target amount in basis points, rounded
// half up to the nearest minor unit using integer math only.
func CalculateParticipationFee(targetAmount, fixed int64, bps int32) (int64, error) {
	if targetAmount <= 0 {
		return 0, fmt.Errorf("%w: target_amount must be positive", ErrInvalidFee)
	}
	if fixed < 0 {
		return 0, fmt.Errorf("%w: participation_fee_fixed must not be negative", ErrInvalidFee)
	}
	if bps < 0 || bps > maxParticipationFeeBps {
		return 0, fmt.Errorf(
			"%w: participation_fee_bps must be between 0 and %d", ErrInvalidFee, maxParticipationFeeBps,
		)
	}
	var percent int64
	if bps > 0 {
		if targetAmount > (math.MaxInt64-5000)/int64(bps) {
			return 0, fmt.Errorf("%w: percentage fee overflows int64", ErrInvalidFee)
		}
		percent = (targetAmount*int64(bps) + 5000) / 10000
	}
	if fixed > math.MaxInt64-percent {
		return 0, fmt.Errorf("%w: participation fee overflows int64", ErrInvalidFee)
	}
	return fixed + percent, nil
}

// DistributeParticipationFee splits a total fee across installment periods.
// Earlier periods receive the remainder minor units so the sum is exact.
func DistributeParticipationFee(total int64, count int32) ([]int64, error) {
	if total < 0 {
		return nil, fmt.Errorf("%w: total fee must not be negative", ErrInvalidFee)
	}
	if count <= 0 {
		return nil, fmt.Errorf("%w: installment count must be positive", ErrInvalidFee)
	}
	base := total / int64(count)
	remainder := total % int64(count)
	fees := make([]int64, count)
	for i := range fees {
		fees[i] = base
		if int64(i) < remainder {
			fees[i]++
		}
	}
	return fees, nil
}

// GetParticipationFeeSummary aggregates expected, collected, and outstanding
// participation fees across quotas, optionally scoped to one pool.
func GetParticipationFeeSummary(ctx context.Context, tx *database.Tx, poolID string) ([]ParticipationFeeSummary, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return nil, err
	}
	poolID = strings.TrimSpace(poolID)
	query := `
		SELECT currency, amount_scale,
		       COALESCE(SUM(participation_fee_total), 0)::bigint,
		       COALESCE(SUM(fee_paid_amount), 0)::bigint,
		       COALESCE(SUM(paid_amount), 0)::bigint,
		       COUNT(*)::integer
		FROM quotas`
	args := make([]any, 0, 1)
	if poolID != "" {
		if err := validateUUID("pool_id", poolID); err != nil {
			return nil, err
		}
		query += ` WHERE pool_id = $1::uuid`
		args = append(args, poolID)
	}
	query += ` GROUP BY currency, amount_scale ORDER BY currency, amount_scale`
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: fee summary: %w", err)
	}
	defer rows.Close()
	items := make([]ParticipationFeeSummary, 0)
	for rows.Next() {
		var item ParticipationFeeSummary
		if err := rows.Scan(
			&item.Currency,
			&item.Scale,
			&item.ExpectedFee,
			&item.CollectedFee,
			&item.CollectedInstallments,
			&item.QuotaCount,
		); err != nil {
			return nil, fmt.Errorf("pool: scan fee summary: %w", err)
		}
		item.OutstandingFee = item.ExpectedFee - item.CollectedFee
		if item.OutstandingFee < 0 {
			item.OutstandingFee = 0
		}
		item.TotalCollected = item.CollectedInstallments + item.CollectedFee
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate fee summary: %w", err)
	}
	return items, nil
}
