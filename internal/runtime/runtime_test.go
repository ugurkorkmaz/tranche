package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/runtime"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

const (
	testEntityA = "11111111-0000-0000-0000-000000000001"
	testEntityB = "22222222-0000-0000-0000-000000000002"
)

func TestVirtualClock(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	var before runtime.VirtualClock
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		before, err = runtime.GetVirtualClock(ctx, tx)
		return err
	}); err != nil {
		t.Fatalf("get virtual clock: %v", err)
	}
	if before.NowAt.IsZero() || before.Tick != 0 {
		t.Fatalf("initial clock = %+v, want nonzero now and tick 0", before)
	}

	advanceInput := runtime.AdvanceClockInput{IdempotencyKey: "advance-1", AdvanceBy: time.Hour}
	var first runtime.VirtualClock
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = runtime.AdvanceVirtualClock(ctx, tx, advanceInput)
		return err
	}); err != nil {
		t.Fatalf("advance clock: %v", err)
	}
	if !first.NowAt.Equal(before.NowAt.Add(time.Hour)) || first.Tick != 1 || first.Replayed {
		t.Fatalf("advanced clock = %+v, want %+v tick 1", first, before.NowAt.Add(time.Hour))
	}
	var replay runtime.VirtualClock
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = runtime.AdvanceVirtualClock(ctx, tx, advanceInput)
		return err
	}); err != nil {
		t.Fatalf("replay advance clock: %v", err)
	}
	if !replay.Replayed || replay.Tick != 1 || !replay.NowAt.Equal(first.NowAt) {
		t.Errorf("clock replay = %+v, want same tick/time marked replayed", replay)
	}
	conflicting := advanceInput
	conflicting.AdvanceBy = 2 * time.Hour
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.AdvanceVirtualClock(ctx, tx, conflicting)
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting clock advance error = %v, want ErrIdempotencyConflict", err)
	}

	var second runtime.VirtualClock
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		second, err = runtime.AdvanceVirtualClock(ctx, tx, runtime.AdvanceClockInput{
			IdempotencyKey: "advance-2",
			AdvanceBy:      30 * time.Minute,
		})
		return err
	}); err != nil {
		t.Fatalf("second clock advance: %v", err)
	}
	if !second.NowAt.Equal(first.NowAt.Add(30*time.Minute)) || second.Tick != 2 {
		t.Errorf("second clock = %+v, want tick 2", second)
	}
	var loaded runtime.VirtualClock
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		loaded, err = runtime.GetVirtualClock(ctx, tx)
		return err
	}); err != nil {
		t.Fatalf("get clock after advances: %v", err)
	}
	if loaded.Tick != 2 || !loaded.NowAt.Equal(second.NowAt) {
		t.Errorf("loaded clock = %+v, want %+v", loaded, second)
	}

	cases := []runtime.AdvanceClockInput{
		{IdempotencyKey: "advance-invalid-0", AdvanceBy: 0},
		{IdempotencyKey: "advance-invalid-neg", AdvanceBy: -time.Second},
		{IdempotencyKey: "advance-invalid-ns", AdvanceBy: 1500 * time.Nanosecond},
		{IdempotencyKey: "", AdvanceBy: time.Second},
	}
	for _, input := range cases {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtime.AdvanceVirtualClock(ctx, tx, input)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("advance %+v error = %v, want ErrInvalidInput", input, err)
		}
	}
	assertRuntimeCount(t, ctx, db, "invalid advance idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'advance-invalid-%'`,
		runtime.ScopeAdvanceVirtualClock)
	if _, err := runtime.GetVirtualClock(ctx, nil); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("nil tx clock error = %v, want ErrInvalidInput", err)
	}
}

