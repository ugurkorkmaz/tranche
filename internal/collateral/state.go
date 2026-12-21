package collateral

const (
	// StateNone means no collateral is attached yet.
	StateNone = "NONE"
	// StatePendingAppraisal means the collateral needs a positive valuation.
	StatePendingAppraisal = "PENDING_APPRAISAL"
	// StatePledged means the collateral is valued and available as security.
	StatePledged = "PLEDGED"
	// StateReleased means the collateral was released from the pledge.
	StateReleased = "RELEASED"
	// StateDefaultTriggered means collateral default handling is active.
	StateDefaultTriggered = "DEFAULT_TRIGGERED"
	// StateEnforcement means enforcement actions are active.
	StateEnforcement = "ENFORCEMENT"
	// StateLiquidated means the collateral was liquidated.
	StateLiquidated = "LIQUIDATED"

	// LienStatusActive means the lien is in force.
	LienStatusActive = "ACTIVE"
	// LienStatusReleased means the lien was released.
	LienStatusReleased = "RELEASED"
	// LienStatusEnforced means the lien was enforced.
	LienStatusEnforced = "ENFORCED"

	// DefaultStateOpen means the default is open without a notice yet.
	DefaultStateOpen = "OPEN"
	// DefaultStateNotice means a default notice was issued.
	DefaultStateNotice = "NOTICE"
	// DefaultStateRestructured means the default was restructured.
	DefaultStateRestructured = "RESTRUCTURED"
	// DefaultStateEnforcement means enforcement actions are active.
	DefaultStateEnforcement = "ENFORCEMENT"
	// DefaultStateLiquidated means collateral was liquidated.
	DefaultStateLiquidated = "LIQUIDATED"
	// DefaultStateResolved means the default is closed.
	DefaultStateResolved = "RESOLVED"

	// ActionStatusPlanned means the action is planned but not performed.
	ActionStatusPlanned = "PLANNED"
	// ActionStatusDone means the action was performed.
	ActionStatusDone = "DONE"
	// ActionStatusCancelled means the action was cancelled.
	ActionStatusCancelled = "CANCELLED"

	// ActionTypeNotice records a default notice.
	ActionTypeNotice = "NOTICE"
	// ActionTypeRestructure records a restructuring step.
	ActionTypeRestructure = "RESTRUCTURE"
	// ActionTypeRevaluation records a collateral revaluation step.
	ActionTypeRevaluation = "REVALUATION"
	// ActionTypeLienHardening records a lien hardening step.
	ActionTypeLienHardening = "LIEN_HARDENING"
	// ActionTypeEnforcement records an enforcement step.
	ActionTypeEnforcement = "ENFORCEMENT"
	// ActionTypeLiquidation records a liquidation step.
	ActionTypeLiquidation = "LIQUIDATION"
	// ActionTypeResolution records a default resolution step.
	ActionTypeResolution = "RESOLUTION"
)

var stateTransitions = map[string]map[string]bool{
	StateNone: {
		StatePendingAppraisal: true,
	},
	StatePendingAppraisal: {
		StatePledged: true,
	},
	StatePledged: {
		StateReleased:         true,
		StateDefaultTriggered: true,
	},
	StateDefaultTriggered: {
		StateEnforcement: true,
		StatePledged:     true,
	},
	StateEnforcement: {
		StateLiquidated: true,
		StatePledged:    true,
	},
}

var defaultStateTransitions = map[string]map[string]bool{
	DefaultStateOpen: {
		DefaultStateNotice:       true,
		DefaultStateRestructured: true,
		DefaultStateResolved:     true,
	},
	DefaultStateNotice: {
		DefaultStateRestructured: true,
		DefaultStateEnforcement:  true,
		DefaultStateResolved:     true,
	},
	DefaultStateRestructured: {
		DefaultStateEnforcement: true,
		DefaultStateResolved:    true,
	},
	DefaultStateEnforcement: {
		DefaultStateLiquidated: true,
		DefaultStateResolved:   true,
	},
	DefaultStateLiquidated: {
		DefaultStateResolved: true,
	},
}

// CanTransitionCollateralState reports whether a collateral state change is allowed.
func CanTransitionCollateralState(from, to string) bool {
	return stateTransitions[from][to]
}

// CanTransitionDefaultState reports whether a default state change is allowed.
func CanTransitionDefaultState(from, to string) bool {
	return defaultStateTransitions[from][to]
}
