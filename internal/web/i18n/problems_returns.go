package i18n

// ReturnsProblems are the codes the returns orders' screens (lane
// scrsales) explain in their own words, looked up before Problems: what
// createReturnsOrder, confirmReturnsOrder, confirmReturnReceipt and
// reverseReturnReceipt refuse.
var ReturnsProblems = map[string]Key{
	"sales.billing_document_not_posted": ReturnsProblemNotPosted,
	"sales.exceeds_returnable_quantity": ReturnsProblemExceeds,
	"sales.exceeds_open_quantity":       ReturnsProblemOpen,
	"sales.returns_order_not_confirmed": ReturnsProblemNotConfirmed,
	"sales.storage_location_required":   ReturnsProblemLocationRequired,
	"sales.return_not_stocked":          ReturnsProblemNotStocked,
	"sales.invalid_returned_delivery":   ReturnsProblemDelivery,
	"sales.returned_delivery_reversed":  ReturnsProblemDeliveryReversed,
	"sales.exceeds_delivered_quantity":  ReturnsProblemDelivered,
	"sales.receipt_date_in_future":      ReturnsProblemFuture,
	"sales.receipt_reversed":            ReturnsProblemReversed,
	"sales.receipt_credited":            ReturnsProblemCredited,
	"sales.invalid_status":              ReturnsProblemStatus,
	"sales.unknown_return_reason":       ReturnsProblemReason,
	"request.version_mismatch":          ReturnsProblemVersion,
	"ledger.no_fiscal_period":           BillingProblemNoPeriod,
	"config.no_number_range":            BillingProblemNumberRange,
}

// CreditsProblems are the codes the credit memo requests' screens (lane
// scrsales) explain in their own words: what createCreditMemoRequest,
// its approval, rejection, posting and refund refuse.
var CreditsProblems = map[string]Key{
	"sales.billing_document_not_posted":     ReturnsProblemNotPosted,
	"sales.credit_memo_request_basis":       CreditsProblemBasis,
	"sales.exceeds_billed_amount":           CreditsProblemExceeds,
	"sales.nothing_to_credit":               CreditsProblemNothing,
	"sales.returns_order_of_other_document": CreditsProblemOtherDocument,
	"sales.invalid_status":                  CreditsProblemStatus,
	"request.version_mismatch":              CreditsProblemVersion,
	"receivables.nothing_to_refund":         CreditsProblemNothingToRefund,
	"receivables.unknown_payment_method":    CreditsProblemPaymentMethod,
	"receivables.customer_not_usable":       BillingProblemCustomer,
	"ledger.no_fiscal_period":               BillingProblemNoPeriod,
	"config.no_number_range":                BillingProblemNumberRange,
}

// SalesDataProblems are the codes a customer's sales data form (lane
// scrsales) explains in its own words: what createCustomerSalesData and
// updateCustomerSalesData refuse.
var SalesDataProblems = map[string]Key{
	"sales.unknown_price_group":        SalesDataProblemGroup,
	"sales.customer_sales_data_exists": SalesDataProblemExists,
	"sales.customer_not_usable":        SalesDataProblemCustomer,
	"sales.unknown_partial_delivery":   SalesDataProblemPartial,
	"sales.nothing_to_change":          SalesDataNothing,
	"request.version_mismatch":         SalesDataProblemVersion,
}

// PrivacyProblems are the codes the personal data page (lane scrsales)
// explains in its own words: what blockPersonalData and
// unblockPersonalData refuse.
var PrivacyProblems = map[string]Key{
	"partner.open_items":                PrivacyProblemOpenItems,
	"partner.personal_data_not_blocked": PrivacyProblemNotBlocked,
	"partner.personal_data_deleted":     PrivacyProblemDeleted,
	"request.version_mismatch":          PrivacyProblemVersion,
}
