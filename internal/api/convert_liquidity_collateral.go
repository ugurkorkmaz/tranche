package api

import (
	"github.com/ugurkorkmaz/tranche/internal/collateral"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
)

func facilityStatusToProto(value string) liquidityv1.BridgeFacilityStatus {
	switch value {
	case liquidity.BridgeFacilityStatusActive:
		return liquidityv1.BridgeFacilityStatus_BRIDGE_FACILITY_STATUS_ACTIVE
	case liquidity.BridgeFacilityStatusSuspended:
		return liquidityv1.BridgeFacilityStatus_BRIDGE_FACILITY_STATUS_SUSPENDED
	case liquidity.BridgeFacilityStatusClosed:
		return liquidityv1.BridgeFacilityStatus_BRIDGE_FACILITY_STATUS_CLOSED
	default:
		return liquidityv1.BridgeFacilityStatus_BRIDGE_FACILITY_STATUS_UNSPECIFIED
	}
}

func trancheStateToProto(value string) liquidityv1.BridgeTrancheState {
	switch value {
	case liquidity.BridgeTrancheStateAvailable:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_AVAILABLE
	case liquidity.BridgeTrancheStateDrawn:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_DRAWN
	case liquidity.BridgeTrancheStatePartiallyRepaid:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID
	case liquidity.BridgeTrancheStateRepaid:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_REPAID
	case liquidity.BridgeTrancheStateCappedRejected:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_CAPPED_REJECTED
	case liquidity.BridgeTrancheStateOverdueEscalated:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_OVERDUE_ESCALATED
	default:
		return liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_UNSPECIFIED
	}
}

func toProtoReserve(item liquidity.Reserve) *liquidityv1.Reserve {
	return &liquidityv1.Reserve{
		Id:              item.ID,
		PoolId:          item.PoolID,
		Currency:        protoCurrency(item.Currency, item.Scale),
		TargetAmount:    protoMoney(item.Currency, item.Scale, item.TargetAmount),
		AvailableAmount: protoMoney(item.Currency, item.Scale, item.AvailableAmount),
		PolicyVersion:   item.PolicyVersion,
		CreatedAt:       protoTimestamp(item.CreatedAt),
		UpdatedAt:       protoTimestamp(item.UpdatedAt),
	}
}

func toProtoBridgeFacility(item liquidity.BridgeFacility) *liquidityv1.BridgeFacility {
	return &liquidityv1.BridgeFacility{
		Id:            item.ID,
		Code:          item.Code,
		ProviderName:  item.ProviderName,
		CapAmount:     protoMoney(item.Currency, item.Scale, item.CapAmount),
		FeeBps:        item.FeeBps,
		Status:        facilityStatusToProto(item.Status),
		PolicyVersion: item.PolicyVersion,
		CreatedAt:     protoTimestamp(item.CreatedAt),
		UpdatedAt:     protoTimestamp(item.UpdatedAt),
	}
}

func toProtoBridgeTranche(item liquidity.BridgeTranche) *liquidityv1.BridgeTranche {
	return &liquidityv1.BridgeTranche{
		Id:                item.ID,
		FacilityId:        item.FacilityID,
		PoolId:            item.PoolID,
		PrincipalAmount:   protoMoney(item.Currency, item.Scale, item.PrincipalAmount),
		OutstandingAmount: protoMoney(item.Currency, item.Scale, item.OutstandingAmount),
		State:             trancheStateToProto(item.State),
		DueOn:             item.DueOn,
		PolicyVersion:     item.PolicyVersion,
		ReasonCode:        reasonCodeToProto(item.ReasonCode),
		CreatedAt:         protoTimestamp(item.CreatedAt),
		UpdatedAt:         protoTimestamp(item.UpdatedAt),
	}
}

