package procurement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
)

// The reference prices of a bid comparison (ADR-0069 As built T82i):
// beside each RFQ item of a material, the material's last purchase price
// in the RFQ's legal entity and its best contract price there, each
// quoted price set against them in percent. They are read with the
// comparison and stored nowhere, and change nothing in its ranking: the
// award stays a person's decision on the quotations alone.

// Read permissions of the documents the references come from, as their
// own reads require them: the comparison shows a reference only to a
// caller who could read the document it is taken from.
const (
	orderReadPermission    = "procurement.order.read"
	contractReadPermission = "procurement.contract.read"
)

// LastPurchase is a material's last purchase price in a legal entity:
// its item on the order of the latest order date, in the order's
// currency and unit.
type LastPurchase struct {
	OrderID        uuid.UUID
	OrderNumber    string
	ItemNo         int32
	OrderDate      time.Time
	SupplierID     uuid.UUID
	SupplierNumber string
	SupplierName   string
	Currency       string
	Exponent       int
	UnitPrice      money.Minor
	PriceUnit      int32
	Unit           string
}

// ContractPrice is a material's best contract price in a legal entity:
// the contract item with the lowest price per unit, in the RFQ's currency
// and the RFQ item's unit.
type ContractPrice struct {
	ContractID     uuid.UUID
	ContractNumber string
	ItemNo         int32
	SupplierID     uuid.UUID
	SupplierNumber string
	SupplierName   string
	UnitPrice      money.Minor
	PriceUnit      int32
	ValidFrom      time.Time
	ValidTo        time.Time
}

// References are the reference prices of an RFQ's items, by RFQ item
// number. LastShown and ContractShown say whether the caller may read
// them, and so whether they were looked for.
type References struct {
	LastShown, ContractShown bool
	Last                     map[int32]LastPurchase
	Contract                 map[int32]ContractPrice
}

// materialUnit is a material in a unit of measure: contract prices are
// compared only in the RFQ item's own unit.
type materialUnit struct {
	material uuid.UUID
	unit     string
}

