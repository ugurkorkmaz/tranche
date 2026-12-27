package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	runtimedomain "github.com/ugurkorkmaz/tranche/internal/runtime"
)

type mappedError struct {
	grpcCode codes.Code
	code     string
	message  string
	reason   commonv1.ReasonCode
}

// ErrInvalidInput means an API request field is missing or malformed.
var ErrInvalidInput = errors.New("api: invalid input")

// ErrSimulationUnavailable means the isolated simulation database is not configured.
var ErrSimulationUnavailable = errors.New("api: simulation database is not configured")

var validationErrors = []error{
	ErrInvalidInput,
	pool.ErrInvalidInput,
	pool.ErrInvalidPlan,
	pool.ErrInvalidExit,
	pool.ErrInvalidTransfer,
	pool.ErrInvalidRevision,
	pool.ErrInvalidDraw,
	pool.ErrInvalidDrawEntry,
	pool.ErrInvalidQuotaSchedule,
	pool.ErrInvalidCampaign,
	pool.ErrInvalidFee,
	liquidity.ErrInvalidInput,
	liquidity.ErrInvalidSlip,
	collateral.ErrInvalidInput,
	collateral.ErrInvalidAction,
	runtimedomain.ErrInvalidInput,
	ledger.ErrUnbalancedTransaction,
	ledger.ErrInvalidInput,
	policy.ErrInvalidInput,
	policy.ErrInvalidExpression,
	policy.ErrInvalidSnapshot,
	policy.ErrInvalidSignature,
	policy.ErrUnsupportedAlgorithm,
	policy.ErrLimitExceeded,
	policy.ErrInvalidOperation,
}

var notFoundErrors = []error{
	ledger.ErrTransactionNotFound,
	ledger.ErrAccountNotFound,
	pool.ErrPoolNotFound,
	pool.ErrQuotaNotFound,
	pool.ErrScheduleNotFound,
	pool.ErrDrawNotFound,
	pool.ErrAllocationNotFound,
	pool.ErrExitNotFound,
	pool.ErrTransferNotFound,
	pool.ErrCampaignNotFound,
	liquidity.ErrReserveNotFound,
	liquidity.ErrBridgeFacilityNotFound,
	liquidity.ErrBridgeTrancheNotFound,
	collateral.ErrCollateralNotFound,
	collateral.ErrLienNotFound,
	collateral.ErrDefaultNotFound,
	runtimedomain.ErrBranchNotFound,
	runtimedomain.ErrStateNotFound,
	runtimedomain.ErrOutboxEventNotFound,
	runtimedomain.ErrSimRunNotFound,
	policy.ErrPolicyNotFound,
	policy.ErrPolicyVersionNotFound,
	policy.ErrSigningKeyNotFound,
	policy.ErrBindingNotFound,
	policy.ErrBindingPoolNotFound,
}

var alreadyExistsErrors = []error{
	pool.ErrPoolExists,
	pool.ErrQuotaExists,
	pool.ErrAllocationExists,
	pool.ErrDrawExists,
	pool.ErrCampaignExists,
	liquidity.ErrBridgeFacilityExists,
	collateral.ErrLienPriorityExists,
	collateral.ErrDefaultInProgress,
	runtimedomain.ErrBranchExists,
	runtimedomain.ErrOutboxDedupeConflict,
	policy.ErrPolicyExists,
	policy.ErrPolicyVersionExists,
	policy.ErrSigningKeyExists,
}

