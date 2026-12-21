package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A return receipt reversed (V432, migrations 000597 and 000598; ADR-0083
// As built V432).

const receiptReversal = `INSERT INTO sales.return_receipt_reversal (tenant_id, receipt_id, returns_order_id, reversal_date, material_document_id,
	material_document_number, created_by) VALUES ($1, $2, $3, $4, $5, $6, $1)`

// reversal is the scene's receipt reversed on the day by the 654 doc
// numbered number, nil for none.
func (s deliveryScene) reversal(receipt uuid.UUID, day string, doc *uuid.UUID, number *string) stmt {
	return step(receiptReversal, s.tenant, receipt, s.returns, day, doc, number)
}

// unposted is a third receipt of the scene's returns order, of 1 of its
// item 2, which posted nothing into stock.
func (s deliveryScene) unposted(receipt uuid.UUID) []stmt {
	return []stmt{step(returnStockReceipt, s.tenant, receipt, s.returns, 3), step(returnStockReceiptItem, s.tenant, receipt, s.returns, 2)}
}

// TestReturnReceiptsReversed: a return receipt is reversed once, of its
// own returns order, on or after its day, naming a 654 exactly when it
// posted into stock, each 654 once; the reversal is never changed or
// deleted, not even by the table's owner, and a receipt reversed no
// longer counts against the delivery it named (000597's version of
// 000596's trigger).
func TestReturnReceiptsReversed(t *testing.T) {
	need(t)
	doc, other, number := id(), id(), "MD9"
	cases := []struct {
		name string
		run  func(s deliveryScene) []stmt
		want string // empty: allowed
	}{
		{"a receipt into stock with its 654", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number))
		}, ""},
		{"a receipt of no stock item with none", func(s deliveryScene) []stmt {
			return s.issued(append(s.unposted(other), s.reversal(other, "2026-03-23", nil, nil))...)
		}, ""},
		{"a receipt into stock with none", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", nil, nil))
		}, "a 654 exactly for a receipt posted into stock"},
		{"a receipt of no stock item with a 654", func(s deliveryScene) []stmt {
			return s.issued(append(s.unposted(other), s.reversal(other, "2026-03-23", &doc, &number))...)
		}, "a 654 exactly for a receipt posted into stock"},
		{"before its receipt", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-21", &doc, &number))
		}, "dated before its receipt"},
		{"twice", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), s.reversal(s.receipt, "2026-03-22", &other, &number))
		}, "return_receipt_reversal_pkey"},
		{"one 654 for two receipts", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), s.reversal(s.second, "2026-03-22", &doc, &number))
		}, "return_receipt_reversal_document_once"},
		{"a number without its 654", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", nil, &number))
		}, "return_receipt_reversal_document"},
		{"of another returns order", func(s deliveryScene) []stmt {
			return s.issued(step(receiptReversal, s.tenant, s.receipt, id(), "2026-03-22", doc, number))
		}, "return_receipt_reversal_receipt_fkey"},
		{"a number too long", func(s deliveryScene) []stmt {
			long := strings.Repeat("9", 41)
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &long))
		}, "return_receipt_reversal_material_document_number_check"},
		{"its delivery named again after it", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.second), s.reversal(s.receipt, "2026-03-22", &doc, &number), s.names(s.second, 1, s.second))
		}, ""},
		{"its delivery named again before it", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.second), s.names(s.second, 1, s.second))
		}, "take back no more than it delivered"},
		{"changed", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), step(`UPDATE sales.return_receipt_reversal SET reversal_date = '2026-03-23'`))
		}, "permission denied"},
		{"deleted", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), step(`DELETE FROM sales.return_receipt_reversal`))
		}, "permission denied"},
		{"changed by the table's owner", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE sales.return_receipt_reversal SET reversal_date = '2026-03-23'`))
		}, "is insert-only"},
		{"deleted by the table's owner", func(s deliveryScene) []stmt {
			return s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number), step(`SET LOCAL ROLE erp_owner`), step(`DELETE FROM sales.return_receipt_reversal`))
		}, "is insert-only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newDeliveryScene()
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

// TestReturnReceiptReversalTakesItsQuantities: a receipt of 1 of each of
// the returns order's two items, reversed, leaves the other receipt's 1
// of item 1 received and none of item 2, and moves the returns order's
// version once.
func TestReturnReceiptReversalTakesItsQuantities(t *testing.T) {
	need(t)
	s := newDeliveryScene()
	doc, number := id(), "MD9"
	var received string
	var moved int
	err := asApp(t, s.tenant, func(tx pgx.Tx) error {
		if err := all(tx, s.issued()...); err != nil {
			return err
		}
		var before int
		if err := tx.QueryRow(context.Background(), `SELECT version FROM sales.returns_order WHERE id = $1`, s.returns).Scan(&before); err != nil {
			return err
		}
		if err := all(tx, s.reversal(s.receipt, "2026-03-22", &doc, &number)); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), `SELECT string_agg(trim_scale(received_quantity)::text, ' ' ORDER BY item_no),
				(SELECT version FROM sales.returns_order WHERE id = $1) - $2
			FROM sales.returns_order_item WHERE returns_order_id = $1`, s.returns, before).Scan(&received, &moved)
	})
	if err != nil {
		t.Fatal(err)
	}
	if received != "1 0" || moved != 1 {
		t.Errorf("after the reversal: got %q received and the version moved %d, want \"1 0\" and 1", received, moved)
	}
}

// TestReturnReceiptReversalDownRefused: 000597's down migration refuses
// to drop the reversals of return receipts (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestReturnReceiptReversalDownRefused(t *testing.T) {
	need(t)
	s := newDeliveryScene()
	doc, number := id(), "MD9"
	downRefused(t, migrationNamed(t, "000597_return_receipt_reversal").Down, s.tenant, s.issued(s.reversal(s.receipt, "2026-03-22", &doc, &number)),
		"return receipts reversed exist")
}
