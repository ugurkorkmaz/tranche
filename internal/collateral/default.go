package collateral

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const (
	defaultColumns = `
		id::text, quota_id::text, COALESCE(collateral_id::text, ''), state,
		missed_amount::bigint, currency, amount_scale, policy_version, reason_code,
		opened_at, resolved_at, created_at, updated_at`
	actionColumns = `
		id::text, default_id::text, action_type, status, COALESCE(note, ''),
		actor_ref, policy_version, reason_code, created_at, performed_at`
)

var validDefaultActions = map[string]bool{
	ActionTypeNotice:        true,
	ActionTypeRestructure:   true,
	ActionTypeRevaluation:   true,
	ActionTypeLienHardening: true,
	ActionTypeEnforcement:   true,
	ActionTypeLiquidation:   true,
	ActionTypeResolution:    true,
}

// OpenDefault opens one default for a quota and links it to collateral when
// provided. Pledged collateral moves to DEFAULT_TRIGGERED.
func OpenDefault(ctx context.Context, tx *database.Tx, input OpenDefaultInput) (Default, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return Default{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Default{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Default{}, err
	}
	collateralID := strings.TrimSpace(input.CollateralID)
	if collateralID != "" {
		if err := validateUUID("collateral_id", collateralID); err != nil {
			return Default{}, err
		}
	}
	currency := strings.TrimSpace(input.Currency)
	if err := validateMoney("missed_amount", currency, input.Scale, input.MissedAmount, true); err != nil {
		return Default{}, err
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return Default{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = ReasonCodeCollateralDefault
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeOpenDefault, key, struct {
		QuotaID       string `json:"quota_id"`
		CollateralID  string `json:"collateral_id,omitempty"`
		Currency      string `json:"currency"`
		Scale         int32  `json:"scale"`
		MissedAmount  int64  `json:"missed_amount"`
		PolicyVersion string `json:"policy_version"`
		ReasonCode    string `json:"reason_code"`
	}{
		QuotaID:       quotaID,
		CollateralID:  collateralID,
		Currency:      currency,
		Scale:         input.Scale,
		MissedAmount:  input.MissedAmount,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
	})
	if err != nil {
		return Default{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Default](claim)
		if err != nil {
			return Default{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var openDefault bool
	if err := collateralTx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM defaults
			WHERE quota_id = $1::uuid AND state <> 'RESOLVED'
		)`, quotaID).Scan(&openDefault); err != nil {
		return Default{}, fmt.Errorf("collateral: check open defaults: %w", err)
	}
	if openDefault {
		return Default{}, fmt.Errorf("%w: %s", ErrDefaultInProgress, quotaID)
	}

	if collateralID != "" {
		collateral, err := loadCollateral(ctx, collateralTx, collateralID, true)
		if err != nil {
			return Default{}, err
		}
		if collateral.QuotaID != quotaID {
			return Default{}, fmt.Errorf(
				"%w: collateral %s does not belong to quota %s", ErrInvalidInput, collateral.ID, quotaID,
			)
		}
		if collateral.Currency != currency || collateral.Scale != input.Scale {
			return Default{}, fmt.Errorf(
				"%w: currency/scale %s/%d does not match collateral %s/%d",
				ErrInvalidInput, currency, input.Scale, collateral.Currency, collateral.Scale,
			)
		}
		if !CanTransitionCollateralState(collateral.State, StateDefaultTriggered) {
			return Default{}, fmt.Errorf(
				"%w: collateral %s cannot move from %s to %s",
				ErrInvalidTransition, collateral.ID, collateral.State, StateDefaultTriggered,
			)
		}
		if _, err := collateralTx.Exec(ctx, `
			UPDATE collaterals
			SET state = $2, updated_at = now()
			WHERE id = $1::uuid`, collateral.ID, StateDefaultTriggered); err != nil {
			return Default{}, fmt.Errorf("collateral: mark collateral default triggered: %w", err)
		}
	}

	var collateralArg any
	if collateralID != "" {
		collateralArg = collateralID
	}
	result, err := scanDefault(collateralTx.QueryRow(ctx, `
		INSERT INTO defaults (
			quota_id, collateral_id, state, missed_amount,
			currency, amount_scale, policy_version, reason_code
		)
		VALUES (
			$1::uuid, $2::uuid, 'OPEN', $3,
			$4, $5, $6, $7
		)
		RETURNING `+defaultColumns,
		quotaID, collateralArg, input.MissedAmount,
		currency, input.Scale, policyVersion, reasonCode,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return Default{}, fmt.Errorf("%w: %s", ErrDefaultInProgress, quotaID)
		}
		return Default{}, fmt.Errorf("collateral: insert default: %w", err)
	}
	result.Actions = make([]DefaultAction, 0)
	if err := completeCommand(ctx, ledgerTx, ScopeOpenDefault, key, statusCreated, result); err != nil {
		return Default{}, err
	}
	return result, nil
}

// RecordDefaultAction records one audited default action and advances the
// default, collateral, and lien state machines.
func RecordDefaultAction(ctx context.Context, tx *database.Tx, input RecordDefaultActionInput) (DefaultAction, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return DefaultAction{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return DefaultAction{}, err
	}
	defaultID := strings.TrimSpace(input.DefaultID)
	if err := validateUUID("default_id", defaultID); err != nil {
		return DefaultAction{}, err
	}
	actionType := strings.TrimSpace(input.ActionType)
	if !validDefaultActions[actionType] {
		return DefaultAction{}, fmt.Errorf("%w: invalid action_type %q", ErrInvalidAction, actionType)
	}
	note := strings.TrimSpace(input.Note)
	actorRef := strings.TrimSpace(input.ActorRef)
	if actorRef == "" {
		return DefaultAction{}, fmt.Errorf("%w: actor_ref is required", ErrInvalidInput)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return DefaultAction{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = defaultActionReason(actionType)
	}
	var performedAt *time.Time
	if input.PerformedAt != nil && !input.PerformedAt.IsZero() {
		utc := input.PerformedAt.UTC()
		performedAt = &utc
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeRecordDefaultAction, key, struct {
		DefaultID     string     `json:"default_id"`
		ActionType    string     `json:"action_type"`
		Note          string     `json:"note,omitempty"`
		ActorRef      string     `json:"actor_ref"`
		PolicyVersion string     `json:"policy_version"`
		ReasonCode    string     `json:"reason_code"`
		PerformedAt   *time.Time `json:"performed_at,omitempty"`
	}{
		DefaultID:     defaultID,
		ActionType:    actionType,
		Note:          note,
		ActorRef:      actorRef,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
		PerformedAt:   performedAt,
	})
	if err != nil {
		return DefaultAction{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[DefaultAction](claim)
		if err != nil {
			return DefaultAction{}, err
		}
		result.Replayed = true
		return result, nil
	}

	current, err := loadDefault(ctx, collateralTx, defaultID, true)
	if err != nil {
		return DefaultAction{}, err
	}
	if current.State == DefaultStateResolved {
		return DefaultAction{}, fmt.Errorf(
			"%w: default %s is already RESOLVED", ErrInvalidTransition, current.ID,
		)
	}
	targetState, _, err := defaultActionTarget(current.State, actionType)
	if err != nil {
		return DefaultAction{}, err
	}

	var collateral *Collateral
	if current.CollateralID != "" {
		loaded, err := loadCollateral(ctx, collateralTx, current.CollateralID, true)
		if err != nil {
			return DefaultAction{}, err
		}
		collateral = &loaded
	}
	switch actionType {
	case ActionTypeEnforcement:
		if collateral != nil {
			if !CanTransitionCollateralState(collateral.State, StateEnforcement) {
				return DefaultAction{}, fmt.Errorf(
					"%w: collateral %s cannot move from %s to %s",
					ErrInvalidTransition, collateral.ID, collateral.State, StateEnforcement,
				)
			}
			if _, err := collateralTx.Exec(ctx, `
				UPDATE collaterals
				SET state = $2, updated_at = now()
				WHERE id = $1::uuid`, collateral.ID, StateEnforcement); err != nil {
				return DefaultAction{}, fmt.Errorf("collateral: mark enforcement: %w", err)
			}
			if _, err := collateralTx.Exec(ctx, `
				UPDATE liens
				SET status = 'ENFORCED'
				WHERE collateral_id = $1::uuid AND status = 'ACTIVE'`, collateral.ID); err != nil {
				return DefaultAction{}, fmt.Errorf("collateral: enforce liens: %w", err)
			}
		}
	case ActionTypeLiquidation:
		if collateral != nil {
			if !CanTransitionCollateralState(collateral.State, StateLiquidated) {
				return DefaultAction{}, fmt.Errorf(
					"%w: collateral %s cannot move from %s to %s",
					ErrInvalidTransition, collateral.ID, collateral.State, StateLiquidated,
				)
			}
			if _, err := collateralTx.Exec(ctx, `
				UPDATE collaterals
				SET state = $2, updated_at = now()
				WHERE id = $1::uuid`, collateral.ID, StateLiquidated); err != nil {
				return DefaultAction{}, fmt.Errorf("collateral: mark liquidated: %w", err)
			}
			if _, err := collateralTx.Exec(ctx, `
				UPDATE liens
				SET status = 'ENFORCED'
				WHERE collateral_id = $1::uuid AND status = 'ACTIVE'`, collateral.ID); err != nil {
				return DefaultAction{}, fmt.Errorf("collateral: enforce liens on liquidation: %w", err)
			}
		}
	case ActionTypeResolution:
		if collateral != nil && (collateral.State == StateDefaultTriggered || collateral.State == StateEnforcement) {
			if !CanTransitionCollateralState(collateral.State, StatePledged) {
				return DefaultAction{}, fmt.Errorf(
					"%w: collateral %s cannot move from %s to %s",
					ErrInvalidTransition, collateral.ID, collateral.State, StatePledged,
				)
			}
			if _, err := collateralTx.Exec(ctx, `
				UPDATE collaterals
				SET state = $2, updated_at = now()
				WHERE id = $1::uuid`, collateral.ID, StatePledged); err != nil {
				return DefaultAction{}, fmt.Errorf("collateral: restore pledge after resolution: %w", err)
			}
			if collateral.State == StateEnforcement {
				if _, err := collateralTx.Exec(ctx, `
					UPDATE liens
					SET status = 'ACTIVE'
					WHERE collateral_id = $1::uuid AND status = 'ENFORCED'`, collateral.ID); err != nil {
					return DefaultAction{}, fmt.Errorf("collateral: restore liens after resolution: %w", err)
				}
			}
		}
	}

	if _, err := collateralTx.Exec(ctx, `
		UPDATE defaults
		SET state = $2,
		    policy_version = $3,
		    reason_code = $4,
		    resolved_at = CASE WHEN $2 = 'RESOLVED' THEN now() ELSE NULL END,
		    updated_at = now()
		WHERE id = $1::uuid`,
		current.ID, targetState, policyVersion, reasonCode); err != nil {
		return DefaultAction{}, fmt.Errorf("collateral: update default state: %w", err)
	}

	var performedArg any
	if performedAt != nil {
		performedArg = *performedAt
	}
	action, err := scanAction(collateralTx.QueryRow(ctx, `
		INSERT INTO actions (
			default_id, action_type, status, note, actor_ref,
			policy_version, reason_code, performed_at
		)
		VALUES (
			$1::uuid, $2, 'DONE', NULLIF($3, ''), $4,
			$5, $6, COALESCE($7::timestamptz, now())
		)
		RETURNING `+actionColumns,
		current.ID, actionType, note, actorRef,
		policyVersion, reasonCode, performedArg,
	))
	if err != nil {
		return DefaultAction{}, fmt.Errorf("collateral: insert default action: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRecordDefaultAction, key, statusCreated, action); err != nil {
		return DefaultAction{}, err
	}
	return action, nil
}

// GetDefault loads one default with its action trail in creation order.
func GetDefault(ctx context.Context, tx *database.Tx, defaultID string) (Default, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return Default{}, err
	}
	defaultID = strings.TrimSpace(defaultID)
	if err := validateUUID("default_id", defaultID); err != nil {
		return Default{}, err
	}
	result, err := loadDefault(ctx, collateralTx, defaultID, false)
	if err != nil {
		return Default{}, err
	}
	rows, err := collateralTx.Query(ctx, `
		SELECT `+actionColumns+`
		FROM actions
		WHERE default_id = $1::uuid
		ORDER BY created_at, id`, defaultID)
	if err != nil {
		return Default{}, fmt.Errorf("collateral: list default actions: %w", err)
	}
	defer rows.Close()
	result.Actions = make([]DefaultAction, 0)
	for rows.Next() {
		action, err := scanAction(rows)
		if err != nil {
			return Default{}, fmt.Errorf("collateral: scan default action: %w", err)
		}
		result.Actions = append(result.Actions, action)
	}
	if err := rows.Err(); err != nil {
		return Default{}, fmt.Errorf("collateral: iterate default actions: %w", err)
	}
	return result, nil
}

// ListDefaultsByQuota returns defaults for a quota ordered by opened time and id.
func ListDefaultsByQuota(ctx context.Context, tx *database.Tx, quotaID string) ([]Default, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return nil, err
	}
	quotaID = strings.TrimSpace(quotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return nil, err
	}
	rows, err := collateralTx.Query(ctx, `
		SELECT `+defaultColumns+`
		FROM defaults
		WHERE quota_id = $1::uuid
		ORDER BY opened_at, id`, quotaID)
	if err != nil {
		return nil, fmt.Errorf("collateral: list defaults: %w", err)
	}
	defer rows.Close()
	defaults := make([]Default, 0)
	for rows.Next() {
		item, err := scanDefault(rows)
		if err != nil {
			return nil, fmt.Errorf("collateral: scan default: %w", err)
		}
		item.Actions = make([]DefaultAction, 0)
		defaults = append(defaults, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("collateral: iterate defaults: %w", err)
	}
	return defaults, nil
}

func defaultActionTarget(currentState, actionType string) (string, bool, error) {
	switch actionType {
	case ActionTypeNotice:
		if !CanTransitionDefaultState(currentState, DefaultStateNotice) {
			return "", false, fmt.Errorf(
				"%w: default cannot move from %s to %s", ErrInvalidTransition, currentState, DefaultStateNotice,
			)
		}
		return DefaultStateNotice, true, nil
	case ActionTypeRestructure:
		if !CanTransitionDefaultState(currentState, DefaultStateRestructured) {
			return "", false, fmt.Errorf(
				"%w: default cannot move from %s to %s", ErrInvalidTransition, currentState, DefaultStateRestructured,
			)
		}
		return DefaultStateRestructured, true, nil
	case ActionTypeEnforcement:
		if !CanTransitionDefaultState(currentState, DefaultStateEnforcement) {
			return "", false, fmt.Errorf(
				"%w: default cannot move from %s to %s", ErrInvalidTransition, currentState, DefaultStateEnforcement,
			)
		}
		return DefaultStateEnforcement, true, nil
	case ActionTypeLiquidation:
		if !CanTransitionDefaultState(currentState, DefaultStateLiquidated) {
			return "", false, fmt.Errorf(
				"%w: default cannot move from %s to %s", ErrInvalidTransition, currentState, DefaultStateLiquidated,
			)
		}
		return DefaultStateLiquidated, true, nil
	case ActionTypeResolution:
		if !CanTransitionDefaultState(currentState, DefaultStateResolved) {
			return "", false, fmt.Errorf(
				"%w: default cannot move from %s to %s", ErrInvalidTransition, currentState, DefaultStateResolved,
			)
		}
		return DefaultStateResolved, true, nil
	case ActionTypeRevaluation, ActionTypeLienHardening:
		switch currentState {
		case DefaultStateOpen, DefaultStateNotice, DefaultStateRestructured, DefaultStateEnforcement:
			return currentState, false, nil
		default:
			return "", false, fmt.Errorf(
				"%w: action %s is not allowed in default state %s", ErrInvalidTransition, actionType, currentState,
			)
		}
	default:
		return "", false, fmt.Errorf("%w: invalid action_type %q", ErrInvalidAction, actionType)
	}
}

func defaultActionReason(actionType string) string {
	switch actionType {
	case ActionTypeEnforcement:
		return ReasonCodeEnforcement
	case ActionTypeLiquidation:
		return ReasonCodeLiquidated
	case ActionTypeResolution:
		return ReasonCodeSettled
	default:
		return ReasonCodeDefaultEscalation
	}
}

func loadDefault(ctx context.Context, collateralTx *database.ModuleTx, defaultID string, forUpdate bool) (Default, error) {
	query := `
		SELECT ` + defaultColumns + `
		FROM defaults
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	item, err := scanDefault(collateralTx.QueryRow(ctx, query, defaultID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Default{}, fmt.Errorf("%w: %s", ErrDefaultNotFound, defaultID)
		}
		return Default{}, fmt.Errorf("collateral: load default: %w", err)
	}
	if item.Actions == nil {
		item.Actions = make([]DefaultAction, 0)
	}
	return item, nil
}

func scanDefault(row rowScanner) (Default, error) {
	var (
		item       Default
		resolvedAt sql.NullTime
	)
	err := row.Scan(
		&item.ID,
		&item.QuotaID,
		&item.CollateralID,
		&item.State,
		&item.MissedAmount,
		&item.Currency,
		&item.Scale,
		&item.PolicyVersion,
		&item.ReasonCode,
		&item.OpenedAt,
		&resolvedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return Default{}, err
	}
	if resolvedAt.Valid {
		resolved := resolvedAt.Time
		item.ResolvedAt = &resolved
	}
	return item, nil
}

func scanAction(row rowScanner) (DefaultAction, error) {
	var (
		action      DefaultAction
		performedAt sql.NullTime
	)
	err := row.Scan(
		&action.ID,
		&action.DefaultID,
		&action.ActionType,
		&action.Status,
		&action.Note,
		&action.ActorRef,
		&action.PolicyVersion,
		&action.ReasonCode,
		&action.CreatedAt,
		&performedAt,
	)
	if err != nil {
		return DefaultAction{}, err
	}
	if performedAt.Valid {
		performed := performedAt.Time
		action.PerformedAt = &performed
	}
	return action, nil
}
