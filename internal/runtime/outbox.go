package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ErrOutboxClaimActive means replay was rejected while a worker claim is live.
var ErrOutboxClaimActive = errors.New("runtime: outbox event has an active claim")

func outboxColumns(prefix string) string {
	if prefix != "" {
		prefix += "."
	}
	return prefix + "id, " +
		prefix + "event_id::text, " +
		prefix + "aggregate_type, " +
		prefix + "aggregate_id::text, " +
		prefix + "event_type, " +
		prefix + "dedupe_key, " +
		prefix + "payload, " +
		prefix + "status, " +
		prefix + "attempts, " +
		prefix + "available_at, " +
		"COALESCE(" + prefix + "claimed_by, ''), " +
		prefix + "claimed_until, " +
		prefix + "last_attempt_at, " +
		prefix + "published_at, " +
		"COALESCE(" + prefix + "last_error, ''), " +
		prefix + "created_at"
}

// WriteOutboxEventInCommand inserts an outbox event inside the caller's
// transaction. A duplicate dedupe key returns the existing event with
// Replayed=true when the request content matches; changed content conflicts.
func WriteOutboxEventInCommand(ctx context.Context, tx *database.Tx, input OutboxEventInput) (OutboxEvent, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return OutboxEvent{}, err
	}
	aggregateType := strings.TrimSpace(input.AggregateType)
	aggregateID := strings.TrimSpace(input.AggregateID)
	eventType := strings.TrimSpace(input.EventType)
	dedupeKey := strings.TrimSpace(input.DedupeKey)
	if aggregateType == "" || eventType == "" || dedupeKey == "" {
		return OutboxEvent{}, fmt.Errorf(
			"%w: aggregate_type, event_type, and dedupe_key are required", ErrInvalidInput,
		)
	}
	if err := validateUUID("aggregate_id", aggregateID); err != nil {
		return OutboxEvent{}, err
	}
	payload, err := normalizeMetadata(input.Payload)
	if err != nil {
		return OutboxEvent{}, err
	}
	var availableArg any
	if input.AvailableAt != nil {
		available := input.AvailableAt.UTC()
		availableArg = available
	}

	event, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		INSERT INTO outbox_events (
			aggregate_type, aggregate_id, event_type, dedupe_key, payload, available_at
		)
		VALUES ($1, $2::uuid, $3, $4, $5::jsonb, COALESCE($6::timestamptz, now()))
		ON CONFLICT (dedupe_key) DO NOTHING
		RETURNING `+outboxColumns(""),
		aggregateType, aggregateID, eventType, dedupeKey, []byte(payload), availableArg,
	))
	if err == nil {
		return event, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OutboxEvent{}, fmt.Errorf("runtime: insert outbox event: %w", err)
	}

	existing, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		SELECT `+outboxColumns("")+`
		FROM outbox_events
		WHERE dedupe_key = $1`, dedupeKey))
	if err != nil {
		return OutboxEvent{}, fmt.Errorf("runtime: load existing outbox event: %w", err)
	}
	var samePayload bool
	if err := runtimeTx.QueryRow(ctx, `
		SELECT payload = $2::jsonb
		FROM outbox_events
		WHERE dedupe_key = $1`, dedupeKey, []byte(payload)).Scan(&samePayload); err != nil {
		return OutboxEvent{}, fmt.Errorf("runtime: compare outbox payload: %w", err)
	}
	if existing.AggregateType != aggregateType || existing.AggregateID != aggregateID ||
		existing.EventType != eventType || !samePayload {
		return OutboxEvent{}, fmt.Errorf("%w: %s", ErrOutboxDedupeConflict, dedupeKey)
	}
	existing.Replayed = true
	return existing, nil
}

