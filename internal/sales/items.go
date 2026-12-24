package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Amount is an API amount: a decimal string and its currency.
type Amount struct{ Value, Currency string }

// ItemInput is an item of a quotation or a sales order as a client sends
// it: one shape for both documents (ADR-0067 §3).
type ItemInput struct {
	ItemKey *string
	// MaterialID is the material sold (S1f1, material): the item key is
	// then its number and the description, when the item gives none, its
	// own.
	MaterialID  *uuid.UUID
	Description string
	// Quantity is a plain decimal string in the unit of measure Unit.
	Quantity, Unit string
	// UnitPrice is the price entered with the item; nil: the item takes
	// the price recorded for its item key (ADR-0067 §10).
	UnitPrice *Amount
	// PriceUnit is the quantity an entered unit price refers to; 0: the
	// request gave none, and an entered price is per 1. A recorded price
	// comes with its own, so one sent without a unit price is refused
	// (unitPrice).
	PriceUnit int32
	AccountID uuid.UUID
	TaxCode   *string
	// TaxJurisdiction is the subdivision the item's tax is levied in (the
	// emirate of a UAE sale, AE-DU), named exactly where its tax code
	// levies its lines' subdivision (itemCheck.tax).
	TaxJurisdiction *string
	// BillingBasis is what the item is billed by (V287): ByDelivery, what
	// is delivered of it, or ByOrder, what is ordered, with no delivery;
	// "": ByDelivery.
	BillingBasis string
	// Kept is an order item an order change keeps (changedInput): its
	// material stays, whatever its status since.
	Kept bool
	// Requested is the day a sales order's item asks to be delivered on
	// (V253), nil for its order's; a quotation's item asks for none
	// (noItemDates).
	Requested *time.Time
}

// The billing bases of an item (V287; ADR-0067, As built V287): billed as
// delivered, the default, or as ordered, without a delivery, which only
// an item that no goods issue delivers takes (a service or a charge).
const (
	ByDelivery = "delivery"
	ByOrder    = "order"
)

// Item is an item of a sales document as it is stored: what is sold, its
// quantity (a decimal string with up to six decimals) and unit, its unit
// price per price unit and its net value in minor units of the document's
// currency, where the price came from (Manual or PriceList), and the
// revenue account, output tax code and tax jurisdiction its billing posts
// with.
type Item struct {
	ItemNo      int32       `json:"item_no"`
	ItemKey     *string     `json:"item_key"`
	MaterialID  *uuid.UUID  `json:"material_id"`
	Description string      `json:"description"`
	Quantity    string      `json:"quantity"`
	Unit        string      `json:"unit"`
	UnitPrice   money.Minor `json:"unit_price"`
	PriceUnit   int32       `json:"price_unit"`
	PriceSource string      `json:"price_source"`
	// Conditions are what the pricing procedure applied, in its order;
	// none for an item priced without one (ADR-0067 §11).
	Conditions []Condition `json:"conditions"`
	// Conversion is how its price was converted from a record in the
	// company's currency (V274), nil for one priced in the document's or
	// with an entered price.
	Conversion *PriceConversion `json:"price_conversion"`
	Net        money.Minor      `json:"net_amount"`
	AccountID  uuid.UUID        `json:"account_id"`
	TaxCode    *string          `json:"tax_code"`
	// TaxJurisdiction is the subdivision its tax is levied in, nil but
	// with a code that levies its lines' subdivision (ADR-0067 As built,
	// the emirate on a sales item).
	TaxJurisdiction *string `json:"tax_jurisdiction"`
	// BillingBasis is ByDelivery or ByOrder (V287): what a billing
	// document bills of the item, what is delivered of it or what is
	// ordered.
	BillingBasis string `json:"billing_basis"`
	// jurisdictionDefault is the jurisdiction the item defaulted to when it
	// was entered (defaultJurisdiction), nil for none: not stored, the
	// document's audit record keeps it (jurisdictionDefaults).
	jurisdictionDefault *string
}

