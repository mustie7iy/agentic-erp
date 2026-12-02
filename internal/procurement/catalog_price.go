package procurement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func init() {
	problem.RegisterConstraint("catalog_item_price_overlap", func() *problem.Problem {
		return problem.Conflict("procurement.catalog_price_overlap",
			"The catalog item already has a price valid from this day or a later one: a new price starts after the last one, which it ends the day before.")
	})
}

// CatalogPrice is one period of a catalog item's price (T84e, ADR-0071
// As built T84e): UnitPrice, minor units of the item's currency per its
// price unit, valid from ValidFrom to ValidTo, both days included. The
// price the item was loaded with has no ValidFrom (valid since the item
// was loaded); the last period has no ValidTo (valid until a later price
// starts). The periods of an item follow one another without a gap and
// never overlap (catalog_item_price_overlap, 000542).
type CatalogPrice struct {
	ValidFrom *time.Time
	ValidTo   *time.Time
	UnitPrice money.Minor
}

// covers reports whether day is in the period.
func (p CatalogPrice) covers(day time.Time) bool {
	return (p.ValidFrom == nil || !day.Before(*p.ValidFrom)) && (p.ValidTo == nil || !day.After(*p.ValidTo))
}

// on is the item priced on day: UnitPrice and PricedOn are the price of
// the period that covers it. Every day has one, since the loaded price
// covers every day before the later ones and the last is open-ended, so
// none is broken data.
func (c CatalogItem) on(day time.Time) (CatalogItem, error) {
	for _, p := range c.Prices {
		if p.covers(day) {
			c.UnitPrice, c.PricedOn = p.UnitPrice, day
			return c, nil
		}
	}
	return CatalogItem{}, fmt.Errorf("procurement: catalog item %s has no price valid on %s", c.ID, day.Format(time.DateOnly))
}

