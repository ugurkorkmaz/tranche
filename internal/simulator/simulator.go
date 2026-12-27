package simulator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

const (
	dateLayout       = "2006-01-02"
	reserveTarget    = int64(500_000)
	bridgeCap        = int64(100_000_000)
	bridgeFeeBps     = int32(150)
	maxBridgeFeeBps  = int32(1000)
	slipDeltaPeriods = int32(1)
	defaultMaxSlip   = int32(0)
	simTargetPeriod  = int32(2)
)

// Totals summarizes deterministic event and cash totals for a run.
type Totals struct {
	Payments              int   `json:"payments"`
	DelayedPayments       int   `json:"delayed_payments"`
	EarlyExits            int   `json:"early_exits"`
	Transfers             int   `json:"transfers"`
	Revisions             int   `json:"revisions"`
	Draws                 int   `json:"draws"`
	Allocations           int   `json:"allocations"`
	CashIn                int64 `json:"cash_in"`
	ExitsPaid             int64 `json:"exits_paid"`
	ReserveUsed           int64 `json:"reserve_used"`
	ReserveRefilled       int64 `json:"reserve_refilled"`
	BridgeDrawn           int64 `json:"bridge_drawn"`
	BridgeRepaid          int64 `json:"bridge_repaid"`
	BridgeFeesPaid        int64 `json:"bridge_fees_paid"`
	Payouts               int64 `json:"payouts"`
	ExitWithheldToReserve int64 `json:"exit_withheld_to_reserve"`
}

// PeriodReport is the deterministic result of one simulated period close.
type PeriodReport struct {
	Period                int32 `json:"period"`
	Payments              int   `json:"payments"`
	DelayedPayments       int   `json:"delayed_payments"`
	OpeningCash           int64 `json:"opening_cash"`
	CashIn                int64 `json:"cash_in"`
	ExitsPaid             int64 `json:"exits_paid"`
	ExitWithheldToReserve int64 `json:"exit_withheld_to_reserve"`
	ReserveUsed           int64 `json:"reserve_used"`
	ReserveRefilled       int64 `json:"reserve_refilled"`
	BridgeDrawn           int64 `json:"bridge_drawn"`
	BridgeRepaid          int64 `json:"bridge_repaid"`
	BridgeFeesPaid        int64 `json:"bridge_fees_paid"`
	Payouts               int64 `json:"payouts"`
	ClosingCash           int64 `json:"closing_cash"`
	FundedAllocations     int   `json:"funded_allocations"`
	SlippedAllocations    int   `json:"slipped_allocations"`
	HeldAllocations       int   `json:"held_allocations"`
	ConservationBalanced  bool  `json:"conservation_balanced"`
	LedgerBalanced        bool  `json:"ledger_balanced"`
	IdempotencyVerified   bool  `json:"idempotency_verified"`
}

// Report is the deterministic output of one simulation run.
type Report struct {
	Scenario      string         `json:"scenario"`
	CampaignCode  string         `json:"campaign_code,omitempty"`
	CampaignName  string         `json:"campaign_name,omitempty"`
	ProductType   string         `json:"product_type,omitempty"`
	Currency      string         `json:"currency,omitempty"`
	Scale         int32          `json:"scale,omitempty"`
	Seed          int64          `json:"seed"`
	Periods       int32          `json:"periods"`
	Participants  []Profile      `json:"participants"`
	PeriodResults []PeriodReport `json:"period_results"`
	Totals        Totals         `json:"totals"`
	Fingerprint   string         `json:"fingerprint"`
	SimRunID      string         `json:"sim_run_id,omitempty"`
}

// InvariantFailure reports the period and account where an invariant failed.
type InvariantFailure struct {
	Period  int32  `json:"period"`
	Check   string `json:"check"`
	Account string `json:"account,omitempty"`
	Detail  string `json:"detail"`
}

func (e *InvariantFailure) Error() string {
	if e == nil {
		return ErrInvariantFailed.Error()
	}
	if e.Account != "" {
		return fmt.Sprintf(
			"simulator: invariant %s failed at period %d for account %s: %s",
			e.Check, e.Period, e.Account, e.Detail,
		)
	}
	return fmt.Sprintf(
		"simulator: invariant %s failed at period %d: %s",
		e.Check, e.Period, e.Detail,
	)
}

// Unwrap ties InvariantFailure to ErrInvariantFailed.
func (e *InvariantFailure) Unwrap() error { return ErrInvariantFailed }

