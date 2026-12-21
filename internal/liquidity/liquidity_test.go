package liquidity_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
)

const (
	testPoolA       = "aaaaaaaa-0000-0000-0000-000000000001"
	testPoolB       = "bbbbbbbb-0000-0000-0000-000000000002"
	testPoolC       = "cccccccc-0000-0000-0000-000000000003"
	testQuotaA      = "11111111-0000-0000-0000-000000000001"
	testAllocationA = "22222222-0000-0000-0000-000000000001"
	testMissingUUID = "00000000-0000-0000-0000-000000000000"
)

func TestBridgeTrancheStateTransitions(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{liquidity.BridgeTrancheStateAvailable, liquidity.BridgeTrancheStateDrawn, true},
		{liquidity.BridgeTrancheStateAvailable, liquidity.BridgeTrancheStateCappedRejected, true},
		{liquidity.BridgeTrancheStateAvailable, liquidity.BridgeTrancheStateRepaid, false},
		{liquidity.BridgeTrancheStateDrawn, liquidity.BridgeTrancheStatePartiallyRepaid, true},
		{liquidity.BridgeTrancheStateDrawn, liquidity.BridgeTrancheStateRepaid, true},
		{liquidity.BridgeTrancheStateDrawn, liquidity.BridgeTrancheStateOverdueEscalated, true},
		{liquidity.BridgeTrancheStateDrawn, liquidity.BridgeTrancheStateDrawn, false},
		{liquidity.BridgeTrancheStatePartiallyRepaid, liquidity.BridgeTrancheStatePartiallyRepaid, true},
		{liquidity.BridgeTrancheStatePartiallyRepaid, liquidity.BridgeTrancheStateRepaid, true},
		{liquidity.BridgeTrancheStateRepaid, liquidity.BridgeTrancheStatePartiallyRepaid, false},
		{liquidity.BridgeTrancheStateCappedRejected, liquidity.BridgeTrancheStateDrawn, false},
		{"UNKNOWN", liquidity.BridgeTrancheStateAvailable, false},
	}
	for _, tc := range cases {
		if got := liquidity.CanTransitionBridgeTrancheState(tc.from, tc.to); got != tc.want {
			t.Errorf("tranche transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestReserveAndLiquidityPosition(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	input := liquidity.ConfigureReserveInput{
		IdempotencyKey: "reserve-1",
		PoolID:         testPoolA,
		Currency:       "TRY",
		Scale:          2,
		TargetAmount:   50000,
		PolicyVersion:  "v1",
	}

	var first liquidity.Reserve
	t.Run("configure reserve, replay, and conflict", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			first, err = liquidity.ConfigureReserve(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("configure reserve: %v", err)
		}
		if first.ID == "" || first.PoolID != testPoolA || first.Currency != "TRY" ||
			first.Scale != 2 || first.TargetAmount != 50000 || first.AvailableAmount != 0 ||
			first.PolicyVersion != "v1" || first.Replayed {
			t.Fatalf("reserve = %+v", first)
		}
		assertLiquidityCount(t, ctx, db, "reserves", 1,
			`SELECT count(*) FROM liquidity.reserves WHERE pool_id = $1::uuid`, testPoolA)
		assertLiquidityCount(t, ctx, db, "reserve idempotency rows", 1,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeConfigureReserve, input.IdempotencyKey)

		var replay liquidity.Reserve
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = liquidity.ConfigureReserve(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay reserve: %v", err)
		}
		if !replay.Replayed || replay.ID != first.ID {
			t.Errorf("reserve replay = %+v, want same id marked replayed", replay)
		}

		conflicting := input
		conflicting.TargetAmount = 60000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ConfigureReserve(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting reserve error = %v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("reconfigure keeps available balance and rejects currency changes", func(t *testing.T) {
		if _, err := db.Exec(ctx, `
			UPDATE liquidity.reserves
			SET available_amount = 12000
			WHERE pool_id = $1::uuid`, testPoolA); err != nil {
			t.Fatalf("set reserve available: %v", err)
		}
		var updated liquidity.Reserve
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			updated, err = liquidity.ConfigureReserve(ctx, tx, liquidity.ConfigureReserveInput{
				IdempotencyKey: "reserve-2",
				PoolID:         testPoolA,
				Currency:       "TRY",
				Scale:          2,
				TargetAmount:   60000,
				PolicyVersion:  "v2",
			})
			return err
		})
		if err != nil {
			t.Fatalf("reconfigure reserve: %v", err)
		}
		if updated.ID != first.ID || updated.TargetAmount != 60000 ||
			updated.AvailableAmount != 12000 || updated.PolicyVersion != "v2" {
			t.Errorf("reconfigured reserve = %+v", updated)
		}
		assertLiquidityCount(t, ctx, db, "reserves after reconfigure", 1,
			`SELECT count(*) FROM liquidity.reserves WHERE pool_id = $1::uuid`, testPoolA)

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.ConfigureReserve(ctx, tx, liquidity.ConfigureReserveInput{
				IdempotencyKey: "reserve-currency-change",
				PoolID:         testPoolA,
				Currency:       "USD",
				Scale:          2,
				TargetAmount:   70000,
				PolicyVersion:  "v2",
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrInvalidInput) {
			t.Fatalf("currency change error = %v, want ErrInvalidInput", err)
		}
		assertLiquidityCount(t, ctx, db, "failed currency change idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeConfigureReserve, "reserve-currency-change")

		var loaded liquidity.Reserve
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = liquidity.GetReserve(ctx, tx, testPoolA)
			return err
		})
		if err != nil {
			t.Fatalf("get reserve: %v", err)
		}
		if loaded.ID != first.ID || loaded.TargetAmount != 60000 ||
			loaded.AvailableAmount != 12000 || loaded.PolicyVersion != "v2" {
			t.Errorf("loaded reserve = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.GetReserve(ctx, tx, testPoolC)
			return err
		})
		if !errors.Is(err, liquidity.ErrReserveNotFound) {
			t.Fatalf("missing reserve error = %v, want ErrReserveNotFound", err)
		}
	})

	t.Run("liquidity position includes optional reserve", func(t *testing.T) {
		var position liquidity.LiquidityPosition
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			position, err = liquidity.GetLiquidityPosition(ctx, tx, testPoolA)
			return err
		})
		if err != nil {
			t.Fatalf("get position pool A: %v", err)
		}
		if position.Reserve == nil || position.Reserve.ID != first.ID || len(position.BridgeTranches) != 0 {
			t.Errorf("pool A position = %+v", position)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			position, err = liquidity.GetLiquidityPosition(ctx, tx, testPoolC)
			return err
		})
		if err != nil {
			t.Fatalf("get position pool C: %v", err)
		}
		if position.Reserve != nil || position.BridgeTranches == nil || len(position.BridgeTranches) != 0 {
			t.Errorf("pool C position = %+v, want no reserve and empty tranche list", position)
		}
	})

	t.Run("reserve validation errors", func(t *testing.T) {
		base := liquidity.ConfigureReserveInput{
			IdempotencyKey: "reserve-invalid",
			PoolID:         testPoolB,
			Currency:       "TRY",
			Scale:          2,
			TargetAmount:   1000,
			PolicyVersion:  "v1",
		}
		cases := []struct {
			name   string
			mutate func(*liquidity.ConfigureReserveInput)
			want   error
		}{
			{"invalid pool id", func(in *liquidity.ConfigureReserveInput) { in.PoolID = "bad" }, liquidity.ErrInvalidInput},
			{"negative target", func(in *liquidity.ConfigureReserveInput) { in.TargetAmount = -1 }, liquidity.ErrInvalidInput},
			{"bad currency", func(in *liquidity.ConfigureReserveInput) { in.Currency = "try" }, liquidity.ErrInvalidInput},
			{"bad scale", func(in *liquidity.ConfigureReserveInput) { in.Scale = 10 }, liquidity.ErrInvalidInput},
			{"missing policy", func(in *liquidity.ConfigureReserveInput) { in.PolicyVersion = "" }, liquidity.ErrInvalidInput},
			{"missing key", func(in *liquidity.ConfigureReserveInput) { in.IdempotencyKey = "" }, liquidity.ErrInvalidInput},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("reserve-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := liquidity.ConfigureReserve(ctx, tx, in)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
		}
		assertLiquidityCount(t, ctx, db, "invalid reserve idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'reserve-invalid-%'`,
			liquidity.ScopeConfigureReserve)
		assertLiquidityCount(t, ctx, db, "reserves for pool B", 0,
			`SELECT count(*) FROM liquidity.reserves WHERE pool_id = $1::uuid`, testPoolB)
	})
}

