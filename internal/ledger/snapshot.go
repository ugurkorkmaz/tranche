package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// SnapshotInput selects the time and currency for a ledger snapshot.
type SnapshotInput struct {
	AsOf     time.Time `json:"as_of"`
	Currency string    `json:"currency"`
	Scale    int32     `json:"scale"`
}

// Snapshot is an immutable stored view of account balances at a point in time.
type Snapshot struct {
	ID                string          `json:"id"`
	AsOf              time.Time       `json:"as_of"`
	LastTransactionID string          `json:"last_transaction_id,omitempty"`
	Payload           json.RawMessage `json:"payload"`
	Checksum          []byte          `json:"checksum"`
	CreatedAt         time.Time       `json:"created_at"`
}

type snapshotPayload struct {
	AsOf        time.Time        `json:"as_of"`
	Currency    string           `json:"currency"`
	Scale       int32            `json:"scale"`
	Accounts    []AccountBalance `json:"accounts"`
	TotalDebit  int64            `json:"total_debit"`
	TotalCredit int64            `json:"total_credit"`
}

// CreateSnapshot computes deterministic account balances up to AsOf, checks the
// zero-tolerance balance rule, and appends an immutable snapshot row with a
// SHA-256 checksum of the canonical JSON payload.
func CreateSnapshot(ctx context.Context, tx *database.ModuleTx, input SnapshotInput) (Snapshot, error) {
	if err := requireLedgerTx(tx); err != nil {
		return Snapshot{}, err
	}
	if input.AsOf.IsZero() {
		return Snapshot{}, fmt.Errorf("ledger: snapshot as_of is required")
	}
	if err := validateCurrencyScale(input.Currency, input.Scale); err != nil {
		return Snapshot{}, err
	}

	asOf := input.AsOf.UTC()
	balances, err := queryAccountBalancesUpTo(ctx, tx, asOf, input.Currency, input.Scale)
	if err != nil {
		return Snapshot{}, err
	}
	payload := snapshotPayload{
		AsOf:     asOf,
		Currency: input.Currency,
		Scale:    input.Scale,
		Accounts: balances,
	}
	for _, balance := range balances {
		payload.TotalDebit += balance.Debit
		payload.TotalCredit += balance.Credit
	}
	if payload.TotalDebit != payload.TotalCredit {
		return Snapshot{}, fmt.Errorf(
			"ledger: snapshot balances are not balanced: debit %d, credit %d",
			payload.TotalDebit, payload.TotalCredit,
		)
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return Snapshot{}, fmt.Errorf("ledger: encode snapshot payload: %w", err)
	}
	checksum := sha256.Sum256(raw)

	snapshot := Snapshot{
		AsOf:     asOf,
		Payload:  raw,
		Checksum: checksum[:],
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO snapshots (as_of, last_transaction_id, payload, checksum)
		VALUES (
			$1,
			(
				SELECT t.id
				FROM transactions t
				WHERE t.occurred_at <= $1
				  AND t.currency = $2
				  AND t.amount_scale = $3
				ORDER BY t.occurred_at DESC, t.id DESC
				LIMIT 1
			),
			$4,
			$5
		)
		RETURNING id::text, COALESCE(last_transaction_id::text, ''), created_at`,
		asOf, input.Currency, input.Scale, raw, checksum[:],
	).Scan(&snapshot.ID, &snapshot.LastTransactionID, &snapshot.CreatedAt)
	if err != nil {
		return Snapshot{}, fmt.Errorf("ledger: insert snapshot: %w", err)
	}
	return snapshot, nil
}

func queryAccountBalancesUpTo(ctx context.Context, tx *database.ModuleTx, asOf time.Time, currency string, scale int32) ([]AccountBalance, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.code, SUM(e.debit)::bigint, SUM(e.credit)::bigint
		FROM entries e
		JOIN transactions t ON t.id = e.transaction_id
		JOIN accounts a ON a.id = e.account_id
		WHERE t.occurred_at <= $1
		  AND t.currency = $2
		  AND t.amount_scale = $3
		GROUP BY a.id, a.code
		ORDER BY a.code`, asOf, currency, scale)
	if err != nil {
		return nil, fmt.Errorf("ledger: query snapshot balances: %w", err)
	}
	defer rows.Close()

	balances := make([]AccountBalance, 0)
	for rows.Next() {
		var balance AccountBalance
		if err := rows.Scan(&balance.AccountID, &balance.AccountCode, &balance.Debit, &balance.Credit); err != nil {
			return nil, fmt.Errorf("ledger: scan snapshot balance: %w", err)
		}
		balance.Net = balance.Debit - balance.Credit
		balances = append(balances, balance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: iterate snapshot balances: %w", err)
	}
	return balances, nil
}
