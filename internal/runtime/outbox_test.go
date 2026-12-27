package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	"github.com/ugurkorkmaz/tranche/internal/runtime"
)

func TestLeases(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	var lease runtime.Lease
	acquired := false
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		lease, acquired, err = runtime.AcquireLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-1",
			TTL:      50 * time.Millisecond,
		})
		return err
	}); err != nil {
		t.Fatalf("acquire lease: %v", err)
	}
	if !acquired || lease.Owner != "worker-1" || lease.LeaseKey != "worker-scan" {
		t.Fatalf("lease = %+v acquired=%v", lease, acquired)
	}

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, ok, err := runtime.AcquireLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-2",
			TTL:      time.Second,
		})
		if err != nil {
			return err
		}
		if ok {
			t.Error("active lease was acquired by another owner")
		}
		_, err = runtime.RenewLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-2",
			TTL:      time.Second,
		})
		return err
	}); !errors.Is(err, runtime.ErrLeaseNotHeld) {
		t.Fatalf("renew by non-owner error = %v, want ErrLeaseNotHeld", err)
	}

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		renewed, err := runtime.RenewLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-1",
			TTL:      time.Second,
		})
		if err != nil {
			return err
		}
		if !renewed.ExpiresAt.After(lease.ExpiresAt) {
			t.Errorf("renewed expiry = %s, want after %s", renewed.ExpiresAt, lease.ExpiresAt)
		}
		return nil
	}); err != nil {
		t.Fatalf("renew lease: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		return runtime.ReleaseLease(ctx, tx, runtime.LeaseRef{LeaseKey: "worker-scan", Owner: "worker-2"})
	}); !errors.Is(err, runtime.ErrLeaseNotHeld) {
		t.Fatalf("release by non-owner error = %v, want ErrLeaseNotHeld", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		return runtime.ReleaseLease(ctx, tx, runtime.LeaseRef{LeaseKey: "worker-scan", Owner: "worker-1"})
	}); err != nil {
		t.Fatalf("release lease: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		next, ok, err := runtime.AcquireLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-2",
			TTL:      10 * time.Millisecond,
		})
		if err != nil {
			return err
		}
		if !ok || next.Owner != "worker-2" {
			t.Errorf("lease after release = %+v acquired=%v", next, ok)
		}
		return nil
	}); err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		next, ok, err := runtime.AcquireLease(ctx, tx, runtime.LeaseInput{
			LeaseKey: "worker-scan",
			Owner:    "worker-3",
			TTL:      time.Second,
		})
		if err != nil {
			return err
		}
		if !ok || next.Owner != "worker-3" {
			t.Errorf("lease after expiry = %+v acquired=%v, want worker-3", next, ok)
		}
		return nil
	}); err != nil {
		t.Fatalf("acquire after expiry: %v", err)
	}

	invalid := []runtime.LeaseInput{
		{LeaseKey: "", Owner: "w", TTL: time.Second},
		{LeaseKey: "k", Owner: "", TTL: time.Second},
		{LeaseKey: "k", Owner: "w", TTL: 0},
		{LeaseKey: "k", Owner: "w", TTL: -time.Second},
		{LeaseKey: "k", Owner: "w", TTL: 1500 * time.Nanosecond},
	}
	for i, input := range invalid {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, _, err := runtime.AcquireLease(ctx, tx, input)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("invalid lease case %d error = %v, want ErrInvalidInput", i, err)
		}
	}
}

