package procurement

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/approvals"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/extensions"
	"github.com/mustie7iy/agentic-erp/internal/platform/mergepatch"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// PurchaseOrder is a row of procurement.purchase_order with its live items
// and their received quantities.
type PurchaseOrder struct {
	ID              uuid.UUID
	DocumentNumber  string
	LegalEntityID   uuid.UUID
	PurchasingOrgID *uuid.UUID
	SupplierID      uuid.UUID
	Currency        string
	Exponent        int
	OrderDate       time.Time
	PaymentTermCode string
	RequisitionID   *uuid.UUID
	ContractID      *uuid.UUID
	Status          string
	Valuation       string // ValuationDirect or ValuationGRIR, fixed at release
	// The purchase_order approval request a pending order waits for (T47d).
	ReleaseRequestID *uuid.UUID
	// The order's version as changed by order changes (T47e): 1 at
	// release, one more for each change applied.
	Revision   int32
	Extensions map[string]any
	// The custom field schema version the extensions were written under
	// (ADR-0046), or nil.
	ExtensionsSchema *int
	// SupplyingPlantID makes the order an intercompany stock transport
	// order (S2i1): the plant of another company of the tenant that
	// supplies it, fixed at creation. Once its goods issue (643) is posted
	// IssueDocumentID, IssueDocumentNumber and IssueDate name its material
	// document and day; they are nil until then.
	SupplyingPlantID    *uuid.UUID
	IssueDocumentID     *uuid.UUID
	IssueDocumentNumber *string
	IssueDate           *time.Time
	Items               []Item
	Version             int32
	CreatedAt           time.Time
	CreatedBy           uuid.UUID
	UpdatedAt           time.Time
	UpdatedBy           uuid.UUID
}

// Total is the value of the live items.
func (o PurchaseOrder) Total() money.Minor { return total(o.Items) }

const orderSelect = `SELECT o.id, o.document_number, o.legal_entity_id, o.purchasing_org_id, o.supplier_id, o.currency, c.exponent, o.order_date,
		o.payment_term_code, o.requisition_id, o.contract_id, o.status, o.valuation, o.release_request_id, o.revision, o.extensions, o.extensions_schema, o.version, o.created_at, o.created_by, o.updated_at, o.updated_by,
		o.supplying_plant_id, o.issue_document_id, o.issue_document_number, o.issue_date,
		coalesce((SELECT json_agg(json_build_object('item_no', i.item_no, 'material_id', i.material_id, 'description', i.description,
			'quantity', trim_scale(i.quantity)::text, 'unit', i.uom_code, 'unit_price', i.unit_price, 'price_unit', i.price_unit,
			'account_id', i.account_id, 'over_delivery_pct', trim_scale(i.over_delivery_pct)::text,
			'under_delivery_pct', trim_scale(i.under_delivery_pct)::text, 'tax_code', i.tax_code,
			'contract_item_no', i.contract_item_no, 'valuation_price', i.valuation_price, 'valuation_price_unit', i.valuation_price_unit,
			'account_assignment', i.account_assignment, 'cost_center_id', i.cost_center_id, 'delivery_date', ` + deliveryDate + `,
			'plant_id', i.plant_id, 'storage_location_id', i.storage_location_id, 'catalog_item_id', i.catalog_item_id,
			'catalog_item_key', (SELECT ci.item_key FROM procurement.catalog_item ci WHERE ci.tenant_id = i.tenant_id AND ci.id = i.catalog_item_id),
			'completed_by_hand', ` + completedByHand + `,
			'received', trim_scale(coalesce((SELECT sum(g.quantity) FROM procurement.goods_movement_item g WHERE g.tenant_id = i.tenant_id
				AND g.purchase_order_id = i.purchase_order_id AND g.po_item_no = i.item_no), 0))::text) ORDER BY i.item_no)
		 FROM procurement.purchase_order_item i WHERE i.tenant_id = o.tenant_id AND i.purchase_order_id = o.id AND NOT i.is_removed), '[]')
	FROM procurement.purchase_order o JOIN ref.currency c ON c.code = o.currency`

// completedByHand is order item i's delivery-completed indicator as a
// buyer last set it (V381), false when none was ever set.
const completedByHand = `coalesce((SELECT c.completed FROM procurement.purchase_order_item_completion c WHERE c.tenant_id = i.tenant_id
				AND c.purchase_order_id = i.purchase_order_id AND c.item_no = i.item_no ORDER BY c.setting_no DESC LIMIT 1), false)`

// deliveryDate is an order item's delivery date in its items' JSON, as
// time.Time reads it from JSON (RFC 3339, the day at midnight UTC, as a
// date column scans), or null.
const deliveryDate = `to_char(i.delivery_date, 'YYYY-MM-DD"T00:00:00Z"')`

func scanOrder(row pgx.Row) (PurchaseOrder, error) {
	var o PurchaseOrder
	if err := row.Scan(&o.ID, &o.DocumentNumber, &o.LegalEntityID, &o.PurchasingOrgID, &o.SupplierID, &o.Currency, &o.Exponent, &o.OrderDate,
		&o.PaymentTermCode, &o.RequisitionID, &o.ContractID, &o.Status, &o.Valuation, &o.ReleaseRequestID, &o.Revision, &o.Extensions, &o.ExtensionsSchema, &o.Version, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt,
		&o.UpdatedBy, &o.SupplyingPlantID, &o.IssueDocumentID, &o.IssueDocumentNumber, &o.IssueDate, &o.Items); err != nil {
		return PurchaseOrder{}, fmt.Errorf("scan purchase order: %w", err)
	}
	return o, nil
}

func getOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (PurchaseOrder, error) {
	return visibleOrder(ctx, tx, orderQuery(lock), id)
}

