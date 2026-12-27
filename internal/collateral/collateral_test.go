package collateral_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

const (
	testQuotaA      = "11111111-0000-0000-0000-000000000001"
	testQuotaB      = "11111111-0000-0000-0000-000000000002"
	testParticipant = "22222222-0000-0000-0000-000000000001"
	testPoolA       = "33333333-0000-0000-0000-000000000001"
	testBranchA     = "44444444-0000-0000-0000-000000000001"
	testMissingUUID = "00000000-0000-0000-0000-000000000000"
)

func TestCollateralStateTransitions(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{collateral.StateNone, collateral.StatePendingAppraisal, true},
		{collateral.StatePendingAppraisal, collateral.StatePledged, true},
		{collateral.StatePledged, collateral.StateReleased, true},
		{collateral.StatePledged, collateral.StateDefaultTriggered, true},
		{collateral.StateDefaultTriggered, collateral.StateEnforcement, true},
		{collateral.StateEnforcement, collateral.StateLiquidated, true},
		{collateral.StatePendingAppraisal, collateral.StateReleased, false},
		{collateral.StatePledged, collateral.StateLiquidated, false},
		{collateral.StateReleased, collateral.StatePledged, false},
		{collateral.StateLiquidated, collateral.StateEnforcement, false},
		{"UNKNOWN", collateral.StatePledged, false},
	}
	for _, tc := range cases {
		if got := collateral.CanTransitionCollateralState(tc.from, tc.to); got != tc.want {
			t.Errorf("collateral transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCollateralAndValuation(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	createInput := collateral.CreateCollateralInput{
		IdempotencyKey: "collateral-1",
		QuotaID:        testQuotaA,
		ParticipantID:  testParticipant,
		CollateralType: "VEHICLE",
		Description:    "Vehicle pledge",
		Currency:       "TRY",
		Scale:          2,
		AppraisedValue: 10000,
		PolicyVersion:  "v1",
		BranchID:       testBranchA,
	}
	var first collateral.Collateral
	t.Run("create collateral, replay, and conflict", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			first, err = collateral.CreateCollateral(ctx, tx, createInput)
			return err
		})
		if err != nil {
			t.Fatalf("create collateral: %v", err)
		}
		if first.ID == "" || first.QuotaID != testQuotaA || first.ParticipantID != testParticipant ||
			first.CollateralType != "VEHICLE" || first.Description != "Vehicle pledge" ||
			first.AppraisedValue != 10000 || first.Currency != "TRY" || first.Scale != 2 ||
			first.State != collateral.StatePledged || first.PolicyVersion != "v1" ||
			first.BranchID != testBranchA || first.Replayed {
			t.Fatalf("collateral = %+v", first)
		}
		var replay collateral.Collateral
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.CreateCollateral(ctx, tx, createInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay collateral: %v", err)
		}
		if !replay.Replayed || replay.ID != first.ID {
			t.Errorf("collateral replay = %+v", replay)
		}
		assertCollateralCount(t, ctx, db, "collaterals", 1,
			`SELECT count(*) FROM collateral.collaterals WHERE quota_id = $1::uuid`, testQuotaA)
		assertCollateralCount(t, ctx, db, "create collateral idempotency", 1,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeCreateCollateral, createInput.IdempotencyKey)

		conflicting := createInput
		conflicting.AppraisedValue = 12000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateCollateral(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting collateral error = %v, want ErrIdempotencyConflict", err)
		}

		var loaded collateral.GetCollateralResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = collateral.GetCollateral(ctx, tx, first.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get collateral: %v", err)
		}
		if loaded.Collateral.ID != first.ID || len(loaded.Valuations) != 0 {
			t.Errorf("loaded collateral = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.GetCollateral(ctx, tx, testMissingUUID)
			return err
		})
		if !errors.Is(err, collateral.ErrCollateralNotFound) {
			t.Fatalf("missing collateral error = %v, want ErrCollateralNotFound", err)
		}
	})

	t.Run("pending appraisal promotes to pledged with positive valuation", func(t *testing.T) {
		var zero collateral.Collateral
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			zero, err = collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
				IdempotencyKey: "collateral-zero",
				QuotaID:        testQuotaB,
				ParticipantID:  testParticipant,
				CollateralType: "PROPERTY",
				Currency:       "TRY",
				Scale:          2,
				PolicyVersion:  "v1",
			})
			return err
		})
		if err != nil {
			t.Fatalf("create zero collateral: %v", err)
		}
		if zero.State != collateral.StatePendingAppraisal || zero.AppraisedValue != 0 {
			t.Fatalf("zero collateral = %+v", zero)
		}

		valuedAt := time.Date(2030, 1, 10, 12, 0, 0, 0, time.UTC)
		valInput := collateral.RecordValuationInput{
			IdempotencyKey: "valuation-1",
			CollateralID:   zero.ID,
			Currency:       "TRY",
			Scale:          2,
			AppraisedValue: 8000,
			Source:         "appraiser-a",
			ValuedAt:       valuedAt,
		}
		var valuation collateral.CollateralValuation
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			valuation, err = collateral.RecordValuation(ctx, tx, valInput)
			return err
		})
		if err != nil {
			t.Fatalf("record valuation: %v", err)
		}
		if valuation.ID == "" || valuation.CollateralID != zero.ID ||
			valuation.AppraisedValue != 8000 || valuation.Currency != "TRY" ||
			valuation.Scale != 2 || valuation.Source != "appraiser-a" ||
			!valuation.ValuedAt.Equal(valuedAt) {
			t.Fatalf("valuation = %+v", valuation)
		}
		var replay collateral.CollateralValuation
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.RecordValuation(ctx, tx, valInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay valuation: %v", err)
		}
		if !replay.Replayed || replay.ID != valuation.ID {
			t.Errorf("valuation replay = %+v", replay)
		}
		conflicting := valInput
		conflicting.AppraisedValue = 9000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordValuation(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting valuation error = %v, want ErrIdempotencyConflict", err)
		}

		var loaded collateral.GetCollateralResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = collateral.GetCollateral(ctx, tx, zero.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get collateral after valuation: %v", err)
		}
		if loaded.Collateral.State != collateral.StatePledged ||
			loaded.Collateral.AppraisedValue != 8000 ||
			len(loaded.Valuations) != 1 || loaded.Valuations[0].ID != valuation.ID {
			t.Errorf("valued collateral = %+v", loaded)
		}

		secondAt := time.Date(2030, 2, 10, 12, 0, 0, 0, time.UTC)
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordValuation(ctx, tx, collateral.RecordValuationInput{
				IdempotencyKey: "valuation-2",
				CollateralID:   zero.ID,
				Currency:       "TRY",
				Scale:          2,
				AppraisedValue: 12000,
				Source:         "appraiser-b",
				ValuedAt:       secondAt,
			})
			return err
		})
		if err != nil {
			t.Fatalf("second valuation: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = collateral.GetCollateral(ctx, tx, zero.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get collateral after second valuation: %v", err)
		}
		if loaded.Collateral.State != collateral.StatePledged ||
			loaded.Collateral.AppraisedValue != 12000 ||
			len(loaded.Valuations) != 2 ||
			loaded.Valuations[0].ID != valuation.ID ||
			!loaded.Valuations[1].ValuedAt.Equal(secondAt) {
			t.Errorf("revalued collateral = %+v", loaded)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordValuation(ctx, tx, collateral.RecordValuationInput{
				IdempotencyKey: "valuation-currency-mismatch",
				CollateralID:   zero.ID,
				Currency:       "USD",
				Scale:          2,
				AppraisedValue: 13000,
				Source:         "appraiser-c",
				ValuedAt:       time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC),
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidInput) {
			t.Fatalf("currency mismatch valuation error = %v, want ErrInvalidInput", err)
		}
		assertCollateralCount(t, ctx, db, "mismatched valuation idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeRecordValuation, "valuation-currency-mismatch")

		_, err = db.Exec(ctx, `
			UPDATE collateral.valuations SET source = 'changed' WHERE id = $1::uuid`, valuation.ID)
		requireCollateralPgCode(t, err, "55000")
		_, err = db.Exec(ctx, `
			DELETE FROM collateral.valuations WHERE id = $1::uuid`, valuation.ID)
		requireCollateralPgCode(t, err, "55000")
	})

	t.Run("release collateral and reject later valuation", func(t *testing.T) {
		var released collateral.Collateral
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			released, err = collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "release-collateral-1",
				CollateralID:   first.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("release collateral: %v", err)
		}
		if released.State != collateral.StateReleased || released.ID != first.ID {
			t.Fatalf("released collateral = %+v", released)
		}
		var replay collateral.Collateral
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "release-collateral-1",
				CollateralID:   first.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("replay release collateral: %v", err)
		}
		if !replay.Replayed || replay.State != collateral.StateReleased {
			t.Errorf("release replay = %+v", replay)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "release-collateral-again",
				CollateralID:   first.ID,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("second release error = %v, want ErrInvalidTransition", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordValuation(ctx, tx, collateral.RecordValuationInput{
				IdempotencyKey: "valuation-after-release",
				CollateralID:   first.ID,
				Currency:       "TRY",
				Scale:          2,
				AppraisedValue: 11000,
				Source:         "appraiser-a",
				ValuedAt:       time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC),
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("valuation after release error = %v, want ErrInvalidTransition", err)
		}
	})

	t.Run("create collateral validation errors", func(t *testing.T) {
		base := collateral.CreateCollateralInput{
			IdempotencyKey: "collateral-invalid",
			QuotaID:        testQuotaA,
			ParticipantID:  testParticipant,
			CollateralType: "CASH",
			Currency:       "TRY",
			Scale:          2,
			AppraisedValue: 1000,
			PolicyVersion:  "v1",
		}
		invalidQuota := "11111111-0000-0000-0000-000000000009"
		cases := []struct {
			name   string
			mutate func(*collateral.CreateCollateralInput)
		}{
			{"invalid quota", func(in *collateral.CreateCollateralInput) { in.QuotaID = "bad" }},
			{"invalid participant", func(in *collateral.CreateCollateralInput) { in.ParticipantID = "bad" }},
			{"invalid branch", func(in *collateral.CreateCollateralInput) { in.BranchID = "bad" }},
			{"empty type", func(in *collateral.CreateCollateralInput) { in.CollateralType = "" }},
			{"bad currency", func(in *collateral.CreateCollateralInput) { in.Currency = "try" }},
			{"bad scale", func(in *collateral.CreateCollateralInput) { in.Scale = 10 }},
			{"negative value", func(in *collateral.CreateCollateralInput) { in.AppraisedValue = -1 }},
			{"missing policy", func(in *collateral.CreateCollateralInput) { in.PolicyVersion = "" }},
			{"missing key", func(in *collateral.CreateCollateralInput) { in.IdempotencyKey = "" }},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("collateral-invalid-%d", i)
			in.QuotaID = invalidQuota
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := collateral.CreateCollateral(ctx, tx, in)
				return err
			})
			if !errors.Is(err, collateral.ErrInvalidInput) {
				t.Errorf("%s error = %v, want ErrInvalidInput", tc.name, err)
			}
		}
		assertCollateralCount(t, ctx, db, "invalid collateral idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'collateral-invalid-%'`,
			collateral.ScopeCreateCollateral)
		assertCollateralCount(t, ctx, db, "invalid quota collaterals", 0,
			`SELECT count(*) FROM collateral.collaterals WHERE quota_id = $1::uuid`, invalidQuota)
	})
}

