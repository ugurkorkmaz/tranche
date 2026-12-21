package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const auditColumns = `
	id, actor_ref, action, entity_type, COALESCE(entity_id::text, ''),
	COALESCE(policy_version, ''), COALESCE(reason_code, ''), metadata, created_at`

// WriteAuditLogInCommand appends one immutable audit row inside the caller's
// transaction. The caller owns idempotency and commit/rollback.
func WriteAuditLogInCommand(ctx context.Context, tx *database.Tx, input AuditLogInput) (AuditLog, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return AuditLog{}, err
	}
	actorRef := strings.TrimSpace(input.ActorRef)
	action := strings.TrimSpace(input.Action)
	entityType := strings.TrimSpace(input.EntityType)
	if actorRef == "" || action == "" || entityType == "" {
		return AuditLog{}, fmt.Errorf("%w: actor_ref, action, and entity_type are required", ErrInvalidInput)
	}
	entityID := strings.TrimSpace(input.EntityID)
	if entityID != "" {
		if err := validateUUID("entity_id", entityID); err != nil {
			return AuditLog{}, err
		}
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	reasonCode := strings.TrimSpace(input.ReasonCode)
	metadata, err := normalizeMetadata(input.Metadata)
	if err != nil {
		return AuditLog{}, err
	}

	var audit AuditLog
	if err := runtimeTx.QueryRow(ctx, `
		INSERT INTO audit_logs (
			actor_ref, action, entity_type, entity_id,
			policy_version, reason_code, metadata
		)
		VALUES (
			$1, $2, $3, NULLIF($4, '')::uuid,
			NULLIF($5, ''), NULLIF($6, ''), $7::jsonb
		)
		RETURNING `+auditColumns,
		actorRef, action, entityType, entityID,
		policyVersion, reasonCode, []byte(metadata),
	).Scan(
		&audit.ID,
		&audit.ActorRef,
		&audit.Action,
		&audit.EntityType,
		&audit.EntityID,
		&audit.PolicyVersion,
		&audit.ReasonCode,
		&audit.Metadata,
		&audit.CreatedAt,
	); err != nil {
		return AuditLog{}, fmt.Errorf("runtime: insert audit log: %w", err)
	}
	return audit, nil
}

// ListAuditLogsInput filters the audit log list. Empty fields match every row.
type ListAuditLogsInput struct {
	ActorRef   string
	Action     string
	EntityType string
	EntityID   string
}

// ListAuditLogs returns immutable audit rows ordered by creation time
// descending, then id descending.
func ListAuditLogs(ctx context.Context, tx *database.Tx, input ListAuditLogsInput) ([]AuditLog, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return nil, err
	}
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 4)
	addCondition := func(column, value string) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if actorRef := strings.TrimSpace(input.ActorRef); actorRef != "" {
		addCondition("actor_ref", actorRef)
	}
	if action := strings.TrimSpace(input.Action); action != "" {
		addCondition("action", action)
	}
	if entityType := strings.TrimSpace(input.EntityType); entityType != "" {
		addCondition("entity_type", entityType)
	}
	if entityID := strings.TrimSpace(input.EntityID); entityID != "" {
		if err := validateUUID("entity_id", entityID); err != nil {
			return nil, err
		}
		addCondition("entity_id", entityID)
	}
	query := `SELECT ` + auditColumns + ` FROM audit_logs`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, " AND ")
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := runtimeTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list audit logs: %w", err)
	}
	defer rows.Close()
	logs := make([]AuditLog, 0)
	for rows.Next() {
		var audit AuditLog
		if err := rows.Scan(
			&audit.ID,
			&audit.ActorRef,
			&audit.Action,
			&audit.EntityType,
			&audit.EntityID,
			&audit.PolicyVersion,
			&audit.ReasonCode,
			&audit.Metadata,
			&audit.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("runtime: scan audit log: %w", err)
		}
		logs = append(logs, audit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtime: iterate audit logs: %w", err)
	}
	return logs, nil
}
