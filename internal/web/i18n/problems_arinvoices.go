package i18n

// ArInvoiceProblems are the codes the customer invoices' screens (batch
// 119, lane arinvoices) explain in their own words, looked up before
// Problems: what createCustomerInvoice, postCustomerInvoice and
// reverseCustomerInvoice answer about the document, and what
// createOutgoingEInvoice, sendOutgoingEInvoice and
// getOutgoingEInvoiceContent answer about its e-invoice. Each says what
// the API refused and what to do, never a tax rule of its own.
var ArInvoiceProblems = map[string]Key{
	"receivables.account_not_postable":                  ArInvoiceProblemAccount,
	"receivables.amount_not_positive":                   ArInvoiceProblemAmount,
	"receivables.customer_not_usable":                   ArInvoiceProblemCustomer,
	"receivables.invalid_reference_invoice":             ArInvoiceProblemReference,
	"receivables.reference_not_allowed":                 ArInvoiceProblemReferenceNotAllowed,
	"receivables.unknown_payment_term":                  ArInvoiceProblemTerm,
	"receivables.unknown_tax_code":                      ArInvoiceProblemTaxCode,
	"receivables.tax_jurisdiction_required":             ArInvoiceProblemRegionRequired,
	"receivables.tax_jurisdiction_not_levied":           ArInvoiceProblemRegionNotLevied,
	"receivables.unknown_currency":                      ArInvoiceProblemCurrency,
	"receivables.currency_mismatch":                     ArInvoiceProblemCurrencyMismatch,
	"receivables.invalid_status":                        ArInvoiceProblemStatus,
	"receivables.tax_changed":                           ArInvoiceProblemTaxChanged,
	"receivables.credit_exceeds_invoice":                ArInvoiceProblemCreditExceeds,
	"receivables.reverse_charge_recipient_unregistered": ArInvoiceProblemRecipient,
	"receivables.invoice_not_reversible":                ArInvoiceProblemNotReversible,
	"receivables.entered_from_source":                   ArInvoiceProblemFromSource,
	"receivables.document_cleared":                      ArInvoiceProblemCleared,
	"receivables.reversal_before_posting":               ArInvoiceProblemReversalDate,
	"einvoicing.credit_note_reason":                     ArInvoiceProblemCreditReason,
	"einvoicing.document_not_posted":                    ArInvoiceProblemNotPosted,
	"einvoicing.not_a_uae_company":                      ArInvoiceProblemNotUAE,
	"einvoicing.unsupported_document":                   ArInvoiceProblemUnsupported,
	"einvoicing.already_transmitted":                    ArInvoiceProblemTransmitted,
	"einvoicing.transmission_in_progress":               ArInvoiceProblemInProgress,
	"einvoicing.document_invalid":                       ArInvoiceProblemInvalid,
	"einvoicing.document_changed":                       ArInvoiceProblemChanged,
	"einvoicing.not_a_participant":                      ArInvoiceProblemParticipant,
	"einvoicing.unknown_business_type":                  ArInvoiceProblemBusinessType,
	"integration.connector_disabled":                    ArInvoiceProblemConnectorDisabled,
	"integration.not_an_einvoice_provider":              ArInvoiceProblemNotProvider,
	"request.version_mismatch":                          ArInvoiceProblemVersion,
}
