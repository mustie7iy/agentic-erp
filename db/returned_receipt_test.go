package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// namingMove inserts a goods movement of type mt on item 1 of po of the
// quantity, reversing of when set, its item naming the goods receipt
// item receipt, no (either nil for none), and sets *id to it.
func (f fixture) namingMove(id *uuid.UUID, po uuid.UUID, mt string, of *uuid.UUID, quantity string, receipt *uuid.UUID, no *int32) func(tx pgx.Tx) error {
	return func(tx pgx.Tx) error {
		*id = uuid.Must(uuid.NewV7())
		var reason *string
		if mt == "122" {
			reason = new("Damaged")
		}
		if err := exec(tx, `INSERT INTO procurement.goods_movement (tenant_id, id, document_number, legal_entity_id, movement_type, document_date,
			posting_date, reversal_of_id, reason, posted_by) VALUES ($1,$2,$3,$4,$5,'2026-08-05','2026-08-05',$6,$7,$8)`,
			f.tenant, *id, id.String()[24:], f.entity, mt, of, reason, f.actor); err != nil {
			return err
		}
		return exec(tx, `INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity, uom_code,
			receipt_movement_id, receipt_item_no) VALUES ($1,$2,1,$3,1,$4,'EA',$5,$6)`, f.tenant, *id, po, quantity, receipt, no)
	}
}

// TestReturnsNameTheirReceipt (V376, migrations 000594 and 000595): a
// return (122) or its reversal (123) names an item of a goods receipt
// (101) of its own order item, both columns or neither, and the items
// naming it take back between nothing and what it received.
func TestReturnsNameTheirReceipt(t *testing.T) {
	need(t)
	price := int64(250)
	one, nine := int32(1), int32(9)
	// scene is a released order of 10 EA with receipts of 5 and 4, the
	// first named by the cases.
	scene := func(t *testing.T) (fixture, uuid.UUID, uuid.UUID) {
		t.Helper()
		f := newFixture(t)
		var po, first, second uuid.UUID
		mustApp(t, f.tenant, func(tx pgx.Tx) (err error) {
			if po, err = f.order(tx, &price); err != nil {
				return err
			}
			return exec(tx, `UPDATE procurement.purchase_order SET status = 'released', version = version + 1 WHERE id = $1`, po)
		})
		mustApp(t, f.tenant, f.move(&first, po, "101", nil, nil, "5"))
		mustApp(t, f.tenant, f.move(&second, po, "101", nil, nil, "4"))
		return f, po, first
	}
	for _, c := range []struct {
		name string
		run  func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error
		want string // empty: allowed
	}{
		{"a return naming it", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-5", &gr, &one)}
		}, ""},
		{"its reversal naming it", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret, rev uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-4", &gr, &one), f.namingMove(&rev, po, "123", &ret, "4", &gr, &one)}
		}, ""},
		{"a return of more than it received", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-6", &gr, &one)}
		}, "take back between nothing and what it received"},
		{"two returns of more than it received", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret, more uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-3", &gr, &one), f.namingMove(&more, po, "122", nil, "-3", &gr, &one)}
		}, "take back between nothing and what it received"},
		{"a reversal giving back more than went back", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret, rev uuid.UUID
			return []func(pgx.Tx) error{f.move(&ret, po, "122", nil, new("Damaged"), "-4"), f.namingMove(&rev, po, "123", &ret, "4", &gr, &one)}
		}, "take back between nothing and what it received"},
		{"a receipt naming it", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var rec uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&rec, po, "101", nil, "1", &gr, &one)}
		}, "names a goods receipt of its own purchase order item"},
		{"a return naming a return", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret, other uuid.UUID
			return []func(pgx.Tx) error{f.move(&ret, po, "122", nil, new("Damaged"), "-1"), f.namingMove(&other, po, "122", nil, "-1", &ret, &one)}
		}, "names a goods receipt of its own purchase order item"},
		{"a return naming another order item's receipt", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var other uuid.UUID
			var ret uuid.UUID
			return []func(pgx.Tx) error{func(tx pgx.Tx) error {
				o, err := f.order(tx, &price)
				if err != nil {
					return err
				}
				if err := exec(tx, `UPDATE procurement.purchase_order SET status = 'released', version = version + 1 WHERE id = $1`, o); err != nil {
					return err
				}
				if err := f.move(&other, o, "101", nil, nil, "5")(tx); err != nil {
					return err
				}
				return f.namingMove(&ret, po, "122", nil, "-1", &other, &one)(tx)
			}}
		}, "names a goods receipt of its own purchase order item"},
		{"a receipt without its item", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-1", &gr, nil)}
		}, "goods_movement_item_receipt_pair"},
		{"an item without its receipt", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-1", nil, &one)}
		}, "goods_movement_item_receipt_pair"},
		{"an item the receipt does not have", func(f fixture, po, gr uuid.UUID) []func(pgx.Tx) error {
			var ret uuid.UUID
			return []func(pgx.Tx) error{f.namingMove(&ret, po, "122", nil, "-1", &gr, &nine)}
		}, "goods_movement_item_receipt_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, po, gr := scene(t)
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				for _, s := range c.run(f, po, gr) {
					if err := s(tx); err != nil {
						return err
					}
				}
				return nil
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

// TestReturnsNameTheirReceiptDownRefused: 000594's down migration refuses
// to drop the goods receipt a return names (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestReturnsNameTheirReceiptDownRefused(t *testing.T) {
	need(t)
	tenant, gm, ret := id(), id(), id()
	downRefused(t, migrationNamed(t, "000594_returns_name_their_receipt").Down, tenant, []stmt{step(`SET LOCAL session_replication_role = replica`),
		step(`INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity, uom_code,
			receipt_movement_id, receipt_item_no) VALUES ($1, $2, 1, $1, 1, -1, 'EA', $3, 1)`, tenant, ret, gm),
		step(`SET LOCAL session_replication_role = origin`)}, "returns to the supplier name their goods receipts")
}
