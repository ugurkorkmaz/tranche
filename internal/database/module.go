// Package database owns the PostgreSQL schemas, capability roles, migrations,
// and transaction-local module setup.
package database

import "fmt"

// Module is one isolated domain module. Its value is both the PostgreSQL
// schema name and the suffix of its capability role.
type Module string

const (
	Ledger     Module = "ledger"
	Pool       Module = "pool"
	Liquidity  Module = "liquidity"
	Collateral Module = "collateral"
	Policy     Module = "policy"
	Runtime    Module = "runtime"
)

// Modules lists every module schema in dependency-neutral order.
var Modules = []Module{
	Ledger,
	Pool,
	Liquidity,
	Collateral,
	Policy,
	Runtime,
}

// Valid reports whether m is a known module.
func (m Module) Valid() bool {
	for _, candidate := range Modules {
		if m == candidate {
			return true
		}
	}
	return false
}

// Schema returns the PostgreSQL schema name for the module.
func (m Module) Schema() string {
	return string(m)
}

// Role returns the NOLOGIN capability role for the module.
func (m Module) Role() string {
	return "tranche_" + string(m)
}

// ParseModule turns a schema name into a Module.
func ParseModule(name string) (Module, error) {
	module := Module(name)
	if !module.Valid() {
		return "", fmt.Errorf("database: unknown module %q", name)
	}
	return module, nil
}
