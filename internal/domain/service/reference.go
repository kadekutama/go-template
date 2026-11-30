package service

import (
	"strings"
)

// NormalizeReference returns the canonical matching key for a bank or ledger
// reference. It trims leading and trailing Unicode whitespace and collapses
// internal whitespace runs to one ASCII space. Case and every other character
// are preserved, so an already-canonical reference is returned unchanged and
// two identifiers that differ only by case are never merged.
//
// The function is pure and idempotent: it reads no clock, state, or I/O. E04-T01
// groups ledger facts and external statement lines by this key; E10-T04 applies
// it at the parser boundary so both sides of reconciliation use one rule.
func NormalizeReference(ref string) string {
	return strings.Join(strings.Fields(ref), " ")
}
