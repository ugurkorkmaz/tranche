package api

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config controls the API server process.
type Config struct {
	DatabaseURL    string
	GRPCAddr       string
	HTTPAddr       string
	RequestTimeout time.Duration
	DemoMode       bool
}

// ConfigFromEnv loads API configuration from environment variables.
func ConfigFromEnv() (Config, error) {
	cfg := Config{
		DatabaseURL:    strings.TrimSpace(os.Getenv("TRANCHE_DATABASE_URL")),
		GRPCAddr:       envOrDefault("TRANCHE_GRPC_ADDR", ":50051"),
		HTTPAddr:       envOrDefault("TRANCHE_HTTP_ADDR", ":8080"),
		RequestTimeout: 15 * time.Second,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("api: TRANCHE_DATABASE_URL is required")
	}
	if value := strings.TrimSpace(os.Getenv("TRANCHE_REQUEST_TIMEOUT")); value != "" {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("api: invalid TRANCHE_REQUEST_TIMEOUT %q", value)
		}
		cfg.RequestTimeout = duration
	}
	if value := strings.TrimSpace(os.Getenv("TRANCHE_DEMO_MODE")); value != "" {
		demo, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf("api: invalid TRANCHE_DEMO_MODE %q", value)
		}
		cfg.DemoMode = demo
	}
	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
