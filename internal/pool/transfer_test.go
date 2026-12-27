package pool_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestTransferStateTransitions(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{pool.TransferStateRequested, pool.TransferStateCollateralVerified, true},
		{pool.TransferStateCollateralVerified, pool.TransferStateApproved, true},
		{pool.TransferStateApproved, pool.TransferStateCompleted, true},
		{pool.TransferStateRequested, pool.TransferStateApproved, false},
		{pool.TransferStateRequested, pool.TransferStateCompleted, false},
		{pool.TransferStateCompleted, pool.TransferStateApproved, false},
		{pool.TransferStateCompleted, pool.TransferStateCancelled, false},
		{pool.TransferStateRequested, pool.TransferStateCancelled, true},
		{pool.TransferStateApproved, pool.TransferStateCancelled, true},
		{"UNKNOWN", pool.TransferStateRequested, false},
	}
	for _, tc := range cases {
		if got := pool.CanTransitionTransferState(tc.from, tc.to); got != tc.want {
			t.Errorf("transfer transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestTransferQuota(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}

	parentPool := createActivePool(t, ctx, db, "pool-transfer", pool.DeliveryStrategySequential)
	quota := createActiveQuota(t, ctx, db, parentPool.ID, "T-1")
	const transferPolicyKey = "pool.transfer.eligible"
	transferPolicyLabel := bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, transferPolicyKey,
		`(quota.state == "ACTIVE" || quota.state == "DELIVERED") && pool.delivery_strategy == "SEQUENTIAL" && mutation.operation == "TRANSFER" && actor.subject == "test-actor"`,
		policy.OperationTransfer)

	receiver := "22222222-2222-2222-2222-222222222222"
	gate := &recordingCollateralGate{}
	input := pool.TransferQuotaInput{
		IdempotencyKey:  "transfer-1",
		QuotaID:         quota.ID,
		ToParticipantID: receiver,
		TransferFee:     250,
		FeePayer:        pool.FeePayerTransferor,
		Actor:           testPoolActor,
	}

	var completed pool.TransferQuotaResult
	t.Run("transfer completes atomically with policy and collateral gate", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			completed, err = pool.TransferQuota(ctx, tx, engine, gate, input)
			return err
		})
		if err != nil {
			t.Fatalf("transfer quota: %v", err)
		}
		transfer := completed.Transfer
		if transfer.ID == "" || transfer.QuotaID != quota.ID ||
			transfer.FromParticipantID != quota.ParticipantID || transfer.ToParticipantID != receiver ||
			transfer.TransferFee != 250 || transfer.FeePayer != pool.FeePayerTransferor ||
			transfer.Currency != "TRY" || transfer.Scale != 2 ||
			transfer.State != pool.TransferStateCompleted ||
			transfer.PolicyVersion != transferPolicyLabel ||
			transfer.ReasonCode != pool.ReasonCodeTransfer ||
			transfer.CompletedAt == nil || transfer.CompletedAt.Before(transfer.CreatedAt) {
			t.Fatalf("transfer result = %+v", transfer)
		}
		if completed.EvaluationTraceID == "" {
			t.Error("evaluation_trace_id is empty after policy-approved transfer")
		}
		updated := completed.Quota
		if updated.ID != quota.ID || updated.ParticipantID != receiver ||
			updated.State != pool.QuotaStateActive ||
			updated.TargetAmount != quota.TargetAmount ||
			updated.InstallmentAmount != quota.InstallmentAmount ||
			updated.InstallmentCount != quota.InstallmentCount ||
			updated.PolicyVersion != quota.PolicyVersion {
			t.Errorf("quota after transfer = %+v, want same quota id and terms with new participant", updated)
		}

		if gate.calls != 1 {
			t.Fatalf("collateral gate calls = %d, want 1", gate.calls)
		}
		last := gate.last
		if last.TransferID != transfer.ID || last.Quota.ID != quota.ID ||
			last.Quota.State != pool.QuotaStateActive || last.Pool.ID != parentPool.ID ||
			last.FromParticipantID != quota.ParticipantID || last.ToParticipantID != receiver ||
			last.TransferFee != 250 || last.FeePayer != pool.FeePayerTransferor {
			t.Errorf("collateral gate input = %+v", last)
		}

		assertPoolCount(t, ctx, db, "transfers after transfer", 1,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "approved transfer traces", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1 AND reason_code = 'POLICY_APPROVED'`,
			transferPolicyKey)
		assertPoolCount(t, ctx, db, "transfer idempotency rows", 1,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeTransferQuota, input.IdempotencyKey)
		assertPoolCount(t, ctx, db, "transfer policy evaluate rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1`, policy.ScopeEvaluatePolicy)
		var traceID string
		if err := db.QueryRow(ctx, `
			SELECT id::text FROM policy.eval_traces WHERE policy_key = $1`, transferPolicyKey).Scan(&traceID); err != nil {
			t.Fatalf("query transfer trace: %v", err)
		}
		if traceID != completed.EvaluationTraceID {
			t.Errorf("stored trace id = %s, want %s", traceID, completed.EvaluationTraceID)
		}
		var audit struct {
			actor, action, entityType, policyVersion, reasonCode string
			metadata                                             []byte
		}
		err = db.QueryRow(ctx, `
			SELECT actor_ref, action, entity_type, policy_version, reason_code, metadata
			FROM runtime.audit_logs
			WHERE action = $1 AND entity_id = $2::uuid`,
			pool.AuditActionQuotaTransferred, transfer.ID).Scan(
			&audit.actor, &audit.action, &audit.entityType,
			&audit.policyVersion, &audit.reasonCode, &audit.metadata,
		)
		if err != nil {
			t.Fatalf("query transfer audit linkage: %v", err)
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
			t.Fatalf("decode transfer audit metadata: %v", err)
		}
		if audit.actor != testPoolActor.Subject || audit.entityType != "quota_transfer" ||
			audit.policyVersion != transferPolicyLabel || audit.reasonCode != pool.ReasonCodeTransfer ||
			auditMeta.Operation != pool.ReasonCodeTransfer || auditMeta.EntityID != transfer.ID ||
			auditMeta.PoolID != parentPool.ID || auditMeta.QuotaID != quota.ID ||
			auditMeta.PolicyVersion != transferPolicyLabel ||
			auditMeta.EvaluationTraceID != completed.EvaluationTraceID {
			t.Errorf("transfer audit linkage = %+v meta=%+v", audit, auditMeta)
		}

		var loaded pool.Transfer
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			loaded, err = pool.GetTransfer(ctx, tx, transfer.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get transfer: %v", err)
		}
		if loaded.ID != transfer.ID || loaded.QuotaID != quota.ID ||
			loaded.FromParticipantID != quota.ParticipantID ||
			loaded.ToParticipantID != receiver || loaded.TransferFee != 250 ||
			loaded.FeePayer != pool.FeePayerTransferor || loaded.State != pool.TransferStateCompleted ||
			loaded.PolicyVersion != transferPolicyLabel ||
			loaded.CompletedAt == nil || !loaded.CompletedAt.Equal(*transfer.CompletedAt) {
			t.Errorf("loaded transfer = %+v", loaded)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.GetTransfer(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrTransferNotFound) {
			t.Fatalf("missing transfer error = %v, want ErrTransferNotFound", err)
		}

		var replay pool.TransferQuotaResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = pool.TransferQuota(ctx, tx, engine, gate, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay transfer: %v", err)
		}
		if !replay.Replayed || replay.Transfer.ID != transfer.ID ||
			replay.Transfer.State != pool.TransferStateCompleted ||
			replay.Quota.ID != quota.ID || replay.Quota.ParticipantID != receiver ||
			replay.EvaluationTraceID != completed.EvaluationTraceID {
			t.Errorf("transfer replay = %+v, want same completed transfer", replay)
		}
		if gate.calls != 1 {
			t.Errorf("collateral gate calls after replay = %d, want 1", gate.calls)
		}
		assertPoolCount(t, ctx, db, "transfers after replay", 1,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, db, "traces after replay", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, transferPolicyKey)
		assertPoolCount(t, ctx, db, "transfer audit rows after replay", 1,
			`SELECT count(*) FROM runtime.audit_logs WHERE action = $1 AND entity_id = $2::uuid`,
			pool.AuditActionQuotaTransferred, transfer.ID)

		conflicting := input
		conflicting.ToParticipantID = "33333333-3333-3333-3333-333333333333"
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, gate, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting transfer error = %v, want ErrIdempotencyConflict", err)
		}
		if gate.calls != 1 {
			t.Errorf("collateral gate calls after conflict = %d, want 1", gate.calls)
		}
	})

	t.Run("unbound pool transfer fails closed", func(t *testing.T) {
		unboundPool := createActivePool(t, ctx, db, "pool-transfer-unbound", pool.DeliveryStrategySequential)
		second := createActiveQuota(t, ctx, db, unboundPool.ID, "T-UNBOUND")
		noPolicyReceiver := "33333333-3333-3333-3333-333333333333"
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
				IdempotencyKey:  "transfer-unbound",
				QuotaID:         second.ID,
				ToParticipantID: noPolicyReceiver,
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           testPoolActor,
			})
			return err
		})
		if !errors.Is(err, policy.ErrBindingNotFound) {
			t.Fatalf("unbound transfer error = %v, want ErrBindingNotFound", err)
		}
		assertPoolCount(t, ctx, db, "transfers on unbound pool", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, second.ID)
	})

	t.Run("gate failure rolls back transfer, claim, quota, and policy trace", func(t *testing.T) {
		third := createActiveQuota(t, ctx, db, parentPool.ID, "T-3")
		gateErr := errors.New("lien has not moved to transferee")
		failGate := &recordingCollateralGate{err: gateErr}
		failReceiver := "44444444-4444-4444-4444-444444444444"
		failInput := pool.TransferQuotaInput{
			IdempotencyKey:  "transfer-gate-fail",
			QuotaID:         third.ID,
			ToParticipantID: failReceiver,
			TransferFee:     100,
			FeePayer:        pool.FeePayerTransferee,
			Actor:           testPoolActor,
		}
		traceCountBefore := countTransferTraces(t, ctx, db, transferPolicyKey)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, failGate, failInput)
			return err
		})
		if !errors.Is(err, pool.ErrCollateralNotVerified) {
			t.Fatalf("gate failure error = %v, want ErrCollateralNotVerified", err)
		}
		if !errors.Is(err, gateErr) {
			t.Errorf("gate failure error = %v, want original gate error wrapped", err)
		}
		if failGate.calls != 1 {
			t.Errorf("failing gate calls = %d, want 1", failGate.calls)
		}
		var unchanged pool.Quota
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			unchanged, err = pool.GetQuota(ctx, tx, third.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get quota after gate failure: %v", err)
		}
		if unchanged.ParticipantID != third.ParticipantID || unchanged.State != pool.QuotaStateActive {
			t.Errorf("quota after gate failure = %+v, want unchanged participant and state", unchanged)
		}
		assertPoolCount(t, ctx, db, "transfers after gate failure", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, third.ID)
		assertPoolCount(t, ctx, db, "traces after gate failure", traceCountBefore,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, transferPolicyKey)
		assertPoolCount(t, ctx, db, "gate failure idempotency claim rolled back", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeTransferQuota, failInput.IdempotencyKey)
		assertPoolCount(t, ctx, db, "gate failure audit rollback", 0,
			`SELECT count(*) FROM runtime.audit_logs
			 WHERE action = $1 AND metadata->>'quota_id' = $2`,
			pool.AuditActionQuotaTransferred, third.ID)

		successGate := &recordingCollateralGate{}
		var retried pool.TransferQuotaResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			retried, err = pool.TransferQuota(ctx, tx, engine, successGate, failInput)
			return err
		})
		if err != nil {
			t.Fatalf("retry after rolled-back gate failure: %v", err)
		}
		if retried.Replayed || retried.Transfer.State != pool.TransferStateCompleted ||
			retried.Quota.ParticipantID != failReceiver {
			t.Errorf("retried transfer = %+v", retried)
		}
		if successGate.calls != 1 {
			t.Errorf("success gate calls = %d, want 1", successGate.calls)
		}
		assertPoolCount(t, ctx, db, "traces after retry", traceCountBefore+1,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, transferPolicyKey)
	})

	t.Run("policy rejection changes nothing", func(t *testing.T) {
		rejectPool := createActivePool(t, ctx, db, "pool-transfer-reject", pool.DeliveryStrategySequential)
		const rejectPolicyKey = "pool.transfer.reject"
		bindPoolTestPolicy(t, ctx, db, engine, rejectPool.ID, rejectPolicyKey,
			`mutation.operation == "TRANSFER" && mutation.transfer_fee.amount > 1000`, policy.OperationTransfer)
		fourth := createActiveQuota(t, ctx, db, rejectPool.ID, "T-4")
		rejectGate := &recordingCollateralGate{}
		rejectInput := pool.TransferQuotaInput{
			IdempotencyKey:  "transfer-policy-reject",
			QuotaID:         fourth.ID,
			ToParticipantID: "55555555-5555-5555-5555-555555555555",
			TransferFee:     0,
			FeePayer:        pool.FeePayerNone,
			Actor:           testPoolActor,
		}
		traceCountBefore := countTransferTraces(t, ctx, db, rejectPolicyKey)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, rejectGate, rejectInput)
			return err
		})
		if !errors.Is(err, pool.ErrPolicyRejected) {
			t.Fatalf("policy rejection error = %v, want ErrPolicyRejected", err)
		}
		if rejectGate.calls != 0 {
			t.Errorf("gate calls after policy rejection = %d, want 0", rejectGate.calls)
		}
		var unchanged pool.Quota
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			unchanged, err = pool.GetQuota(ctx, tx, fourth.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get quota after policy rejection: %v", err)
		}
		if unchanged.ParticipantID != fourth.ParticipantID || unchanged.State != pool.QuotaStateActive {
			t.Errorf("quota after policy rejection = %+v, want unchanged", unchanged)
		}
		assertPoolCount(t, ctx, db, "transfers after policy rejection", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, fourth.ID)
		assertPoolCount(t, ctx, db, "traces after policy rejection rollback", traceCountBefore,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, rejectPolicyKey)
		assertPoolCount(t, ctx, db, "policy rejection idempotency claim rolled back", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeTransferQuota, rejectInput.IdempotencyKey)
		assertPoolCount(t, ctx, db, "policy rejection audit rollback", 0,
			`SELECT count(*) FROM runtime.audit_logs
			 WHERE action = $1 AND metadata->>'quota_id' = $2`,
			pool.AuditActionQuotaTransferred, fourth.ID)
	})

	t.Run("transfer validation errors", func(t *testing.T) {
		fifth := createActiveQuota(t, ctx, db, parentPool.ID, "T-5")
		base := pool.TransferQuotaInput{
			IdempotencyKey:  "transfer-invalid",
			QuotaID:         fifth.ID,
			ToParticipantID: "66666666-6666-6666-6666-666666666666",
			TransferFee:     100,
			FeePayer:        pool.FeePayerTransferor,
			Actor:           testPoolActor,
		}
		cases := []struct {
			name      string
			mutate    func(*pool.TransferQuotaInput)
			nilGate   bool
			nilEngine bool
			want      error
		}{
			{
				name:   "same participant",
				mutate: func(in *pool.TransferQuotaInput) { in.ToParticipantID = fifth.ParticipantID },
				want:   pool.ErrInvalidTransfer,
			},
			{
				name:   "invalid destination",
				mutate: func(in *pool.TransferQuotaInput) { in.ToParticipantID = "not-a-uuid" },
				want:   pool.ErrInvalidInput,
			},
			{
				name:   "negative fee",
				mutate: func(in *pool.TransferQuotaInput) { in.TransferFee = -1 },
				want:   pool.ErrInvalidTransfer,
			},
			{
				name: "none payer with fee",
				mutate: func(in *pool.TransferQuotaInput) {
					in.FeePayer = pool.FeePayerNone
				},
				want: pool.ErrInvalidTransfer,
			},
			{
				name: "named payer without fee",
				mutate: func(in *pool.TransferQuotaInput) {
					in.TransferFee = 0
				},
				want: pool.ErrInvalidTransfer,
			},
			{
				name:   "unknown payer",
				mutate: func(in *pool.TransferQuotaInput) { in.FeePayer = "OTHER" },
				want:   pool.ErrInvalidTransfer,
			},
			{
				name:    "nil gate",
				mutate:  func(*pool.TransferQuotaInput) {},
				nilGate: true,
				want:    pool.ErrInvalidInput,
			},
			{
				name:      "nil engine",
				mutate:    func(*pool.TransferQuotaInput) {},
				nilEngine: true,
				want:      pool.ErrInvalidInput,
			},
		}
		for i, tc := range cases {
			in := base
			in.IdempotencyKey = fmt.Sprintf("transfer-invalid-%d", i)
			tc.mutate(&in)
			var gate pool.CollateralGate = &recordingCollateralGate{}
			if tc.nilGate {
				gate = nil
			}
			eng := engine
			if tc.nilEngine {
				eng = nil
			}
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.TransferQuota(ctx, tx, eng, gate, in)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("%s error = %v, want %v", tc.name, err, tc.want)
			}
		}
		assertPoolCount(t, ctx, db, "transfers after invalid requests", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, fifth.ID)
		assertPoolCount(t, ctx, db, "invalid request idempotency rows", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key LIKE 'transfer-invalid-%'`,
			pool.ScopeTransferQuota)
		var unchanged pool.Quota
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			unchanged, err = pool.GetQuota(ctx, tx, fifth.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get quota after invalid requests: %v", err)
		}
		if unchanged.ParticipantID != fifth.ParticipantID || unchanged.State != pool.QuotaStateActive {
			t.Errorf("quota after invalid requests = %+v, want unchanged", unchanged)
		}

		pending := createQuota(t, ctx, db, parentPool.ID, "T-PENDING")
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
				IdempotencyKey:  "transfer-pending-quota",
				QuotaID:         pending.ID,
				ToParticipantID: base.ToParticipantID,
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("pending quota transfer error = %v, want ErrInvalidTransition", err)
		}
		assertPoolCount(t, ctx, db, "pending quota transfers", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, pending.ID)

		_, err = pool.TransferQuota(ctx, nil, engine, pool.StubCollateralGate{}, base)
		if !errors.Is(err, pool.ErrInvalidInput) {
			t.Fatalf("nil transaction error = %v, want ErrInvalidInput", err)
		}
	})

	t.Run("open transfer and delivered quota use collateral gate", func(t *testing.T) {
		sixth := createActiveQuota(t, ctx, db, parentPool.ID, "T-6")
		var openTransferID string
		err := db.QueryRow(ctx, `
			INSERT INTO pool.transfers (
				quota_id, from_participant_id, to_participant_id,
				transfer_fee, fee_payer, currency, amount_scale,
				state, policy_version, reason_code
			)
			VALUES ($1::uuid, $2::uuid, $3::uuid, 0, 'NONE', $4, $5, 'REQUESTED', 'v1', 'TRANSFER')
			RETURNING id::text`,
			sixth.ID, sixth.ParticipantID, "77777777-7777-7777-7777-777777777777",
			sixth.Currency, sixth.Scale,
		).Scan(&openTransferID)
		if err != nil {
			t.Fatalf("insert open transfer: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
				IdempotencyKey:  "transfer-open-conflict",
				QuotaID:         sixth.ID,
				ToParticipantID: "88888888-8888-8888-8888-888888888888",
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrTransferInProgress) {
			t.Fatalf("open transfer conflict error = %v, want ErrTransferInProgress", err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM pool.transfers WHERE id = $1::uuid`, openTransferID); err != nil {
			t.Fatalf("delete open transfer: %v", err)
		}

		delivered := createActiveQuota(t, ctx, db, parentPool.ID, "T-DELIVERED")
		for _, targetState := range []string{
			pool.QuotaStateEligible,
			pool.QuotaStateScheduled,
			pool.QuotaStateDelivered,
		} {
			state := targetState
			err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
					IdempotencyKey: "transfer-deliver-" + delivered.ID + "-" + state,
					QuotaID:        delivered.ID,
					TargetState:    state,
				})
				return err
			})
			if err != nil {
				t.Fatalf("transition delivered quota to %s: %v", state, err)
			}
		}

		deliveredReceiver := "99999999-9999-9999-9999-999999999999"
		deliveredInput := pool.TransferQuotaInput{
			IdempotencyKey:  "transfer-delivered",
			QuotaID:         delivered.ID,
			ToParticipantID: deliveredReceiver,
			TransferFee:     0,
			FeePayer:        pool.FeePayerNone,
			Actor:           testPoolActor,
		}
		gateErr := errors.New("delivered quota needs collateral transfer")
		failGate := &recordingCollateralGate{err: gateErr}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, failGate, deliveredInput)
			return err
		})
		if !errors.Is(err, pool.ErrCollateralNotVerified) {
			t.Fatalf("delivered gate failure error = %v, want ErrCollateralNotVerified", err)
		}
		if failGate.calls != 1 || failGate.last.Quota.State != pool.QuotaStateDelivered {
			t.Errorf("delivered gate input = calls %d last %+v, want delivered quota", failGate.calls, failGate.last)
		}
		assertPoolCount(t, ctx, db, "delivered gate failure transfers", 0,
			`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, delivered.ID)

		var result pool.TransferQuotaResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, deliveredInput)
			return err
		})
		if err != nil {
			t.Fatalf("delivered transfer with stub gate: %v", err)
		}
		if result.Transfer.State != pool.TransferStateCompleted ||
			result.Transfer.PolicyVersion != transferPolicyLabel ||
			result.Quota.ID != delivered.ID ||
			result.Quota.ParticipantID != deliveredReceiver ||
			result.Quota.State != pool.QuotaStateDelivered {
			t.Errorf("delivered transfer result = %+v", result)
		}
	})
}

type recordingCollateralGate struct {
	pool.StubCollateralGate
	calls int
	last  pool.CollateralCheckInput
	err   error
}

func (g *recordingCollateralGate) VerifyTransferCollateral(
	_ context.Context,
	tx *database.Tx,
	input pool.CollateralCheckInput,
) error {
	g.calls++
	g.last = input
	if tx == nil {
		return errors.New("collateral gate called without transaction")
	}
	return g.err
}

func countTransferTraces(t *testing.T, ctx context.Context, db *pgxpool.Pool, policyKey string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey).Scan(&count); err != nil {
		t.Fatalf("count transfer traces: %v", err)
	}
	return count
}