func TestBridgeFacilityAndTranches(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	facilityInput := liquidity.CreateBridgeFacilityInput{
		IdempotencyKey: "facility-1",
		Code:           "BR-1",
		ProviderName:   "Bridge Bank",
		Currency:       "TRY",
		Scale:          2,
		CapAmount:      100000,
		FeeBps:         150,
		PolicyVersion:  "v1",
	}

	var facility liquidity.BridgeFacility
	t.Run("create facility, replay, duplicate code, and validation", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			facility, err = liquidity.CreateBridgeFacility(ctx, tx, facilityInput)
			return err
		})
		if err != nil {
			t.Fatalf("create facility: %v", err)
		}
		if facility.ID == "" || facility.Code != "BR-1" || facility.ProviderName != "Bridge Bank" ||
			facility.Currency != "TRY" || facility.Scale != 2 || facility.CapAmount != 100000 ||
			facility.FeeBps != 150 || facility.Status != liquidity.BridgeFacilityStatusActive ||
			facility.PolicyVersion != "v1" {
			t.Fatalf("facility = %+v", facility)
		}
		var replay liquidity.BridgeFacility
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = liquidity.CreateBridgeFacility(ctx, tx, facilityInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay facility: %v", err)
		}
		if !replay.Replayed || replay.ID != facility.ID {
			t.Errorf("facility replay = %+v", replay)
		}
		conflicting := facilityInput
		conflicting.CapAmount = 90000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.CreateBridgeFacility(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting facility error = %v, want ErrIdempotencyConflict", err)
		}
		duplicate := facilityInput
		duplicate.IdempotencyKey = "facility-duplicate"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.CreateBridgeFacility(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeFacilityExists) {
			t.Fatalf("duplicate facility error = %v, want ErrBridgeFacilityExists", err)
		}
		assertLiquidityCount(t, ctx, db, "duplicate facility idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeCreateBridgeFacility, duplicate.IdempotencyKey)

		var loaded liquidity.BridgeFacility
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = liquidity.GetBridgeFacility(ctx, tx, facility.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get facility: %v", err)
		}
		if loaded.ID != facility.ID || loaded.Code != "BR-1" || loaded.CapAmount != 100000 {
			t.Errorf("loaded facility = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.GetBridgeFacility(ctx, tx, testMissingUUID)
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeFacilityNotFound) {
			t.Fatalf("missing facility error = %v, want ErrBridgeFacilityNotFound", err)
		}

		base := liquidity.CreateBridgeFacilityInput{
			IdempotencyKey: "facility-invalid",
			Code:           "BR-X",
			ProviderName:   "Provider",
			Currency:       "TRY",
			Scale:          2,
			CapAmount:      1000,
			FeeBps:         10,
			PolicyVersion:  "v1",
		}
		cases := []struct {
			name   string
			mutate func(*liquidity.CreateBridgeFacilityInput)
		}{
			{"empty code", func(in *liquidity.CreateBridgeFacilityInput) { in.Code = "" }},
			{"empty provider", func(in *liquidity.CreateBridgeFacilityInput) { in.ProviderName = "" }},
			{"zero cap", func(in *liquidity.CreateBridgeFacilityInput) { in.CapAmount = 0 }},
			{"negative fee", func(in *liquidity.CreateBridgeFacilityInput) { in.FeeBps = -1 }},
			{"large fee", func(in *liquidity.CreateBridgeFacilityInput) { in.FeeBps = 100001 }},
			{"bad currency", func(in *liquidity.CreateBridgeFacilityInput) { in.Currency = "try" }},
			{"bad scale", func(in *liquidity.CreateBridgeFacilityInput) { in.Scale = -1 }},
			{"missing policy", func(in *liquidity.CreateBridgeFacilityInput) { in.PolicyVersion = "" }},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("facility-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := liquidity.CreateBridgeFacility(ctx, tx, in)
				return err
			})
			if !errors.Is(err, liquidity.ErrInvalidInput) {
				t.Errorf("%s error = %v, want ErrInvalidInput", tc.name, err)
			}
		}
		assertLiquidityCount(t, ctx, db, "invalid facility idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'facility-invalid-%'`,
			liquidity.ScopeCreateBridgeFacility)
		_ = duplicate
	})

	var tranche1, tranche2 liquidity.BridgeTranche
	t.Run("open tranches enforce facility status, currency, and cap", func(t *testing.T) {
		input := liquidity.OpenBridgeTrancheInput{
			IdempotencyKey:  "tranche-1",
			FacilityID:      facility.ID,
			PoolID:          testPoolA,
			Currency:        "TRY",
			Scale:           2,
			PrincipalAmount: 40000,
			DueOn:           "2030-12-31",
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			tranche1, err = liquidity.OpenBridgeTranche(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("open tranche 1: %v", err)
		}
		if tranche1.ID == "" || tranche1.FacilityID != facility.ID || tranche1.PoolID != testPoolA ||
			tranche1.PrincipalAmount != 40000 || tranche1.OutstandingAmount != 0 ||
			tranche1.Currency != "TRY" || tranche1.Scale != 2 ||
			tranche1.State != liquidity.BridgeTrancheStateAvailable ||
			tranche1.DueOn != "2030-12-31" || tranche1.PolicyVersion != "v1" ||
			tranche1.ReasonCode != liquidity.ReasonCodeFundedByHybridBridge ||
			tranche1.OpenedAt != nil || tranche1.RepaidAt != nil {
			t.Fatalf("tranche 1 = %+v", tranche1)
		}
		var replay liquidity.BridgeTranche
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = liquidity.OpenBridgeTranche(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay tranche 1: %v", err)
		}
		if !replay.Replayed || replay.ID != tranche1.ID {
			t.Errorf("tranche replay = %+v", replay)
		}
		conflicting := input
		conflicting.DueOn = "2031-01-31"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.OpenBridgeTranche(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting tranche error = %v, want ErrIdempotencyConflict", err)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			tranche2, err = liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
				IdempotencyKey:  "tranche-2",
				FacilityID:      facility.ID,
				PoolID:          testPoolA,
				Currency:        "TRY",
				Scale:           2,
				PrincipalAmount: 60000,
				PolicyVersion:   "v2",
			})
			return err
		})
		if err != nil {
			t.Fatalf("open tranche 2: %v", err)
		}
		if tranche2.State != liquidity.BridgeTrancheStateAvailable || tranche2.PolicyVersion != "v2" {
			t.Errorf("tranche 2 = %+v", tranche2)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
				IdempotencyKey:  "tranche-over-cap",
				FacilityID:      facility.ID,
				PoolID:          testPoolA,
				Currency:        "TRY",
				Scale:           2,
				PrincipalAmount: 1,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeCapExceeded) {
			t.Fatalf("over-cap tranche error = %v, want ErrBridgeCapExceeded", err)
		}
		assertLiquidityCount(t, ctx, db, "over-cap idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeOpenBridgeTranche, "tranche-over-cap")

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
				IdempotencyKey:  "tranche-currency-mismatch",
				FacilityID:      facility.ID,
				PoolID:          testPoolA,
				Currency:        "USD",
				Scale:           2,
				PrincipalAmount: 1000,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrInvalidInput) {
			t.Fatalf("currency mismatch error = %v, want ErrInvalidInput", err)
		}

		if _, err := db.Exec(ctx, `
			UPDATE liquidity.bridge_facilities SET status = 'SUSPENDED' WHERE id = $1::uuid`, facility.ID); err != nil {
			t.Fatalf("suspend facility: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
				IdempotencyKey:  "tranche-suspended",
				FacilityID:      facility.ID,
				PoolID:          testPoolB,
				Currency:        "TRY",
				Scale:           2,
				PrincipalAmount: 1000,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeFacilityNotActive) {
			t.Fatalf("suspended facility error = %v, want ErrBridgeFacilityNotActive", err)
		}
		if _, err := db.Exec(ctx, `
			UPDATE liquidity.bridge_facilities SET status = 'ACTIVE' WHERE id = $1::uuid`, facility.ID); err != nil {
			t.Fatalf("reactivate facility: %v", err)
		}

		var loaded liquidity.BridgeTranche
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = liquidity.GetBridgeTranche(ctx, tx, tranche1.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get tranche: %v", err)
		}
		if loaded.ID != tranche1.ID || loaded.State != liquidity.BridgeTrancheStateAvailable {
			t.Errorf("loaded tranche = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.GetBridgeTranche(ctx, tx, testMissingUUID)
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeTrancheNotFound) {
			t.Fatalf("missing tranche error = %v, want ErrBridgeTrancheNotFound", err)
		}
	})

	t.Run("draw and repay tranches follow lifecycle and cap", func(t *testing.T) {
		drawInput := liquidity.DrawBridgeTrancheInput{
			IdempotencyKey: "draw-1",
			TrancheID:      tranche1.ID,
		}
		var drawn liquidity.BridgeTranche
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			drawn, err = liquidity.DrawBridgeTranche(ctx, tx, drawInput)
			return err
		})
		if err != nil {
			t.Fatalf("draw tranche: %v", err)
		}
		if drawn.State != liquidity.BridgeTrancheStateDrawn || drawn.OutstandingAmount != 40000 ||
			drawn.OpenedAt == nil || drawn.RepaidAt != nil ||
			drawn.ReasonCode != liquidity.ReasonCodeFundedByHybridBridge {
			t.Fatalf("drawn tranche = %+v", drawn)
		}
		var replay liquidity.BridgeTranche
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = liquidity.DrawBridgeTranche(ctx, tx, drawInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay draw: %v", err)
		}
		if !replay.Replayed || replay.ID != tranche1.ID || replay.OutstandingAmount != 40000 {
			t.Errorf("draw replay = %+v", replay)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.DrawBridgeTranche(ctx, tx, liquidity.DrawBridgeTrancheInput{
				IdempotencyKey: "draw-again",
				TrancheID:      tranche1.ID,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeTrancheNotAvailable) {
			t.Fatalf("second draw error = %v, want ErrBridgeTrancheNotAvailable", err)
		}

		repayBase := liquidity.RepayBridgeTrancheInput{
			IdempotencyKey: "repay-invalid",
			TrancheID:      tranche1.ID,
			Currency:       "TRY",
			Scale:          2,
			Amount:         1000,
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.RepayBridgeTranche(ctx, tx, liquidity.RepayBridgeTrancheInput{
				IdempotencyKey: "repay-over",
				TrancheID:      tranche1.ID,
				Currency:       "TRY",
				Scale:          2,
				Amount:         40001,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeOverpayment) {
			t.Fatalf("overpayment error = %v, want ErrBridgeOverpayment", err)
		}
		assertLiquidityCount(t, ctx, db, "overpayment idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			liquidity.ScopeRepayBridgeTranche, "repay-over")

		invalidCases := []struct {
			name   string
			mutate func(*liquidity.RepayBridgeTrancheInput)
			want   error
		}{
			{"zero amount", func(in *liquidity.RepayBridgeTrancheInput) { in.Amount = 0 }, liquidity.ErrInvalidInput},
			{"bad currency", func(in *liquidity.RepayBridgeTrancheInput) { in.Currency = "USD" }, liquidity.ErrInvalidInput},
			{"bad tranche", func(in *liquidity.RepayBridgeTrancheInput) { in.TrancheID = testMissingUUID }, liquidity.ErrBridgeTrancheNotFound},
			{"available tranche", func(in *liquidity.RepayBridgeTrancheInput) { in.TrancheID = tranche2.ID }, liquidity.ErrBridgeTrancheNotDrawn},
		}
		for i, tc := range invalidCases {
			in := repayBase
			in.IdempotencyKey = fmt.Sprintf("repay-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := liquidity.RepayBridgeTranche(ctx, tx, in)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
		}

		var partial liquidity.BridgeTranche
		repayPartial := liquidity.RepayBridgeTrancheInput{
			IdempotencyKey: "repay-1",
			TrancheID:      tranche1.ID,
			Currency:       "TRY",
			Scale:          2,
			Amount:         15000,
			PolicyVersion:  "v2",
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			partial, err = liquidity.RepayBridgeTranche(ctx, tx, repayPartial)
			return err
		})
		if err != nil {
			t.Fatalf("partial repayment: %v", err)
		}
		if partial.State != liquidity.BridgeTrancheStatePartiallyRepaid ||
			partial.OutstandingAmount != 25000 || partial.RepaidAt != nil ||
			partial.OpenedAt == nil || partial.PolicyVersion != "v2" ||
			partial.ReasonCode != liquidity.ReasonCodeBridgeRepayment {
			t.Fatalf("partially repaid tranche = %+v", partial)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = liquidity.RepayBridgeTranche(ctx, tx, repayPartial)
			return err
		})
		if err != nil {
			t.Fatalf("replay partial repayment: %v", err)
		}
		if !replay.Replayed || replay.OutstandingAmount != 25000 {
			t.Errorf("repayment replay = %+v", replay)
		}
		conflicting := repayPartial
		conflicting.Amount = 20000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.RepayBridgeTranche(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting repayment error = %v, want ErrIdempotencyConflict", err)
		}

		var repaid liquidity.BridgeTranche
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			repaid, err = liquidity.RepayBridgeTranche(ctx, tx, liquidity.RepayBridgeTrancheInput{
				IdempotencyKey: "repay-2",
				TrancheID:      tranche1.ID,
				Currency:       "TRY",
				Scale:          2,
				Amount:         25000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("final repayment: %v", err)
		}
		if repaid.State != liquidity.BridgeTrancheStateRepaid || repaid.OutstandingAmount != 0 ||
			repaid.RepaidAt == nil || repaid.PolicyVersion != "v2" {
			t.Fatalf("repaid tranche = %+v", repaid)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.RepayBridgeTranche(ctx, tx, liquidity.RepayBridgeTrancheInput{
				IdempotencyKey: "repay-after-repaid",
				TrancheID:      tranche1.ID,
				Currency:       "TRY",
				Scale:          2,
				Amount:         1,
			})
			return err
		})
		if !errors.Is(err, liquidity.ErrBridgeTrancheNotDrawn) {
			t.Fatalf("repay repaid tranche error = %v, want ErrBridgeTrancheNotDrawn", err)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
				IdempotencyKey:  "tranche-3",
				FacilityID:      facility.ID,
				PoolID:          testPoolA,
				Currency:        "TRY",
				Scale:           2,
				PrincipalAmount: 40000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("open tranche after repayment freed cap: %v", err)
		}
		var position liquidity.LiquidityPosition
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			position, err = liquidity.GetLiquidityPosition(ctx, tx, testPoolA)
			return err
		})
		if err != nil {
			t.Fatalf("get pool A position: %v", err)
		}
		if position.Reserve != nil || len(position.BridgeTranches) != 3 {
			t.Errorf("pool A position = %+v, want 3 tranches and no reserve", position)
		}
		used := 0
		for _, tranche := range position.BridgeTranches {
			if tranche.PoolID != testPoolA {
				t.Errorf("position tranche pool = %s, want %s", tranche.PoolID, testPoolA)
			}
			used++
		}
		if used != 3 {
			t.Errorf("position tranches = %d, want 3", used)
		}
	})
}

