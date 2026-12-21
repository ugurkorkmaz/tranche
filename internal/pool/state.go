package pool

const (
	// PoolStatusDraft means the pool is still being prepared.
	PoolStatusDraft = "DRAFT"
	// PoolStatusActive means the pool accepts quotas.
	PoolStatusActive = "ACTIVE"
	// PoolStatusClosed means the pool accepts no new quotas.
	PoolStatusClosed = "CLOSED"

	// DeliveryStrategyLottery selects winners with a seeded draw.
	DeliveryStrategyLottery = "LOTTERY"
	// DeliveryStrategySequential delivers in quota order.
	DeliveryStrategySequential = "SEQUENTIAL"
	// DeliveryStrategyAccelerated advances delivery when policy conditions pass.
	DeliveryStrategyAccelerated = "ACCELERATED"
	// DeliveryStrategySplit splits delivery into period slices.
	DeliveryStrategySplit = "SPLIT"
	// DeliveryStrategyRevised applies indexed/revision schedules.
	DeliveryStrategyRevised = "REVISED"

	// QuotaStatePending means the quota is not active yet.
	QuotaStatePending = "PENDING"
	// QuotaStateActive means the quota is open and can receive contributions.
	QuotaStateActive = "ACTIVE"
	// QuotaStateDelinquent means the quota has a payment delinquency.
	QuotaStateDelinquent = "DELINQUENT"
	// QuotaStateEligible means the quota can be scheduled for delivery.
	QuotaStateEligible = "ELIGIBLE"
	// QuotaStateScheduled means a delivery plan is waiting for settlement.
	QuotaStateScheduled = "SCHEDULED"
	// QuotaStateDelivered means the delivery completed.
	QuotaStateDelivered = "DELIVERED"
	// QuotaStateRescheduled means delivery moved to another period.
	QuotaStateRescheduled = "RESCHEDULED"
	// QuotaStateEarlyExitSettled means an early exit settled.
	QuotaStateEarlyExitSettled = "EARLY_EXIT_SETTLED"
	// QuotaStateTransferred means the quota changed participant.
	QuotaStateTransferred = "TRANSFERRED"
	// QuotaStateCollateralDefault means collateral default handling is active.
	QuotaStateCollateralDefault = "COLLATERAL_DEFAULT"

	// TransferStateRequested means the transfer is recorded but not checked yet.
	TransferStateRequested = "REQUESTED"
	// TransferStateCollateralVerified means the collateral gate passed.
	TransferStateCollateralVerified = "COLLATERAL_VERIFIED"
	// TransferStateApproved means policy and collateral checks passed.
	TransferStateApproved = "APPROVED"
	// TransferStateCompleted means the quota moved to the new participant.
	TransferStateCompleted = "COMPLETED"
	// TransferStateCancelled means the transfer was cancelled before completion.
	TransferStateCancelled = "CANCELLED"
)

var poolStatusTransitions = map[string]map[string]bool{
	PoolStatusDraft: {
		PoolStatusActive: true,
	},
	PoolStatusActive: {
		PoolStatusClosed: true,
	},
}

var quotaStateTransitions = map[string]map[string]bool{
	QuotaStatePending: {
		QuotaStateActive: true,
	},
	QuotaStateActive: {
		QuotaStateDelinquent:       true,
		QuotaStateEligible:         true,
		QuotaStateEarlyExitSettled: true,
		QuotaStateTransferred:      true,
	},
	QuotaStateDelinquent: {
		QuotaStateActive:            true,
		QuotaStateEligible:          true,
		QuotaStateCollateralDefault: true,
	},
	QuotaStateEligible: {
		QuotaStateScheduled: true,
	},
	QuotaStateScheduled: {
		QuotaStateDelivered:   true,
		QuotaStateRescheduled: true,
	},
	QuotaStateRescheduled: {
		QuotaStateScheduled: true,
		QuotaStateEligible:  true,
	},
	QuotaStateDelivered: {
		QuotaStateEarlyExitSettled:  true,
		QuotaStateTransferred:       true,
		QuotaStateCollateralDefault: true,
	},
}

var allQuotaStates = map[string]bool{
	QuotaStatePending:           true,
	QuotaStateActive:            true,
	QuotaStateDelinquent:        true,
	QuotaStateEligible:          true,
	QuotaStateScheduled:         true,
	QuotaStateDelivered:         true,
	QuotaStateRescheduled:       true,
	QuotaStateEarlyExitSettled:  true,
	QuotaStateTransferred:       true,
	QuotaStateCollateralDefault: true,
}

var transferStateTransitions = map[string]map[string]bool{
	TransferStateRequested: {
		TransferStateCollateralVerified: true,
		TransferStateCancelled:          true,
	},
	TransferStateCollateralVerified: {
		TransferStateApproved:  true,
		TransferStateCancelled: true,
	},
	TransferStateApproved: {
		TransferStateCompleted: true,
		TransferStateCancelled: true,
	},
}

// CanTransitionPoolStatus reports whether a pool status change is allowed.
func CanTransitionPoolStatus(from, to string) bool {
	return poolStatusTransitions[from][to]
}

// CanTransitionQuotaState reports whether a quota state change is allowed.
func CanTransitionQuotaState(from, to string) bool {
	return quotaStateTransitions[from][to]
}

// CanTransitionTransferState reports whether a transfer state change is allowed.
func CanTransitionTransferState(from, to string) bool {
	return transferStateTransitions[from][to]
}

func isValidQuotaState(state string) bool {
	return allQuotaStates[state]
}
