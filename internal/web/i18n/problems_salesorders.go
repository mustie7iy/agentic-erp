package i18n

// SalesOrderProblems are the codes the sales orders' screens (batch 119,
// lane salesorders) explain in their own words, looked up before
// Problems: the codes of an order's confirmation, cancellation, credit
// block release and rejection and of a delivery's confirmation, and the
// general version mismatch in the orders' words. Each is one the lane's
// operations declare (x-problem-codes).
var SalesOrderProblems = map[string]Key{
	"request.version_mismatch":       SalesOrderProblemVersion,
	"sales.invalid_status":           SalesOrderProblemStatus,
	"sales.order_delivered":          SalesOrderProblemDelivered,
	"sales.order_not_credit_blocked": SalesOrderProblemNotBlocked,
	"sales.plant_required":           SalesOrderProblemPlant,
	"sales.unknown_tax_code":         SalesOrderProblemTaxCode,
	"ledger.no_exchange_rate":        SalesOrderProblemRate,
	"sales.amount_too_large":         SalesOrderProblemTooLarge,
	"credit.amount_too_large":        SalesOrderProblemTooLarge,
	"config.not_bootstrapped":        SalesOrderProblemNotConfigured,
	"sales.delivery_by_goods_issue":  SalesOrderProblemGoodsIssue,
	"sales.delivery_date_in_future":  SalesOrderProblemFuture,
	"sales.exceeds_open_quantity":    SalesOrderProblemOpenQuantity,
	"sales.invalid_quantity":         SalesOrderProblemQuantity,
	"sales.item_repeated":            SalesOrderProblemRepeated,
	"sales.items_required":           SalesOrderDeliverNone,
	"sales.order_credit_blocked":     SalesOrderProblemCreditBlocked,
	"sales.order_not_confirmed":      SalesOrderProblemNotConfirmed,
	"sales.unit_mismatch":            SalesOrderProblemUnit,
	"sales.unknown_order_item":       SalesOrderProblemUnknownItem,
	"sales.order_item_removed":       SalesOrderProblemItemRemoved,
	// Lane scrsales: a delivery refused by the order's delivery block or
	// its partial delivery rule (V259, V260), and a rejection's withdrawal
	// refused (T78g).
	"sales.order_delivery_blocked":             SalesOrderProblemDeliveryBlocked,
	"sales.partial_delivery_not_allowed":       SalesOrderProblemPartial,
	"sales.order_item_not_rejected":            SalesOrderProblemNotRejected,
	"sales.order_item_rejection_withdrawn":     SalesOrderProblemWithdrawn,
	"sales.order_item_changed_since_rejection": SalesOrderProblemChangedSince,
}
