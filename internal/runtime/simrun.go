package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const simRunColumns = `
	id::text, name, seed, scenario, status, clock_at,
	COALESCE(invariant_report, '{}'::jsonb), started_at, finished_at,
	created_at, updated_at`

// CreateSimRun queues one persisted simulation run.
func CreateSimRun(ctx context.Context, tx *database.Tx, input CreateSimRunInput) (SimRun, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return SimRun{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return SimRun{}, err
	}
	name := strings.TrimSpace(input.Name)
	scenario := strings.TrimSpace(input.Scenario)
	if name == "" || scenario == "" {
		return SimRun{}, fmt.Errorf("%w: name and scenario are required", ErrInvalidInput)
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateSimRun, key, struct {
		Name     string `json:"name"`
		Seed     int64  `json:"seed"`
		Scenario string `json:"scenario"`
	}{Name: name, Seed: input.Seed, Scenario: scenario})
	if err != nil {
		return SimRun{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[SimRun](claim)
		if err != nil {
			return SimRun{}, err
		}
		result.Replayed = true
		return result, nil
	}
	run, err := scanSimRun(runtimeTx.QueryRow(ctx, `
		INSERT INTO sim_runs (name, seed, scenario, status)
		VALUES ($1, $2, $3, 'PENDING')
		RETURNING `+simRunColumns, name, input.Seed, scenario))
	if err != nil {
		return SimRun{}, fmt.Errorf("runtime: create sim run: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateSimRun, key, statusCreated, run); err != nil {
		return SimRun{}, err
	}
	return run, nil
}

// StartSimRun moves a PENDING simulation run to RUNNING and stamps clock_at.
func StartSimRun(ctx context.Context, tx *database.Tx, input StartSimRunInput) (SimRun, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return SimRun{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return SimRun{}, err
	}
	simRunID := strings.TrimSpace(input.SimRunID)
	if err := validateUUID("sim_run_id", simRunID); err != nil {
		return SimRun{}, err
	}
	var clockArg any
	if input.ClockAt != nil && !input.ClockAt.IsZero() {
		clock := input.ClockAt.UTC()
		clockArg = clock
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeStartSimRun, key, struct {
		SimRunID string     `json:"sim_run_id"`
		ClockAt  *time.Time `json:"clock_at,omitempty"`
	}{SimRunID: simRunID, ClockAt: timePointerValue(clockArg)})
	if err != nil {
		return SimRun{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[SimRun](claim)
		if err != nil {
			return SimRun{}, err
		}
		result.Replayed = true
		return result, nil
	}
	run, err := loadSimRun(ctx, runtimeTx, simRunID, true)
	if err != nil {
		return SimRun{}, err
	}
	if run.Status != SimRunStatusPending {
		return SimRun{}, fmt.Errorf(
			"%w: sim run %s is %s and cannot start", ErrInvalidTransition, run.ID, run.Status,
		)
	}
	updated, err := scanSimRun(runtimeTx.QueryRow(ctx, `
		UPDATE sim_runs
		SET status = 'RUNNING',
		    started_at = now(),
		    clock_at = COALESCE($2::timestamptz, (SELECT now_at FROM virtual_clock WHERE id = 1)),
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+simRunColumns, run.ID, clockArg))
	if err != nil {
		return SimRun{}, fmt.Errorf("runtime: start sim run: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeStartSimRun, key, statusOK, updated); err != nil {
		return SimRun{}, err
	}
	return updated, nil
}

// FinishSimRun marks a RUNNING simulation run COMPLETED or FAILED.
func FinishSimRun(ctx context.Context, tx *database.Tx, input FinishSimRunInput) (SimRun, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return SimRun{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return SimRun{}, err
	}
	simRunID := strings.TrimSpace(input.SimRunID)
	if err := validateUUID("sim_run_id", simRunID); err != nil {
		return SimRun{}, err
	}
	status := strings.TrimSpace(input.Status)
	if status != SimRunStatusCompleted && status != SimRunStatusFailed {
		return SimRun{}, fmt.Errorf("%w: status must be COMPLETED or FAILED", ErrInvalidInput)
	}
	report, err := normalizeMetadata(input.InvariantReport)
	if err != nil {
		return SimRun{}, err
	}
	var clockArg any
	if input.ClockAt != nil && !input.ClockAt.IsZero() {
		clock := input.ClockAt.UTC()
		clockArg = clock
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeFinishSimRun, key, struct {
		SimRunID        string     `json:"sim_run_id"`
		Status          string     `json:"status"`
		InvariantReport []byte     `json:"invariant_report"`
		ClockAt         *time.Time `json:"clock_at,omitempty"`
	}{
		SimRunID:        simRunID,
		Status:          status,
		InvariantReport: report,
		ClockAt:         timePointerValue(clockArg),
	})
	if err != nil {
		return SimRun{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[SimRun](claim)
		if err != nil {
			return SimRun{}, err
		}
		result.Replayed = true
		return result, nil
	}
	run, err := loadSimRun(ctx, runtimeTx, simRunID, true)
	if err != nil {
		return SimRun{}, err
	}
	if run.Status != SimRunStatusRunning {
		return SimRun{}, fmt.Errorf(
			"%w: sim run %s is %s and cannot finish", ErrInvalidTransition, run.ID, run.Status,
		)
	}
	updated, err := scanSimRun(runtimeTx.QueryRow(ctx, `
		UPDATE sim_runs
		SET status = $2,
		    finished_at = now(),
		    invariant_report = $3::jsonb,
		    clock_at = COALESCE($4::timestamptz, clock_at),
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+simRunColumns, run.ID, status, []byte(report), clockArg))
	if err != nil {
		return SimRun{}, fmt.Errorf("runtime: finish sim run: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeFinishSimRun, key, statusOK, updated); err != nil {
		return SimRun{}, err
	}
	return updated, nil
}

// GetSimRun loads one simulation run by id.
func GetSimRun(ctx context.Context, tx *database.Tx, simRunID string) (SimRun, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return SimRun{}, err
	}
	simRunID = strings.TrimSpace(simRunID)
	if err := validateUUID("sim_run_id", simRunID); err != nil {
		return SimRun{}, err
	}
	return loadSimRun(ctx, runtimeTx, simRunID, false)
}

func loadSimRun(ctx context.Context, runtimeTx *database.ModuleTx, simRunID string, forUpdate bool) (SimRun, error) {
	query := `
		SELECT ` + simRunColumns + `
		FROM sim_runs
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	run, err := scanSimRun(runtimeTx.QueryRow(ctx, query, simRunID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SimRun{}, fmt.Errorf("%w: %s", ErrSimRunNotFound, simRunID)
		}
		return SimRun{}, fmt.Errorf("runtime: load sim run: %w", err)
	}
	return run, nil
}

func scanSimRun(row rowScanner) (SimRun, error) {
	var (
		run        SimRun
		clockAt    sql.NullTime
		report     []byte
		startedAt  sql.NullTime
		finishedAt sql.NullTime
	)
	err := row.Scan(
		&run.ID,
		&run.Name,
		&run.Seed,
		&run.Scenario,
		&run.Status,
		&clockAt,
		&report,
		&startedAt,
		&finishedAt,
		&run.CreatedAt,
		&run.UpdatedAt,
	)
	if err != nil {
		return SimRun{}, err
	}
	run.InvariantReport = json.RawMessage(report)
	if clockAt.Valid {
		value := clockAt.Time
		run.ClockAt = &value
	}
	if startedAt.Valid {
		value := startedAt.Time
		run.StartedAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		run.FinishedAt = &value
	}
	return run, nil
}

func timePointerValue(value any) *time.Time {
	if pointer, ok := value.(*time.Time); ok {
		return pointer
	}
	if timestamp, ok := value.(time.Time); ok {
		return &timestamp
	}
	return nil
}
