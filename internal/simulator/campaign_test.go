package simulator_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

func campaignSpec(code, strategy string) simulator.CampaignSpec {
	return simulator.CampaignSpec{
		Code:              code,
		Name:              "Kampanya " + code,
		ProductType:       "HOUSING",
		Currency:          "TRY",
		Scale:             2,
		TermMonths:        12,
		InstallmentAmount: 100_000,
		TargetAmount:      1_200_000,
		TargetPeriod:      2,
		DeliveryStrategy:  strategy,
		SplitCount:        2,
		EarlyExitAllowed:  true,
		TransferAllowed:   true,
		RevisionAllowed:   true,
		ReserveTarget:     500_000,
		BridgeCap:         5_000_000,
		BridgeFeeBps:      150,
		PolicyVersion:     "v1",
	}
}

func TestCampaignDrivenScenarioStrategies(t *testing.T) {
	ctx := context.Background()
	db := openSimulatorTestPool(t)

	for _, strategy := range []string{"LOTTERY", "SEQUENTIAL", "SPLIT", "ACCELERATED", "REVISED"} {
		t.Run(strategy, func(t *testing.T) {
			spec := campaignSpec("CAM-"+strategy, strategy)
			options := simulator.DefaultOptions(simulator.ScenarioBaseline, 21)
			options.Periods = 4
			options.Participants = 4
			options.Campaign = &spec
			report, err := simulator.Run(ctx, db, options)
			if err != nil {
				t.Fatalf("run campaign %s: %v", strategy, err)
			}
			if report.CampaignCode != spec.Code || report.CampaignName != spec.Name ||
				report.ProductType != spec.ProductType {
				t.Errorf("report campaign fields = code:%s name:%s type:%s",
					report.CampaignCode, report.CampaignName, report.ProductType)
			}
			if len(report.Participants) != 4 {
				t.Fatalf("participants len = %d, want 4", len(report.Participants))
			}
			for _, profile := range report.Participants {
				if profile.TermMonths != spec.TermMonths ||
					profile.InstallmentAmount != spec.InstallmentAmount ||
					profile.TargetAmount != spec.TargetAmount {
					t.Errorf("profile = %+v, want campaign terms", profile)
				}
			}
			if report.Fingerprint == "" {
				t.Error("fingerprint is empty")
			}
			for _, period := range report.PeriodResults {
				if !period.ConservationBalanced || !period.LedgerBalanced || !period.IdempotencyVerified {
					t.Errorf("period %d invariants = %+v", period.Period, period)
				}
			}
			if report.Totals.Allocations == 0 || report.Totals.Payouts == 0 {
				t.Errorf("allocations/payouts = %d/%d, want positive",
					report.Totals.Allocations, report.Totals.Payouts)
			}
			if strategy == "LOTTERY" && report.Totals.Draws == 0 {
				t.Error("lottery campaign has no draws")
			}
			if strategy == "SEQUENTIAL" && report.Totals.Draws != 0 {
				t.Errorf("sequential campaign draws = %d, want 0", report.Totals.Draws)
			}
			if strategy == "SPLIT" {
				if report.Totals.Allocations < 2 {
					t.Errorf("split allocations = %d, want at least 2 slices", report.Totals.Allocations)
				}
			}
		})
	}
}

func TestCampaignPermissionsAndLiquidityAssumptions(t *testing.T) {
	ctx := context.Background()
	db := openSimulatorTestPool(t)

	t.Run("disabled permissions suppress events", func(t *testing.T) {
		spec := campaignSpec("CAM-LIMITED", "SEQUENTIAL")
		spec.EarlyExitAllowed = false
		spec.TransferAllowed = false
		spec.RevisionAllowed = false
		for _, scenario := range []string{
			simulator.ScenarioEarlyExit,
			simulator.ScenarioTransferRevision,
			simulator.ScenarioStress,
		} {
			options := simulator.DefaultOptions(scenario, 5)
			options.Periods = 4
			options.Participants = 4
			options.Campaign = &spec
			report, err := simulator.Run(ctx, db, options)
			if err != nil {
				t.Fatalf("run %s: %v", scenario, err)
			}
			if report.Totals.EarlyExits != 0 || report.Totals.ExitsPaid != 0 ||
				report.Totals.Transfers != 0 || report.Totals.Revisions != 0 {
				t.Errorf("%s event totals = %+v, want disabled events at 0", scenario, report.Totals)
			}
		}
	})

	t.Run("zero reserve and bridge cause slips but stay balanced", func(t *testing.T) {
		spec := campaignSpec("CAM-NOLIQ", "SEQUENTIAL")
		spec.ReserveTarget = 0
		spec.BridgeCap = 0
		spec.BridgeFeeBps = 0
		options := simulator.DefaultOptions(simulator.ScenarioBaseline, 7)
		options.Periods = 3
		options.Participants = 4
		options.Campaign = &spec
		report, err := simulator.Run(ctx, db, options)
		if err != nil {
			t.Fatalf("run no-liquidity campaign: %v", err)
		}
		if report.Totals.BridgeDrawn != 0 || report.Totals.ReserveUsed != 0 {
			t.Errorf("liquidity totals = %+v, want zero reserve/bridge", report.Totals)
		}
		slipped := 0
		for _, period := range report.PeriodResults {
			if !period.ConservationBalanced || !period.LedgerBalanced || !period.IdempotencyVerified {
				t.Errorf("period %d invariants = %+v", period.Period, period)
			}
			slipped += period.SlippedAllocations
		}
		if slipped == 0 {
			t.Error("expected at least one slipped allocation without reserve/bridge")
		}
	})

	t.Run("campaign fingerprint is deterministic", func(t *testing.T) {
		spec := campaignSpec("CAM-DETERMINISTIC", "LOTTERY")
		options := simulator.DefaultOptions(simulator.ScenarioStress, 99)
		options.Periods = 3
		options.Participants = 4
		options.Campaign = &spec
		first, err := simulator.Run(ctx, db, options)
		if err != nil {
			t.Fatalf("first campaign run: %v", err)
		}
		second, err := simulator.Run(ctx, db, options)
		if err != nil {
			t.Fatalf("second campaign run: %v", err)
		}
		if first.Fingerprint == "" || first.Fingerprint != second.Fingerprint {
			t.Fatalf("campaign fingerprints differ: %s vs %s", first.Fingerprint, second.Fingerprint)
		}
	})

	t.Run("invalid campaign options are rejected", func(t *testing.T) {
		bad := campaignSpec("CAM-BAD", "LOTTERY")
		bad.TargetAmount = 1
		options := simulator.DefaultOptions(simulator.ScenarioBaseline, 1)
		options.Campaign = &bad
		if _, err := simulator.Run(ctx, db, options); !errors.Is(err, simulator.ErrInvalidOptions) {
			t.Fatalf("invalid campaign error = %v, want ErrInvalidOptions", err)
		}
	})
}
