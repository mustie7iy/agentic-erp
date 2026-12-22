package datasets

// MovementKind is the movement_kind of a material document's lines in the
// stock's movement datasets (stock_movement_values and
// stock_movement_quantities v1; ADR-0044 As built V552): what the goods
// movement is, by its movement type, so receipts, issues and consumption
// are told apart by one rule on both of the semantic layer's paths. A
// reversal type is of its original's kind, so it nets in the period it
// posts in. A stock transport order's goods receipt (101 with a line in
// transit, S2h) is a transfer, as its goods issue (351) is: neither is a
// receipt from outside the tenant's plants. A type the rule does not know
// is "other", in no receipt and no issue. A revaluation, which moves
// value and no quantity, is of its own kind, price_change or
// invoice_difference, as GET /v1/material-revaluations names it.
func MovementKind(movementType string, inTransit bool) string {
	if movementType == "101" && inTransit {
		return "transfer"
	}
	if kind, ok := movementKinds[movementType]; ok {
		return kind
	}
	return "other"
}

// movementKinds are the movement types' kinds (SAP's movement types, from
// memory: ADR-0082 §7 and its As built name each).
var movementKinds = map[string]string{
	"101": "purchase_receipt", "102": "purchase_receipt", "122": "purchase_receipt", "123": "purchase_receipt",
	"501": "other_receipt", "502": "other_receipt",
	"561": "initial_entry", "562": "initial_entry",
	"653": "customer_return", "654": "customer_return",
	"601": "sales_issue", "602": "sales_issue", "643": "sales_issue",
	"201": "consumption", "202": "consumption",
	"551": "scrapping", "552": "scrapping", "553": "scrapping", "554": "scrapping", "555": "scrapping", "556": "scrapping",
	"701": "count_difference", "702": "count_difference",
	"301": "transfer", "302": "transfer", "311": "transfer", "312": "transfer", "321": "transfer", "322": "transfer", "343": "transfer",
	"344": "transfer", "349": "transfer", "350": "transfer", "351": "transfer",
}

// InTransit is the stock_type of a line in transit in
// stock_movement_quantities (ADR-0044 As built V550).
const InTransit = "in_transit"

// StockPlace is where a material document's line holds its quantity in
// stock_movement_quantities (ADR-0044 As built V550), by one rule on both
// of the semantic layer's paths: its storage location's code and its
// stock type (unrestricted, quality_inspection or blocked, S1c3). A line
// in transit (a stock transport order's, S2h) is stock in transit to its
// plant, which no storage location holds yet (listStock leaves it out, as
// SAP keeps it at the plant, from memory): it has no storage location and
// its stock type is in_transit, so the stock at the locations and the
// stock in transit add up to the plant's valuated stock without either
// counting the other.
func StockPlace(storageLocation, stockType string, inTransit bool) (location, typ string) {
	if inTransit {
		return "", InTransit
	}
	return storageLocation, stockType
}
