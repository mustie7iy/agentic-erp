package i18n

// OrderEntryProblems are the codes the sales order's form and the sales
// prices (batch 119, lane orderentry) explain in their own words, looked
// up before Problems: what createSalesOrder, changeSalesOrder,
// getSalesOrder and createSalesPrice answer about the order, its lines
// and the price.
var OrderEntryProblems = map[string]Key{
	"config.no_number_range":                OrderEntryProblemNumberRange,
	"sales.unknown_delivery_block":          OrderEntryBlockUnknown,
	"request.version_mismatch":              OrderEntryProblemVersion,
	"sales.account_not_postable":            OrderEntryProblemAccount,
	"sales.amount_not_positive":             OrderEntryProblemPositive,
	"sales.customer_not_usable":             OrderEntryProblemCustomer,
	"sales.invalid_requested_delivery_date": OrderEntryProblemRequested,
	"sales.invalid_status":                  OrderEntryProblemStatus,
	"sales.invalid_validity":                OrderEntryProblemValidity,
	"sales.item_key_not_material":           OrderEntryProblemKey,
	"sales.material_blocked_at_plant":       OrderEntryProblemMaterialBlocked,
	"sales.material_not_usable":             OrderEntryProblemMaterial,
	"sales.no_price":                        OrderEntryProblemNoPrice,
	"sales.nothing_changed":                 OrderEntryProblemNothing,
	"sales.order_item_billed":               OrderEntryProblemBilled,
	"sales.plant_invalid":                   OrderEntryProblemPlant,
	"sales.plant_required":                  OrderEntryProblemPlantRequired,
	"sales.quantity_below_delivered":        OrderEntryProblemBelowDelivered,
	"sales.tax_jurisdiction_required":       OrderEntryProblemJurisdiction,
	"sales.unknown_currency":                OrderEntryProblemCurrency,
	"sales.unknown_payment_term":            OrderEntryProblemTerm,
	"sales.unknown_tax_code":                OrderEntryProblemTaxCode,
	"sales.unknown_unit":                    OrderEntryProblemUnit,
}
