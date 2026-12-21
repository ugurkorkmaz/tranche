package simulator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// DefaultOptions returns deterministic simulator options for a scenario and
// seed. Zero fields in a caller-supplied Options are replaced with these
// values.
func DefaultOptions(scenario string, seed int64) Options {
	return Options{
		Scenario:      scenario,
		Seed:          seed,
		Periods:       6,
		Participants:  6,
		Name:          fmt.Sprintf("simulator-%s-%d", scenario, seed),
		Currency:      "TRY",
		Scale:         2,
		PolicyVersion: "v1",
		StartsOn:      "2030-01-01",
	}
}

// ScenarioNames lists the built-in deterministic scenarios.
var ScenarioNames = []string{
	ScenarioBaseline,
	ScenarioDelayWave,
	ScenarioEarlyExit,
	ScenarioTransferRevision,
	ScenarioStress,
}

// Profile is one synthetic participant generated deterministically from a seed.
type Profile struct {
	Index             int    `json:"index"`
	Name              string `json:"name"`
	ParticipantID     string `json:"participant_id"`
	QuotaNo           string `json:"quota_no"`
	TermMonths        int32  `json:"term_months"`
	InstallmentAmount int64  `json:"installment_amount"`
	TargetAmount      int64  `json:"target_amount"`
	RiskScore         int    `json:"risk_score"`
}

type scenarioPlan struct {
	delayPeriods    map[int][]int32
	earlyExit       bool
	transfer        bool
	revision        bool
	deliveryPeriods []int32
	delayedIndex    int
	exitIndex       int
	transferIndex   int
	revisionIndex   int
}

// splitMix64 is a small deterministic integer PRNG. It avoids floating-point
// math and stays identical across Go releases.
type splitMix64 struct {
	state uint64
}

func newRNG(seed int64) *splitMix64 {
	return &splitMix64{state: uint64(seed) ^ 0x9e3779b97f4a7c15}
}

func (r *splitMix64) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *splitMix64) intn(n int) int {
	if n <= 1 {
		return 0
	}
	return int(r.next() % uint64(n))
}

