package db

import (
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The scene of the rejected rest's conditions: item 1 is 3 EA at 100,
// priced at 120 less 20, of which 2 are delivered. Its rest rejected
// keeps round(100 × 2 ÷ 3) = 67, and of each condition 2/3: 80 and
// -13.33…, which the largest remainder takes to -13.
const (
	restOrder = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1)`
	restItem = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, price_source, conditions) VALUES ($1, $2, 1, 'Bracket', 3, 'EA', 40, 1, 100, gen_random_uuid(), 'price_list', $3)`
	restConfirm  = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1 WHERE id = $1`
	restDelivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by)
		VALUES ($1, $3, $2, 1, '2026-03-14', $1)`
	restDelivered = `INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity) VALUES ($1, $3, $2, 1, 2)`
	restKept      = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, 3, 100, 67, 'none', 'none', $4, $1)`
	restCounted = `UPDATE sales.sales_order SET changes = changes + 1, version = version + 1 WHERE id = $1`
	restReject  = `UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1, rejection_reason_code = 'PRICE',
		rejection_reason = 'Price too high', rejected_in_change = 1, conditions = $2 WHERE sales_order_id = $1 AND item_no = 1`
	restWithdraw = `UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, rejection_withdrawn_in_change = 2, rejection_withdrawn_at = now(),
		rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = 'Taken', conditions = $2
		WHERE sales_order_id = $1 AND item_no = 1`
	// pricedConditions are item 1's conditions as priced; sharedConditions
	// what of them its delivered 2 keep.
	pricedConditions = `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": 120},
		{"condition_type": "K007", "name": "Discount", "kind": "discount_percent", "percent": "16.67", "amount": -20}]`
	sharedConditions = `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": 80},
		{"condition_type": "K007", "name": "Discount", "kind": "discount_percent", "percent": "16.67", "amount": -13}]`
	// restEntry is change 1's entry for item 1 as the previous version
	// keeps it, without the conditions before.
	restEntry = `{"item_no": 1, "change": "rejected", "unit": "EA", "quantity_before": "3", "quantity_after": "2", "unit_price_before": 40,
		"unit_price_after": 40, "price_unit_before": 1, "price_unit_after": 1, "net_amount_before": 100, "net_amount_after": 67,
		"rejection_reason_code": "PRICE", "rejection_reason": "Price too high"}`
)

// restEntries is change 1's entries for item 1: restEntry, with
// conditions_before when it is not empty.
func restEntries(before string) string {
	if before == "" {
		return `[` + restEntry + `]`
	}
	return `[` + restEntry[:len(restEntry)-1] + `, "conditions_before": ` + before + `}]`
}

type restScene struct{ tenant, order, doc uuid.UUID }

// restDeliveredItem is the order with item 1 priced and 2 of it delivered,
// and change 1 kept with the rejection's entry, its conditions as priced
// kept, then more.
func restDeliveredItem(s restScene, more ...stmt) []stmt {
	return restKeptWith(s, pricedConditions, more...)
}

// restKeptWith is restDeliveredItem with the entry's conditions_before
// those given, none for "".
func restKeptWith(s restScene, before string, more ...stmt) []stmt {
	return append([]stmt{step(restOrder, s.tenant, s.order), step(restItem, s.tenant, s.order, pricedConditions), step(restConfirm, s.order),
		step(restDelivery, s.tenant, s.order, s.doc), step(restDelivered, s.tenant, s.order, s.doc),
		step(restKept, s.tenant, s.order, 1, restEntries(before))}, more...)
}

// TestSalesOrderItemRejectedRestConditions (migration 000612; ADR-0067,
// As built, the rejected rest's conditions): a rejection keeps of each of
// the item's conditions, the same in the same order with only its
// amount changed, its share of what is delivered, each within a minor
// unit of its exact share, adding up to the net value kept, or, as the
// previous version wrote, the conditions as they are; a withdrawal gives
// back the conditions the rejection's change kept as priced, or keeps
// them as they are; the rules hold for the tables' owner too.
func TestSalesOrderItemRejectedRestConditions(t *testing.T) {
	need(t)
	conditions := func(price, discount int, percent string) string {
		return `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": ` + strconv.Itoa(price) + `},
			{"condition_type": "K007", "name": "Discount", "kind": "discount_percent", "percent": "` + percent + `", "amount": ` + strconv.Itoa(discount) + `}]`
	}
	rejects := func(s restScene, kept string) stmt { return step(restReject, s.order, kept) }
	rejected := func(s restScene, more ...stmt) []stmt {
		return restDeliveredItem(s, append([]stmt{rejects(s, sharedConditions), step(restCounted, s.order), step(restKept, s.tenant, s.order, 2, `[]`)},
			more...)...)
	}
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(s restScene) []stmt
		want string // empty: allowed
	}{
		{"the rest rejected with the conditions' shares", func(s restScene) []stmt { return restDeliveredItem(s, rejects(s, sharedConditions)) }, ""},
		{"the conditions left as priced, the entry keeping them before", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, pricedConditions))
		}, "a rejection keeps what is delivered"},
		{"the conditions left as priced, the entry as the previous version keeps it", func(s restScene) []stmt {
			return restKeptWith(s, "", rejects(s, pricedConditions))
		}, ""},
		{"the shares, the entry as the previous version keeps it", func(s restScene) []stmt {
			return restKeptWith(s, "", rejects(s, sharedConditions))
		}, "a rejection keeps what is delivered"},
		{"the entry's conditions before not the item's", func(s restScene) []stmt {
			return restKeptWith(s, conditions(120, -20, "10"), rejects(s, sharedConditions))
		}, "a rejection keeps what is delivered"},
		{"shares not adding up to the net value", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, conditions(80, -14, "16.67")))
		}, "a rejection keeps what is delivered"},
		{"a share a minor unit off its exact share", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, conditions(81, -14, "16.67")))
		}, "a rejection keeps what is delivered"},
		{"a share a minor unit off, by the tables' owner", func(s restScene) []stmt {
			return restDeliveredItem(s, owner, rejects(s, conditions(81, -14, "16.67")))
		}, "a rejection keeps what is delivered"},
		{"a share of no amount", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": 80},
				{"condition_type": "K007", "name": "Discount", "kind": "discount_percent", "percent": "16.67"}]`))
		}, "a rejection keeps what is delivered"},
		{"a share of a fraction of a minor unit", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": 80.4},
				{"condition_type": "K007", "name": "Discount", "kind": "discount_percent", "percent": "16.67", "amount": -13.4}]`))
		}, "a rejection keeps what is delivered"},
		{"a condition's rate changed", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, conditions(80, -13, "10")))
		}, "a rejection keeps what is delivered"},
		{"a condition dropped", func(s restScene) []stmt {
			return restDeliveredItem(s, rejects(s, `[{"condition_type": "PR00", "name": "Price", "kind": "price", "unit_price": 40, "price_unit": 1, "amount": 67}]`))
		}, "a rejection keeps what is delivered"},
		{"the conditions given back by the withdrawal", func(s restScene) []stmt {
			return rejected(s, step(restWithdraw, s.order, pricedConditions))
		}, ""},
		{"the shares kept by the withdrawal", func(s restScene) []stmt {
			return rejected(s, step(restWithdraw, s.order, sharedConditions))
		}, "a withdrawal gives back the quantity and net value"},
		{"the conditions as they are, a rejection the previous version made", func(s restScene) []stmt {
			return restKeptWith(s, "", rejects(s, pricedConditions), step(restCounted, s.order), step(restKept, s.tenant, s.order, 2, `[]`),
				step(restWithdraw, s.order, pricedConditions))
		}, ""},
		{"other conditions given by the withdrawal", func(s restScene) []stmt {
			return rejected(s, step(restWithdraw, s.order, conditions(120, -20, "10")))
		}, "a withdrawal gives back the quantity and net value"},
		{"other conditions given by the withdrawal, by the tables' owner", func(s restScene) []stmt {
			return rejected(s, owner, step(restWithdraw, s.order, conditions(120, -20, "10")))
		}, "a withdrawal gives back the quantity and net value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := restScene{tenant: id(), order: id(), doc: id()}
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

// TestSalesOrderItemRejectedRestConditionsDown (migration 000612's down):
// the revert is refused, before it changes anything, while an item's rest
// is rejected with its conditions shared and the rejection stands: the
// previous version's withdrawal would give back the net value with only
// the shares. (That a withdrawn or an older rejection lets it pass is not
// asserted: the guard reads every tenant's rows, and the shared test
// database keeps other packages' standing rejections.)
func TestSalesOrderItemRejectedRestConditionsDown(t *testing.T) {
	need(t)
	s := restScene{tenant: id(), order: id(), doc: id()}
	downRefused(t, migrationNamed(t, "000612_sales_rejected_rest_conditions").Down, s.tenant,
		restDeliveredItem(s, step(restReject, s.order, sharedConditions)), "reverting would lose what a withdrawal gives back")
}
