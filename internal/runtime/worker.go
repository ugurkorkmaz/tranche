package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// OutboxHandler processes one claimed outbox event. Handlers should be
// idempotent by event id or dedupe key because delivery is at-least-once.
type OutboxHandler func(ctx context.Context, event OutboxEvent) error

// Worker claims outbox events in batches, invokes a handler, and records
// publish or retry/failure state.
type Worker struct {
	Owner       string
	BatchSize   int32
	LeaseTTL    time.Duration
	RetryDelay  time.Duration
	MaxAttempts int32
	Handler     OutboxHandler
}

// WorkerResult reports one worker batch.
type WorkerResult struct {
	Claimed   int `json:"claimed"`
	Published int `json:"published"`
	Retried   int `json:"retried"`
	Failed    int `json:"failed"`
}

// RunOnce claims one batch, processes each event, and returns counters. Claimed
// events are committed before processing so handler failures are recorded and
// worker crashes leave reclaimable leases.
func (w Worker) RunOnce(ctx context.Context, db *pgxpool.Pool) (WorkerResult, error) {
	owner := strings.TrimSpace(w.Owner)
	if owner == "" {
		return WorkerResult{}, fmt.Errorf("%w: worker owner is required", ErrInvalidInput)
	}
	if w.Handler == nil {
		return WorkerResult{}, fmt.Errorf("%w: worker handler is required", ErrInvalidInput)
	}
	if w.BatchSize == 0 {
		w.BatchSize = 10
	}
	if w.BatchSize < 0 {
		return WorkerResult{}, fmt.Errorf("%w: batch_size must be positive", ErrInvalidInput)
	}
	if w.LeaseTTL == 0 {
		w.LeaseTTL = 30 * time.Second
	}
	if w.RetryDelay < 0 {
		return WorkerResult{}, fmt.Errorf("%w: retry_delay must not be negative", ErrInvalidInput)
	}
	if w.MaxAttempts == 0 {
		w.MaxAttempts = 5
	}
	if w.MaxAttempts < 0 {
		return WorkerResult{}, fmt.Errorf("%w: max_attempts must be positive", ErrInvalidInput)
	}

	var events []OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		events, err = ClaimOutboxEvents(ctx, tx, ClaimOutboxInput{
			Owner:    owner,
			Limit:    w.BatchSize,
			LeaseTTL: w.LeaseTTL,
		})
		return err
	}); err != nil {
		return WorkerResult{}, err
	}
	result := WorkerResult{Claimed: len(events)}
	for _, event := range events {
		handlerErr := w.Handler(ctx, event)
		if handlerErr == nil {
			if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := CompleteOutboxEvent(ctx, tx, CompleteOutboxInput{
					EventID: event.EventID,
					Owner:   owner,
				})
				return err
			}); err != nil {
				return result, err
			}
			result.Published++
			continue
		}
		var updated OutboxEvent
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			updated, err = FailOutboxEvent(ctx, tx, FailOutboxInput{
				EventID:     event.EventID,
				Owner:       owner,
				Error:       handlerErr.Error(),
				RetryDelay:  w.RetryDelay,
				MaxAttempts: w.MaxAttempts,
			})
			return err
		}); err != nil {
			return result, err
		}
		if updated.Status == OutboxStatusFailed {
			result.Failed++
		} else {
			result.Retried++
		}
	}
	return result, nil
}