// document is what a sales document's items are checked and priced
// against: its company, its customer, whose prices its items take, and
// the customer's price group in the company, nil for none (ADR-0067 §13),
// its currency with its minor-unit digits, its date, the company's today
// in the time zone it is told in, and the tenant's pricing procedure, its
// condition types in the order they apply, none for a tenant without one.
type document struct {
	le         tenancy.Entity
	customer   uuid.UUID
	priceGroup *string
	// priceGroupName is the group's name in the active configuration.
	priceGroupName *string
	procedure      []config.ConditionType
	currency       string
	exp            int
	date           time.Time
	zone           *time.Location
	// establishment is the company's region, the subdivision of its postal
	// address in the configuration (AE-DU), nil for none; plant is the plant
	// an order delivers from, nil for none and for a quotation: what an
	// item's jurisdiction defaults from (defaultJurisdiction).
	establishment *string
	plant         *tenancy.Unit
	// today is the company's day the document is checked on, which a new
	// item's plant status is judged by, and statuses the configuration's
	// plant statuses (As built S1a5).
	today    time.Time
	statuses config.Materials
	// headers are the header conditions of the document a change prices
	// items of again (V266, reheaded), none for a new document's items,
	// to which they are applied once all are priced (applyHeaders).
	headers []HeaderCondition
	// rates convert a price recorded in the company's currency into the
	// document's (V274, converted).
	rates Rates
}

// errTooLarge refuses a document whose amounts are out of range.
func errTooLarge() *problem.Problem {
	return problem.Invalid("sales.amount_too_large", "items", "The items' net values, or their sum, are too large.")
}

// items checks and prices a document's items (ADR-0067 §3): at least one,
// each a positive quantity in a known unit of measure, priced (price), on
// an account postable in the company, with an output tax code in force on
// the document's date when it names one. It returns them numbered from 1
// in the request's order with their sum, exact in minor units. Every
// refusal names the request's own field.
func (e *Endpoints) items(ctx context.Context, tx pgx.Tx, doc document, in []ItemInput) ([]Item, money.Minor, error) {
	if len(in) == 0 {
		return nil, 0, problem.Invalid("sales.items_required", "items", "A sales document has at least one item.")
	}
	named := make([]string, len(in))
	for i, it := range in {
		named[i] = it.Unit
	}
	units, err := knownUnits(ctx, tx, named)
	if err != nil {
		return nil, 0, err
	}
	ms, err := e.itemMaterials(ctx, in)
	if err != nil {
		return nil, 0, err
	}
	check := itemCheck{e: e, tx: tx, doc: doc, units: units, materials: ms, accounts: map[uuid.UUID]bool{}, codes: map[string]ledger.TaxCode{}}
	items, nets := make([]Item, len(in)), make([]money.Minor, len(in))
	for i, it := range in {
		if items[i], err = check.item(ctx, i, it); err != nil {
			return nil, 0, err
		}
		nets[i] = items[i].Net
	}
	net, err := money.Sum(nets...)
	if err != nil { // money.Sum's only error is the range
		return nil, 0, errTooLarge()
	}
	return items, net, nil
}

// knownUnits are the units of measure among those named that the
// reference data knows or the tenant has (As built V336).
func knownUnits(ctx context.Context, tx pgx.Tx, named []string) (map[string]bool, error) {
	units, err := uom.Lookup(ctx, tx, named)
	if err != nil {
		return nil, fmt.Errorf("sales: %w", err)
	}
	known := make(map[string]bool, len(units))
	for c := range units {
		known[c] = true
	}
	return known, nil
}

// itemCheck checks the items of one document, asking the ledger about
// each account and tax code once, with the materials they name.
type itemCheck struct {
	e         *Endpoints
	tx        pgx.Tx
	doc       document
	units     map[string]bool
	materials map[uuid.UUID]materials.Material
	accounts  map[uuid.UUID]bool        // postable in the company
	codes     map[string]ledger.TaxCode // output tax codes in force on the document's date
}

// item checks and prices item i.
func (c itemCheck) item(ctx context.Context, i int, it ItemInput) (Item, error) {
	field := fmt.Sprintf("items[%d]", i)
	it, err := c.material(field, it)
	if err != nil {
		return Item{}, err
	}
	if err := namesWhatIsSold(field, it); err != nil {
		return Item{}, err
	}
	if money.PositiveQuantity(it.Quantity) != nil {
		return Item{}, problem.Invalid("sales.invalid_quantity", field+".quantity.value", fmt.Sprintf(
			"A quantity is a plain decimal more than zero of at most %d integer digits and %d decimals.", money.QuantityIntDigits, money.QuantityDecimals))
	}
	if !c.units[it.Unit] {
		return Item{}, problem.Invalid("sales.unknown_unit", field+".quantity.unit", "Unit of measure "+it.Unit+" is not known.")
	}
	p, err := price(ctx, c.tx, c.doc, i, it)
	if err != nil {
		return Item{}, err
	}
	if err := c.account(ctx, i, it.AccountID); err != nil {
		return Item{}, err
	}
	jurisdiction, byDefault, err := c.tax(ctx, i, it)
	if err != nil {
		return Item{}, err
	}
	basis, err := c.billingBasis(field, it)
	if err != nil {
		return Item{}, err
	}
	return Item{ItemNo: int32(i + 1), ItemKey: it.ItemKey, MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
		UnitPrice: p.UnitPrice, PriceUnit: p.PriceUnit, PriceSource: p.Source, Conditions: p.Conditions, Conversion: p.conversion, Net: p.Net, AccountID: it.AccountID, TaxCode: it.TaxCode,
		TaxJurisdiction: jurisdiction, BillingBasis: basis, jurisdictionDefault: byDefault}, nil
}

