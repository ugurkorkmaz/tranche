package policy

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ListSigningKeys returns registered public signing keys ordered by id.
func ListSigningKeys(ctx context.Context, tx *database.Tx) ([]SigningKey, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return nil, err
	}
	rows, err := policyTx.Query(ctx, `
		SELECT id, algorithm, public_key, status, created_at, retired_at
		FROM signing_keys
		ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("policy: list signing keys: %w", err)
	}
	defer rows.Close()
	keys := make([]SigningKey, 0)
	for rows.Next() {
		var (
			key       SigningKey
			retiredAt sql.NullTime
		)
		if err := rows.Scan(
			&key.ID,
			&key.Algorithm,
			&key.PublicKey,
			&key.Status,
			&key.CreatedAt,
			&retiredAt,
		); err != nil {
			return nil, fmt.Errorf("policy: scan signing key: %w", err)
		}
		if retiredAt.Valid {
			retired := retiredAt.Time
			key.RetiredAt = &retired
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("policy: iterate signing keys: %w", err)
	}
	return keys, nil
}