// visibleOrder reads the order with the id $1 by query, one of a company
// the caller may act in; another is not found, as one that does not
// exist.
func visibleOrder(ctx context.Context, tx pgx.Tx, query string, id uuid.UUID) (PurchaseOrder, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := scanOrder(tx.QueryRow(ctx, query, id))
	if err = authz.Visible(err, access, o.LegalEntityID, problem.NotFoundOf("purchase order"), "procurement: get purchase order %s", id); err != nil {
		return PurchaseOrder{}, err
	}
	return o, nil
}

func orderQuery(lock bool) string {
	if lock {
		return orderSelect + ` WHERE o.id = $1 FOR UPDATE OF o`
	}
	return orderSelect + ` WHERE o.id = $1`
}

// readOrder reads an order without the caller's company filter, for
// those an approval request authorises: its approver may not act in the
// order's legal entity.
func readOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (PurchaseOrder, error) {
	o, err := scanOrder(tx.QueryRow(ctx, orderQuery(lock), id))
	if err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: read purchase order %s: %w", id, err)
	}
	return o, nil
}

// GetOrder returns a purchase order.
func GetOrder(ctx context.Context, id uuid.UUID) (PurchaseOrder, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return getOrder(ctx, tx, id, false)
}

// usableContract requires a contract an order of the legal entity,
// supplier and currency can use on the order date.
func usableContract(ctx context.Context, tx pgx.Tx, id uuid.UUID, le, supplier uuid.UUID, currency string, on time.Time) (Contract, error) {
	c, err := referencedContract(ctx, tx, id)
	if err != nil {
		return Contract{}, err
	}
	return c, contractUsable(c, le, supplier, currency, on)
}

// contractUsable requires a contract to be active, of the legal entity,
// supplier and currency, and valid on the date.
func contractUsable(c Contract, le, supplier uuid.UUID, currency string, on time.Time) error {
	switch {
	case c.Status != Active:
		return problem.Invalid("procurement.invalid_contract", "contract_id", "the contract is "+c.Status)
	case c.LegalEntityID != le || c.SupplierID != supplier || c.Currency != currency:
		return problem.Invalid("procurement.invalid_contract", "contract_id", "a contract of the legal entity with the order's supplier and currency")
	case on.Before(c.ValidFrom) || on.After(c.ValidTo):
		return problem.Invalid("procurement.invalid_contract", "contract_id",
			fmt.Sprintf("the contract is valid from %s to %s", c.ValidFrom.Format(time.DateOnly), c.ValidTo.Format(time.DateOnly)))
	}
	return nil
}

// orderHeader is what order items are checked against.
type orderHeader struct {
	le        tenancy.Entity
	currency  string
	exp       int
	orderDate time.Time
	contract  *Contract
	tolerance string // the company's default over-delivery percentage
	under     string // and its default under-delivery percentage (S1e3)
	// neededBy is the need date of the requisition the order was created
	// from, which an item without a delivery date takes (T53g).
	neededBy *time.Time
	// kept is how many of the items are the released order's own, which
	// an order change keeps (keptItems): their stock items are not judged
	// again on their material's status or extension, which may have
	// changed since they were ordered (stockItem).
	kept int
	// intercompany is the supplying plant of an intercompany stock
	// transport order and its company (S2i1), nil for another order: its
	// items are stock items received as issued (intercompanyItem).
	intercompany *intercompanyHeader
}

// orderItems validates order items. Contract items take the contract's
// price; the over- and under-delivery tolerances default to the
// company's.
func (e *Endpoints) orderItems(ctx context.Context, h orderHeader, in []ItemInput) ([]Item, error) {
	items := make([]Item, len(in))
	for i, it := range in {
		item, err := e.orderItem(ctx, h, i, it)
		if err != nil {
			return nil, err
		}
		if h.intercompany != nil {
			if err := intercompanyItem(i, item); err != nil {
				return nil, err
			}
		}
		items[i] = item
	}
	return items, checkTotal(items)
}

// orderItem validates item i of an order: number, quantity, price in the
// order currency, tolerance, contract item, account and tax code.
func (e *Endpoints) orderItem(ctx context.Context, h orderHeader, i int, it ItemInput) (Item, error) {
	field := fmt.Sprintf("items[%d]", i)
	if err := checkItemNo(it.No, i, field); err != nil {
		return Item{}, err
	}
	if err := quantity(it.Quantity, field+".quantity"); err != nil {
		return Item{}, err
	}
	price, err := amount(it.Price, it.Currency, h.currency, h.exp, field+".unit_price", false)
	if err != nil {
		return Item{}, err
	}
	item := Item{No: int32(i + 1), MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
		UnitPrice: price, PriceUnit: max(it.PriceUnit, 1), AccountID: it.AccountID, TaxCode: it.TaxCode,
		ContractItemNo: it.ContractItemNo, DeliveryDate: cmp.Or(it.DeliveryDate, h.neededBy), PlantID: it.PlantID, StorageLocationID: it.StorageLocationID,
		CatalogItemID: it.CatalogItemID}
	if item.OverDelivery, err = tolerance(it.OverDelivery, h.tolerance, field+".over_delivery_pct"); err != nil {
		return Item{}, err
	}
	if item.UnderDelivery, err = tolerance(it.UnderDelivery, h.under, field+".under_delivery_pct"); err != nil {
		return Item{}, err
	}
	if err := applyContractPrice(&item, h.contract, it, field); err != nil {
		return Item{}, err
	}
	if item.AccountAssignment, item.CostCenterID, err = itemAssignment(field, it); err != nil {
		return Item{}, err
	}
	if err := e.account(ctx, h.le.ID, it.AccountID, field+".account_id"); err != nil {
		return Item{}, err
	}
	if err := e.stockItem(ctx, h, field, item, i >= h.kept); err != nil {
		return Item{}, err
	}
	if it.TaxCode != nil {
		t, ok, err := e.Accounts.TaxCode(ctx, h.le.ID, *it.TaxCode, h.orderDate)
		if err != nil {
			return Item{}, err
		}
		if !ok || t.Direction != "input" { // an order's invoices post input tax
			return Item{}, problem.Invalid("procurement.unknown_tax_code", field+".tax_code", "an input tax code of the legal entity valid on the order date")
		}
	}
	return item, nil
}