// billingBasis is the item's billing basis (V287), ByDelivery when it
// names none. A value the context does not know is refused (422
// request.validation_failed), and so is ByOrder for a new item of a
// material kept in stock (422 sales.billed_by_delivery), whose delivery is
// an outbound delivery's goods issue (ADR-0083 §5): what is billed of it
// is what that delivers. Each refusal names <field>.billing_basis. An
// item a change keeps keeps its own.
func (c itemCheck) billingBasis(field string, it ItemInput) (string, error) {
	field += ".billing_basis"
	switch it.BillingBasis {
	case "", ByDelivery:
		return ByDelivery, nil
	case ByOrder:
	default:
		return "", problem.Unprocessable("request.validation_failed", "The request is not valid: "+field+" is delivery or order.",
			problem.FieldError{Field: field, Code: "invalid", Message: "one of delivery, order"})
	}
	if it.Kept || it.MaterialID == nil {
		return ByOrder, nil
	}
	if m := c.materials[*it.MaterialID]; m.Stocked() { // material refused one it does not know
		return "", problem.Invalid("sales.billed_by_delivery", field, "Material "+m.Number+
			" is kept in stock: an item of it is billed as its outbound deliveries deliver it, not as ordered.")
	}
	return ByOrder, nil
}

// namesWhatIsSold refuses an item whose description, or whose item key
// when it gives one, is white space alone (422 request.validation_failed
// naming the field), as a purchasing item's description is refused: the
// description is all that says what is sold, and prices are found by the
// key (T80a), so a blank one would be a key of its own.
func namesWhatIsSold(field string, it ItemInput) error {
	if err := problem.RequireText(field+".description", it.Description); err != nil {
		return fmt.Errorf("sales: description of an item: %w", err)
	}
	if it.ItemKey == nil {
		return nil
	}
	if err := problem.RequireText(field+".item_key", *it.ItemKey); err != nil {
		return fmt.Errorf("sales: item key of an item: %w", err)
	}
	return nil
}

// account requires item i's revenue account to be postable in the
// company (422 sales.account_not_postable naming the item's field).
func (c itemCheck) account(ctx context.Context, i int, id uuid.UUID) error {
	ok, asked := c.accounts[id]
	if !asked {
		var err error
		if ok, err = c.e.Accounts.IsPostable(ctx, c.doc.le.ID, id); err != nil {
			return fmt.Errorf("sales: account of item %d: %w", i+1, err)
		}
		c.accounts[id] = ok
	}
	if !ok {
		return problem.Invalid("sales.account_not_postable", fmt.Sprintf("items[%d].account_id", i), "The account cannot be posted in this legal entity.")
	}
	return nil
}

// tax holds item i's tax code, when it names one, to the company's
// output codes (outputCode) and its tax jurisdiction to that code, the
// zero code for an item without one (ledger.TaxCode.RefuseItemJurisdiction;
// ADR-0049 §7, ADR-0067 As built, the emirate on a sales item): a code
// whose component levies the subdivision its lines name (one code for
// every emirate) needs the item's (422 sales.tax_jurisdiction_required),
// a subdivision of the component's country and, where the component lists
// those it accepts, one of them; an item of any other code, or of none,
// names none (422 sales.tax_jurisdiction_not_levied). Each names
// items[i].tax_jurisdiction. A UAE item that names none takes its default,
// the seller's emirate (defaultJurisdiction; product owner 2026-11-21);
// one entered is kept. It returns the item's jurisdiction and its
// default, nil for none.
func (c itemCheck) tax(ctx context.Context, i int, it ItemInput) (*string, *string, error) {
	var code ledger.TaxCode // the zero code: an item without one
	if it.TaxCode != nil {
		var err error
		if code, err = c.outputCode(ctx, i, *it.TaxCode); err != nil {
			return nil, nil, err
		}
	}
	byDefault, jurisdiction := c.defaultJurisdiction(it, code), it.TaxJurisdiction
	if jurisdiction == nil {
		jurisdiction = byDefault
	}
	if err := code.RefuseItemJurisdiction(jurisdiction, fmt.Sprintf("items[%d].tax_jurisdiction", i),
		"sales.tax_jurisdiction_required", "sales.tax_jurisdiction_not_levied"); err != nil {
		return nil, nil, fmt.Errorf("sales: jurisdiction of item %d: %w", i+1, err)
	}
	return jurisdiction, byDefault, nil
}

