package pool

import (
	"errors"
	"time"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

const (
	// ScopeRunDraw is the idempotency scope for RunDraw.
	ScopeRunDraw = "pool.run_draw"
	// ScopeCreateAllocation is the idempotency scope for CreateAllocation.
	ScopeCreateAllocation = "pool.create_allocation"
	// ScopeTransitionQuota is the idempotency scope for TransitionQuotaState.
	ScopeTransitionQuota = "pool.transition_quota"
	// ScopePlanAccelerated is the idempotency scope for PlanAccelerated.
	ScopePlanAccelerated = "pool.plan_accelerated"

	// ReasonCodeSequentialDelivery is stored on sequential delivery plans.
	ReasonCodeSequentialDelivery = "SEQUENTIAL_DELIVERY"
	// ReasonCodeSplitDelivery is stored on split delivery plans.
	ReasonCodeSplitDelivery = "SPLIT_DELIVERY"
	// ReasonCodeAcceleratedDelivery is stored on approved accelerated plans.
	ReasonCodeAcceleratedDelivery = "ACCELERATED_DELIVERY"
	// ReasonCodeLotteryDraw is stored on lottery draws and plans.
	ReasonCodeLotteryDraw = "LOTTERY_DRAW"
	// ReasonCodePolicyApproved is stored for approved policy decisions.
	ReasonCodePolicyApproved = "POLICY_APPROVED"
	// ReasonCodePolicyRejected is stored for rejected policy decisions.
	ReasonCodePolicyRejected = "POLICY_REJECTED"

	// LotteryAlgorithmSHA256FisherYates is the deterministic seeded draw algorithm.
	LotteryAlgorithmSHA256FisherYates = "sha256-fisher-yates-v1"
)

var (
	// ErrInvalidDraw means a lottery draw input or state is not valid.
	ErrInvalidDraw = errors.New("pool: invalid lottery draw")
	// ErrNoEligibleQuotas means the pool has no active or eligible quotas for a draw.
	ErrNoEligibleQuotas = errors.New("pool: no eligible quotas for draw")
	// ErrDrawExists means a draw for the pool, period, and draw number exists.
	ErrDrawExists = errors.New("pool: draw already exists")
	// ErrDrawNotFound means the requested lottery draw does not exist.
	ErrDrawNotFound = errors.New("pool: draw not found")
	// ErrInvalidPlan means an allocation plan failed validation.
	ErrInvalidPlan = errors.New("pool: invalid allocation plan")
	// ErrAllocationExists means the quota already has an allocation for the period.
	ErrAllocationExists = errors.New("pool: allocation already exists for quota period")
	// ErrAllocationNotFound means the requested allocation does not exist.
	ErrAllocationNotFound = errors.New("pool: allocation not found")
	// ErrInvalidDrawEntry means a draw entry does not belong to the plan quota or pool.
	ErrInvalidDrawEntry = errors.New("pool: invalid draw entry")
)

// AllocationCondition records one delivery condition from an AllocationPlan.
type AllocationCondition struct {
	Code      string `json:"code"`
	Satisfied bool   `json:"satisfied"`
	Detail    string `json:"detail,omitempty"`
}

// FundingMix is the funding split of one allocation amount.
type FundingMix struct {
	Cash    int64 `json:"cash"`
	Reserve int64 `json:"reserve"`
	Bridge  int64 `json:"bridge"`
	Slipped int64 `json:"slipped"`
	Hold    int64 `json:"hold"`
}

// AllocationPlan is the single plan output shape for all delivery strategies.
type AllocationPlan struct {
	QuotaID       string                `json:"quota_id"`
	Period        int32                 `json:"period"`
	Currency      string                `json:"currency"`
	Scale         int32                 `json:"scale"`
	Amount        int64                 `json:"amount"`
	FundingMix    FundingMix            `json:"funding_mix"`
	Conditions    []AllocationCondition `json:"conditions"`
	PolicyVersion string                `json:"policy_version"`
	ReasonCode    string                `json:"reason_code"`
}

// Allocation is one persisted allocation plan row.
type Allocation struct {
	Replayed          bool           `json:"-"`
	EvaluationTraceID string         `json:"evaluation_trace_id,omitempty"`
	ID                string         `json:"id"`
	QuotaID           string         `json:"quota_id"`
	PoolID            string         `json:"pool_id"`
	Plan              AllocationPlan `json:"plan"`
	State             string         `json:"state"`
	DrawEntryID       string         `json:"draw_entry_id,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

// CreateAllocationInput persists one AllocationPlan.
type CreateAllocationInput struct {
	IdempotencyKey string
	Plan           AllocationPlan
	DrawEntryID    string
	Actor          policy.Actor
}

// QuotaTransitionInput changes one quota state using the RFC state machine.
type QuotaTransitionInput struct {
	IdempotencyKey string
	QuotaID        string
	TargetState    string
}

// DrawEntry is one ordered lottery candidate.
type DrawEntry struct {
	ID           string `json:"id"`
	DrawID       string `json:"draw_id"`
	QuotaID      string `json:"quota_id"`
	Position     int32  `json:"position"`
	Selected     bool   `json:"selected"`
	SelectedRank int32  `json:"selected_rank,omitempty"`
}

// Draw is one immutable seeded lottery draw.
type Draw struct {
	Replayed      bool        `json:"-"`
	ID            string      `json:"id"`
	PoolID        string      `json:"pool_id"`
	Period        int32       `json:"period"`
	DrawNo        int32       `json:"draw_no"`
	Seed          []byte      `json:"seed"`
	Algorithm     string      `json:"algorithm"`
	PolicyVersion string      `json:"policy_version"`
	ReasonCode    string      `json:"reason_code"`
	DrawnAt       time.Time   `json:"drawn_at"`
	CreatedAt     time.Time   `json:"created_at"`
	Entries       []DrawEntry `json:"entries"`
}

// DrawInput runs one seeded lottery draw for a pool period.
type DrawInput struct {
	IdempotencyKey string
	PoolID         string
	Period         int32
	DrawNo         int32
	Seed           []byte
	Algorithm      string
	PolicyVersion  string
}

// AcceleratedPlanInput evaluates a policy rule and creates an allocation when approved.
type AcceleratedPlanInput struct {
	IdempotencyKey string
	QuotaID        string
	Period         int32
	Actor          policy.Actor
	// Deprecated and ignored: caller-selected policy, cash, liquidity, and
	// clock fields are never authoritative.
	PolicyKey          string
	PolicyVersion      int32
	InputSchemaVersion string
	AvailablePoolCash  int64
	Liquidity          *policyv1.EvalLiquidityContext
	Clock              *policyv1.EvalClockContext
}

// AcceleratedPlanResult is the response for an accelerated delivery evaluation.
type AcceleratedPlanResult struct {
	Replayed          bool        `json:"-"`
	Approved          bool        `json:"approved"`
	ReasonCode        string      `json:"reason_code"`
	PolicyVersion     string      `json:"policy_version"`
	EvaluationTraceID string      `json:"evaluation_trace_id"`
	Allocation        *Allocation `json:"allocation,omitempty"`
}
