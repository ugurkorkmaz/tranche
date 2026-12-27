package api

import (
	"encoding/json"

	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

func simRunStatusToProto(value string) runtimev1.SimRunStatus {
	switch value {
	case runtimepkg.SimRunStatusPending:
		return runtimev1.SimRunStatus_SIM_RUN_STATUS_PENDING
	case runtimepkg.SimRunStatusRunning:
		return runtimev1.SimRunStatus_SIM_RUN_STATUS_RUNNING
	case runtimepkg.SimRunStatusCompleted:
		return runtimev1.SimRunStatus_SIM_RUN_STATUS_COMPLETED
	case runtimepkg.SimRunStatusFailed:
		return runtimev1.SimRunStatus_SIM_RUN_STATUS_FAILED
	default:
		return runtimev1.SimRunStatus_SIM_RUN_STATUS_UNSPECIFIED
	}
}

func simRunStatusFromProto(value runtimev1.SimRunStatus) string {
	switch value {
	case runtimev1.SimRunStatus_SIM_RUN_STATUS_COMPLETED:
		return runtimepkg.SimRunStatusCompleted
	case runtimev1.SimRunStatus_SIM_RUN_STATUS_FAILED:
		return runtimepkg.SimRunStatusFailed
	default:
		return ""
	}
}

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

func toProtoSimRun(item runtimepkg.SimRun) *runtimev1.SimRun {
	return &runtimev1.SimRun{
		Id:              item.ID,
		Name:            item.Name,
		Seed:            item.Seed,
		Scenario:        item.Scenario,
		Status:          simRunStatusToProto(item.Status),
		ClockAt:         protoTimestampPtr(item.ClockAt),
		InvariantReport: string(item.InvariantReport),
		StartedAt:       protoTimestampPtr(item.StartedAt),
		FinishedAt:      protoTimestampPtr(item.FinishedAt),
		CreatedAt:       protoTimestamp(item.CreatedAt),
		UpdatedAt:       protoTimestamp(item.UpdatedAt),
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