// outputCode requires item i's tax code to be an output tax code of the
// company with a rate in force on the document's date (422
// sales.unknown_tax_code naming the item's field) and no reverse-charge
// supply code, whose customer invoice item names its goods type and GTIN,
// which a sales item does not carry to its billing (422
// sales.reverse_charge_not_supported; ADR-0061 As built A004), and
// returns it. The tax itself is calculated when the item is billed
// (ADR-0067 §3).
func (c itemCheck) outputCode(ctx context.Context, i int, code string) (ledger.TaxCode, error) {
	t, ok, err := c.e.outputCodeOn(ctx, c.codes, c.doc.le.ID, code, c.doc.date)
	if err != nil {
		return ledger.TaxCode{}, fmt.Errorf("sales: tax code %s of item %d: %w", code, i+1, err)
	}
	if !ok {
		return ledger.TaxCode{}, problem.Invalid("sales.unknown_tax_code", fmt.Sprintf("items[%d].tax_code", i),
			"Tax code "+code+" is not an output tax code of the legal entity on "+c.doc.date.Format(time.DateOnly)+".")
	}
	if t.ReverseChargeSupply() {
		return ledger.TaxCode{}, reverseChargeNotSupported(i, code)
	}
	return t, nil
}

// reverseChargeNotSupported refuses item i's reverse-charge supply code:
// its customer invoice item names a goods type and GTIN, which no sales
// document carries to its billing (ADR-0061 As built A004).
func reverseChargeNotSupported(i int, code string) error {
	return problem.Invalid("sales.reverse_charge_not_supported", fmt.Sprintf("items[%d].tax_code", i),
		"Tax code "+code+" is a supply under the reverse charge, whose invoice item names its goods type and GTIN: "+
			"enter it as a customer invoice, not through a sales document.")
}

// outputCodeOn reads the company's tax code on the date: ok when it is an
// output tax code with a rate in force then. codes holds the codes read
// for one company and date, so each is read once; a code that is not one
// is read again, each caller refusing it in its own terms (an item
// entered, itemCheck.outputCode; an item rechecked, recheck.taxCode).
func (e *Endpoints) outputCodeOn(ctx context.Context, codes map[string]ledger.TaxCode, le uuid.UUID, code string, date time.Time) (ledger.TaxCode, bool, error) {
	if t, ok := codes[code]; ok {
		return t, true, nil
	}
	t, ok, err := e.Accounts.TaxCode(ctx, le, code, date)
	if err != nil || !ok || t.Direction != config.TaxOutput {
		return ledger.TaxCode{}, false, err
	}
	codes[code] = t
	return t, true, nil
}