func TestBranches(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	input := runtime.CreateBranchInput{IdempotencyKey: "branch-1", Code: "B-1", Name: "Main Branch"}
	var first runtime.Branch
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = runtime.CreateBranch(ctx, tx, input)
		return err
	}); err != nil {
		t.Fatalf("create branch: %v", err)
	}
	if first.ID == "" || first.Code != "B-1" || first.Name != "Main Branch" || !first.Active || first.Replayed {
		t.Fatalf("branch = %+v", first)
	}
	var replay runtime.Branch
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = runtime.CreateBranch(ctx, tx, input)
		return err
	}); err != nil {
		t.Fatalf("replay branch: %v", err)
	}
	if !replay.Replayed || replay.ID != first.ID {
		t.Errorf("branch replay = %+v", replay)
	}
	conflicting := input
	conflicting.Name = "Changed"
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CreateBranch(ctx, tx, conflicting)
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting branch error = %v, want ErrIdempotencyConflict", err)
	}
	duplicate := input
	duplicate.IdempotencyKey = "branch-duplicate"
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CreateBranch(ctx, tx, duplicate)
		return err
	}); !errors.Is(err, runtime.ErrBranchExists) {
		t.Fatalf("duplicate branch error = %v, want ErrBranchExists", err)
	}
	assertRuntimeCount(t, ctx, db, "duplicate branch idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		runtime.ScopeCreateBranch, duplicate.IdempotencyKey)

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.CreateBranch(ctx, tx, runtime.CreateBranchInput{
			IdempotencyKey: "branch-2",
			Code:           "A-1",
			Name:           "Alpha Branch",
		})
		return err
	}); err != nil {
		t.Fatalf("create second branch: %v", err)
	}
	var branches []runtime.Branch
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		branches, err = runtime.ListBranches(ctx, tx)
		return err
	}); err != nil {
		t.Fatalf("list branches: %v", err)
	}
	if len(branches) != 2 || branches[0].Code != "A-1" || branches[1].Code != "B-1" {
		t.Errorf("branches = %+v, want A-1 then B-1", branches)
	}

	invalid := []runtime.CreateBranchInput{
		{IdempotencyKey: "branch-invalid-0", Code: "", Name: "Name"},
		{IdempotencyKey: "branch-invalid-1", Code: "C-1", Name: ""},
		{IdempotencyKey: "", Code: "C-1", Name: "Name"},
	}
	for _, in := range invalid {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtime.CreateBranch(ctx, tx, in)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("invalid branch %+v error = %v, want ErrInvalidInput", in, err)
		}
	}
	if _, err := runtime.ListBranches(ctx, nil); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("nil tx list error = %v, want ErrInvalidInput", err)
	}
}

