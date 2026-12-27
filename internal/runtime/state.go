package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const transitionColumns = `
	id, machine_key, entity_id::text, from_state, to_state,
	COALESCE(policy_version, ''), COALESCE(reason_code, ''), metadata, created_at`

// TransitionState applies one expected-state transition, updates the current
// entity state, and appends an immutable transition history row.
func TransitionState(ctx context.Context, tx *database.Tx, input StateTransitionInput) (StateTransition, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return StateTransition{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return StateTransition{}, err
	}
	machineKey := strings.TrimSpace(input.MachineKey)
	if machineKey == "" {
		return StateTransition{}, fmt.Errorf("%w: machine_key is required", ErrInvalidInput)
	}
	entityID := strings.TrimSpace(input.EntityID)
	if err := validateUUID("entity_id", entityID); err != nil {
		return StateTransition{}, err
	}
	fromState := strings.TrimSpace(input.FromState)
	toState := strings.TrimSpace(input.ToState)
	if toState == "" {
		return StateTransition{}, fmt.Errorf("%w: to_state is required", ErrInvalidInput)
	}
	if fromState == toState {
		return StateTransition{}, fmt.Errorf(
			"%w: from_state and to_state must differ", ErrInvalidTransition,
		)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	reasonCode := strings.TrimSpace(input.ReasonCode)
	metadata, err := normalizeMetadata(input.Metadata)
	if err != nil {
		return StateTransition{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeTransitionState, key, struct {
		MachineKey    string `json:"machine_key"`
		EntityID      string `json:"entity_id"`
		FromState     string `json:"from_state"`
		ToState       string `json:"to_state"`
		PolicyVersion string `json:"policy_version,omitempty"`
		ReasonCode    string `json:"reason_code,omitempty"`
		Metadata      []byte `json:"metadata"`
	}{
		MachineKey:    machineKey,
		EntityID:      entityID,
		FromState:     fromState,
		ToState:       toState,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
		Metadata:      metadata,
	})
	if err != nil {
		return StateTransition{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[StateTransition](claim)
		if err != nil {
			return StateTransition{}, err
		}
		result.Replayed = true
		return result, nil
	}

	// Serialize creation and transitions for one entity. SELECT ... FOR UPDATE
	// cannot lock a row that does not yet exist, which lets concurrent first
	// transitions all pass the empty-from check and append duplicate history.
	if _, err := runtimeTx.Exec(ctx, `
		SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`,
		machineKey, entityID); err != nil {
		return StateTransition{}, fmt.Errorf("runtime: lock entity state: %w", err)
	}
	current := ""
	var stored string
	err = runtimeTx.QueryRow(ctx, `
		SELECT state
		FROM entity_states
		WHERE machine_key = $1 AND entity_id = $2::uuid
		FOR UPDATE`, machineKey, entityID).Scan(&stored)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return StateTransition{}, fmt.Errorf("runtime: load entity state: %w", err)
	}
	if err == nil {
		current = stored
	}
	if current != fromState {
		return StateTransition{}, fmt.Errorf(
			"%w: %s/%s is %q, expected %q",
			ErrInvalidTransition, machineKey, entityID, current, fromState,
		)
	}
	if _, err := runtimeTx.Exec(ctx, `
		INSERT INTO entity_states (
			machine_key, entity_id, state, policy_version, reason_code, updated_at
		)
		VALUES ($1, $2::uuid, $3, NULLIF($4, ''), NULLIF($5, ''), now())
		ON CONFLICT (machine_key, entity_id) DO UPDATE
		SET state = EXCLUDED.state,
		    policy_version = EXCLUDED.policy_version,
		    reason_code = EXCLUDED.reason_code,
		    updated_at = now()`,
		machineKey, entityID, toState, policyVersion, reasonCode); err != nil {
		return StateTransition{}, fmt.Errorf("runtime: update entity state: %w", err)
	}

	transition := StateTransition{
		MachineKey:    machineKey,
		EntityID:      entityID,
		FromState:     fromState,
		ToState:       toState,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
		Metadata:      metadata,
	}
	if err := runtimeTx.QueryRow(ctx, `
		INSERT INTO state_transitions (
			machine_key, entity_id, from_state, to_state,
			policy_version, reason_code, metadata
		)
		VALUES ($1, $2::uuid, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7::jsonb)
		RETURNING id, created_at`,
		machineKey, entityID, fromState, toState,
		policyVersion, reasonCode, []byte(metadata),
	).Scan(&transition.ID, &transition.CreatedAt); err != nil {
		return StateTransition{}, fmt.Errorf("runtime: insert state transition: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeTransitionState, key, statusOK, transition); err != nil {
		return StateTransition{}, err
	}
	return transition, nil
}

// GetEntityState loads the current state for one state-machine entity.
func GetEntityState(ctx context.Context, tx *database.Tx, machineKey, entityID string) (EntityState, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return EntityState{}, err
	}
	machineKey = strings.TrimSpace(machineKey)
	if machineKey == "" {
		return EntityState{}, fmt.Errorf("%w: machine_key is required", ErrInvalidInput)
	}
	entityID = strings.TrimSpace(entityID)
	if err := validateUUID("entity_id", entityID); err != nil {
		return EntityState{}, err
	}
	var state EntityState
	err = runtimeTx.QueryRow(ctx, `
		SELECT machine_key, entity_id::text, state,
		       COALESCE(policy_version, ''), COALESCE(reason_code, ''), updated_at
		FROM entity_states
		WHERE machine_key = $1 AND entity_id = $2::uuid`, machineKey, entityID).Scan(
		&state.MachineKey,
		&state.EntityID,
		&state.State,
		&state.PolicyVersion,
		&state.ReasonCode,
		&state.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EntityState{}, fmt.Errorf("%w: %s/%s", ErrStateNotFound, machineKey, entityID)
		}
		return EntityState{}, fmt.Errorf("runtime: load entity state: %w", err)
	}
	return state, nil
}

// ListStateTransitions returns transition history ordered by id.
func ListStateTransitions(ctx context.Context, tx *database.Tx, machineKey, entityID string) ([]StateTransition, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return nil, err
	}
	machineKey = strings.TrimSpace(machineKey)
	if machineKey == "" {
		return nil, fmt.Errorf("%w: machine_key is required", ErrInvalidInput)
	}
	entityID = strings.TrimSpace(entityID)
	if err := validateUUID("entity_id", entityID); err != nil {
		return nil, err
	}
	rows, err := runtimeTx.Query(ctx, `
		SELECT `+transitionColumns+`
		FROM state_transitions
		WHERE machine_key = $1 AND entity_id = $2::uuid
		ORDER BY id`, machineKey, entityID)
	if err != nil {
		return nil, fmt.Errorf("runtime: list state transitions: %w", err)
	}
	defer rows.Close()
	transitions := make([]StateTransition, 0)
	for rows.Next() {
		transition, err := scanTransition(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: scan state transition: %w", err)
		}
		transitions = append(transitions, transition)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtime: iterate state transitions: %w", err)
	}
	return transitions, nil
}

func scanTransition(row pgx.Row) (StateTransition, error) {
	var transition StateTransition
	err := row.Scan(
		&transition.ID,
		&transition.MachineKey,
		&transition.EntityID,
		&transition.FromState,
		&transition.ToState,
		&transition.PolicyVersion,
		&transition.ReasonCode,
		&transition.Metadata,
		&transition.CreatedAt,
	)
	return transition, err
}