// insertItems writes a new document's items; table is an item table of
// the sales schema and column its document's id. The items' conditions go
// as one JSON array of arrays, each item's picked by its place; an item
// priced without a procedure has none and is stored with an empty array.
// dates are the days a sales order's items ask to be delivered on (V253),
// by place, nil for an item that asks for none; a quotation's items, and
// an order's taken from a quotation, are written without (nil).
func insertItems(ctx context.Context, tx pgx.Tx, table, column string, tenant, doc uuid.UUID, items []Item, dates []*time.Time) error {
	n := len(items)
	nos, keys, descriptions, quantities, units := make([]int32, n), make([]*string, n), make([]string, n), make([]string, n), make([]string, n)
	mats := make([]*uuid.UUID, n)
	prices, priceUnits, nets, accounts, codes := make([]money.Minor, n), make([]int32, n), make([]money.Minor, n), make([]uuid.UUID, n), make([]*string, n)
	sources, conditions, jurisdictions, bases := make([]string, n), make([][]Condition, n), make([]*string, n), make([]string, n)
	conversions := make([]*PriceConversion, n)
	for i, it := range items {
		nos[i], keys[i], descriptions[i], quantities[i], units[i] = it.ItemNo, it.ItemKey, it.Description, it.Quantity, it.Unit
		prices[i], priceUnits[i], nets[i], accounts[i], codes[i] = it.UnitPrice, it.PriceUnit, it.Net, it.AccountID, it.TaxCode
		sources[i], conditions[i], mats[i], jurisdictions[i], conversions[i], bases[i] = it.PriceSource, it.Conditions, it.MaterialID, it.TaxJurisdiction,
			it.Conversion, it.BillingBasis
	}
	args := []any{tenant, doc, nos, keys, descriptions, quantities, units, prices, priceUnits, nets, accounts, codes, sources, conditions, mats, jurisdictions,
		conversions, bases}
	dated := [4]string{} // the date's column, value, array and alias, for an order's items
	if dates != nil {
		dated = [4]string{", requested_delivery_date", ", rd", ", $19::date[]", " rd,"}
		args = append(args, dates)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+pgx.Identifier{"sales", table}.Sanitize()+` (tenant_id, `+pgx.Identifier{column}.Sanitize()+`, item_no, item_key,
			description, quantity, uom_code, unit_price, price_unit, net_amount, account_id, tax_code, price_source, conditions, material_id, tax_jurisdiction,
			price_conversion, billing_basis`+dated[0]+`)
		SELECT $1, $2, n, k, d, q::numeric, u, p, pu, na, ac, tc, ps, coalesce(nullif($14::jsonb -> (ord::int - 1), 'null'), '[]'), m, tj,
			nullif($17::jsonb -> (ord::int - 1), 'null'), bb`+dated[1]+`
		FROM unnest($3::int[], $4::text[], $5::text[], $6::text[], $7::text[], $8::bigint[], $9::int[], $10::bigint[], $11::uuid[], $12::text[],
			$13::text[], $15::uuid[], $16::text[], $18::text[]`+dated[2]+`) WITH ORDINALITY AS x(n, k, d, q, u, p, pu, na, ac, tc, ps, m, tj, bb,`+dated[3]+` ord)`,
		args...); err != nil {
		return fmt.Errorf("sales: write items of sales.%s %s: %w", table, doc, err)
	}
	return nil
}

// itemsJSON is the SQL that reads a document's items by item number, so
// every read lists them in the order they were entered; table is an item
// table of the sales schema, column its document's id, doc the alias of
// the document's row and extra further key and value pairs of the item
// (an order item's delivered and billed quantities), led by a comma.
func itemsJSON(table, column, doc, extra string) string {
	return itemsJSONWhere(table, column, doc, extra, "")
}

// itemsJSONWhere is itemsJSON of the items that also meet where, a
// condition on the item's row t led by AND, "" for every item (a
// quotation's items as they stand, standingQuotationItems).
func itemsJSONWhere(table, column, doc, extra, where string) string {
	return `coalesce((SELECT json_agg(json_build_object('item_no', t.item_no, 'item_key', t.item_key, 'material_id', t.material_id, 'description', t.description,
			'quantity', trim_scale(t.quantity)::text, 'unit', t.uom_code, 'unit_price', t.unit_price, 'price_unit', t.price_unit,
			'price_source', t.price_source, 'conditions', t.conditions, 'price_conversion', t.price_conversion, 'net_amount', t.net_amount,
			'account_id', t.account_id, 'tax_code', t.tax_code, 'tax_jurisdiction', t.tax_jurisdiction, 'billing_basis', t.billing_basis` + extra + `) ORDER BY t.item_no)
		 FROM ` + pgx.Identifier{"sales", table}.Sanitize() + ` t WHERE t.tenant_id = ` + doc + `.tenant_id AND t.` + pgx.Identifier{column}.Sanitize() + ` = ` + doc + `.id` + where + `), '[]')`
}

// keptCheck is the item check a change of a document prices its items
// with, against doc: the units and materials of the items it keeps
// (kept) and of the items it adds (added) known.
func (e *Endpoints) keptCheck(ctx context.Context, tx pgx.Tx, doc document, kept []Item, added []ItemInput) (itemCheck, error) {
	units := map[string]bool{}
	if len(added) > 0 {
		named := make([]string, len(added))
		for i, it := range added {
			named[i] = it.Unit
		}
		var err error
		if units, err = knownUnits(ctx, tx, named); err != nil {
			return itemCheck{}, err
		}
	}
	named := append([]ItemInput(nil), added...)
	for _, it := range kept {
		units[it.Unit] = true
		named = append(named, ItemInput{MaterialID: it.MaterialID})
	}
	ms, err := e.itemMaterials(ctx, named)
	if err != nil {
		return itemCheck{}, err
	}
	return itemCheck{e: e, tx: tx, doc: doc, units: units, materials: ms, accounts: map[uuid.UUID]bool{}, codes: map[string]ledger.TaxCode{}}, nil
}

