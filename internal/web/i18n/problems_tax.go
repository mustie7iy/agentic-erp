package i18n

// TaxProblems are the codes the tax screens (batch 117, lane tax) explain
// in their own words, looked up before Problems: the tax filing's own
// codes (ADR-0049 §10, §11), each said as the contract describes it and
// no further, and the version mismatch, whose Problems message speaks of
// an approval request.
var TaxProblems = map[string]Key{
	"tax.period_not_ended":       TaxProblemPeriodNotEnded,
	"tax.not_a_period":           TaxProblemNotAPeriod,
	"tax.return_undefined":       TaxProblemReturnUndefined,
	"tax.return_currency_mixed":  TaxProblemCurrencyMixed,
	"tax.registration_companies": TaxProblemCompanies,
	"tax.not_a_selection_box":    TaxProblemNotASelectionBox,
	"tax.fiscal_period_open":     TaxProblemFiscalPeriodOpen,
	"tax.earlier_period_unfiled": TaxProblemEarlierUnfiled,
	"tax.nothing_to_amend":       TaxProblemNothingToAmend,
	"tax.return_exists":          TaxProblemReturnExists,
	"tax.return_in_progress":     TaxProblemInProgress,
	"tax.invalid_kind":           TaxProblemInvalidKind,
	"tax.invalid_return_status":  TaxProblemInvalidStatus,
	"tax.invalid_filed_on":       TaxProblemInvalidFiledOn,
	"tax.confirmation_required":  TaxProblemConfirmation,
	"request.version_mismatch":   TaxProblemVersion,
	"tax.audit_file_not_fta":     TaxProblemAuditNotFTA,
	"tax.audit_file_not_ready":   TaxProblemAuditNotReady,
	"tax.audit_file_changed":     TaxProblemAuditChanged,
}
