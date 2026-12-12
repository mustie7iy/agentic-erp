package i18n

// CustomerProblems are the codes the customers' screens (batch 119, lane
// customers) explain in their own words, looked up before Problems: the
// partner codes of the new customer's form (createBusinessPartner) and
// the credit codes of the exposure and the credit limit's form
// (getCreditExposure, createCreditLimit, updateCreditLimit), and the
// general ones whose Problems message speaks of another screen.
var CustomerProblems = map[string]Key{
	"request.version_mismatch":               CustomerProblemVersion,
	"partner.duplicate_tax_number":           CustomerProblemDuplicateTax,
	"partner.unknown_payment_term":           CustomerProblemUnknownTerm,
	"partner.invalid_reconciliation_account": CustomerProblemReconciliation,
	"partner.unknown_country":                CustomerProblemUnknownCountry,
	"workflow.no_policy":                     CustomerProblemNoPolicy,
	"workflow.request_pending":               CustomerProblemRequestPending,
	"workflow.unknown_role":                  CustomerProblemUnknownRole,
	"credit.change_pending":                  CustomerProblemChangePending,
	"credit.currency_mismatch":               CustomerProblemCurrency,
	"credit.customer_not_set_up":             CustomerProblemNotSetUp,
	"credit.invalid_amount":                  CustomerProblemAmount,
	"credit.invalid_validity":                CustomerProblemValidity,
	"credit.limit_exists":                    CustomerProblemLimitExists,
	"credit.nothing_to_change":               CustomerProblemNothing,
	"credit.amount_too_large":                CustomerProblemTooLarge,
	"sales.amount_too_large":                 CustomerProblemTooLarge,
	"sales.unknown_tax_code":                 CustomerProblemTaxCode,
	"ledger.no_exchange_rate":                CustomerProblemRate,
	"request.invalid_amount":                 CustomerProblemInvalidAmount,
}
