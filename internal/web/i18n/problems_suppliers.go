package i18n

// SupplierProblems are the codes the suppliers' screens (batch 117, lane
// suppliers) explain in their own words, looked up before Problems: the
// partner codes their operations answer (listBusinessPartners,
// getBusinessPartner, createBusinessPartner, blockBusinessPartner,
// unblockBusinessPartner), and the general ones whose Problems message
// speaks of an approval request.
var SupplierProblems = map[string]Key{
	"request.version_mismatch":               SupplierProblemVersion,
	"partner.change_pending":                 SupplierProblemChangePending,
	"partner.invalid_status":                 SupplierProblemInvalidStatus,
	"partner.duplicate_tax_number":           SupplierProblemDuplicateTax,
	"partner.invalid_iban":                   SupplierProblemInvalidIBAN,
	"partner.invalid_account_number":         SupplierProblemInvalidAccount,
	"partner.bank_country_mismatch":          SupplierProblemBankCountry,
	"partner.unknown_payment_term":           SupplierProblemUnknownTerm,
	"partner.invalid_reconciliation_account": SupplierProblemReconciliation,
	"partner.unknown_country":                SupplierProblemUnknownCountry,
	"partner.personal_data_blocked":          SupplierProblemPersonalData,
	"partner.backdated_address":              SupplierProblemBackdatedAddress,
	"partner.backdated_bank_account":         SupplierProblemBackdatedBank,
	"partner.tax_number_mismatch":            SupplierProblemTaxMismatch,
	"partner.unknown_tax_scheme":             SupplierProblemTaxScheme,
	"workflow.no_policy":                     SupplierProblemNoPolicy,
}