func (r *splitMix64) uuid() string {
	var raw [16]byte
	for i := 0; i < len(raw); i += 8 {
		value := r.next()
		for j := 0; j < 8; j++ {
			raw[i+j] = byte(value >> (8 * j))
		}
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return formatUUID(raw)
}

func formatUUID(raw [16]byte) string {
	encoded := hex.EncodeToString(raw[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" +
		encoded[16:20] + "-" + encoded[20:32]
}

func deterministicUUID(label string) string {
	sum := sha256.Sum256([]byte(label))
	var raw [16]byte
	copy(raw[:], sum[:16])
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return formatUUID(raw)
}

func deterministicSeed(label string) []byte {
	sum := sha256.Sum256([]byte(label))
	return sum[:]
}

func generateProfiles(options Options) []Profile {
	rng := newRNG(options.Seed)
	terms := []int32{24, 60, 120}
	const installmentAmount int64 = 100_000
	profiles := make([]Profile, 0, options.Participants)
	for i := 0; i < options.Participants; i++ {
		term := terms[i%len(terms)]
		installment := installmentAmount
		target := int64(term) * installmentAmount
		if options.Campaign != nil {
			term = options.Campaign.TermMonths
			installment = options.Campaign.InstallmentAmount
			target = options.Campaign.TargetAmount
		}
		risk := 20 + rng.intn(61)
		profiles = append(profiles, Profile{
			Index:             i,
			Name:              fmt.Sprintf("Sentetik Katılımcı %d", i+1),
			ParticipantID:     rng.uuid(),
			QuotaNo:           fmt.Sprintf("SIM-Q-%03d", i+1),
			TermMonths:        term,
			InstallmentAmount: installment,
			TargetAmount:      target,
			RiskScore:         risk,
		})
	}
	return profiles
}

func buildScenarioPlan(scenario string, periods int32, profiles []Profile, campaign *CampaignSpec) scenarioPlan {
	plan := scenarioPlan{
		delayPeriods:  make(map[int][]int32),
		delayedIndex:  -1,
		exitIndex:     -1,
		transferIndex: -1,
		revisionIndex: -1,
	}
	if periods >= 2 {
		plan.deliveryPeriods = []int32{2}
	}
	if scenario == ScenarioStress && periods >= 3 {
		plan.deliveryPeriods = append(plan.deliveryPeriods, 3)
	}
	if campaign != nil && campaign.DeliveryStrategy == "SPLIT" {
		plan.deliveryPeriods = make([]int32, 0)
		for period := int32(2); period <= periods; period++ {
			plan.deliveryPeriods = append(plan.deliveryPeriods, period)
		}
	}
	if len(profiles) == 0 {
		return plan
	}

	// The highest-risk profile becomes the delayed payer for wave scenarios.
	delayed := 0
	for i := 1; i < len(profiles); i++ {
		if profiles[i].RiskScore > profiles[delayed].RiskScore {
			delayed = i
		}
	}
	plan.delayedIndex = delayed

	// The lowest-risk non-delayed profile takes the early exit when enabled.
	for i := 0; i < len(profiles); i++ {
		if i != delayed {
			plan.exitIndex = i
			break
		}
	}
	if len(profiles) > 1 && plan.exitIndex == -1 {
		plan.exitIndex = 0
	}
	used := map[int]bool{delayed: true, plan.exitIndex: true}
	for i := 0; i < len(profiles); i++ {
		if !used[i] {
			plan.transferIndex = i
			used[i] = true
			break
		}
	}
	for i := 0; i < len(profiles); i++ {
		if !used[i] {
			plan.revisionIndex = i
			break
		}
	}

	earlyExitAllowed := campaign == nil || campaign.EarlyExitAllowed
	transferAllowed := campaign == nil || campaign.TransferAllowed
	revisionAllowed := campaign == nil || campaign.RevisionAllowed
	switch scenario {
	case ScenarioDelayWave:
		if periods >= 2 {
			plan.delayPeriods[delayed] = []int32{2}
		}
	case ScenarioEarlyExit:
		plan.earlyExit = earlyExitAllowed
	case ScenarioTransferRevision:
		plan.transfer = transferAllowed
		plan.revision = revisionAllowed
	case ScenarioStress:
		if periods >= 2 {
			plan.delayPeriods[delayed] = []int32{2}
			if periods >= 3 {
				plan.delayPeriods[delayed] = append(plan.delayPeriods[delayed], 3)
			}
		}
		plan.earlyExit = earlyExitAllowed
		plan.transfer = transferAllowed
		plan.revision = revisionAllowed
	}
	return plan
}

func scenarioValid(scenario string) bool {
	for _, item := range ScenarioNames {
		if item == scenario {
			return true
		}
	}
	return false
}

func validateOptions(options Options) error {
	scenario := strings.TrimSpace(options.Scenario)
	if !scenarioValid(scenario) {
		return fmt.Errorf("%w: unknown scenario %q (supported: %s)",
			ErrInvalidOptions, scenario, strings.Join(ScenarioNames, ", "))
	}
	if options.Periods <= 0 || options.Periods > 120 {
		return fmt.Errorf("%w: periods must be between 1 and 120", ErrInvalidOptions)
	}
	if options.Participants <= 0 || options.Participants > 24 {
		return fmt.Errorf("%w: participants must be between 1 and 24", ErrInvalidOptions)
	}
	if len(options.Currency) != 3 || options.Currency != strings.ToUpper(options.Currency) {
		return fmt.Errorf("%w: currency must be three uppercase letters", ErrInvalidOptions)
	}
	if options.Scale < 0 || options.Scale > 9 {
		return fmt.Errorf("%w: scale must be between 0 and 9", ErrInvalidOptions)
	}
	if strings.TrimSpace(options.PolicyVersion) == "" {
		return fmt.Errorf("%w: policy_version is required", ErrInvalidOptions)
	}
	if _, err := parseDate(options.StartsOn); err != nil {
		return fmt.Errorf("%w: starts_on must be YYYY-MM-DD", ErrInvalidOptions)
	}
	return nil
}