func TestAuditLog(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	var audit runtime.AuditLog
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		audit, err = runtime.WriteAuditLogInCommand(ctx, tx, runtime.AuditLogInput{
			ActorRef:      "ops-1",
			Action:        "POOL_ACTIVATED",
			EntityType:    "pool",
			EntityID:      testEntityA,
			PolicyVersion: "v1",
			ReasonCode:    "TEST_REASON",
			Metadata:      json.RawMessage(`{"k":1}`),
		})
		return err
	}); err != nil {
		t.Fatalf("write audit log: %v", err)
	}
	if audit.ID <= 0 || audit.ActorRef != "ops-1" || audit.Action != "POOL_ACTIVATED" ||
		audit.EntityType != "pool" || audit.EntityID != testEntityA ||
		audit.PolicyVersion != "v1" || audit.ReasonCode != "TEST_REASON" ||
		audit.CreatedAt.IsZero() {
		t.Fatalf("audit log = %+v", audit)
	}
	var metadata map[string]any
	if err := json.Unmarshal(audit.Metadata, &metadata); err != nil || metadata["k"] != float64(1) {
		t.Errorf("audit metadata = %s, err=%v", audit.Metadata, err)
	}

	var emptyMeta runtime.AuditLog
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		emptyMeta, err = runtime.WriteAuditLogInCommand(ctx, tx, runtime.AuditLogInput{
			ActorRef:   "ops-1",
			Action:     "NOOP",
			EntityType: "pool",
		})
		return err
	}); err != nil {
		t.Fatalf("write audit log with empty metadata: %v", err)
	}
	if !json.Valid(emptyMeta.Metadata) || string(emptyMeta.Metadata) != "{}" {
		t.Errorf("empty metadata = %s, want {}", emptyMeta.Metadata)
	}

	rollbackErr := errors.New("rollback audit")
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		if _, err := runtime.WriteAuditLogInCommand(ctx, tx, runtime.AuditLogInput{
			ActorRef:   "ops-1",
			Action:     "ROLLBACK",
			EntityType: "pool",
		}); err != nil {
			return err
		}
		return rollbackErr
	}); !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback audit error = %v, want sentinel", err)
	}
	assertRuntimeCount(t, ctx, db, "audit rows after rollback", 2,
		`SELECT count(*) FROM runtime.audit_logs`)

	invalid := []runtime.AuditLogInput{
		{Action: "A", EntityType: "E"},
		{ActorRef: "A", EntityType: "E"},
		{ActorRef: "A", Action: "A"},
		{ActorRef: "A", Action: "A", EntityType: "E", EntityID: "bad"},
		{ActorRef: "A", Action: "A", EntityType: "E", Metadata: json.RawMessage(`not-json`)},
	}
	for i, in := range invalid {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtime.WriteAuditLogInCommand(ctx, tx, in)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("invalid audit case %d error = %v, want ErrInvalidInput", i, err)
		}
	}

	_, err := db.Exec(ctx, `UPDATE runtime.audit_logs SET action = 'CHANGED' WHERE id = $1`, audit.ID)
	requireRuntimePgCode(t, err, "55000")
	_, err = db.Exec(ctx, `DELETE FROM runtime.audit_logs WHERE id = $1`, audit.ID)
	requireRuntimePgCode(t, err, "55000")
}