func TestOutboxSameTransaction(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	var createdPool pool.Pool
	var event runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "outbox-pool-key",
			Code:             "OUTBOX-POOL-1",
			Name:             "Outbox pool",
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "v1",
		})
		if err != nil {
			return err
		}
		event, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   createdPool.ID,
			EventType:     "PoolCreated",
			DedupeKey:     "pool-created-" + createdPool.Code,
			Payload:       json.RawMessage(`{"code":"OUTBOX-POOL-1"}`),
		})
		return err
	}); err != nil {
		t.Fatalf("commit domain change with outbox event: %v", err)
	}
	if event.ID <= 0 || event.EventID == "" ||
		event.AggregateType != "pool" || event.AggregateID != createdPool.ID ||
		event.EventType != "PoolCreated" || event.DedupeKey != "pool-created-OUTBOX-POOL-1" ||
		event.Status != runtime.OutboxStatusPending || event.Attempts != 0 ||
		!json.Valid(event.Payload) {
		t.Fatalf("outbox event = %+v", event)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		loaded, err := pool.GetPool(ctx, tx, createdPool.ID)
		if err != nil {
			return err
		}
		if loaded.Code != "OUTBOX-POOL-1" {
			t.Errorf("loaded pool = %+v", loaded)
		}
		return nil
	}); err != nil {
		t.Fatalf("get committed pool: %v", err)
	}
	assertRuntimeCount(t, ctx, db, "outbox rows after commit", 1,
		`SELECT count(*) FROM runtime.outbox_events`)

	var duplicate runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		duplicate, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   createdPool.ID,
			EventType:     "PoolCreated",
			DedupeKey:     "pool-created-OUTBOX-POOL-1",
			Payload:       json.RawMessage(`{ "code" : "OUTBOX-POOL-1" }`),
		})
		return err
	}); err != nil {
		t.Fatalf("duplicate outbox event: %v", err)
	}
	if !duplicate.Replayed || duplicate.ID != event.ID || duplicate.EventID != event.EventID {
		t.Errorf("duplicate outbox event = %+v", duplicate)
	}
	assertRuntimeCount(t, ctx, db, "outbox rows after duplicate", 1,
		`SELECT count(*) FROM runtime.outbox_events`)

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   createdPool.ID,
			EventType:     "PoolCreated",
			DedupeKey:     "pool-created-OUTBOX-POOL-1",
			Payload:       json.RawMessage(`{"code":"CHANGED"}`),
		})
		return err
	}); !errors.Is(err, runtime.ErrOutboxDedupeConflict) {
		t.Fatalf("dedupe conflict error = %v, want ErrOutboxDedupeConflict", err)
	}

	rollbackErr := errors.New("rollback domain and outbox")
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		rollbackPool, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "outbox-rollback-key",
			Code:             "OUTBOX-POOL-ROLLBACK",
			Name:             "Rollback pool",
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "v1",
		})
		if err != nil {
			return err
		}
		if _, err := runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   rollbackPool.ID,
			EventType:     "PoolCreated",
			DedupeKey:     "pool-rollback-event",
		}); err != nil {
			return err
		}
		return rollbackErr
	}); !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback transaction error = %v, want sentinel", err)
	}
	assertRuntimeCount(t, ctx, db, "outbox rows after rollback", 1,
		`SELECT count(*) FROM runtime.outbox_events`)
	assertRuntimeCount(t, ctx, db, "rolled back pool rows", 0,
		`SELECT count(*) FROM pool.pools WHERE code = 'OUTBOX-POOL-ROLLBACK'`)

	invalid := []runtime.OutboxEventInput{
		{AggregateType: "", AggregateID: createdPool.ID, EventType: "E", DedupeKey: "d"},
		{AggregateType: "pool", AggregateID: "bad", EventType: "E", DedupeKey: "d"},
		{AggregateType: "pool", AggregateID: createdPool.ID, EventType: "", DedupeKey: "d"},
		{AggregateType: "pool", AggregateID: createdPool.ID, EventType: "E", DedupeKey: ""},
		{AggregateType: "pool", AggregateID: createdPool.ID, EventType: "E", DedupeKey: "d", Payload: json.RawMessage(`bad`)},
	}
	for i, input := range invalid {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtime.WriteOutboxEventInCommand(ctx, tx, input)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("invalid outbox case %d error = %v, want ErrInvalidInput", i, err)
		}
	}
}

