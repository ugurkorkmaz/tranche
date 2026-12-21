package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const branchColumns = `id::text, code, name, active, created_at, updated_at`

// CreateBranch creates a branch reference row.
func CreateBranch(ctx context.Context, tx *database.Tx, input CreateBranchInput) (Branch, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return Branch{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Branch{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if code == "" || name == "" {
		return Branch{}, fmt.Errorf("%w: code and name are required", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateBranch, key, struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}{Code: code, Name: name})
	if err != nil {
		return Branch{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Branch](claim)
		if err != nil {
			return Branch{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var branch Branch
	err = runtimeTx.QueryRow(ctx, `
		INSERT INTO branches (code, name)
		VALUES ($1, $2)
		RETURNING `+branchColumns, code, name).Scan(
		&branch.ID,
		&branch.Code,
		&branch.Name,
		&branch.Active,
		&branch.CreatedAt,
		&branch.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Branch{}, fmt.Errorf("%w: %s", ErrBranchExists, code)
		}
		return Branch{}, fmt.Errorf("runtime: insert branch: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateBranch, key, statusCreated, branch); err != nil {
		return Branch{}, err
	}
	return branch, nil
}

// ListBranches returns branch references ordered by code and id.
func ListBranches(ctx context.Context, tx *database.Tx) ([]Branch, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return nil, err
	}
	rows, err := runtimeTx.Query(ctx, `
		SELECT `+branchColumns+`
		FROM branches
		ORDER BY code, id`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list branches: %w", err)
	}
	defer rows.Close()
	branches := make([]Branch, 0)
	for rows.Next() {
		var branch Branch
		if err := rows.Scan(
			&branch.ID,
			&branch.Code,
			&branch.Name,
			&branch.Active,
			&branch.CreatedAt,
			&branch.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("runtime: scan branch: %w", err)
		}
		branches = append(branches, branch)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtime: iterate branches: %w", err)
	}
	return branches, nil
}
