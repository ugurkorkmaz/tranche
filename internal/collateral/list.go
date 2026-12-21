package collateral

import (
	"context"
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ListCollaterals returns collateral records ordered by creation time
// descending, then id. An empty quotaID matches every quota.
func ListCollaterals(ctx context.Context, tx *database.Tx, quotaID string) ([]Collateral, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return nil, err
	}
	quotaID = strings.TrimSpace(quotaID)
	query := `
		SELECT ` + collateralColumns + `
		FROM collaterals`
	args := make([]any, 0, 1)
	if quotaID != "" {
		if err := validateUUID("quota_id", quotaID); err != nil {
			return nil, err
		}
		args = append(args, quotaID)
		query += ` WHERE quota_id = $1::uuid`
	}
	query += ` ORDER BY created_at DESC, id`
	rows, err := collateralTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("collateral: list collaterals: %w", err)
	}
	defer rows.Close()
	collaterals := make([]Collateral, 0)
	for rows.Next() {
		item, err := scanCollateral(rows)
		if err != nil {
			return nil, fmt.Errorf("collateral: scan collateral: %w", err)
		}
		collaterals = append(collaterals, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("collateral: iterate collaterals: %w", err)
	}
	return collaterals, nil
}

// ListDefaults returns defaults ordered by opening time descending, then id.
// An empty quotaID matches every quota. List items have an empty action list;
// call GetDefault for the ordered trail.
func ListDefaults(ctx context.Context, tx *database.Tx, quotaID string) ([]Default, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return nil, err
	}
	quotaID = strings.TrimSpace(quotaID)
	query := `
		SELECT ` + defaultColumns + `
		FROM defaults`
	args := make([]any, 0, 1)
	if quotaID != "" {
		if err := validateUUID("quota_id", quotaID); err != nil {
			return nil, err
		}
		args = append(args, quotaID)
		query += ` WHERE quota_id = $1::uuid`
	}
	query += ` ORDER BY opened_at DESC, id`
	rows, err := collateralTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("collateral: list defaults: %w", err)
	}
	defer rows.Close()
	defaults := make([]Default, 0)
	for rows.Next() {
		item, err := scanDefault(rows)
		if err != nil {
			return nil, fmt.Errorf("collateral: scan default: %w", err)
		}
		item.Actions = make([]DefaultAction, 0)
		defaults = append(defaults, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("collateral: iterate defaults: %w", err)
	}
	return defaults, nil
}
