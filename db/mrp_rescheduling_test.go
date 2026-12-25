package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// tolerantPlan is the scene's plan with the push-out tolerance in days
// (nil for none; V462, migration 000686).
func (s mrpScene) tolerantPlan(days any) stmt {
	return step(`INSERT INTO mrp.material_plan (tenant_id, id, legal_entity_id, plant_id, material_id, mrp_type, reorder_point, account_id,
			push_out_tolerance_days, created_by, updated_by)
		VALUES ($1, $2, gen_random_uuid(), $3, $4, 'reorder_point', 50, gen_random_uuid(), $5, $1, $1)`, s.tenant, s.plan, s.plant, s.material, days)
}

// tolerantLine is a line of the scene's run, nothing short, with the
// tolerance it proposed by (nil for none).
func (s mrpScene) tolerantLine(days any) stmt {
	return step(`INSERT INTO mrp.run_line (tenant_id, run_id, material_id, uom_code, reorder_point, demand, stock, receipts, shortage,
			push_out_tolerance_days) VALUES ($1, $2, $3, 'EA', 50, 40, 100, 30, 0, $4)`, s.tenant, s.run, s.material, days)
}

// reschedule is a rescheduling proposal of the scene's line.
type reschedule struct {
	no                int
	action, kind      string
	document          uuid.UUID
	number            string
	item              any
	quantity          string
	present, proposed string
	requirement       string
}

// forward is proposal 1 of the scene's line: purchase order PO1's item
// 10, 30 due 15 December 2026, brought forward to the 1st for sales
// orders.
func forward() reschedule {
	return reschedule{no: 1, action: "bring_forward", kind: "purchase_order", document: id(), number: "PO1", item: 10, quantity: "30",
		present: "2026-12-15", proposed: "2026-12-01", requirement: "sales_order"}
}

func (s mrpScene) reschedule(r reschedule) stmt {
	return step(`INSERT INTO mrp.run_line_reschedule (tenant_id, run_id, material_id, proposal_no, action, receipt_kind, document_id, document_number,
			item_no, quantity, present_date, proposed_date, requirement_kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11::date, $12::date, $13)`, s.tenant, s.run, s.material, r.no, r.action, r.kind,
		r.document, r.number, r.item, r.quantity, r.present, r.proposed, r.requirement)
}