func TestOutboxLeaseClaimCrashRecovery(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	var event runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   testEntityA,
			EventType:     "PoolActivated",
			DedupeKey:     "claim-crash-1",
		})
		return err
	}); err != nil {
		t.Fatalf("write outbox event: %v", err)
	}

	var claimed []runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		claimed, err = runtime.ClaimOutboxEvents(ctx, tx, runtime.ClaimOutboxInput{
			Owner:    "worker-a",
			Limit:    1,
			LeaseTTL: 60 * time.Millisecond,
		})
		return err
	}); err != nil {
		t.Fatalf("claim event: %v", err)
	}
	if len(claimed) != 1 || claimed[0].EventID != event.EventID ||
		claimed[0].ClaimedBy != "worker-a" || claimed[0].Attempts != 1 ||
		claimed[0].ClaimedUntil == nil || claimed[0].LastAttemptAt == nil {
		t.Fatalf("claimed events = %+v", claimed)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		again, err := runtime.ClaimOutboxEvents(ctx, tx, runtime.ClaimOutboxInput{
			Owner:    "worker-b",
			Limit:    10,
			LeaseTTL: time.Second,
		})
		if err != nil {
			return err
		}
		if len(again) != 0 {
			t.Errorf("events claimed while lease active = %+v", again)
		}
		return nil
	}); err != nil {
		t.Fatalf("second claim during active lease: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CompleteOutboxEvent(ctx, tx, runtime.CompleteOutboxInput{
			EventID: event.EventID,
			Owner:   "worker-b",
		})
		return err
	}); !errors.Is(err, runtime.ErrOutboxNotOwned) {
		t.Fatalf("complete by non-owner error = %v, want ErrOutboxNotOwned", err)
	}

	time.Sleep(80 * time.Millisecond)
	var reclaimed []runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		reclaimed, err = runtime.ClaimOutboxEvents(ctx, tx, runtime.ClaimOutboxInput{
			Owner:    "worker-b",
			Limit:    1,
			LeaseTTL: time.Second,
		})
		return err
	}); err != nil {
		t.Fatalf("reclaim after lease expiry: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0].EventID != event.EventID ||
		reclaimed[0].ClaimedBy != "worker-b" || reclaimed[0].Attempts != 2 {
		t.Fatalf("reclaimed events = %+v", reclaimed)
	}
	var completed runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		completed, err = runtime.CompleteOutboxEvent(ctx, tx, runtime.CompleteOutboxInput{
			EventID: event.EventID,
			Owner:   "worker-b",
		})
		return err
	}); err != nil {
		t.Fatalf("complete reclaimed event: %v", err)
	}
	if completed.Status != runtime.OutboxStatusPublished || completed.PublishedAt == nil ||
		completed.ClaimedBy != "" || completed.ClaimedUntil != nil {
		t.Errorf("completed event = %+v", completed)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CompleteOutboxEvent(ctx, tx, runtime.CompleteOutboxInput{
			EventID: event.EventID,
			Owner:   "worker-b",
		})
		return err
	}); !errors.Is(err, runtime.ErrOutboxNotOwned) {
		t.Fatalf("second complete error = %v, want ErrOutboxNotOwned", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.GetOutboxEvent(ctx, tx, testEntityB)
		return err
	}); !errors.Is(err, runtime.ErrOutboxEventNotFound) {
		t.Fatalf("missing event error = %v, want ErrOutboxEventNotFound", err)
	}
}