// withPrices loads the price periods of items, each item's in the order
// they are valid in, and prices each on the company's day: the items are
// of one legal entity, whose day is read once (none for no items, so an
// empty search reads no company).
func (e *Endpoints) withPrices(ctx context.Context, tx pgx.Tx, items []CatalogItem) ([]CatalogItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, c := range items {
		ids[i] = c.ID
	}
	rows, _ := tx.Query(ctx, `SELECT catalog_item_id, valid_from, valid_to, unit_price FROM procurement.catalog_item_price
		WHERE catalog_item_id = ANY($1) ORDER BY catalog_item_id, valid_from NULLS FIRST`, ids)
	prices := map[uuid.UUID][]CatalogPrice{}
	var item uuid.UUID
	var p CatalogPrice
	if _, err := pgx.ForEachRow(rows, []any{&item, &p.ValidFrom, &p.ValidTo, &p.UnitPrice}, func() error {
		prices[item] = append(prices[item], p)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("procurement: prices of %d catalog items: %w", len(ids), err)
	}
	today, _, err := e.todayOf(ctx, items[0].LegalEntityID)
	if err != nil {
		return nil, err
	}
	out := make([]CatalogItem, len(items))
	for i, c := range items {
		c.Prices = prices[c.ID]
		if out[i], err = c.on(today); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// NewCatalogPrice is the input of addCatalogPrice: Price is a decimal
// amount of Currency, the item's, per the item's price unit, valid from
// ValidFrom.
type NewCatalogPrice struct {
	ValidFrom time.Time
	Price     string
	Currency  string
}

// addCatalogPrice gives an active catalog item a price valid from a day
// (T84e): a day after the company's day, never the day itself or an
// earlier one, so no price already valid is changed and a requisition
// already raised, dated on the company's day or before it, keeps its
// price when its items are sent again. The open period, the last, is ended the day before; a period
// already starting on that day or later is refused by the database
// (catalog_item_price_overlap: a price starts after the last one), so
// the periods stay without gap or overlap. The price is in the item's
// currency, for its price unit, as a loaded item's is checked, and an
// item priced by a contract item keeps that item's price (T84c). The item
// is locked, so two prices added at once are taken one after the other,
// and its version raised.
func (e *Endpoints) addCatalogPrice(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in NewCatalogPrice) (CatalogItem, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CatalogItem{}, err
	}
	c, err := e.getCatalogItem(ctx, tx, id, true)
	if err != nil {
		return CatalogItem{}, err
	}
	if err := ifMatch(c.Version); err != nil {
		return CatalogItem{}, err
	}
	price, err := newCatalogPrice(ctx, tx, c, in)
	if err != nil {
		return CatalogItem{}, err
	}
	before, err := c.on(in.ValidFrom)
	if err != nil {
		return CatalogItem{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.catalog_item_price SET valid_to = $2::date - 1
		WHERE catalog_item_id = $1 AND valid_to IS NULL AND (valid_from IS NULL OR valid_from < $2)`, id, in.ValidFrom); err != nil {
		return CatalogItem{}, fmt.Errorf("procurement: end the price of catalog item %s before %s: %w", id, in.ValidFrom.Format(time.DateOnly), err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.catalog_item_price (tenant_id, id, catalog_item_id, valid_from, unit_price, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)`, p.TenantID, uuid.Must(uuid.NewV7()), id, in.ValidFrom, price, p.ID); err != nil {
		return CatalogItem{}, fmt.Errorf("procurement: price catalog item %s from %s: %w", id, in.ValidFrom.Format(time.DateOnly), err)
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.catalog_item SET version = version + 1, updated_by = $2 WHERE id = $1`, id, p.ID); err != nil {
		return CatalogItem{}, fmt.Errorf("procurement: price catalog item %s: %w", id, err)
	}
	after, err := e.getCatalogItem(ctx, tx, id, false)
	if err != nil {
		return CatalogItem{}, err
	}
	return after, e.catalogPriced(ctx, after, in.ValidFrom, price, before.UnitPrice)
}

// newCatalogPrice checks a new price of item c: an active item, a day
// after the company's day (c is priced on it), a positive amount in the
// item's currency and, for an item a contract item prices, that item's
// price per the item's price unit, checked as on loading
// (catalogContractItem: the contract still active, T84c).
func newCatalogPrice(ctx context.Context, tx pgx.Tx, c CatalogItem, in NewCatalogPrice) (money.Minor, error) {
	if c.Status != Active {
		return 0, statusConflict("catalog item", c.Status, "adding a price", Active)
	}
	if !in.ValidFrom.After(c.PricedOn) {
		return 0, problem.Invalid("procurement.invalid_validity", "valid_from",
			"a day after the company's day "+c.PricedOn.Format(time.DateOnly)+": a price already valid, and a requisition raised on it, is not changed")
	}
	price, err := amount(in.Price, in.Currency, c.Currency, c.Exponent, "unit_price", true)
	if err != nil {
		return 0, err
	}
	loaded := NewCatalogItem{SupplierID: c.SupplierID, ItemKey: c.ItemKey, Unit: c.Unit, Currency: c.Currency, PriceUnit: c.PriceUnit,
		ContractID: c.ContractID, ContractItemNo: c.ContractItemNo}
	return price, catalogContractItem(ctx, tx, loaded, c.LegalEntityID, price, c.Exponent)
}

// catalogPriced records a price added to catalog item c from day from,
// with the price valid on that day before it (ADR-0011: old and new), and
// publishes CatalogItemChanged, its status unchanged.
func (e *Endpoints) catalogPriced(ctx context.Context, c CatalogItem, from time.Time, price, before money.Minor) error {
	return e.catalogChanged(ctx, c, "price", &c.Status, map[string]any{"valid_from": from.Format(time.DateOnly),
		"unit_price": money.EventAmount(price, c.Currency, c.Exponent), "unit_price_before": money.EventAmount(before, c.Currency, c.Exponent)})
}

// eventPrices is an item's price periods as CatalogItemChanged carries
// them.
func eventPrices(c CatalogItem) []map[string]any {
	out := make([]map[string]any, len(c.Prices))
	for i, p := range c.Prices {
		out[i] = map[string]any{"valid_from": date(p.ValidFrom), "valid_to": date(p.ValidTo), "unit_price": money.EventAmount(p.UnitPrice, c.Currency, c.Exponent)}
	}
	return out
}
