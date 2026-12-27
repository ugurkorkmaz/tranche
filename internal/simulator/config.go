package simulator

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Scenario names supported by the deterministic simulator.
const (
	ScenarioBaseline         = "baseline"
	ScenarioDelayWave        = "delay_wave"
	ScenarioEarlyExit        = "early_exit"
	ScenarioTransferRevision = "transfer_revision"
	ScenarioStress           = "stress"
)

// Environment variable names used to gate and isolate simulation runs.
const (
	EnvDemoMode          = "TRANCHE_DEMO_MODE"
	EnvSimDatabaseURL    = "TRANCHE_SIM_DATABASE_URL"
	EnvDatabaseURL       = "TRANCHE_DATABASE_URL"
	EnvMigrationDatabase = "TRANCHE_MIGRATION_DATABASE_URL"
)

var (
	// ErrSimulatorDisabled means demo mode is off or the simulator is not
	// explicitly enabled. Production deployments must keep it disabled.
	ErrSimulatorDisabled = errors.New("simulator: disabled outside demo mode")
	// ErrSimulatorDatabaseNotIsolated means the simulation database is missing
	// or points at the same database as the production server configuration.
	ErrSimulatorDatabaseNotIsolated = errors.New("simulator: simulation database must be separate from production")
	// ErrInvalidOptions means a simulator option is missing or malformed.
	ErrInvalidOptions = errors.New("simulator: invalid options")
	// ErrInvariantFailed means a period invariant check failed and the run
	// stopped at the reported period and account.
	ErrInvariantFailed = errors.New("simulator: invariant failed")
)

// Options controls one deterministic simulation run.
type Options struct {
	Scenario      string
	Seed          int64
	Periods       int32
	Participants  int
	Name          string
	Currency      string
	Scale         int32
	PolicyVersion string
	StartsOn      string
	// Campaign optionally drives profiles and liquidity assumptions from a
	// catalog campaign instead of the built-in rotating demo profiles.
	Campaign *CampaignSpec
}

// DatabaseURLFromEnv resolves the isolated simulation database URL. The
// simulator is disabled unless TRANCHE_DEMO_MODE is true, and it refuses to
// run against the production or migration database configured in the same
// environment.
func DatabaseURLFromEnv(getenv func(string) string) (string, error) {
	if getenv == nil {
		return "", fmt.Errorf("%w: environment reader is nil", ErrSimulatorDisabled)
	}
	demoRaw := strings.TrimSpace(getenv(EnvDemoMode))
	demo, err := strconv.ParseBool(demoRaw)
	if err != nil || !demo {
		return "", fmt.Errorf("%w: set %s=true", ErrSimulatorDisabled, EnvDemoMode)
	}
	simURL := strings.TrimSpace(getenv(EnvSimDatabaseURL))
	if simURL == "" {
		return "", fmt.Errorf(
			"%w: %s is required", ErrSimulatorDatabaseNotIsolated, EnvSimDatabaseURL,
		)
	}
	for _, name := range []string{EnvDatabaseURL, EnvMigrationDatabase} {
		other := strings.TrimSpace(getenv(name))
		if other == "" {
			continue
		}
		same, err := SameDatabase(simURL, other)
		if err != nil {
			return "", fmt.Errorf("%w: parse %s: %v", ErrSimulatorDatabaseNotIsolated, name, err)
		}
		if same {
			return "", fmt.Errorf(
				"%w: %s matches %s", ErrSimulatorDatabaseNotIsolated, EnvSimDatabaseURL, name,
			)
		}
	}
	if _, err := url.Parse(simURL); err != nil {
		return "", fmt.Errorf("%w: invalid database URL", ErrSimulatorDatabaseNotIsolated)
	}
	return simURL, nil
}

// SameDatabase reports whether two PostgreSQL URLs address the same database,
// ignoring spelling differences such as default ports, query parameters, and
// loopback host aliases.
func SameDatabase(left, right string) (bool, error) {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == right {
		return true, nil
	}
	leftURL, err := url.Parse(left)
	if err != nil {
		return false, err
	}
	rightURL, err := url.Parse(right)
	if err != nil {
		return false, err
	}
	leftHost := normalizeDatabaseHost(leftURL.Hostname())
	rightHost := normalizeDatabaseHost(rightURL.Hostname())
	leftPort := leftURL.Port()
	rightPort := rightURL.Port()
	if leftPort == "" {
		leftPort = "5432"
	}
	if rightPort == "" {
		rightPort = "5432"
	}
	leftDatabase := strings.TrimPrefix(leftURL.Path, "/")
	rightDatabase := strings.TrimPrefix(rightURL.Path, "/")
	return leftHost == rightHost && leftPort == rightPort && leftDatabase == rightDatabase, nil
}

func normalizeDatabaseHost(host string) string {
	host = strings.ToLower(host)
	if host == "localhost" {
		return "loopback"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return "loopback"
	}
	return host
}
