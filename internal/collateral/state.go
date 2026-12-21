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
	},
	StateEnforcement: {
		StateLiquidated: true,
	},
}

// CanTransitionCollateralState reports whether a collateral state change is allowed.
func CanTransitionCollateralState(from, to string) bool {
	return stateTransitions[from][to]
}
