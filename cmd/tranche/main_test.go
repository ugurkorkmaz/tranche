package main

import (
	"testing"
)

func TestRunDispatch(t *testing.T) {
	t.Setenv("TRANCHE_DATABASE_URL", "")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no command", want: "usage: tranche <migrate|serve|simulate|verify-ledger|verify-snapshots>"},
		{name: "unknown command", args: []string{"nope"}, want: "usage: tranche <migrate|serve|simulate|verify-ledger|verify-snapshots>"},
		{name: "migrate extra argument", args: []string{"migrate", "extra"}, want: "usage: tranche migrate"},
		{name: "serve extra argument", args: []string{"serve", "extra"}, want: "usage: tranche serve"},
		{name: "simulate extra argument", args: []string{"simulate", "extra"}, want: "simulate: unexpected arguments: [extra]"},
		{name: "verify-ledger extra argument", args: []string{"verify-ledger", "extra"}, want: "verify-ledger: unexpected arguments: [extra]"},
		{name: "verify-snapshots extra argument", args: []string{"verify-snapshots", "extra"}, want: "verify-snapshots: unexpected arguments: [extra]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(tt.args)
			if err == nil {
				t.Fatalf("run(%v) = nil, want error %q", tt.args, tt.want)
			}
			if err.Error() != tt.want {
				t.Fatalf("run(%v) error = %q, want %q", tt.args, err, tt.want)
			}
		})
	}
}

func TestOpsDatabaseURL(t *testing.T) {
	const missing = "database URL is required: set TRANCHE_DATABASE_URL or -database-url"
	tests := []struct {
		name      string
		flagValue string
		envValue  string
		want      string
		wantErr   string
	}{
		{name: "flag wins and is trimmed", flagValue: " postgres://flag ", envValue: "postgres://env", want: "postgres://flag"},
		{name: "blank flag falls back to env", flagValue: "  ", envValue: " postgres://env ", want: "postgres://env"},
		{name: "empty flag and env", flagValue: "", envValue: "", wantErr: missing},
		{name: "blank env", flagValue: "", envValue: " \t ", wantErr: missing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TRANCHE_DATABASE_URL", tt.envValue)
			got, err := opsDatabaseURL(tt.flagValue)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("opsDatabaseURL(%q) error = %v", tt.flagValue, err)
				}
				if got != tt.want {
					t.Fatalf("opsDatabaseURL(%q) = %q, want %q", tt.flagValue, got, tt.want)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("opsDatabaseURL(%q) error = %v, want %q", tt.flagValue, err, tt.wantErr)
			}
		})
	}
}

func TestVerifyCommandsValidateBeforeConnecting(t *testing.T) {
	t.Setenv("TRANCHE_DATABASE_URL", "")
	commands := []struct {
		name string
		run  func([]string) error
	}{
		{name: "verify-ledger", run: runVerifyLedger},
		{name: "verify-snapshots", run: runVerifySnapshots},
	}
	for _, command := range commands {
		t.Run(command.name+" extra argument", func(t *testing.T) {
			err := command.run([]string{"extra"})
			if err == nil || err.Error() != command.name+": unexpected arguments: [extra]" {
				t.Fatalf("%s error = %v, want unexpected arguments error", command.name, err)
			}
		})
		t.Run(command.name+" missing database URL", func(t *testing.T) {
			err := command.run(nil)
			const want = "database URL is required: set TRANCHE_DATABASE_URL or -database-url"
			if err == nil || err.Error() != want {
				t.Fatalf("%s error = %v, want %q", command.name, err, want)
			}
		})
	}
}