// applyContractPrice gives an item on a contract item the contract's
// price; the contract item must exist in the item's unit.
func applyContractPrice(item *Item, contract *Contract, it ItemInput, field string) error {
	if it.ContractItemNo == nil {
		return nil
	}
	if contract == nil {
		return problem.Invalid("procurement.invalid_contract_item", field+".contract_item_no", "contract items need the order's contract_id")
	}
	var ci *Item
	for j := range contract.Items {
		if contract.Items[j].No == *it.ContractItemNo {
			ci = &contract.Items[j]
		}
	}
	if ci == nil || ci.Unit != it.Unit {
		return problem.Invalid("procurement.invalid_contract_item", field+".contract_item_no", "an item of the contract in the same unit")
	}
	item.UnitPrice, item.PriceUnit = ci.UnitPrice, ci.PriceUnit
	return nil
}

// writeOrderItems writes an order's items and removes those beyond them.
// valued values items not yet valued at their price, as an order change
// adds them to a released order; a draft's are valued as it is released.
// An item without an under-delivery tolerance (an order change's item
// proposed before S1e3) keeps the one it has; one it adds, or adds back
// under a removed item's number, takes none. An item keeps the catalog
// item it was ordered from (V219) when a change rewrites it, which names
// none, while its material and contract item stay the same: other goods
// are not the catalog item's, so their spend is never reported under it.
// One added back under a removed item's number names its own.
func writeOrderItems(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, items []Item, valued bool) error {
	n := len(items)
	nos, materials, descriptions, quantities, units := make([]int32, n), make([]*uuid.UUID, n), make([]string, n), make([]string, n), make([]string, n)
	prices, priceUnits, accounts, tolerances := make([]money.Minor, n), make([]int32, n), make([]uuid.UUID, n), make([]string, n)
	taxes, contractItems, assigned, centers := make([]*string, n), make([]*int32, n), make([]string, n), make([]*uuid.UUID, n)
	delivery, plants, locations, unders := make([]*time.Time, n), make([]*uuid.UUID, n), make([]*uuid.UUID, n), make([]string, n)
	catalog := make([]*uuid.UUID, n)
	for i, it := range items {
		plants[i], locations[i], unders[i], catalog[i] = it.PlantID, it.StorageLocationID, it.UnderDelivery, it.CatalogItemID
		nos[i], materials[i], descriptions[i], quantities[i], units[i] = it.No, it.MaterialID, it.Description, it.Quantity, it.Unit
		prices[i], priceUnits[i], accounts[i], tolerances[i] = it.UnitPrice, it.PriceUnit, it.AccountID, it.OverDelivery
		taxes[i], contractItems[i], assigned[i], centers[i], delivery[i] = it.TaxCode, it.ContractItemNo, it.assignment(), it.CostCenterID, it.DeliveryDate
	}
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.purchase_order_item AS i (tenant_id, purchase_order_id, item_no, material_id, description, quantity,
			uom_code, unit_price, price_unit, account_id, over_delivery_pct, tax_code, contract_item_no, valuation_price, valuation_price_unit,
			account_assignment, cost_center_id, delivery_date, plant_id, storage_location_id, under_delivery_pct, catalog_item_id)
		SELECT $1, $2, n, m, d, q::numeric, u, p, pu, a, t::numeric, tx, ci, CASE WHEN $14 THEN p END, CASE WHEN $14 THEN pu END, aa, cc, dd, pl, sl,
			coalesce(nullif(ud, '')::numeric, (SELECT c.under_delivery_pct FROM procurement.purchase_order_item c
				WHERE c.tenant_id = $1 AND c.purchase_order_id = $2 AND c.item_no = x.n AND NOT c.is_removed), 0), cat
		FROM unnest($3::int[], $4::uuid[], $5::text[], $6::text[], $7::text[], $8::bigint[], $9::int[], $10::uuid[], $11::text[], $12::text[], $13::int[],
			$15::text[], $16::uuid[], $17::date[], $18::uuid[], $19::uuid[], $20::text[], $21::uuid[])
			AS x(n, m, d, q, u, p, pu, a, t, tx, ci, aa, cc, dd, pl, sl, ud, cat)
		ON CONFLICT (tenant_id, purchase_order_id, item_no) DO UPDATE SET material_id = EXCLUDED.material_id, description = EXCLUDED.description,
			quantity = EXCLUDED.quantity, uom_code = EXCLUDED.uom_code, unit_price = EXCLUDED.unit_price, price_unit = EXCLUDED.price_unit,
			account_id = EXCLUDED.account_id, over_delivery_pct = EXCLUDED.over_delivery_pct, tax_code = EXCLUDED.tax_code,
			contract_item_no = EXCLUDED.contract_item_no, account_assignment = EXCLUDED.account_assignment, cost_center_id = EXCLUDED.cost_center_id,
			delivery_date = EXCLUDED.delivery_date, plant_id = EXCLUDED.plant_id, storage_location_id = EXCLUDED.storage_location_id,
			under_delivery_pct = EXCLUDED.under_delivery_pct, is_removed = false, valuation_price = coalesce(i.valuation_price, EXCLUDED.valuation_price),
			valuation_price_unit = coalesce(i.valuation_price_unit, EXCLUDED.valuation_price_unit),
			catalog_item_id = CASE WHEN NOT i.is_removed AND i.material_id IS NOT DISTINCT FROM EXCLUDED.material_id
				AND i.contract_item_no IS NOT DISTINCT FROM EXCLUDED.contract_item_no THEN coalesce(EXCLUDED.catalog_item_id, i.catalog_item_id)
				ELSE EXCLUDED.catalog_item_id END`,
		tenant, id, nos, materials, descriptions, quantities, units, prices, priceUnits, accounts, tolerances, taxes, contractItems, valued,
		assigned, centers, delivery, plants, locations, unders, catalog); err != nil {
		return fmt.Errorf("procurement: write items of purchase order %s: %w", id, err)
	}
	return removeItems(ctx, tx, "purchase_order_item", "purchase_order_id", id, n)
}

// header checks what an order's items depend on: currency, contract,
// purchasing organization, the company's default tolerances, the need
// date of the requisition the order is created from, if any, and the
// plant supplying an intercompany order, if any (S2i1), whose items take
// no over- or under-delivery tolerance by default.
func (e *Endpoints) header(ctx context.Context, tx pgx.Tx, le tenancy.Entity, supplier uuid.UUID, currency string, orderDate time.Time,
	contract, purchasingOrg, requisition, supplying *uuid.UUID) (orderHeader, error) {
	h := orderHeader{le: le, currency: currency, orderDate: orderDate, tolerance: "0", under: "0"}
	var err error
	if h.exp, err = exponent(ctx, tx, currency, "currency"); err != nil {
		return h, err
	}
	if h.neededBy, err = neededBy(ctx, tx, requisition); err != nil {
		return h, err
	}
	if err := e.supplier(ctx, supplier, le.ID); err != nil {
		return h, err
	}
	if err := e.orgUnit(ctx, purchasingOrg, le.ID, "purchasing_org", "purchasing_org_id"); err != nil {
		return h, err
	}
	if contract != nil {
		c, err := usableContract(ctx, tx, *contract, le.ID, supplier, currency, orderDate)
		if err != nil {
			return h, err
		}
		h.contract = &c
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return h, err
	}
	if co := doc.Company(le.Code); co != nil {
		h.tolerance, h.under = strconv.Itoa(co.OverDeliveryPercent), strconv.Itoa(co.UnderDeliveryPercent)
	}
	if h.intercompany, err = e.supplyingPlant(ctx, le.ID, supplier, supplying); err != nil {
		return h, err
	}
	if h.intercompany != nil {
		h.tolerance, h.under = "0", "0"
	}
	return h, nil
}

// paymentTerm defaults the terms to the supplier's and requires them to exist.
func (e *Endpoints) paymentTerm(ctx context.Context, code *string, supplier, le uuid.UUID) (string, error) {
	if code == nil {
		s, _, err := e.Suppliers.Supplier(ctx, supplier, le) // the supplier was checked
		return s.PaymentTermCode, err
	}
	ok, err := e.Suppliers.PaymentTermExists(ctx, *code)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", problem.Invalid("procurement.unknown_payment_term", "payment_term_code", "payment terms from the configuration")
	}
	return *code, nil
}

// NewOrder is the input of createOrder.
type NewOrder struct {
	LegalEntityID   uuid.UUID
	PurchasingOrgID *uuid.UUID
	SupplierID      uuid.UUID
	Currency        string
	OrderDate       time.Time
	PaymentTermCode *string
	RequisitionID   *uuid.UUID
	ContractID      *uuid.UUID
	// SupplyingPlantID makes the order an intercompany stock transport
	// order (S2i1): the plant of another company that supplies it.
	SupplyingPlantID *uuid.UUID
	Items            []ItemInput
	Extensions       map[string]any
	// sourcedBy is the RFQ whose award creates the order (T82f): its
	// requisition, in sourcing, is ordered by it (sourcedFrom).
	sourcedBy *uuid.UUID
}

// header is the order's header as created: what the rules judge
// (ADR-0046).
func (in NewOrder) header(legalEntity uuid.UUID, term string) PurchaseOrder {
	return PurchaseOrder{LegalEntityID: legalEntity, PurchasingOrgID: in.PurchasingOrgID, SupplierID: in.SupplierID, Currency: in.Currency,
		OrderDate: in.OrderDate, PaymentTermCode: term, RequisitionID: in.RequisitionID, ContractID: in.ContractID, Extensions: in.Extensions}
}

// createOrder creates a draft purchase order. An order from a requisition
// needs an approved requisition of the legal entity and currency, which
// becomes ordered.
func (e *Endpoints) createOrder(ctx context.Context, in NewOrder) (PurchaseOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	le, err := e.legalEntity(ctx, in.LegalEntityID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if in.Extensions == nil {
		in.Extensions = map[string]any{}
	}
	schema, err := e.extensions().Check(ctx, extensions.Document{Company: le.ID, Date: in.OrderDate}, in.Extensions)
	if err != nil {
		return PurchaseOrder{}, err
	}
	req, err := orderedRequisition(ctx, tx, &in, le.ID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	h, err := e.header(ctx, tx, le, in.SupplierID, in.Currency, in.OrderDate, in.ContractID, in.PurchasingOrgID, in.RequisitionID,
		in.SupplyingPlantID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	term, err := e.paymentTerm(ctx, in.PaymentTermCode, in.SupplierID, le.ID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	items, err := e.orderItems(ctx, h, in.Items)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if err := e.checkRules(ctx, "procurement.purchase_order.create", "", uuid.Nil, in.header(le.ID, term)); err != nil {
		return PurchaseOrder{}, err
	}
	number, err := e.number(ctx, le.ID, "purchase_order", in.OrderDate)
	if err != nil {
		return PurchaseOrder{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if err := insertOrder(ctx, tx, p, id, number, le.ID, term, schema, in); err != nil {
		return PurchaseOrder{}, err
	}
	if err := writeOrderItems(ctx, tx, p.TenantID, id, items, false); err != nil {
		return PurchaseOrder{}, err
	}
	if in.RequisitionID != nil {
		if _, err := e.setStatus(ctx, tx, p, req, Ordered, req.WorkflowRequestID, "requisition_ordered", map[string]any{"purchase_order_id": id}); err != nil {
			return PurchaseOrder{}, err
		}
	}
	o, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return o, audit.Record(ctx, "procurement.purchase_order.create", "procurement.purchase_order", id, map[string]any{"document_number": number,
		"items": len(items), "requisition_id": in.RequisitionID})
}

// insertOrder writes a draft order's header as created.
func insertOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID, number string, le uuid.UUID, term string, schema *int,
	in NewOrder) error {
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, purchasing_org_id, supplier_id,
			currency, order_date, payment_term_code, requisition_id, contract_id, status, extensions, extensions_schema, created_by, updated_by,
			supplying_plant_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'draft', $12, $13, $14, $14, $15)`,
		p.TenantID, id, number, le, in.PurchasingOrgID, in.SupplierID, in.Currency, in.OrderDate, term, in.RequisitionID, in.ContractID,
		in.Extensions, schema, p.ID, in.SupplyingPlantID); err != nil {
		return fmt.Errorf("procurement: create purchase order %s: %w", number, err)
	}
	return nil
}

