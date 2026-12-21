package liquidity

const (
	// BridgeFacilityStatusActive means the facility can back new tranches.
	BridgeFacilityStatusActive = "ACTIVE"
	// BridgeFacilityStatusSuspended means the facility cannot back new tranches.
	BridgeFacilityStatusSuspended = "SUSPENDED"
	// BridgeFacilityStatusClosed means the facility is closed.
	BridgeFacilityStatusClosed = "CLOSED"

	// BridgeTrancheStateAvailable means the tranche is reserved but not drawn.
	BridgeTrancheStateAvailable = "AVAILABLE"
	// BridgeTrancheStateDrawn means the tranche principal is outstanding.
	BridgeTrancheStateDrawn = "DRAWN"
	// BridgeTrancheStatePartiallyRepaid means part of the principal was repaid.
	BridgeTrancheStatePartiallyRepaid = "PARTIALLY_REPAID"
	// BridgeTrancheStateRepaid means the tranche is fully repaid.
	BridgeTrancheStateRepaid = "REPAID"
	// BridgeTrancheStateCappedRejected means the tranche was rejected by a cap.
	BridgeTrancheStateCappedRejected = "CAPPED_REJECTED"
	// BridgeTrancheStateOverdueEscalated means repayment is overdue.
	BridgeTrancheStateOverdueEscalated = "OVERDUE_ESCALATED"
)

var bridgeTrancheStateTransitions = map[string]map[string]bool{
	BridgeTrancheStateAvailable: {
		BridgeTrancheStateDrawn:          true,
		BridgeTrancheStateCappedRejected: true,
	},
	BridgeTrancheStateDrawn: {
		BridgeTrancheStatePartiallyRepaid:  true,
		BridgeTrancheStateRepaid:           true,
		BridgeTrancheStateOverdueEscalated: true,
	},
	BridgeTrancheStatePartiallyRepaid: {
		BridgeTrancheStatePartiallyRepaid:  true,
		BridgeTrancheStateRepaid:           true,
		BridgeTrancheStateOverdueEscalated: true,
	},
	BridgeTrancheStateOverdueEscalated: {
		BridgeTrancheStatePartiallyRepaid: true,
		BridgeTrancheStateRepaid:          true,
	},
}

// CanTransitionBridgeTrancheState reports whether a tranche state change is allowed.
func CanTransitionBridgeTrancheState(from, to string) bool {
	return bridgeTrancheStateTransitions[from][to]
}
