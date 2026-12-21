package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// conversionJSON is how a price of 4.99 CAD was converted into francs.
const conversionJSON = `{"currency": "CAD", "exponent": 2, "unit_price": 499, "rate_type": "average", "rate": "0.625", "valid_from": "2026-01-01T00:00:00Z"}`

// TestSalesPriceConversionRules (V274, migration 000613; ADR-0067 As
// built V274): an item of a quotation or a sales order keeps how its price
// was converted as an object, only when its price came from the price
// records; a rejection of an order item's rest and its withdrawal leave
// it as it is, as they leave the price.
func TestSalesPriceConversionRules(t *testing.T) {
	need(t)
	const quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'Q1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'CHF', 3120, 'open', $1, $1)`
	const quotationItem = `INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, price_source, price_conversion) VALUES ($1, $2, 1, 'Valve', 10, 'EA', 312, 1, 3120, gen_random_uuid(), $3, $4::jsonb)`
	const orderItem = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, price_source, price_conversion) VALUES ($1, $2, 1, 'Valve', 3, 'EA', 312, 1, 936, gen_random_uuid(), 'price_list', $3::jsonb)`
	type scene struct{ tenant, doc, delivery uuid.UUID }
	// withdrawn is item 1's rest rejected with its conditions' shares, then
	// the rejection withdrawn, giving them back, and setting too.
	withdrawn := func(s scene, setting string) []stmt {
		r := restScene{tenant: s.tenant, order: s.doc, doc: s.delivery}
		return restDeliveredItem(r, step(restReject, r.order, sharedConditions), step(restCounted, r.order), step(restKept, r.tenant, r.order, 2, `[]`),
			step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, rejection_withdrawn_in_change = 2, rejection_withdrawn_at = now(),
				rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = 'Taken', conditions = $2,
				`+setting+` WHERE sales_order_id = $1 AND item_no = 1`, r.order, pricedConditions))
	}
	ordered := func(s scene, conversion string, more ...stmt) []stmt {
		return append([]stmt{step(restOrder, s.tenant, s.doc), step(orderItem, s.tenant, s.doc, conversion), step(restConfirm, s.doc)}, more...)
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a quotation item's conversion", func(s scene) []stmt {
			return []stmt{step(quotation, s.tenant, s.doc), step(quotationItem, s.tenant, s.doc, "price_list", conversionJSON)}
		}, ""},
		{"a quotation item without one", func(s scene) []stmt {
			return []stmt{step(quotation, s.tenant, s.doc), step(quotationItem, s.tenant, s.doc, "manual", nil)}
		}, ""},
		{"a conversion of an entered price", func(s scene) []stmt {
			return []stmt{step(quotation, s.tenant, s.doc), step(quotationItem, s.tenant, s.doc, "manual", conversionJSON)}
		}, "quotation_item_price_conversion"},
		{"a quotation item's conversion as text", func(s scene) []stmt {
			return []stmt{step(quotation, s.tenant, s.doc), step(quotationItem, s.tenant, s.doc, "price_list", `"CAD"`)}
		}, "quotation_item_price_conversion"},
		{"an order item's conversion", func(s scene) []stmt { return ordered(s, conversionJSON) }, ""},
		{"an order item's conversion as a list", func(s scene) []stmt { return ordered(s, `[]`) }, "sales_order_item_price_conversion"},
		{"a rejection that changes the conversion", func(s scene) []stmt {
			return ordered(s, conversionJSON, step(restDelivery, s.tenant, s.doc, s.delivery), step(restDelivered, s.tenant, s.doc, s.delivery),
				step(restKept, s.tenant, s.doc, 1, `[]`),
				step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 624, rejected_quantity = 1, rejection_reason_code = 'PRICE',
					rejection_reason = 'Price too high', rejected_in_change = 1, price_conversion = NULL WHERE sales_order_id = $1`, s.doc))
		}, "a rejection keeps what is delivered"},
		{"a rejection that keeps the conversion", func(s scene) []stmt {
			return ordered(s, conversionJSON, step(restDelivery, s.tenant, s.doc, s.delivery), step(restDelivered, s.tenant, s.doc, s.delivery),
				step(restKept, s.tenant, s.doc, 1, `[]`),
				step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 624, rejected_quantity = 1, rejection_reason_code = 'PRICE',
					rejection_reason = 'Price too high', rejected_in_change = 1 WHERE sales_order_id = $1`, s.doc))
		}, ""},
		{"a withdrawal that changes the conversion", func(s scene) []stmt { return withdrawn(s, `price_conversion = '`+conversionJSON+`'::jsonb`) }, "a withdrawal gives back"},
		{"a withdrawal that keeps the conversion", func(s scene) []stmt { return withdrawn(s, `price_conversion = price_conversion`) }, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), doc: id(), delivery: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestSalesPriceConversionDown (migration 000613's down): the revert is
// refused, before it changes anything, while an item keeps a converted
// price, whose record's price and rate would go.
func TestSalesPriceConversionDown(t *testing.T) {
	need(t)
	s := restScene{tenant: id(), order: id(), doc: id()}
	downRefused(t, migrationNamed(t, "000613_sales_price_conversion").Down, s.tenant, []stmt{
		step(restOrder, s.tenant, s.order),
		step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
			net_amount, account_id, price_source, price_conversion) VALUES ($1, $2, 1, 'Valve', 3, 'EA', 312, 1, 936, gen_random_uuid(), 'price_list', $3::jsonb)`,
			s.tenant, s.order, conversionJSON),
	}, "price_conversions_kept")
}