// neededBy is the need date of the requisition an order was created from,
// nil for an order of none or a requisition needed by no date.
func neededBy(ctx context.Context, tx pgx.Tx, requisition *uuid.UUID) (*time.Time, error) {
	if requisition == nil {
		return nil, nil
	}
	r, err := getRequisition(ctx, tx, *requisition, false)
	return r.NeededBy, err
}

// orderedRequisition locks the requisition an order is created from, if
// any: an approved requisition of the legal entity in the order currency,
// whose contract the order takes unless it names its own.
func orderedRequisition(ctx context.Context, tx pgx.Tx, in *NewOrder, le uuid.UUID) (Requisition, error) {
	if in.RequisitionID == nil {
		return Requisition{}, nil
	}
	// Ordering a requisition reserves it for this order: more than a draft
	// proposes (ADR-0036).
	if err := authz.RequireWrites(ctx, "ordering a requisition"); err != nil {
		return Requisition{}, err
	}
	req, err := getRequisition(ctx, tx, *in.RequisitionID, true)
	if err != nil {
		return Requisition{}, problem.Reference(err, "requisition_id", "requisition", "no requisition with this id that you can access")
	}
	switch {
	case req.Status != in.sourcedFrom():
		return Requisition{}, statusConflict("requisition", req.Status, "ordering", in.sourcedFrom())
	case req.LegalEntityID != le || req.Currency != in.Currency:
		return Requisition{}, problem.Invalid("procurement.requisition_mismatch", "requisition_id", "a requisition of the legal entity in the order currency")
	}
	if in.ContractID == nil {
		in.ContractID = req.ContractID
	}
	return req, nil
}