func toProtoSlipEvent(item liquidity.SlipEvent) *liquidityv1.SlipEvent {
	return &liquidityv1.SlipEvent{
		Id:            item.ID,
		AllocationId:  item.AllocationID,
		PoolId:        item.PoolID,
		QuotaId:       item.QuotaID,
		FromPeriod:    item.FromPeriod,
		ToPeriod:      item.ToPeriod,
		SlippedAmount: protoMoney(item.Currency, item.Scale, item.SlippedAmount),
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		PolicyVersion: item.PolicyVersion,
		CreatedAt:     protoTimestamp(item.CreatedAt),
	}
}

func collateralStateToProto(value string) collateralv1.CollateralState {
	switch value {
	case collateral.StateNone:
		return collateralv1.CollateralState_COLLATERAL_STATE_NONE
	case collateral.StatePendingAppraisal:
		return collateralv1.CollateralState_COLLATERAL_STATE_PENDING_APPRAISAL
	case collateral.StatePledged:
		return collateralv1.CollateralState_COLLATERAL_STATE_PLEDGED
	case collateral.StateReleased:
		return collateralv1.CollateralState_COLLATERAL_STATE_RELEASED
	case collateral.StateDefaultTriggered:
		return collateralv1.CollateralState_COLLATERAL_STATE_DEFAULT_TRIGGERED
	case collateral.StateEnforcement:
		return collateralv1.CollateralState_COLLATERAL_STATE_ENFORCEMENT
	case collateral.StateLiquidated:
		return collateralv1.CollateralState_COLLATERAL_STATE_LIQUIDATED
	default:
		return collateralv1.CollateralState_COLLATERAL_STATE_UNSPECIFIED
	}
}

func defaultStateToProto(value string) collateralv1.DefaultState {
	switch value {
	case collateral.DefaultStateOpen:
		return collateralv1.DefaultState_DEFAULT_STATE_OPEN
	case collateral.DefaultStateNotice:
		return collateralv1.DefaultState_DEFAULT_STATE_NOTICE
	case collateral.DefaultStateRestructured:
		return collateralv1.DefaultState_DEFAULT_STATE_RESTRUCTURED
	case collateral.DefaultStateEnforcement:
		return collateralv1.DefaultState_DEFAULT_STATE_ENFORCEMENT
	case collateral.DefaultStateLiquidated:
		return collateralv1.DefaultState_DEFAULT_STATE_LIQUIDATED
	case collateral.DefaultStateResolved:
		return collateralv1.DefaultState_DEFAULT_STATE_RESOLVED
	default:
		return collateralv1.DefaultState_DEFAULT_STATE_UNSPECIFIED
	}
}

func defaultActionTypeFromProto(value collateralv1.DefaultActionType) string {
	switch value {
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_NOTICE:
		return collateral.ActionTypeNotice
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_RESTRUCTURE:
		return collateral.ActionTypeRestructure
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_REVALUATION:
		return collateral.ActionTypeRevaluation
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_LIEN_HARDENING:
		return collateral.ActionTypeLienHardening
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_ENFORCEMENT:
		return collateral.ActionTypeEnforcement
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_LIQUIDATION:
		return collateral.ActionTypeLiquidation
	case collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_RESOLUTION:
		return collateral.ActionTypeResolution
	default:
		return ""
	}
}

func defaultActionTypeToProto(value string) collateralv1.DefaultActionType {
	switch value {
	case collateral.ActionTypeNotice:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_NOTICE
	case collateral.ActionTypeRestructure:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_RESTRUCTURE
	case collateral.ActionTypeRevaluation:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_REVALUATION
	case collateral.ActionTypeLienHardening:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_LIEN_HARDENING
	case collateral.ActionTypeEnforcement:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_ENFORCEMENT
	case collateral.ActionTypeLiquidation:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_LIQUIDATION
	case collateral.ActionTypeResolution:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_RESOLUTION
	default:
		return collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_UNSPECIFIED
	}
}

