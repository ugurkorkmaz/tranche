package pool_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestQuotaRevision(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}

	parentPool := createActivePool(t, ctx, db, "pool-revision", pool.DeliveryStrategySequential)
	quota := createActiveQuota(t, ctx, db, parentPool.ID, "R-1")
	if _, err := db.Exec(ctx, `
		UPDATE pool.schedules
		SET status = 'PAID', paid_at = now()
		WHERE quota_id = $1::uuid AND period_no IN (1, 2)`, quota.ID); err != nil {
		t.Fatalf("mark early schedules paid: %v", err)
	}

	const revisionPolicyKey = "pool.revision.eligible"
	revisionPolicyLabel := bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, revisionPolicyKey,
		`quota.state == "ACTIVE" && mutation.operation == "REVISION" && mutation.new_installment_amount.amount <= 1500 && mutation.new_term_months <= 14`,
		policy.OperationRevision)

	firstInput := pool.ReviseQuotaInput{
		IdempotencyKey:       "revise-1",
		QuotaID:              quota.ID,
		EffectivePeriod:      3,
		NewTargetAmount:      14500,
		NewInstallmentAmount: 1250,
		NewTermMonths:        12,
		Actor:                testPoolActor,
	}

	var first pool.ReviseQuotaResult
	t.Run("first revision keeps past schedules and evaluates policy", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			first, err = pool.ReviseQuota(ctx, tx, engine, firstInput)
			return err
		})
		if err != nil {
			t.Fatalf("revise quota: %v", err)
		}
		rev := first.Revision
		if rev.ID == "" || rev.EffectivePeriod != 3 ||
			rev.OldTargetAmount != 12000 || rev.NewTargetAmount != 14500 ||
			rev.OldInstallmentAmount != 1000 || rev.NewInstallmentAmount != 1250 ||
			rev.OldTermMonths != 12 || rev.NewTermMonths != 12 ||
			rev.PolicyVersion != revisionPolicyLabel || rev.ReasonCode != pool.ReasonCodeRevision {
			t.Fatalf("revision = %+v", rev)
		}
		if first.Quota.TargetAmount != 14500 || first.Quota.InstallmentAmount != 1250 ||
			first.Quota.InstallmentCount != 12 || first.Quota.PolicyVersion != revisionPolicyLabel {
			t.Errorf("updated quota = %+v", first.Quota)
		}

		var schedules []pool.Schedule
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			schedules, err = pool.ListSchedules(ctx, tx, quota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("list schedules after revision: %v", err)
		}
		if len(schedules) != 12 {
			t.Fatalf("schedule count = %d, want 12", len(schedules))
		}
		for _, schedule := range schedules {
			switch {
			case schedule.PeriodNo <= 2:
				if schedule.Status != "PAID" || schedule.Amount != 1000 {
					t.Errorf("past schedule %d = %+v, want PAID 1000", schedule.PeriodNo, schedule)
				}
			default:
				if schedule.Status != "PLANNED" || schedule.Amount != 1250 {
					t.Errorf("future schedule %d = %+v, want PLANNED 1250", schedule.PeriodNo, schedule)
				}
			}
		}
		if schedules[2].DueOn != "2030-03-31" {
			t.Errorf("future schedule due_on = %s, want unchanged 2030-03-31", schedules[2].DueOn)
		}

		assertPoolCount(t, ctx, db, "revision rows after first revision", 1,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "approved revision eval trace", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1 AND reason_code = 'POLICY_APPROVED'`,
			revisionPolicyKey)
		assertPoolCount(t, ctx, db, "policy.evaluate idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1`, policy.ScopeEvaluatePolicy)
		if first.EvaluationTraceID == "" || rev.PolicyVersion != revisionPolicyLabel {
			t.Fatalf("revision trace/label = %q/%q", first.EvaluationTraceID, rev.PolicyVersion)
		}
		var audit struct {
			actor, action, entityType, policyVersion, reasonCode string
			entityID                                             string
			metadata                                             []byte
		}
		err = db.QueryRow(ctx, `
			SELECT actor_ref, action, entity_type, entity_id::text, policy_version, reason_code, metadata
			FROM runtime.audit_logs
			WHERE action = $1 AND entity_id = $2::uuid`,
			pool.AuditActionQuotaRevised, rev.ID).Scan(
			&audit.actor, &audit.action, &audit.entityType, &audit.entityID,
			&audit.policyVersion, &audit.reasonCode, &audit.metadata,
		)
		if err != nil {
			t.Fatalf("query revision audit linkage: %v", err)
		}
		var auditMeta struct {
			Operation         string `json:"operation"`
			EntityID          string `json:"entity_id"`
			PoolID            string `json:"pool_id"`
			QuotaID           string `json:"quota_id"`
			PolicyVersion     string `json:"policy_version"`
			EvaluationTraceID string `json:"evaluation_trace_id"`
		}
		if err := json.Unmarshal(audit.metadata, &auditMeta); err != nil {
			t.Fatalf("decode revision audit metadata: %v", err)
		}
		if audit.actor != testPoolActor.Subject || audit.entityType != "quota_revision" ||
			audit.policyVersion != revisionPolicyLabel || audit.reasonCode != pool.ReasonCodeRevision ||
			auditMeta.Operation != pool.ReasonCodeRevision || auditMeta.EntityID != rev.ID ||
			auditMeta.PoolID != parentPool.ID || auditMeta.QuotaID != quota.ID ||
			auditMeta.PolicyVersion != revisionPolicyLabel ||
			auditMeta.EvaluationTraceID != first.EvaluationTraceID {
			t.Errorf("revision audit linkage = %+v meta=%+v", audit, auditMeta)
		}

		var replay pool.ReviseQuotaResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.ReviseQuota(ctx, tx, engine, firstInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay revision: %v", err)
		}
		if !replay.Replayed || replay.Revision.ID != rev.ID {
			t.Errorf("revision replay = %+v, want same revision marked replayed", replay)
		}

		conflicting := firstInput
		conflicting.NewTargetAmount = 16000
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.ReviseQuota(ctx, tx, engine, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting revision error = %v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("second revision extends future schedule", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			result, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey:       "revise-2",
				QuotaID:              quota.ID,
				EffectivePeriod:      5,
				NewTargetAmount:      18500,
				NewInstallmentAmount: 1400,
				NewTermMonths:        14,
				Actor:                testPoolActor,
			})
			if err != nil {
				return err
			}
			if result.Revision.PolicyVersion != revisionPolicyLabel ||
				result.Quota.InstallmentCount != 14 ||
				result.Quota.TargetAmount != 18500 ||
				result.Quota.InstallmentAmount != 1400 {
				t.Errorf("extended revision = %+v / quota %+v", result.Revision, result.Quota)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("second revision: %v", err)
		}
		var schedules []pool.Schedule
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			schedules, err = pool.ListSchedules(ctx, tx, quota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("list schedules after extension: %v", err)
		}
		if len(schedules) != 14 {
			t.Fatalf("schedule count = %d, want 14", len(schedules))
		}
		if schedules[12].PeriodNo != 13 || schedules[12].DueOn != "2031-01-31" ||
			schedules[12].Amount != 1400 || schedules[12].Status != "PLANNED" {
			t.Errorf("extended schedule 13 = %+v", schedules[12])
		}
		if schedules[13].PeriodNo != 14 || schedules[13].DueOn != "2031-02-28" ||
			schedules[13].Amount != 1400 || schedules[13].Status != "PLANNED" {
			t.Errorf("extended schedule 14 = %+v", schedules[13])
		}
		if schedules[3].Amount != 1250 || schedules[4].Amount != 1400 {
			t.Errorf("effective period boundary amounts = %d/%d, want 1250/1400",
				schedules[3].Amount, schedules[4].Amount)
		}
		assertPoolCount(t, ctx, db, "revision rows after second revision", 2,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, quota.ID)
	})

	t.Run("third revision shortens term by cancelling future rows", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			result, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey:       "revise-3",
				QuotaID:              quota.ID,
				EffectivePeriod:      6,
				NewTargetAmount:      10400,
				NewInstallmentAmount: 1500,
				NewTermMonths:        8,
				Actor:                testPoolActor,
			})
			if err != nil {
				return err
			}
			if result.Quota.InstallmentCount != 8 || result.Quota.InstallmentAmount != 1500 {
				t.Errorf("shortened quota = %+v", result.Quota)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("third revision: %v", err)
		}
		var schedules []pool.Schedule
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			schedules, err = pool.ListSchedules(ctx, tx, quota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("list schedules after shortening: %v", err)
		}
		if len(schedules) != 14 {
			t.Fatalf("schedule row count = %d, want 14 (cancelled, not deleted)", len(schedules))
		}
		for _, schedule := range schedules {
			switch {
			case schedule.PeriodNo <= 2:
				if schedule.Status != "PAID" || schedule.Amount != 1000 {
					t.Errorf("past schedule %d = %+v", schedule.PeriodNo, schedule)
				}
			case schedule.PeriodNo <= 4:
				if schedule.Status != "PLANNED" || schedule.Amount != 1250 {
					t.Errorf("prior-revision schedule %d = %+v, want untouched 1250", schedule.PeriodNo, schedule)
				}
			case schedule.PeriodNo == 5:
				if schedule.Status != "PLANNED" || schedule.Amount != 1400 {
					t.Errorf("before-effective schedule 5 = %+v, want untouched 1400", schedule)
				}
			case schedule.PeriodNo <= 8:
				if schedule.Status != "PLANNED" || schedule.Amount != 1500 {
					t.Errorf("active schedule %d = %+v, want PLANNED 1500", schedule.PeriodNo, schedule)
				}
			default:
				if schedule.Status != "CANCELLED" {
					t.Errorf("cancelled schedule %d = %+v, want CANCELLED", schedule.PeriodNo, schedule)
				}
			}
		}
		assertPoolCount(t, ctx, db, "revision rows after third revision", 3,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, quota.ID)
		var oldNewTarget int64
		if err := db.QueryRow(ctx, `
			SELECT new_target_amount::bigint FROM pool.revisions
			WHERE quota_id = $1::uuid ORDER BY created_at, id LIMIT 1`, quota.ID).Scan(&oldNewTarget); err != nil {
			t.Fatalf("query first revision: %v", err)
		}
		if oldNewTarget != 14500 {
			t.Errorf("first revision new_target_amount = %d, want unchanged 14500", oldNewTarget)
		}
	})

	t.Run("invalid and rejected revisions leave no rows", func(t *testing.T) {
		cases := []struct {
			name  string
			input pool.ReviseQuotaInput
			want  error
		}{
			{
				name: "term shorter than effective period",
				input: pool.ReviseQuotaInput{
					IdempotencyKey: "revise-bad-term", QuotaID: quota.ID, EffectivePeriod: 6,
					NewTargetAmount: 16000, NewInstallmentAmount: 1600, NewTermMonths: 5,
				},
				want: pool.ErrInvalidRevision,
			},
			{
				name: "no change",
				input: pool.ReviseQuotaInput{
					IdempotencyKey: "revise-no-change", QuotaID: quota.ID, EffectivePeriod: 6,
					NewTargetAmount: 10400, NewInstallmentAmount: 1500, NewTermMonths: 8,
				},
				want: pool.ErrInvalidRevision,
			},
			{
				name: "paid period in effective range",
				input: pool.ReviseQuotaInput{
					IdempotencyKey: "revise-paid-period", QuotaID: quota.ID, EffectivePeriod: 2,
					NewTargetAmount: 17000, NewInstallmentAmount: 1500, NewTermMonths: 8,
				},
				want: pool.ErrInvalidRevision,
			},
			{
				name: "policy rejected",
				input: pool.ReviseQuotaInput{
					IdempotencyKey: "revise-policy-rejected", QuotaID: quota.ID, EffectivePeriod: 6,
					NewTargetAmount: 10700, NewInstallmentAmount: 1600, NewTermMonths: 8,
					Actor: testPoolActor,
				},
				want: pool.ErrPolicyRejected,
			},
		}
		var auditCountBefore int
		if err := db.QueryRow(ctx, `
			SELECT count(*) FROM runtime.audit_logs
			WHERE action = $1 AND metadata->>'quota_id' = $2`,
			pool.AuditActionQuotaRevised, quota.ID).Scan(&auditCountBefore); err != nil {
			t.Fatalf("count revision audits before rejected cases: %v", err)
		}
		for _, tc := range cases {
			var traceCountBefore int
			if err := db.QueryRow(ctx, `SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, revisionPolicyKey).Scan(&traceCountBefore); err != nil {
				t.Fatalf("count traces before %s: %v", tc.name, err)
			}
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.ReviseQuota(ctx, tx, engine, tc.input)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
			var traceCountAfter int
			if err := db.QueryRow(ctx, `SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, revisionPolicyKey).Scan(&traceCountAfter); err != nil {
				t.Fatalf("count traces after %s: %v", tc.name, err)
			}
			if traceCountAfter != traceCountBefore {
				t.Errorf("%s wrote %d new traces after rollback", tc.name, traceCountAfter-traceCountBefore)
			}
		}
		var auditCountAfter int
		if err := db.QueryRow(ctx, `
			SELECT count(*) FROM runtime.audit_logs
			WHERE action = $1 AND metadata->>'quota_id' = $2`,
			pool.AuditActionQuotaRevised, quota.ID).Scan(&auditCountAfter); err != nil {
			t.Fatalf("count revision audits after rejected cases: %v", err)
		}
		if auditCountAfter != auditCountBefore {
			t.Errorf("rejected revisions wrote audit rows: before=%d after=%d", auditCountBefore, auditCountAfter)
		}
		assertPoolCount(t, ctx, db, "revision rows after rejected attempts", 3,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "quota state after rejected attempts", 1,
			`SELECT count(*) FROM pool.quotas WHERE id = $1::uuid AND installment_count = 8 AND target_amount = 10400`, quota.ID)
	})
}

