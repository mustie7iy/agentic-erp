package ui

// The kinds of pick list the receivables' and the collections' forms
// take besides lookups.go's (ADR-0087; the roll-out to Finance, lane
// lf3): each one of the API's kinds, a row of the workspace's sources.
// The last is the reasons a tax credit note may give.
const (
	LookupOutputTaxCode    = "output-tax-code"    // a company's tax codes of sales
	LookupTaxJurisdiction  = "tax-jurisdiction"   // the provinces or emirates a company's tax codes name
	LookupPaymentTerm      = "payment-term"       // the tenant's payment terms
	LookupPaymentMethod    = "payment-method"     // a company's payment methods
	LookupContactOutcome   = "contact-outcome"    // the outcomes of a contact with a customer
	LookupCreditNoteReason = "credit-note-reason" // #nosec G101 -- a list's name, not a credential: "Credit" matches the check's name pattern
)
