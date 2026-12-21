// Package migrations embeds the forward-only SQL migrations for tranche.
package migrations

import "embed"

// FS holds every SQL migration in this directory.
//
//go:embed *.sql
var FS embed.FS
