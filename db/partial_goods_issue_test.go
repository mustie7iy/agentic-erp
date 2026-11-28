package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The statements of a partial goods issue of the scene's delivery
// (S2b5, migration 000506).
const (
	partialIssue = `INSERT INTO shipping.outbound_delivery_partial_issue (tenant_id, outbound_delivery_id, issue_no, goods_issue_date, material_document_id,
		material_document_number, currency, created_by) VALUES ($1, $2, $3, '2026-11-20', $4, $5, $6, $1)`
	partialItem = `INSERT INTO shipping.outbound_delivery_partial_issue_item (tenant_id, outbound_delivery_id, issue_no, item_no, quantity, cost_amount)
		VALUES ($1, $2, $3, $4, $5::numeric, $6)`
	partialLine = `INSERT INTO shipping.outbound_delivery_partial_issue_line (tenant_id, outbound_delivery_id, issue_no, line_no, item_no, quantity, batch_id,
		batch_number, serial_numbers) VALUES ($1, $2, $3, $4, 1, '1', $5, $6, $7)`
	partialReversal = `UPDATE shipping.outbound_delivery_partial_issue SET reversal_date = $3, reversal_material_document_id = $4,
		reversal_material_document_number = $5 WHERE outbound_delivery_id = $1 AND issue_no = $2`
)

// partial is partial goods issue no of the scene's delivery by a new
// 601, in EUR.
func (s shippingScene) partial(no int) stmt {
	return step(partialIssue, s.tenant, s.delivery, no, id(), "MD1", "EUR")
}

// partialOf is what partial goods issue no issued of item 1.
func (s shippingScene) partialOf(no int, qty string) stmt {
	return step(partialItem, s.tenant, s.delivery, no, 1, qty, 100)
}

// picked is the scene's delivery with 5 BOX of its item picked.
func (s shippingScene) picked() []stmt {
	return []stmt{s.header("OD1", "created"), s.item(1, 1, "Bracket", "5", "BOX", "5", nil)}
}

