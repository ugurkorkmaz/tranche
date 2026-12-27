package ledger_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

func TestLedgerCore(t *testing.T) {
	pool, _ := openLedgerTestPool(t)
	ctx := context.Background()

	t.Run("chart of accounts", func(t *testing.T) {
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			accounts, err := ledger.ListAccounts(ctx, tx)
			if err != nil {
				return err
			}
			if len(accounts) != 14 {
				return fmt.Errorf("accounts len = %d, want 14", len(accounts))
			}
			codes := make([]string, 0, len(accounts))
			for _, account := range accounts {
				codes = append(codes, account.Code)
			}
			want := []string{
				"bridge_clearing", "bridge_fee_expense", "bridge_payable",
				"escrow_collateral", "exit_settlement", "opening_balance_equity",
				"org_fee_receivable", "org_fee_revenue", "participant_savings",
				"pool_cash", "pool_retained_surplus", "reserve_buffer",
				"test_asset", "test_liability",
			}
			if strings.Join(codes, ",") != strings.Join(want, ",") {
				return fmt.Errorf("account codes = %v, want %v", codes, want)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("list accounts: %v", err)
		}
	})

	t.Run("post transaction and replay", func(t *testing.T) {
		occurred := time.Date(2030, 1, 15, 10, 0, 0, 0, time.UTC)
		input := ledger.PostTransactionInput{
			IdempotencyKey: "post-key-1",
			TransactionInput: ledger.TransactionInput{
				Reference:     "INV-1",
				Description:   "test balanced posting",
				Currency:      "TRY",
				Scale:         2,
				PolicyVersion: "v1",
				ReasonCode:    "FUNDED_BY_RESERVE",
				OccurredAt:    &occurred,
				Postings: []ledger.PostingInput{
					{AccountCode: "test_asset", Debit: 1000},
					{AccountCode: "test_liability", Credit: 1000},
				},
			},
		}

		var first ledger.PostTransactionResult
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			first, err = ledger.PostTransaction(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("post transaction: %v", err)
		}
		if first.Replayed {
			t.Fatal("first post reported as replay")
		}
		if first.Transaction.ID == "" || len(first.Transaction.Entries) != 2 {
			t.Fatalf("posted transaction = %+v, want id and 2 entries", first.Transaction)
		}
		if first.Transaction.Entries[0].AccountCode != "test_asset" ||
			first.Transaction.Entries[0].Debit != 1000 || first.Transaction.Entries[0].Credit != 0 {
			t.Errorf("entry 1 = %+v, want test_asset debit 1000", first.Transaction.Entries[0])
		}
		if first.Transaction.Entries[1].AccountCode != "test_liability" ||
			first.Transaction.Entries[1].Debit != 0 || first.Transaction.Entries[1].Credit != 1000 {
			t.Errorf("entry 2 = %+v, want test_liability credit 1000", first.Transaction.Entries[1])
		}
		if first.Transaction.Currency != "TRY" || first.Transaction.Scale != 2 {
			t.Errorf("currency/scale = %s/%d, want TRY/2", first.Transaction.Currency, first.Transaction.Scale)
		}

		var second ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			second, err = ledger.PostTransaction(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay transaction: %v", err)
		}
		if !second.Replayed {
			t.Fatal("second post was not reported as replay")
		}
		if second.Transaction.ID != first.Transaction.ID {
			t.Errorf("replay id = %s, want %s", second.Transaction.ID, first.Transaction.ID)
		}
		assertCount(t, ctx, pool, "transactions", 1,
			`SELECT count(*) FROM ledger.transactions WHERE idempotency_key = $1`, "post-key-1")
		assertCount(t, ctx, pool, "entries", 2,
			`SELECT count(*) FROM ledger.entries WHERE transaction_id = $1::uuid`, first.Transaction.ID)
		assertCount(t, ctx, pool, "idempotency_keys", 1,
			`SELECT count(*) FROM ledger.idempotency_keys
			 WHERE scope = $1 AND idempotency_key = $2 AND completed_at IS NOT NULL`,
			ledger.ScopePostTransaction, "post-key-1")

		conflicting := input
		conflicting.Postings = []ledger.PostingInput{
			{AccountCode: "test_asset", Debit: 2000},
			{AccountCode: "test_liability", Credit: 2000},
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.PostTransaction(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting key error = %v, want ErrIdempotencyConflict", err)
		}

		unbalanced := input
		unbalanced.IdempotencyKey = "post-unbalanced"
		unbalanced.Postings = []ledger.PostingInput{
			{AccountCode: "test_asset", Debit: 1000},
			{AccountCode: "test_liability", Credit: 900},
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.PostTransaction(ctx, tx, unbalanced)
			return err
		})
		if !errors.Is(err, ledger.ErrUnbalancedTransaction) {
			t.Fatalf("unbalanced error = %v, want ErrUnbalancedTransaction", err)
		}
		assertCount(t, ctx, pool, "unbalanced idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE idempotency_key = $1`, "post-unbalanced")

		doubleSided := input
		doubleSided.IdempotencyKey = "post-double-sided"
		doubleSided.Postings = []ledger.PostingInput{
			{AccountCode: "test_asset", Debit: 1000, Credit: 1000},
			{AccountCode: "test_liability", Credit: 1000},
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.PostTransaction(ctx, tx, doubleSided)
			return err
		})
		if err == nil {
			t.Fatal("posting with both debit and credit succeeded")
		}

		missingAccount := input
		missingAccount.IdempotencyKey = "post-missing-account"
		missingAccount.Postings = []ledger.PostingInput{
			{AccountCode: "missing_account", Debit: 1000},
			{AccountCode: "test_liability", Credit: 1000},
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.PostTransaction(ctx, tx, missingAccount)
			return err
		})
		if !errors.Is(err, ledger.ErrAccountNotFound) {
			t.Fatalf("missing account error = %v, want ErrAccountNotFound", err)
		}
		assertCount(t, ctx, pool, "missing account idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE idempotency_key = $1`, "post-missing-account")

		var loaded ledger.Transaction
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			loaded, err = ledger.GetTransaction(ctx, tx, first.Transaction.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get transaction: %v", err)
		}
		if loaded.ID != first.Transaction.ID || len(loaded.Entries) != 2 {
			t.Errorf("loaded transaction = %+v, want matching entries", loaded)
		}

		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.GetTransaction(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, ledger.ErrTransactionNotFound) {
			t.Fatalf("missing transaction error = %v, want ErrTransactionNotFound", err)
		}
	})

	t.Run("posting inside caller command", func(t *testing.T) {
		occurred := time.Date(2030, 2, 10, 12, 0, 0, 0, time.UTC)
		const (
			scope = "test.command"
			key   = "cmd-1"
		)
		requestHash := []byte("command-request-hash")
		var posted ledger.Transaction

		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			claim, err := ledger.ClaimIdempotency(ctx, tx, scope, key, requestHash)
			if err != nil {
				return err
			}
			if !claim.Claimed || claim.Replay != nil {
				return fmt.Errorf("claim = %+v, want fresh claim", claim)
			}
			posted, err = ledger.PostTransactionInCommand(ctx, tx, scope, key, ledger.TransactionInput{
				Description:   "posting inside a command",
				Currency:      "TRY",
				Scale:         2,
				PolicyVersion: "v1",
				ReasonCode:    "FUNDED_BY_RESERVE",
				OccurredAt:    &occurred,
				Postings: []ledger.PostingInput{
					{AccountCode: "test_asset", Debit: 500},
					{AccountCode: "test_liability", Credit: 500},
				},
			})
			if err != nil {
				return err
			}
			body, err := json.Marshal(map[string]string{"transaction_id": posted.ID})
			if err != nil {
				return err
			}
			return ledger.CompleteIdempotency(ctx, tx, scope, key, 200, body)
		})
		if err != nil {
			t.Fatalf("post transaction in command: %v", err)
		}
		if posted.IdempotencyScope != scope || posted.IdempotencyKey != key {
			t.Errorf("transaction scope/key = %s/%s, want %s/%s",
				posted.IdempotencyScope, posted.IdempotencyKey, scope, key)
		}

		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			claim, err := ledger.ClaimIdempotency(ctx, tx, scope, key, requestHash)
			if err != nil {
				return err
			}
			if claim.Claimed || claim.Replay == nil || claim.Replay.Status != 200 {
				return fmt.Errorf("replay claim = %+v, want status 200", claim)
			}
			var body map[string]string
			if err := json.Unmarshal(claim.Replay.Body, &body); err != nil {
				return err
			}
			if body["transaction_id"] != posted.ID {
				return fmt.Errorf("replay transaction_id = %q, want %q", body["transaction_id"], posted.ID)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("replay caller command claim: %v", err)
		}
	})

	t.Run("reversal and balanced period", func(t *testing.T) {
		originalOccurred := time.Date(2030, 3, 10, 9, 0, 0, 0, time.UTC)
		reversalOccurred := originalOccurred.Add(24 * time.Hour)

		var original ledger.PostTransactionResult
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			original, err = ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
				IdempotencyKey: "reversal-original",
				TransactionInput: ledger.TransactionInput{
					Description:   "transaction to reverse",
					Currency:      "TRY",
					Scale:         2,
					PolicyVersion: "v1",
					ReasonCode:    "TEST_ORIGINAL",
					OccurredAt:    &originalOccurred,
					Postings: []ledger.PostingInput{
						{AccountCode: "test_asset", Debit: 2500},
						{AccountCode: "test_liability", Credit: 2500},
					},
				},
			})
			return err
		})
		if err != nil {
			t.Fatalf("post original transaction: %v", err)
		}

		reversalInput := ledger.ReverseTransactionInput{
			IdempotencyKey: "reversal-key-1",
			TransactionID:  original.Transaction.ID,
			Description:    "reverse test transaction",
			ReasonCode:     "REVERSAL",
			OccurredAt:     &reversalOccurred,
		}
		var reversed ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			reversed, err = ledger.ReverseTransaction(ctx, tx, reversalInput)
			return err
		})
		if err != nil {
			t.Fatalf("reverse transaction: %v", err)
		}
		if reversed.Replayed || reversed.Transaction.ID == original.Transaction.ID {
			t.Fatalf("reversal result = %+v, want a new transaction", reversed)
		}
		if len(reversed.Transaction.Entries) != 2 {
			t.Fatalf("reversal entries = %d, want 2", len(reversed.Transaction.Entries))
		}
		if reversed.Transaction.Entries[0].AccountCode != "test_asset" ||
			reversed.Transaction.Entries[0].Debit != 0 || reversed.Transaction.Entries[0].Credit != 2500 {
			t.Errorf("reversal entry 1 = %+v, want test_asset credit 2500", reversed.Transaction.Entries[0])
		}
		if reversed.Transaction.Entries[1].AccountCode != "test_liability" ||
			reversed.Transaction.Entries[1].Debit != 2500 || reversed.Transaction.Entries[1].Credit != 0 {
			t.Errorf("reversal entry 2 = %+v, want test_liability debit 2500", reversed.Transaction.Entries[1])
		}

		var replay ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			replay, err = ledger.ReverseTransaction(ctx, tx, reversalInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay reversal: %v", err)
		}
		if !replay.Replayed || replay.Transaction.ID != reversed.Transaction.ID {
			t.Errorf("reversal replay = %+v, want same id marked replayed", replay)
		}
		assertCount(t, ctx, pool, "reversal transactions", 1,
			`SELECT count(*) FROM ledger.transactions WHERE idempotency_key = $1`, "reversal-key-1")

		conflicting := reversalInput
		conflicting.Description = "different reversal description"
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.ReverseTransaction(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting reversal error = %v, want ErrIdempotencyConflict", err)
		}

		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.ReverseTransaction(ctx, tx, ledger.ReverseTransactionInput{
				IdempotencyKey: "reversal-missing",
				TransactionID:  "00000000-0000-0000-0000-000000000000",
			})
			return err
		})
		if !errors.Is(err, ledger.ErrTransactionNotFound) {
			t.Fatalf("reverse missing transaction error = %v, want ErrTransactionNotFound", err)
		}
		assertCount(t, ctx, pool, "missing reversal idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE idempotency_key = $1`, "reversal-missing")

		march := ledger.Period{
			Start:    time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC),
			End:      time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC),
			Currency: "TRY",
			Scale:    2,
		}
		var report ledger.ReconciliationReport
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			report, err = ledger.ReconcilePeriod(ctx, tx, march)
			return err
		})
		if err != nil {
			t.Fatalf("reconcile reversal period: %v", err)
		}
		if !report.Balanced || report.TotalDebit != 5000 || report.TotalCredit != 5000 {
			t.Errorf("March report = %+v, want balanced totals 5000/5000", report)
		}
		for _, balance := range report.Accounts {
			if balance.Net != 0 {
				t.Errorf("account %s net = %d, want 0 after reversal", balance.AccountCode, balance.Net)
			}
		}
	})

	t.Run("reversal is unique per original transaction", func(t *testing.T) {
		originalOccurred := time.Date(2030, 3, 20, 9, 0, 0, 0, time.UTC)
		reversalOccurred := originalOccurred.Add(24 * time.Hour)

		var original ledger.PostTransactionResult
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			original, err = ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
				IdempotencyKey: "reversal-unique-original",
				TransactionInput: ledger.TransactionInput{
					Description:   "transaction with single reversal",
					Currency:      "TRY",
					Scale:         2,
					PolicyVersion: "v1",
					ReasonCode:    "TEST_ORIGINAL",
					OccurredAt:    &originalOccurred,
					Postings: []ledger.PostingInput{
						{AccountCode: "test_asset", Debit: 1200},
						{AccountCode: "test_liability", Credit: 1200},
					},
				},
			})
			return err
		})
		if err != nil {
			t.Fatalf("post original transaction: %v", err)
		}

		firstInput := ledger.ReverseTransactionInput{
			IdempotencyKey: "reversal-unique-key-1",
			TransactionID:  original.Transaction.ID,
			OccurredAt:     &reversalOccurred,
		}
		var reversed ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			reversed, err = ledger.ReverseTransaction(ctx, tx, firstInput)
			return err
		})
		if err != nil {
			t.Fatalf("reverse transaction: %v", err)
		}

		secondInput := firstInput
		secondInput.IdempotencyKey = "reversal-unique-key-2"
		var replay ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			replay, err = ledger.ReverseTransaction(ctx, tx, secondInput)
			return err
		})
		if err != nil {
			t.Fatalf("reverse with different identical key: %v", err)
		}
		if !replay.Replayed || replay.Transaction.ID != reversed.Transaction.ID {
			t.Errorf("different-key reversal replay = %+v, want same id marked replayed", replay)
		}
		assertCount(t, ctx, pool, "reversal transactions per original", 1,
			`SELECT count(*) FROM ledger.transactions WHERE reference = $1`, "reversal:"+original.Transaction.ID)

		conflictInput := secondInput
		conflictInput.IdempotencyKey = "reversal-unique-key-3"
		conflictInput.Description = "different reversal description"
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.ReverseTransaction(ctx, tx, conflictInput)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting reversal payload error = %v, want ErrIdempotencyConflict", err)
		}
		assertCount(t, ctx, pool, "rejected reversal idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE idempotency_key = $1`, "reversal-unique-key-3")

		var linkedOriginalID, linkedReversalID string
		if err := pool.QueryRow(ctx, `
			SELECT original_transaction_id::text, reversal_transaction_id::text
			FROM ledger.reversal_links
			WHERE original_transaction_id = $1::uuid`, original.Transaction.ID).Scan(
			&linkedOriginalID, &linkedReversalID,
		); err != nil {
			t.Fatalf("read reversal link: %v", err)
		}
		if linkedOriginalID != original.Transaction.ID || linkedReversalID != reversed.Transaction.ID {
			t.Errorf("reversal link = %s -> %s, want %s -> %s",
				linkedOriginalID, linkedReversalID, original.Transaction.ID, reversed.Transaction.ID)
		}

		var other ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			other, err = ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
				IdempotencyKey: "reversal-unique-other",
				TransactionInput: ledger.TransactionInput{
					Description:   "unrelated transaction for link constraint check",
					Currency:      "TRY",
					Scale:         2,
					PolicyVersion: "v1",
					ReasonCode:    "TEST_OTHER",
					OccurredAt:    &originalOccurred,
					Postings: []ledger.PostingInput{
						{AccountCode: "test_asset", Debit: 50},
						{AccountCode: "test_liability", Credit: 50},
					},
				},
			})
			return err
		})
		if err != nil {
			t.Fatalf("post unrelated transaction: %v", err)
		}
		for _, tc := range []struct {
			name string
			args []any
		}{
			{"duplicate original link", []any{original.Transaction.ID, other.Transaction.ID}},
			{"duplicate reversal link", []any{other.Transaction.ID, reversed.Transaction.ID}},
		} {
			_, err := pool.Exec(ctx, `
				INSERT INTO ledger.reversal_links (original_transaction_id, reversal_transaction_id)
				VALUES ($1::uuid, $2::uuid)`, tc.args...)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
				t.Errorf("%s error = %v, want unique violation 23505", tc.name, err)
			}
		}

		// Simulate a legacy backfilled link without a canonical idempotency claim.
		if _, err := pool.Exec(ctx, `
			DELETE FROM ledger.idempotency_keys
			WHERE scope = $1 AND idempotency_key = $2`,
			ledger.ScopeReverseTransactionOriginal, original.Transaction.ID); err != nil {
			t.Fatalf("remove canonical reversal claim: %v", err)
		}
		legacyConflict := firstInput
		legacyConflict.IdempotencyKey = "reversal-unique-key-5"
		legacyConflict.Description = "different legacy reversal payload"
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			_, err := ledger.ReverseTransaction(ctx, tx, legacyConflict)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting legacy reversal error = %v, want ErrIdempotencyConflict", err)
		}
		legacyReplayInput := firstInput
		legacyReplayInput.IdempotencyKey = "reversal-unique-key-4"
		var legacyReplay ledger.PostTransactionResult
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			legacyReplay, err = ledger.ReverseTransaction(ctx, tx, legacyReplayInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay legacy linked reversal: %v", err)
		}
		if !legacyReplay.Replayed || legacyReplay.Transaction.ID != reversed.Transaction.ID {
			t.Errorf("legacy linked reversal replay = %+v, want same id marked replayed", legacyReplay)
		}
		assertCount(t, ctx, pool, "reversal transactions per original", 1,
			`SELECT count(*) FROM ledger.transactions WHERE reference = $1`, "reversal:"+original.Transaction.ID)
		assertCount(t, ctx, pool, "rejected legacy conflict key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE idempotency_key = $1`, "reversal-unique-key-5")
	})

	t.Run("snapshot", func(t *testing.T) {
		asOf := time.Date(2030, 12, 31, 23, 59, 0, 0, time.UTC)
		var snapshot ledger.Snapshot
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			var err error
			snapshot, err = ledger.CreateSnapshot(ctx, tx, ledger.SnapshotInput{
				AsOf:     asOf,
				Currency: "TRY",
				Scale:    2,
			})
			return err
		})
		if err != nil {
			t.Fatalf("create snapshot: %v", err)
		}
		if snapshot.ID == "" || snapshot.LastTransactionID == "" {
			t.Fatalf("snapshot = %+v, want id and last transaction id", snapshot)
		}
		if len(snapshot.Checksum) != sha256.Size {
			t.Errorf("checksum len = %d, want %d", len(snapshot.Checksum), sha256.Size)
		}
		expected := sha256.Sum256(snapshot.Payload)
		if !bytes.Equal(snapshot.Checksum, expected[:]) {
			t.Error("snapshot checksum does not match canonical payload")
		}
		var payload struct {
			Currency    string                  `json:"currency"`
			Scale       int32                   `json:"scale"`
			Accounts    []ledger.AccountBalance `json:"accounts"`
			TotalDebit  int64                   `json:"total_debit"`
			TotalCredit int64                   `json:"total_credit"`
		}
		if err := json.Unmarshal(snapshot.Payload, &payload); err != nil {
			t.Fatalf("decode snapshot payload: %v", err)
		}
		if payload.Currency != "TRY" || payload.Scale != 2 {
			t.Errorf("snapshot currency/scale = %s/%d, want TRY/2", payload.Currency, payload.Scale)
		}
		if len(payload.Accounts) == 0 || payload.TotalDebit == 0 || payload.TotalDebit != payload.TotalCredit {
			t.Errorf("snapshot payload = %+v, want non-empty balanced accounts", payload)
		}

		var storedPayload string
		var storedChecksum []byte
		if err := pool.QueryRow(ctx, `
			SELECT payload::text, checksum FROM ledger.snapshots WHERE id = $1::uuid`, snapshot.ID,
		).Scan(&storedPayload, &storedChecksum); err != nil {
			t.Fatalf("read stored snapshot: %v", err)
		}
		storedSum := sha256.Sum256([]byte(storedPayload))
		if !bytes.Equal(storedChecksum, storedSum[:]) {
			t.Error("stored snapshot checksum does not match stored payload::text")
		}
		if storedPayload != string(snapshot.Payload) {
			t.Errorf("returned payload = %s, want stored payload::text %s", snapshot.Payload, storedPayload)
		}
		if !bytes.Equal(storedChecksum, snapshot.Checksum) {
			t.Error("returned checksum does not match stored checksum")
		}
	})

	t.Run("reconciliation drift", func(t *testing.T) {
		occurred := time.Date(2030, 4, 10, 8, 0, 0, 0, time.UTC)
		var posted ledger.Transaction
		err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			result, err := ledger.PostTransaction(ctx, tx, ledger.PostTransactionInput{
				IdempotencyKey: "drift-post",
				TransactionInput: ledger.TransactionInput{
					Description:   "transaction for drift test",
					Currency:      "TRY",
					Scale:         2,
					PolicyVersion: "v1",
					ReasonCode:    "TEST_DRIFT",
					OccurredAt:    &occurred,
					Postings: []ledger.PostingInput{
						{AccountCode: "test_asset", Debit: 4000},
						{AccountCode: "test_liability", Credit: 4000},
					},
				},
			})
			if err != nil {
				return err
			}
			posted = result.Transaction
			return nil
		})
		if err != nil {
			t.Fatalf("post drift transaction: %v", err)
		}

		april := ledger.Period{
			Start:    time.Date(2030, 4, 1, 0, 0, 0, 0, time.UTC),
			End:      time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC),
			Currency: "TRY",
			Scale:    2,
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			report, err := ledger.ReconcilePeriod(ctx, tx, april)
			if err != nil {
				return err
			}
			if !report.Balanced || report.TotalDebit != 4000 || report.TotalCredit != 4000 {
				return fmt.Errorf("clean April report = %+v, want balanced 4000/4000", report)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("reconcile clean period: %v", err)
		}

		emptyPeriod := ledger.Period{
			Start:    time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC),
			End:      time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC),
			Currency: "TRY",
			Scale:    2,
		}
		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			report, err := ledger.ReconcilePeriod(ctx, tx, emptyPeriod)
			if err != nil {
				return err
			}
			if !report.Balanced || report.TotalDebit != 0 || report.TotalCredit != 0 || len(report.Accounts) != 0 {
				return fmt.Errorf("empty period report = %+v, want balanced empty", report)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("reconcile empty period: %v", err)
		}

		var driftEntryID string
		for _, entry := range posted.Entries {
			if entry.AccountCode == "test_asset" {
				driftEntryID = entry.ID
			}
		}
		if driftEntryID == "" {
			t.Fatal("drift entry not found")
		}
		if _, err := pool.Exec(ctx, `ALTER TABLE ledger.entries DISABLE TRIGGER USER`); err != nil {
			t.Fatalf("disable entry triggers: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			UPDATE ledger.entries SET debit = debit + 100 WHERE id = $1::uuid`, driftEntryID); err != nil {
			_, _ = pool.Exec(ctx, `ALTER TABLE ledger.entries ENABLE TRIGGER USER`)
			t.Fatalf("create reconciliation drift: %v", err)
		}
		if _, err := pool.Exec(ctx, `ALTER TABLE ledger.entries ENABLE TRIGGER USER`); err != nil {
			t.Fatalf("enable entry triggers: %v", err)
		}

		err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
			report, err := ledger.ReconcilePeriod(ctx, tx, april)
			if err == nil {
				return fmt.Errorf("reconcile drift succeeded with report %+v", report)
			}
			if report.Balanced {
				return fmt.Errorf("drift report is marked balanced: %+v", report)
			}
			return err
		})
		var recErr *ledger.ReconciliationError
		if !errors.As(err, &recErr) {
			t.Fatalf("drift error = %v, want *ReconciliationError", err)
		}
		if len(recErr.Issues) == 0 {
			t.Fatal("reconciliation error has no issues")
		}
		foundAccount := false
		for _, issue := range recErr.Issues {
			if !issue.PeriodStart.Equal(april.Start) || !issue.PeriodEnd.Equal(april.End) {
				t.Errorf("issue period = %s..%s, want %s..%s",
					issue.PeriodStart, issue.PeriodEnd, april.Start, april.End)
			}
			if issue.AccountCode == "test_asset" {
				foundAccount = true
				if issue.TransactionID != posted.ID {
					t.Errorf("issue transaction id = %s, want %s", issue.TransactionID, posted.ID)
				}
			}
		}
		if !foundAccount {
			t.Errorf("drift issues = %+v, want test_asset account", recErr.Issues)
		}
		if !strings.Contains(err.Error(), "test_asset") || !strings.Contains(err.Error(), "2030-04-01") {
			t.Errorf("drift error text = %q, want account and period", err.Error())
		}
	})
}

func openLedgerTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	pool, adminPool := testutil.OpenTestDB(t, "tranche_ledger_test_")
	ctx := context.Background()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system)
		VALUES
			('test_asset', 'Test asset', 'asset', 'debit', false),
			('test_liability', 'Test liability', 'liability', 'credit', false)`); err != nil {
		t.Fatalf("insert test ledger accounts: %v", err)
	}
	return pool, adminPool
}

func assertCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := pool.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}