// TestMRPRescheduling (V462, migration 000686; ADR-0084 As built V462):
// a plan's and a run line's push-out tolerance is 1 to 999 days or none;
// a rescheduling proposal is one of a run's line, numbered from 1, a
// known action for a known kind of document with its number, a purchase
// order's with its item and a requisition's without, of a positive
// quantity, brought forward to an earlier day or pushed out to a later
// one for a known kind of requirement, once per document and item; as
// the application it is neither changed nor deleted.
func TestMRPRescheduling(t *testing.T) {
	need(t)
	with := func(change func(r *reschedule)) func(s mrpScene) []stmt {
		return func(s mrpScene) []stmt {
			r := forward()
			change(&r)
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(r)}
		}
	}
	cases := []struct {
		name string
		run  func(s mrpScene) []stmt
		want string // empty: allowed
	}{
		{"a plan without a tolerance", func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(nil)} }, ""},
		{"a plan of one day", func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(1)} }, ""},
		{"a plan of 999 days", func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(999)} }, ""},
		{"a plan of no days", func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(0)} }, "material_plan_push_out_tolerance_days_check"},
		{"a plan of 1000 days", func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(1000)} }, "material_plan_push_out_tolerance_days_check"},
		{"a line of 999 days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.tolerantLine(999)} }, ""},
		{"a line of no days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.tolerantLine(0)} }, "run_line_push_out_tolerance_days_check"},
		{"a line of 1000 days", func(s mrpScene) []stmt { return []stmt{s.queued(), s.tolerantLine(1000)} }, "run_line_push_out_tolerance_days_check"},
		{"an order's item brought forward", with(func(*reschedule) {}), ""},
		{"an order's item pushed out", with(func(r *reschedule) { r.action, r.proposed = "push_out", "2026-12-20" }), ""},
		{"a requisition brought forward", with(func(r *reschedule) { r.kind, r.item = "requisition", nil }), ""},
		{"each kind of requirement", func(s mrpScene) []stmt {
			out := []stmt{s.queued(), s.tolerantLine(nil)}
			for i, kind := range []string{"sales_order", "intercompany_order", "stock_transport_order", "sop_plan", "stock"} {
				r := forward()
				r.no, r.requirement = i+1, kind
				out = append(out, s.reschedule(r))
			}
			return out
		}, ""},
		{"of no line", func(s mrpScene) []stmt { return []stmt{s.queued(), s.reschedule(forward())} }, "run_line_reschedule_line_fkey"},
		{"numbered 0", with(func(r *reschedule) { r.no = 0 }), "run_line_reschedule_no_check"},
		{"an unknown action", with(func(r *reschedule) { r.action = "cancel" }), "run_line_reschedule_action_check"},
		{"an unknown kind of document", with(func(r *reschedule) { r.kind, r.item = "stock_transport_order", nil }), "run_line_reschedule_receipt_kind_check"},
		{"without a document number", with(func(r *reschedule) { r.number = "" }), "run_line_reschedule_document_number_check"},
		{"an order without an item", with(func(r *reschedule) { r.item = nil }), "run_line_reschedule_item"},
		{"an order's item 0", with(func(r *reschedule) { r.item = 0 }), "run_line_reschedule_item"},
		{"a requisition's item", with(func(r *reschedule) { r.kind = "requisition" }), "run_line_reschedule_item"},
		{"of nothing", with(func(r *reschedule) { r.quantity = "0" }), "run_line_reschedule_quantity_check"},
		{"brought forward to a later day", with(func(r *reschedule) { r.proposed = "2026-12-20" }), "run_line_reschedule_dates"},
		{"brought forward to its day", with(func(r *reschedule) { r.proposed = r.present }), "run_line_reschedule_dates"},
		{"pushed out to an earlier day", with(func(r *reschedule) { r.action = "push_out" }), "run_line_reschedule_dates"},
		{"pushed out to its day", with(func(r *reschedule) { r.action, r.proposed = "push_out", r.present }), "run_line_reschedule_dates"},
		{"an unknown kind of requirement", with(func(r *reschedule) { r.requirement = "forecast" }), "run_line_reschedule_requirement_kind_check"},
		{"a number twice", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(forward()), s.reschedule(forward())}
		}, "run_line_reschedule_pkey"},
		{"an order's item twice", func(s mrpScene) []stmt {
			a, b := forward(), forward()
			b.no, b.document = 2, a.document
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(a), s.reschedule(b)}
		}, "run_line_reschedule_once"},
		{"a requisition twice", func(s mrpScene) []stmt {
			a, b := forward(), forward()
			a.kind, a.item, b.kind, b.item = "requisition", nil, "requisition", nil
			b.no, b.document = 2, a.document
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(a), s.reschedule(b)}
		}, "run_line_reschedule_once"},
		{"an order's two items", func(s mrpScene) []stmt {
			a, b := forward(), forward()
			b.no, b.document, b.item = 2, a.document, 20
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(a), s.reschedule(b)}
		}, ""},
		{"changed", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(forward()), step(`UPDATE mrp.run_line_reschedule SET quantity = 40`)}
		}, "permission denied"},
		{"deleted", func(s mrpScene) []stmt {
			return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(forward()), step(`DELETE FROM mrp.run_line_reschedule`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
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

// TestMRPReschedulingAsOwner (migration 000686): past the grants, as the
// owner, a rescheduling proposal is neither changed nor deleted.
func TestMRPReschedulingAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
	for name, st := range map[string]stmt{
		"changed": step(`UPDATE mrp.run_line_reschedule SET quantity = 40 WHERE run_id = $1`, s.run),
		"deleted": step(`DELETE FROM mrp.run_line_reschedule WHERE run_id = $1`, s.run),
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
				t.Fatal(err)
			}
			if err := all(tx, s.queued(), s.tolerantLine(nil), s.reschedule(forward())); err != nil {
				t.Fatal(err)
			}
			failsWith(t, all(tx, st), "insert-only")
		})
	}
}

// TestMRPReschedulingDownRefused (migration 000686): the down refuses,
// rather than drops, what the previous version cannot hold: a plan's or
// a line's push-out tolerance, and a rescheduling proposal (06 §6.4).
func TestMRPReschedulingDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000686_mrp_rescheduling").Down
	for name, rows := range map[string]func(s mrpScene) []stmt{
		"a plan's tolerance": func(s mrpScene) []stmt { return []stmt{s.tolerantPlan(7)} },
		"a line's tolerance": func(s mrpScene) []stmt { return []stmt{s.queued(), s.tolerantLine(7)} },
		"a proposal":         func(s mrpScene) []stmt { return []stmt{s.queued(), s.tolerantLine(nil), s.reschedule(forward())} },
	} {
		t.Run(name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
			downRefused(t, down, s.tenant, rows(s), "push-out tolerances or rescheduling proposals exist")
		})
	}
}
