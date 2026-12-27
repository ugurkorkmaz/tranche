package ledger

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

var (
	// ErrIdempotencyConflict means the key was used before with a different request hash.
	ErrIdempotencyConflict = errors.New("ledger: idempotency key reused with a different request")
	// ErrIdempotencyIncomplete means the stored record has no completed response yet.
	ErrIdempotencyIncomplete = errors.New("ledger: idempotency record is incomplete")
	// ErrIdempotencyNotClaimed means completion was requested without a matching open claim.
	ErrIdempotencyNotClaimed = errors.New("ledger: idempotency record is not claimed")
)

// IdempotencyReplay is the stored response for a repeated command.
type IdempotencyReplay struct {
	Status int
	Body   []byte
}

// IdempotencyClaim is the result of claiming a command key inside a transaction.
// Exactly one of Claimed or Replay is set.
type IdempotencyClaim struct {
	Claimed bool
	Replay  *IdempotencyReplay
}

// ClaimIdempotency claims an idempotency key for a command in the current
// transaction. The first caller must complete the claim with CompleteIdempotency
// in the same transaction. A later caller with the same request hash gets the
// stored response; a different hash is a conflict.
func ClaimIdempotency(ctx context.Context, tx *database.ModuleTx, scope, key string, requestHash []byte) (IdempotencyClaim, error) {
	if tx == nil {
		return IdempotencyClaim{}, fmt.Errorf("ledger: transaction is nil")
	}
	if tx.Module() != database.Ledger {
		return IdempotencyClaim{}, fmt.Errorf("ledger: idempotency requires the ledger module, got %q", tx.Module())
	}
	if strings.TrimSpace(scope) == "" {
		return IdempotencyClaim{}, fmt.Errorf("ledger: idempotency scope is required")
	}
	if strings.TrimSpace(key) == "" {
		return IdempotencyClaim{}, fmt.Errorf("ledger: idempotency key is required")
	}
	if len(requestHash) == 0 {
		return IdempotencyClaim{}, fmt.Errorf("ledger: idempotency request hash is required")
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (scope, idempotency_key, request_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (scope, idempotency_key) DO NOTHING`, scope, key, requestHash)
	if err != nil {
		return IdempotencyClaim{}, fmt.Errorf("ledger: claim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return IdempotencyClaim{Claimed: true}, nil
	}

	var (
		storedHash  []byte
		status      sql.NullInt16
		body        []byte
		completedAt sql.NullTime
	)
	err = tx.QueryRow(ctx, `
		SELECT request_hash, response_status, response_body, completed_at
		FROM idempotency_keys
		WHERE scope = $1 AND idempotency_key = $2`, scope, key).Scan(
		&storedHash, &status, &body, &completedAt,
	)
	if err != nil {
		return IdempotencyClaim{}, fmt.Errorf("ledger: read idempotency key: %w", err)
	}
	if !bytes.Equal(storedHash, requestHash) {
		return IdempotencyClaim{}, ErrIdempotencyConflict
	}
	if !completedAt.Valid || !status.Valid {
		return IdempotencyClaim{}, ErrIdempotencyIncomplete
	}

	return IdempotencyClaim{
		Replay: &IdempotencyReplay{
			Status: int(status.Int16),
			Body:   body,
		},
	}, nil
}

// CompleteIdempotency stores the command response on an open claim. It must run
// in the same transaction as ClaimIdempotency before commit. A completed key
// cannot be completed again.
func CompleteIdempotency(ctx context.Context, tx *database.ModuleTx, scope, key string, status int, body []byte) error {
	if tx == nil {
		return fmt.Errorf("ledger: transaction is nil")
	}
	if tx.Module() != database.Ledger {
		return fmt.Errorf("ledger: idempotency requires the ledger module, got %q", tx.Module())
	}
	if strings.TrimSpace(scope) == "" {
		return fmt.Errorf("ledger: idempotency scope is required")
	}
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("ledger: idempotency key is required")
	}
	if status < 100 || status > 599 {
		return fmt.Errorf("ledger: response status %d is outside 100-599", status)
	}
	if len(body) > 0 && !json.Valid(body) {
		return fmt.Errorf("ledger: response body is not valid JSON")
	}

	var bodyArg any
	if len(body) > 0 {
		bodyArg = body
	}

	tag, err := tx.Exec(ctx, `
		UPDATE idempotency_keys
		SET response_status = $3, response_body = $4, completed_at = now()
		WHERE scope = $1 AND idempotency_key = $2 AND completed_at IS NULL`,
		scope, key, status, bodyArg)
	if err != nil {
		return fmt.Errorf("ledger: complete idempotency key: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrIdempotencyNotClaimed
	}
	return nil
}

// ClaimCommand claims a command idempotency key using the JSON-encoded request
// hash, prefixing errors with the caller's package name.
func ClaimCommand(ctx context.Context, tx *database.ModuleTx, prefix, scope, key string, hashInput any) (IdempotencyClaim, error) {
	requestHash, err := hashRequest(hashInput)
	if err != nil {
		if cause := errors.Unwrap(err); cause != nil {
			err = cause
		}
		return IdempotencyClaim{}, fmt.Errorf("%s: hash request: %w", prefix, err)
	}
	claim, err := ClaimIdempotency(ctx, tx, scope, key, requestHash)
	if err != nil {
		return IdempotencyClaim{}, fmt.Errorf("%s: claim %s: %w", prefix, scope, err)
	}
	return claim, nil
}

// CompleteCommand serializes a command response and stores it on the open
// claim, prefixing errors with the caller's package name.
func CompleteCommand(ctx context.Context, tx *database.ModuleTx, prefix, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("%s: encode idempotent response: %w", prefix, err)
	}
	if err := CompleteIdempotency(ctx, tx, scope, key, status, body); err != nil {
		return fmt.Errorf("%s: complete %s: %w", prefix, scope, err)
	}
	return nil
}

// ReplayResult decodes a stored idempotency response body into T. The optional
// prefix scopes errors (default "ledger"); a missing replay returns an error
// instead of panicking.
func ReplayResult[T any](claim IdempotencyClaim, prefix ...string) (T, error) {
	var result T
	source := "ledger"
	if len(prefix) > 0 && prefix[0] != "" {
		source = prefix[0]
	}
	if claim.Replay == nil {
		return result, fmt.Errorf("%s: decode idempotent response: replay is missing", source)
	}
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("%s: decode idempotent response: %w", source, err)
	}
	return result, nil
}