// OrderChange is a merge patch of a draft purchase order.
type OrderChange struct {
	PurchasingOrg, Contract     bool // the field was sent (nil value clears it)
	PurchasingOrgID, ContractID *uuid.UUID
	SupplierID                  *uuid.UUID
	Currency                    *string
	OrderDate                   *time.Time
	PaymentTermCode             *string
	Items                       []ItemInput // nil: unchanged
	Extensions                  map[string]any
}

func loadOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error, action string, allowed ...string) (PurchaseOrder, error) {
	o, err := getOrder(ctx, tx, id, true)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if err := ifMatch(o.Version); err != nil {
		return PurchaseOrder{}, err
	}
	if !allows(o.Status, allowed...) {
		return PurchaseOrder{}, statusConflict("purchase order", o.Status, action, allowed...)
	}
	return o, nil
}

// updateOrder changes a draft order; header changes re-check the items.
func (e *Endpoints) updateOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, ch OrderChange) (PurchaseOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := loadOrder(ctx, tx, id, ifMatch, "update", Draft)
	if err != nil {
		return PurchaseOrder{}, err
	}
	f, err := changedOrderHeader(o, ch)
	if err != nil {
		return PurchaseOrder{}, err
	}
	org, contract, supplier, currency, orderDate, term, ext := f.org, f.contract, f.supplier, f.currency, f.orderDate, o.PaymentTermCode, f.ext
	// Every update checks the order's extensions as it leaves them
	// (ADR-0046: a narrowed field applies from the next write).
	schema, err := e.extensions().Check(ctx, extensions.Document{Company: o.LegalEntityID, Date: orderDate}, ext)
	if err != nil {
		return PurchaseOrder{}, err
	}
	le, err := e.legalEntity(ctx, o.LegalEntityID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	h, err := e.header(ctx, tx, le, supplier, currency, orderDate, contract, org, o.RequisitionID, o.SupplyingPlantID)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if ch.PaymentTermCode != nil || supplier != o.SupplierID {
		if term, err = e.paymentTerm(ctx, ch.PaymentTermCode, supplier, le.ID); err != nil {
			return PurchaseOrder{}, err
		}
	}
	in := ch.Items
	if in == nil { // the current items are checked again against the new header
		in = currentItems(o)
	}
	items, err := e.orderItems(ctx, h, in)
	if err != nil {
		return PurchaseOrder{}, err
	}
	after := o
	after.PurchasingOrgID, after.SupplierID, after.Currency, after.OrderDate, after.PaymentTermCode, after.ContractID, after.Extensions =
		org, supplier, currency, orderDate, term, contract, ext
	if err := e.checkRules(ctx, "procurement.purchase_order.update", "", id, after); err != nil {
		return PurchaseOrder{}, err
	}
	if err := writeOrderItems(ctx, tx, p.TenantID, id, items, false); err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET purchasing_org_id = $2, supplier_id = $3, currency = $4, order_date = $5,
		payment_term_code = $6, contract_id = $7, extensions = $8, extensions_schema = $10, version = version + 1, updated_by = $9 WHERE id = $1`,
		id, org, supplier, currency, orderDate, term, contract, ext, p.ID, schema); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: update purchase order %s: %w", id, err)
	}
	updated, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return updated, audit.Record(ctx, "procurement.purchase_order.update", "procurement.purchase_order", id, map[string]any{"items": len(updated.Items)})
}

// orderHeaderFields are the header fields of an order after a change.
type orderHeaderFields struct {
	org, contract *uuid.UUID
	supplier      uuid.UUID
	currency      string
	orderDate     time.Time
	ext           map[string]any
}

// changedOrderHeader applies a change to the order's header fields; a new
// currency needs new items; the caller checks the merged extensions.
func changedOrderHeader(o PurchaseOrder, ch OrderChange) (orderHeaderFields, error) {
	f := orderHeaderFields{org: o.PurchasingOrgID, contract: o.ContractID, supplier: o.SupplierID, currency: o.Currency, orderDate: o.OrderDate, ext: o.Extensions}
	if ch.PurchasingOrg {
		f.org = ch.PurchasingOrgID
	}
	if ch.Contract {
		f.contract = ch.ContractID
	}
	if ch.SupplierID != nil {
		f.supplier = *ch.SupplierID
	}
	if ch.Currency != nil {
		f.currency = *ch.Currency
	}
	if ch.OrderDate != nil {
		f.orderDate = *ch.OrderDate
	}
	if f.currency != o.Currency && ch.Items == nil {
		return orderHeaderFields{}, problem.Invalid("procurement.currency_mismatch", "items", "a new currency needs the items priced in it")
	}
	if ch.Extensions != nil {
		f.ext = mergepatch.Apply(f.ext, ch.Extensions)
	}
	return f, nil
}

// currentItems are an order's items as input, so that they can be checked
// again against a changed header.
func currentItems(o PurchaseOrder) []ItemInput {
	var in []ItemInput
	for _, it := range o.Items {
		price, assignment := it.UnitPrice, it.assignment()
		var under *string // none on an order change's item proposed before S1e3, which keeps the order item's
		if it.UnderDelivery != "" {
			under = &it.UnderDelivery
		}
		in = append(in, ItemInput{MaterialID: it.MaterialID, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
			Price: money.Minor(price).Plain(o.Exponent), Currency: o.Currency, PriceUnit: it.PriceUnit, AccountID: it.AccountID,
			OverDelivery: &it.OverDelivery, UnderDelivery: under, TaxCode: it.TaxCode, ContractItemNo: it.ContractItemNo,
			AccountAssignment: &assignment, CostCenterID: it.CostCenterID, DeliveryDate: it.DeliveryDate})
	}
	return in
}

func orderEvent(o PurchaseOrder, extra map[string]any) map[string]any {
	payload := map[string]any{"purchase_order_id": o.ID, "document_number": o.DocumentNumber, "legal_entity_id": o.LegalEntityID,
		"supplier_id": o.SupplierID}
	for k, v := range extra {
		payload[k] = v
	}
	return payload
}

// releaseOrder releases a draft order to the supplier. The supplier must
// still be usable, and a contract must still be usable and cover the order
// value, which the release consumes. An order without an approved
// requisition, or above its requisition's total, is released by the
// release strategy (T47d): it waits for a purchase_order approval request
// when the order tiers ask for one, and its approval releases it
// (OrderReleases). A migration run's order is released as loaded, valued
// as the run says (loaded: its valuation; "" for a release of the
// platform's own).
func (e *Endpoints) releaseOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, loaded string) (PurchaseOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := loadOrder(ctx, tx, id, ifMatch, "release", Draft)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if err := e.supplier(ctx, o.SupplierID, o.LegalEntityID); err != nil {
		return PurchaseOrder{}, err
	}
	// Before approval is asked, so approvers are not asked to release what
	// the ledger refuses; the approval checks again (OrderReleases). A
	// migration run's order is released as loaded: valued directly, its
	// invoices' lines are derived and checked as they post.
	if loaded == "" {
		if err := e.checkAssignments(ctx, o.LegalEntityID, o.OrderDate, assignments(o.Items, 0)); err != nil {
			return PurchaseOrder{}, err
		}
	}
	value, err := documentTotal(o.Items)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := coveringContract(ctx, tx, o, value); err != nil {
		return PurchaseOrder{}, err
	}
	strategy, err := releaseStrategy(ctx, tx, o, value, loaded != "")
	if err != nil {
		return PurchaseOrder{}, err
	}
	if !strategy {
		return e.release(ctx, tx, p, o, value, loaded)
	}
	request, needed, err := e.Approvals.Open(ctx, approvals.NewRequest{ObjectType: approvals.PurchaseOrder, ObjectID: id,
		Title: "Purchase order " + o.DocumentNumber, Amount: &value, Currency: &o.Currency, LegalEntityID: o.LegalEntityID, Date: o.OrderDate})
	if err != nil {
		return PurchaseOrder{}, err
	}
	if !needed {
		return e.release(ctx, tx, p, o, value, loaded)
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET status = 'pending_approval', release_request_id = $2, version = version + 1,
			updated_by = $3 WHERE id = $1`, id, request, p.ID); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: submit purchase order %s: %w", id, err)
	}
	submitted, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return submitted, audit.Record(ctx, "procurement.purchase_order.submit", "procurement.purchase_order", id,
		map[string]any{"value": value, "release_request_id": request})
}

