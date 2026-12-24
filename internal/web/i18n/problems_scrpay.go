package i18n

// The codes lane scrpay's screens explain in their own words, each looked
// up before Problems.

// BankFileProblems are what reportBankFileStatus answers about the bank's
// report and getBankFileContent about the file.
var BankFileProblems = map[string]Key{
	"payments.invalid_outcome":   FileProblemOutcome,
	"payments.invalid_status":    FileProblemNotTransmitted,
	"payments.reason_required":   FileProblemReason,
	"payments.bank_file_changed": FileProblemChanged,
	"payments.bank_file_invalid": FileProblemInvalid,
}

// GapProblems are what acceptBankStatementGap answers about the statement.
var GapProblems = map[string]Key{
	"payments.statement_not_in_gap": GapProblemNotInGap,
}

// PayablesScrProblems are what the down payment requests' and expense
// reports' writes answer that InvoiceProblems does not say: a request a
// payment run is paying, an expense type or date the company refuses.
var PayablesScrProblems = map[string]Key{
	"payables.request_in_payment_run": DPReqProblemInRun,
	"payables.unknown_expense_type":   ExpProblemType,
	"payables.expense_date_in_future": ExpProblemFuture,
}

// EInvoiceProblems are what the e-invoices' operations answer about a
// document, its tax data document, a fetch's connector or the deadlines'
// company and period.
var EInvoiceProblems = map[string]Key{
	"einvoicing.einvoice_not_held":         EInvProblemNotHeld,
	"einvoicing.invoice_already_linked":    EInvProblemLinked,
	"einvoicing.link_mismatch":             EInvProblemMismatch,
	"einvoicing.document_changed":          EInvProblemChanged,
	"einvoicing.not_transmitted":           EInvProblemNotTransmitted,
	"einvoicing.tax_data_request_pending":  EInvProblemPending,
	"einvoicing.invalid_period":            EInvProblemPeriod,
	"einvoicing.not_a_uae_company":         EInvProblemNotUAE,
	"integration.connector_disabled":       EInvProblemDisabled,
	"integration.not_an_einvoice_provider": EInvProblemNotProvider,
}
