package procurement

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
)

// The reference prices of a bid comparison (ADR-0069 As built T82i):
// beside each RFQ item of a material, the material's last purchase price
// in the RFQ's legal entity and its best contract price there, each
// quoted price set against them in percent. They are read with the
// comparison and stored nowhere, and change nothing in its ranking: the
// award stays a person's decision on the quotations alone. Since T82l a
// reference in another unit of measure of the material or another
// currency is converted to the RFQ item's unit (the material's units) and
// the company's currency (the comparison's rate, average on its day), and
// one that cannot be is shown as it is, with the reason.

// Read permissions of the documents the references come from, as their
// own reads require them: the comparison shows a reference only to a
// caller who could read the document it is taken from.
const (
	orderReadPermission    = "procurement.order.read"
	contractReadPermission = "procurement.contract.read"
)

// The reasons a reference price is shown without its conversion (T82l).
const (
	NoUnitConversion = "no_unit_conversion" // its unit and the RFQ item's are not both units of the material
	NoExchangeRate   = "no_exchange_rate"   // its currency has no rate into the company's on the comparison's day
)

// RefPrice is a reference price as its document has it: in Currency, of
// Exponent digits, per PriceUnit of Unit.
type RefPrice struct {
	Currency  string
	Exponent  int
	UnitPrice money.Minor
	PriceUnit int32
	Unit      string
}

// Converted is a reference price in the RFQ item's unit and the company's
// currency (T82l): UnitPrice per the reference's price unit of the RFQ
// item's unit, rounded once, at Rate (the company's own currency at 1).
// Reason, when set, says why it is not converted; perUnit and company
// are the price of one RFQ item unit, exactly, in major units of the
// reference's currency and of the company's, for the differences.
type Converted struct {
	UnitPrice money.Minor
	Rate      ledger.Conversion
	Reason    string
	perUnit   *big.Rat // nil: NoUnitConversion
	company   *big.Rat // nil: not converted
}

// LastPurchase is a material's last purchase price in a legal entity:
// its item on the order of the latest order date, in the order's
// currency and unit, and converted.
type LastPurchase struct {
	OrderID        uuid.UUID
	OrderNumber    string
	ItemNo         int32
	OrderDate      time.Time
	SupplierID     uuid.UUID
	SupplierNumber string
	SupplierName   string
	RefPrice
	Conv Converted
}

// ContractPrice is a material's best contract price in a legal entity:
// the contract item with the lowest price of one RFQ item unit in the
// company's currency, in the contract's currency and unit, and converted.
type ContractPrice struct {
	ContractID     uuid.UUID
	ContractNumber string
	ItemNo         int32
	SupplierID     uuid.UUID
	SupplierNumber string
	SupplierName   string
	ValidFrom      time.Time
	ValidTo        time.Time
	RefPrice
	Conv Converted
}