var failedPreconditionErrors = []error{
	pool.ErrInvalidTransition,
	pool.ErrInvalidPayment,
	pool.ErrPoolNotActive,
	pool.ErrExitInProgress,
	pool.ErrTransferInProgress,
	pool.ErrPolicyRejected,
	pool.ErrNoEligibleQuotas,
	pool.ErrCollateralNotVerified,
	liquidity.ErrInvalidTransition,
	liquidity.ErrBridgeFacilityNotActive,
	liquidity.ErrBridgeCapExceeded,
	liquidity.ErrBridgeTrancheNotAvailable,
	liquidity.ErrBridgeTrancheNotDrawn,
	liquidity.ErrBridgeOverpayment,
	liquidity.ErrConservationDrift,
	liquidity.ErrLedgerDrift,
	liquidity.ErrPeriodNotOpen,
	ledger.ErrPoolLedgerNotInitialized,
	ledger.ErrPoolLedgerAlreadyInitialized,
	ledger.ErrSystemAccountRequiresDomainContext,
	ledger.ErrPoolAttributedReversalUnsupported,
	ledger.ErrUnclassifiedSystemPosting,
	ledger.ErrBaselineMismatch,
	ledger.ErrBaselineUnresolvedAllocation,
	collateral.ErrInvalidTransition,
	collateral.ErrActiveLiens,
	collateral.ErrLienExceedsValue,
	collateral.ErrCollateralRequired,
	collateral.ErrCollateralBlocked,
	runtimedomain.ErrInvalidTransition,
	runtimedomain.ErrOutboxNotOwned,
	runtimedomain.ErrLeaseNotHeld,
	policy.ErrPolicyVersionNotEvaluable,
	policy.ErrPolicyVersionNotActivatable,
	policy.ErrSigningKeyNotActive,
	policy.ErrEvaluationFailed,
	policy.ErrPolicyVersionNotBindable,
	policy.ErrPolicyContextUnavailable,
}

