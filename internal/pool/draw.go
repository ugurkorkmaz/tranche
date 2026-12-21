package pool

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

func nextLotteryRandom(seed []byte, counter *uint64) uint64 {
	var counterBytes [8]byte
	binary.BigEndian.PutUint64(counterBytes[:], *counter)
	*counter = *counter + 1
	hash := sha256.New()
	_, _ = hash.Write(seed)
	_, _ = hash.Write(counterBytes[:])
	sum := hash.Sum(nil)
	return binary.BigEndian.Uint64(sum[:8])
}

func lotteryRandomIndex(seed []byte, counter *uint64, n int) int {
	if n <= 1 {
		return 0
	}
	limit := math.MaxUint64 - (math.MaxUint64 % uint64(n))
	for {
		value := nextLotteryRandom(seed, counter)
		if value < limit {
			return int(value % uint64(n))
		}
	}
}

func lotteryWinnerIndex(seed []byte, candidateCount int) (int, error) {
	if candidateCount <= 0 {
		return 0, ErrNoEligibleQuotas
	}
	if len(seed) == 0 {
		return 0, fmt.Errorf("%w: seed must not be empty", ErrInvalidDraw)
	}
	indices := make([]int, candidateCount)
	for i := range indices {
		indices[i] = i
	}
	var counter uint64
	for i := candidateCount - 1; i > 0; i-- {
		j := lotteryRandomIndex(seed, &counter, i+1)
		indices[i], indices[j] = indices[j], indices[i]
	}
	return indices[0], nil
}

// ReplayDraw recomputes the selected quota from the seed and ordered candidate
// entries and verifies that the stored selection matches.
func ReplayDraw(draw Draw) (string, error) {
	if draw.Algorithm != LotteryAlgorithmSHA256FisherYates {
		return "", fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidDraw, draw.Algorithm)
	}
	if len(draw.Seed) == 0 {
		return "", fmt.Errorf("%w: seed must not be empty", ErrInvalidDraw)
	}
	if len(draw.Entries) == 0 {
		return "", fmt.Errorf("%w: draw has no entries", ErrInvalidDraw)
	}
	entries := append([]DrawEntry(nil), draw.Entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Position < entries[j].Position })
	seenQuota := make(map[string]bool, len(entries))
	selectedQuota := ""
	selectedCount := 0
	for i, entry := range entries {
		if entry.Position != int32(i+1) {
			return "", fmt.Errorf("%w: positions must be contiguous from 1", ErrInvalidDraw)
		}
		if entry.QuotaID == "" || seenQuota[entry.QuotaID] {
			return "", fmt.Errorf("%w: duplicate or empty quota id in entries", ErrInvalidDraw)
		}
		seenQuota[entry.QuotaID] = true
		if entry.Selected {
			selectedCount++
			if entry.SelectedRank != 1 {
				return "", fmt.Errorf("%w: selected entry must have rank 1", ErrInvalidDraw)
			}
			selectedQuota = entry.QuotaID
		} else if entry.SelectedRank != 0 {
			return "", fmt.Errorf("%w: unselected entry must not have a rank", ErrInvalidDraw)
		}
	}
	winnerIndex, err := lotteryWinnerIndex(draw.Seed, len(entries))
	if err != nil {
		return "", err
	}
	expectedQuota := entries[winnerIndex].QuotaID
	if selectedCount != 1 || selectedQuota != expectedQuota {
		return "", fmt.Errorf(
			"%w: stored selection %q does not match replayed winner %q",
			ErrInvalidDraw, selectedQuota, expectedQuota,
		)
	}
	return expectedQuota, nil
}

