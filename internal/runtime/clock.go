package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const clockColumns = `now_at, tick, updated_at`

// GetVirtualClock reads the single persisted virtual clock row.
func GetVirtualClock(ctx context.Context, tx *database.Tx) (VirtualClock, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return VirtualClock{}, err
	}
	var clock VirtualClock
	if err := runtimeTx.QueryRow(ctx, `
		SELECT `+clockColumns+`
		FROM virtual_clock
		WHERE id = 1`).Scan(&clock.NowAt, &clock.Tick, &clock.UpdatedAt); err != nil {
		return VirtualClock{}, fmt.Errorf("runtime: load virtual clock: %w", err)
	}
	return clock, nil
}

// AdvanceVirtualClock moves the persisted virtual clock forward by a positive
// whole-microsecond duration and increments the tick counter.
func AdvanceVirtualClock(ctx context.Context, tx *database.Tx, input AdvanceClockInput) (VirtualClock, error) {
	ledgerTx, runtimeTx, err := runtimeScopes(tx)
	if err != nil {
		return VirtualClock{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return VirtualClock{}, err
	}
	if input.AdvanceBy <= 0 {
		return VirtualClock{}, fmt.Errorf("%w: advance_by must be positive", ErrInvalidInput)
	}
	if input.AdvanceBy.Truncate(time.Microsecond) != input.AdvanceBy {
		return VirtualClock{}, fmt.Errorf("%w: advance_by must use whole microseconds", ErrInvalidInput)
	}
	micros := input.AdvanceBy.Microseconds()
	if micros <= 0 {
		return VirtualClock{}, fmt.Errorf("%w: advance_by must be at least 1 microsecond", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeAdvanceVirtualClock, key, struct {
		AdvanceMicros int64 `json:"advance_micros"`
	}{AdvanceMicros: micros})
	if err != nil {
		return VirtualClock{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[VirtualClock](claim)
		if err != nil {
			return VirtualClock{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var clock VirtualClock
	if err := runtimeTx.QueryRow(ctx, `
		UPDATE virtual_clock
		SET now_at = now_at + ($1 * interval '1 microsecond'),
		    tick = tick + 1,
		    updated_at = now()
		WHERE id = 1
		RETURNING `+clockColumns, micros).Scan(&clock.NowAt, &clock.Tick, &clock.UpdatedAt); err != nil {
		return VirtualClock{}, fmt.Errorf("runtime: advance virtual clock: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeAdvanceVirtualClock, key, statusOK, clock); err != nil {
		return VirtualClock{}, err
	}
	return clock, nil
}
