package pool_test

import (
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestWaterfallStateTransitions(t *testing.T) {
	quotaCases := []struct {
		from string
		to   string
		want bool
	}{
		{pool.QuotaStateActive, pool.QuotaStateRescheduled, true},
		{pool.QuotaStateEligible, pool.QuotaStateRescheduled, true},
		{pool.QuotaStateScheduled, pool.QuotaStateRescheduled, true},
		{pool.QuotaStateRescheduled, pool.QuotaStateEligible, true},
		{pool.QuotaStateRescheduled, pool.QuotaStateScheduled, true},
		{pool.QuotaStateDelivered, pool.QuotaStateRescheduled, false},
	}
	for _, tc := range quotaCases {
		if got := pool.CanTransitionQuotaState(tc.from, tc.to); got != tc.want {
			t.Errorf("quota transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}

	allocationCases := []struct {
		from string
		to   string
		want bool
	}{
		{pool.AllocationStateDraft, pool.AllocationStateFundedByReserve, true},
		{pool.AllocationStateDraft, pool.AllocationStateFundedByHybridBridge, true},
		{pool.AllocationStateDraft, pool.AllocationStateSlippedRescheduled, true},
		{pool.AllocationStateDraft, pool.AllocationStateOnHold, true},
		{pool.AllocationStateDraft, pool.AllocationStateSettled, false},
		{pool.AllocationStateOnHold, pool.AllocationStateFundedByReserve, true},
		{pool.AllocationStateSlippedRescheduled, pool.AllocationStateFundedByReserve, true},
		{pool.AllocationStateFundedByReserve, pool.AllocationStateSettlementPending, true},
		{pool.AllocationStateFundedByHybridBridge, pool.AllocationStateSettlementPending, true},
		{pool.AllocationStateSettlementPending, pool.AllocationStateSettled, true},
		{pool.AllocationStateSettled, pool.AllocationStateCompensated, true},
		{pool.AllocationStateFundedByReserve, pool.AllocationStateDraft, false},
		{pool.AllocationStateSettled, pool.AllocationStateOnHold, false},
	}
	for _, tc := range allocationCases {
		if got := pool.CanTransitionAllocationState(tc.from, tc.to); got != tc.want {
			t.Errorf("allocation transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}