func actionStatusToProto(value string) collateralv1.ActionStatus {
	switch value {
	case collateral.ActionStatusPlanned:
		return collateralv1.ActionStatus_ACTION_STATUS_PLANNED
	case collateral.ActionStatusDone:
		return collateralv1.ActionStatus_ACTION_STATUS_DONE
	case collateral.ActionStatusCancelled:
		return collateralv1.ActionStatus_ACTION_STATUS_CANCELLED
	default:
		return collateralv1.ActionStatus_ACTION_STATUS_UNSPECIFIED
	}
}

func toProtoCollateral(item collateral.Collateral) *collateralv1.Collateral {
	return &collateralv1.Collateral{
		Id:             item.ID,
		QuotaId:        item.QuotaID,
		ParticipantId:  item.ParticipantID,
		CollateralType: item.CollateralType,
		Description:    item.Description,
		AppraisedValue: protoMoney(item.Currency, item.Scale, item.AppraisedValue),
		State:          collateralStateToProto(item.State),
		PolicyVersion:  item.PolicyVersion,
		BranchId:       item.BranchID,
		CreatedAt:      protoTimestamp(item.CreatedAt),
		UpdatedAt:      protoTimestamp(item.UpdatedAt),
	}
}

func toProtoCollateralValuation(item collateral.CollateralValuation) *collateralv1.CollateralValuation {
	return &collateralv1.CollateralValuation{
		Id:             item.ID,
		CollateralId:   item.CollateralID,
		AppraisedValue: protoMoney(item.Currency, item.Scale, item.AppraisedValue),
		Source:         item.Source,
		ValuedAt:       protoTimestamp(item.ValuedAt),
		CreatedAt:      protoTimestamp(item.CreatedAt),
	}
}

func toProtoCollateralAction(item collateral.DefaultAction) *collateralv1.CollateralAction {
	return &collateralv1.CollateralAction{
		Id:            item.ID,
		DefaultId:     item.DefaultID,
		ActionType:    defaultActionTypeToProto(item.ActionType),
		Status:        actionStatusToProto(item.Status),
		Note:          item.Note,
		ActorRef:      item.ActorRef,
		PolicyVersion: item.PolicyVersion,
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		CreatedAt:     protoTimestamp(item.CreatedAt),
		PerformedAt:   protoTimestampPtr(item.PerformedAt),
	}
}

func toProtoCollateralDefault(item collateral.Default) *collateralv1.CollateralDefault {
	actions := make([]*collateralv1.CollateralAction, 0, len(item.Actions))
	for _, action := range item.Actions {
		actions = append(actions, toProtoCollateralAction(action))
	}
	return &collateralv1.CollateralDefault{
		Id:            item.ID,
		QuotaId:       item.QuotaID,
		CollateralId:  item.CollateralID,
		State:         defaultStateToProto(item.State),
		MissedAmount:  protoMoney(item.Currency, item.Scale, item.MissedAmount),
		PolicyVersion: item.PolicyVersion,
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		OpenedAt:      protoTimestamp(item.OpenedAt),
		ResolvedAt:    protoTimestampPtr(item.ResolvedAt),
		Actions:       actions,
	}
}

func lienStatusToProto(value string) collateralv1.LienStatus {
	switch value {
	case collateral.LienStatusActive:
		return collateralv1.LienStatus_LIEN_STATUS_ACTIVE
	case collateral.LienStatusReleased:
		return collateralv1.LienStatus_LIEN_STATUS_RELEASED
	case collateral.LienStatusEnforced:
		return collateralv1.LienStatus_LIEN_STATUS_ENFORCED
	default:
		return collateralv1.LienStatus_LIEN_STATUS_UNSPECIFIED
	}
}

func toProtoLien(item collateral.Lien) *collateralv1.Lien {
	return &collateralv1.Lien{
		Id:           item.ID,
		CollateralId: item.CollateralID,
		PoolId:       item.PoolID,
		Priority:     item.Priority,
		Amount:       protoMoney(item.Currency, item.Scale, item.Amount),
		Status:       lienStatusToProto(item.Status),
		CreatedAt:    protoTimestamp(item.CreatedAt),
		ReleasedAt:   protoTimestampPtr(item.ReleasedAt),
	}
}
