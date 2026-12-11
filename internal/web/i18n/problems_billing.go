package i18n

// BillingProblems are the codes the billing screens (batch 119, lane
// billing) explain in their own words, looked up before Problems: what
// createBillingDocument, postBillingDocument and cancelBillingDocument
// refuse a sales order's billing or a billing document for.
var BillingProblems = map[string]Key{
	"sales.nothing_to_bill":             BillingProblemNothing,
	"sales.order_item_not_billable":     BillingProblemItem,
	"sales.invalid_status":              BillingProblemStatus,
	"sales.billing_document_referenced": BillingProblemReferenced,
	"sales.invalid_cancellation_date":   BillingProblemCancelDate,
	"request.version_mismatch":          BillingProblemVersion,
	"receivables.customer_not_usable":   BillingProblemCustomer,
	"ledger.no_fiscal_period":           BillingProblemNoPeriod,
	"config.no_number_range":            BillingProblemNumberRange,
}