// lastPurchases reads the last purchase price of each material in legal
// entity le up to day asOf: of the items of the material on the entity's
// released or closed orders, the one on the latest order date, then the
// order created last, then the first item. Draft and waiting orders are
// not purchases yet, cancelled ones never were, and an intercompany stock
// transport order's price is a transfer price between companies, not one
// paid to a supplier.
func lastPurchases(ctx context.Context, tx pgx.Tx, le uuid.UUID, materials []uuid.UUID, asOf time.Time) (map[uuid.UUID]LastPurchase, error) {
	rows, _ := tx.Query(ctx, `SELECT DISTINCT ON (i.material_id) i.material_id, o.id, o.document_number, i.item_no, o.order_date, o.supplier_id,
			o.currency, cu.exponent, i.unit_price, i.price_unit, i.uom_code
		FROM procurement.purchase_order_item i
		JOIN procurement.purchase_order o ON o.tenant_id = i.tenant_id AND o.id = i.purchase_order_id
		JOIN ref.currency cu ON cu.code = o.currency
		WHERE i.material_id = ANY($2) AND NOT i.is_removed AND o.legal_entity_id = $1 AND o.status IN ('released', 'closed')
			AND o.supplying_plant_id IS NULL AND o.order_date <= $3
		ORDER BY i.material_id, o.order_date DESC, o.created_at DESC, o.id DESC, i.item_no`, le, materials, asOf)
	out := map[uuid.UUID]LastPurchase{}
	var material uuid.UUID
	var l LastPurchase
	_, err := pgx.ForEachRow(rows, []any{&material, &l.OrderID, &l.OrderNumber, &l.ItemNo, &l.OrderDate, &l.SupplierID, &l.Currency, &l.Exponent,
		&l.UnitPrice, &l.PriceUnit, &l.Unit}, func() error {
		out[material] = l
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("procurement: read the last purchase prices of legal entity %s: %w", le, err)
	}
	return out, nil
}

// contractPrices reads the best contract price of each material and unit
// in legal entity le on day asOf: of the items of the material in that
// unit on the entity's active contracts and scheduling agreements of any
// supplier in the currency, valid that day (those contractUsable lets an
// order in the currency use), the one with the lowest price per unit,
// then the lowest contract number and item number. A contract in another
// currency or unit is not compared: no rate or unit conversion is applied.
func contractPrices(ctx context.Context, tx pgx.Tx, le uuid.UUID, materials []uuid.UUID, currency string, asOf time.Time) (map[materialUnit]ContractPrice, error) {
	rows, _ := tx.Query(ctx, `SELECT DISTINCT ON (ci.material_id, ci.uom_code) ci.material_id, ci.uom_code, c.id, c.document_number, ci.item_no,
			c.supplier_id, ci.unit_price, ci.price_unit, c.valid_from, c.valid_to
		FROM procurement.contract_item ci
		JOIN procurement.contract c ON c.tenant_id = ci.tenant_id AND c.id = ci.contract_id
		WHERE ci.material_id = ANY($2) AND NOT ci.is_removed AND c.legal_entity_id = $1 AND c.status = 'active' AND c.currency = $3
			AND c.valid_from <= $4 AND c.valid_to >= $4
		ORDER BY ci.material_id, ci.uom_code, ci.unit_price::numeric / ci.price_unit, c.document_number, ci.item_no`, le, materials, currency, asOf)
	out := map[materialUnit]ContractPrice{}
	var key materialUnit
	var c ContractPrice
	_, err := pgx.ForEachRow(rows, []any{&key.material, &key.unit, &c.ContractID, &c.ContractNumber, &c.ItemNo, &c.SupplierID, &c.UnitPrice,
		&c.PriceUnit, &c.ValidFrom, &c.ValidTo}, func() error {
		out[key] = c
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("procurement: read the contract prices of legal entity %s: %w", le, err)
	}
	return out, nil
}

// materialsOf are the distinct materials of an RFQ's items, in item order.
func materialsOf(r RFQ) []uuid.UUID {
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, it := range r.Items {
		if it.MaterialID != nil && !seen[*it.MaterialID] {
			seen[*it.MaterialID] = true
			out = append(out, *it.MaterialID)
		}
	}
	return out
}

// mayRead reports whether the caller may read the documents each kind of
// reference comes from (authz.MayUse: held and not barred).
func mayRead(ctx context.Context) (orders, contracts bool, err error) {
	if orders, err = authz.MayUse(ctx, orderReadPermission); err != nil {
		return false, false, fmt.Errorf("procurement: may the caller read purchase orders: %w", err)
	}
	if contracts, err = authz.MayUse(ctx, contractReadPermission); err != nil {
		return false, false, fmt.Errorf("procurement: may the caller read contracts: %w", err)
	}
	return orders, contracts, nil
}

// references reads the reference prices of RFQ r's items on day asOf, each
// kind only for a caller who may read the documents it comes from, and
// names their suppliers. An RFQ without a material item reads nothing.
func (e *Endpoints) references(ctx context.Context, tx pgx.Tx, r RFQ, asOf time.Time) (References, error) {
	out := References{Last: map[int32]LastPurchase{}, Contract: map[int32]ContractPrice{}}
	var err error
	if out.LastShown, out.ContractShown, err = mayRead(ctx); err != nil {
		return References{}, err
	}
	materials := materialsOf(r)
	if len(materials) == 0 {
		return out, nil
	}
	last, contracts := map[uuid.UUID]LastPurchase{}, map[materialUnit]ContractPrice{}
	if out.LastShown {
		if last, err = lastPurchases(ctx, tx, r.LegalEntityID, materials, asOf); err != nil {
			return References{}, err
		}
	}
	if out.ContractShown {
		if contracts, err = contractPrices(ctx, tx, r.LegalEntityID, materials, r.Currency, asOf); err != nil {
			return References{}, err
		}
	}
	for _, it := range r.Items {
		if it.MaterialID == nil {
			continue
		}
		if l, ok := last[*it.MaterialID]; ok {
			out.Last[it.No] = l
		}
		if c, ok := contracts[materialUnit{*it.MaterialID, it.Unit}]; ok {
			out.Contract[it.No] = c
		}
	}
	if err := e.nameReferences(ctx, &out); err != nil {
		return References{}, err
	}
	return out, nil
}

// nameReferences gives the references' suppliers their numbers and names,
// as the comparison names the suppliers it invites.
func (e *Endpoints) nameReferences(ctx context.Context, refs *References) error {
	var ids []uuid.UUID
	for _, l := range refs.Last {
		ids = append(ids, l.SupplierID)
	}
	for _, c := range refs.Contract {
		ids = append(ids, c.SupplierID)
	}
	named, err := idref.Resolve(ctx, e.Partners.Names, ids, supplierRef)
	if err != nil {
		return fmt.Errorf("procurement: name the suppliers of reference prices: %w", err)
	}
	for no, l := range refs.Last {
		l.SupplierNumber, l.SupplierName = named[l.SupplierID].Number, named[l.SupplierID].Name
		refs.Last[no] = l
	}
	for no, c := range refs.Contract {
		c.SupplierNumber, c.SupplierName = named[c.SupplierID].Number, named[c.SupplierID].Name
		refs.Contract[no] = c
	}
	return nil
}

// lastDifference is how far quoted price it (in the quotation's currency
// and the RFQ item's unit) is above the item's last purchase price, in percent; none
// without one, where its currency or unit differs (nothing is converted)
// and where it is zero (a percent of nothing has no value).
func (refs References) lastDifference(currency string, it Item) (string, bool) {
	l, ok := refs.Last[it.No]
	if !ok || l.Currency != currency || l.Unit != it.Unit || l.UnitPrice <= 0 {
		return "", false
	}
	return money.PriceDifferencePercent(it.UnitPrice, int64(it.PriceUnit), l.UnitPrice, int64(l.PriceUnit)), true
}

// contractDifference is how far quoted price it, in currency, is above
// the item's best contract price, in percent; none without one and for a
// quotation in another currency than the RFQ's, rfq. A contract price is
// in the RFQ's currency and the item's unit, and above zero
// (contract_item's check), by how it was read.
func (refs References) contractDifference(rfq, currency string, it Item) (string, bool) {
	c, ok := refs.Contract[it.No]
	if !ok || currency != rfq {
		return "", false
	}
	return money.PriceDifferencePercent(it.UnitPrice, int64(it.PriceUnit), c.UnitPrice, int64(c.PriceUnit)), true
}
