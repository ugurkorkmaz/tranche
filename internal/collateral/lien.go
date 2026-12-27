package collateral

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const lienColumns = `
	id::text, collateral_id::text, pool_id::text, priority, amount::bigint,
	currency, amount_scale, status, created_at, released_at`

// CreateLien creates an active lien on pledged collateral within its
// appraised value and with a unique active priority.
func CreateLien(ctx context.Context, tx *database.Tx, input CreateLienInput) (Lien, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return Lien{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Lien{}, err
	}
	collateralID := strings.TrimSpace(input.CollateralID)
	if err := validateUUID("collateral_id", collateralID); err != nil {
		return Lien{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Lien{}, err
	}
	if input.Priority <= 0 {
		return Lien{}, fmt.Errorf("%w: priority must be positive", ErrInvalidInput)
	}
	if input.Amount <= 0 {
		return Lien{}, fmt.Errorf("%w: amount must be positive", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateLien, key, struct {
		CollateralID string `json:"collateral_id"`
		PoolID       string `json:"pool_id"`
		Priority     int32  `json:"priority"`
		Amount       int64  `json:"amount"`
	}{
		CollateralID: collateralID,
		PoolID:       poolID,
		Priority:     input.Priority,
		Amount:       input.Amount,
	})
	if err != nil {
		return Lien{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Lien](claim)
		if err != nil {
			return Lien{}, err
		}
		result.Replayed = true
		return result, nil
	}

	collateral, err := loadCollateral(ctx, collateralTx, collateralID, true)
	if err != nil {
		return Lien{}, err
	}
	if collateral.State != StatePledged {
		return Lien{}, fmt.Errorf(
			"%w: collateral %s is %s and cannot receive a lien",
			ErrInvalidTransition, collateral.ID, collateral.State,
		)
	}
	var activeTotal int64
	if err := collateralTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0)::bigint
		FROM liens
		WHERE collateral_id = $1::uuid AND status = 'ACTIVE'`, collateral.ID).Scan(&activeTotal); err != nil {
		return Lien{}, fmt.Errorf("collateral: sum active liens: %w", err)
	}
	if activeTotal > collateral.AppraisedValue || input.Amount > collateral.AppraisedValue-activeTotal {
		return Lien{}, fmt.Errorf(
			"%w: collateral %s value %d has %d unencumbered, requested %d",
			ErrLienExceedsValue, collateral.ID, collateral.AppraisedValue,
			collateral.AppraisedValue-activeTotal, input.Amount,
		)
	}

	lien, err := scanLien(collateralTx.QueryRow(ctx, `
		INSERT INTO liens (
			collateral_id, pool_id, priority, amount, currency, amount_scale, status
		)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, 'ACTIVE')
		RETURNING `+lienColumns,
		collateral.ID, poolID, input.Priority, input.Amount, collateral.Currency, collateral.Scale,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return Lien{}, fmt.Errorf(
				"%w: collateral %s priority %d", ErrLienPriorityExists, collateral.ID, input.Priority,
			)
		}
		return Lien{}, fmt.Errorf("collateral: insert lien: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreateLien, key, statusCreated, lien); err != nil {
		return Lien{}, err
	}
	return lien, nil
}

// GetLien loads one lien by id.
func GetLien(ctx context.Context, tx *database.Tx, lienID string) (Lien, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return Lien{}, err
	}
	lienID = strings.TrimSpace(lienID)
	if err := validateUUID("lien_id", lienID); err != nil {
		return Lien{}, err
	}
	lien, err := scanLien(collateralTx.QueryRow(ctx, `
		SELECT `+lienColumns+`
		FROM liens
		WHERE id = $1::uuid`, lienID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Lien{}, fmt.Errorf("%w: %s", ErrLienNotFound, lienID)
		}
		return Lien{}, fmt.Errorf("collateral: load lien: %w", err)
	}
	return lien, nil
}

// ListLiens returns liens for a collateral ordered by priority, creation time, and id.
func ListLiens(ctx context.Context, tx *database.Tx, collateralID string) ([]Lien, error) {
	collateralTx, err := collateralReadScope(tx)
	if err != nil {
		return nil, err
	}
	collateralID = strings.TrimSpace(collateralID)
	if err := validateUUID("collateral_id", collateralID); err != nil {
		return nil, err
	}
	rows, err := collateralTx.Query(ctx, `
		SELECT `+lienColumns+`
		FROM liens
		WHERE collateral_id = $1::uuid
		ORDER BY priority, created_at, id`, collateralID)
	if err != nil {
		return nil, fmt.Errorf("collateral: list liens: %w", err)
	}
	defer rows.Close()
	liens := make([]Lien, 0)
	for rows.Next() {
		lien, err := scanLien(rows)
		if err != nil {
			return nil, fmt.Errorf("collateral: scan lien: %w", err)
		}
		liens = append(liens, lien)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("collateral: iterate liens: %w", err)
	}
	return liens, nil
}

// ReleaseLien releases an active lien.
func ReleaseLien(ctx context.Context, tx *database.Tx, input ReleaseLienInput) (Lien, error) {
	ledgerTx, collateralTx, err := collateralScopes(tx)
	if err != nil {
		return Lien{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Lien{}, err
	}
	lienID := strings.TrimSpace(input.LienID)
	if err := validateUUID("lien_id", lienID); err != nil {
		return Lien{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeReleaseLien, key, struct {
		LienID string `json:"lien_id"`
	}{LienID: lienID})
	if err != nil {
		return Lien{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Lien](claim)
		if err != nil {
			return Lien{}, err
		}
		result.Replayed = true
		return result, nil
	}

	lien, err := loadLien(ctx, collateralTx, lienID, true)
	if err != nil {
		return Lien{}, err
	}
	if lien.Status != LienStatusActive {
		return Lien{}, fmt.Errorf(
			"%w: lien %s is %s and cannot be released", ErrInvalidTransition, lien.ID, lien.Status,
		)
	}
	collateral, err := loadCollateral(ctx, collateralTx, lien.CollateralID, true)
	if err != nil {
		return Lien{}, err
	}
	openDefault, err := hasUnresolvedDefault(ctx, collateralTx, collateral.QuotaID)
	if err != nil {
		return Lien{}, err
	}
	if openDefault {
		return Lien{}, fmt.Errorf(
			"%w: lien %s collateral %s quota %s has an unresolved default",
			ErrCollateralBlocked, lien.ID, collateral.ID, collateral.QuotaID,
		)
	}
	updated, err := scanLien(collateralTx.QueryRow(ctx, `
		UPDATE liens
		SET status = $2, released_at = now()
		WHERE id = $1::uuid
		RETURNING `+lienColumns,
		lien.ID, LienStatusReleased))
	if err != nil {
		return Lien{}, fmt.Errorf("collateral: release lien: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeReleaseLien, key, statusOK, updated); err != nil {
		return Lien{}, err
	}
	return updated, nil
}

func loadLien(ctx context.Context, collateralTx *database.ModuleTx, lienID string, forUpdate bool) (Lien, error) {
	query := `
		SELECT ` + lienColumns + `
		FROM liens
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	lien, err := scanLien(collateralTx.QueryRow(ctx, query, lienID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Lien{}, fmt.Errorf("%w: %s", ErrLienNotFound, lienID)
		}
		return Lien{}, fmt.Errorf("collateral: load lien: %w", err)
	}
	return lien, nil
}

func scanLien(row pgx.Row) (Lien, error) {
	var (
		lien       Lien
		releasedAt sql.NullTime
	)
	err := row.Scan(
		&lien.ID,
		&lien.CollateralID,
		&lien.PoolID,
		&lien.Priority,
		&lien.Amount,
		&lien.Currency,
		&lien.Scale,
		&lien.Status,
		&lien.CreatedAt,
		&releasedAt,
	)
	if err != nil {
		return Lien{}, err
	}
	if releasedAt.Valid {
		released := releasedAt.Time
		lien.ReleasedAt = &released
	}
	return lien, nil
}
