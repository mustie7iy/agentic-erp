package i18n

// LeaseProblems are the codes the lease screens (batch 122, lane leases)
// explain in their own words, looked up before Problems: what
// createLeaseContract and updateLeaseContract answer about the lessor,
// the terms, the payment, the discount rate, the cost center and the
// reason, what activateLeaseContract and createLeaseRun answer about the
// contract's status, the lease accounts, the run's period and size, and
// what getLeaseLiabilitySplit answers. The ledger's codes an activation's
// or a run's entry meets, where the journal's words fit them, are the
// journal's (EntryProblems), never copied.
var LeaseProblems = map[string]Key{
	"leases.amount_too_large":            LeaseProblemAmountTooLarge,
	"leases.cost_center_invalid":         LeaseProblemCenterInvalid,
	"leases.foreign_currency":            LeaseProblemForeignCurrency,
	"leases.frequency_not_dividing_term": LeaseProblemFrequency,
	"leases.invalid_discount_rate":       LeaseProblemRate,
	"leases.lessor_not_usable":           LeaseProblemLessor,
	"leases.payment_not_positive":        LeaseProblemPayment,
	"leases.unknown_frequency":           LeaseProblemUnknownFrequency,
	"leases.unknown_timing":              LeaseProblemUnknownTiming,
	"leases.reason_required":             LeaseProblemReason,
	"leases.terms_fixed_once_active":     LeaseProblemTermsFixed,
	"leases.invalid_status":              LeaseProblemStatus,
	"leases.no_lease_accounts":           LeaseProblemAccounts,
	"leases.run_exists":                  LeaseProblemRunExists,
	"leases.run_period_not_later":        LeaseProblemRunNotLater,
	"leases.run_too_large":               LeaseProblemRunTooLarge,
	"leases.split_too_large":             LeaseProblemSplitTooLarge,
	"ledger.cost_center_invalid":         LeaseProblemLedgerCenter,
	"ledger.period_not_regular":          LeaseProblemNotRegular,
	"request.version_mismatch":           LeaseProblemVersion,
	"ledger.period_not_open":             ProblemEntryPeriod,
	"ledger.no_fiscal_period":            ProblemEntryFiscalPeriod,
	"ledger.account_not_postable":        ProblemAccountNotPostable,
	"ledger.amount_too_large":            ProblemAmountTooLarge,
	"ledger.legal_entity_not_active":     ProblemEntryCompany,
	"ledger.ledger_not_kept":             ProblemLedgerNotKept,
	"request.invalid_amount":             ProblemInvalidAmount,
	"config.no_number_range":             ProblemNoNumberRange,
	// A modification or reassessment (V093, V105; batch 142's screens).
	"leases.changes_before_effective_date":      LeaseProblemModChangesBefore,
	"leases.changes_not_from_interval_start":    LeaseProblemModNotInterval,
	"leases.effective_date_before_commencement": LeaseProblemModBeforeStart,
	"leases.modification_before_posted":         LeaseProblemModPosted,
	"leases.modification_changes_nothing":       LeaseProblemModNothing,
	"leases.rate_unchanged_on_reassessment":     LeaseProblemModRateKept,
	"leases.revised_rate_required":              LeaseProblemModRateNeeded,
	"leases.term_ends_before_changes":           LeaseProblemModTermEnds,
	"leases.unknown_modification_kind":          LeaseProblemModKind,
}
