package api

import (
	"encoding/json"

	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

func outboxStatusToProto(value string) runtimev1.OutboxStatus {
	switch value {
	case runtimepkg.OutboxStatusPending:
		return runtimev1.OutboxStatus_OUTBOX_STATUS_PENDING
	case runtimepkg.OutboxStatusPublished:
		return runtimev1.OutboxStatus_OUTBOX_STATUS_PUBLISHED
	case runtimepkg.OutboxStatusFailed:
		return runtimev1.OutboxStatus_OUTBOX_STATUS_FAILED
	default:
		return runtimev1.OutboxStatus_OUTBOX_STATUS_UNSPECIFIED
	}
}

func toProtoOutboxEvent(item runtimepkg.OutboxEvent) *runtimev1.OutboxEvent {
	return &runtimev1.OutboxEvent{
		Id:            item.ID,
		EventId:       item.EventID,
		AggregateType: item.AggregateType,
		AggregateId:   item.AggregateID,
		EventType:     item.EventType,
		DedupeKey:     item.DedupeKey,
		Payload:       string(item.Payload),
		Status:        outboxStatusToProto(item.Status),
		Attempts:      item.Attempts,
		AvailableAt:   protoTimestamp(item.AvailableAt),
		ClaimedBy:     item.ClaimedBy,
		ClaimedUntil:  protoTimestampPtr(item.ClaimedUntil),
		LastAttemptAt: protoTimestampPtr(item.LastAttemptAt),
		PublishedAt:   protoTimestampPtr(item.PublishedAt),
		LastError:     item.LastError,
		CreatedAt:     protoTimestamp(item.CreatedAt),
	}
}

func jsonText(raw json.RawMessage) string {
	return string(raw)
}

func toProtoAuditLog(item runtimepkg.AuditLog) *runtimev1.AuditLog {
	return &runtimev1.AuditLog{
		Id:            item.ID,
		ActorRef:      item.ActorRef,
		Action:        item.Action,
		EntityType:    item.EntityType,
		EntityId:      item.EntityID,
		PolicyVersion: item.PolicyVersion,
		ReasonCode:    item.ReasonCode,
		Metadata:      jsonText(item.Metadata),
		CreatedAt:     protoTimestamp(item.CreatedAt),
	}
}
