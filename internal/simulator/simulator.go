package simulator

import (
	"context"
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
	Payments        int   `json:"payments"`
	DelayedPayments int   `json:"delayed_payments"`
	EarlyExits      int   `json:"early_exits"`
	Transfers       int   `json:"transfers"`
	Revisions       int   `json:"revisions"`
	Draws           int   `json:"draws"`
	Allocations     int   `json:"allocations"`
	CashIn          int64 `json:"cash_in"`
	ExitsPaid       int64 `json:"exits_paid"`
	ReserveUsed     int64 `json:"reserve_used"`
	ReserveRefilled int64 `json:"reserve_refilled"`
	BridgeDrawn     int64 `json:"bridge_drawn"`
	BridgeRepaid    int64 `json:"bridge_repaid"`
	BridgeFeesPaid  int64 `json:"bridge_fees_paid"`
	Payouts         int64 `json:"payouts"`
}

// PeriodReport is the deterministic result of one simulated period close.
type PeriodReport struct {
	Period               int32 `json:"period"`
	Payments             int   `json:"payments"`
	DelayedPayments      int   `json:"delayed_payments"`
	OpeningCash          int64 `json:"opening_cash"`
	CashIn               int64 `json:"cash_in"`
	ExitsPaid            int64 `json:"exits_paid"`
	ReserveUsed          int64 `json:"reserve_used"`
	ReserveRefilled      int64 `json:"reserve_refilled"`
	BridgeDrawn          int64 `json:"bridge_drawn"`
	BridgeRepaid         int64 `json:"bridge_repaid"`
	BridgeFeesPaid       int64 `json:"bridge_fees_paid"`
	Payouts              int64 `json:"payouts"`
	ClosingCash          int64 `json:"closing_cash"`
	FundedAllocations    int   `json:"funded_allocations"`
	SlippedAllocations   int   `json:"slipped_allocations"`
	HeldAllocations      int   `json:"held_allocations"`
	ConservationBalanced bool  `json:"conservation_balanced"`
	LedgerBalanced       bool  `json:"ledger_balanced"`
	IdempotencyVerified  bool  `json:"idempotency_verified"`
}

// Report is the deterministic output of one simulation run.
type Report struct {
	Scenario      string         `json:"scenario"`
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
	policyVersion     string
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
		TargetPeriod:      simTargetPeriod,
		DeliveryStrategy:  pool.DeliveryStrategyLottery,
		PolicyVersion:     q.policyVersion,
	}
}

type paymentReplay struct {
	input      pool.RecordPaymentInput
	paymentID  string
	ledgerTxID string
}