type simQuota struct {
	profile           Profile
	id                string
	participantID     string
	quotaNo           string
	state             string
	targetAmount      int64
	paidAmount        int64
	installmentAmount int64
	installmentCount  int32
	targetPeriod      int32
	strategy          string
	policyVersion     string
	slicesFunded      int32
	exited            bool
	delivered         bool
}

func (q *simQuota) asPoolQuota(poolID, currency string, scale int32) pool.Quota {
	return pool.Quota{
		ID:                q.id,
		PoolID:            poolID,
		QuotaNo:           q.quotaNo,
		ParticipantID:     q.participantID,
		State:             q.state,
		TargetAmount:      q.targetAmount,
		PaidAmount:        q.paidAmount,
		InstallmentAmount: q.installmentAmount,
		Currency:          currency,
		Scale:             scale,
		InstallmentCount:  q.installmentCount,
		TargetPeriod:      q.targetPeriod,
		DeliveryStrategy:  q.strategy,
		PolicyVersion:     q.policyVersion,
	}
}

type paymentReplay struct {
	input      pool.RecordPaymentInput
	paymentID  string
	ledgerTxID string
}

type simState struct {
	options       Options
	campaign      *CampaignSpec
	token         string
	poolID        string
	facilityID    string
	currency      string
	scale         int32
	policyVersion string
	reserveTarget int64
	bridgeCap     int64
	bridgeFeeBps  int32
	splitCount    int32
	engine        *policy.Engine
	gate          collateral.Gate
	actor         policy.Actor
	quotas        []*simQuota
	quotaByID     map[string]*simQuota
	plan          scenarioPlan
	profiles      []Profile
	results       []PeriodReport
	totals        Totals
	openingCash   int64
}

// Run executes one isolated deterministic simulation run against db. It
// records the run in runtime.sim_runs, stops on the first failed period
// invariant, and marks the run FAILED with the failure details.
func Run(ctx context.Context, db *pgxpool.Pool, options Options) (Report, error) {
	if db == nil {
		return Report{}, fmt.Errorf("%w: database pool is required", ErrInvalidOptions)
	}
	options, err := normalizeOptions(options)
	if err != nil {
		return Report{}, err
	}
	token := newRunToken()
	var run runtimepkg.SimRun
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		run, err = runtimepkg.CreateSimRun(ctx, tx, runtimepkg.CreateSimRunInput{
			IdempotencyKey: token + ":sim:create",
			Name:           options.Name,
			Seed:           options.Seed,
			Scenario:       options.Scenario,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: create sim run: %w", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtimepkg.StartSimRun(ctx, tx, runtimepkg.StartSimRunInput{
			IdempotencyKey: token + ":sim:start",
			SimRunID:       run.ID,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: start sim run: %w", err)
	}

	report, runErr := execute(ctx, db, options, token)
	if runErr != nil {
		payload := failureReport(options, report, runErr)
		finishErr := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtimepkg.FinishSimRun(ctx, tx, runtimepkg.FinishSimRunInput{
				IdempotencyKey:  token + ":sim:finish",
				SimRunID:        run.ID,
				Status:          runtimepkg.SimRunStatusFailed,
				InvariantReport: json.RawMessage(payload),
			})
			return err
		})
		report.SimRunID = run.ID
		if finishErr != nil {
			return report, fmt.Errorf("%w (record failed run: %v)", runErr, finishErr)
		}
		return report, runErr
	}

	payload, err := json.Marshal(report)
	if err != nil {
		return Report{}, fmt.Errorf("simulator: encode report: %w", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := runtimepkg.FinishSimRun(ctx, tx, runtimepkg.FinishSimRunInput{
			IdempotencyKey:  token + ":sim:finish",
			SimRunID:        run.ID,
			Status:          runtimepkg.SimRunStatusCompleted,
			InvariantReport: json.RawMessage(payload),
		})
		return err
	}); err != nil {
		return report, fmt.Errorf("simulator: finish sim run: %w", err)
	}
	report.SimRunID = run.ID
	return report, nil
}