// TestPartialGoodsIssueRules (S2b5, migration 000506; ADR-0083 As built
// S2b5): a partial goods issue of a delivery is numbered from 1 to 999
// once, names its 601 once in the tenant, a number of 1 to 40 characters
// and a known currency; its reversal names its day, on or after its own,
// and its 602 with a number of 1 to 40 characters, all or none, and is
// written once, nothing else of the issue changing. Its items take a
// quantity above zero and a cost not below zero of an item the delivery
// has, at most what is picked of it with the earlier issues, while the
// delivery is created; picking again keeps at least what they took. Its
// lines are a goods issue's. Nothing is deleted.
func TestPartialGoodsIssueRules(t *testing.T) {
	need(t)
	doc := id()
	batch, number := uuid.New(), "B1"
	cases := []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"two partial goods issues", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), s.partial(2), s.partialOf(2, "3"))
		}, ""},
		{"issue 0", func(s shippingScene) []stmt { return append(s.picked(), s.partial(0)) }, "outbound_delivery_partial_issue_no_check"},
		{"issue 1000", func(s shippingScene) []stmt { return append(s.picked(), s.partial(1000)) }, "outbound_delivery_partial_issue_no_check"},
		{"an issue twice", func(s shippingScene) []stmt { return append(s.picked(), s.partial(1), s.partial(1)) }, "outbound_delivery_partial_issue_pkey"},
		{"a document twice", func(s shippingScene) []stmt {
			return append(s.picked(), step(partialIssue, s.tenant, s.delivery, 1, doc, "MD1", "EUR"), step(partialIssue, s.tenant, s.delivery, 2, doc, "MD1", "EUR"))
		}, "outbound_delivery_partial_issue_document_once"},
		{"a number of 41 characters", func(s shippingScene) []stmt {
			return append(s.picked(), step(partialIssue, s.tenant, s.delivery, 1, id(), strings.Repeat("M", 41), "EUR"))
		}, "outbound_delivery_partial_issue_document_number_check"},
		{"an empty number", func(s shippingScene) []stmt {
			return append(s.picked(), step(partialIssue, s.tenant, s.delivery, 1, id(), "", "EUR"))
		},
			"outbound_delivery_partial_issue_document_number_check"},
		{"an unknown currency", func(s shippingScene) []stmt {
			return append(s.picked(), step(partialIssue, s.tenant, s.delivery, 1, id(), "MD1", "XXX"))
		},
			"outbound_delivery_partial_issue_currency_fkey"},
		{"a delivery that does not exist", func(s shippingScene) []stmt { return []stmt{s.partial(1)} }, "outbound_delivery_partial_issue_delivery_fkey"},
		{"reversed", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-20", id(), "MD2"))
		}, ""},
		{"reversed before it", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-19", id(), "MD2"))
		}, "outbound_delivery_partial_issue_reversal"},
		{"reversed without a document", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-21", nil, "MD2"))
		}, "outbound_delivery_partial_issue_reversal"},
		{"reversed without a number", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-21", id(), nil))
		}, "outbound_delivery_partial_issue_reversal"},
		{"reversed without a day", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, nil, id(), "MD2"))
		}, "outbound_delivery_partial_issue_reversal"},
		{"a reversal number of 41 characters", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-21", id(), strings.Repeat("M", 41)))
		}, "outbound_delivery_partial_issue_reversal_number_check"},
		{"reversed twice", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialReversal, s.delivery, 1, "2026-11-21", id(), "MD2"),
				step(partialReversal, s.delivery, 1, "2026-11-22", id(), "MD3"))
		}, "written once, its reversal once"},
		{"its day changed", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(`UPDATE shipping.outbound_delivery_partial_issue SET goods_issue_date = '2026-11-21'`))
		}, "permission denied"},
		{"deleted", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(`DELETE FROM shipping.outbound_delivery_partial_issue`))
		}, "permission denied"},
		{"an item of no quantity", func(s shippingScene) []stmt { return append(s.picked(), s.partial(1), s.partialOf(1, "0")) },
			"outbound_delivery_partial_issue_item_quantity_check"},
		{"a cost below zero", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialItem, s.tenant, s.delivery, 1, 1, "1", -1))
		}, "outbound_delivery_partial_issue_item_cost_check"},
		{"an item of an issue that does not exist", func(s shippingScene) []stmt { return append(s.picked(), s.partialOf(1, "1")) },
			"outbound_delivery_partial_issue_item_issue_fkey"},
		{"an item the delivery lacks", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialItem, s.tenant, s.delivery, 1, 2, "1", 100))
		}, "outbound_delivery_partial_issue_item_item_fkey"},
		{"more than is picked", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "3"), s.partial(2), s.partialOf(2, "3"))
		}, "has less picked than its partial goods issues took"},
		{"of a delivery goods-issued", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(shippingIssue, s.delivery, s.document), s.partialOf(1, "1"))
		}, "so it takes no partial goods issue"},
		{"picked below what it took", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "3"),
				step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 2 WHERE outbound_delivery_id = $1`, s.delivery))
		}, "has less picked than its partial goods issues took"},
		{"picked down to what it took", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "3"),
				step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 3 WHERE outbound_delivery_id = $1`, s.delivery))
		}, ""},
		{"an item changed", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(`UPDATE shipping.outbound_delivery_partial_issue_item SET quantity = 2`))
		}, "permission denied"},
		{"a line of a batch", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, batch, number, nil))
		}, ""},
		{"a line of an item the issue lacks", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), step(partialLine, s.tenant, s.delivery, 1, 1, batch, number, nil))
		}, "outbound_delivery_partial_issue_line_item_fkey"},
		{"line 201", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 201, batch, number, nil))
		}, "outbound_delivery_partial_issue_line_no_check"},
		{"a line without its batch's number", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, batch, nil, []string{"G1"}))
		}, "outbound_delivery_partial_issue_line_batch"},
		{"a line of neither", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, nil, nil, nil))
		}, "outbound_delivery_partial_issue_line_tracked"},
		{"a line of no serial numbers", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, nil, nil, []string{}))
		}, "outbound_delivery_partial_issue_line_serial_numbers"},
		{"a line deleted", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, batch, number, nil),
				step(`DELETE FROM shipping.outbound_delivery_partial_issue_line`))
		}, "permission denied"},
		{"a goods-issued delivery's version moved alone", func(s shippingScene) []stmt {
			return append(s.issued(), step(`UPDATE shipping.outbound_delivery SET version = version + 1 WHERE id = $1`, s.delivery))
		}, ""},
		{"a goods-issued delivery's version moved with its document", func(s shippingScene) []stmt {
			return append(s.issued(), step(`UPDATE shipping.outbound_delivery SET version = version + 1, material_document_number = 'MD9' WHERE id = $1`,
				s.delivery))
		}, "its goods issue is posted, so it changes no more"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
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
	t.Run("another tenant's partial goods issue", func(t *testing.T) {
		s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			return all(tx, append(s.picked(), step(partialIssue, id(), s.delivery, 1, id(), "MD1", "EUR"))...)
		})
		failsWith(t, err, "row-level security")
	})
}