// releaseStrategy reports whether an order is released by the release
// strategy: one without an approved requisition, or above its
// requisition's total, or in another currency than it, unless a migration
// run loaded it.
func releaseStrategy(ctx context.Context, tx pgx.Tx, o PurchaseOrder, value money.Minor, loaded bool) (bool, error) {
	if loaded {
		return false, nil
	}
	if o.RequisitionID == nil {
		return true, nil
	}
	r, err := getRequisition(ctx, tx, *o.RequisitionID, false)
	if err != nil {
		return false, err
	}
	approved, err := documentTotal(r.Items)
	// An order whose currency changed since its requisition cannot be
	// compared with it.
	return o.Currency != r.Currency || value > approved, err
}

// release releases an order: it consumes its contract, decides its
// valuation and publishes PurchaseOrderReleased. The database values its
// items (procurement.value_released_items, T47a) and clears the request it
// waited for. It reads the order back without the caller's company
// filter: the caller may release it, or decided its request.
func (e *Endpoints) release(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o PurchaseOrder, value money.Minor, loaded string) (PurchaseOrder, error) {
	if err := consumeContract(ctx, tx, p, o, value); err != nil {
		return PurchaseOrder{}, err
	}
	valuation, err := e.valuation(ctx, o.LegalEntityID, loaded)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET status = 'released', valuation = $3, release_request_id = NULL,
			version = version + 1, updated_by = $2 WHERE id = $1`, o.ID, p.ID, valuation); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: release purchase order %s: %w", o.ID, err)
	}
	released, err := readOrder(ctx, tx, o.ID, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	payload := orderEvent(o, map[string]any{"purchasing_org_id": o.PurchasingOrgID,
		"order_date": o.OrderDate.Format(time.DateOnly), "payment_term_code": o.PaymentTermCode, "requisition_id": o.RequisitionID,
		"contract_id": o.ContractID, "valuation": valuation, "total_amount": money.EventAmount(value, o.Currency, o.Exponent),
		"items": releasedItems(o)})
	if err := e.extensions().Event(ctx, payload, o.Extensions, o.ExtensionsSchema); err != nil {
		return PurchaseOrder{}, err
	}
	return released, e.record(ctx, "procurement.purchase_order.release", "procurement.purchase_order", o.ID, map[string]any{"value": value},
		event("purchase_order_released", "purchase_order", o.ID, payload))
}

// consumeContract records the release's consumption of the order's
// contract, which must still be usable and cover the order value.
func consumeContract(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o PurchaseOrder, value money.Minor) error {
	c, err := coveringContract(ctx, tx, o, value)
	if err != nil || c == nil {
		return err
	}
	if value != 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO procurement.contract_release (tenant_id, contract_id, purchase_order_id, value, released_at, released_by)
			VALUES ($1, $2, $3, $4, clock_timestamp(), $5)`, p.TenantID, c.ID, o.ID, value, p.ID); err != nil {
			return fmt.Errorf("procurement: release purchase order %s: consume contract %s: %w", o.ID, c.ID, err)
		}
	}
	return nil
}