// References are the reference prices of an RFQ's items, by RFQ item
// number. LastShown and ContractShown say whether the caller may read
// them, and so whether they were looked for.
type References struct {
	LastShown, ContractShown bool
	Last                     map[int32]LastPurchase
	Contract                 map[int32]ContractPrice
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

// contractPrices reads the contract prices of each material in legal
// entity le on day asOf: the items of the material on the entity's
// active contracts and scheduling agreements of any supplier, in any
// currency and unit, valid that day (those contractUsable lets an order
// use), by contract number and item number; bestContract picks one.
func contractPrices(ctx context.Context, tx pgx.Tx, le uuid.UUID, materials []uuid.UUID, asOf time.Time) (map[uuid.UUID][]ContractPrice, error) {
	rows, _ := tx.Query(ctx, `SELECT ci.material_id, c.id, c.document_number, ci.item_no, c.supplier_id, c.currency, cu.exponent, ci.unit_price,
			ci.price_unit, ci.uom_code, c.valid_from, c.valid_to
		FROM procurement.contract_item ci
		JOIN procurement.contract c ON c.tenant_id = ci.tenant_id AND c.id = ci.contract_id
		JOIN ref.currency cu ON cu.code = c.currency
		WHERE ci.material_id = ANY($2) AND NOT ci.is_removed AND c.legal_entity_id = $1 AND c.status = 'active'
			AND c.valid_from <= $3 AND c.valid_to >= $3
		ORDER BY ci.material_id, c.document_number, ci.item_no`, le, materials, asOf)
	out := map[uuid.UUID][]ContractPrice{}
	var material uuid.UUID
	var c ContractPrice
	_, err := pgx.ForEachRow(rows, []any{&material, &c.ContractID, &c.ContractNumber, &c.ItemNo, &c.SupplierID, &c.Currency, &c.Exponent,
		&c.UnitPrice, &c.PriceUnit, &c.Unit, &c.ValidFrom, &c.ValidTo}, func() error {
		out[material] = append(out[material], c)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("procurement: read the contract prices of legal entity %s: %w", le, err)
	}
	return out, nil
}

// unitFactor is how many of unit `from` one `to` of material m is (1 for
// the same unit); ok = false when either is not a unit of m.
func unitFactor(m materials.Material, from, to string) (*big.Rat, bool) {
	if from == to {
		return big.NewRat(1, 1), true
	}
	ft, err := m.Factor(to)
	if err != nil { // materials.ErrUnknownUnit, its only error: shown as NoUnitConversion
		return nil, false
	}
	ff, err := m.Factor(from)
	if err != nil { // as above
		return nil, false
	}
	return ft.Quo(ft, ff), true
}

// convert is reference price p of material m in RFQ unit `unit` and, by f,
// in the company's currency: per one unit exactly, and per its price unit
// rounded once (ledger.Conversion's rounding, half away from zero).
func (p RefPrice) convert(m materials.Material, unit string, f fx) (Converted, error) {
	factor, ok := unitFactor(m, p.Unit, unit)
	if !ok {
		return Converted{Reason: NoUnitConversion}, nil
	}
	per := new(big.Rat).Mul(money.Rat(p.UnitPrice, p.Exponent), factor)
	out := Converted{perUnit: per.Quo(per, big.NewRat(int64(p.PriceUnit), 1))}
	rate, ok := f.conversion(p.Currency)
	if !ok {
		out.Reason = NoExchangeRate
		return out, nil
	}
	v, err := rate.Exact(p.UnitPrice)
	if err != nil {
		return Converted{}, err
	}
	v.Mul(v, factor)
	if out.UnitPrice, err = money.Round(v, f.Exponent); err != nil {
		return Converted{}, fmt.Errorf("procurement: convert a reference price into %s: %w", f.Currency, err)
	}
	out.Rate, out.company = rate, v.Quo(v, big.NewRat(int64(p.PriceUnit), 1))
	return out, nil
}

// bestContract is the contract price of RFQ item it among candidates: the
// lowest price of one RFQ item unit in the company's currency, the first
// by contract and item number among equals; when none converts, the
// lowest in the RFQ's currency, rfq, and the item's unit (T82i's rule),
// shown unconverted; none when neither is there.
func bestContract(candidates []ContractPrice, m materials.Material, it Item, rfq string, f fx) (ContractPrice, bool, error) {
	var best, same *ContractPrice
	for i := range candidates {
		c := &candidates[i]
		var err error
		if c.Conv, err = c.convert(m, it.Unit, f); err != nil {
			return ContractPrice{}, false, fmt.Errorf("procurement: contract %s item %d: %w", c.ContractNumber, c.ItemNo, err)
		}
		if c.Conv.company != nil && (best == nil || c.Conv.company.Cmp(best.Conv.company) < 0) {
			best = c
		}
		if c.Currency == rfq && c.Unit == it.Unit && (same == nil || c.Conv.perUnit.Cmp(same.Conv.perUnit) < 0) {
			same = c
		}
	}
	switch {
	case best != nil:
		return *best, true, nil
	case same != nil:
		return *same, true, nil
	}
	return ContractPrice{}, false, nil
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

// references reads the reference prices of RFQ r's items on day asOf,
// each kind only for a caller who may read the documents it comes from,
// converts them by f, to which it adds their currencies' rates, and names
// their suppliers. An RFQ without a material item, or a caller who may
// read neither kind, reads nothing.
func (e *Endpoints) references(ctx context.Context, tx pgx.Tx, r RFQ, asOf time.Time, f *fx) (References, error) {
	out := References{Last: map[int32]LastPurchase{}, Contract: map[int32]ContractPrice{}}
	var err error
	if out.LastShown, out.ContractShown, err = mayRead(ctx); err != nil {
		return References{}, err
	}
	ids := materialsOf(r)
	if len(ids) == 0 || !out.LastShown && !out.ContractShown {
		return out, nil
	}
	last, contracts := map[uuid.UUID]LastPurchase{}, map[uuid.UUID][]ContractPrice{}
	if out.LastShown {
		if last, err = lastPurchases(ctx, tx, r.LegalEntityID, ids, asOf); err != nil {
			return References{}, err
		}
	}
	if out.ContractShown {
		if contracts, err = contractPrices(ctx, tx, r.LegalEntityID, ids, asOf); err != nil {
			return References{}, err
		}
	}
	if err := e.addRates(ctx, f, refCurrencies(last, contracts), asOf); err != nil {
		return References{}, err
	}
	ms, err := e.Materials.Materials(ctx, ids)
	if err != nil {
		return References{}, fmt.Errorf("procurement: the materials of RFQ %s: %w", r.ID, err)
	}
	if err := out.convert(r, last, contracts, ms, *f); err != nil {
		return References{}, fmt.Errorf("procurement: the reference prices of RFQ %s: %w", r.ID, err)
	}
	if err := e.nameReferences(ctx, &out); err != nil {
		return References{}, err
	}
	return out, nil
}

// refCurrencies are the currencies of the references read, each once.
func refCurrencies(last map[uuid.UUID]LastPurchase, contracts map[uuid.UUID][]ContractPrice) []string {
	var out []string
	for _, l := range last {
		out = append(out, l.Currency)
	}
	for _, cs := range contracts {
		for _, c := range cs {
			out = append(out, c.Currency)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// convert sets each material item of RFQ r its last purchase price and
// best contract price, converted by f into the item's unit and the
// company's currency.
func (refs *References) convert(r RFQ, last map[uuid.UUID]LastPurchase, contracts map[uuid.UUID][]ContractPrice, ms map[uuid.UUID]materials.Material, f fx) error {
	for _, it := range r.Items {
		if it.MaterialID == nil {
			continue
		}
		m := ms[*it.MaterialID]
		if l, ok := last[*it.MaterialID]; ok {
			var err error
			if l.Conv, err = l.convert(m, it.Unit, f); err != nil {
				return fmt.Errorf("purchase order %s item %d: %w", l.OrderNumber, l.ItemNo, err)
			}
			refs.Last[it.No] = l
		}
		c, ok, err := bestContract(slices.Clone(contracts[*it.MaterialID]), m, it, r.Currency, f)
		if err != nil {
			return err
		}
		if ok {
			refs.Contract[it.No] = c
		}
	}
	return nil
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

// difference is how far quoted price it, of row's quotation, is above
// reference price p converted to conv, in percent, both per one RFQ item
// unit; none where the reference has no conversion to the item's unit,
// where its price is zero (a percent of nothing has no value) and where
// the two are in different currencies and either has no rate into the
// company's. In the same currency they are set against each other as
// they are, without a rate.
func difference(row Compared, i int, p RefPrice, conv Converted) (string, bool) {
	q, it := row.Quotation, row.Priced[i]
	switch {
	case conv.perUnit == nil || p.UnitPrice <= 0:
		return "", false
	case p.Currency == q.Currency:
		own := money.Rat(it.UnitPrice, q.Exponent)
		return money.DifferencePercent(own.Quo(own, big.NewRat(int64(it.PriceUnit), 1)), conv.perUnit), true
	case conv.company == nil || row.Rate == nil:
		return "", false
	}
	return money.DifferencePercent(row.PerUnit[i], conv.company), true
}

// lastDifference is row's i-th price against its item's last purchase
// price (difference); none without one.
func (refs References) lastDifference(row Compared, i int) (string, bool) {
	l, ok := refs.Last[row.Priced[i].No]
	if !ok {
		return "", false
	}
	return difference(row, i, l.RefPrice, l.Conv)
}

// contractDifference is row's i-th price against its item's best contract
// price (difference); none without one.
func (refs References) contractDifference(row Compared, i int) (string, bool) {
	c, ok := refs.Contract[row.Priced[i].No]
	if !ok {
		return "", false
	}
	return difference(row, i, c.RefPrice, c.Conv)
}
