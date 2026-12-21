package collateral_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

func TestDefaultStateTransitions(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{collateral.DefaultStateOpen, collateral.DefaultStateNotice, true},
		{collateral.DefaultStateOpen, collateral.DefaultStateRestructured, true},
		{collateral.DefaultStateOpen, collateral.DefaultStateResolved, true},
		{collateral.DefaultStateOpen, collateral.DefaultStateEnforcement, false},
		{collateral.DefaultStateNotice, collateral.DefaultStateRestructured, true},
		{collateral.DefaultStateNotice, collateral.DefaultStateEnforcement, true},
		{collateral.DefaultStateNotice, collateral.DefaultStateResolved, true},
		{collateral.DefaultStateRestructured, collateral.DefaultStateEnforcement, true},
		{collateral.DefaultStateRestructured, collateral.DefaultStateResolved, true},
		{collateral.DefaultStateEnforcement, collateral.DefaultStateLiquidated, true},
		{collateral.DefaultStateEnforcement, collateral.DefaultStateResolved, true},
		{collateral.DefaultStateLiquidated, collateral.DefaultStateResolved, true},
		{collateral.DefaultStateLiquidated, collateral.DefaultStateEnforcement, false},
		{collateral.DefaultStateResolved, collateral.DefaultStateOpen, false},
		{"UNKNOWN", collateral.DefaultStateOpen, false},
	}
	for _, tc := range cases {
		if got := collateral.CanTransitionDefaultState(tc.from, tc.to); got != tc.want {
			t.Errorf("default transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestDefaultEscalationToLiquidation(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	collateralID, lienID := createDefaultTestCollateral(t, ctx, db, testQuotaA, 10000, 4000)
	input := collateral.OpenDefaultInput{
		IdempotencyKey: "default-1",
		QuotaID:        testQuotaA,
		CollateralID:   collateralID,
		Currency:       "TRY",
		Scale:          2,
		MissedAmount:   2500,
		PolicyVersion:  "v1",
	}

	var opened collateral.Default
	t.Run("open default, replay, conflict, and one open default per quota", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			opened, err = collateral.OpenDefault(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("open default: %v", err)
		}
		if opened.ID == "" || opened.QuotaID != testQuotaA || opened.CollateralID != collateralID ||
			opened.State != collateral.DefaultStateOpen || opened.MissedAmount != 2500 ||
			opened.Currency != "TRY" || opened.Scale != 2 ||
			opened.PolicyVersion != "v1" || opened.ReasonCode != collateral.ReasonCodeCollateralDefault ||
			opened.OpenedAt.IsZero() || opened.ResolvedAt != nil || len(opened.Actions) != 0 {
			t.Fatalf("opened default = %+v", opened)
		}
		var replay collateral.Default
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.OpenDefault(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay default: %v", err)
		}
		if !replay.Replayed || replay.ID != opened.ID {
			t.Errorf("default replay = %+v", replay)
		}
		conflicting := input
		conflicting.MissedAmount = 3000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.OpenDefault(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting default error = %v, want ErrIdempotencyConflict", err)
		}

		duplicate := input
		duplicate.IdempotencyKey = "default-duplicate"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.OpenDefault(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, collateral.ErrDefaultInProgress) {
			t.Fatalf("duplicate open default error = %v, want ErrDefaultInProgress", err)
		}
		assertCollateralCount(t, ctx, db, "duplicate default idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeOpenDefault, duplicate.IdempotencyKey)

		loaded := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
		if loaded.State != collateral.StateDefaultTriggered {
			t.Errorf("collateral after opening default = %+v, want DEFAULT_TRIGGERED", loaded)
		}
	})

	t.Run("default actions advance states and preserve audit trail", func(t *testing.T) {
		t1 := time.Date(2030, 5, 1, 9, 0, 0, 0, time.UTC)
		notice, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-notice",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeNotice,
			Note:           "first notice",
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
			PerformedAt:    &t1,
		})
		if err != nil {
			t.Fatalf("record notice action: %v", err)
		}
		if notice.Status != collateral.ActionStatusDone ||
			notice.ActionType != collateral.ActionTypeNotice ||
			notice.ReasonCode != collateral.ReasonCodeDefaultEscalation ||
			notice.PolicyVersion != "v1" || notice.ActorRef != "ops-1" ||
			notice.Note != "first notice" || notice.PerformedAt == nil ||
			!notice.PerformedAt.Equal(t1) {
			t.Fatalf("notice action = %+v", notice)
		}
		var replay collateral.DefaultAction
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
				IdempotencyKey: "action-notice",
				DefaultID:      opened.ID,
				ActionType:     collateral.ActionTypeNotice,
				Note:           "first notice",
				ActorRef:       "ops-1",
				PolicyVersion:  "v1",
				PerformedAt:    &t1,
			})
			return err
		})
		if err != nil {
			t.Fatalf("replay notice action: %v", err)
		}
		if !replay.Replayed || replay.ID != notice.ID {
			t.Errorf("notice replay = %+v", replay)
		}
		conflicting := collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-notice",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeNotice,
			Note:           "first notice",
			ActorRef:       "ops-2",
			PolicyVersion:  "v1",
			PerformedAt:    &t1,
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordDefaultAction(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting action error = %v, want ErrIdempotencyConflict", err)
		}
		loaded := mustGetDefaultTest(t, ctx, db, opened.ID)
		if loaded.State != collateral.DefaultStateNotice || len(loaded.Actions) != 1 {
			t.Fatalf("default after notice = %+v", loaded)
		}

		duplicateNotice := collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-notice-duplicate",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeNotice,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordDefaultAction(ctx, tx, duplicateNotice)
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("duplicate notice error = %v, want ErrInvalidTransition", err)
		}
		assertCollateralCount(t, ctx, db, "duplicate notice idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeRecordDefaultAction, duplicateNotice.IdempotencyKey)

		revaluation, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-revaluation",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeRevaluation,
			ActorRef:       "appraiser-1",
			PolicyVersion:  "v1",
		})
		if err != nil {
			t.Fatalf("record revaluation action: %v", err)
		}
		if revaluation.ReasonCode != collateral.ReasonCodeDefaultEscalation ||
			revaluation.PerformedAt == nil {
			t.Errorf("revaluation action = %+v", revaluation)
		}
		if loaded := mustGetDefaultTest(t, ctx, db, opened.ID); loaded.State != collateral.DefaultStateNotice {
			t.Errorf("default after revaluation = %+v, want NOTICE", loaded)
		}

		_, err = recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-lien-hardening",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeLienHardening,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		})
		if err != nil {
			t.Fatalf("record lien hardening action: %v", err)
		}
		restructure, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-restructure",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeRestructure,
			ActorRef:       "ops-2",
			PolicyVersion:  "v2",
		})
		if err != nil {
			t.Fatalf("record restructure action: %v", err)
		}
		if restructure.ReasonCode != collateral.ReasonCodeDefaultEscalation || restructure.PolicyVersion != "v2" {
			t.Errorf("restructure action = %+v", restructure)
		}
		loaded = mustGetDefaultTest(t, ctx, db, opened.ID)
		if loaded.State != collateral.DefaultStateRestructured || loaded.PolicyVersion != "v2" {
			t.Errorf("default after restructure = %+v", loaded)
		}

		enforcement, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-enforcement",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeEnforcement,
			ActorRef:       "legal-1",
			PolicyVersion:  "v2",
		})
		if err != nil {
			t.Fatalf("record enforcement action: %v", err)
		}
		if enforcement.ReasonCode != collateral.ReasonCodeEnforcement {
			t.Errorf("enforcement action = %+v", enforcement)
		}
		loaded = mustGetDefaultTest(t, ctx, db, opened.ID)
		if loaded.State != collateral.DefaultStateEnforcement {
			t.Errorf("default after enforcement = %+v", loaded)
		}
		collateralAfterEnforcement := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
		if collateralAfterEnforcement.State != collateral.StateEnforcement {
			t.Errorf("collateral after enforcement = %+v", collateralAfterEnforcement)
		}
		lien := mustGetDefaultTestLien(t, ctx, db, lienID)
		if lien.Status != collateral.LienStatusEnforced {
			t.Errorf("lien after enforcement = %+v, want ENFORCED", lien)
		}

		liquidation, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-liquidation",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeLiquidation,
			ActorRef:       "legal-1",
			PolicyVersion:  "v2",
		})
		if err != nil {
			t.Fatalf("record liquidation action: %v", err)
		}
		if liquidation.ReasonCode != collateral.ReasonCodeLiquidated {
			t.Errorf("liquidation action = %+v", liquidation)
		}
		loaded = mustGetDefaultTest(t, ctx, db, opened.ID)
		if loaded.State != collateral.DefaultStateLiquidated || loaded.ResolvedAt != nil {
			t.Errorf("default after liquidation = %+v", loaded)
		}
		collateralAfterLiquidation := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
		if collateralAfterLiquidation.State != collateral.StateLiquidated {
			t.Errorf("collateral after liquidation = %+v", collateralAfterLiquidation)
		}

		resolution, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-resolution",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v2",
		})
		if err != nil {
			t.Fatalf("record resolution action: %v", err)
		}
		if resolution.ReasonCode != collateral.ReasonCodeSettled {
			t.Errorf("resolution action = %+v", resolution)
		}
		loaded = mustGetDefaultTest(t, ctx, db, opened.ID)
		if loaded.State != collateral.DefaultStateResolved || loaded.ResolvedAt == nil ||
			len(loaded.Actions) != 7 {
			t.Fatalf("resolved default = %+v", loaded)
		}
		actionTypes := make(map[string]int)
		for _, action := range loaded.Actions {
			actionTypes[action.ActionType]++
			if action.Status != collateral.ActionStatusDone ||
				action.PolicyVersion == "" || action.ReasonCode == "" ||
				action.ActorRef == "" || action.PerformedAt == nil {
				t.Errorf("action missing audit fields: %+v", action)
			}
		}
		for _, actionType := range []string{
			collateral.ActionTypeNotice, collateral.ActionTypeRestructure,
			collateral.ActionTypeRevaluation, collateral.ActionTypeLienHardening,
			collateral.ActionTypeEnforcement, collateral.ActionTypeLiquidation,
			collateral.ActionTypeResolution,
		} {
			if actionTypes[actionType] != 1 {
				t.Errorf("action type %s count = %d, want 1", actionType, actionTypes[actionType])
			}
		}
		if collateralAfterResolution := mustGetDefaultTestCollateral(t, ctx, db, collateralID); collateralAfterResolution.State != collateral.StateLiquidated {
			t.Errorf("collateral after resolution = %+v, want LIQUIDATED", collateralAfterResolution)
		}
		if lienAfterResolution := mustGetDefaultTestLien(t, ctx, db, lienID); lienAfterResolution.Status != collateral.LienStatusEnforced {
			t.Errorf("lien after resolution = %+v, want ENFORCED", lienAfterResolution)
		}

		afterResolved := collateral.RecordDefaultActionInput{
			IdempotencyKey: "action-after-resolved",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeRevaluation,
			ActorRef:       "ops-1",
			PolicyVersion:  "v2",
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.RecordDefaultAction(ctx, tx, afterResolved)
			return err
		})
		if !errors.Is(err, collateral.ErrInvalidTransition) {
			t.Fatalf("action after resolved error = %v, want ErrInvalidTransition", err)
		}
		assertCollateralCount(t, ctx, db, "action after resolved idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			collateral.ScopeRecordDefaultAction, afterResolved.IdempotencyKey)

		var defaults []collateral.Default
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			defaults, err = collateral.ListDefaultsByQuota(ctx, tx, testQuotaA)
			return err
		})
		if err != nil {
			t.Fatalf("list defaults by quota: %v", err)
		}
		if len(defaults) != 1 || defaults[0].ID != opened.ID {
			t.Errorf("defaults by quota = %+v", defaults)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.GetDefault(ctx, tx, testMissingUUID)
			return err
		})
		if !errors.Is(err, collateral.ErrDefaultNotFound) {
			t.Fatalf("missing default error = %v, want ErrDefaultNotFound", err)
		}
	})
}

