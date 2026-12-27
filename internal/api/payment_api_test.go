package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
)

func TestQuotaPaymentAndEarlyExitAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)

	createdPool, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "pay-api-pool-1",
		Code:             "PAY-API-1",
		Name:             "Payment API pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := createdPool.Pool.Id
	if _, err := poolClient.ActivatePool(ctx, &poolv1.ActivatePoolRequest{
		PoolId: poolID, IdempotencyKey: "pay-api-pool-activate",
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}
	createdQuota, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
		PoolId: poolID, IdempotencyKey: "pay-api-quota-1", QuotaNo: "PAY-API-Q1",
		ParticipantId:     "11111111-1111-1111-1111-111111111111",
		TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 4000},
		InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
		InstallmentCount:  4, TargetPeriod: 2,
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
	})
	if err != nil {
		t.Fatalf("create quota: %v", err)
	}
	quotaID := createdQuota.Quota.Id
	if _, err := poolClient.TransitionQuotaState(ctx, &poolv1.TransitionQuotaStateRequest{
		QuotaId: quotaID, IdempotencyKey: "pay-api-quota-active",
		TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
	}); err != nil {
		t.Fatalf("activate quota: %v", err)
	}

	paidAt := time.Date(2030, 2, 5, 9, 30, 0, 0, time.UTC)
	first, err := poolClient.RecordQuotaPayment(ctx, &poolv1.RecordQuotaPaymentRequest{
		QuotaId: quotaID, IdempotencyKey: "pay-api-payment-1", PeriodNo: 1,
		PaidAt:    timestamppb.New(paidAt),
		Reference: "BANK-API-1",
	})
	if err != nil {
		t.Fatalf("record payment 1: %v", err)
	}
	if first.Payment == nil || first.Payment.Id == "" || first.Payment.LedgerTransactionId == "" ||
		first.Payment.PeriodNo != 1 || first.Payment.Amount.Amount != 1000 ||
		first.Payment.ReasonCode != commonv1.ReasonCode_REASON_CODE_QUOTA_PAYMENT ||
		first.Payment.Reference != "BANK-API-1" || first.Payment.PolicyVersion != "v1" ||
		first.Payment.PaidAt.AsTime().UTC() != paidAt ||
		first.Quota.PaidAmount.Amount != 1000 || first.Schedule.Status != "PAID" {
		t.Fatalf("first payment response = %+v quota=%+v schedule=%+v", first.Payment, first.Quota, first.Schedule)
	}

	replay, err := poolClient.RecordQuotaPayment(ctx, &poolv1.RecordQuotaPaymentRequest{
		QuotaId: quotaID, IdempotencyKey: "pay-api-payment-1", PeriodNo: 1,
		PaidAt:    timestamppb.New(paidAt),
		Reference: "BANK-API-1",
	})
	if err != nil {
		t.Fatalf("replay payment 1: %v", err)
	}
	if replay.Payment.Id != first.Payment.Id || replay.Quota.PaidAmount.Amount != 1000 {
		t.Fatalf("replayed payment = %+v", replay.Payment)
	}
	_, err = poolClient.RecordQuotaPayment(ctx, &poolv1.RecordQuotaPaymentRequest{
		QuotaId: quotaID, IdempotencyKey: "pay-api-payment-1", PeriodNo: 2,
	})
	requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

	ledgerClient := ledgerv1.NewLedgerServiceClient(conn)
	ledgerTx, err := ledgerClient.GetTransaction(ctx, &ledgerv1.GetTransactionRequest{
		TransactionId: first.Payment.LedgerTransactionId,
	})
	if err != nil {
		t.Fatalf("get payment ledger transaction: %v", err)
	}
	if ledgerTx.Transaction.ReasonCode != commonv1.ReasonCode_REASON_CODE_QUOTA_PAYMENT ||
		len(ledgerTx.Transaction.Entries) != 2 ||
		ledgerTx.Transaction.Entries[0].AccountCode != "pool_cash" ||
		ledgerTx.Transaction.Entries[0].Debit != 1000 ||
		ledgerTx.Transaction.Entries[1].AccountCode != "participant_savings" ||
		ledgerTx.Transaction.Entries[1].Credit != 1000 {
		t.Fatalf("payment ledger transaction = %+v", ledgerTx.Transaction)
	}

	// Record the second installment through the REST Gateway route.
	requestBody, _ := json.Marshal(map[string]any{
		"idempotency_key": "pay-api-payment-2",
		"period_no":       2,
		"reference":       "BANK-API-2",
	})
	httpResp, err := http.Post(
		"http://"+server.HTTPAddr()+"/v1/quotas/"+quotaID+"/payments",
		"application/json",
		bytes.NewReader(requestBody),
	)
	if err != nil {
		t.Fatalf("REST payment request: %v", err)
	}
	body, _ := io.ReadAll(httpResp.Body)
	_ = httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("REST payment status = %d: %s", httpResp.StatusCode, body)
	}
	var restResponse struct {
		Payment struct {
			ID                  string `json:"id"`
			PeriodNo            int32  `json:"period_no"`
			ReasonCode          string `json:"reason_code"`
			LedgerTransactionID string `json:"ledger_transaction_id"`
			Amount              struct {
				Currency string `json:"currency"`
				Amount   string `json:"amount"`
				Scale    int32  `json:"scale"`
			} `json:"amount"`
		} `json:"payment"`
		Quota struct {
			PaidAmount struct {
				Amount string `json:"amount"`
			} `json:"paid_amount"`
		} `json:"quota"`
		Schedule struct {
			Status string `json:"status"`
		} `json:"schedule"`
	}
	if err := json.Unmarshal(body, &restResponse); err != nil {
		t.Fatalf("decode REST payment response: %v (%s)", err, body)
	}
	if restResponse.Payment.ID == "" || restResponse.Payment.PeriodNo != 2 ||
		restResponse.Payment.ReasonCode != "REASON_CODE_QUOTA_PAYMENT" ||
		restResponse.Payment.Amount.Amount != "1000" || restResponse.Payment.Amount.Currency != "TRY" ||
		restResponse.Quota.PaidAmount.Amount != "2000" || restResponse.Schedule.Status != "PAID" {
		t.Fatalf("REST payment response = %+v", restResponse)
	}

	exitResponse, err := poolClient.RequestExit(ctx, &poolv1.RequestExitRequest{
		QuotaId: quotaID, IdempotencyKey: "pay-api-exit-1",
		SettlementMode:     poolv1.SettlementMode_SETTLEMENT_MODE_INSTALLMENTS,
		InstallmentTrigger: poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_FIXED_DATE,
		MaxMonths:          1,
		PrincipalBase:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 2000},
		WithheldAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
		SettlementAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 2000},
		PolicyVersion:      "v1",
	})
	if err != nil {
		t.Fatalf("request early exit after payments: %v", err)
	}
	if exitResponse.Exit.State != poolv1.ExitState_EXIT_STATE_REQUESTED ||
		exitResponse.Exit.ReasonCode != commonv1.ReasonCode_REASON_CODE_EARLY_EXIT ||
		exitResponse.Exit.PrincipalBase.Amount != 2000 ||
		exitResponse.Exit.SettlementAmount.Amount != 2000 {
		t.Fatalf("early exit response = %+v", exitResponse.Exit)
	}
}