func TestOutboxWorkerRetryAndReplay(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	var event runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   testEntityA,
			EventType:     "PoolActivated",
			DedupeKey:     "worker-retry-1",
			Payload:       json.RawMessage(`{"n":1}`),
		})
		return err
	}); err != nil {
		t.Fatalf("write worker test event: %v", err)
	}
	handlerErr := errors.New("downstream unavailable")
	failingWorker := runtime.Worker{
		Owner:       "worker-1",
		BatchSize:   10,
		LeaseTTL:    time.Minute,
		RetryDelay:  0,
		MaxAttempts: 2,
		Handler: func(context.Context, runtime.OutboxEvent) error {
			return handlerErr
		},
	}
	var result runtime.WorkerResult
	result, err := failingWorker.RunOnce(ctx, db)
	if err != nil {
		t.Fatalf("first failing worker run: %v", err)
	}
	if result.Claimed != 1 || result.Retried != 1 || result.Failed != 0 || result.Published != 0 {
		t.Fatalf("first worker result = %+v", result)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.GetOutboxEvent(ctx, tx, event.EventID)
		return err
	}); err != nil {
		t.Fatalf("get event after first failure: %v", err)
	}
	if event.Status != runtime.OutboxStatusPending || event.Attempts != 1 ||
		event.LastError != handlerErr.Error() || event.ClaimedBy != "" || event.ClaimedUntil != nil {
		t.Fatalf("event after first failure = %+v", event)
	}
	result, err = failingWorker.RunOnce(ctx, db)
	if err != nil {
		t.Fatalf("second failing worker run: %v", err)
	}
	if result.Claimed != 1 || result.Failed != 1 || result.Retried != 0 {
		t.Fatalf("second worker result = %+v", result)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.GetOutboxEvent(ctx, tx, event.EventID)
		return err
	}); err != nil {
		t.Fatalf("get failed event: %v", err)
	}
	if event.Status != runtime.OutboxStatusFailed || event.Attempts != 2 {
		t.Fatalf("event after max attempts = %+v", event)
	}
	result, err = failingWorker.RunOnce(ctx, db)
	if err != nil || result.Claimed != 0 {
		t.Fatalf("worker on failed event result=%+v err=%v", result, err)
	}

	var replayed runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayed, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-1",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay outbox event: %v", err)
	}
	if replayed.Status != runtime.OutboxStatusPending || replayed.LastError != "" ||
		replayed.PublishedAt != nil || replayed.ClaimedBy != "" || replayed.Attempts != 0 {
		t.Errorf("replayed event = %+v", replayed)
	}
	var replayAgain runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayAgain, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-1",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay outbox replay: %v", err)
	}
	if !replayAgain.Replayed || replayAgain.EventID != event.EventID {
		t.Errorf("replay replay = %+v", replayAgain)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-1",
			EventID:        testEntityB,
		})
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting replay error = %v, want ErrIdempotencyConflict", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-missing",
			EventID:        testEntityB,
		})
		return err
	}); !errors.Is(err, runtime.ErrOutboxEventNotFound) {
		t.Fatalf("replay missing event error = %v, want ErrOutboxEventNotFound", err)
	}
	assertRuntimeCount(t, ctx, db, "missing replay idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		runtime.ScopeReplayOutboxEvent, "replay-missing")

	handled := make([]runtime.OutboxEvent, 0)
	successWorker := runtime.Worker{
		Owner:       "worker-2",
		BatchSize:   10,
		LeaseTTL:    time.Minute,
		MaxAttempts: 2,
		Handler: func(_ context.Context, item runtime.OutboxEvent) error {
			handled = append(handled, item)
			return nil
		},
	}
	result, err = successWorker.RunOnce(ctx, db)
	if err != nil {
		t.Fatalf("success worker run: %v", err)
	}
	if result.Claimed != 1 || result.Published != 1 || len(handled) != 1 ||
		handled[0].EventID != event.EventID || handled[0].Attempts != 1 {
		t.Fatalf("success worker result = %+v handled=%+v", result, handled)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.GetOutboxEvent(ctx, tx, event.EventID)
		return err
	}); err != nil {
		t.Fatalf("get published event: %v", err)
	}
	if event.Status != runtime.OutboxStatusPublished || event.PublishedAt == nil ||
		event.Attempts != 1 {
		t.Errorf("published event = %+v", event)
	}
	var republished runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		republished, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-published",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay published event: %v", err)
	}
	if republished.Status != runtime.OutboxStatusPending || republished.PublishedAt != nil ||
		republished.Attempts != 0 {
		t.Errorf("replayed published event = %+v", republished)
	}

	if _, err := (runtime.Worker{Owner: "", Handler: successWorker.Handler}).RunOnce(ctx, db); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("worker missing owner error = %v, want ErrInvalidInput", err)
	}
	if _, err := (runtime.Worker{Owner: "worker-3"}).RunOnce(ctx, db); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("worker missing handler error = %v, want ErrInvalidInput", err)
	}
}

