package api

import (
	"context"
	"fmt"
	"strings"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

// PolicyHandler implements the generated PolicyService server.
type PolicyHandler struct {
	policyv1.UnimplementedPolicyServiceServer
	engine *policy.Engine
}

var _ policyv1.PolicyServiceServer = (*PolicyHandler)(nil)

// NewPolicyHandler builds a policy service adapter.
func NewPolicyHandler(engine *policy.Engine) *PolicyHandler {
	return &PolicyHandler{engine: engine}
}

func (h *PolicyHandler) RegisterSigningKey(ctx context.Context, req *policyv1.RegisterSigningKeyRequest) (*policyv1.RegisterSigningKeyResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	key, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
		IdempotencyKey: req.IdempotencyKey,
		ID:             req.Id,
		Algorithm:      req.Algorithm,
		PublicKey:      req.PublicKey,
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.RegisterSigningKeyResponse{SigningKey: toProtoSigningKey(key)}, nil
}

func (h *PolicyHandler) ListSigningKeys(ctx context.Context, _ *policyv1.ListSigningKeysRequest) (*policyv1.ListSigningKeysResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := policy.ListSigningKeys(ctx, tx)
	if err != nil {
		return nil, err
	}
	response := &policyv1.ListSigningKeysResponse{
		SigningKeys: make([]*policyv1.SigningKey, 0, len(keys)),
	}
	for _, key := range keys {
		response.SigningKeys = append(response.SigningKeys, toProtoSigningKey(key))
	}
	return response, nil
}

func (h *PolicyHandler) CreatePolicy(ctx context.Context, req *policyv1.CreatePolicyRequest) (*policyv1.CreatePolicyResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
		IdempotencyKey: req.IdempotencyKey,
		PolicyKey:      req.PolicyKey,
		Name:           req.Name,
		Description:    req.Description,
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.CreatePolicyResponse{Policy: toProtoPolicy(item)}, nil
}

func (h *PolicyHandler) GetPolicy(ctx context.Context, req *policyv1.GetPolicyRequest) (*policyv1.GetPolicyResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := policy.GetPolicy(ctx, tx, req.PolicyKey)
	if err != nil {
		return nil, err
	}
	response := &policyv1.GetPolicyResponse{
		Policy:   toProtoPolicy(result.Policy),
		Versions: make([]*policyv1.PolicyVersion, 0, len(result.Versions)),
	}
	for _, version := range result.Versions {
		response.Versions = append(response.Versions, toProtoPolicyVersion(version))
	}
	return response, nil
}

func (h *PolicyHandler) CreatePolicyVersion(ctx context.Context, req *policyv1.CreatePolicyVersionRequest) (*policyv1.CreatePolicyVersionResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	version, err := policy.CreatePolicyVersion(ctx, tx, h.engine, policy.CreatePolicyVersionInput{
		IdempotencyKey:     req.IdempotencyKey,
		PolicyKey:          req.PolicyKey,
		Version:            req.Version,
		Expression:         req.Expression,
		InputSchemaVersion: req.InputSchemaVersion,
		CreatedBy:          req.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.CreatePolicyVersionResponse{PolicyVersion: toProtoPolicyVersion(version)}, nil
}

func (h *PolicyHandler) ActivatePolicyVersion(ctx context.Context, req *policyv1.ActivatePolicyVersionRequest) (*policyv1.ActivatePolicyVersionResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.Snapshot == nil {
		return nil, fmt.Errorf("%w: snapshot is required", ErrInvalidInput)
	}
	signedAt := timeFromProto(req.Snapshot.SignedAt)
	if signedAt == nil {
		return nil, fmt.Errorf("%w: snapshot.signed_at is required", ErrInvalidInput)
	}
	version, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
		IdempotencyKey: req.IdempotencyKey,
		PolicyKey:      req.PolicyKey,
		Version:        req.Version,
		Snapshot: policy.SignedSnapshot{
			Payload:            req.Snapshot.Payload,
			PayloadChecksum:    req.Snapshot.PayloadChecksum,
			SignatureAlgorithm: req.Snapshot.SignatureAlgorithm,
			SigningKeyID:       req.Snapshot.SigningKeyId,
			Signature:          req.Snapshot.Signature,
			SignedAt:           *signedAt,
		},
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.ActivatePolicyVersionResponse{PolicyVersion: toProtoPolicyVersion(version)}, nil
}

func (h *PolicyHandler) Eval(ctx context.Context, req *policyv1.EvalRequest) (*policyv1.EvalResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := policy.EvaluatePolicy(ctx, tx, h.engine, policy.EvalInput{
		IdempotencyKey:     req.IdempotencyKey,
		PolicyKey:          req.PolicyKey,
		Version:            req.Version,
		InputSchemaVersion: req.InputSchemaVersion,
		Context:            req.Context,
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.EvalResponse{
		PolicyKey:     result.PolicyKey,
		Version:       result.Version,
		Result:        result.Result,
		ReasonCode:    reasonCodeToProto(result.ReasonCode),
		InputDigest:   result.InputDigest,
		TraceId:       result.TraceID,
		PolicyVersion: result.PolicyVersion,
	}, nil
}

func (h *PolicyHandler) ListEvalTraces(ctx context.Context, req *policyv1.ListEvalTracesRequest) (*policyv1.ListEvalTracesResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	reasonCode := ""
	if req.ReasonCode != commonv1.ReasonCode_REASON_CODE_UNSPECIFIED {
		reasonCode = reasonCodeFromProto(req.ReasonCode)
		if reasonCode == "" {
			return nil, fmt.Errorf("%w: unknown reason_code", ErrInvalidInput)
		}
	}
	traces, err := policy.ListEvalTraces(ctx, tx, policy.ListEvalTracesInput{
		PolicyKey:     req.PolicyKey,
		PolicyVersion: req.PolicyVersion,
		ReasonCode:    reasonCode,
	})
	if err != nil {
		return nil, err
	}
	response := &policyv1.ListEvalTracesResponse{
		Traces: make([]*policyv1.EvalTrace, 0, len(traces)),
	}
	for _, item := range traces {
		response.Traces = append(response.Traces, toProtoEvalTrace(item))
	}
	return response, nil
}

func (h *PolicyHandler) SetPolicyBinding(ctx context.Context, req *policyv1.SetPolicyBindingRequest) (*policyv1.SetPolicyBindingResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	operation, err := policyOperationFromProto(req.Operation)
	if err != nil {
		return nil, err
	}
	binding, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
		IdempotencyKey:  req.IdempotencyKey,
		PoolID:          req.PoolId,
		Operation:       operation,
		PolicyVersionID: req.PolicyVersionId,
		BoundBy:         bindingActorRef(ctx),
	})
	if err != nil {
		return nil, err
	}
	return &policyv1.SetPolicyBindingResponse{PolicyBinding: toProtoPolicyBinding(binding)}, nil
}

func (h *PolicyHandler) GetPolicyBinding(ctx context.Context, req *policyv1.GetPolicyBindingRequest) (*policyv1.GetPolicyBindingResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	operation, err := policyOperationFromProto(req.Operation)
	if err != nil {
		return nil, err
	}
	binding, err := policy.GetPolicyBinding(ctx, tx, req.PoolId, operation)
	if err != nil {
		return nil, err
	}
	return &policyv1.GetPolicyBindingResponse{PolicyBinding: toProtoPolicyBinding(binding)}, nil
}

func (h *PolicyHandler) ListPolicyBindings(ctx context.Context, req *policyv1.ListPolicyBindingsRequest) (*policyv1.ListPolicyBindingsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	operation := ""
	if req.Operation != policyv1.PolicyOperation_POLICY_OPERATION_UNSPECIFIED {
		operation, err = policyOperationFromProto(req.Operation)
		if err != nil {
			return nil, err
		}
	}
	bindings, err := policy.ListPolicyBindings(ctx, tx, policy.ListPolicyBindingsInput{
		PoolID:    req.PoolId,
		Operation: operation,
	})
	if err != nil {
		return nil, err
	}
	response := &policyv1.ListPolicyBindingsResponse{
		PolicyBindings: make([]*policyv1.PolicyBinding, 0, len(bindings)),
	}
	for _, binding := range bindings {
		response.PolicyBindings = append(response.PolicyBindings, toProtoPolicyBinding(binding))
	}
	return response, nil
}

func bindingActorRef(ctx context.Context) string {
	return policyActor(ctx).Subject
}

func policyActor(ctx context.Context) policy.Actor {
	if identity, ok := IdentityFromContext(ctx); ok {
		roles := make([]string, 0, len(identity.Roles))
		for _, role := range identity.Roles {
			roles = append(roles, string(role))
		}
		subject := strings.TrimSpace(identity.Subject)
		if subject != "" {
			return policy.Actor{
				Subject:       subject,
				Roles:         roles,
				ParticipantID: strings.TrimSpace(identity.ParticipantID),
			}
		}
	}
	return policy.Actor{Subject: "system", Roles: []string{"admin"}}
}

func policyOperationFromProto(value policyv1.PolicyOperation) (string, error) {
	switch value {
	case policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION:
		return policy.OperationAllocation, nil
	case policyv1.PolicyOperation_POLICY_OPERATION_REVISION:
		return policy.OperationRevision, nil
	case policyv1.PolicyOperation_POLICY_OPERATION_TRANSFER:
		return policy.OperationTransfer, nil
	default:
		return "", fmt.Errorf("%w: operation is required", ErrInvalidInput)
	}
}

func policyOperationToProto(value string) policyv1.PolicyOperation {
	switch value {
	case policy.OperationAllocation:
		return policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION
	case policy.OperationRevision:
		return policyv1.PolicyOperation_POLICY_OPERATION_REVISION
	case policy.OperationTransfer:
		return policyv1.PolicyOperation_POLICY_OPERATION_TRANSFER
	default:
		return policyv1.PolicyOperation_POLICY_OPERATION_UNSPECIFIED
	}
}

func toProtoPolicyBinding(item policy.PolicyBinding) *policyv1.PolicyBinding {
	return &policyv1.PolicyBinding{
		PoolId:          item.PoolID,
		Operation:       policyOperationToProto(item.Operation),
		PolicyVersionId: item.PolicyVersionID,
		BoundBy:         item.BoundBy,
		CreatedAt:       protoTimestamp(item.CreatedAt),
		UpdatedAt:       protoTimestamp(item.UpdatedAt),
	}
}
