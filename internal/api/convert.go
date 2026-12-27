package api

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

var reasonCodeNames map[string]commonv1.ReasonCode

func init() {
	reasonCodeNames = make(map[string]commonv1.ReasonCode)
	for name, value := range commonv1.ReasonCode_value {
		if name == "REASON_CODE_UNSPECIFIED" {
			continue
		}
		reasonCodeNames[strings.TrimPrefix(name, "REASON_CODE_")] = commonv1.ReasonCode(value)
	}
}

func reasonCodeFromProto(code commonv1.ReasonCode) string {
	if code == commonv1.ReasonCode_REASON_CODE_UNSPECIFIED {
		return ""
	}
	return strings.TrimPrefix(code.String(), "REASON_CODE_")
}

func reasonCodeToProto(code string) commonv1.ReasonCode {
	if value, ok := reasonCodeNames[strings.TrimSpace(code)]; ok {
		return value
	}
	return commonv1.ReasonCode_REASON_CODE_UNSPECIFIED
}

func protoTimestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func protoTimestampPtr(value *time.Time) *timestamppb.Timestamp {
	if value == nil || value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func timeFromProto(value *timestamppb.Timestamp) *time.Time {
	if value == nil {
		return nil
	}
	t := value.AsTime().UTC()
	return &t
}

func protoCurrency(currency string, scale int32) *commonv1.CurrencySpec {
	return &commonv1.CurrencySpec{Currency: currency, Scale: scale}
}

func protoMoney(currency string, scale int32, amount int64) *commonv1.Money {
	return &commonv1.Money{Currency: currency, Scale: scale, Amount: amount}
}

func requireMoney(field string, money *commonv1.Money) (int64, string, int32, error) {
	if money == nil {
		return 0, "", 0, fmt.Errorf("%w: %s is required", ErrInvalidInput, field)
	}
	return money.Amount, money.Currency, money.Scale, nil
}

func requireCurrency(field string, spec *commonv1.CurrencySpec) (string, int32, error) {
	if spec == nil {
		return "", 0, fmt.Errorf("%w: %s is required", ErrInvalidInput, field)
	}
	return spec.Currency, spec.Scale, nil
}

func deliveryStrategyFromProto(value poolv1.DeliveryStrategy) string {
	switch value {
	case poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY:
		return pool.DeliveryStrategyLottery
	case poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL:
		return pool.DeliveryStrategySequential
	case poolv1.DeliveryStrategy_DELIVERY_STRATEGY_ACCELERATED:
		return pool.DeliveryStrategyAccelerated
	case poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SPLIT:
		return pool.DeliveryStrategySplit
	case poolv1.DeliveryStrategy_DELIVERY_STRATEGY_REVISED:
		return pool.DeliveryStrategyRevised
	default:
		return ""
	}
}

func deliveryStrategyToProto(value string) poolv1.DeliveryStrategy {
	switch value {
	case pool.DeliveryStrategyLottery:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY
	case pool.DeliveryStrategySequential:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL
	case pool.DeliveryStrategyAccelerated:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_ACCELERATED
	case pool.DeliveryStrategySplit:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SPLIT
	case pool.DeliveryStrategyRevised:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_REVISED
	default:
		return poolv1.DeliveryStrategy_DELIVERY_STRATEGY_UNSPECIFIED
	}
}

func poolStatusFromProto(value poolv1.PoolStatus) string {
	switch value {
	case poolv1.PoolStatus_POOL_STATUS_DRAFT:
		return pool.PoolStatusDraft
	case poolv1.PoolStatus_POOL_STATUS_ACTIVE:
		return pool.PoolStatusActive
	case poolv1.PoolStatus_POOL_STATUS_CLOSED:
		return pool.PoolStatusClosed
	default:
		return ""
	}
}

func poolStatusToProto(value string) poolv1.PoolStatus {
	switch value {
	case pool.PoolStatusDraft:
		return poolv1.PoolStatus_POOL_STATUS_DRAFT
	case pool.PoolStatusActive:
		return poolv1.PoolStatus_POOL_STATUS_ACTIVE
	case pool.PoolStatusClosed:
		return poolv1.PoolStatus_POOL_STATUS_CLOSED
	default:
		return poolv1.PoolStatus_POOL_STATUS_UNSPECIFIED
	}
}

func quotaStateFromProto(value poolv1.QuotaState) string {
	switch value {
	case poolv1.QuotaState_QUOTA_STATE_PENDING:
		return pool.QuotaStatePending
	case poolv1.QuotaState_QUOTA_STATE_ACTIVE:
		return pool.QuotaStateActive
	case poolv1.QuotaState_QUOTA_STATE_DELINQUENT:
		return pool.QuotaStateDelinquent
	case poolv1.QuotaState_QUOTA_STATE_ELIGIBLE:
		return pool.QuotaStateEligible
	case poolv1.QuotaState_QUOTA_STATE_SCHEDULED:
		return pool.QuotaStateScheduled
	case poolv1.QuotaState_QUOTA_STATE_DELIVERED:
		return pool.QuotaStateDelivered
	case poolv1.QuotaState_QUOTA_STATE_RESCHEDULED:
		return pool.QuotaStateRescheduled
	case poolv1.QuotaState_QUOTA_STATE_EARLY_EXIT_SETTLED:
		return pool.QuotaStateEarlyExitSettled
	case poolv1.QuotaState_QUOTA_STATE_TRANSFERRED:
		return pool.QuotaStateTransferred
	case poolv1.QuotaState_QUOTA_STATE_COLLATERAL_DEFAULT:
		return pool.QuotaStateCollateralDefault
	default:
		return ""
	}
}

func toProtoQuotaPayment(item pool.Payment) *poolv1.QuotaPayment {
	return &poolv1.QuotaPayment{
		Id:                  item.ID,
		QuotaId:             item.QuotaID,
		ScheduleId:          item.ScheduleID,
		PeriodNo:            item.PeriodNo,
		Amount:              protoMoney(item.Currency, item.Scale, item.Amount),
		FeeAmount:           protoMoney(item.Currency, item.Scale, item.FeeAmount),
		TotalAmount:         protoMoney(item.Currency, item.Scale, item.TotalAmount),
		PaidAt:              protoTimestamp(item.PaidAt),
		PolicyVersion:       item.PolicyVersion,
		ReasonCode:          reasonCodeToProto(item.ReasonCode),
		Reference:           item.Reference,
		LedgerTransactionId: item.LedgerTransactionID,
		CreatedAt:           protoTimestamp(item.CreatedAt),
	}
}

func toProtoSchedule(item pool.Schedule) *poolv1.Schedule {
	return &poolv1.Schedule{
		Id:        item.ID,
		QuotaId:   item.QuotaID,
		PeriodNo:  item.PeriodNo,
		DueOn:     item.DueOn,
		Amount:    protoMoney(item.Currency, item.Scale, item.Amount),
		FeeAmount: protoMoney(item.Currency, item.Scale, item.FeeAmount),
		Status:    item.Status,
		PaidAt:    protoTimestampPtr(item.PaidAt),
	}
}

func quotaStateToProto(value string) poolv1.QuotaState {
	switch value {
	case pool.QuotaStatePending:
		return poolv1.QuotaState_QUOTA_STATE_PENDING
	case pool.QuotaStateActive:
		return poolv1.QuotaState_QUOTA_STATE_ACTIVE
	case pool.QuotaStateDelinquent:
		return poolv1.QuotaState_QUOTA_STATE_DELINQUENT
	case pool.QuotaStateEligible:
		return poolv1.QuotaState_QUOTA_STATE_ELIGIBLE
	case pool.QuotaStateScheduled:
		return poolv1.QuotaState_QUOTA_STATE_SCHEDULED
	case pool.QuotaStateDelivered:
		return poolv1.QuotaState_QUOTA_STATE_DELIVERED
	case pool.QuotaStateRescheduled:
		return poolv1.QuotaState_QUOTA_STATE_RESCHEDULED
	case pool.QuotaStateEarlyExitSettled:
		return poolv1.QuotaState_QUOTA_STATE_EARLY_EXIT_SETTLED
	case pool.QuotaStateTransferred:
		return poolv1.QuotaState_QUOTA_STATE_TRANSFERRED
	case pool.QuotaStateCollateralDefault:
		return poolv1.QuotaState_QUOTA_STATE_COLLATERAL_DEFAULT
	default:
		return poolv1.QuotaState_QUOTA_STATE_UNSPECIFIED
	}
}

func allocationStateToProto(value string) poolv1.AllocationState {
	switch value {
	case pool.AllocationStateDraft:
		return poolv1.AllocationState_ALLOCATION_STATE_DRAFT
	case pool.AllocationStateFundabilityChecked:
		return poolv1.AllocationState_ALLOCATION_STATE_FUNDABILITY_CHECKED
	case pool.AllocationStateFundedByReserve:
		return poolv1.AllocationState_ALLOCATION_STATE_FUNDED_BY_RESERVE
	case pool.AllocationStateFundedByHybridBridge:
		return poolv1.AllocationState_ALLOCATION_STATE_FUNDED_BY_HYBRID_BRIDGE
	case pool.AllocationStateSlippedRescheduled:
		return poolv1.AllocationState_ALLOCATION_STATE_SLIPPED_RESCHEDULED
	case pool.AllocationStateOnHold:
		return poolv1.AllocationState_ALLOCATION_STATE_ON_HOLD
	case pool.AllocationStateSettlementPending:
		return poolv1.AllocationState_ALLOCATION_STATE_SETTLEMENT_PENDING
	case pool.AllocationStateSettled:
		return poolv1.AllocationState_ALLOCATION_STATE_SETTLED
	case pool.AllocationStateCompensated:
		return poolv1.AllocationState_ALLOCATION_STATE_COMPENSATED
	default:
		return poolv1.AllocationState_ALLOCATION_STATE_UNSPECIFIED
	}
}

func settlementModeFromProto(value poolv1.SettlementMode) string {
	switch value {
	case poolv1.SettlementMode_SETTLEMENT_MODE_LUMP_SUM:
		return pool.SettlementModeLumpSum
	case poolv1.SettlementMode_SETTLEMENT_MODE_INSTALLMENTS:
		return pool.SettlementModeInstallments
	default:
		return ""
	}
}

func settlementModeToProto(value string) poolv1.SettlementMode {
	switch value {
	case pool.SettlementModeLumpSum:
		return poolv1.SettlementMode_SETTLEMENT_MODE_LUMP_SUM
	case pool.SettlementModeInstallments:
		return poolv1.SettlementMode_SETTLEMENT_MODE_INSTALLMENTS
	default:
		return poolv1.SettlementMode_SETTLEMENT_MODE_UNSPECIFIED
	}
}

func installmentTriggerFromProto(value poolv1.InstallmentTrigger) string {
	switch value {
	case poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_FIXED_DATE:
		return pool.InstallmentTriggerFixedDate
	case poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED:
		return pool.InstallmentTriggerLiquidity
	case poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_HYBRID:
		return pool.InstallmentTriggerHybrid
	default:
		return ""
	}
}

func installmentTriggerToProto(value string) poolv1.InstallmentTrigger {
	switch value {
	case pool.InstallmentTriggerFixedDate:
		return poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_FIXED_DATE
	case pool.InstallmentTriggerLiquidity:
		return poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_LIQUIDITY_TRIGGERED
	case pool.InstallmentTriggerHybrid:
		return poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_HYBRID
	default:
		return poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_UNSPECIFIED
	}
}

func exitStateToProto(value string) poolv1.ExitState {
	switch value {
	case pool.ExitStateRequested:
		return poolv1.ExitState_EXIT_STATE_REQUESTED
	case "APPROVED":
		return poolv1.ExitState_EXIT_STATE_APPROVED
	case pool.ExitStateSettling:
		return poolv1.ExitState_EXIT_STATE_SETTLING
	case pool.ExitStateSettled:
		return poolv1.ExitState_EXIT_STATE_SETTLED
	case "CANCELLED":
		return poolv1.ExitState_EXIT_STATE_CANCELLED
	default:
		return poolv1.ExitState_EXIT_STATE_UNSPECIFIED
	}
}

func installmentStatusToProto(value string) poolv1.InstallmentStatus {
	switch value {
	case pool.InstallmentStatusPlanned:
		return poolv1.InstallmentStatus_INSTALLMENT_STATUS_PLANNED
	case "DUE":
		return poolv1.InstallmentStatus_INSTALLMENT_STATUS_DUE
	case pool.InstallmentStatusPaid:
		return poolv1.InstallmentStatus_INSTALLMENT_STATUS_PAID
	case "CANCELLED":
		return poolv1.InstallmentStatus_INSTALLMENT_STATUS_CANCELLED
	default:
		return poolv1.InstallmentStatus_INSTALLMENT_STATUS_UNSPECIFIED
	}
}

func feePayerFromProto(value poolv1.TransferFeePayer) string {
	switch value {
	case poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE:
		return pool.FeePayerNone
	case poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_TRANSFEROR:
		return pool.FeePayerTransferor
	case poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_TRANSFEREE:
		return pool.FeePayerTransferee
	case poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_SHARED:
		return pool.FeePayerShared
	default:
		return ""
	}
}

func feePayerToProto(value string) poolv1.TransferFeePayer {
	switch value {
	case pool.FeePayerNone:
		return poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE
	case pool.FeePayerTransferor:
		return poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_TRANSFEROR
	case pool.FeePayerTransferee:
		return poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_TRANSFEREE
	case pool.FeePayerShared:
		return poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_SHARED
	default:
		return poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_UNSPECIFIED
	}
}

func transferStateToProto(value string) poolv1.TransferState {
	switch value {
	case pool.TransferStateRequested:
		return poolv1.TransferState_TRANSFER_STATE_REQUESTED
	case pool.TransferStateCollateralVerified:
		return poolv1.TransferState_TRANSFER_STATE_COLLATERAL_VERIFIED
	case pool.TransferStateApproved:
		return poolv1.TransferState_TRANSFER_STATE_APPROVED
	case pool.TransferStateCompleted:
		return poolv1.TransferState_TRANSFER_STATE_COMPLETED
	case pool.TransferStateCancelled:
		return poolv1.TransferState_TRANSFER_STATE_CANCELLED
	default:
		return poolv1.TransferState_TRANSFER_STATE_UNSPECIFIED
	}
}

func toProtoPool(item pool.Pool) *poolv1.Pool {
	return &poolv1.Pool{
		Id:               item.ID,
		Code:             item.Code,
		Name:             item.Name,
		Currency:         protoCurrency(item.Currency, item.Scale),
		DeliveryStrategy: deliveryStrategyToProto(item.DeliveryStrategy),
		Status:           poolStatusToProto(item.Status),
		BranchId:         item.BranchID,
		PolicyVersion:    item.PolicyVersion,
		StartsOn:         item.StartsOn,
		EndsOn:           item.EndsOn,
		CreatedAt:        protoTimestamp(item.CreatedAt),
		UpdatedAt:        protoTimestamp(item.UpdatedAt),
	}
}

func toProtoQuota(item pool.Quota) *poolv1.Quota {
	return &poolv1.Quota{
		Id:                    item.ID,
		PoolId:                item.PoolID,
		QuotaNo:               item.QuotaNo,
		ParticipantId:         item.ParticipantID,
		State:                 quotaStateToProto(item.State),
		TargetAmount:          protoMoney(item.Currency, item.Scale, item.TargetAmount),
		PaidAmount:            protoMoney(item.Currency, item.Scale, item.PaidAmount),
		InstallmentAmount:     protoMoney(item.Currency, item.Scale, item.InstallmentAmount),
		InstallmentCount:      item.InstallmentCount,
		TargetPeriod:          item.TargetPeriod,
		DeliveryStrategy:      deliveryStrategyToProto(item.DeliveryStrategy),
		BranchId:              item.BranchID,
		PolicyVersion:         item.PolicyVersion,
		ParticipationFeeFixed: protoMoney(item.Currency, item.Scale, item.ParticipationFeeFixed),
		ParticipationFeeBps:   item.ParticipationFeeBps,
		ParticipationFeeTotal: protoMoney(item.Currency, item.Scale, item.ParticipationFeeTotal),
		FeePaidAmount:         protoMoney(item.Currency, item.Scale, item.FeePaidAmount),
		CreatedAt:             protoTimestamp(item.CreatedAt),
		UpdatedAt:             protoTimestamp(item.UpdatedAt),
	}
}

func toProtoDraw(item pool.Draw) *poolv1.LotteryDraw {
	entries := make([]*poolv1.LotteryDrawEntry, 0, len(item.Entries))
	for _, entry := range item.Entries {
		entries = append(entries, &poolv1.LotteryDrawEntry{
			Id:           entry.ID,
			QuotaId:      entry.QuotaID,
			Position:     entry.Position,
			Selected:     entry.Selected,
			SelectedRank: entry.SelectedRank,
		})
	}
	return &poolv1.LotteryDraw{
		Id:            item.ID,
		PoolId:        item.PoolID,
		Period:        item.Period,
		DrawNo:        item.DrawNo,
		Seed:          item.Seed,
		Algorithm:     item.Algorithm,
		PolicyVersion: item.PolicyVersion,
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		DrawnAt:       protoTimestamp(item.DrawnAt),
		Entries:       entries,
	}
}

func toProtoAllocation(item pool.Allocation) *poolv1.PoolAllocation {
	conditions := make([]*poolv1.AllocationCondition, 0, len(item.Plan.Conditions))
	for _, condition := range item.Plan.Conditions {
		conditions = append(conditions, &poolv1.AllocationCondition{
			Code:      condition.Code,
			Satisfied: condition.Satisfied,
			Detail:    condition.Detail,
		})
	}
	money := func(amount int64) *commonv1.Money {
		return protoMoney(item.Plan.Currency, item.Plan.Scale, amount)
	}
	return &poolv1.PoolAllocation{
		Id:      item.ID,
		QuotaId: item.QuotaID,
		PoolId:  item.PoolID,
		Plan: &poolv1.AllocationPlan{
			QuotaId: item.Plan.QuotaID,
			Period:  item.Plan.Period,
			Amount:  money(item.Plan.Amount),
			FundingMix: &poolv1.FundingMix{
				Reserve: money(item.Plan.FundingMix.Reserve),
				Bridge:  money(item.Plan.FundingMix.Bridge),
				Slipped: money(item.Plan.FundingMix.Slipped),
				Hold:    money(item.Plan.FundingMix.Hold),
				Cash:    money(item.Plan.FundingMix.Cash),
			},
			Conditions:    conditions,
			PolicyVersion: item.Plan.PolicyVersion,
			ReasonCode:    reasonCodeToProto(item.Plan.ReasonCode),
		},
		State:       allocationStateToProto(item.State),
		ReasonCode:  reasonCodeToProto(item.Plan.ReasonCode),
		DrawEntryId: item.DrawEntryID,
		CreatedAt:   protoTimestamp(item.CreatedAt),
		UpdatedAt:   protoTimestamp(item.UpdatedAt),
	}
}

func toProtoRevision(item pool.QuotaRevision) *poolv1.QuotaRevision {
	return &poolv1.QuotaRevision{
		Id:                   item.ID,
		QuotaId:              item.QuotaID,
		EffectivePeriod:      item.EffectivePeriod,
		OldTargetAmount:      protoMoney(item.Currency, item.Scale, item.OldTargetAmount),
		NewTargetAmount:      protoMoney(item.Currency, item.Scale, item.NewTargetAmount),
		OldInstallmentAmount: protoMoney(item.Currency, item.Scale, item.OldInstallmentAmount),
		NewInstallmentAmount: protoMoney(item.Currency, item.Scale, item.NewInstallmentAmount),
		OldTermMonths:        item.OldTermMonths,
		NewTermMonths:        item.NewTermMonths,
		PolicyVersion:        item.PolicyVersion,
		ReasonCode:           reasonCodeToProto(item.ReasonCode),
		CreatedAt:            protoTimestamp(item.CreatedAt),
	}
}

func toProtoExit(item pool.Exit) *poolv1.QuotaExit {
	installments := make([]*poolv1.ExitInstallment, 0, len(item.Installments))
	for _, installment := range item.Installments {
		installments = append(installments, &poolv1.ExitInstallment{
			Id:            installment.ID,
			ExitId:        installment.ExitID,
			InstallmentNo: installment.InstallmentNo,
			Amount:        protoMoney(installment.Currency, installment.Scale, installment.Amount),
			DueOn:         installment.DueOn,
			Status:        installmentStatusToProto(installment.Status),
			PaidAt:        protoTimestampPtr(installment.PaidAt),
		})
	}
	return &poolv1.QuotaExit{
		Id:                 item.ID,
		QuotaId:            item.QuotaID,
		SettlementMode:     settlementModeToProto(item.SettlementMode),
		InstallmentTrigger: installmentTriggerToProto(item.InstallmentTrigger),
		MaxMonths:          item.MaxMonths,
		PrincipalBase:      protoMoney(item.Currency, item.Scale, item.PrincipalBase),
		WithheldAmount:     protoMoney(item.Currency, item.Scale, item.WithheldAmount),
		SettlementAmount:   protoMoney(item.Currency, item.Scale, item.SettlementAmount),
		PaidAmount:         protoMoney(item.Currency, item.Scale, item.PaidAmount),
		State:              exitStateToProto(item.State),
		PolicyVersion:      item.PolicyVersion,
		ReasonCode:         reasonCodeToProto(item.ReasonCode),
		Installments:       installments,
		CreatedAt:          protoTimestamp(item.CreatedAt),
		UpdatedAt:          protoTimestamp(item.UpdatedAt),
	}
}

func toProtoTransfer(item pool.Transfer) *poolv1.QuotaTransfer {
	return &poolv1.QuotaTransfer{
		Id:                item.ID,
		QuotaId:           item.QuotaID,
		FromParticipantId: item.FromParticipantID,
		ToParticipantId:   item.ToParticipantID,
		TransferFee:       protoMoney(item.Currency, item.Scale, item.TransferFee),
		FeePayer:          feePayerToProto(item.FeePayer),
		State:             transferStateToProto(item.State),
		PolicyVersion:     item.PolicyVersion,
		ReasonCode:        reasonCodeToProto(item.ReasonCode),
		CreatedAt:         protoTimestamp(item.CreatedAt),
		CompletedAt:       protoTimestampPtr(item.CompletedAt),
	}
}

func toProtoLedgerTransaction(item ledger.Transaction) *ledgerv1.LedgerTransaction {
	entries := make([]*ledgerv1.LedgerEntry, 0, len(item.Entries))
	for _, entry := range item.Entries {
		entries = append(entries, &ledgerv1.LedgerEntry{
			Id:          entry.ID,
			AccountId:   entry.AccountID,
			AccountCode: entry.AccountCode,
			EntryNo:     int32(entry.EntryNo),
			Debit:       entry.Debit,
			Credit:      entry.Credit,
		})
	}
	return &ledgerv1.LedgerTransaction{
		Id:            item.ID,
		Reference:     item.Reference,
		Description:   item.Description,
		Currency:      protoCurrency(item.Currency, item.Scale),
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		PolicyVersion: item.PolicyVersion,
		OccurredAt:    protoTimestamp(item.OccurredAt),
		CreatedAt:     protoTimestamp(item.CreatedAt),
		Entries:       entries,
	}
}

func toProtoAccount(item ledger.Account) *ledgerv1.Account {
	accountType := ledgerv1.AccountType_ACCOUNT_TYPE_UNSPECIFIED
	switch item.AccountType {
	case "asset":
		accountType = ledgerv1.AccountType_ACCOUNT_TYPE_ASSET
	case "liability":
		accountType = ledgerv1.AccountType_ACCOUNT_TYPE_LIABILITY
	case "equity":
		accountType = ledgerv1.AccountType_ACCOUNT_TYPE_EQUITY
	case "revenue":
		accountType = ledgerv1.AccountType_ACCOUNT_TYPE_REVENUE
	case "expense":
		accountType = ledgerv1.AccountType_ACCOUNT_TYPE_EXPENSE
	}
	normalBalance := ledgerv1.NormalBalance_NORMAL_BALANCE_UNSPECIFIED
	switch item.NormalBalance {
	case "debit":
		normalBalance = ledgerv1.NormalBalance_NORMAL_BALANCE_DEBIT
	case "credit":
		normalBalance = ledgerv1.NormalBalance_NORMAL_BALANCE_CREDIT
	}
	return &ledgerv1.Account{
		Id:            item.ID,
		Code:          item.Code,
		Name:          item.Name,
		AccountType:   accountType,
		NormalBalance: normalBalance,
		IsSystem:      item.IsSystem,
		CreatedAt:     protoTimestamp(item.CreatedAt),
	}
}

func signingKeyStatusToProto(value string) policyv1.SigningKeyStatus {
	switch value {
	case "ACTIVE":
		return policyv1.SigningKeyStatus_SIGNING_KEY_STATUS_ACTIVE
	case "RETIRED":
		return policyv1.SigningKeyStatus_SIGNING_KEY_STATUS_RETIRED
	default:
		return policyv1.SigningKeyStatus_SIGNING_KEY_STATUS_UNSPECIFIED
	}
}

func policyStatusToProto(value string) policyv1.PolicyStatus {
	switch value {
	case "DRAFT":
		return policyv1.PolicyStatus_POLICY_STATUS_DRAFT
	case "ACTIVE":
		return policyv1.PolicyStatus_POLICY_STATUS_ACTIVE
	case "RETIRED":
		return policyv1.PolicyStatus_POLICY_STATUS_RETIRED
	default:
		return policyv1.PolicyStatus_POLICY_STATUS_UNSPECIFIED
	}
}

func policyVersionStatusToProto(value string) policyv1.PolicyVersionStatus {
	switch value {
	case "DRAFT":
		return policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_DRAFT
	case "ACTIVE":
		return policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_ACTIVE
	case "SUPERSEDED":
		return policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_SUPERSEDED
	case "RETIRED":
		return policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_RETIRED
	default:
		return policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_UNSPECIFIED
	}
}

func toProtoSigningKey(item policy.SigningKey) *policyv1.SigningKey {
	return &policyv1.SigningKey{
		Id:        item.ID,
		Algorithm: item.Algorithm,
		PublicKey: item.PublicKey,
		Status:    signingKeyStatusToProto(item.Status),
		CreatedAt: protoTimestamp(item.CreatedAt),
		RetiredAt: protoTimestampPtr(item.RetiredAt),
	}
}

func toProtoPolicy(item policy.Policy) *policyv1.Policy {
	return &policyv1.Policy{
		Id:          item.ID,
		PolicyKey:   item.PolicyKey,
		Name:        item.Name,
		Description: item.Description,
		Status:      policyStatusToProto(item.Status),
		CreatedAt:   protoTimestamp(item.CreatedAt),
		UpdatedAt:   protoTimestamp(item.UpdatedAt),
	}
}

func toProtoPolicyVersion(item policy.PolicyVersion) *policyv1.PolicyVersion {
	result := &policyv1.PolicyVersion{
		Id:                 item.ID,
		PolicyId:           item.PolicyID,
		Version:            item.Version,
		Expression:         item.Expression,
		InputSchemaVersion: item.InputSchemaVersion,
		Checksum:           item.Checksum,
		Status:             policyVersionStatusToProto(item.Status),
		CreatedBy:          item.CreatedBy,
		CreatedAt:          protoTimestamp(item.CreatedAt),
		ActivatedAt:        protoTimestampPtr(item.ActivatedAt),
	}
	if item.Snapshot != nil {
		result.Snapshot = &policyv1.SignedPolicySnapshot{
			Payload:            item.Snapshot.Payload,
			PayloadChecksum:    item.Snapshot.PayloadChecksum,
			SignatureAlgorithm: item.Snapshot.SignatureAlgorithm,
			SigningKeyId:       item.Snapshot.SigningKeyID,
			Signature:          item.Snapshot.Signature,
			SignedAt:           protoTimestamp(item.Snapshot.SignedAt),
		}
	}
	return result
}

func toProtoVirtualClock(item runtimepkg.VirtualClock) *runtimev1.VirtualClock {
	return &runtimev1.VirtualClock{
		NowAt:     protoTimestamp(item.NowAt),
		Tick:      item.Tick,
		UpdatedAt: protoTimestamp(item.UpdatedAt),
	}
}

func toProtoBranch(item runtimepkg.Branch) *runtimev1.Branch {
	return &runtimev1.Branch{
		Id:        item.ID,
		Code:      item.Code,
		Name:      item.Name,
		Active:    item.Active,
		CreatedAt: protoTimestamp(item.CreatedAt),
		UpdatedAt: protoTimestamp(item.UpdatedAt),
	}
}

func toProtoEvalTrace(item policy.EvalTrace) *policyv1.EvalTrace {
	return &policyv1.EvalTrace{
		Id:            item.ID,
		PolicyKey:     item.PolicyKey,
		PolicyVersion: item.PolicyVersion,
		ReasonCode:    reasonCodeToProto(item.ReasonCode),
		InputDigest:   item.InputDigest,
		InputSummary:  jsonText(item.InputSummary),
		Result:        jsonText(item.Result),
		DurationUs:    item.DurationUs,
		SnapshotId:    item.SnapshotID,
		CreatedAt:     protoTimestamp(item.CreatedAt),
	}
}

func campaignStatusToProto(value string) poolv1.CampaignStatus {
	switch value {
	case pool.CampaignStatusDraft:
		return poolv1.CampaignStatus_CAMPAIGN_STATUS_DRAFT
	case pool.CampaignStatusActive:
		return poolv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE
	case pool.CampaignStatusArchived:
		return poolv1.CampaignStatus_CAMPAIGN_STATUS_ARCHIVED
	default:
		return poolv1.CampaignStatus_CAMPAIGN_STATUS_UNSPECIFIED
	}
}

func campaignStatusFromProto(value poolv1.CampaignStatus) string {
	switch value {
	case poolv1.CampaignStatus_CAMPAIGN_STATUS_DRAFT:
		return pool.CampaignStatusDraft
	case poolv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE:
		return pool.CampaignStatusActive
	case poolv1.CampaignStatus_CAMPAIGN_STATUS_ARCHIVED:
		return pool.CampaignStatusArchived
	default:
		return ""
	}
}

func toProtoCampaign(item pool.Campaign) *poolv1.Campaign {
	return &poolv1.Campaign{
		Id:                    item.ID,
		Code:                  item.Code,
		Name:                  item.Name,
		Description:           item.Description,
		ProductType:           item.ProductType,
		Status:                campaignStatusToProto(item.Status),
		Currency:              protoCurrency(item.Currency, item.Scale),
		TermMonths:            item.TermMonths,
		InstallmentAmount:     protoMoney(item.Currency, item.Scale, item.InstallmentAmount),
		TargetAmount:          protoMoney(item.Currency, item.Scale, item.TargetAmount),
		TargetPeriod:          item.TargetPeriod,
		DeliveryStrategy:      deliveryStrategyToProto(item.DeliveryStrategy),
		SplitCount:            item.SplitCount,
		EarlyExitAllowed:      item.EarlyExitAllowed,
		TransferAllowed:       item.TransferAllowed,
		RevisionAllowed:       item.RevisionAllowed,
		ReserveTarget:         protoMoney(item.Currency, item.Scale, item.ReserveTarget),
		BridgeCap:             protoMoney(item.Currency, item.Scale, item.BridgeCap),
		BridgeFeeBps:          item.BridgeFeeBps,
		ParticipationFeeFixed: protoMoney(item.Currency, item.Scale, item.ParticipationFeeFixed),
		ParticipationFeeBps:   item.ParticipationFeeBps,
		ParticipationFeeTotal: protoMoney(item.Currency, item.Scale, item.ParticipationFeeTotal),
		PolicyVersion:         item.PolicyVersion,
		CreatedAt:             protoTimestamp(item.CreatedAt),
		UpdatedAt:             protoTimestamp(item.UpdatedAt),
	}
}

func toProtoParticipationFeeSummary(item pool.ParticipationFeeSummary) *poolv1.ParticipationFeeSummary {
	return &poolv1.ParticipationFeeSummary{
		Currency:              item.Currency,
		Scale:                 item.Scale,
		ExpectedFee:           protoMoney(item.Currency, item.Scale, item.ExpectedFee),
		CollectedFee:          protoMoney(item.Currency, item.Scale, item.CollectedFee),
		OutstandingFee:        protoMoney(item.Currency, item.Scale, item.OutstandingFee),
		CollectedInstallments: protoMoney(item.Currency, item.Scale, item.CollectedInstallments),
		TotalCollected:        protoMoney(item.Currency, item.Scale, item.TotalCollected),
		QuotaCount:            item.QuotaCount,
	}
}
