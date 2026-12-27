package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
)

func TestParticipationFeeAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)

	campaign, err := poolClient.CreateCampaign(ctx, &poolv1.CreateCampaignRequest{
		IdempotencyKey:        "fee-api-campaign-1",
		Code:                  "FEE-API-CAM",
		Name:                  "Fee API campaign",
		ProductType:           "SAVINGS",
		Currency:              &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		TermMonths:            12,
		InstallmentAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 100000},
		TargetAmount:          &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1200000},
		TargetPeriod:          3,
		DeliveryStrategy:      poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		SplitCount:            2,
		ReserveTarget:         &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 500000},
		BridgeCap:             &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000000},
		ParticipationFeeFixed: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
		ParticipationFeeBps:   200,
		PolicyVersion:         "v1",
	})
	if err != nil {
		t.Fatalf("create fee campaign: %v", err)
	}
	if got := campaign.Campaign; got.ParticipationFeeFixed.Amount != 5000 ||
		got.ParticipationFeeBps != 200 || got.ParticipationFeeTotal.Amount != 29000 {
		t.Fatalf("campaign fees = %+v", got)
	}

	badCampaign := campaignCreateRequest("fee-api-bad", "FEE-API-BAD", poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL)
	badCampaign.ParticipationFeeBps = 10001
	_, err = poolClient.CreateCampaign(ctx, badCampaign)
	requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

	createdPool, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "fee-api-pool-1",
		Code:             "FEE-API-1",
		Name:             "Fee API pool",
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
		PoolId: poolID, IdempotencyKey: "fee-api-pool-activate",
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}
	quotaResp, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
		PoolId:                poolID,
		IdempotencyKey:        "fee-api-quota-1",
		QuotaNo:               "FEE-API-Q1",
		ParticipantId:         "11111111-1111-1111-1111-111111111111",
		TargetAmount:          &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1200000},
		InstallmentAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 100000},
		InstallmentCount:      12,
		TargetPeriod:          3,
		DeliveryStrategy:      poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:         "v1",
		ParticipationFeeFixed: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
		ParticipationFeeBps:   200,
	})
	if err != nil {
		t.Fatalf("create fee quota: %v", err)
	}
	quota := quotaResp.Quota
	if quota.ParticipationFeeFixed.Amount != 5000 || quota.ParticipationFeeBps != 200 ||
		quota.ParticipationFeeTotal.Amount != 29000 || quota.FeePaidAmount.Amount != 0 {
		t.Fatalf("quota fees = %+v", quota)
	}
	badQuota, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
		PoolId:                poolID,
		IdempotencyKey:        "fee-api-quota-bad",
		QuotaNo:               "FEE-API-Q-BAD",
		ParticipantId:         "11111111-1111-1111-1111-111111111112",
		TargetAmount:          &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1200000},
		InstallmentAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 100000},
		InstallmentCount:      12,
		TargetPeriod:          3,
		DeliveryStrategy:      poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:         "v1",
		ParticipationFeeFixed: &commonv1.Money{Currency: "USD", Scale: 2, Amount: 5000},
	})
	if badQuota != nil {
		t.Fatalf("bad quota response = %+v, want error", badQuota)
	}
	requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

	if _, err := poolClient.TransitionQuotaState(ctx, &poolv1.TransitionQuotaStateRequest{
		QuotaId: quota.Id, IdempotencyKey: "fee-api-quota-active",
		TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
	}); err != nil {
		t.Fatalf("activate quota: %v", err)
	}
	schedules, err := poolClient.ListSchedules(ctx, &poolv1.ListSchedulesRequest{QuotaId: quota.Id})
	if err != nil {
		t.Fatalf("list schedules: %v", err)
	}
	if len(schedules.Schedules) != 12 ||
		schedules.Schedules[0].FeeAmount.Amount != 2417 ||
		schedules.Schedules[11].FeeAmount.Amount != 2416 {
		t.Fatalf("schedule fees = %+v", schedules.Schedules)
	}

	payment, err := poolClient.RecordQuotaPayment(ctx, &poolv1.RecordQuotaPaymentRequest{
		QuotaId: quota.Id, IdempotencyKey: "fee-api-payment-1", PeriodNo: 1,
		Reference: "FEE-API-BANK",
	})
	if err != nil {
		t.Fatalf("record fee payment: %v", err)
	}
	if payment.Payment.Amount.Amount != 100000 ||
		payment.Payment.FeeAmount.Amount != 2417 ||
		payment.Payment.TotalAmount.Amount != 102417 ||
		payment.Quota.PaidAmount.Amount != 100000 ||
		payment.Quota.FeePaidAmount.Amount != 2417 {
		t.Fatalf("payment response = %+v quota=%+v", payment.Payment, payment.Quota)
	}
	ledgerClient := ledgerv1.NewLedgerServiceClient(conn)
	ledgerTx, err := ledgerClient.GetTransaction(ctx, &ledgerv1.GetTransactionRequest{
		TransactionId: payment.Payment.LedgerTransactionId,
	})
	if err != nil {
		t.Fatalf("get payment ledger transaction: %v", err)
	}
	if len(ledgerTx.Transaction.Entries) != 3 {
		t.Fatalf("ledger entries = %+v", ledgerTx.Transaction.Entries)
	}
	byAccount := map[string]*ledgerv1.LedgerEntry{}
	for _, entry := range ledgerTx.Transaction.Entries {
		byAccount[entry.AccountCode] = entry
	}
	if byAccount["pool_cash"].Debit != 102417 ||
		byAccount["participant_savings"].Credit != 100000 ||
		byAccount["org_fee_revenue"].Credit != 2417 {
		t.Fatalf("ledger entries = %+v", ledgerTx.Transaction.Entries)
	}

	resp, err := http.Get("http://" + server.HTTPAddr() + "/v1/participation-fees/summary?pool_id=" + poolID)
	if err != nil {
		t.Fatalf("REST fee summary: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("REST fee summary status = %d: %s", resp.StatusCode, body)
	}
	var summary struct {
		Items []struct {
			Currency    string `json:"currency"`
			Scale       int32  `json:"scale"`
			ExpectedFee struct {
				Amount string `json:"amount"`
			} `json:"expected_fee"`
			CollectedFee struct {
				Amount string `json:"amount"`
			} `json:"collected_fee"`
			OutstandingFee struct {
				Amount string `json:"amount"`
			} `json:"outstanding_fee"`
			CollectedInstallments struct {
				Amount string `json:"amount"`
			} `json:"collected_installments"`
			TotalCollected struct {
				Amount string `json:"amount"`
			} `json:"total_collected"`
			QuotaCount int32 `json:"quota_count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &summary); err != nil {
		t.Fatalf("decode fee summary: %v (%s)", err, body)
	}
	if len(summary.Items) != 1 {
		t.Fatalf("fee summary items = %+v", summary.Items)
	}
	item := summary.Items[0]
	if item.Currency != "TRY" || item.Scale != 2 ||
		item.ExpectedFee.Amount != "29000" ||
		item.CollectedFee.Amount != "2417" ||
		item.OutstandingFee.Amount != "26583" ||
		item.CollectedInstallments.Amount != "100000" ||
		item.TotalCollected.Amount != "102417" ||
		item.QuotaCount != 1 {
		t.Fatalf("fee summary item = %+v", item)
	}
}