func matchesAny(err error, targets []error) bool {
	for _, target := range targets {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func classifyError(err error) mappedError {
	switch {
	case errors.Is(err, context.Canceled):
		return mappedError{codes.Canceled, "CANCELED", "request canceled", commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, context.DeadlineExceeded):
		return mappedError{codes.DeadlineExceeded, "DEADLINE_EXCEEDED", "request deadline exceeded", commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, ErrUnauthenticated):
		return mappedError{codes.Unauthenticated, "UNAUTHENTICATED", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, ErrDemoDisabled):
		return mappedError{codes.PermissionDenied, "DEMO_MODE_DISABLED", "demo mode is disabled", commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, ErrSimulationUnavailable):
		return mappedError{codes.FailedPrecondition, "SIMULATION_UNAVAILABLE", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, ErrPermissionDenied):
		return mappedError{codes.PermissionDenied, "PERMISSION_DENIED", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, ledger.ErrIdempotencyConflict):
		return mappedError{
			codes.AlreadyExists,
			"IDEMPOTENCY_CONFLICT",
			"idempotency key reused with a different request",
			commonv1.ReasonCode_REASON_CODE_IDEMPOTENCY_CONFLICT,
		}
	case errors.Is(err, ledger.ErrIdempotencyIncomplete), errors.Is(err, ledger.ErrIdempotencyNotClaimed):
		return mappedError{codes.FailedPrecondition, "IDEMPOTENCY_INCOMPLETE", "idempotency record is incomplete", commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case errors.Is(err, pool.ErrPolicyRejected):
		return mappedError{
			codes.FailedPrecondition,
			"POLICY_REJECTED",
			err.Error(),
			commonv1.ReasonCode_REASON_CODE_POLICY_REJECTED,
		}
	case errors.Is(err, policy.ErrLimitExceeded):
		return mappedError{
			codes.ResourceExhausted,
			"POLICY_LIMIT_EXCEEDED",
			err.Error(),
			commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
		}
	case errors.Is(err, runtimedomain.ErrOutboxClaimActive):
		return mappedError{
			codes.FailedPrecondition,
			"OUTBOX_CLAIM_ACTIVE",
			err.Error(),
			commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
		}
	case matchesAny(err, validationErrors):
		return mappedError{
			codes.InvalidArgument,
			"INVALID_ARGUMENT",
			err.Error(),
			commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
		}
	case matchesAny(err, notFoundErrors):
		return mappedError{codes.NotFound, "NOT_FOUND", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case matchesAny(err, alreadyExistsErrors):
		return mappedError{codes.AlreadyExists, "ALREADY_EXISTS", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	case matchesAny(err, failedPreconditionErrors):
		return mappedError{codes.FailedPrecondition, "FAILED_PRECONDITION", err.Error(), commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	default:
		return mappedError{codes.Internal, "INTERNAL", "internal error", commonv1.ReasonCode_REASON_CODE_UNSPECIFIED}
	}
}

func statusError(m mappedError, requestID, idempotencyKey string, violations []*commonv1.FieldViolation) error {
	detail := &commonv1.Error{
		Code:            m.code,
		Message:         m.message,
		ReasonCode:      m.reason,
		FieldViolations: violations,
		RequestId:       requestID,
		IdempotencyKey:  idempotencyKey,
	}
	st := status.New(m.grpcCode, m.message)
	if with, err := st.WithDetails(detail); err == nil {
		st = with
	}
	return st.Err()
}

// MapError converts a domain error into a gRPC status carrying commonv1.Error
// details and a stable reason code.
func MapError(err error, requestID, idempotencyKey string) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok && st.Code() != codes.Unknown {
		return err
	}
	return statusError(classifyError(err), strings.TrimSpace(requestID), strings.TrimSpace(idempotencyKey), nil)
}

func missingIdempotencyKeyError(requestID string) error {
	return statusError(mappedError{
		grpcCode: codes.InvalidArgument,
		code:     "MISSING_IDEMPOTENCY_KEY",
		message:  "idempotency_key is required",
		reason:   commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
	}, requestID, "", nil)
}

func extractErrorDetail(st *status.Status) *commonv1.Error {
	if st == nil {
		return nil
	}
	for _, detail := range st.Details() {
		if apiErr, ok := detail.(*commonv1.Error); ok {
			return apiErr
		}
	}
	return nil
}

type httpFieldViolation struct {
	Field       string `json:"field"`
	Description string `json:"description"`
}

type httpErrorBody struct {
	Code            string               `json:"code"`
	Message         string               `json:"message"`
	ReasonCode      string               `json:"reason_code,omitempty"`
	FieldViolations []httpFieldViolation `json:"field_violations,omitempty"`
	RequestID       string               `json:"request_id,omitempty"`
	IdempotencyKey  string               `json:"idempotency_key,omitempty"`
}

// HTTPErrorHandler writes Gateway errors with the stable common error shape.
func HTTPErrorHandler(
	_ context.Context,
	_ *runtime.ServeMux,
	_ runtime.Marshaler,
	w http.ResponseWriter,
	r *http.Request,
	err error,
) {
	requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
	if _, ok := status.FromError(err); !ok {
		err = MapError(err, requestID, "")
	}
	st, _ := status.FromError(err)
	detail := extractErrorDetail(st)
	if detail == nil {
		detail = &commonv1.Error{
			Code:       strings.ToUpper(strings.ReplaceAll(st.Code().String(), " ", "_")),
			Message:    st.Message(),
			ReasonCode: commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
		}
	}
	body := httpErrorBody{
		Code:           detail.Code,
		Message:        detail.Message,
		RequestID:      detail.RequestId,
		IdempotencyKey: detail.IdempotencyKey,
	}
	if body.RequestID == "" {
		body.RequestID = requestID
	}
	if reason := reasonCodeString(detail.ReasonCode); reason != "" {
		body.ReasonCode = reason
	}
	for _, violation := range detail.FieldViolations {
		body.FieldViolations = append(body.FieldViolations, httpFieldViolation{
			Field:       violation.Field,
			Description: violation.Description,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(runtime.HTTPStatusFromCode(st.Code()))
	_ = json.NewEncoder(w).Encode(body)
}

func reasonCodeString(code commonv1.ReasonCode) string {
	name := code.String()
	if name == "" || name == "REASON_CODE_UNSPECIFIED" {
		return ""
	}
	return strings.TrimPrefix(name, "REASON_CODE_")
}