func TestSlipEvents(t *testing.T) {
	db, _ := openLiquidityTestPool(t)
	ctx := context.Background()

	input := liquidity.RecordSlipInput{
		IdempotencyKey: "slip-1",
		AllocationID:   testAllocationA,
		PoolID:         testPoolA,
		QuotaID:        testQuotaA,
		FromPeriod:     3,
		ToPeriod:       5,
		Currency:       "TRY",
		Scale:          2,
		SlippedAmount:  7500,
		PolicyVersion:  "v1",
	}
	var event liquidity.SlipEvent
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		event, err = liquidity.RecordSlip(ctx, tx, input)
		return err
	})
	if err != nil {
		t.Fatalf("record slip: %v", err)
	}
	if event.ID == "" || event.AllocationID != testAllocationA || event.PoolID != testPoolA ||
		event.QuotaID != testQuotaA || event.FromPeriod != 3 || event.ToPeriod != 5 ||
		event.SlippedAmount != 7500 || event.Currency != "TRY" || event.Scale != 2 ||
		event.ReasonCode != liquidity.ReasonCodeSlippedRescheduled ||
		event.PolicyVersion != "v1" || event.CreatedAt.IsZero() {
		t.Fatalf("slip event = %+v", event)
	}
	var replay liquidity.SlipEvent
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replay, err = liquidity.RecordSlip(ctx, tx, input)
		return err
	})
	if err != nil {
		t.Fatalf("replay slip: %v", err)
	}
	if !replay.Replayed || replay.ID != event.ID {
		t.Errorf("slip replay = %+v", replay)
	}
	assertLiquidityCount(t, ctx, db, "slip events", 1,
		`SELECT count(*) FROM liquidity.slip_events WHERE allocation_id = $1::uuid`, testAllocationA)
	assertLiquidityCount(t, ctx, db, "slip idempotency rows", 1,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		liquidity.ScopeRecordSlip, input.IdempotencyKey)

	conflicting := input
	conflicting.ToPeriod = 6
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.RecordSlip(ctx, tx, conflicting)
		return err
	})
	if !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting slip error = %v, want ErrIdempotencyConflict", err)
	}

	base := liquidity.RecordSlipInput{
		IdempotencyKey: "slip-invalid",
		AllocationID:   testAllocationA,
		PoolID:         testPoolA,
		QuotaID:        testQuotaA,
		FromPeriod:     1,
		ToPeriod:       2,
		Currency:       "TRY",
		Scale:          2,
		SlippedAmount:  100,
		PolicyVersion:  "v1",
	}
	cases := []struct {
		name   string
		mutate func(*liquidity.RecordSlipInput)
		want   error
	}{
		{"invalid allocation", func(in *liquidity.RecordSlipInput) { in.AllocationID = "bad" }, liquidity.ErrInvalidInput},
		{"invalid pool", func(in *liquidity.RecordSlipInput) { in.PoolID = "bad" }, liquidity.ErrInvalidInput},
		{"invalid quota", func(in *liquidity.RecordSlipInput) { in.QuotaID = "bad" }, liquidity.ErrInvalidInput},
		{"zero from period", func(in *liquidity.RecordSlipInput) { in.FromPeriod = 0 }, liquidity.ErrInvalidSlip},
		{"same to period", func(in *liquidity.RecordSlipInput) { in.ToPeriod = in.FromPeriod }, liquidity.ErrInvalidSlip},
		{"negative amount", func(in *liquidity.RecordSlipInput) { in.SlippedAmount = -1 }, liquidity.ErrInvalidSlip},
		{"bad currency", func(in *liquidity.RecordSlipInput) { in.Currency = "try" }, liquidity.ErrInvalidSlip},
		{"missing policy", func(in *liquidity.RecordSlipInput) { in.PolicyVersion = "" }, liquidity.ErrInvalidSlip},
		{"missing key", func(in *liquidity.RecordSlipInput) { in.IdempotencyKey = "" }, liquidity.ErrInvalidInput},
	}
	for i, tc := range cases {
		in := base
		in.IdempotencyKey = fmt.Sprintf("slip-invalid-%d", i)
		tc.mutate(&in)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := liquidity.RecordSlip(ctx, tx, in)
			return err
		})
		if !errors.Is(err, tc.want) {
			t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}
	assertLiquidityCount(t, ctx, db, "invalid slip idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'slip-invalid-%'`,
		liquidity.ScopeRecordSlip)

	_, err = db.Exec(ctx, `UPDATE liquidity.slip_events SET reason_code = 'CHANGED' WHERE id = $1::uuid`, event.ID)
	requireLiquidityPgCode(t, err, "55000")
	_, err = db.Exec(ctx, `DELETE FROM liquidity.slip_events WHERE id = $1::uuid`, event.ID)
	requireLiquidityPgCode(t, err, "55000")
}

func openLiquidityTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()

	dsn := os.Getenv("TRANCHE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skipf("TRANCHE_TEST_DATABASE_URL is not set; skipping PostgreSQL integration tests")
	}
	ctx := context.Background()

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create admin pool: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping admin pool: %v", err)
	}

	dbName := fmt.Sprintf("tranche_liquidity_test_%d", time.Now().UnixNano())
	quotedDB := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quotedDB); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName); err != nil {
			t.Errorf("terminate test database connections: %v", err)
			return
		}
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDB); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Ping(ctx); err != nil {
		t.Fatalf("ping test pool: %v", err)
	}
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db, adminPool
}

func assertLiquidityCount(t *testing.T, ctx context.Context, db *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}

func requireLiquidityPgCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want PostgreSQL error code %s", err, code)
	}
	if pgErr.Code != code {
		t.Fatalf("PostgreSQL error code = %s (%s), want %s", pgErr.Code, pgErr.Message, code)
	}
}
