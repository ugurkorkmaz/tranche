package liquidity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeConfigureReserve is the idempotency scope for ConfigureReserve.
	ScopeConfigureReserve = "liquidity.configure_reserve"
	// ScopeCreateBridgeFacility is the idempotency scope for CreateBridgeFacility.
	ScopeCreateBridgeFacility = "liquidity.create_bridge_facility"
	// ScopeOpenBridgeTranche is the idempotency scope for OpenBridgeTranche.
	ScopeOpenBridgeTranche = "liquidity.open_bridge_tranche"
	// ScopeDrawBridgeTranche is the idempotency scope for DrawBridgeTranche.
	ScopeDrawBridgeTranche = "liquidity.draw_bridge_tranche"
	// ScopeRepayBridgeTranche is the idempotency scope for RepayBridgeTranche.
	ScopeRepayBridgeTranche = "liquidity.repay_bridge_tranche"
	// ScopeRecordSlip is the idempotency scope for RecordSlip.
	ScopeRecordSlip = "liquidity.record_slip"
	// ScopeClosePeriod is the idempotency scope for ClosePeriod.
	ScopeClosePeriod = "liquidity.close_period"

	// ReasonCodeFundedByReserve is the reason code for reserve funding.
	ReasonCodeFundedByReserve = "FUNDED_BY_RESERVE"
	// ReasonCodeFundedByHybridBridge is the reason code for bridge funding and draws.
	ReasonCodeFundedByHybridBridge = "FUNDED_BY_HYBRID_BRIDGE"
	// ReasonCodeBridgeRepayment is the reason code for bridge repayments.
	ReasonCodeBridgeRepayment = "BRIDGE_REPAYMENT"
	// ReasonCodeSlippedRescheduled is the default reason code for slip events.
	ReasonCodeSlippedRescheduled = "SLIPPED_RESCHEDULED"
	// ReasonCodeOnHold is the reason code for held allocations.
	ReasonCodeOnHold = "ON_HOLD"

	statusOK      = 200
	statusCreated = 201
)

var (
	// ErrInvalidInput means a liquidity command field is missing or malformed.
	ErrInvalidInput = errors.New("liquidity: invalid input")
	// ErrReserveNotFound means the pool has no configured reserve.
	ErrReserveNotFound = errors.New("liquidity: reserve not found")
	// ErrBridgeFacilityExists means the bridge facility code is already in use.
	ErrBridgeFacilityExists = errors.New("liquidity: bridge facility already exists")
	// ErrBridgeFacilityNotFound means the requested bridge facility does not exist.
	ErrBridgeFacilityNotFound = errors.New("liquidity: bridge facility not found")
	// ErrBridgeFacilityNotActive means the bridge facility cannot back new tranches.
	ErrBridgeFacilityNotActive = errors.New("liquidity: bridge facility is not active")
	// ErrBridgeCapExceeded means the facility cap would be exceeded.
	ErrBridgeCapExceeded = errors.New("liquidity: bridge facility cap exceeded")
	// ErrBridgeTrancheNotFound means the requested bridge tranche does not exist.
	ErrBridgeTrancheNotFound = errors.New("liquidity: bridge tranche not found")
	// ErrBridgeTrancheNotAvailable means the tranche cannot be drawn.
	ErrBridgeTrancheNotAvailable = errors.New("liquidity: bridge tranche is not available")
	// ErrBridgeTrancheNotDrawn means the tranche has no outstanding principal.
	ErrBridgeTrancheNotDrawn = errors.New("liquidity: bridge tranche has no outstanding balance")
	// ErrBridgeOverpayment means a repayment exceeds the outstanding amount.
	ErrBridgeOverpayment = errors.New("liquidity: repayment exceeds outstanding amount")
	// ErrInvalidSlip means a slip event cannot be recorded.
	ErrInvalidSlip = errors.New("liquidity: invalid slip event")
	// ErrInvalidTransition means a liquidity state change is not allowed.
	ErrInvalidTransition = errors.New("liquidity: invalid state transition")
	// ErrConservationDrift means period cash sources and uses do not balance.
	ErrConservationDrift = errors.New("liquidity: conservation drift")
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	dateLayout  = "2006-01-02"
)