func TestDefaultResolutionRestoresPledge(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()

	collateralID, lienID := createDefaultTestCollateral(t, ctx, db, testQuotaA, 8000, 5000)
	var opened collateral.Default
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		opened, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
			IdempotencyKey: "restore-default",
			QuotaID:        testQuotaA,
			CollateralID:   collateralID,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   1200,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("open default: %v", err)
	}
	directEnforcement := collateral.RecordDefaultActionInput{
		IdempotencyKey: "restore-direct-enforcement",
		DefaultID:      opened.ID,
		ActionType:     collateral.ActionTypeEnforcement,
		ActorRef:       "legal-1",
		PolicyVersion:  "v1",
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.RecordDefaultAction(ctx, tx, directEnforcement)
		return err
	})
	if !errors.Is(err, collateral.ErrInvalidTransition) {
		t.Fatalf("direct enforcement error = %v, want ErrInvalidTransition", err)
	}
	if _, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
		IdempotencyKey: "restore-notice",
		DefaultID:      opened.ID,
		ActionType:     collateral.ActionTypeNotice,
		ActorRef:       "ops-1",
		PolicyVersion:  "v1",
	}); err != nil {
		t.Fatalf("notice: %v", err)
	}
	if _, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
		IdempotencyKey: "restore-enforcement",
		DefaultID:      opened.ID,
		ActionType:     collateral.ActionTypeEnforcement,
		ActorRef:       "legal-1",
		PolicyVersion:  "v1",
	}); err != nil {
		t.Fatalf("enforcement: %v", err)
	}
	if _, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
		IdempotencyKey: "restore-resolution",
		DefaultID:      opened.ID,
		ActionType:     collateral.ActionTypeResolution,
		ActorRef:       "ops-1",
		PolicyVersion:  "v1",
	}); err != nil {
		t.Fatalf("resolution: %v", err)
	}

	restored := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
	if restored.State != collateral.StatePledged {
		t.Fatalf("collateral after resolution = %+v, want PLEDGED", restored)
	}
	restoredLien := mustGetDefaultTestLien(t, ctx, db, lienID)
	if restoredLien.Status != collateral.LienStatusActive {
		t.Fatalf("lien after resolution = %+v, want ACTIVE", restoredLien)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "restore-release-collateral",
			CollateralID:   collateralID,
		})
		return err
	})
	if !errors.Is(err, collateral.ErrActiveLiens) {
		t.Fatalf("release with restored active lien error = %v, want ErrActiveLiens", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
			IdempotencyKey: "restore-release-lien",
			LienID:         lienID,
		})
		return err
	}); err != nil {
		t.Fatalf("release lien: %v", err)
	}
	var released collateral.Collateral
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		released, err = collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "restore-release-collateral-after-lien",
			CollateralID:   collateralID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("release collateral: %v", err)
	}
	if released.State != collateral.StateReleased {
		t.Errorf("released collateral = %+v", released)
	}

	t.Run("default without collateral and validation errors", func(t *testing.T) {
		var noCollateral collateral.Default
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			noCollateral, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
				IdempotencyKey: "default-no-collateral",
				QuotaID:        testQuotaB,
				Currency:       "TRY",
				Scale:          2,
				MissedAmount:   100,
				PolicyVersion:  "v1",
			})
			return err
		})
		if err != nil {
			t.Fatalf("open default without collateral: %v", err)
		}
		if noCollateral.CollateralID != "" || noCollateral.State != collateral.DefaultStateOpen {
			t.Fatalf("no-collateral default = %+v", noCollateral)
		}
		if _, err := recordDefaultTestAction(t, ctx, db, collateral.RecordDefaultActionInput{
			IdempotencyKey: "no-collateral-resolution",
			DefaultID:      noCollateral.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		}); err != nil {
			t.Fatalf("resolve no-collateral default: %v", err)
		}
		if resolved := mustGetDefaultTest(t, ctx, db, noCollateral.ID); resolved.State != collateral.DefaultStateResolved ||
			resolved.ResolvedAt == nil {
			t.Errorf("resolved no-collateral default = %+v", resolved)
		}

		base := collateral.OpenDefaultInput{
			IdempotencyKey: "default-invalid",
			QuotaID:        testQuotaA,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   100,
			PolicyVersion:  "v1",
		}
		const releasedQuotaID = "11111111-0000-0000-0000-000000000003"
		const otherQuotaID = "11111111-0000-0000-0000-000000000004"
		releasedCollateralID, _ := createDefaultTestCollateral(t, ctx, db, releasedQuotaID, 1000, 0)
		otherCollateralID, _ := createDefaultTestCollateral(t, ctx, db, otherQuotaID, 1000, 0)
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
				IdempotencyKey: "default-invalid-release",
				CollateralID:   releasedCollateralID,
			})
			return err
		}); err != nil {
			t.Fatalf("release collateral for validation: %v", err)
		}
		cases := []struct {
			name   string
			mutate func(*collateral.OpenDefaultInput)
			want   error
		}{
			{"invalid quota", func(in *collateral.OpenDefaultInput) { in.QuotaID = "bad" }, collateral.ErrInvalidInput},
			{"invalid collateral", func(in *collateral.OpenDefaultInput) { in.CollateralID = "bad" }, collateral.ErrInvalidInput},
			{"bad currency", func(in *collateral.OpenDefaultInput) { in.Currency = "try" }, collateral.ErrInvalidInput},
			{"negative missed", func(in *collateral.OpenDefaultInput) { in.MissedAmount = -1 }, collateral.ErrInvalidInput},
			{"missing policy", func(in *collateral.OpenDefaultInput) { in.PolicyVersion = "" }, collateral.ErrInvalidInput},
			{"missing key", func(in *collateral.OpenDefaultInput) { in.IdempotencyKey = "" }, collateral.ErrInvalidInput},
			{
				"collateral from another quota",
				func(in *collateral.OpenDefaultInput) { in.CollateralID = otherCollateralID },
				collateral.ErrInvalidInput,
			},
			{
				"released collateral",
				func(in *collateral.OpenDefaultInput) {
					in.QuotaID = releasedQuotaID
					in.CollateralID = releasedCollateralID
				},
				collateral.ErrInvalidTransition,
			},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("default-invalid-%d", i)
			tc.mutate(&in)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := collateral.OpenDefault(ctx, tx, in)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
		}
		assertCollateralCount(t, ctx, db, "invalid default idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'default-invalid-%'`,
			collateral.ScopeOpenDefault)

		actionCases := []collateral.RecordDefaultActionInput{
			{
				IdempotencyKey: "default-action-invalid-type",
				DefaultID:      opened.ID,
				ActionType:     "UNKNOWN",
				ActorRef:       "ops-1",
				PolicyVersion:  "v1",
			},
			{
				IdempotencyKey: "default-action-missing-actor",
				DefaultID:      opened.ID,
				ActionType:     collateral.ActionTypeRevaluation,
				PolicyVersion:  "v1",
			},
			{
				IdempotencyKey: "default-action-missing-policy",
				DefaultID:      opened.ID,
				ActionType:     collateral.ActionTypeRevaluation,
				ActorRef:       "ops-1",
			},
			{
				IdempotencyKey: "default-action-bad-default-id",
				DefaultID:      "bad",
				ActionType:     collateral.ActionTypeRevaluation,
				ActorRef:       "ops-1",
				PolicyVersion:  "v1",
			},
		}
		for i, in := range actionCases {
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := collateral.RecordDefaultAction(ctx, tx, in)
				return err
			})
			if i == 0 {
				if !errors.Is(err, collateral.ErrInvalidAction) {
					t.Errorf("invalid action type error = %v, want ErrInvalidAction", err)
				}
			} else if !errors.Is(err, collateral.ErrInvalidInput) {
				t.Errorf("invalid action case %d error = %v, want ErrInvalidInput", i, err)
			}
		}
		_, err = collateral.OpenDefault(ctx, nil, base)
		if !errors.Is(err, collateral.ErrInvalidInput) {
			t.Fatalf("nil transaction error = %v, want ErrInvalidInput", err)
		}
	})
}