func TestLiensAndRelease(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	var pledged collateral.Collateral
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		pledged, err = collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
			IdempotencyKey: "lien-collateral-1",
			QuotaID:        testQuotaA,
			ParticipantID:  testParticipant,
			CollateralType: "PROPERTY",
			Currency:       "TRY",
			Scale:          2,
			AppraisedValue: 10000,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("create pledged collateral: %v", err)
	}

	var lien1, lien2 collateral.Lien
	t.Run("create liens enforce value and active priority", func(t *testing.T) {
		lienInput := collateral.CreateLienInput{
			IdempotencyKey: "lien-1",
			CollateralID:   pledged.ID,
			PoolID:         testPoolA,
			Priority:       1,
			Amount:         4000,
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			lien1, err = collateral.CreateLien(ctx, tx, lienInput)
			return err
		})
		if err != nil {
			t.Fatalf("create lien 1: %v", err)
		}
		if lien1.ID == "" || lien1.CollateralID != pledged.ID || lien1.PoolID != testPoolA ||
			lien1.Priority != 1 || lien1.Amount != 4000 || lien1.Currency != "TRY" ||
			lien1.Scale != 2 || lien1.Status != collateral.LienStatusActive ||
			lien1.ReleasedAt != nil {
			t.Fatalf("lien 1 = %+v", lien1)
		}
		var replay collateral.Lien
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.CreateLien(ctx, tx, lienInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay lien 1: %v", err)
		}
		if !replay.Replayed || replay.ID != lien1.ID {
			t.Errorf("lien replay = %+v", replay)
		}
		conflicting := lienInput
		conflicting.Amount = 5000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting lien error = %v, want ErrIdempotencyConflict", err)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-priority-dup",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       1,
				Amount:         100,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrLienPriorityExists) {
			t.Fatalf("duplicate priority error = %v, want ErrLienPriorityExists", err)
		}
		assertCollateralCount(t, ctx, db, "duplicate priority idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeCreateLien, "lien-priority-dup")

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-over-value",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       2,
				Amount:         6001,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrLienExceedsValue) {
			t.Fatalf("over-value lien error = %v, want ErrLienExceedsValue", err)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			lien2, err = collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-2",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       2,
				Amount:         6000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("create lien 2: %v", err)
		}
		if lien2.Priority != 2 || lien2.Amount != 6000 {
			t.Errorf("lien 2 = %+v", lien2)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-third-over",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       3,
				Amount:         1,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrLienExceedsValue) {
			t.Fatalf("third lien error = %v, want ErrLienExceedsValue", err)
		}

		var liens []collateral.Lien
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			liens, err = collateral.ListLiens(ctx, tx, pledged.ID)
			return err
		})
		if err != nil {
			t.Fatalf("list liens: %v", err)
		}
		if len(liens) != 2 || liens[0].ID != lien1.ID || liens[1].ID != lien2.ID {
			t.Errorf("liens = %+v, want lien 1 then lien 2", liens)
		}
		var loaded collateral.Lien
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = collateral.GetLien(ctx, tx, lien1.ID)
			return err
		})
		if err != nil || loaded.ID != lien1.ID {
			t.Errorf("get lien = %+v, err=%v", loaded, err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.GetLien(ctx, tx, testMissingUUID)
			return err
		})
		if !errors.Is(err, collateral.ErrLienNotFound) {
			t.Fatalf("missing lien error = %v, want ErrLienNotFound", err)
		}
	})

	t.Run("release liens and collateral", func(t *testing.T) {
		var released collateral.Lien
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			released, err = collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
				IdempotencyKey: "release-lien-1",
				LienID:         lien1.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("release lien 1: %v", err)
		}
		if released.Status != collateral.LienStatusReleased || released.ReleasedAt == nil {
			t.Fatalf("released lien = %+v", released)
		}
		var replay collateral.Lien
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
				IdempotencyKey: "release-lien-1",
				LienID:         lien1.ID,
			})
			return err
		})
		if err != nil || !replay.Replayed || replay.Status != collateral.LienStatusReleased {
			t.Errorf("release lien replay = %+v, err=%v", replay, err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
				IdempotencyKey: "release-lien-again",
				LienID:         lien1.ID,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("second release lien error = %v, want ErrInvalidTransition", err)
		}

		var reused collateral.Lien
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			reused, err = collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-3",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       1,
				Amount:         4000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("create lien reusing released priority: %v", err)
		}
		if reused.Priority != 1 || reused.Amount != 4000 {
			t.Errorf("reused priority lien = %+v", reused)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "release-collateral-active-liens",
				CollateralID:   pledged.ID,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrActiveLiens) {
			t.Fatalf("release collateral with active liens error = %v, want ErrActiveLiens", err)
		}
		assertCollateralCount(t, ctx, db, "blocked release idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeReleaseCollateral, "release-collateral-active-liens")

		for _, lienID := range []string{lien2.ID, reused.ID} {
			err = database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
					IdempotencyKey: "release-" + lienID,
					LienID:         lienID,
				})
				return err
			})
			if err != nil {
				t.Fatalf("release lien %s: %v", lienID, err)
			}
		}
		var releasedCollateral collateral.Collateral
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			releasedCollateral, err = collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "release-collateral-pledged",
				CollateralID:   pledged.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("release collateral: %v", err)
		}
		if releasedCollateral.State != collateral.StateReleased {
			t.Fatalf("released collateral = %+v", releasedCollateral)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-after-release",
				CollateralID:   pledged.ID,
				PoolID:         testPoolA,
				Priority:       1,
				Amount:         100,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("lien after release error = %v, want ErrInvalidTransition", err)
		}
	})

	t.Run("lien validation and edge cases", func(t *testing.T) {
		var pending collateral.Collateral
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			pending, err = collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
				IdempotencyKey: "lien-pending-collateral",
				QuotaID:        testQuotaB,
				ParticipantID:  testParticipant,
				CollateralType: "CASH",
				Currency:       "TRY",
				Scale:          2,
				AppraisedValue: 0,
				PolicyVersion:  "v1",
			})
			return err
		})
		if err != nil {
			t.Fatalf("create pending collateral: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-pending",
				CollateralID:   pending.ID,
				PoolID:         testPoolA,
				Priority:       1,
				Amount:         100,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("lien on pending collateral error = %v, want ErrInvalidTransition", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
				IdempotencyKey: "lien-missing-collateral",
				CollateralID:   testMissingUUID,
				PoolID:         testPoolA,
				Priority:       1,
				Amount:         100,
			})
			return err
		})
		if !errors.Is(err, collateral.ErrCollateralNotFound) {
			t.Fatalf("lien on missing collateral error = %v, want ErrCollateralNotFound", err)
		}

		base := collateral.CreateLienInput{
			IdempotencyKey: "lien-invalid",
			CollateralID:   pending.ID,
			PoolID:         testPoolA,
			Priority:       1,
			Amount:         100,
		}
		cases := []struct {
			name   string
			mutate func(*collateral.CreateLienInput)
		}{
			{"invalid collateral", func(in *collateral.CreateLienInput) { in.CollateralID = "bad" }},
			{"invalid pool", func(in *collateral.CreateLienInput) { in.PoolID = "bad" }},
			{"zero priority", func(in *collateral.CreateLienInput) { in.Priority = 0 }},
			{"zero amount", func(in *collateral.CreateLienInput) { in.Amount = 0 }},
			{"missing key", func(in *collateral.CreateLienInput) { in.IdempotencyKey = "" }},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("lien-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := collateral.CreateLien(ctx, tx, in)
				return err
			})
			if !errors.Is(err, collateral.ErrInvalidInput) {
				t.Errorf("%s error = %v, want ErrInvalidInput", tc.name, err)
			}
		}
		assertCollateralCount(t, ctx, db, "invalid lien idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'lien-invalid-%'`,
			collateral.ScopeCreateLien)

		var listed []collateral.Collateral
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			listed, err = collateral.ListCollateralsByQuota(ctx, tx, testQuotaB)
			return err
		})
		if err != nil {
			t.Fatalf("list collaterals by quota: %v", err)
		}
		if len(listed) != 1 || listed[0].ID != pending.ID {
			t.Errorf("listed collaterals = %+v, want pending collateral", listed)
		}
	})
}