// TestPartialGoodsIssueAsOwner (S2b5, migration 000506): past the grants,
// as the owner, a partial goods issue is not deleted and changes but for
// its reversal, once; its items and lines are insert-only.
func TestPartialGoodsIssueAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	batch := uuid.New()
	for name, c := range map[string]struct{ change, want string }{
		"an issue changed":           {`UPDATE shipping.outbound_delivery_partial_issue SET goods_issue_date = '2026-11-21' WHERE outbound_delivery_id = $1`, "written once, its reversal once"},
		"an issue deleted":           {`DELETE FROM shipping.outbound_delivery_partial_issue WHERE outbound_delivery_id = $1`, "written once, its reversal once"},
		"an item changed":            {`UPDATE shipping.outbound_delivery_partial_issue_item SET quantity = 2 WHERE outbound_delivery_id = $1`, "insert-only"},
		"an item deleted":            {`DELETE FROM shipping.outbound_delivery_partial_issue_item WHERE outbound_delivery_id = $1`, "insert-only"},
		"a line changed":             {`UPDATE shipping.outbound_delivery_partial_issue_line SET quantity = 2 WHERE outbound_delivery_id = $1`, "insert-only"},
		"a line deleted":             {`DELETE FROM shipping.outbound_delivery_partial_issue_line WHERE outbound_delivery_id = $1`, "insert-only"},
		"a reversed issue's changed": {`UPDATE shipping.outbound_delivery_partial_issue SET reversal_date = '2026-11-22' WHERE outbound_delivery_id = $1`, "written once, its reversal once"},
	} {
		t.Run(name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
				t.Fatal(err)
			}
			seed := append(s.picked(), s.partial(1), s.partialOf(1, "1"), step(partialLine, s.tenant, s.delivery, 1, 1, batch, "B1", nil))
			if strings.HasPrefix(name, "a reversed") {
				seed = append(seed, step(partialReversal, s.delivery, 1, "2026-11-21", id(), "MD2"))
			}
			if err := all(tx, seed...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, c.change, s.delivery), c.want)
		})
	}
}

// TestDeliveryOncePerDocument (S2b5, migration 000506): a goods issue's
// sales delivery is one per material document, so an outbound delivery's
// partial goods issues each deliver once: two of one outbound delivery by
// two documents are kept, two by one document are refused.
func TestDeliveryOncePerDocument(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 100, 1, 100, gen_random_uuid())`
	const confirm = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`
	const delivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, outbound_delivery_id, outbound_delivery_number,
		material_document_id, material_document_number, created_by) VALUES ($1, gen_random_uuid(), $2, $3, '2026-03-14', $4, 'OD1', $5, 'MD1', $1)`
	for name, c := range map[string]struct {
		second bool // the second by a document of its own
		want   string
	}{
		"two documents": {true, ""},
		"one document":  {false, "delivery_material_document_once"},
	} {
		t.Run(name, func(t *testing.T) {
			tenant, order, outbound, doc := id(), id(), id(), id()
			other := doc
			if c.second {
				other = id()
			}
			err := asApp(t, tenant, func(tx pgx.Tx) error {
				return all(tx, step(header, tenant, order), step(item, tenant, order), step(confirm, order), step(delivery, tenant, order, 1, outbound, doc),
					step(delivery, tenant, order, 2, outbound, other))
			})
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

// TestPartialGoodsIssueDownRefused (S2b5, migration 000506): the down
// refuses, rather than drops, partial goods issues (06 §6.4: a down
// migration loses no data), reading every tenant's rows: a migrating role
// held to row-level security fails it rather than finding none.
func TestPartialGoodsIssueDownRefused(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if err := all(tx, append(s.picked(), s.partial(1), step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000506_partial_goods_issue").Down
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "partial goods issues of outbound deliveries exist")
}