func TestSimRunLifecycle(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	var run runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		run, err = runtime.CreateSimRun(ctx, tx, runtime.CreateSimRunInput{
			IdempotencyKey: "sim-create-1",
			Name:           "Baseline",
			Seed:           42,
			Scenario:       "regular",
		})
		return err
	}); err != nil {
		t.Fatalf("create sim run: %v", err)
	}
	if run.ID == "" || run.Name != "Baseline" || run.Seed != 42 ||
		run.Scenario != "regular" || run.Status != runtime.SimRunStatusPending ||
		run.StartedAt != nil || run.FinishedAt != nil || run.ClockAt != nil {
		t.Fatalf("created sim run = %+v", run)
	}
	var replay runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = runtime.CreateSimRun(ctx, tx, runtime.CreateSimRunInput{
			IdempotencyKey: "sim-create-1",
			Name:           "Baseline",
			Seed:           42,
			Scenario:       "regular",
		})
		return err
	}); err != nil || !replay.Replayed || replay.ID != run.ID {
		t.Fatalf("create sim run replay = %+v err=%v", replay, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CreateSimRun(ctx, tx, runtime.CreateSimRunInput{
			IdempotencyKey: "sim-create-1",
			Name:           "Baseline",
			Seed:           43,
			Scenario:       "regular",
		})
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting sim run error = %v, want ErrIdempotencyConflict", err)
	}

	var started runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		started, err = runtime.StartSimRun(ctx, tx, runtime.StartSimRunInput{
			IdempotencyKey: "sim-start-1",
			SimRunID:       run.ID,
		})
		return err
	}); err != nil {
		t.Fatalf("start sim run: %v", err)
	}
	if started.Status != runtime.SimRunStatusRunning || started.StartedAt == nil ||
		started.ClockAt == nil || started.FinishedAt != nil {
		t.Fatalf("started sim run = %+v", started)
	}
	explicitClock := time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.StartSimRun(ctx, tx, runtime.StartSimRunInput{
			IdempotencyKey: "sim-start-1",
			SimRunID:       run.ID,
			ClockAt:        &explicitClock,
		})
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting start error = %v, want ErrIdempotencyConflict", err)
	}
	var finished runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		finished, err = runtime.FinishSimRun(ctx, tx, runtime.FinishSimRunInput{
			IdempotencyKey:  "sim-finish-1",
			SimRunID:        run.ID,
			Status:          runtime.SimRunStatusCompleted,
			InvariantReport: json.RawMessage(`{"balanced":true}`),
			ClockAt:         &explicitClock,
		})
		return err
	}); err != nil {
		t.Fatalf("finish sim run: %v", err)
	}
	if finished.Status != runtime.SimRunStatusCompleted || finished.FinishedAt == nil ||
		finished.ClockAt == nil || !finished.ClockAt.Equal(explicitClock) ||
		!json.Valid(finished.InvariantReport) {
		t.Fatalf("finished sim run = %+v", finished)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = runtime.FinishSimRun(ctx, tx, runtime.FinishSimRunInput{
			IdempotencyKey:  "sim-finish-1",
			SimRunID:        run.ID,
			Status:          runtime.SimRunStatusCompleted,
			InvariantReport: json.RawMessage(`{"balanced":true}`),
			ClockAt:         &explicitClock,
		})
		return err
	}); err != nil || !replay.Replayed || replay.ID != run.ID {
		t.Fatalf("finish replay = %+v err=%v", replay, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.StartSimRun(ctx, tx, runtime.StartSimRunInput{
			IdempotencyKey: "sim-start-completed",
			SimRunID:       run.ID,
		})
		return err
	}); !errors.Is(err, runtime.ErrInvalidTransition) {
		t.Fatalf("start completed sim run error = %v, want ErrInvalidTransition", err)
	}

	var failedRun runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		failedRun, err = runtime.CreateSimRun(ctx, tx, runtime.CreateSimRunInput{
			IdempotencyKey: "sim-create-failed",
			Name:           "Stress",
			Seed:           7,
			Scenario:       "stress",
		})
		return err
	}); err != nil {
		t.Fatalf("create failed sim run: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.FinishSimRun(ctx, tx, runtime.FinishSimRunInput{
			IdempotencyKey: "sim-finish-pending",
			SimRunID:       failedRun.ID,
			Status:         runtime.SimRunStatusFailed,
		})
		return err
	}); !errors.Is(err, runtime.ErrInvalidTransition) {
		t.Fatalf("finish pending sim run error = %v, want ErrInvalidTransition", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		if _, err := runtime.StartSimRun(ctx, tx, runtime.StartSimRunInput{
			IdempotencyKey: "sim-start-failed",
			SimRunID:       failedRun.ID,
			ClockAt:        &explicitClock,
		}); err != nil {
			return err
		}
		var err error
		failedRun, err = runtime.FinishSimRun(ctx, tx, runtime.FinishSimRunInput{
			IdempotencyKey: "sim-finish-failed",
			SimRunID:       failedRun.ID,
			Status:         runtime.SimRunStatusFailed,
		})
		return err
	}); err != nil {
		t.Fatalf("fail sim run lifecycle: %v", err)
	}
	if failedRun.Status != runtime.SimRunStatusFailed || failedRun.FinishedAt == nil ||
		failedRun.ClockAt == nil || !failedRun.ClockAt.Equal(explicitClock) {
		t.Errorf("failed sim run = %+v", failedRun)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.FinishSimRun(ctx, tx, runtime.FinishSimRunInput{
			IdempotencyKey: "sim-finish-invalid-status",
			SimRunID:       failedRun.ID,
			Status:         runtime.SimRunStatusRunning,
		})
		return err
	}); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("finish invalid status error = %v, want ErrInvalidInput", err)
	}
	var loaded runtime.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		loaded, err = runtime.GetSimRun(ctx, tx, run.ID)
		return err
	}); err != nil || loaded.Status != runtime.SimRunStatusCompleted {
		t.Fatalf("get sim run = %+v err=%v", loaded, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.GetSimRun(ctx, tx, testEntityB)
		return err
	}); !errors.Is(err, runtime.ErrSimRunNotFound) {
		t.Fatalf("missing sim run error = %v, want ErrSimRunNotFound", err)
	}
}

