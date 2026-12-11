package i18n

// QuotationProblems are the codes the quotation screens (batch 119, lane
// quotations) explain in their own words, looked up before Problems: what
// createQuotation, changeQuotation, acceptQuotation and declineQuotation
// answer about the quotation, its customer and its items. Each is one the
// lane's operations declare (x-problem-codes).
var QuotationProblems = map[string]Key{
	"sales.invalid_status":               QuotationProblemStatus,
	"sales.quotation_expired":            QuotationProblemExpired,
	"request.version_mismatch":           QuotationProblemVersion,
	"sales.customer_not_usable":          QuotationProblemCustomer,
	"sales.invalid_validity":             QuotationProblemValidity,
	"sales.no_price":                     QuotationProblemNoPrice,
	"sales.unknown_tax_code":             QuotationProblemTaxCode,
	"sales.unknown_unit":                 QuotationProblemUnit,
	"sales.unknown_currency":             QuotationProblemCurrency,
	"sales.account_not_postable":         QuotationProblemAccount,
	"sales.amount_not_positive":          QuotationProblemAmount,
	"sales.nothing_changed":              QuotationProblemNothing,
	"sales.tax_jurisdiction_required":    QuotationProblemJurisdiction,
	"sales.tax_jurisdiction_not_levied":  QuotationProblemJurisdiction,
	"sales.reverse_charge_not_supported": QuotationProblemReverseCharge,
}