// Reserve is one pool liquidity reserve header.
type Reserve struct {
	Replayed        bool      `json:"-"`
	ID              string    `json:"id"`
	PoolID          string    `json:"pool_id"`
	Currency        string    `json:"currency"`
	Scale           int32     `json:"scale"`
	TargetAmount    int64     `json:"target_amount"`
	AvailableAmount int64     `json:"available_amount"`
	PolicyVersion   string    `json:"policy_version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// BridgeFacility is one external bridge credit facility.
type BridgeFacility struct {
	Replayed      bool      `json:"-"`
	ID            string    `json:"id"`
	Code          string    `json:"code"`
	ProviderName  string    `json:"provider_name"`
	Currency      string    `json:"currency"`
	Scale         int32     `json:"scale"`
	CapAmount     int64     `json:"cap_amount"`
	FeeBps        int32     `json:"fee_bps"`
	Status        string    `json:"status"`
	PolicyVersion string    `json:"policy_version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// BridgeTranche is one slice opened under a bridge facility for a pool.
type BridgeTranche struct {
	Replayed          bool       `json:"-"`
	ID                string     `json:"id"`
	FacilityID        string     `json:"facility_id"`
	PoolID            string     `json:"pool_id"`
	PrincipalAmount   int64      `json:"principal_amount"`
	OutstandingAmount int64      `json:"outstanding_amount"`
	FeeAmount         int64      `json:"fee_amount"`
	FeePaid           int64      `json:"fee_paid"`
	Currency          string     `json:"currency"`
	Scale             int32      `json:"scale"`
	State             string     `json:"state"`
	DueOn             string     `json:"due_on,omitempty"`
	PolicyVersion     string     `json:"policy_version"`
	ReasonCode        string     `json:"reason_code"`
	OpenedAt          *time.Time `json:"opened_at,omitempty"`
	RepaidAt          *time.Time `json:"repaid_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// SlipEvent is one immutable delivery slippage record.
type SlipEvent struct {
	Replayed      bool      `json:"-"`
	ID            string    `json:"id"`
	AllocationID  string    `json:"allocation_id"`
	PoolID        string    `json:"pool_id"`
	QuotaID       string    `json:"quota_id"`
	FromPeriod    int32     `json:"from_period"`
	ToPeriod      int32     `json:"to_period"`
	SlippedAmount int64     `json:"slipped_amount"`
	Currency      string    `json:"currency"`
	Scale         int32     `json:"scale"`
	ReasonCode    string    `json:"reason_code"`
	PolicyVersion string    `json:"policy_version"`
	CreatedAt     time.Time `json:"created_at"`
}

// LiquidityPosition combines a pool reserve and its bridge tranches.
type LiquidityPosition struct {
	Reserve        *Reserve        `json:"reserve,omitempty"`
	BridgeTranches []BridgeTranche `json:"bridge_tranches"`
}

// ConfigureReserveInput sets the reserve target for a pool.
type ConfigureReserveInput struct {
	IdempotencyKey string
	PoolID         string
	Currency       string
	Scale          int32
	TargetAmount   int64
	PolicyVersion  string
}

// CreateBridgeFacilityInput creates a bridge credit facility.
type CreateBridgeFacilityInput struct {
	IdempotencyKey string
	Code           string
	ProviderName   string
	Currency       string
	Scale          int32
	CapAmount      int64
	FeeBps         int32
	PolicyVersion  string
}

// OpenBridgeTrancheInput opens a tranche under a facility for a pool.
type OpenBridgeTrancheInput struct {
	IdempotencyKey  string
	FacilityID      string
	PoolID          string
	Currency        string
	Scale           int32
	PrincipalAmount int64
	DueOn           string
	PolicyVersion   string
}

// DrawBridgeTrancheInput draws the full principal of an available tranche.
type DrawBridgeTrancheInput struct {
	IdempotencyKey string
	TrancheID      string
}

// RepayBridgeTrancheInput repays part or all of a drawn tranche.
type RepayBridgeTrancheInput struct {
	IdempotencyKey string
	TrancheID      string
	Currency       string
	Scale          int32
	Amount         int64
	PolicyVersion  string
}

// RecordSlipInput records one immutable slippage event.
type RecordSlipInput struct {
	IdempotencyKey string
	AllocationID   string
	PoolID         string
	QuotaID        string
	FromPeriod     int32
	ToPeriod       int32
	Currency       string
	Scale          int32
	SlippedAmount  int64
	PolicyVersion  string
	ReasonCode     string
}

func validateIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	return key, nil
}

func validateUUID(field, value string) error {
	if !uuidPattern.MatchString(value) {
		return fmt.Errorf("%w: %s must be a UUID", ErrInvalidInput, field)
	}
	return nil
}

func validateMoney(field, currency string, scale int32, amount int64, allowZero bool) error {
	if err := (ledger.Money{Currency: currency, Amount: amount, Scale: scale}).Validate(); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalidInput, field, err)
	}
	if !allowZero && amount == 0 {
		return fmt.Errorf("%w: %s must be positive", ErrInvalidInput, field)
	}
	return nil
}

func parseOptionalDate(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if _, err := time.Parse(dateLayout, value); err != nil {
		return "", fmt.Errorf("%w: %s must use YYYY-MM-DD", ErrInvalidInput, field)
	}
	return value, nil
}

func liquidityScopes(tx *database.Tx) (*database.ModuleTx, *database.ModuleTx, error) {
	if tx == nil {
		return nil, nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, nil, err
	}
	liquidityTx, err := tx.Scoped(database.Liquidity)
	if err != nil {
		return nil, nil, err
	}
	return ledgerTx, liquidityTx, nil
}

func claimCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, hashInput any) (ledger.IdempotencyClaim, error) {
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("liquidity: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("liquidity: claim %s: %w", scope, err)
	}
	return claim, nil
}

func completeCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("liquidity: encode idempotent response: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, status, body); err != nil {
		return fmt.Errorf("liquidity: complete %s: %w", scope, err)
	}
	return nil
}

func replayResult[T any](claim ledger.IdempotencyClaim) (T, error) {
	var result T
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("liquidity: decode idempotent response: %w", err)
	}
	return result, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