func TestValuationRejectsStaleAndBelowLiens(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	collateralID, _ := createDefaultTestCollateral(t, ctx, db, testQuotaA, 10000, 6000)
	record := func(key string, amount int64, valuedAt time.Time) error {
		return database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordValuation(ctx, tx, collateral.RecordValuationInput{
				IdempotencyKey: key,
				CollateralID:   collateralID,
				Currency:       "TRY",
				Scale:          2,
				AppraisedValue: amount,
				Source:         "appraiser-a",
				ValuedAt:       valuedAt,
			})
			return err
		})
	}

	latest := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
	if err := record("valuation-latest", 9000, latest); err != nil {
		t.Fatalf("record latest valuation: %v", err)
	}

	stale := latest.Add(-24 * time.Hour)
	if err := record("valuation-stale", 9000, stale); !errors.Is(err, collateral.ErrInvalidInput) {
		t.Fatalf("stale valuation error = %v, want ErrInvalidInput", err)
	}
	assertCollateralCount(t, ctx, db, "stale valuation idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		collateral.ScopeRecordValuation, "valuation-stale")

	newer := latest.Add(24 * time.Hour)
	if err := record("valuation-below-liens", 5999, newer); !errors.Is(err, collateral.ErrLienExceedsValue) {
		t.Fatalf("below-lien valuation error = %v, want ErrLienExceedsValue", err)
	}
	assertCollateralCount(t, ctx, db, "below-lien valuation idempotency rows", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		collateral.ScopeRecordValuation, "valuation-below-liens")

	if err := record("valuation-at-liens", 6000, newer); err != nil {
		t.Fatalf("valuation equal to active liens: %v", err)
	}
	loaded := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
	if loaded.AppraisedValue != 6000 {
		t.Errorf("collateral appraised value = %d, want 6000", loaded.AppraisedValue)
	}
}

