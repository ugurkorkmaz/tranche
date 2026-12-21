package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// EvalTrace is one immutable policy evaluation trace row.
type EvalTrace struct {
	ID            string          `json:"id"`
	PolicyKey     string          `json:"policy_key"`
	PolicyVersion int32           `json:"policy_version"`
	ReasonCode    string          `json:"reason_code"`
	InputDigest   []byte          `json:"input_digest"`
	InputSummary  json.RawMessage `json:"input_summary"`
	Result        json.RawMessage `json:"result"`
	DurationUs    int64           `json:"duration_us"`
	SnapshotID    string          `json:"snapshot_id,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

// ListEvalTracesInput filters policy evaluation traces. Empty fields match
// every row.
type ListEvalTracesInput struct {
	PolicyKey     string
	PolicyVersion int32
	ReasonCode    string
}

// ListEvalTraces returns immutable evaluation traces ordered by creation time
// descending, then id descending.
func ListEvalTraces(ctx context.Context, tx *database.Tx, input ListEvalTracesInput) ([]EvalTrace, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return nil, err
	}
	if input.PolicyVersion < 0 {
		return nil, fmt.Errorf("%w: policy_version must not be negative", ErrInvalidInput)
	}
	conditions := make([]string, 0, 3)
	args := make([]any, 0, 3)
	addCondition := func(column string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if policyKey := strings.TrimSpace(input.PolicyKey); policyKey != "" {
		addCondition("policy_key", policyKey)
	}
	if input.PolicyVersion > 0 {
		addCondition("policy_version", input.PolicyVersion)
	}
	if reasonCode := strings.TrimSpace(input.ReasonCode); reasonCode != "" {
		if reasonCode != ReasonCodeApproved && reasonCode != ReasonCodeRejected {
			return nil, fmt.Errorf(
				"%w: unsupported reason_code %q", ErrInvalidInput, reasonCode,
			)
		}
		addCondition("reason_code", reasonCode)
	}
	query := `
		SELECT id::text, policy_key, policy_version, reason_code, input_digest,
		       input_summary, COALESCE(result, 'null'::jsonb), duration_us,
		       COALESCE(snapshot_id::text, ''), created_at
		FROM eval_traces`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, " AND ")
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := policyTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("policy: list eval traces: %w", err)
	}
	defer rows.Close()
	traces := make([]EvalTrace, 0)
	for rows.Next() {
		var trace EvalTrace
		if err := rows.Scan(
			&trace.ID,
			&trace.PolicyKey,
			&trace.PolicyVersion,
			&trace.ReasonCode,
			&trace.InputDigest,
			&trace.InputSummary,
			&trace.Result,
			&trace.DurationUs,
			&trace.SnapshotID,
			&trace.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("policy: scan eval trace: %w", err)
		}
		traces = append(traces, trace)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("policy: iterate eval traces: %w", err)
	}
	return traces, nil
}
