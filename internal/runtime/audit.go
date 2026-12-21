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