func TestEarlyExit(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	parentPool := createActivePool(t, ctx, db, "pool-exit", pool.DeliveryStrategySequential)

	installmentQuota := createActiveQuota(t, ctx, db, parentPool.ID, "E-1")
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = 5000 WHERE id = $1::uuid`, installmentQuota.ID); err != nil {
		t.Fatalf("set installment quota paid amount: %v", err)
	}
	lumpQuota := createActiveQuota(t, ctx, db, parentPool.ID, "E-2")
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = 3000 WHERE id = $1::uuid`, lumpQuota.ID); err != nil {
		t.Fatalf("set lump quota paid amount: %v", err)
	}
	liquidityQuota := createActiveQuota(t, ctx, db, parentPool.ID, "E-3")
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = 2000 WHERE id = $1::uuid`, liquidityQuota.ID); err != nil {
		t.Fatalf("set liquidity quota paid amount: %v", err)
	}

	var installmentExit pool.Exit
	t.Run("installment early exit uses paid-in principal", func(t *testing.T) {
		input := pool.RequestExitInput{
			IdempotencyKey:     "exit-installments",
			QuotaID:            installmentQuota.ID,
			SettlementMode:     pool.SettlementModeInstallments,
			InstallmentTrigger: pool.InstallmentTriggerFixedDate,
			MaxMonths:          2,
			PrincipalBase:      5000,
			WithheldAmount:     500,
			SettlementAmount:   4500,
			PolicyVersion:      "v1",
			FirstDueOn:         "2030-05-01",
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			installmentExit, err = pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, input)
			return err
		})
		if err != nil {
			t.Fatalf("request installment exit: %v", err)
		}
		if installmentExit.ID == "" || installmentExit.State != pool.ExitStateRequested ||
			installmentExit.SettlementMode != pool.SettlementModeInstallments ||
			installmentExit.InstallmentTrigger != pool.InstallmentTriggerFixedDate ||
			installmentExit.MaxMonths != 2 || installmentExit.PrincipalBase != 5000 ||
			installmentExit.WithheldAmount != 500 || installmentExit.SettlementAmount != 4500 ||
			installmentExit.PaidAmount != 0 || installmentExit.ReasonCode != pool.ReasonCodeEarlyExit {
			t.Fatalf("installment exit = %+v", installmentExit)
		}
		if len(installmentExit.Installments) != 2 {
			t.Fatalf("installment count = %d, want 2", len(installmentExit.Installments))
		}
		wantAmounts := []int64{2250, 2250}
		wantDue := []string{"2030-05-01", "2030-06-01"}
		for i, inst := range installmentExit.Installments {
			if inst.InstallmentNo != int32(i+1) || inst.Amount != wantAmounts[i] ||
				inst.DueOn != wantDue[i] || inst.Status != pool.InstallmentStatusPlanned {
				t.Errorf("installment %d = %+v", i+1, inst)
			}
		}

		var replay pool.Exit
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay exit request: %v", err)
		}
		if !replay.Replayed || replay.ID != installmentExit.ID {
			t.Errorf("exit replay = %+v, want same id marked replayed", replay)
		}
		assertPoolCount(t, ctx, db, "exits after replay", 1,
			`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, installmentQuota.ID)
		assertPoolCount(t, ctx, db, "exit installments after replay", 2,
			`SELECT count(*) FROM pool.exit_installments WHERE exit_id = $1::uuid`, installmentExit.ID)

		conflicting := input
		conflicting.WithheldAmount = 400
		conflicting.SettlementAmount = 4600
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting exit error = %v, want ErrIdempotencyConflict", err)
		}

		duplicate := input
		duplicate.IdempotencyKey = "exit-installments-duplicate"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, duplicate)
			return err
		})
		if !errors.Is(err, pool.ErrExitInProgress) {
			t.Fatalf("duplicate exit error = %v, want ErrExitInProgress", err)
		}
	})

	t.Run("installment settlement updates paid amount and settles exit and quota", func(t *testing.T) {
		paidAt1 := time.Date(2030, 5, 5, 12, 0, 0, 0, time.UTC)
		var afterFirst pool.Exit
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			afterFirst, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: "settle-1",
				ExitID:         installmentExit.ID,
				InstallmentNo:  1,
				PaidAt:         &paidAt1,
			})
			return err
		})
		if err != nil {
			t.Fatalf("settle first installment: %v", err)
		}
		if afterFirst.State != pool.ExitStateSettling || afterFirst.PaidAmount != 2250 ||
			afterFirst.Installments[0].Status != pool.InstallmentStatusPaid ||
			afterFirst.Installments[0].PaidAt == nil ||
			!afterFirst.Installments[0].PaidAt.Equal(paidAt1) ||
			afterFirst.Installments[1].Status != pool.InstallmentStatusPlanned {
			t.Errorf("exit after first settlement = %+v", afterFirst)
		}

		paidAt2 := time.Date(2030, 6, 5, 12, 0, 0, 0, time.UTC)
		var settled pool.Exit
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			settled, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: "settle-2",
				ExitID:         installmentExit.ID,
				InstallmentNo:  2,
				PaidAt:         &paidAt2,
			})
			return err
		})
		if err != nil {
			t.Fatalf("settle second installment: %v", err)
		}
		if settled.State != pool.ExitStateSettled || settled.PaidAmount != 4500 ||
			settled.Installments[1].Status != pool.InstallmentStatusPaid {
			t.Errorf("settled exit = %+v", settled)
		}

		var settledQuota pool.Quota
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			settledQuota, err = pool.GetQuota(ctx, tx, installmentQuota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get quota after exit settlement: %v", err)
		}
		if settledQuota.State != pool.QuotaStateEarlyExitSettled {
			t.Errorf("quota state = %s, want EARLY_EXIT_SETTLED", settledQuota.State)
		}

		var replay pool.Exit
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: "settle-2",
				ExitID:         installmentExit.ID,
				InstallmentNo:  2,
				PaidAt:         &paidAt2,
			})
			return err
		})
		if err != nil {
			t.Fatalf("replay settlement: %v", err)
		}
		if !replay.Replayed || replay.State != pool.ExitStateSettled {
			t.Errorf("settlement replay = %+v, want settled replay", replay)
		}

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: "settle-again",
				ExitID:         installmentExit.ID,
				InstallmentNo:  2,
				PaidAt:         &paidAt2,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidExit) {
			t.Fatalf("settling paid installment error = %v, want ErrInvalidExit", err)
		}

		var loaded pool.Exit
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = pool.GetExit(ctx, tx, installmentExit.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get exit: %v", err)
		}
		if loaded.PaidAmount != 4500 || loaded.State != pool.ExitStateSettled || len(loaded.Installments) != 2 {
			t.Errorf("loaded exit = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.GetExit(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrExitNotFound) {
			t.Fatalf("missing exit error = %v, want ErrExitNotFound", err)
		}
	})

	t.Run("lump-sum exits are rejected until settlement exists", func(t *testing.T) {
		input := pool.RequestExitInput{
			IdempotencyKey:   "exit-lump-sum",
			QuotaID:          lumpQuota.ID,
			SettlementMode:   pool.SettlementModeLumpSum,
			PrincipalBase:    3000,
			WithheldAmount:   200,
			SettlementAmount: 2800,
			PolicyVersion:    "v1",
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, input)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidExit) {
			t.Fatalf("lump-sum request error = %v, want ErrInvalidExit", err)
		}
		assertPoolCount(t, ctx, db, "lump-sum exits", 0,
			`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, lumpQuota.ID)
		assertPoolCount(t, ctx, db, "lump-sum idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeRequestExit, "exit-lump-sum")
	})

	t.Run("liquidity-triggered installments have no due date", func(t *testing.T) {
		var exit pool.Exit
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			exit, err = pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, pool.RequestExitInput{
				IdempotencyKey:     "exit-liquidity",
				QuotaID:            liquidityQuota.ID,
				SettlementMode:     pool.SettlementModeInstallments,
				InstallmentTrigger: pool.InstallmentTriggerLiquidity,
				MaxMonths:          2,
				PrincipalBase:      2000,
				WithheldAmount:     0,
				SettlementAmount:   2000,
			})
			return err
		})
		if err != nil {
			t.Fatalf("request liquidity exit: %v", err)
		}
		if len(exit.Installments) != 2 || exit.Installments[0].DueOn != "" ||
			exit.Installments[0].Amount != 1000 || exit.Installments[1].Amount != 1000 {
			t.Errorf("liquidity exit installments = %+v", exit.Installments)
		}
	})

	t.Run("delinquent exit is rejected and active exit still settles normally", func(t *testing.T) {
		delinquentQuota := createActiveQuota(t, ctx, db, parentPool.ID, "E-5")
		if _, err := db.Exec(ctx, `
			UPDATE pool.quotas SET state = 'DELINQUENT', paid_amount = 1000 WHERE id = $1::uuid`,
			delinquentQuota.ID); err != nil {
			t.Fatalf("mark quota delinquent: %v", err)
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, pool.RequestExitInput{
				IdempotencyKey:   "exit-delinquent",
				QuotaID:          delinquentQuota.ID,
				SettlementMode:   pool.SettlementModeLumpSum,
				PrincipalBase:    1000,
				WithheldAmount:   0,
				SettlementAmount: 1000,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidExit) {
			t.Fatalf("delinquent exit error = %v, want ErrInvalidExit", err)
		}
		assertPoolCount(t, ctx, db, "exits for delinquent quota", 0,
			`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, delinquentQuota.ID)

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: "cure-delinquent-quota",
				QuotaID:        delinquentQuota.ID,
				TargetState:    pool.QuotaStateActive,
			})
			return err
		})
		if err != nil {
			t.Fatalf("cure delinquent quota: %v", err)
		}
		var exit pool.Exit
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			exit, err = pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, pool.RequestExitInput{
				IdempotencyKey:     "exit-delinquent-cured",
				QuotaID:            delinquentQuota.ID,
				SettlementMode:     pool.SettlementModeInstallments,
				InstallmentTrigger: pool.InstallmentTriggerFixedDate,
				MaxMonths:          1,
				PrincipalBase:      1000,
				WithheldAmount:     0,
				SettlementAmount:   1000,
				FirstDueOn:         "2030-05-01",
			})
			return err
		})
		if err != nil {
			t.Fatalf("request cured quota exit: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			exit, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: "settle-delinquent-cured",
				ExitID:         exit.ID,
				InstallmentNo:  1,
			})
			return err
		})
		if err != nil {
			t.Fatalf("settle cured quota exit: %v", err)
		}
		if exit.State != pool.ExitStateSettled {
			t.Errorf("cured exit state = %s, want SETTLED", exit.State)
		}
		var cured pool.Quota
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			cured, err = pool.GetQuota(ctx, tx, delinquentQuota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get cured quota: %v", err)
		}
		if cured.State != pool.QuotaStateEarlyExitSettled {
			t.Errorf("cured quota state = %s, want EARLY_EXIT_SETTLED", cured.State)
		}
	})

	t.Run("exit validation errors", func(t *testing.T) {
		other := createActiveQuota(t, ctx, db, parentPool.ID, "E-4")
		if _, err := db.Exec(ctx, `
			UPDATE pool.quotas SET paid_amount = 1000 WHERE id = $1::uuid`, other.ID); err != nil {
			t.Fatalf("set validation quota paid amount: %v", err)
		}
		base := pool.RequestExitInput{
			IdempotencyKey:   "exit-bad",
			QuotaID:          other.ID,
			SettlementMode:   pool.SettlementModeLumpSum,
			PrincipalBase:    1000,
			WithheldAmount:   100,
			SettlementAmount: 900,
		}
		cases := []struct {
			name   string
			mutate func(*pool.RequestExitInput)
			want   error
		}{
			{
				name: "principal not paid-in",
				mutate: func(in *pool.RequestExitInput) {
					in.PrincipalBase = 1100
					in.WithheldAmount = 100
					in.SettlementAmount = 1000
				},
				want: pool.ErrInvalidExit,
			},
			{
				name: "withheld plus settlement mismatch",
				mutate: func(in *pool.RequestExitInput) {
					in.WithheldAmount = 100
					in.SettlementAmount = 800
				},
				want: pool.ErrInvalidExit,
			},
			{
				name: "lump sum with trigger",
				mutate: func(in *pool.RequestExitInput) {
					in.InstallmentTrigger = pool.InstallmentTriggerFixedDate
				},
				want: pool.ErrInvalidExit,
			},
			{
				name: "installments missing trigger",
				mutate: func(in *pool.RequestExitInput) {
					in.SettlementMode = pool.SettlementModeInstallments
					in.MaxMonths = 2
				},
				want: pool.ErrInvalidExit,
			},
			{
				name: "installment count exceeds amount",
				mutate: func(in *pool.RequestExitInput) {
					in.SettlementMode = pool.SettlementModeInstallments
					in.InstallmentTrigger = pool.InstallmentTriggerFixedDate
					in.MaxMonths = 2000
				},
				want: pool.ErrInvalidExit,
			},
			{
				name: "bad settlement mode",
				mutate: func(in *pool.RequestExitInput) {
					in.SettlementMode = "UNKNOWN"
				},
				want: pool.ErrInvalidExit,
			},
		}
		for i, tc := range cases {
			input := base
			input.IdempotencyKey = "exit-bad-" + string(rune('a'+i))
			tc.mutate(&input)
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.RequestExit(ctx, tx, pool.StubCollateralGate{}, input)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
		}
		assertPoolCount(t, ctx, db, "exits for validation quota", 0,
			`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, other.ID)
	})
}

func TestQuotaRevisionRejectsInconsistentScheduleAndFees(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}
	parentPool := createActivePool(t, ctx, db, "pool-revision-invalid", pool.DeliveryStrategySequential)
	bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, "pool.revision.invalid",
		`actor.subject != "" && mutation.operation == "REVISION"`, policy.OperationRevision)

	t.Run("target and schedule mismatch is rejected", func(t *testing.T) {
		quota := createActiveQuota(t, ctx, db, parentPool.ID, "RI-1")
		for _, tc := range []struct {
			name   string
			key    string
			target int64
		}{
			{name: "schedule sum short of target", key: "rev-invalid-short", target: 13000},
			{name: "schedule sum over target", key: "rev-invalid-over", target: 11000},
		} {
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
					IdempotencyKey:       tc.key,
					QuotaID:              quota.ID,
					EffectivePeriod:      3,
					NewTargetAmount:      tc.target,
					NewInstallmentAmount: 1000,
					NewTermMonths:        12,
					Actor:                testPoolActor,
				})
				return err
			})
			if !errors.Is(err, pool.ErrInvalidRevision) {
				t.Errorf("%s error = %v, want ErrInvalidRevision", tc.name, err)
			}
		}
		assertPoolCount(t, ctx, db, "revisions after mismatched target", 0,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "unchanged quota after mismatched target", 1,
			`SELECT count(*) FROM pool.quotas WHERE id = $1::uuid AND target_amount = 12000 AND installment_count = 12`, quota.ID)
		assertPoolCount(t, ctx, db, "unchanged schedules after mismatched target", 12,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid AND status = 'PLANNED' AND amount = 1000`, quota.ID)
	})

	t.Run("fee row divergence is rejected instead of redistributed", func(t *testing.T) {
		var feeQuota pool.Quota
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			feeQuota, err = pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
				IdempotencyKey:        "create-revision-fee-quota",
				PoolID:                parentPool.ID,
				QuotaNo:               "RI-FEE",
				ParticipantID:         testQuotaOne,
				TargetAmount:          12000,
				InstallmentAmount:     1000,
				InstallmentCount:      12,
				TargetPeriod:          3,
				ParticipationFeeFixed: 1200,
			})
			if err != nil {
				return err
			}
			feeQuota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: "activate-revision-fee-quota",
				QuotaID:        feeQuota.ID,
				TargetState:    pool.QuotaStateActive,
			})
			return err
		})
		if err != nil {
			t.Fatalf("create fee quota: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey:       "rev-invalid-fee",
				QuotaID:              feeQuota.ID,
				EffectivePeriod:      6,
				NewTargetAmount:      6250,
				NewInstallmentAmount: 1250,
				NewTermMonths:        6,
				Actor:                testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidRevision) {
			t.Fatalf("fee divergence revision error = %v, want ErrInvalidRevision", err)
		}
		assertPoolCount(t, ctx, db, "revisions after fee divergence", 0,
			`SELECT count(*) FROM pool.revisions WHERE quota_id = $1::uuid`, feeQuota.ID)
		assertPoolCount(t, ctx, db, "unchanged fee schedule rows", 12,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid AND status = 'PLANNED' AND amount = 1000 AND fee_amount = 100`, feeQuota.ID)
		assertPoolCount(t, ctx, db, "unchanged fee quota terms", 1,
			`SELECT count(*) FROM pool.quotas WHERE id = $1::uuid AND target_amount = 12000 AND installment_count = 12 AND participation_fee_total = 1200`, feeQuota.ID)
	})
}