func createDefaultTestCollateral(t *testing.T, ctx context.Context, db *pgxpool.Pool, quotaID string, value, lienAmount int64) (string, string) {
	t.Helper()
	var collateralID, lienID string
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
			IdempotencyKey: "default-collateral-" + quotaID,
			QuotaID:        quotaID,
			ParticipantID:  testParticipant,
			CollateralType: "PROPERTY",
			Currency:       "TRY",
			Scale:          2,
			AppraisedValue: value,
			PolicyVersion:  "v1",
		})
		if err != nil {
			return err
		}
		collateralID = created.ID
		if lienAmount == 0 {
			return nil
		}
		lien, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
			IdempotencyKey: "default-lien-" + quotaID,
			CollateralID:   created.ID,
			PoolID:         testPoolA,
			Priority:       1,
			Amount:         lienAmount,
		})
		if err != nil {
			return err
		}
		lienID = lien.ID
		return nil
	})
	if err != nil {
		t.Fatalf("create default test collateral for %s: %v", quotaID, err)
	}
	return collateralID, lienID
}

func recordDefaultTestAction(t *testing.T, ctx context.Context, db *pgxpool.Pool, input collateral.RecordDefaultActionInput) (collateral.DefaultAction, error) {
	t.Helper()
	var action collateral.DefaultAction
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		action, err = collateral.RecordDefaultAction(ctx, tx, input)
		return err
	})
	return action, err
}

func mustGetDefaultTestCollateral(t *testing.T, ctx context.Context, db *pgxpool.Pool, collateralID string) collateral.Collateral {
	t.Helper()
	var result collateral.Collateral
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		loaded, err := collateral.GetCollateral(ctx, tx, collateralID)
		if err != nil {
			return err
		}
		result = loaded.Collateral
		return nil
	})
	if err != nil {
		t.Fatalf("get collateral %s: %v", collateralID, err)
	}
	return result
}

func mustGetDefaultTestLien(t *testing.T, ctx context.Context, db *pgxpool.Pool, lienID string) collateral.Lien {
	t.Helper()
	var result collateral.Lien
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = collateral.GetLien(ctx, tx, lienID)
		return err
	})
	if err != nil {
		t.Fatalf("get lien %s: %v", lienID, err)
	}
	return result
}

func mustGetDefaultTest(t *testing.T, ctx context.Context, db *pgxpool.Pool, defaultID string) collateral.Default {
	t.Helper()
	var result collateral.Default
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = collateral.GetDefault(ctx, tx, defaultID)
		return err
	})
	if err != nil {
		t.Fatalf("get default %s: %v", defaultID, err)
	}
	return result
}
