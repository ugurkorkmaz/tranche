package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const leaseColumns = `lease_key, owner, expires_at, updated_at`

func durationMicros(field string, value time.Duration, allowZero bool) (int64, error) {
	if value < 0 || (!allowZero && value == 0) {
		return 0, fmt.Errorf("%w: %s must be positive", ErrInvalidInput, field)
	}
	if value.Truncate(time.Microsecond) != value {
		return 0, fmt.Errorf("%w: %s must use whole microseconds", ErrInvalidInput, field)
	}
	micros := value.Microseconds()
	if micros < 0 || (!allowZero && micros == 0) {
		return 0, fmt.Errorf("%w: %s must be at least 1 microsecond", ErrInvalidInput, field)
	}
	return micros, nil
}

// AcquireLease acquires a lease when it is free, expired, or already owned by
// the caller. It returns acquired=false when another active owner holds it.
func AcquireLease(ctx context.Context, tx *database.Tx, input LeaseInput) (Lease, bool, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return Lease{}, false, err
	}
	leaseKey := strings.TrimSpace(input.LeaseKey)
	owner := strings.TrimSpace(input.Owner)
	if leaseKey == "" || owner == "" {
		return Lease{}, false, fmt.Errorf("%w: lease_key and owner are required", ErrInvalidInput)
	}
	micros, err := durationMicros("ttl", input.TTL, false)
	if err != nil {
		return Lease{}, false, err
	}
	var lease Lease
	err = runtimeTx.QueryRow(ctx, `
		INSERT INTO leases (lease_key, owner, expires_at, updated_at)
		VALUES ($1, $2, now() + ($3 * interval '1 microsecond'), now())
		ON CONFLICT (lease_key) DO UPDATE
		SET owner = EXCLUDED.owner,
		    expires_at = EXCLUDED.expires_at,
		    updated_at = now()
		WHERE leases.expires_at <= now() OR leases.owner = EXCLUDED.owner
		RETURNING `+leaseColumns, leaseKey, owner, micros).Scan(
		&lease.LeaseKey, &lease.Owner, &lease.ExpiresAt, &lease.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Lease{}, false, nil
		}
		return Lease{}, false, fmt.Errorf("runtime: acquire lease: %w", err)
	}
	return lease, true, nil
}

// RenewLease extends an active lease held by the caller.
func RenewLease(ctx context.Context, tx *database.Tx, input LeaseInput) (Lease, error) {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return Lease{}, err
	}
	leaseKey := strings.TrimSpace(input.LeaseKey)
	owner := strings.TrimSpace(input.Owner)
	if leaseKey == "" || owner == "" {
		return Lease{}, fmt.Errorf("%w: lease_key and owner are required", ErrInvalidInput)
	}
	micros, err := durationMicros("ttl", input.TTL, false)
	if err != nil {
		return Lease{}, err
	}
	var lease Lease
	err = runtimeTx.QueryRow(ctx, `
		UPDATE leases
		SET expires_at = now() + ($3 * interval '1 microsecond'),
		    updated_at = now()
		WHERE lease_key = $1
		  AND owner = $2
		  AND expires_at > now()
		RETURNING `+leaseColumns, leaseKey, owner, micros).Scan(
		&lease.LeaseKey, &lease.Owner, &lease.ExpiresAt, &lease.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Lease{}, fmt.Errorf("%w: %s", ErrLeaseNotHeld, leaseKey)
		}
		return Lease{}, fmt.Errorf("runtime: renew lease: %w", err)
	}
	return lease, nil
}

// ReleaseLease expires an active lease held by the caller.
func ReleaseLease(ctx context.Context, tx *database.Tx, input LeaseRef) error {
	runtimeTx, err := runtimeReadScope(tx)
	if err != nil {
		return err
	}
	leaseKey := strings.TrimSpace(input.LeaseKey)
	owner := strings.TrimSpace(input.Owner)
	if leaseKey == "" || owner == "" {
		return fmt.Errorf("%w: lease_key and owner are required", ErrInvalidInput)
	}
	tag, err := runtimeTx.Exec(ctx, `
		UPDATE leases
		SET expires_at = now(), updated_at = now()
		WHERE lease_key = $1
		  AND owner = $2
		  AND expires_at > now()`, leaseKey, owner)
	if err != nil {
		return fmt.Errorf("runtime: release lease: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("%w: %s", ErrLeaseNotHeld, leaseKey)
	}
	return nil
}
