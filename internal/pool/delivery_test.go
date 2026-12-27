package pool_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestDeliveryPlanBuilders(t *testing.T) {
	quota := pool.Quota{
		ID:                testQuotaOne,
		QuotaNo:           "Q-2",
		TargetAmount:      10000,
		Currency:          "TRY",
		Scale:             2,
		PolicyVersion:     "v1",
		InstallmentAmount: 1000,
	}

	t.Run("sequential order", func(t *testing.T) {
		quotas := []pool.Quota{
			{ID: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", QuotaNo: "Q-3", TargetAmount: 12000, Currency: "TRY", Scale: 2, PolicyVersion: "v1"},
			{ID: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", QuotaNo: "Q-1", TargetAmount: 12000, Currency: "TRY", Scale: 2, PolicyVersion: "v1"},
			{ID: "cccccccc-cccc-cccc-cccc-cccccccccccc", QuotaNo: "Q-2", TargetAmount: 12000, Currency: "TRY", Scale: 2, PolicyVersion: "v1"},
		}
		plans, err := pool.BuildSequentialPlans(quotas, 3)
		if err != nil {
			t.Fatalf("build sequential plans: %v", err)
		}
		if len(plans) != 3 {
			t.Fatalf("sequential plans = %d, want 3", len(plans))
		}
		wantOrder := []string{"Q-1", "Q-2", "Q-3"}
		wantQuotaIDs := []string{
			"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
			"cccccccc-cccc-cccc-cccc-cccccccccccc",
			"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
		}
		for i, plan := range plans {
			var matchedNo string
			for _, q := range quotas {
				if q.ID == plan.QuotaID {
					matchedNo = q.QuotaNo
				}
			}
			if matchedNo != wantOrder[i] || plan.QuotaID != wantQuotaIDs[i] {
				t.Errorf("plan %d quota = %s/%s, want %s/%s", i, matchedNo, plan.QuotaID, wantOrder[i], wantQuotaIDs[i])
			}
			if plan.Amount != 12000 || plan.FundingMix.Hold != 12000 ||
				plan.FundingMix.Reserve != 0 || plan.ReasonCode != pool.ReasonCodeSequentialDelivery ||
				plan.PolicyVersion != "v1" || len(plan.Conditions) != 1 ||
				plan.Conditions[0].Code != "SEQUENTIAL_ORDER" || plan.Conditions[0].Detail != fmt.Sprintf("position=%d", i+1) {
				t.Errorf("plan %d = %+v", i, plan)
			}
		}
	})

	t.Run("lottery plan", func(t *testing.T) {
		plan, err := pool.BuildLotteryPlan(quota, 2)
		if err != nil {
			t.Fatalf("build lottery plan: %v", err)
		}
		if plan.Amount != 10000 || plan.FundingMix.Hold != 10000 ||
			plan.ReasonCode != pool.ReasonCodeLotteryDraw || plan.PolicyVersion != "v1" ||
			len(plan.Conditions) != 1 || plan.Conditions[0].Code != "LOTTERY_SELECTED" {
			t.Errorf("lottery plan = %+v", plan)
		}
	})

	t.Run("split plans", func(t *testing.T) {
		plans, err := pool.BuildSplitPlans(quota, 2, 3)
		if err != nil {
			t.Fatalf("build split plans: %v", err)
		}
		if len(plans) != 3 {
			t.Fatalf("split plans = %d, want 3", len(plans))
		}
		wantAmounts := []int64{3333, 3333, 3334}
		var total int64
		for i, plan := range plans {
			if plan.Period != int32(2+i) || plan.Amount != wantAmounts[i] || plan.FundingMix.Hold != wantAmounts[i] {
				t.Errorf("split plan %d = %+v, want period %d amount %d", i, plan, 2+i, wantAmounts[i])
			}
			if plan.ReasonCode != pool.ReasonCodeSplitDelivery || plan.PolicyVersion != "v1" ||
				len(plan.Conditions) != 1 || plan.Conditions[0].Code != "SPLIT_SLICE" ||
				plan.Conditions[0].Detail != fmt.Sprintf("slice=%d/3", i+1) {
				t.Errorf("split plan %d metadata = %+v", i, plan)
			}
			total += plan.Amount
		}
		if total != quota.TargetAmount {
			t.Errorf("split total = %d, want %d", total, quota.TargetAmount)
		}
		if _, err := pool.BuildSplitPlans(quota, 1, 0); !errors.Is(err, pool.ErrInvalidPlan) {
			t.Fatalf("zero slices error = %v, want ErrInvalidPlan", err)
		}
		if _, err := pool.BuildSplitPlans(quota, 1, 20000); !errors.Is(err, pool.ErrInvalidPlan) {
			t.Fatalf("too many slices error = %v, want ErrInvalidPlan", err)
		}
	})
}

func TestPoolDeliveryStrategies(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}

	lotteryPool := createActivePool(t, ctx, db, "pool-lottery", pool.DeliveryStrategyLottery)
	sequentialPool := createActivePool(t, ctx, db, "pool-sequential", pool.DeliveryStrategySequential)
	acceleratedPool := createActivePool(t, ctx, db, "pool-accelerated", pool.DeliveryStrategyAccelerated)
	lotteryPolicyLabel := bindPoolTestPolicy(t, ctx, db, engine, lotteryPool.ID, "pool.delivery.lottery",
		`actor.subject != "" && mutation.operation == "ALLOCATION"`, policy.OperationAllocation)
	bindPoolTestPolicy(t, ctx, db, engine, sequentialPool.ID, "pool.delivery.sequential",
		`actor.subject != "" && mutation.operation == "ALLOCATION"`, policy.OperationAllocation)

	// Create lottery quotas out of quota_no order to test deterministic candidate ordering.
	quota3 := createActiveQuota(t, ctx, db, lotteryPool.ID, "Q-3")
	quota1 := createActiveQuota(t, ctx, db, lotteryPool.ID, "Q-1")
	quota2 := createActiveQuota(t, ctx, db, lotteryPool.ID, "Q-2")

	var firstDraw pool.Draw
	t.Run("seeded lottery draw, replay, and verification", func(t *testing.T) {
		drawInput := pool.DrawInput{
			IdempotencyKey: "draw-1",
			PoolID:         lotteryPool.ID,
			Period:         3,
			DrawNo:         1,
			Seed:           []byte("fixed-lottery-seed-2030"),
			Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
			PolicyVersion:  "v1",
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			firstDraw, err = pool.RunDraw(ctx, tx, drawInput)
			return err
		})
		if err != nil {
			t.Fatalf("run draw: %v", err)
		}
		if firstDraw.ID == "" || firstDraw.ReasonCode != pool.ReasonCodeLotteryDraw ||
			firstDraw.PolicyVersion != "v1" || len(firstDraw.Entries) != 3 {
			t.Fatalf("draw = %+v", firstDraw)
		}
		wantOrder := []string{quota1.ID, quota2.ID, quota3.ID}
		selected := ""
		for i, entry := range firstDraw.Entries {
			if entry.Position != int32(i+1) || entry.QuotaID != wantOrder[i] {
				t.Errorf("entry %d = %+v, want position %d quota %s", i, entry, i+1, wantOrder[i])
			}
			if entry.Selected {
				if selected != "" {
					t.Error("more than one lottery entry selected")
				}
				selected = entry.QuotaID
				if entry.SelectedRank != 1 {
					t.Errorf("selected rank = %d, want 1", entry.SelectedRank)
				}
			} else if entry.SelectedRank != 0 {
				t.Errorf("unselected rank = %d, want 0", entry.SelectedRank)
			}
		}
		if selected == "" {
			t.Fatal("draw selected no quota")
		}
		replayedWinner, err := pool.ReplayDraw(firstDraw)
		if err != nil {
			t.Fatalf("replay draw: %v", err)
		}
		if replayedWinner != selected {
			t.Errorf("replayed winner = %s, want selected %s", replayedWinner, selected)
		}

		var replay pool.Draw
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.RunDraw(ctx, tx, drawInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay draw request: %v", err)
		}
		if !replay.Replayed || replay.ID != firstDraw.ID {
			t.Errorf("draw replay = %+v, want same id marked replayed", replay)
		}
		assertPoolCount(t, ctx, db, "draws after replay", 1, `SELECT count(*) FROM pool.draws WHERE pool_id = $1::uuid`, lotteryPool.ID)
		assertPoolCount(t, ctx, db, "draw entries after replay", 3, `SELECT count(*) FROM pool.draw_entries WHERE draw_id = $1::uuid`, firstDraw.ID)

		var stored pool.Draw
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			stored, err = pool.GetDraw(ctx, tx, firstDraw.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get draw: %v", err)
		}
		if !reflect.DeepEqual(stored.Entries, firstDraw.Entries) {
			t.Errorf("stored entries differ: %+v vs %+v", stored.Entries, firstDraw.Entries)
		}

		tampered := stored
		tampered.Entries = append([]pool.DrawEntry(nil), stored.Entries...)
		tampered.Entries[0].Selected = !tampered.Entries[0].Selected
		if _, err := pool.ReplayDraw(tampered); !errors.Is(err, pool.ErrInvalidDraw) {
			t.Fatalf("tampered draw replay error = %v, want ErrInvalidDraw", err)
		}

		// Same seed and same candidates with a new draw number select the same winner.
		secondDrawInput := drawInput
		secondDrawInput.IdempotencyKey = "draw-2"
		secondDrawInput.DrawNo = 2
		var secondDraw pool.Draw
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			secondDraw, err = pool.RunDraw(ctx, tx, secondDrawInput)
			return err
		})
		if err != nil {
			t.Fatalf("second draw: %v", err)
		}
		secondWinner, err := pool.ReplayDraw(secondDraw)
		if err != nil {
			t.Fatalf("replay second draw: %v", err)
		}
		if secondWinner != selected {
			t.Errorf("second draw winner = %s, want same winner %s", secondWinner, selected)
		}

		conflicting := drawInput
		conflicting.Seed = []byte("different-seed")
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RunDraw(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting draw error = %v, want ErrIdempotencyConflict", err)
		}

		duplicate := drawInput
		duplicate.IdempotencyKey = "draw-duplicate"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RunDraw(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, pool.ErrDrawExists) {
			t.Fatalf("duplicate draw error = %v, want ErrDrawExists", err)
		}

		badAlgorithm := drawInput
		badAlgorithm.IdempotencyKey = "draw-bad-algo"
		badAlgorithm.Algorithm = "math-random"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RunDraw(ctx, tx, badAlgorithm)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidDraw) {
			t.Fatalf("bad algorithm error = %v, want ErrInvalidDraw", err)
		}

		sequentialDraw := pool.DrawInput{
			IdempotencyKey: "draw-sequential",
			PoolID:         sequentialPool.ID,
			Period:         1,
			DrawNo:         1,
			Seed:           []byte("seed"),
			Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RunDraw(ctx, tx, sequentialDraw)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidDraw) {
			t.Fatalf("non-lottery draw error = %v, want ErrInvalidDraw", err)
		}

		emptyPool := createActivePool(t, ctx, db, "pool-empty-lottery", pool.DeliveryStrategyLottery)
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RunDraw(ctx, tx, pool.DrawInput{
				IdempotencyKey: "draw-empty",
				PoolID:         emptyPool.ID,
				Period:         1,
				DrawNo:         1,
				Seed:           []byte("seed"),
				Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
			})
			return err
		})
		if !errors.Is(err, pool.ErrNoEligibleQuotas) {
			t.Fatalf("empty lottery draw error = %v, want ErrNoEligibleQuotas", err)
		}

		var selectedQuota pool.Quota
		for _, quota := range []pool.Quota{quota1, quota2, quota3} {
			if quota.ID == selected {
				selectedQuota = quota
			}
		}
		var selectedEntryID string
		for _, entry := range firstDraw.Entries {
			if entry.Selected {
				selectedEntryID = entry.ID
			}
		}
		plan, err := pool.BuildLotteryPlan(selectedQuota, 3)
		if err != nil {
			t.Fatalf("build lottery allocation plan: %v", err)
		}
		createInput := pool.CreateAllocationInput{
			IdempotencyKey: "lottery-allocation-1",
			Plan:           plan,
			DrawEntryID:    selectedEntryID,
			Actor:          testPoolActor,
		}
		var allocation pool.Allocation
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			allocation, err = pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, createInput)
			return err
		})
		if err != nil {
			t.Fatalf("create lottery allocation: %v", err)
		}
		if allocation.ID == "" || allocation.State != "DRAFT" || allocation.DrawEntryID != selectedEntryID ||
			allocation.Plan.ReasonCode != pool.ReasonCodeLotteryDraw ||
			allocation.Plan.PolicyVersion != lotteryPolicyLabel || allocation.Plan.Amount != 12000 ||
			allocation.Plan.FundingMix.Hold != 12000 || len(allocation.Plan.Conditions) != 2 ||
			allocation.Plan.Conditions[1].Code != pool.ReasonCodePolicyApproved ||
			allocation.Plan.Conditions[1].Detail != allocation.EvaluationTraceID ||
			allocation.EvaluationTraceID == "" {
			t.Fatalf("lottery allocation = %+v", allocation)
		}

		var allocationReplay pool.Allocation
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			allocationReplay, err = pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, createInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay allocation: %v", err)
		}
		if !allocationReplay.Replayed || allocationReplay.ID != allocation.ID {
			t.Errorf("allocation replay = %+v, want same id marked replayed", allocationReplay)
		}
		assertPoolCount(t, ctx, db, "allocations after replay", 1,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid`, selectedQuota.ID)

		var loadedAllocation pool.Allocation
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loadedAllocation, err = pool.GetAllocation(ctx, tx, allocation.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get allocation: %v", err)
		}
		if loadedAllocation.Plan.ReasonCode != pool.ReasonCodeLotteryDraw ||
			loadedAllocation.Plan.PolicyVersion != lotteryPolicyLabel ||
			len(loadedAllocation.Plan.Conditions) != 2 ||
			loadedAllocation.Plan.Conditions[0].Code != "LOTTERY_SELECTED" ||
			loadedAllocation.Plan.Conditions[1].Code != pool.ReasonCodePolicyApproved {
			t.Errorf("loaded allocation = %+v, want persisted plan conditions", loadedAllocation)
		}

		// A non-selected draw entry cannot back an allocation.
		var nonSelectedEntryID string
		for _, entry := range firstDraw.Entries {
			if !entry.Selected {
				nonSelectedEntryID = entry.ID
				break
			}
		}
		badEntryInput := createInput
		badEntryInput.IdempotencyKey = "lottery-bad-entry"
		badEntryInput.DrawEntryID = nonSelectedEntryID
		badEntryInput.Plan.QuotaID = selectedQuota.ID
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, badEntryInput)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidDrawEntry) {
			t.Fatalf("non-selected draw entry error = %v, want ErrInvalidDrawEntry", err)
		}

		duplicateAllocation := createInput
		duplicateAllocation.IdempotencyKey = "lottery-allocation-duplicate"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, duplicateAllocation)
			return err
		})
		if !errors.Is(err, pool.ErrAllocationExists) {
			t.Fatalf("duplicate allocation error = %v, want ErrAllocationExists", err)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.GetAllocation(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrAllocationNotFound) {
			t.Fatalf("missing allocation error = %v, want ErrAllocationNotFound", err)
		}
	})

	t.Run("split allocations persist across periods", func(t *testing.T) {
		splits, err := pool.BuildSplitPlans(quota2, 5, 3)
		if err != nil {
			t.Fatalf("build split plans: %v", err)
		}
		for _, plan := range splits {
			createInput := pool.CreateAllocationInput{
				IdempotencyKey: fmt.Sprintf("split-allocation-%d", plan.Period),
				Plan:           plan,
				Actor:          testPoolActor,
			}
			err = database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, createInput)
				return err
			})
			if err != nil {
				t.Fatalf("create split allocation period %d: %v", plan.Period, err)
			}
		}
		assertPoolCount(t, ctx, db, "split allocations", 3,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid AND period IN (5,6,7)`, quota2.ID)
		assertPoolCount(t, ctx, db, "split allocation total", 12000,
			`SELECT SUM(amount)::bigint FROM pool.allocations WHERE quota_id = $1::uuid AND period IN (5,6,7)`, quota2.ID)
	})

	t.Run("accelerated policy delivery and rejection", func(t *testing.T) {
		const policyKey = "pool.delivery.accelerated"
		acceleratedLabel := bindPoolTestPolicy(t, ctx, db, engine, acceleratedPool.ID, policyKey,
			`quota.paid_amount.amount * 2 >= quota.target_amount.amount && quota.state == "ACTIVE" && mutation.operation == "ALLOCATION" && actor.subject == "test-actor"`,
			policy.OperationAllocation)

		qualifiedQuota := createActiveQuota(t, ctx, db, acceleratedPool.ID, "A-1")
		unqualifiedQuota := createActiveQuota(t, ctx, db, acceleratedPool.ID, "A-2")
		if _, err := db.Exec(ctx, `
			UPDATE pool.quotas SET paid_amount = 6000 WHERE id = $1::uuid`, qualifiedQuota.ID); err != nil {
			t.Fatalf("set qualified quota paid amount: %v", err)
		}

		input := pool.AcceleratedPlanInput{
			IdempotencyKey: "accelerated-1",
			QuotaID:        qualifiedQuota.ID,
			Period:         4,
			Actor:          testPoolActor,
		}
		var result pool.AcceleratedPlanResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = pool.PlanAccelerated(ctx, tx, engine, pool.StubCollateralGate{}, input)
			return err
		})
		if err != nil {
			t.Fatalf("plan accelerated delivery: %v", err)
		}
		if !result.Approved || result.ReasonCode != pool.ReasonCodeAcceleratedDelivery ||
			result.PolicyVersion != acceleratedLabel ||
			result.EvaluationTraceID == "" || result.Allocation == nil {
			t.Fatalf("accelerated result = %+v", result)
		}
		if result.Allocation.Plan.ReasonCode != pool.ReasonCodeAcceleratedDelivery ||
			result.Allocation.Plan.PolicyVersion != acceleratedLabel ||
			result.Allocation.Plan.FundingMix.Hold != 12000 ||
			len(result.Allocation.Plan.Conditions) != 1 ||
			result.Allocation.Plan.Conditions[0].Code != pool.ReasonCodePolicyApproved ||
			result.Allocation.Plan.Conditions[0].Detail != result.EvaluationTraceID {
			t.Errorf("accelerated allocation plan = %+v", result.Allocation.Plan)
		}
		assertPoolCount(t, ctx, db, "accelerated eval traces", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE id = $1::uuid AND reason_code = 'POLICY_APPROVED' AND policy_version = 1`,
			result.EvaluationTraceID)
		assertPoolCount(t, ctx, db, "policy.evaluate idempotency row", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1`, policy.ScopeEvaluatePolicy)
		assertPoolCount(t, ctx, db, "accelerated allocations", 1,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid AND period = 4`, qualifiedQuota.ID)

		var replay pool.AcceleratedPlanResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.PlanAccelerated(ctx, tx, engine, pool.StubCollateralGate{}, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay accelerated delivery: %v", err)
		}
		if !replay.Replayed || replay.EvaluationTraceID != result.EvaluationTraceID ||
			replay.Allocation == nil || replay.Allocation.ID != result.Allocation.ID {
			t.Errorf("accelerated replay = %+v, want same trace and allocation", replay)
		}
		assertPoolCount(t, ctx, db, "eval traces after replay", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE id = $1::uuid`, result.EvaluationTraceID)

		// The unqualified quota is rejected by the policy and gets no allocation.
		rejectedInput := input
		rejectedInput.IdempotencyKey = "accelerated-reject"
		rejectedInput.QuotaID = unqualifiedQuota.ID
		rejectedInput.Period = 5
		var rejected pool.AcceleratedPlanResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			rejected, err = pool.PlanAccelerated(ctx, tx, engine, pool.StubCollateralGate{}, rejectedInput)
			return err
		})
		if err != nil {
			t.Fatalf("plan rejected accelerated delivery: %v", err)
		}
		if rejected.Approved || rejected.ReasonCode != pool.ReasonCodePolicyRejected ||
			rejected.Allocation != nil || rejected.EvaluationTraceID == "" {
			t.Fatalf("rejected accelerated result = %+v", rejected)
		}
		assertPoolCount(t, ctx, db, "rejected eval trace", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE id = $1::uuid AND reason_code = 'POLICY_REJECTED'`,
			rejected.EvaluationTraceID)
		assertPoolCount(t, ctx, db, "rejected allocations", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid AND period = 5`, unqualifiedQuota.ID)

		gateErr := errors.New("collateral is missing for accelerated delivery")
		gateInput := input
		gateInput.IdempotencyKey = "accelerated-gate-reject"
		gateInput.Period = 6
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.PlanAccelerated(
				ctx, tx, engine, rejectingDeliveryCollateralGate{err: gateErr}, gateInput,
			)
			return err
		})
		if !errors.Is(err, pool.ErrCollateralNotVerified) || !errors.Is(err, gateErr) {
			t.Fatalf("accelerated gate error = %v, want ErrCollateralNotVerified wrapping gate error", err)
		}
		assertPoolCount(t, ctx, db, "gate rejection allocations", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid AND period = 6`, qualifiedQuota.ID)
		assertPoolCount(t, ctx, db, "gate rejection trace rolled back", 2,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey)
		assertPoolCount(t, ctx, db, "gate rejection idempotency claim rolled back", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopePlanAccelerated, gateInput.IdempotencyKey)

		conflicting := input
		conflicting.Period = 7
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.PlanAccelerated(ctx, tx, engine, pool.StubCollateralGate{}, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting accelerated request error = %v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("quota state transitions", func(t *testing.T) {
		quota := createQuota(t, ctx, db, sequentialPool.ID, "S-1")
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: "transition-invalid",
				QuotaID:        quota.ID,
				TargetState:    pool.QuotaStateDelivered,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("invalid quota transition error = %v, want ErrInvalidTransition", err)
		}

		transitions := []struct {
			from string
			to   string
		}{
			{pool.QuotaStatePending, pool.QuotaStateActive},
			{pool.QuotaStateActive, pool.QuotaStateEligible},
			{pool.QuotaStateEligible, pool.QuotaStateScheduled},
			{pool.QuotaStateScheduled, pool.QuotaStateDelivered},
		}
		for i, step := range transitions {
			var updated pool.Quota
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				var err error
				updated, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
					IdempotencyKey: fmt.Sprintf("transition-%d", i+1),
					QuotaID:        quota.ID,
					TargetState:    step.to,
				})
				return err
			})
			if err != nil {
				t.Fatalf("transition %s -> %s: %v", step.from, step.to, err)
			}
			if updated.State != step.to {
				t.Errorf("state = %s, want %s", updated.State, step.to)
			}
		}
		var replay pool.Quota
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: "transition-4",
				QuotaID:        quota.ID,
				TargetState:    pool.QuotaStateDelivered,
			})
			return err
		})
		if err != nil {
			t.Fatalf("replay final transition: %v", err)
		}
		if !replay.Replayed || replay.State != pool.QuotaStateDelivered {
			t.Errorf("transition replay = %+v, want delivered replay", replay)
		}
	})
}

func createActivePool(t *testing.T, ctx context.Context, db *pgxpool.Pool, code, strategy string) pool.Pool {
	t.Helper()
	var result pool.Pool
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "create-" + code,
			Code:             code,
			Name:             "Pool " + code,
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: strategy,
			PolicyVersion:    "v1",
			StartsOn:         "2030-01-31",
			EndsOn:           "2031-01-31",
		})
		if err != nil {
			return err
		}
		result, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: "activate-" + code,
			PoolID:         created.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create active pool %s: %v", code, err)
	}
	return result
}

func createQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID, quotaNo string) pool.Quota {
	t.Helper()
	var result pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:    "create-quota-" + poolID + "-" + quotaNo,
			PoolID:            poolID,
			QuotaNo:           quotaNo,
			ParticipantID:     testQuotaOne,
			TargetAmount:      12000,
			InstallmentAmount: 1000,
			InstallmentCount:  12,
			TargetPeriod:      3,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create quota %s in pool %s: %v", quotaNo, poolID, err)
	}
	return result
}

func createActiveQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID, quotaNo string) pool.Quota {
	t.Helper()
	quota := createQuota(t, ctx, db, poolID, quotaNo)
	var active pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		active, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "activate-quota-" + quota.ID,
			QuotaID:        quota.ID,
			TargetState:    pool.QuotaStateActive,
		})
		return err
	})
	if err != nil {
		t.Fatalf("activate quota %s: %v", quotaNo, err)
	}
	return active
}

func TestCreateAllocationBoundPolicyGate(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}
	parentPool := createActivePool(t, ctx, db, "pool-alloc-bound", pool.DeliveryStrategySequential)

	t.Run("unbound allocation fails closed", func(t *testing.T) {
		quota := createActiveQuota(t, ctx, db, parentPool.ID, "BP-UNBOUND")
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "alloc-unbound",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 4, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if !errors.Is(err, policy.ErrBindingNotFound) {
			t.Fatalf("unbound allocation error = %v, want ErrBindingNotFound", err)
		}
		assertPoolCount(t, ctx, db, "allocations after unbound deny", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "idempotency after unbound deny", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = 'alloc-unbound'`,
			pool.ScopeCreateAllocation)
	})

	t.Run("bound policy sees server mutation context and ignores caller labels", func(t *testing.T) {
		quota := createActiveQuota(t, ctx, db, parentPool.ID, "BP-BOUND")
		policyKey := "pool.delivery.bound.mutation"
		label := bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, policyKey,
			`actor.subject == "test-actor" && mutation.operation == "ALLOCATION" && mutation.period == 4 && mutation.amount.amount == 1000 && mutation.funding_hold.amount == 1000`,
			policy.OperationAllocation)
		var allocation pool.Allocation
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			allocation, err = pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "alloc-bound-ignored-labels",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 4, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
					PolicyVersion: "client.policy@99",
					ReasonCode:    pool.ReasonCodeLotteryDraw,
					Conditions:    []pool.AllocationCondition{{Code: "CLIENT_CLAIM", Satisfied: true}},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if err != nil {
			t.Fatalf("bound allocation: %v", err)
		}
		if allocation.Plan.PolicyVersion != label ||
			allocation.Plan.ReasonCode != pool.ReasonCodeSequentialDelivery ||
			allocation.EvaluationTraceID == "" ||
			len(allocation.Plan.Conditions) != 2 ||
			allocation.Plan.Conditions[0].Code != "SEQUENTIAL_ORDER" ||
			allocation.Plan.Conditions[1].Code != pool.ReasonCodePolicyApproved ||
			allocation.Plan.Conditions[1].Detail != allocation.EvaluationTraceID {
			t.Fatalf("bound allocation plan = %+v", allocation)
		}
		var trace int
		if err := db.QueryRow(ctx, `
			SELECT count(*) FROM policy.eval_traces
			WHERE id = $1::uuid AND reason_code = 'POLICY_APPROVED' AND input_summary->>'operation' = 'ALLOCATION'
			  AND input_summary->>'actor_subject' = 'test-actor'`,
			allocation.EvaluationTraceID).Scan(&trace); err != nil {
			t.Fatalf("query allocation policy trace: %v", err)
		}
		if trace != 1 {
			t.Fatalf("matching mutation trace count = %d, want 1", trace)
		}

		// Different proposed period is rejected by the same bound policy and
		// leaves no allocation, trace, or idempotency claim behind.
		traceBefore := countPoolEvalTraces(t, ctx, db, policyKey)
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "alloc-bound-reject",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 5, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrPolicyRejected) {
			t.Fatalf("rejected allocation error = %v, want ErrPolicyRejected", err)
		}
		assertPoolCount(t, ctx, db, "allocations for rejected period", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid AND period = 5`, quota.ID)
		assertPoolCount(t, ctx, db, "eval traces after rejected allocation rollback", traceBefore,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey)
		assertPoolCount(t, ctx, db, "claim after rejected allocation rollback", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = 'alloc-bound-reject'`,
			pool.ScopeCreateAllocation)
	})

	t.Run("unavailable authoritative cash fails closed when policy needs it", func(t *testing.T) {
		otherPool := createActivePool(t, ctx, db, "pool-alloc-cash", pool.DeliveryStrategySequential)
		quota := createActiveQuota(t, ctx, db, otherPool.ID, "BP-CASH")
		bindPoolTestPolicy(t, ctx, db, engine, otherPool.ID, "pool.delivery.cash",
			`pool.available_pool_cash.amount >= 0`, policy.OperationAllocation)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "alloc-needs-cash",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 4, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyContextUnavailable) {
			t.Fatalf("unavailable cash error = %v, want ErrPolicyContextUnavailable", err)
		}
		assertPoolCount(t, ctx, db, "allocations needing unavailable cash", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid`, quota.ID)
	})

	t.Run("accelerated delivery keeps collateral gate", func(t *testing.T) {
		accelPool := createActivePool(t, ctx, db, "pool-alloc-accel", pool.DeliveryStrategyAccelerated)
		bindPoolTestPolicy(t, ctx, db, engine, accelPool.ID, "pool.delivery.accel.gate",
			`mutation.operation == "ALLOCATION"`, policy.OperationAllocation)
		quota := createActiveQuota(t, ctx, db, accelPool.ID, "BP-ACCEL")
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine,
				rejectingDeliveryCollateralGate{err: errors.New("no collateral")},
				pool.CreateAllocationInput{
					IdempotencyKey: "alloc-accel-gate",
					Plan: pool.AllocationPlan{
						QuotaID: quota.ID, Period: 4, Currency: quota.Currency, Scale: quota.Scale,
						Amount: quota.TargetAmount, FundingMix: pool.FundingMix{Hold: quota.TargetAmount},
					},
					Actor: testPoolActor,
				})
			return err
		})
		if !errors.Is(err, pool.ErrCollateralNotVerified) {
			t.Fatalf("accelerated gate error = %v, want ErrCollateralNotVerified", err)
		}
		assertPoolCount(t, ctx, db, "accelerated allocations after gate deny", 0,
			`SELECT count(*) FROM pool.allocations WHERE quota_id = $1::uuid`, quota.ID)
	})
}

func countPoolEvalTraces(t *testing.T, ctx context.Context, db *pgxpool.Pool, policyKey string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey).Scan(&count); err != nil {
		t.Fatalf("count policy eval traces: %v", err)
	}
	return count
}