type simState struct {
	options     Options
	token       string
	poolID      string
	facilityID  string
	quotas      []*simQuota
	quotaByID   map[string]*simQuota
	plan        scenarioPlan
	profiles    []Profile
	results     []PeriodReport
	totals      Totals
	openingCash int64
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
	defaults := DefaultOptions(options.Scenario, options.Seed)
	if options.Periods == 0 {
		options.Periods = defaults.Periods
	}
	if options.Participants == 0 {
		options.Participants = defaults.Participants
	}
	if strings.TrimSpace(options.Name) == "" {
		options.Name = defaults.Name
	}
	if strings.TrimSpace(options.Currency) == "" {
		options.Currency = defaults.Currency
	}
	options.Currency = strings.ToUpper(strings.TrimSpace(options.Currency))
	if options.Scale == 0 {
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
	profiles := generateProfiles(options)
	plan := buildScenarioPlan(options.Scenario, options.Periods, profiles)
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
		options:   options,
		token:     token,
		plan:      plan,
		profiles:  profiles,
		quotaByID: make(map[string]*simQuota),
	}

	// Create and activate the simulation pool.
	var createdPool pool.Pool
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		createdPool, err = pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   token + ":pool:create",
			Code:             "SIM-" + strings.ToUpper(token[:10]),
			Name:             "Sentetik Simülasyon Havuzu",
			Currency:         options.Currency,
			Scale:            options.Scale,
			DeliveryStrategy: pool.DeliveryStrategyLottery,
			PolicyVersion:    options.PolicyVersion,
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
				TargetPeriod:      simTargetPeriod,
				DeliveryStrategy:  pool.DeliveryStrategyLottery,
				PolicyVersion:     options.PolicyVersion,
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
			Currency:       options.Currency,
			Scale:          options.Scale,
			TargetAmount:   reserveTarget,
			PolicyVersion:  options.PolicyVersion,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: configure reserve: %w", err)
	}
	var facility liquidity.BridgeFacility
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		facility, err = liquidity.CreateBridgeFacility(ctx, tx, liquidity.CreateBridgeFacilityInput{
			IdempotencyKey: token + ":facility",
			Code:           "SIM-BR-" + strings.ToUpper(token[:8]),
			ProviderName:   "Sentetik Köprü Bankası",
			Currency:       options.Currency,
			Scale:          options.Scale,
			CapAmount:      bridgeCap,
			FeeBps:         bridgeFeeBps,
			PolicyVersion:  options.PolicyVersion,
		})
		return err
	}); err != nil {
		return Report{}, fmt.Errorf("simulator: create bridge facility: %w", err)
	}
	state.facilityID = facility.ID

	for period := int32(1); period <= options.Periods; period++ {
		periodStart := poolStart.AddDate(0, int(period-1), 0)
		periodEnd := periodStart.AddDate(0, 1, 0)
		periodReport := PeriodReport{Period: period, OpeningCash: state.openingCash}

		if err := state.applyPeriodEvents(ctx, db, engine, gate, period, &periodReport); err != nil {
			return state.report(), err
		}

		var (
			cashIn       int64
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
				PolicyVersion:  options.PolicyVersion,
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
			cashIn += result.Payment.Amount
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
		periodReport.CashIn = cashIn
		state.totals.Payments += payments
		state.totals.DelayedPayments += delayed
		state.totals.CashIn += cashIn

		if periodInList(state.plan.deliveryPeriods, period) {
			if err := state.createDelivery(ctx, db, period); err != nil {
				return state.report(), err
			}
		}

		closeInput := liquidity.ClosePeriodInput{
			IdempotencyKey:   token + ":close:" + fmt.Sprintf("%d", period),
			PoolID:           state.poolID,
			Period:           period,
			Currency:         options.Currency,
			Scale:            options.Scale,
			PolicyVersion:    options.PolicyVersion,
			OpeningCash:      state.openingCash,
			CashIn:           cashIn,
			ExitsPaid:        periodReport.ExitsPaid,
			SlipDeltaPeriods: slipDeltaPeriods,
			MaxSlipCount:     defaultMaxSlip,
			FacilityID:       state.facilityID,
			MaxBridgeFeeBps:  maxBridgeFeeBps,
		}
		var closeResult liquidity.ClosePeriodResult
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			closeResult, err = liquidity.ClosePeriod(ctx, tx, closeInput)
			return err
		}); err != nil {
			return state.report(), fmt.Errorf("simulator: period %d close: %w", period, err)
		}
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
		state.totals.ExitsPaid += periodReport.ExitsPaid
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
			currency:     options.Currency,
			scale:        options.Scale,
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
			if _, err := pool.RequestExit(ctx, tx, gate, pool.RequestExitInput{
				IdempotencyKey:   s.token + ":exit:" + quota.quotaNo,
				QuotaID:          quota.id,
				SettlementMode:   pool.SettlementModeLumpSum,
				PrincipalBase:    quota.paidAmount,
				WithheldAmount:   0,
				SettlementAmount: quota.paidAmount,
				PolicyVersion:    quota.policyVersion,
			}); err != nil {
				return err
			}
			_, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: s.token + ":exit-state:" + quota.quotaNo,
				QuotaID:        quota.id,
				TargetState:    pool.QuotaStateEarlyExitSettled,
			})
			return err
		}); err != nil {
			return fmt.Errorf("simulator: period %d early exit %s: %w", period, quota.quotaNo, err)
		}
		quota.exited = true
		quota.state = pool.QuotaStateEarlyExitSettled
		periodReport.ExitsPaid += quota.paidAmount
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

func (s *simState) createDelivery(ctx context.Context, db *pgxpool.Pool, period int32) error {
	seed := deterministicSeed(fmt.Sprintf("%s|%d|%d", s.options.Scenario, s.options.Seed, period))
	var draw pool.Draw
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		draw, err = pool.RunDraw(ctx, tx, pool.DrawInput{
			IdempotencyKey: s.token + ":draw:" + fmt.Sprintf("%d", period),
			PoolID:         s.poolID,
			Period:         period,
			DrawNo:         1,
			Seed:           seed,
			Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
			PolicyVersion:  s.options.PolicyVersion,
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
	winner := s.quotaByID[winnerEntry.QuotaID]
	if winner == nil {
		return fmt.Errorf("simulator: period %d draw selected unknown quota", period)
	}
	current := winner.asPoolQuota(s.poolID, s.options.Currency, s.options.Scale)
	plan, err := pool.BuildLotteryPlan(current, period)
	if err != nil {
		return fmt.Errorf("simulator: period %d build lottery plan: %w", period, err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := pool.CreateAllocation(ctx, tx, pool.CreateAllocationInput{
			IdempotencyKey: s.token + ":allocation:" + fmt.Sprintf("%d", period),
			Plan:           plan,
			DrawEntryID:    winnerEntry.ID,
		})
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
	return Report{
		Scenario:      s.options.Scenario,
		Seed:          s.options.Seed,
		Periods:       s.options.Periods,
		Participants:  append([]Profile(nil), s.profiles...),
		PeriodResults: append([]PeriodReport(nil), s.results...),
		Totals:        s.totals,
	}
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