// coveringContract locks the order's contract and returns it if it is
// still usable and what remains of it covers the order value; nil for an
// order without one. A release checks it before asking for approval too,
// so approvers are not asked to release what the contract refuses.
func coveringContract(ctx context.Context, tx pgx.Tx, o PurchaseOrder, value money.Minor) (*Contract, error) {
	if o.ContractID == nil {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `SELECT FROM procurement.contract WHERE id = $1 FOR UPDATE`, *o.ContractID); err != nil {
		return nil, fmt.Errorf("procurement: release purchase order %s: lock contract %s: %w", o.ID, *o.ContractID, err)
	}
	// Without the caller's company filter: the order is the caller's, or
	// an approval of its release authorises it.
	c, err := scanContract(tx.QueryRow(ctx, contractSelect+` WHERE c.id = $1`, *o.ContractID))
	if err != nil {
		return nil, fmt.Errorf("procurement: read contract %s of purchase order %s: %w", *o.ContractID, o.ID, err)
	}
	if err := contractUsable(c, o.LegalEntityID, o.SupplierID, o.Currency, o.OrderDate); err != nil {
		return nil, err
	}
	// Against the remainder: consumed plus the order can be out of range.
	// The target is positive (a schema check) and the consumed value, the
	// sum of releases, is not negative (a cancellation only reverses an
	// order's own release), so the remainder is in range; were it not,
	// the order is refused rather than checked against a wrapped value.
	remaining, err := money.Diff(c.TargetValue, c.ConsumedValue)
	if err != nil || value > remaining {
		return nil, problem.Conflict("procurement.contract_exceeded", fmt.Sprintf("The order (%s) exceeds what remains of contract %s (%s).",
			value.Plain(o.Exponent), c.DocumentNumber, remaining.Plain(c.Exponent)))
	}
	return &c, nil
}

// valuation is how an order released now is valued: through GR/IR when
// the legal entity has a GR/IR account, directly when it has none; a
// migration run's order as the run says (loaded), directly unless SAP
// valued it through GR/IR (T72f), which needs the legal entity's GR/IR
// account as well.
func (e *Endpoints) valuation(ctx context.Context, le uuid.UUID, loaded string) (string, error) {
	if loaded == ValuationDirect {
		return ValuationDirect, nil
	}
	_, grir, err := e.Accounts.Determination(ctx, le, "gr_ir")
	switch {
	case err != nil:
		return "", err
	case grir:
		return ValuationGRIR, nil
	case loaded == ValuationGRIR:
		return "", problem.Unprocessable("procurement.no_gr_ir_account", "The order was valued through GR/IR in the source system, "+
			"and its legal entity has no gr_ir account in its account determination to take its positions over onto.")
	}
	return ValuationDirect, nil
}