// RunDraw runs a deterministic seeded lottery draw and stores the candidate
// snapshot and selection result. One quota is selected per draw.
func RunDraw(ctx context.Context, tx *database.Tx, input DrawInput) (Draw, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Draw{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Draw{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Draw{}, err
	}
	if input.Period <= 0 || input.DrawNo <= 0 {
		return Draw{}, fmt.Errorf("%w: period and draw_no must be positive", ErrInvalidDraw)
	}
	if len(input.Seed) == 0 {
		return Draw{}, fmt.Errorf("%w: seed must not be empty", ErrInvalidDraw)
	}
	algorithm := strings.TrimSpace(input.Algorithm)
	if algorithm != LotteryAlgorithmSHA256FisherYates {
		return Draw{}, fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidDraw, input.Algorithm)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)

	claim, err := claimCommand(ctx, ledgerTx, ScopeRunDraw, key, struct {
		PoolID        string `json:"pool_id"`
		Period        int32  `json:"period"`
		DrawNo        int32  `json:"draw_no"`
		Seed          []byte `json:"seed"`
		Algorithm     string `json:"algorithm"`
		PolicyVersion string `json:"policy_version,omitempty"`
	}{
		PoolID:        poolID,
		Period:        input.Period,
		DrawNo:        input.DrawNo,
		Seed:          input.Seed,
		Algorithm:     algorithm,
		PolicyVersion: policyVersion,
	})
	if err != nil {
		return Draw{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Draw](claim)
		if err != nil {
			return Draw{}, err
		}
		result.Replayed = true
		return result, nil
	}

	parentPool, err := loadPool(ctx, poolTx, poolID, false)
	if err != nil {
		return Draw{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return Draw{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, poolID, parentPool.Status)
	}
	if parentPool.DeliveryStrategy != DeliveryStrategyLottery {
		return Draw{}, fmt.Errorf(
			"%w: pool %s uses strategy %s, not LOTTERY",
			ErrInvalidDraw, poolID, parentPool.DeliveryStrategy,
		)
	}
	if policyVersion == "" {
		policyVersion = parentPool.PolicyVersion
	}
	if policyVersion == "" {
		return Draw{}, fmt.Errorf("%w: policy_version is required", ErrInvalidDraw)
	}

	rows, err := poolTx.Query(ctx, `
		SELECT id::text
		FROM quotas
		WHERE pool_id = $1::uuid
		  AND state IN ('ACTIVE', 'ELIGIBLE')
		ORDER BY quota_no, id`, poolID)
	if err != nil {
		return Draw{}, fmt.Errorf("pool: list draw candidates: %w", err)
	}
	candidateIDs := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Draw{}, fmt.Errorf("pool: scan draw candidate: %w", err)
		}
		candidateIDs = append(candidateIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Draw{}, fmt.Errorf("pool: iterate draw candidates: %w", err)
	}
	rows.Close()
	if len(candidateIDs) == 0 {
		return Draw{}, ErrNoEligibleQuotas
	}
	winnerIndex, err := lotteryWinnerIndex(input.Seed, len(candidateIDs))
	if err != nil {
		return Draw{}, err
	}
	winnerQuotaID := candidateIDs[winnerIndex]

	result := Draw{
		PoolID:        poolID,
		Period:        input.Period,
		DrawNo:        input.DrawNo,
		Seed:          append([]byte(nil), input.Seed...),
		Algorithm:     algorithm,
		PolicyVersion: policyVersion,
		ReasonCode:    ReasonCodeLotteryDraw,
	}
	err = poolTx.QueryRow(ctx, `
		INSERT INTO draws
			(pool_id, period, draw_no, seed, algorithm, policy_version, reason_code)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		RETURNING id::text, drawn_at, created_at`,
		result.PoolID,
		result.Period,
		result.DrawNo,
		result.Seed,
		result.Algorithm,
		result.PolicyVersion,
		result.ReasonCode,
	).Scan(&result.ID, &result.DrawnAt, &result.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return Draw{}, fmt.Errorf("%w: %s/%d/%d", ErrDrawExists, poolID, input.Period, input.DrawNo)
		}
		return Draw{}, fmt.Errorf("pool: insert draw: %w", err)
	}

	result.Entries = make([]DrawEntry, 0, len(candidateIDs))
	for i, quotaID := range candidateIDs {
		selected := quotaID == winnerQuotaID
		var rankArg any
		selectedRank := int32(0)
		if selected {
			rankArg = int32(1)
			selectedRank = 1
		}
		var entryID string
		err := poolTx.QueryRow(ctx, `
			INSERT INTO draw_entries
				(draw_id, pool_id, quota_id, position, selected, selected_rank)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)
			RETURNING id::text`,
			result.ID, poolID, quotaID, i+1, selected, rankArg,
		).Scan(&entryID)
		if err != nil {
			return Draw{}, fmt.Errorf("pool: insert draw entry %d: %w", i+1, err)
		}
		result.Entries = append(result.Entries, DrawEntry{
			ID:           entryID,
			DrawID:       result.ID,
			QuotaID:      quotaID,
			Position:     int32(i + 1),
			Selected:     selected,
			SelectedRank: selectedRank,
		})
	}

	if err := completeCommand(ctx, ledgerTx, ScopeRunDraw, key, statusCreated, result); err != nil {
		return Draw{}, err
	}
	return result, nil
}

// GetDraw loads one lottery draw with its entries ordered by position.
func GetDraw(ctx context.Context, tx *database.Tx, drawID string) (Draw, error) {
	if tx == nil {
		return Draw{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Draw{}, err
	}
	drawID = strings.TrimSpace(drawID)
	if err := validateUUID("draw_id", drawID); err != nil {
		return Draw{}, err
	}

	var draw Draw
	err = poolTx.QueryRow(ctx, `
		SELECT id::text, pool_id::text, period, draw_no, seed, algorithm,
		       policy_version, reason_code, drawn_at, created_at
		FROM draws
		WHERE id = $1::uuid`, drawID).Scan(
		&draw.ID,
		&draw.PoolID,
		&draw.Period,
		&draw.DrawNo,
		&draw.Seed,
		&draw.Algorithm,
		&draw.PolicyVersion,
		&draw.ReasonCode,
		&draw.DrawnAt,
		&draw.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Draw{}, fmt.Errorf("%w: %s", ErrDrawNotFound, drawID)
		}
		return Draw{}, fmt.Errorf("pool: load draw: %w", err)
	}

	rows, err := poolTx.Query(ctx, `
		SELECT id::text, draw_id::text, quota_id::text, position, selected, selected_rank
		FROM draw_entries
		WHERE draw_id = $1::uuid
		ORDER BY position`, drawID)
	if err != nil {
		return Draw{}, fmt.Errorf("pool: list draw entries: %w", err)
	}
	defer rows.Close()
	draw.Entries = make([]DrawEntry, 0)
	for rows.Next() {
		var entry DrawEntry
		var rank sql.NullInt32
		if err := rows.Scan(
			&entry.ID,
			&entry.DrawID,
			&entry.QuotaID,
			&entry.Position,
			&entry.Selected,
			&rank,
		); err != nil {
			return Draw{}, fmt.Errorf("pool: scan draw entry: %w", err)
		}
		if rank.Valid {
			entry.SelectedRank = rank.Int32
		}
		draw.Entries = append(draw.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return Draw{}, fmt.Errorf("pool: iterate draw entries: %w", err)
	}
	return draw, nil
}