// repriceItems writes the quantity and pricing of a document's items a
// change priced again; table is an item table of the sales schema and
// column its document's id.
func repriceItems(ctx context.Context, tx pgx.Tx, table, column string, doc uuid.UUID, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	n := len(items)
	nos, quantities, prices, units, nets := make([]int32, n), make([]string, n), make([]money.Minor, n), make([]int32, n), make([]money.Minor, n)
	sources, conditions, conversions := make([]string, n), make([][]Condition, n), make([]*PriceConversion, n)
	for i, it := range items {
		nos[i], quantities[i], prices[i], units[i], nets[i], sources[i], conditions[i] = it.ItemNo, it.Quantity, it.UnitPrice, it.PriceUnit, it.Net,
			it.PriceSource, conditionsOf(it)
		conversions[i] = it.Conversion
	}
	if _, err := tx.Exec(ctx, `UPDATE `+pgx.Identifier{"sales", table}.Sanitize()+` t SET quantity = x.q::numeric, unit_price = x.p, price_unit = x.pu,
			net_amount = x.na, price_source = x.ps, conditions = $8::jsonb -> (x.ord::int - 1), price_conversion = nullif($9::jsonb -> (x.ord::int - 1), 'null')
		FROM unnest($2::int[], $3::text[], $4::bigint[], $5::int[], $6::bigint[], $7::text[]) WITH ORDINALITY AS x(n, q, p, pu, na, ps, ord)
		WHERE t.`+pgx.Identifier{column}.Sanitize()+` = $1 AND t.item_no = x.n`,
		doc, nos, quantities, prices, units, nets, sources, conditions, conversions); err != nil {
		return fmt.Errorf("sales: write the changed items of sales.%s %s: %w", table, doc, err)
	}
	return nil
}

// changedRecord is what a change that priced an item again did to it.
func changedRecord(before, after Item) ItemChange {
	return ItemChange{ItemNo: after.ItemNo, Kind: ItemChanged, Unit: after.Unit, QuantityBefore: before.Quantity, QuantityAfter: after.Quantity,
		UnitPriceBefore: before.UnitPrice, UnitPriceAfter: after.UnitPrice, PriceUnitBefore: before.PriceUnit, PriceUnitAfter: after.PriceUnit,
		NetBefore: before.Net, NetAfter: after.Net}
}

// removedRecord is what a change that removed an item did to it: nothing
// is left after it.
func removedRecord(it Item) ItemChange {
	return ItemChange{ItemNo: it.ItemNo, Kind: ItemRemoved, Unit: it.Unit, QuantityBefore: it.Quantity, QuantityAfter: "0",
		UnitPriceBefore: it.UnitPrice, UnitPriceAfter: it.UnitPrice, PriceUnitBefore: it.PriceUnit, PriceUnitAfter: it.PriceUnit, NetBefore: it.Net}
}

// addedRecord is what a change that added an item did: nothing was there
// before it.
func addedRecord(it Item) ItemChange {
	return ItemChange{ItemNo: it.ItemNo, Kind: ItemAdded, Unit: it.Unit, QuantityBefore: "0", QuantityAfter: it.Quantity,
		UnitPriceAfter: it.UnitPrice, PriceUnitBefore: it.PriceUnit, PriceUnitAfter: it.PriceUnit, NetAfter: it.Net}
}

// priceAdded checks and prices the items a change adds to a document as
// a new document's items are, numbered after highest, the document's
// highest item number; a refusal names the request's new_items[i]
// (asNewItem).
func priceAdded(ctx context.Context, check itemCheck, highest int32, in []ItemInput) ([]Item, error) {
	added := make([]Item, len(in))
	for i, input := range in {
		it, err := check.item(ctx, i, input)
		if err == nil {
			it, err = reheaded(check.doc.headers, it, nil, fmt.Sprintf("items[%d]", i))
		}
		if err != nil {
			return nil, asNewItem(err)
		}
		it.ItemNo = highest + int32(i) + 1
		added[i] = it
	}
	return added, nil
}
