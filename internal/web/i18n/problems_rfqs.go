package i18n

// RfqProblems are the codes the requests for quotation's screens (batch
// 118, lane rfqs) explain in their own words, looked up before Problems:
// what createRfq, publishRfq, closeRfq and cancelRfq answer about the
// request, createSupplierQuotation about a quotation and awardRfq about
// the award.
var RfqProblems = map[string]Key{
	"procurement.invalid_status":             RfqProblemStatus,
	"request.version_mismatch":               RfqProblemVersion,
	"procurement.rfq_due_date_past":          RfqProblemDuePast,
	"procurement.supplier_not_usable":        RfqProblemSupplier,
	"procurement.rfq_supplier_repeated":      RfqProblemSupplierRepeated,
	"procurement.duplicate_material_key":     RfqProblemDuplicateKey,
	"procurement.account_not_postable":       RfqProblemAccount,
	"procurement.invalid_quantity":           RfqProblemQuantity,
	"procurement.unknown_unit":               RfqProblemUnit,
	"procurement.unknown_currency":           RfqProblemCurrency,
	"procurement.requisition_mismatch":       RfqProblemRequisitionMismatch,
	"procurement.requisition_on_contract":    RfqProblemRequisitionContract,
	"procurement.rfq_from_requisition":       RfqProblemFromRequisition,
	"procurement.quotation_exists":           RfqProblemQuotationExists,
	"procurement.invalid_amount":             RfqProblemAmount,
	"procurement.quotation_expired":          RfqProblemExpired,
	"procurement.quotation_no_exchange_rate": RfqProblemNoRate,
	"procurement.award_reason_required":      RfqProblemReasonRequired,
	"procurement.invalid_validity":           RfqProblemValidity,
	"request.validation_failed":              RfqProblemValidation,
	"procurement.award_not_withdrawable":     RfqProblemNotWithdrawable,
	"procurement.order_received":             RfqProblemOrderReceived,
	"procurement.order_invoiced":             RfqProblemOrderInvoiced,
	"procurement.order_in_transit":           RfqProblemOrderInTransit,
}
