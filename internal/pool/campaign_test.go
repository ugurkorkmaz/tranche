package pool_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func campaignInput(key, code string) pool.CreateCampaignInput {
	return pool.CreateCampaignInput{
		IdempotencyKey:    key,
		Code:              code,
		Name:              "Konut kampanyası",
		Description:       "24 ay konut tasarrufu",
		ProductType:       "HOUSING",
		Currency:          "TRY",
		Scale:             2,
		TermMonths:        24,
		InstallmentAmount: 100_000,
		TargetAmount:      2_400_000,
		TargetPeriod:      2,
		DeliveryStrategy:  pool.DeliveryStrategyLottery,
		SplitCount:        2,
		EarlyExitAllowed:  true,
		TransferAllowed:   true,
		RevisionAllowed:   true,
		ReserveTarget:     500_000,
		BridgeCap:         10_000_000,
		BridgeFeeBps:      150,
		PolicyVersion:     "v1",
	}
}

func TestCampaignCatalog(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()

	create := func(input pool.CreateCampaignInput) (pool.Campaign, error) {
		var item pool.Campaign
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			item, err = pool.CreateCampaign(ctx, tx, input)
			return err
		})
		return item, err
	}

	firstInput := campaignInput("campaign-create-1", "CAM-24")
	var first pool.Campaign
	var err error
	first, err = create(firstInput)
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	if first.ID == "" || first.Code != "CAM-24" || first.Status != pool.CampaignStatusDraft ||
		first.Currency != "TRY" || first.Scale != 2 || first.ProductType != "HOUSING" ||
		first.TermMonths != 24 || first.InstallmentAmount != 100_000 ||
		first.TargetAmount != 2_400_000 || first.TargetPeriod != 2 ||
		first.DeliveryStrategy != pool.DeliveryStrategyLottery || first.SplitCount != 2 ||
		!first.EarlyExitAllowed || !first.TransferAllowed || !first.RevisionAllowed ||
		first.ReserveTarget != 500_000 || first.BridgeCap != 10_000_000 ||
		first.BridgeFeeBps != 150 || first.PolicyVersion != "v1" {
		t.Fatalf("created campaign = %+v", first)
	}
	replay, err := create(firstInput)
	if err != nil || !replay.Replayed || replay.ID != first.ID {
		t.Fatalf("replay campaign = %+v err=%v", replay, err)
	}
	if _, err := create(campaignInput("campaign-create-2", "CAM-24")); !errors.Is(err, pool.ErrCampaignExists) {
		t.Fatalf("duplicate code error = %v, want ErrCampaignExists", err)
	}

	invalid := campaignInput("campaign-invalid", "BAD-1")
	invalid.TargetAmount = 1
	if _, err := create(invalid); !errors.Is(err, pool.ErrInvalidCampaign) {
		t.Fatalf("amount mismatch error = %v, want ErrInvalidCampaign", err)
	}
	invalid = campaignInput("campaign-invalid-2", "BAD-2")
	invalid.TargetPeriod = 30
	if _, err := create(invalid); !errors.Is(err, pool.ErrInvalidCampaign) {
		t.Fatalf("target period error = %v, want ErrInvalidCampaign", err)
	}
	invalid = campaignInput("campaign-invalid-3", "BAD-3")
	invalid.DeliveryStrategy = pool.DeliveryStrategySequential
	invalid.SplitCount = 0
	invalid.ProductType = ""
	var defaulted pool.Campaign
	defaulted, err = create(invalid)
	if err != nil {
		t.Fatalf("create campaign with defaults: %v", err)
	}
	if defaulted.ProductType != pool.DefaultProductType || defaulted.SplitCount != 2 {
		t.Errorf("defaulted campaign = %+v", defaulted)
	}

	// Update a DRAFT campaign and replay it.
	updateInput := pool.UpdateCampaignInput{
		IdempotencyKey:    "campaign-update-1",
		CampaignID:        first.ID,
		Code:              "CAM-24",
		Name:              "Konut kampanyası v2",
		Description:       "Güncel koşullar",
		ProductType:       "HOUSING",
		Currency:          "TRY",
		Scale:             2,
		TermMonths:        36,
		InstallmentAmount: 100_000,
		TargetAmount:      3_600_000,
		TargetPeriod:      3,
		DeliveryStrategy:  pool.DeliveryStrategySequential,
		SplitCount:        3,
		EarlyExitAllowed:  false,
		TransferAllowed:   true,
		RevisionAllowed:   false,
		ReserveTarget:     750_000,
		BridgeCap:         20_000_000,
		BridgeFeeBps:      200,
		PolicyVersion:     "v2",
	}
	var updated pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		updated, err = pool.UpdateCampaign(ctx, tx, updateInput)
		return err
	}); err != nil {
		t.Fatalf("update campaign: %v", err)
	}
	if updated.Name != "Konut kampanyası v2" || updated.TermMonths != 36 ||
		updated.TargetAmount != 3_600_000 || updated.DeliveryStrategy != pool.DeliveryStrategySequential ||
		updated.EarlyExitAllowed || updated.PolicyVersion != "v2" {
		t.Errorf("updated campaign = %+v", updated)
	}
	var updateReplay pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		updateReplay, err = pool.UpdateCampaign(ctx, tx, updateInput)
		return err
	}); err != nil || !updateReplay.Replayed || updateReplay.ID != first.ID {
		t.Fatalf("update replay = %+v err=%v", updateReplay, err)
	}

	// Activate then reject updates/activation; archive then reject reactivation.
	var active pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		active, err = pool.ActivateCampaign(ctx, tx, pool.CampaignActionInput{
			IdempotencyKey: "campaign-activate-1",
			CampaignID:     first.ID,
		})
		return err
	}); err != nil {
		t.Fatalf("activate campaign: %v", err)
	}
	if active.Status != pool.CampaignStatusActive {
		t.Fatalf("activated campaign = %+v", active)
	}
	var replayAfterActivate pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		replayAfterActivate, err = pool.UpdateCampaign(ctx, tx, updateInput)
		return err
	}); err != nil || !replayAfterActivate.Replayed || replayAfterActivate.ID != first.ID {
		t.Fatalf("update replay after activation = %+v err=%v", replayAfterActivate, err)
	}
	freshUpdate := updateInput
	freshUpdate.IdempotencyKey = "campaign-update-after-activate"
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.UpdateCampaign(ctx, tx, freshUpdate)
		return err
	}); !errors.Is(err, pool.ErrInvalidTransition) {
		t.Fatalf("update active error = %v, want ErrInvalidTransition", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.ActivateCampaign(ctx, tx, pool.CampaignActionInput{
			IdempotencyKey: "campaign-activate-again",
			CampaignID:     first.ID,
		})
		return err
	}); !errors.Is(err, pool.ErrInvalidTransition) {
		t.Fatalf("activate active error = %v, want ErrInvalidTransition", err)
	}
	var archived pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		archived, err = pool.ArchiveCampaign(ctx, tx, pool.CampaignActionInput{
			IdempotencyKey: "campaign-archive-1",
			CampaignID:     first.ID,
		})
		return err
	}); err != nil {
		t.Fatalf("archive campaign: %v", err)
	}
	if archived.Status != pool.CampaignStatusArchived {
		t.Fatalf("archived campaign = %+v", archived)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.ActivateCampaign(ctx, tx, pool.CampaignActionInput{
			IdempotencyKey: "campaign-reactivate",
			CampaignID:     first.ID,
		})
		return err
	}); !errors.Is(err, pool.ErrInvalidTransition) {
		t.Fatalf("reactivate archived error = %v, want ErrInvalidTransition", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.ArchiveCampaign(ctx, tx, pool.CampaignActionInput{
			IdempotencyKey: "campaign-archive-again",
			CampaignID:     first.ID,
		})
		return err
	}); !errors.Is(err, pool.ErrInvalidTransition) {
		t.Fatalf("archive archived error = %v, want ErrInvalidTransition", err)
	}

	// List and get behavior.
	list := func(input pool.ListCampaignsInput) ([]pool.Campaign, error) {
		var items []pool.Campaign
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			items, err = pool.ListCampaigns(ctx, tx, input)
			return err
		})
		return items, err
	}
	all, err := list(pool.ListCampaignsInput{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list campaigns = %+v err=%v", all, err)
	}
	drafts, err := list(pool.ListCampaignsInput{Status: pool.CampaignStatusDraft})
	if err != nil || len(drafts) != 1 || drafts[0].ID != defaulted.ID {
		t.Fatalf("draft campaigns = %+v err=%v", drafts, err)
	}
	activeList, err := list(pool.ListCampaignsInput{Status: pool.CampaignStatusActive})
	if err != nil || len(activeList) != 0 {
		t.Fatalf("active campaigns = %+v err=%v", activeList, err)
	}
	if _, err := list(pool.ListCampaignsInput{Status: "BAD"}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("invalid status error = %v, want ErrInvalidInput", err)
	}
	var got pool.Campaign
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		got, err = pool.GetCampaign(ctx, tx, first.ID)
		return err
	}); err != nil || got.ID != first.ID || got.Status != pool.CampaignStatusArchived {
		t.Fatalf("get campaign = %+v err=%v", got, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.GetCampaign(ctx, tx, "00000000-0000-0000-0000-000000000000")
		return err
	}); !errors.Is(err, pool.ErrCampaignNotFound) {
		t.Fatalf("missing campaign error = %v, want ErrCampaignNotFound", err)
	}
}
