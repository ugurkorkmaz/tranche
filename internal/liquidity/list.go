package liquidity

import (
	"context"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ListBridgeFacilities returns bridge facilities ordered by creation time
// descending, then id.
func ListBridgeFacilities(ctx context.Context, tx *database.Tx) ([]BridgeFacility, error) {
	liquidityTx, err := liquidityReadScope(tx)
	if err != nil {
		return nil, err
	}
	rows, err := liquidityTx.Query(ctx, `
		SELECT `+facilityColumns+`
		FROM bridge_facilities
		ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("liquidity: list bridge facilities: %w", err)
	}
	defer rows.Close()
	facilities := make([]BridgeFacility, 0)
	for rows.Next() {
		facility, err := scanBridgeFacility(rows)
		if err != nil {
			return nil, fmt.Errorf("liquidity: scan bridge facility: %w", err)
		}
		facilities = append(facilities, facility)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("liquidity: iterate bridge facilities: %w", err)
	}
	return facilities, nil
}