// releasedItems are an order's items as PurchaseOrderReleased publishes them.
func releasedItems(o PurchaseOrder) []map[string]any {
	items := make([]map[string]any, len(o.Items))
	for i, it := range o.Items {
		items[i] = map[string]any{"item_no": it.No, "quantity": map[string]string{"value": it.Quantity, "unit": it.Unit},
			"unit_price": money.EventAmount(it.UnitPrice, o.Currency, o.Exponent), "price_unit": it.PriceUnit, "account_id": it.AccountID,
			"tax_code": it.TaxCode, "contract_item_no": it.ContractItemNo}
	}
	return items
}

// closeOrder closes a released order: no further receipts or invoices are
// expected (receipts and invoice matching refuse a closed order). Orders
// fully received and invoiced are closed by the buyer the same way; the
// contract's consumption stays.
func (e *Endpoints) closeOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (PurchaseOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := loadOrder(ctx, tx, id, ifMatch, "close", Released)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if err := inTransit(o, "close"); err != nil {
		return PurchaseOrder{}, err
	}
	if err := e.cancelOpenChange(ctx, tx, p, id, "The purchase order was closed."); err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET status = 'closed', version = version + 1, updated_by = $2 WHERE id = $1`, id, p.ID); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: close purchase order %s: %w", id, err)
	}
	closed, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return closed, e.record(ctx, "procurement.purchase_order.close", "procurement.purchase_order", id, map[string]any{"from_status": o.Status},
		event("purchase_order_closed", "purchase_order", id, orderEvent(o, map[string]any{"previous_status": o.Status, "status": Closed})))
}

// cancelOrder cancels an order with nothing received or invoiced against
// it. A released contract order gives its contract consumption back, an
// RFQ whose award created it shows the order cancelled, and its
// requisition is approved again, to be sourced or ordered anew
// (unsourced).
func (e *Endpoints) cancelOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (PurchaseOrder, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := loadOrder(ctx, tx, id, ifMatch, "cancel", cancellable...)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return e.cancelLoaded(ctx, tx, p, o, e.unsourced)
}

// cancellable are the statuses an order is cancelled from.
var cancellable = []string{Draft, PendingApproval, Released}

// cancelLoaded cancels order o, read under its row lock in a cancellable
// status, refusing it while goods are in transit, received or invoiced
// against it; then undo puts back what sourced it: unsourced for a
// buyer's cancellation, nil for an award's withdrawal (T82j), which puts
// its RFQ and requisition back itself.
func (e *Endpoints) cancelLoaded(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o PurchaseOrder,
	undo func(context.Context, pgx.Tx, reqctx.Principal, PurchaseOrder) error) (PurchaseOrder, error) {
	id := o.ID
	if err := inTransit(o, "cancel"); err != nil {
		return PurchaseOrder{}, err
	}
	if o.Status == PendingApproval {
		if err := e.Approvals.Withdraw(ctx, approvals.PurchaseOrder, id, "The purchase order was cancelled."); err != nil {
			return PurchaseOrder{}, err
		}
	}
	received, invoiced := false, false
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM procurement.goods_movement_item WHERE purchase_order_id = $1)`, id).Scan(&received); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: cancel purchase order %s: check receipts: %w", id, err)
	}
	if received {
		return PurchaseOrder{}, problem.Conflict("procurement.order_received", "Goods were received against purchase order "+o.DocumentNumber+"; it cannot be cancelled.")
	}
	if e.Invoices != nil { // callers other than the API may leave it out
		var err error
		if invoiced, err = e.Invoices.HasInvoices(ctx, id); err != nil {
			return PurchaseOrder{}, err
		}
	}
	if invoiced {
		return PurchaseOrder{}, problem.Conflict("procurement.order_invoiced", "Invoices refer to purchase order "+o.DocumentNumber+"; it cannot be cancelled.")
	}
	if err := e.cancelOpenChange(ctx, tx, p, id, "The purchase order was cancelled."); err != nil {
		return PurchaseOrder{}, err
	}
	releasedValue, err := returnConsumption(ctx, tx, p, o)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET status = 'cancelled', release_request_id = NULL, version = version + 1,
		updated_by = $2 WHERE id = $1`, id, p.ID); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: cancel purchase order %s: %w", id, err)
	}
	if undo != nil {
		if err := undo(ctx, tx, p, o); err != nil {
			return PurchaseOrder{}, err
		}
	}
	cancelled, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	return cancelled, e.record(ctx, "procurement.purchase_order.cancel", "procurement.purchase_order", id, map[string]any{"from_status": o.Status},
		event("purchase_order_cancelled", "purchase_order", id, orderEvent(o, map[string]any{"requisition_id": o.RequisitionID,
			"contract_id": o.ContractID, "released_value": releasedValue, "previous_status": o.Status, "status": Cancelled})))
}

// returnConsumption gives a released contract order's value back to the
// contract and returns it for the event, or nil when nothing is returned.
func returnConsumption(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o PurchaseOrder) (any, error) {
	if o.Status != Released || o.ContractID == nil {
		return nil, nil
	}
	value, err := documentTotal(o.Items)
	if err != nil || value == 0 {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.contract_release (tenant_id, contract_id, purchase_order_id, value, released_at, released_by)
		VALUES ($1, $2, $3, $4, clock_timestamp(), $5)`, p.TenantID, *o.ContractID, o.ID, -value, p.ID); err != nil {
		return nil, fmt.Errorf("procurement: cancel purchase order %s: return contract %s consumption: %w", o.ID, *o.ContractID, err)
	}
	return money.EventAmount(value, o.Currency, o.Exponent), nil
}