func TestStateMachine(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	const machine = "pool_delivery"

	firstInput := runtime.StateTransitionInput{
		IdempotencyKey: "state-1",
		MachineKey:     machine,
		EntityID:       testEntityA,
		FromState:      "",
		ToState:        "DRAFT",
		PolicyVersion:  "v1",
		ReasonCode:     "CREATE",
		Metadata:       json.RawMessage(`{"seq":1}`),
	}
	var first runtime.StateTransition
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		first, err = runtime.TransitionState(ctx, tx, firstInput)
		return err
	}); err != nil {
		t.Fatalf("first transition: %v", err)
	}
	if first.ID <= 0 || first.MachineKey != machine || first.EntityID != testEntityA ||
		first.FromState != "" || first.ToState != "DRAFT" ||
		first.PolicyVersion != "v1" || first.ReasonCode != "CREATE" ||
		first.CreatedAt.IsZero() {
		t.Fatalf("first transition = %+v", first)
	}
	var replay runtime.StateTransition
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = runtime.TransitionState(ctx, tx, firstInput)
		return err
	}); err != nil {
		t.Fatalf("replay transition: %v", err)
	}
	if !replay.Replayed || replay.ID != first.ID {
		t.Errorf("transition replay = %+v", replay)
	}
	conflicting := firstInput
	conflicting.ToState = "ACTIVE"
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.TransitionState(ctx, tx, conflicting)
		return err
	}); !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting transition error = %v, want ErrIdempotencyConflict", err)
	}

	wrongFrom := runtime.StateTransitionInput{
		IdempotencyKey: "state-wrong-from",
		MachineKey:     machine,
		EntityID:       testEntityA,
		FromState:      "ACTIVE",
		ToState:        "ELIGIBLE",
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.TransitionState(ctx, tx, wrongFrom)
		return err
	}); !errors.Is(err, runtime.ErrInvalidTransition) {
		t.Fatalf("wrong from_state error = %v, want ErrInvalidTransition", err)
	}
	assertRuntimeCount(t, ctx, db, "wrong from idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		runtime.ScopeTransitionState, wrongFrom.IdempotencyKey)

	secondInput := runtime.StateTransitionInput{
		IdempotencyKey: "state-2",
		MachineKey:     machine,
		EntityID:       testEntityA,
		FromState:      "DRAFT",
		ToState:        "ACTIVE",
		PolicyVersion:  "v2",
		ReasonCode:     "ACTIVATE",
	}
	var second runtime.StateTransition
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		second, err = runtime.TransitionState(ctx, tx, secondInput)
		return err
	}); err != nil {
		t.Fatalf("second transition: %v", err)
	}
	if second.FromState != "DRAFT" || second.ToState != "ACTIVE" ||
		second.PolicyVersion != "v2" || second.ReasonCode != "ACTIVATE" {
		t.Errorf("second transition = %+v", second)
	}
	var state runtime.EntityState
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		state, err = runtime.GetEntityState(ctx, tx, machine, testEntityA)
		return err
	}); err != nil {
		t.Fatalf("get entity state: %v", err)
	}
	if state.State != "ACTIVE" || state.PolicyVersion != "v2" || state.ReasonCode != "ACTIVATE" {
		t.Errorf("entity state = %+v", state)
	}
	var transitions []runtime.StateTransition
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		transitions, err = runtime.ListStateTransitions(ctx, tx, machine, testEntityA)
		return err
	}); err != nil {
		t.Fatalf("list transitions: %v", err)
	}
	if len(transitions) != 2 || transitions[0].ID != first.ID || transitions[1].ID != second.ID {
		t.Errorf("transitions = %+v", transitions)
	}

	rollbackErr := errors.New("rollback transition")
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		if _, err := runtime.TransitionState(ctx, tx, runtime.StateTransitionInput{
			IdempotencyKey: "state-rollback",
			MachineKey:     machine,
			EntityID:       testEntityA,
			FromState:      "ACTIVE",
			ToState:        "ELIGIBLE",
		}); err != nil {
			return err
		}
		return rollbackErr
	}); !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback transition error = %v, want sentinel", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		state, err = runtime.GetEntityState(ctx, tx, machine, testEntityA)
		return err
	}); err != nil || state.State != "ACTIVE" {
		t.Errorf("state after rollback = %+v, err=%v", state, err)
	}
	assertRuntimeCount(t, ctx, db, "transition rows after rollback", 2,
		`SELECT count(*) FROM runtime.state_transitions WHERE machine_key = $1 AND entity_id = $2::uuid`,
		machine, testEntityA)
	assertRuntimeCount(t, ctx, db, "rollback idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		runtime.ScopeTransitionState, "state-rollback")

	sameState := runtime.StateTransitionInput{
		IdempotencyKey: "state-same",
		MachineKey:     machine,
		EntityID:       testEntityA,
		FromState:      "ACTIVE",
		ToState:        "ACTIVE",
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.TransitionState(ctx, tx, sameState)
		return err
	}); !errors.Is(err, runtime.ErrInvalidTransition) {
		t.Fatalf("same state error = %v, want ErrInvalidTransition", err)
	}
	staleFrom := runtime.StateTransitionInput{
		IdempotencyKey: "state-stale",
		MachineKey:     machine,
		EntityID:       testEntityA,
		FromState:      "DRAFT",
		ToState:        "ELIGIBLE",
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.TransitionState(ctx, tx, staleFrom)
		return err
	}); !errors.Is(err, runtime.ErrInvalidTransition) {
		t.Fatalf("stale from error = %v, want ErrInvalidTransition", err)
	}

	invalid := []runtime.StateTransitionInput{
		{IdempotencyKey: "state-invalid-0", MachineKey: "", EntityID: testEntityA, ToState: "X"},
		{IdempotencyKey: "state-invalid-1", MachineKey: machine, EntityID: "bad", ToState: "X"},
		{IdempotencyKey: "state-invalid-2", MachineKey: machine, EntityID: testEntityA, ToState: ""},
		{IdempotencyKey: "state-invalid-3", MachineKey: machine, EntityID: testEntityA, FromState: "", ToState: "X", Metadata: json.RawMessage(`bad`)},
		{IdempotencyKey: "", MachineKey: machine, EntityID: testEntityA, ToState: "X"},
	}
	for i, in := range invalid {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtime.TransitionState(ctx, tx, in)
			return err
		}); !errors.Is(err, runtime.ErrInvalidInput) {
			t.Errorf("invalid transition %d error = %v, want ErrInvalidInput", i, err)
		}
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.GetEntityState(ctx, tx, machine, testEntityB)
		return err
	}); !errors.Is(err, runtime.ErrStateNotFound) {
		t.Fatalf("missing state error = %v, want ErrStateNotFound", err)
	}

	_, err := db.Exec(ctx, `
		UPDATE runtime.state_transitions SET to_state = 'CHANGED' WHERE id = $1`, first.ID)
	requireRuntimePgCode(t, err, "55000")
	_, err = db.Exec(ctx, `DELETE FROM runtime.state_transitions WHERE id = $1`, first.ID)
	requireRuntimePgCode(t, err, "55000")
}