func TestReleasesBlockedByOpenDefault(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	collateralID, lienID := createDefaultTestCollateral(t, ctx, db, testQuotaA, 10000, 4000)
	var opened collateral.Default
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		opened, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
			IdempotencyKey: "release-default-open",
			QuotaID:        testQuotaA,
			CollateralID:   collateralID,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   1000,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("open default: %v", err)
	}

	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
			IdempotencyKey: "release-lien-open-default",
			LienID:         lienID,
		})
		return err
	})
	if !errors.Is(err, collateral.ErrCollateralBlocked) {
		t.Fatalf("release lien during default error = %v, want ErrCollateralBlocked", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "release-collateral-open-default",
			CollateralID:   collateralID,
		})
		return err
	})
	if !errors.Is(err, collateral.ErrCollateralBlocked) {
		t.Fatalf("release collateral during default error = %v, want ErrCollateralBlocked", err)
	}
	if lien := mustGetDefaultTestLien(t, ctx, db, lienID); lien.Status != collateral.LienStatusActive {
		t.Errorf("lien during default = %+v, want ACTIVE", lien)
	}
	if item := mustGetDefaultTestCollateral(t, ctx, db, collateralID); item.State != collateral.StateDefaultTriggered {
		t.Errorf("collateral during default = %+v, want DEFAULT_TRIGGERED", item)
	}

	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
			IdempotencyKey: "release-default-resolve",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
			IdempotencyKey: "release-lien-after-default",
			LienID:         lienID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("release lien after default resolved: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "release-collateral-after-default",
			CollateralID:   collateralID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("release collateral after default resolved: %v", err)
	}

	otherCollateralID, _ := createDefaultTestCollateral(t, ctx, db, testQuotaB, 8000, 0)
	var quotaDefault collateral.Default
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		quotaDefault, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
			IdempotencyKey: "release-quota-default-open",
			QuotaID:        testQuotaB,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   500,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("open quota default: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "release-collateral-quota-default",
			CollateralID:   otherCollateralID,
		})
		return err
	})
	if !errors.Is(err, collateral.ErrCollateralBlocked) {
		t.Fatalf("release pledged collateral with quota default error = %v, want ErrCollateralBlocked", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
			IdempotencyKey: "release-quota-default-resolve",
			DefaultID:      quotaDefault.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		})
		return err
	}); err != nil {
		t.Fatalf("resolve quota default: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "release-collateral-quota-default-resolved",
			CollateralID:   otherCollateralID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("release collateral after quota default resolved: %v", err)
	}
}

func openCollateralTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	db, adminPool := testutil.OpenTestDB(t, "tranche_collateral_test_")
	ctx := context.Background()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db, adminPool
}

func assertCollateralCount(t *testing.T, ctx context.Context, db *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}

func requireCollateralPgCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want PostgreSQL error code %s", err, code)
	}
	if pgErr.Code != code {
		t.Fatalf("PostgreSQL error code = %s (%s), want %s", pgErr.Code, pgErr.Message, code)
	}
}
