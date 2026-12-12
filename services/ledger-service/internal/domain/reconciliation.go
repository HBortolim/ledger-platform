package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// MaxReportedFindings caps the findings listed per check; the Total counts are never capped.
const MaxReportedFindings = 50

// Check 1
type UnbalancedTransaction struct {
	TransactionID uuid.UUID
	Net           decimal.Decimal // signed: credits minus debits
	EntryCount    int             // 0 means a transaction header with no entries at all
}

type InvariantFindings struct {
	Total  int
	Sample []UnbalancedTransaction
}

func (f InvariantFindings) Clean() bool     { return f.Total == 0 }
func (f InvariantFindings) Truncated() bool { return f.Total > len(f.Sample) }

// Check 2

// DriftKind says which way a wallet's projection disagrees with the ledger.
type DriftKind string

const (
	DriftMismatch          DriftKind = "MISMATCH"           // both exist, balances differ
	DriftProjectionMissing DriftKind = "PROJECTION_MISSING" // ledger entries, no projection row
	DriftProjectionOrphan  DriftKind = "PROJECTION_ORPHAN"  // projection row, no ledger entries
)

type ProjectionDrift struct {
	WalletID  uuid.UUID
	Kind      DriftKind
	Projected decimal.Decimal // zero when Kind == DriftProjectionMissing
	Actual    decimal.Decimal // zero when Kind == DriftProjectionOrphan
}

type DriftFindings struct {
	Total  int
	Sample []ProjectionDrift
}

func (f DriftFindings) Clean() bool     { return f.Total == 0 }
func (f DriftFindings) Truncated() bool { return f.Total > len(f.Sample) }

// Check 3

// MoneySupply keeps two totals that must each be zero: they diagnose different bugs.
type MoneySupply struct {
	LedgerTotal decimal.Decimal // signed sum of every ledger entry
	CachedTotal decimal.Decimal // sum of every account_balances_locked.balance
}

func (m MoneySupply) LedgerClean() bool { return m.LedgerTotal.IsZero() }
func (m MoneySupply) CachedClean() bool { return m.CachedTotal.IsZero() }
func (m MoneySupply) Clean() bool       { return m.LedgerClean() && m.CachedClean() }

func (m MoneySupply) UncleanCount() int {
	count := 0
	if !m.LedgerClean() {
		count++
	}
	if !m.CachedClean() {
		count++
	}
	return count
}

// Check 4

// BelowMinimum is an account whose cached balance is under its floor: a wallet under zero, a card
// past its credit limit. The posting path refuses these, so a finding means something bypassed it.
type BelowMinimum struct {
	AccountID uuid.UUID
	Balance   decimal.Decimal
	Minimum   decimal.Decimal
}

type BelowMinimumFindings struct {
	Total  int
	Sample []BelowMinimum
}

func (f BelowMinimumFindings) Clean() bool     { return f.Total == 0 }
func (f BelowMinimumFindings) Truncated() bool { return f.Total > len(f.Sample) }

// Check 5

// CaptureMismatchKind says how a hold and its capture transaction disagree.
type CaptureMismatchKind string

const (
	CaptureAmountMismatch CaptureMismatchKind = "AMOUNT_MISMATCH"      // hold.captured_amount differs from the card debit
	CaptureWithoutHold    CaptureMismatchKind = "CAPTURE_WITHOUT_HOLD" // CARD_CAPTURE no hold points at
	HoldWithoutCapture    CaptureMismatchKind = "HOLD_WITHOUT_CAPTURE" // CAPTURED hold with no capture transaction
)

type CaptureMismatch struct {
	Kind          CaptureMismatchKind
	HoldID        *uuid.UUID      // nil for CaptureWithoutHold
	TransactionID uuid.UUID       // zero for HoldWithoutCapture
	HoldCaptured  decimal.Decimal // zero for CaptureWithoutHold
	LedgerAmount  decimal.Decimal // zero for HoldWithoutCapture
}

type CaptureFindings struct {
	Total  int
	Sample []CaptureMismatch
}

func (f CaptureFindings) Clean() bool     { return f.Total == 0 }
func (f CaptureFindings) Truncated() bool { return f.Total > len(f.Sample) }

// Full Check Report
type ReconciliationReport struct {
	RanAt           time.Time
	Duration        time.Duration
	Invariant       InvariantFindings
	Projection      DriftFindings
	MoneySupply     MoneySupply
	BelowMinimum    BelowMinimumFindings
	CaptureMismatch CaptureFindings
}

func (r ReconciliationReport) Clean() bool {
	return r.Invariant.Clean() && r.Projection.Clean() && r.MoneySupply.Clean() &&
		r.BelowMinimum.Clean() && r.CaptureMismatch.Clean()
}