func normalizeOptions(options Options) (Options, error) {
	options.Scenario = strings.TrimSpace(options.Scenario)
	if options.Campaign != nil {
		spec, err := normalizeCampaignSpec(*options.Campaign)
		if err != nil {
			return Options{}, err
		}
		options.Campaign = &spec
		options.Currency = spec.Currency
		options.Scale = spec.Scale
		options.PolicyVersion = spec.PolicyVersion
	}
	defaults := DefaultOptions(options.Scenario, options.Seed)
	if options.Periods == 0 {
		options.Periods = defaults.Periods
	}
	if options.Participants == 0 {
		options.Participants = defaults.Participants
	}
	if strings.TrimSpace(options.Name) == "" {
		if options.Campaign != nil {
			options.Name = fmt.Sprintf("%s-%s-%d", options.Campaign.Code, options.Scenario, options.Seed)
		} else {
			options.Name = defaults.Name
		}
	}
	if strings.TrimSpace(options.Currency) == "" {
		options.Currency = defaults.Currency
	}
	options.Currency = strings.ToUpper(strings.TrimSpace(options.Currency))
	if options.Campaign == nil && options.Scale == 0 {
		options.Scale = defaults.Scale
	}
	if strings.TrimSpace(options.PolicyVersion) == "" {
		options.PolicyVersion = defaults.PolicyVersion
	}
	if strings.TrimSpace(options.StartsOn) == "" {
		options.StartsOn = defaults.StartsOn
	}
	if err := validateOptions(options); err != nil {
		return Options{}, err
	}
	return options, nil
}

