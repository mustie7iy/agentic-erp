package i18n

// GRProblems are the codes the goods receipts' screens (batch 118, lane
// receipts) explain in their own words, looked up before Problems: what
// postGoodsReceipt answers about a receipt's or a return's items, and
// what reverseGoodsReceipt answers about the movement.
var GRProblems = map[string]Key{
	"procurement.over_delivery":                 GRProblemOverDelivery,
	"procurement.order_not_released":            GRProblemNotReleased,
	"procurement.return_exceeds_receipts":       GRProblemReturnExceeds,
	"procurement.return_below_invoiced":         GRProblemReturnBelowInvoiced,
	"procurement.reversal_exceeds_receipts":     GRProblemReversalExceeds,
	"procurement.reversal_below_invoiced":       GRProblemReversalBelowInvoiced,
	"procurement.invalid_quantity":              GRProblemQuantity,
	"procurement.unit_mismatch":                 GRProblemUnit,
	"procurement.stock_item_return":             GRProblemStockItemReturn,
	"procurement.not_stock_item":                GRProblemNotStockItem,
	"procurement.stock_type_not_allowed":        GRProblemStockTypeNotAllowed,
	"procurement.return_batch_dates":            GRProblemReturnBatchDates,
	"inventory.batch_required":                  GRProblemBatchRequired,
	"inventory.batch_not_allowed":               GRProblemBatchNotAllowed,
	"inventory.batch_invalid":                   GRProblemBatchInvalid,
	"inventory.batch_manufacture_date_required": GRProblemBatchMade,
	"inventory.batch_dates":                     GRProblemBatchDates,
	"inventory.batch_dates_differ":              GRProblemBatchDatesDiffer,
	"inventory.serial_required":                 GRProblemSerialRequired,
	"inventory.serial_quantity":                 GRProblemSerialQuantity,
	"inventory.serial_repeated":                 GRProblemSerialRepeated,
	"inventory.serial_in_stock":                 GRProblemSerialInStock,
	"inventory.serial_not_in_stock":             GRProblemSerialNotInStock,
	"inventory.serial_not_allowed":              GRProblemSerialNotAllowed,
	"inventory.insufficient_stock":              GRProblemInsufficientStock,
	"inventory.material_blocked_at_plant":       GRProblemMaterialBlocked,
	"inventory.no_valuation":                    GRProblemNoValuation,
	"ledger.period_not_open":                    GRProblemPeriod,
	"request.version_mismatch":                  GRProblemVersion,
}