func TestOutboxReplayClaimSafety(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	var event runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   testEntityA,
			EventType:     "PoolActivated",
			DedupeKey:     "replay-claim-safety",
		})
		return err
	}); err != nil {
		t.Fatalf("write replay claim safety event: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ClaimOutboxEvents(ctx, tx, runtime.ClaimOutboxInput{
			Owner:    "worker-a",
			Limit:    10,
			LeaseTTL: 300 * time.Millisecond,
		})
		return err
	}); err != nil {
		t.Fatalf("claim event: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-while-claimed",
			EventID:        event.EventID,
		})
		return err
	}); !errors.Is(err, runtime.ErrOutboxClaimActive) {
		t.Fatalf("replay active claim error = %v, want ErrOutboxClaimActive", err)
	}
	assertRuntimeCount(t, ctx, db, "rejected replay idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		runtime.ScopeReplayOutboxEvent, "replay-while-claimed")
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.GetOutboxEvent(ctx, tx, event.EventID)
		return err
	}); err != nil {
		t.Fatalf("get event during active claim: %v", err)
	}
	if event.Status != runtime.OutboxStatusPending || event.ClaimedBy != "worker-a" ||
		event.ClaimedUntil == nil || event.Attempts != 1 {
		t.Fatalf("event during active claim = %+v", event)
	}

	time.Sleep(350 * time.Millisecond)
	var replayed runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayed, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "replay-after-expiry",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay expired claim: %v", err)
	}
	if replayed.Status != runtime.OutboxStatusPending || replayed.ClaimedBy != "" ||
		replayed.ClaimedUntil != nil || replayed.Attempts != 0 {
		t.Fatalf("replay expired claim event = %+v", replayed)
	}
}