func TestStateMachineConcurrentFirstTransition(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()
	const machine = "pool_delivery_concurrent"

	type result struct {
		transition runtime.StateTransition
		err        error
	}
	firstTransitioned := make(chan struct{})
	releaseFirst := make(chan struct{})
	var first result
	var firstWG sync.WaitGroup
	firstWG.Add(1)
	go func() {
		defer firstWG.Done()
		first.err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			transition, err := runtime.TransitionState(ctx, tx, runtime.StateTransitionInput{
				IdempotencyKey: "concurrent-first-1",
				MachineKey:     machine,
				EntityID:       testEntityA,
				FromState:      "",
				ToState:        "DRAFT",
			})
			first.transition = transition
			if err == nil {
				close(firstTransitioned)
				<-releaseFirst
			}
			return err
		})
	}()
	<-firstTransitioned

	secondCh := make(chan result, 1)
	go func() {
		var second result
		second.err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			transition, err := runtime.TransitionState(ctx, tx, runtime.StateTransitionInput{
				IdempotencyKey: "concurrent-first-2",
				MachineKey:     machine,
				EntityID:       testEntityA,
				FromState:      "",
				ToState:        "ACTIVE",
			})
			second.transition = transition
			return err
		})
		secondCh <- second
	}()

	// Let the second transition pass validation and contend for the entity lock
	// while the first transaction still holds it.
	time.Sleep(200 * time.Millisecond)
	close(releaseFirst)
	firstWG.Wait()
	second := <-secondCh

	if first.err != nil {
		t.Fatalf("first transition: %v", first.err)
	}
	if !errors.Is(second.err, runtime.ErrInvalidTransition) {
		t.Fatalf("second concurrent first transition error = %v, want ErrInvalidTransition", second.err)
	}
	assertRuntimeCount(t, ctx, db, "concurrent transition history rows", 1,
		`SELECT count(*) FROM runtime.state_transitions
		 WHERE machine_key = $1 AND entity_id = $2::uuid AND from_state = ''`,
		machine, testEntityA)
	assertRuntimeCount(t, ctx, db, "concurrent transition idempotency rows", 1,
		`SELECT count(*) FROM ledger.idempotency_keys
		 WHERE scope = $1 AND idempotency_key IN ('concurrent-first-1', 'concurrent-first-2')`,
		runtime.ScopeTransitionState)
	var state runtime.EntityState
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		state, err = runtime.GetEntityState(ctx, tx, machine, testEntityA)
		return err
	}); err != nil {
		t.Fatalf("get entity state: %v", err)
	}
	if state.State != "DRAFT" {
		t.Fatalf("entity state = %q, want first transition DRAFT", state.State)
	}
}

func openRuntimeTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	db, adminPool := testutil.OpenTestDB(t, "tranche_runtime_test_")
	ctx := context.Background()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db, adminPool
}

func assertRuntimeCount(t *testing.T, ctx context.Context, db *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}

func requireRuntimePgCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want PostgreSQL error code %s", err, code)
	}
	if pgErr.Code != code {
		t.Fatalf("PostgreSQL error code = %s (%s), want %s", pgErr.Code, pgErr.Message, code)
	}
}

func TestListAuditLogs(t *testing.T) {
	db, _ := openRuntimeTestPool(t)
	ctx := context.Background()

	seed := []runtime.AuditLogInput{
		{
			ActorRef:      "ops-1",
			Action:        "POOL_ACTIVATED",
			EntityType:    "pool",
			EntityID:      testEntityA,
			PolicyVersion: "v1",
			ReasonCode:    "TEST_REASON",
			Metadata:      json.RawMessage(`{"step":1}`),
		},
		{
			ActorRef:   "ops-2",
			Action:     "QUOTA_PAID",
			EntityType: "quota",
		},
		{
			ActorRef:   "ops-1",
			Action:     "QUOTA_PAID",
			EntityType: "quota",
			EntityID:   testEntityB,
			Metadata:   json.RawMessage(`{"step":2}`),
		},
	}
	ids := make([]int64, 0, len(seed))
	for i, input := range seed {
		var created runtime.AuditLog
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			created, err = runtime.WriteAuditLogInCommand(ctx, tx, input)
			return err
		}); err != nil {
			t.Fatalf("seed audit %d: %v", i, err)
		}
		ids = append(ids, created.ID)
	}

	list := func(input runtime.ListAuditLogsInput) []runtime.AuditLog {
		t.Helper()
		var logs []runtime.AuditLog
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			logs, err = runtime.ListAuditLogs(ctx, tx, input)
			return err
		}); err != nil {
			t.Fatalf("list audit logs: %v", err)
		}
		return logs
	}

	all := list(runtime.ListAuditLogsInput{})
	if len(all) != 3 {
		t.Fatalf("all audit logs len = %d, want 3", len(all))
	}
	if all[0].ID != ids[2] || all[0].Action != "QUOTA_PAID" || all[0].EntityID != testEntityB {
		t.Errorf("first audit log = %+v, want newest row", all[0])
	}
	if !json.Valid(all[0].Metadata) || string(all[0].Metadata) != `{"step": 2}` {
		t.Errorf("first audit metadata = %s", all[0].Metadata)
	}
	if string(all[1].Metadata) != `{}` || all[1].EntityID != "" {
		t.Errorf("second audit log = %+v", all[1])
	}

	if got := list(runtime.ListAuditLogsInput{ActorRef: "ops-1"}); len(got) != 2 {
		t.Errorf("actor filter len = %d, want 2", len(got))
	}
	if got := list(runtime.ListAuditLogsInput{Action: "QUOTA_PAID"}); len(got) != 2 {
		t.Errorf("action filter len = %d, want 2", len(got))
	}
	if got := list(runtime.ListAuditLogsInput{EntityType: "pool"}); len(got) != 1 || got[0].Action != "POOL_ACTIVATED" {
		t.Errorf("entity type filter = %+v", got)
	}
	if got := list(runtime.ListAuditLogsInput{EntityID: testEntityA}); len(got) != 1 || got[0].ActorRef != "ops-1" {
		t.Errorf("entity id filter = %+v", got)
	}
	if got := list(runtime.ListAuditLogsInput{ActorRef: "ops-1", EntityType: "quota"}); len(got) != 1 || got[0].EntityID != testEntityB {
		t.Errorf("combined filter = %+v", got)
	}
	if got := list(runtime.ListAuditLogsInput{ActorRef: "missing"}); len(got) != 0 {
		t.Errorf("missing filter = %+v, want empty", got)
	}

	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtime.ListAuditLogs(ctx, tx, runtime.ListAuditLogsInput{EntityID: "bad"})
		return err
	})
	if !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("invalid entity id error = %v, want ErrInvalidInput", err)
	}
	if _, err := runtime.ListAuditLogs(ctx, nil, runtime.ListAuditLogsInput{}); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("nil tx error = %v, want ErrInvalidInput", err)
	}
}