func failureReport(options Options, report Report, runErr error) []byte {
	payload := map[string]any{
		"scenario":          options.Scenario,
		"seed":              options.Seed,
		"periods":           options.Periods,
		"failed":            true,
		"error":             runErr.Error(),
		"periods_completed": len(report.PeriodResults),
	}
	var failure *InvariantFailure
	if errors.As(runErr, &failure) {
		payload["failure"] = failure
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"failed":true}`)
	}
	return raw
}

func execute(ctx context.Context, db *pgxpool.Pool, options Options, token string) (Report, error) {
	campaign := options.Campaign
	strategy := pool.DeliveryStrategyLottery
	currency := options.Currency
	scale := options.Scale
	policyVersion := options.PolicyVersion
	reserveTargetValue := reserveTarget
	bridgeCapValue := bridgeCap
	bridgeFeeValue := bridgeFeeBps
	splitCount := int32(2)
	targetPeriod := simTargetPeriod
	if campaign != nil {
		strategy = campaign.DeliveryStrategy
		currency = campaign.Currency
		scale = campaign.Scale
		policyVersion = campaign.PolicyVersion
		reserveTargetValue = campaign.ReserveTarget
		bridgeCapValue = campaign.BridgeCap
		bridgeFeeValue = campaign.BridgeFeeBps
		splitCount = campaign.SplitCount
		targetPeriod = campaign.TargetPeriod
	}
	profiles := generateProfiles(options)
	plan := buildScenarioPlan(options.Scenario, options.Periods, profiles, campaign)
	poolStart, err := parseDate(options.StartsOn)
	if err != nil {
		return Report{}, fmt.Errorf("%w: invalid starts_on: %v", ErrInvalidOptions, err)
	}
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		return Report{}, fmt.Errorf("simulator: create policy engine: %w", err)
	}
	gate := collateral.NewGate()
	state := &simState{
		options:       options,
		engine:        engine,
		gate:          gate,
		actor:         policy.Actor{Subject: "simulator", Roles: []string{"operator"}},
		campaign:      campaign,
		token:         token,
		currency:      currency,
		scale:         scale,
		policyVersion: policyVersion,
		reserveTarget: reserveTargetValue,
		bridgeCap:     bridgeCapValue,
		bridgeFeeBps:  bridgeFeeValue,
		splitCount:    splitCount,
		plan:          plan,
		profiles:      profiles,
		quotaByID:     make(map[string]*simQuota),
	}

	// Create and activate the simulation pool.
	var createdPool pool.Pool
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   token + ":pool:create",
			Code:             "SIM-" + strings.ToUpper(token[:10]),
			Name:             "Sentetik Simülasyon Havuzu",
			Currency:         currency,
			Scale:            scale,
			DeliveryStrategy: strategy,
			PolicyVersion:    policyVersion,
			StartsOn:         options.StartsOn,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: create pool: %w", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: token + ":pool:activate",
			PoolID:         createdPool.ID,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: activate pool: %w", err)
	}
	state.poolID = createdPool.ID
	if err := state.setupPolicyFixture(ctx, db, engine); err != nil {
		return Report{}, err
	}

	// Create and activate one quota for every synthetic participant.
	for _, profile := range profiles {
		var quota pool.Quota
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			quota, err = pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
				IdempotencyKey:    token + ":quota:create:" + profile.QuotaNo,
				PoolID:            createdPool.ID,
				QuotaNo:           profile.QuotaNo,
				ParticipantID:     profile.ParticipantID,
				TargetAmount:      profile.TargetAmount,
				InstallmentAmount: profile.InstallmentAmount,
				InstallmentCount:  profile.TermMonths,
				TargetPeriod:      targetPeriod,
				DeliveryStrategy:  strategy,
				PolicyVersion:     policyVersion,
			})
			return err
		}); err != nil {
			return Report{}, fmt.Errorf("simulator: create quota %s: %w", profile.QuotaNo, err)
		}
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			quota, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: token + ":quota:active:" + profile.QuotaNo,
				QuotaID:        quota.ID,
				TargetState:    pool.QuotaStateActive,
			})
			return err
		}); err != nil {
			return Report{}, fmt.Errorf("simulator: activate quota %s: %w", profile.QuotaNo, err)
		}
		if strategy == pool.DeliveryStrategyAccelerated || strategy == pool.DeliveryStrategyRevised {
			if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				created, err := collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
					IdempotencyKey: token + ":collateral:" + profile.QuotaNo,
					QuotaID:        quota.ID,
					ParticipantID:  quota.ParticipantID,
					CollateralType: "CASH",
					Description:    "Simulation delivery collateral",
					Currency:       currency,
					Scale:          scale,
					AppraisedValue: quota.TargetAmount,
					PolicyVersion:  policyVersion,
				})
				if err != nil {
					return err
				}
				_, err = collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
					IdempotencyKey: token + ":lien:" + profile.QuotaNo,
					CollateralID:   created.ID,
					PoolID:         state.poolID,
					Priority:       1,
					Amount:         quota.TargetAmount,
				})
				return err
			}); err != nil {
				return Report{}, fmt.Errorf("simulator: quota %s collateral fixture: %w", profile.QuotaNo, err)
			}
		}
		simQ := &simQuota{
			profile:           profile,
			id:                quota.ID,
			participantID:     quota.ParticipantID,
			quotaNo:           quota.QuotaNo,
			state:             quota.State,
			targetAmount:      quota.TargetAmount,
			paidAmount:        quota.PaidAmount,
			installmentAmount: quota.InstallmentAmount,
			installmentCount:  quota.InstallmentCount,
			policyVersion:     quota.PolicyVersion,
		}
		state.quotas = append(state.quotas, simQ)
		state.quotaByID[quota.ID] = simQ
	}

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.ConfigureReserve(ctx, tx, liquidity.ConfigureReserveInput{
			IdempotencyKey: token + ":reserve",
			PoolID:         state.poolID,
			Currency:       currency,
			Scale:          scale,
			TargetAmount:   reserveTargetValue,
			PolicyVersion:  policyVersion,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: configure reserve: %w", err)
	}
	if bridgeCapValue > 0 {
		var facility liquidity.BridgeFacility
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			facility, err = liquidity.CreateBridgeFacility(ctx, tx, liquidity.CreateBridgeFacilityInput{
				IdempotencyKey: token + ":facility",
				Code:           "SIM-BR-" + strings.ToUpper(token[:8]),
				ProviderName:   "Sentetik Köprü Bankası",
				Currency:       currency,
				Scale:          scale,
				CapAmount:      bridgeCapValue,
				FeeBps:         bridgeFeeValue,
				PolicyVersion:  policyVersion,
			})
			return err
		}); err != nil {
			return Report{}, fmt.Errorf("simulator: create bridge facility: %w", err)
		}
		state.facilityID = facility.ID
	} else {
		// A zero-cap campaign must not accidentally select a facility created
		// by an earlier run in the shared simulation database. A fee above the
		// close-period cap makes the explicit blocker facility ineligible.
		var blocker liquidity.BridgeFacility
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			blocker, err = liquidity.CreateBridgeFacility(ctx, tx, liquidity.CreateBridgeFacilityInput{
				IdempotencyKey: token + ":facility-blocker",
				Code:           "SIM-NOBR-" + strings.ToUpper(token[:8]),
				ProviderName:   "Köprü kullanılmayan senaryo",
				Currency:       currency,
				Scale:          scale,
				CapAmount:      1,
				FeeBps:         100000,
				PolicyVersion:  policyVersion,
			})
			return err
		}); err != nil {
			return Report{}, fmt.Errorf("simulator: create no-bridge marker facility: %w", err)
		}
		state.facilityID = blocker.ID
	}
	closeMaxBridgeFeeBps := maxBridgeFeeBps
	if bridgeCapValue > 0 && bridgeFeeValue > closeMaxBridgeFeeBps {
		closeMaxBridgeFeeBps = bridgeFeeValue
	}

	for period := int32(1); period <= options.Periods; period++ {
		periodStart := poolStart.AddDate(0, int(period-1), 0)
		periodEnd := periodStart.AddDate(0, 1, 0)
		periodReport := PeriodReport{Period: period, OpeningCash: state.openingCash}

		if err := state.applyPeriodEvents(ctx, db, engine, gate, period, &periodReport); err != nil {
			return state.report(), err
		}

		var (
			firstPayment *paymentReplay
			payments     int
			delayed      int
		)
		for idx, quota := range state.quotas {
			if quota.exited || period > quota.installmentCount {
				continue
			}
			if periodInList(state.plan.delayPeriods[idx], period) {
				delayed++
				continue
			}
			paidAt := periodStart.Add(5*24*time.Hour + time.Duration(idx)*time.Hour)
			input := pool.RecordPaymentInput{
				IdempotencyKey: token + ":pay:" + quota.quotaNo + ":" + fmt.Sprintf("%d", period),
				QuotaID:        quota.id,
				PeriodNo:       period,
				PaidAt:         &paidAt,
				PolicyVersion:  policyVersion,
				Reference:      fmt.Sprintf("SIM-%s-%d", quota.quotaNo, period),
			}
			var result pool.RecordPaymentResult
			if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				var err error
				result, err = pool.RecordPayment(ctx, tx, input)
				return err
			}); err != nil {
				return state.report(), fmt.Errorf("simulator: period %d payment %s: %w", period, quota.quotaNo, err)
			}
			quota.state = result.Quota.State
			quota.paidAmount = result.Quota.PaidAmount
			payments++
			if firstPayment == nil {
				firstPayment = &paymentReplay{
					input:      input,
					paymentID:  result.Payment.ID,
					ledgerTxID: result.Payment.LedgerTransactionID,
				}
			}
		}
		periodReport.Payments = payments
		periodReport.DelayedPayments = delayed
		state.totals.Payments += payments
		state.totals.DelayedPayments += delayed

		if periodInList(state.plan.deliveryPeriods, period) {
			if err := state.createDelivery(ctx, db, period); err != nil {
				return state.report(), err
			}
		}

		closeInput := liquidity.ClosePeriodInput{
			IdempotencyKey:   token + ":close:" + fmt.Sprintf("%d", period),
			PoolID:           state.poolID,
			Period:           period,
			Currency:         currency,
			Scale:            scale,
			PolicyVersion:    policyVersion,
			SlipDeltaPeriods: slipDeltaPeriods,
			MaxSlipCount:     defaultMaxSlip,
			FacilityID:       state.facilityID,
			MaxBridgeFeeBps:  closeMaxBridgeFeeBps,
		}
		var closeResult liquidity.ClosePeriodResult
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			closeResult, err = liquidity.ClosePeriod(ctx, tx, closeInput)
			return err
		}); err != nil {
			return state.report(), fmt.Errorf("simulator: period %d close: %w", period, err)
		}
		periodReport.OpeningCash = closeResult.OpeningCash
		periodReport.CashIn = closeResult.CashIn
		periodReport.ExitsPaid = closeResult.ExitsPaid
		periodReport.ExitWithheldToReserve = closeResult.ExitWithheldToReserve
		periodReport.ClosingCash = closeResult.ClosingCash
		periodReport.ReserveUsed = closeResult.ReserveUsed
		periodReport.ReserveRefilled = closeResult.ReserveRefilled
		periodReport.BridgeDrawn = closeResult.BridgeDrawn
		periodReport.BridgeRepaid = closeResult.BridgeRepaid
		periodReport.BridgeFeesPaid = closeResult.BridgeFeesPaid
		periodReport.Payouts = closeResult.Payouts
		periodReport.FundedAllocations = len(closeResult.Funded)
		periodReport.SlippedAllocations = len(closeResult.Slipped)
		periodReport.HeldAllocations = len(closeResult.Held)
		state.totals.CashIn += closeResult.CashIn
		state.totals.ExitsPaid += closeResult.ExitsPaid
		state.totals.ExitWithheldToReserve += closeResult.ExitWithheldToReserve
		state.totals.ReserveUsed += closeResult.ReserveUsed
		state.totals.ReserveRefilled += closeResult.ReserveRefilled
		state.totals.BridgeDrawn += closeResult.BridgeDrawn
		state.totals.BridgeRepaid += closeResult.BridgeRepaid
		state.totals.BridgeFeesPaid += closeResult.BridgeFeesPaid
		state.totals.Payouts += closeResult.Payouts

		checks, checkErr := verifyPeriod(ctx, db, periodCheckInput{
			period:       period,
			periodStart:  periodStart,
			periodEnd:    periodEnd,
			currency:     currency,
			scale:        scale,
			closeResult:  closeResult,
			closeInput:   closeInput,
			firstPayment: firstPayment,
		})
		periodReport.ConservationBalanced = checks.conservation
		periodReport.LedgerBalanced = checks.ledgerBalance
		periodReport.IdempotencyVerified = checks.idempotency
		state.results = append(state.results, periodReport)
		if checkErr != nil {
			return state.report(), checkErr
		}

		// Delivered winner quotas move through the quota state machine before
		// the next period so later draws exclude them.
		for _, allocation := range closeResult.Funded {
			quota := state.quotaByID[allocation.QuotaID]
			if quota == nil || quota.delivered {
				continue
			}
			if quota.strategy == pool.DeliveryStrategySplit {
				quota.slicesFunded++
				if quota.slicesFunded < state.splitCount {
					continue
				}
			}
			if err := state.markDelivered(ctx, db, quota); err != nil {
				return state.report(), err
			}
		}
		state.openingCash = closeResult.ClosingCash
	}

	report := state.report()
	report.Fingerprint = computeFingerprint(report)
	return report, nil
}

func (s *simState) applyPeriodEvents(
	ctx context.Context,
	db *pgxpool.Pool,
	engine *policy.Engine,
	gate collateral.Gate,
	period int32,
	periodReport *PeriodReport,
) error {
	for idx, periods := range s.plan.delayPeriods {
		if !periodInList(periods, period) {
			continue
		}
		quota := s.quotas[idx]
		if quota.exited || quota.state != pool.QuotaStateActive {
			continue
		}
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			updated, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: s.token + ":delinquent:" + quota.quotaNo,
				QuotaID:        quota.id,
				TargetState:    pool.QuotaStateDelinquent,
			})
			if err == nil {
				quota.state = updated.State
			}
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d mark %s delinquent: %w", period, quota.quotaNo, err)
		}
	}

	if period != 2 {
		return nil
	}
	if s.plan.earlyExit && s.plan.exitIndex >= 0 {
		quota := s.quotas[s.plan.exitIndex]
		if quota.paidAmount <= 0 {
			return fmt.Errorf("simulator: early exit quota %s has no paid principal", quota.quotaNo)
		}
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			exit, err := pool.RequestExit(ctx, tx, gate, pool.RequestExitInput{
				IdempotencyKey:     s.token + ":exit:" + quota.quotaNo,
				QuotaID:            quota.id,
				SettlementMode:     pool.SettlementModeInstallments,
				InstallmentTrigger: pool.InstallmentTriggerFixedDate,
				MaxMonths:          1,
				PrincipalBase:      quota.paidAmount,
				WithheldAmount:     0,
				SettlementAmount:   quota.paidAmount,
				PolicyVersion:      quota.policyVersion,
				FirstDueOn:         s.options.StartsOn,
			})
			if err != nil {
				return err
			}
			_, err = pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
				IdempotencyKey: s.token + ":exit-settle:" + quota.quotaNo,
				ExitID:         exit.ID,
				InstallmentNo:  1,
			})
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d early exit %s: %w", period, quota.quotaNo, err)
		}
		quota.exited = true
		quota.state = pool.QuotaStateEarlyExitSettled
		s.totals.EarlyExits++
	}
	if s.plan.transfer && s.plan.transferIndex >= 0 {
		quota := s.quotas[s.plan.transferIndex]
		toParticipantID := deterministicUUID("transferee|" + quota.quotaNo)
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			result, err := pool.TransferQuota(ctx, tx, engine, gate, pool.TransferQuotaInput{
				IdempotencyKey:  s.token + ":transfer:" + quota.quotaNo,
				QuotaID:         quota.id,
				ToParticipantID: toParticipantID,
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           s.actor,
			})
			if err == nil {
				quota.participantID = result.Quota.ParticipantID
				quota.state = result.Quota.State
			}
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d transfer %s: %w", period, quota.quotaNo, err)
		}
		s.totals.Transfers++
	}
	if s.plan.revision && s.plan.revisionIndex >= 0 {
		quota := s.quotas[s.plan.revisionIndex]
		newTarget := quota.targetAmount + quota.installmentAmount
		newTerm := quota.installmentCount + 1
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			result, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey:       s.token + ":revise:" + quota.quotaNo,
				QuotaID:              quota.id,
				EffectivePeriod:      2,
				NewTargetAmount:      newTarget,
				NewInstallmentAmount: quota.installmentAmount,
				NewTermMonths:        newTerm,
				Actor:                s.actor,
			})
			if err == nil {
				quota.targetAmount = result.Quota.TargetAmount
				quota.installmentAmount = result.Quota.InstallmentAmount
				quota.installmentCount = result.Quota.InstallmentCount
				quota.state = result.Quota.State
			}
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d revise %s: %w", period, quota.quotaNo, err)
		}
		s.totals.Revisions++
	}
	return nil
}

func (s *simState) setupPolicyFixture(ctx context.Context, db *pgxpool.Pool, engine *policy.Engine) error {
	keySeed := sha256.Sum256([]byte(s.token + ":policy-signing-key"))
	privateKey := ed25519.NewKeyFromSeed(keySeed[:])
	publicKey := privateKey.Public().(ed25519.PublicKey)
	signingKeyID := "sim-key-" + s.token
	policyKey := "sim.guard." + s.token
	expression := `actor.subject == "simulator" && (mutation.operation == "ALLOCATION" || mutation.operation == "REVISION" || mutation.operation == "TRANSFER")`
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		if _, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
			IdempotencyKey: s.token + ":sim-policy-key",
			ID:             signingKeyID,
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		}); err != nil {
			return err
		}
		if _, err := policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
			IdempotencyKey: s.token + ":sim-policy",
			PolicyKey:      policyKey,
			Name:           "Simulation bound policy",
		}); err != nil {
			return err
		}
		version, err := policy.CreatePolicyVersion(ctx, tx, engine, policy.CreatePolicyVersionInput{
			IdempotencyKey:     s.token + ":sim-policy-version",
			PolicyKey:          policyKey,
			Version:            1,
			Expression:         expression,
			InputSchemaVersion: policy.ContextSchemaVersionV2,
		})
		if err != nil {
			return err
		}
		payload, err := policy.CanonicalSnapshotPayload(
			policyKey, version.Version, version.Expression,
			version.InputSchemaVersion, version.Checksum,
		)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(payload)
		if _, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
			IdempotencyKey: s.token + ":sim-policy-activate",
			PolicyKey:      policyKey,
			Version:        version.Version,
			Snapshot: policy.SignedSnapshot{
				Payload:            payload,
				PayloadChecksum:    digest[:],
				SignatureAlgorithm: "ed25519",
				SigningKeyID:       signingKeyID,
				Signature:          ed25519.Sign(privateKey, payload),
				SignedAt:           time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		}); err != nil {
			return err
		}
		for _, operation := range []string{
			policy.OperationAllocation, policy.OperationRevision, policy.OperationTransfer,
		} {
			if _, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  s.token + ":sim-policy-bind:" + operation,
				PoolID:          s.poolID,
				Operation:       operation,
				PolicyVersionID: version.ID,
				BoundBy:         "simulator",
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("simulator: setup bound policy fixture: %w", err)
	}
	return nil
}

func (s *simState) findNextDeliveryQuota() *simQuota {
	for _, quota := range s.quotas {
		if quota.exited || quota.delivered {
			continue
		}
		if quota.state != pool.QuotaStateActive && quota.state != pool.QuotaStateEligible {
			continue
		}
		if quota.strategy == pool.DeliveryStrategySplit && quota.slicesFunded >= s.splitCount {
			continue
		}
		return quota
	}
	return nil
}

func (s *simState) createDelivery(ctx context.Context, db *pgxpool.Pool, period int32) error {
	strategy := pool.DeliveryStrategyLottery
	if s.campaign != nil {
		strategy = s.campaign.DeliveryStrategy
	}
	var (
		winner      *simQuota
		drawEntryID string
		plan        pool.AllocationPlan
		draw        pool.Draw
	)
	switch strategy {
	case pool.DeliveryStrategyLottery:
		seed := deterministicSeed(fmt.Sprintf("%s|%d|%d", s.options.Scenario, s.options.Seed, period))
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			draw, err = pool.RunDraw(ctx, tx, pool.DrawInput{
				IdempotencyKey: s.token + ":draw:" + fmt.Sprintf("%d", period),
				PoolID:         s.poolID,
				Period:         period,
				DrawNo:         1,
				Seed:           seed,
				Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
				PolicyVersion:  s.policyVersion,
			})
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d lottery draw: %w", period, err)
		}
		s.totals.Draws++
		var winnerEntry *pool.DrawEntry
		for i := range draw.Entries {
			if draw.Entries[i].Selected {
				winnerEntry = &draw.Entries[i]
				break
			}
		}
		if winnerEntry == nil {
			return fmt.Errorf("simulator: period %d draw selected no quota", period)
		}
		winner = s.quotaByID[winnerEntry.QuotaID]
		if winner == nil {
			return fmt.Errorf("simulator: period %d draw selected unknown quota", period)
		}
		drawEntryID = winnerEntry.ID
		current := winner.asPoolQuota(s.poolID, s.currency, s.scale)
		var err error
		plan, err = pool.BuildLotteryPlan(current, period)
		if err != nil {
			return fmt.Errorf("simulator: period %d build lottery plan: %w", period, err)
		}
	case pool.DeliveryStrategySplit:
		winner = s.findNextDeliveryQuota()
		if winner == nil {
			return nil
		}
		sliceNo := winner.slicesFunded + 1
		base := winner.targetAmount / int64(s.splitCount)
		remainder := winner.targetAmount % int64(s.splitCount)
		amount := base
		if sliceNo == s.splitCount {
			amount += remainder
		}
		if amount <= 0 {
			return fmt.Errorf("simulator: period %d split slice amount must be positive", period)
		}
		plan = pool.AllocationPlan{
			QuotaID:       winner.id,
			Period:        period,
			Currency:      s.currency,
			Scale:         s.scale,
			Amount:        amount,
			FundingMix:    pool.FundingMix{Hold: amount},
			Conditions:    []pool.AllocationCondition{{Code: "SPLIT_SLICE", Satisfied: true, Detail: fmt.Sprintf("slice=%d/%d", sliceNo, s.splitCount)}},
			PolicyVersion: winner.policyVersion,
			ReasonCode:    pool.ReasonCodeSplitDelivery,
		}
	default:
		winner = s.findNextDeliveryQuota()
		if winner == nil {
			return nil
		}
		reason := pool.ReasonCodeSequentialDelivery
		conditionCode := "SEQUENTIAL_ORDER"
		switch strategy {
		case pool.DeliveryStrategyAccelerated:
			reason = pool.ReasonCodeAcceleratedDelivery
			conditionCode = "ACCELERATED_SIMULATED"
		case pool.DeliveryStrategyRevised:
			reason = pool.ReasonCodeRevision
			conditionCode = "REVISED_SCHEDULE"
		}
		plan = pool.AllocationPlan{
			QuotaID:       winner.id,
			Period:        period,
			Currency:      s.currency,
			Scale:         s.scale,
			Amount:        winner.targetAmount,
			FundingMix:    pool.FundingMix{Hold: winner.targetAmount},
			Conditions:    []pool.AllocationCondition{{Code: conditionCode, Satisfied: true}},
			PolicyVersion: winner.policyVersion,
			ReasonCode:    reason,
		}
	}
	allocationInput := pool.CreateAllocationInput{
		IdempotencyKey: s.token + ":allocation:" + fmt.Sprintf("%d", period),
		Plan:           plan,
		DrawEntryID:    drawEntryID,
		Actor:          s.actor,
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.CreateAllocation(ctx, tx, s.engine, s.gate, allocationInput)
		return err
	}); err != nil {
		return fmt.Errorf("simulator: period %d create allocation: %w", period, err)
	}
	s.totals.Allocations++
	return nil
}

func (s *simState) markDelivered(ctx context.Context, db *pgxpool.Pool, quota *simQuota) error {
	steps := []struct {
		target string
		suffix string
	}{
		{pool.QuotaStateEligible, "eligible"},
		{pool.QuotaStateScheduled, "scheduled"},
		{pool.QuotaStateDelivered, "delivered"},
	}
	for _, step := range steps {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			updated, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: s.token + ":deliver:" + step.suffix + ":" + quota.quotaNo,
				QuotaID:        quota.id,
				TargetState:    step.target,
			})
			if err == nil {
				quota.state = updated.State
			}
			return err
		}); err != nil {
			return fmt.Errorf("simulator: deliver quota %s: %w", quota.quotaNo, err)
		}
	}
	quota.delivered = true
	return nil
}

func (s *simState) report() Report {
	report := Report{
		Scenario:      s.options.Scenario,
		Currency:      s.currency,
		Scale:         s.scale,
		Seed:          s.options.Seed,
		Periods:       s.options.Periods,
		Participants:  append([]Profile(nil), s.profiles...),
		PeriodResults: append([]PeriodReport(nil), s.results...),
		Totals:        s.totals,
	}
	if s.campaign != nil {
		report.CampaignCode = s.campaign.Code
		report.CampaignName = s.campaign.Name
		report.ProductType = s.campaign.ProductType
	}
	return report
}

func computeFingerprint(report Report) string {
	copyReport := report
	copyReport.Fingerprint = ""
	copyReport.SimRunID = ""
	raw, err := json.Marshal(copyReport)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func newRunToken() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse(dateLayout, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func periodInList(periods []int32, period int32) bool {
	for _, item := range periods {
		if item == period {
			return true
		}
	}
	return false
}