func TestOutboxReplayPartialOutageDrill(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	const dedupeKey = "partial-outage-drill-1"

	var event runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.WriteOutboxEventInCommand(ctx, tx, runtime.OutboxEventInput{
			AggregateType: "pool",
			AggregateID:   testEntityA,
			EventType:     "PoolPaymentRecorded",
			DedupeKey:     dedupeKey,
			Payload:       json.RawMessage(`{"amount":1000}`),
		})
		return err
	}); err != nil {
		t.Fatalf("write outage drill event: %v", err)
	}

	// Simulate a partial outage: the consumer fails and exhausts attempts.
	outageWorker := runtime.Worker{
		Owner:       "outage-worker",
		BatchSize:   10,
		LeaseTTL:    time.Minute,
		RetryDelay:  0,
		MaxAttempts: 1,
		Handler: func(context.Context, runtime.OutboxEvent) error {
			return errors.New("downstream outage")
		},
	}
	result, err := outageWorker.RunOnce(ctx, db)
	if err != nil || result.Claimed != 1 || result.Failed != 1 {
		t.Fatalf("outage worker result=%+v err=%v", result, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = runtime.GetOutboxEvent(ctx, tx, event.EventID)
		return err
	}); err != nil {
		t.Fatalf("get failed event: %v", err)
	}
	if event.Status != runtime.OutboxStatusFailed {
		t.Fatalf("event status after outage = %s, want FAILED", event.Status)
	}

	// Operator replays the failed event; replay is itself idempotent.
	var replayed runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayed, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "outage-replay-1",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay failed event: %v", err)
	}
	if replayed.EventID != event.EventID || replayed.Status != runtime.OutboxStatusPending {
		t.Fatalf("replayed event = %+v", replayed)
	}
	var replayConfirmed runtime.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayConfirmed, err = runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "outage-replay-1",
			EventID:        event.EventID,
		})
		return err
	}); err != nil || !replayConfirmed.Replayed || replayConfirmed.EventID != event.EventID {
		t.Fatalf("confirmed replay = %+v err=%v", replayConfirmed, err)
	}

	// A downstream consumer deduplicates at-least-once deliveries by event_id.
	sideEffects := map[string]int{}
	seenEvents := map[string]bool{}
	deliveries := 0
	consumerWorker := runtime.Worker{
		Owner:       "recovery-worker",
		BatchSize:   10,
		LeaseTTL:    time.Minute,
		MaxAttempts: 3,
		Handler: func(_ context.Context, item runtime.OutboxEvent) error {
			deliveries++
			if seenEvents[item.EventID] {
				return nil
			}
			seenEvents[item.EventID] = true
			sideEffects[item.DedupeKey]++
			return nil
		},
	}
	result, err = consumerWorker.RunOnce(ctx, db)
	if err != nil || result.Published != 1 || deliveries != 1 {
		t.Fatalf("recovery worker result=%+v err=%v deliveries=%d", result, err, deliveries)
	}
	if sideEffects[dedupeKey] != 1 {
		t.Fatalf("side effects after recovery = %d, want 1", sideEffects[dedupeKey])
	}

	// Replaying an already-published event delivers it again, but consumer
	// deduplication keeps side effects exactly once and no new event row.
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ReplayOutboxEvent(ctx, tx, runtime.ReplayOutboxInput{
			IdempotencyKey: "outage-replay-2",
			EventID:        event.EventID,
		})
		return err
	}); err != nil {
		t.Fatalf("replay published event: %v", err)
	}
	result, err = consumerWorker.RunOnce(ctx, db)
	if err != nil || result.Published != 1 || deliveries != 2 {
		t.Fatalf("second recovery worker result=%+v err=%v deliveries=%d", result, err, deliveries)
	}
	if sideEffects[dedupeKey] != 1 {
		t.Fatalf("side effects after duplicate delivery = %d, want 1", sideEffects[dedupeKey])
	}
	assertRuntimeCount(t, ctx, db, "outbox rows for dedupe key", 1,
		`SELECT count(*) FROM runtime.outbox_events WHERE dedupe_key = $1`, dedupeKey)
	assertRuntimeCount(t, ctx, db, "published event rows", 1,
		`SELECT count(*) FROM runtime.outbox_events WHERE event_id = $1::uuid AND status = 'PUBLISHED' AND attempts = 1`,
		event.EventID)
}