// ClaimOutboxEvents leases pending outbox events for one owner. Rows locked by
// another transaction are skipped, and active claims from other workers are
// not selected until their lease expires.
func ClaimOutboxEvents(ctx context.Context, tx *database.Tx, input ClaimOutboxInput) ([]OutboxEvent, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return nil, err
	}
	owner := strings.TrimSpace(input.Owner)
	if owner == "" {
		return nil, fmt.Errorf("%w: owner is required", ErrInvalidInput)
	}
	if input.Limit <= 0 || input.Limit > 100 {
		return nil, fmt.Errorf("%w: limit must be between 1 and 100", ErrInvalidInput)
	}
	micros, err := durationMicros("lease_ttl", input.LeaseTTL, false)
	if err != nil {
		return nil, err
	}
	rows, err := runtimeTx.Query(ctx, `
		WITH candidates AS (
			SELECT id
			FROM outbox_events
			WHERE status = 'PENDING'
			  AND available_at <= now()
			  AND (claimed_until IS NULL OR claimed_until <= now())
			ORDER BY available_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT $2
		)
		UPDATE outbox_events e
		SET claimed_by = $1,
		    claimed_until = now() + ($3 * interval '1 microsecond'),
		    last_attempt_at = now(),
		    attempts = e.attempts + 1
		FROM candidates c
		WHERE e.id = c.id
		RETURNING `+outboxColumns("e"), owner, input.Limit, micros)
	if err != nil {
		return nil, fmt.Errorf("runtime: claim outbox events: %w", err)
	}
	defer rows.Close()
	events := make([]OutboxEvent, 0)
	for rows.Next() {
		event, err := scanOutboxEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: scan claimed outbox event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtime: iterate claimed outbox events: %w", err)
	}
	sort.Slice(events, func(i, j int) bool { return events[i].ID < events[j].ID })
	return events, nil
}

// CompleteOutboxEvent marks a claimed event PUBLISHED when the caller still
// owns the claim.
func CompleteOutboxEvent(ctx context.Context, tx *database.Tx, input CompleteOutboxInput) (OutboxEvent, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return OutboxEvent{}, err
	}
	eventID := strings.TrimSpace(input.EventID)
	if err := validateUUID("event_id", eventID); err != nil {
		return OutboxEvent{}, err
	}
	owner := strings.TrimSpace(input.Owner)
	if owner == "" {
		return OutboxEvent{}, fmt.Errorf("%w: owner is required", ErrInvalidInput)
	}
	event, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		UPDATE outbox_events
		SET status = 'PUBLISHED',
		    published_at = now(),
		    claimed_by = NULL,
		    claimed_until = NULL,
		    last_error = NULL
		WHERE event_id = $1::uuid
		  AND claimed_by = $2
		  AND status = 'PENDING'
		RETURNING `+outboxColumns(""), eventID, owner))
	if err == nil {
		return event, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OutboxEvent{}, fmt.Errorf("runtime: complete outbox event: %w", err)
	}
	if _, lookupErr := getOutboxEvent(ctx, runtimeTx, eventID); errors.Is(lookupErr, ErrOutboxEventNotFound) {
		return OutboxEvent{}, lookupErr
	} else if lookupErr != nil {
		return OutboxEvent{}, lookupErr
	}
	return OutboxEvent{}, fmt.Errorf("%w: %s", ErrOutboxNotOwned, eventID)
}

// FailOutboxEvent records a processing error, clears the claim, and schedules
// a retry or marks the event FAILED when max attempts were reached.
func FailOutboxEvent(ctx context.Context, tx *database.Tx, input FailOutboxInput) (OutboxEvent, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return OutboxEvent{}, err
	}
	eventID := strings.TrimSpace(input.EventID)
	if err := validateUUID("event_id", eventID); err != nil {
		return OutboxEvent{}, err
	}
	owner := strings.TrimSpace(input.Owner)
	if owner == "" {
		return OutboxEvent{}, fmt.Errorf("%w: owner is required", ErrInvalidInput)
	}
	if input.MaxAttempts <= 0 {
		return OutboxEvent{}, fmt.Errorf("%w: max_attempts must be positive", ErrInvalidInput)
	}
	delayMicros, err := durationMicros("retry_delay", input.RetryDelay, true)
	if err != nil {
		return OutboxEvent{}, err
	}
	errorMessage := strings.TrimSpace(input.Error)
	if errorMessage == "" {
		errorMessage = "outbox handler failed"
	}
	event, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		UPDATE outbox_events
		SET status = CASE WHEN attempts >= $4 THEN 'FAILED' ELSE 'PENDING' END,
		    available_at = now() + ($3 * interval '1 microsecond'),
		    last_error = $5,
		    claimed_by = NULL,
		    claimed_until = NULL
		WHERE event_id = $1::uuid
		  AND claimed_by = $2
		  AND status = 'PENDING'
		RETURNING `+outboxColumns(""),
		eventID, owner, delayMicros, input.MaxAttempts, errorMessage))
	if err == nil {
		return event, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OutboxEvent{}, fmt.Errorf("runtime: fail outbox event: %w", err)
	}
	if _, lookupErr := getOutboxEvent(ctx, runtimeTx, eventID); errors.Is(lookupErr, ErrOutboxEventNotFound) {
		return OutboxEvent{}, lookupErr
	} else if lookupErr != nil {
		return OutboxEvent{}, lookupErr
	}
	return OutboxEvent{}, fmt.Errorf("%w: %s", ErrOutboxNotOwned, eventID)
}

// ReplayOutboxEvent requeues one event as PENDING using caller-owned
// idempotency. Active worker claims are rejected; expired claims are cleared.
// Replay resets the retry budget so exhausted FAILED events can be retried.
func ReplayOutboxEvent(ctx context.Context, tx *database.Tx, input ReplayOutboxInput) (OutboxEvent, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return OutboxEvent{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return OutboxEvent{}, err
	}
	eventID := strings.TrimSpace(input.EventID)
	if err := validateUUID("event_id", eventID); err != nil {
		return OutboxEvent{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeReplayOutboxEvent, key, struct {
		EventID string `json:"event_id"`
	}{EventID: eventID})
	if err != nil {
		return OutboxEvent{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[OutboxEvent](claim)
		if err != nil {
			return OutboxEvent{}, err
		}
		result.Replayed = true
		return result, nil
	}
	event, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		UPDATE outbox_events
		SET status = 'PENDING',
		    available_at = now(),
		    attempts = 0,
		    claimed_by = NULL,
		    claimed_until = NULL,
		    published_at = NULL,
		    last_error = NULL
		WHERE event_id = $1::uuid
		  AND (claimed_until IS NULL OR claimed_until <= now())
		RETURNING `+outboxColumns(""), eventID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			existing, lookupErr := getOutboxEvent(ctx, runtimeTx, eventID)
			if errors.Is(lookupErr, ErrOutboxEventNotFound) {
				return OutboxEvent{}, lookupErr
			}
			if lookupErr != nil {
				return OutboxEvent{}, lookupErr
			}
			until := "unknown"
			if existing.ClaimedUntil != nil {
				until = existing.ClaimedUntil.UTC().Format(time.RFC3339Nano)
			}
			return OutboxEvent{}, fmt.Errorf(
				"%w: %s is claimed by %q until %s; retry after the claim expires",
				ErrOutboxClaimActive, eventID, existing.ClaimedBy, until,
			)
		}
		return OutboxEvent{}, fmt.Errorf("runtime: replay outbox event: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeReplayOutboxEvent, key, statusOK, event); err != nil {
		return OutboxEvent{}, err
	}
	return event, nil
}

// GetOutboxEvent loads one outbox event by event id.
func GetOutboxEvent(ctx context.Context, tx *database.Tx, eventID string) (OutboxEvent, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return OutboxEvent{}, err
	}
	eventID = strings.TrimSpace(eventID)
	if err := validateUUID("event_id", eventID); err != nil {
		return OutboxEvent{}, err
	}
	return getOutboxEvent(ctx, runtimeTx, eventID)
}

func getOutboxEvent(ctx context.Context, runtimeTx *database.ModuleTx, eventID string) (OutboxEvent, error) {
	event, err := scanOutboxEvent(runtimeTx.QueryRow(ctx, `
		SELECT `+outboxColumns("")+`
		FROM outbox_events
		WHERE event_id = $1::uuid`, eventID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return OutboxEvent{}, fmt.Errorf("%w: %s", ErrOutboxEventNotFound, eventID)
		}
		return OutboxEvent{}, fmt.Errorf("runtime: load outbox event: %w", err)
	}
	return event, nil
}

func scanOutboxEvent(row pgx.Row) (OutboxEvent, error) {
	var (
		event         OutboxEvent
		payload       []byte
		claimedUntil  sql.NullTime
		lastAttemptAt sql.NullTime
		publishedAt   sql.NullTime
	)
	err := row.Scan(
		&event.ID,
		&event.EventID,
		&event.AggregateType,
		&event.AggregateID,
		&event.EventType,
		&event.DedupeKey,
		&payload,
		&event.Status,
		&event.Attempts,
		&event.AvailableAt,
		&event.ClaimedBy,
		&claimedUntil,
		&lastAttemptAt,
		&publishedAt,
		&event.LastError,
		&event.CreatedAt,
	)
	if err != nil {
		return OutboxEvent{}, err
	}
	event.Payload = json.RawMessage(payload)
	if claimedUntil.Valid {
		value := claimedUntil.Time
		event.ClaimedUntil = &value
	}
	if lastAttemptAt.Valid {
		value := lastAttemptAt.Time
		event.LastAttemptAt = &value
	}
	if publishedAt.Valid {
		value := publishedAt.Time
		event.PublishedAt = &value
	}
	return event, nil
}
