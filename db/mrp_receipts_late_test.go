package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// mrpLateLine is a line of the scene's run, 40 short with 30 received
// and its requisition, reporting the receipts due late.
const mrpLateLine = `INSERT INTO mrp.run_line (tenant_id, run_id, material_id, uom_code, reorder_point, demand, stock, receipts, shortage, requisition_id,
		requisition_number, lot_size, proposed, lots, receipts_late)
	VALUES ($1, $2, $3, 'EA', 0, 70, 0, 30, $4::numeric, $5, $6, 'lot_for_lot', $4::numeric, $7, $8::numeric)`

func (s mrpScene) lateLine(shortage string, late any) stmt {
	var req, number, lots any
	if shortage != "0" {
		req, number, lots = s.requisition, "PR1", 1
	}
	return step(mrpLateLine, s.tenant, s.run, s.material, shortage, req, number, lots, late)
}

// TestMRPReceiptsLate (migration 000511; ADR-0084 As built, dated
// receipts): a run line reports the receipts due late as more than zero,
// no more than its receipts and only with a shortage, or not at all.
func TestMRPReceiptsLate(t *testing.T) {
	need(t)
	cases := []struct {
		name, shortage string
		late           any
		want           string // empty: allowed
	}{
		{"none late", "40", nil, ""},
		{"some late", "40", "20", ""},
		{"all late", "40", "30", ""},
		{"none late, no shortage", "0", nil, ""},
		{"zero late", "40", "0", "run_line_receipts_late"},
		{"more late than received", "40", "30.000001", "run_line_receipts_late"},
		{"late without a shortage", "0", "20", "run_line_receipts_late"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, s.queued(), s.lateLine(c.shortage, c.late)) })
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

// TestMRPReceiptsLateDownRefused (migration 000511): the down refuses,
// rather than drops, a line reporting receipts due late, which the
// previous version cannot hold (06 §6.4).
func TestMRPReceiptsLateDownRefused(t *testing.T) {
	need(t)
	s := mrpScene{tenant: id(), plan: id(), plant: id(), material: id(), run: id(), requisition: id()}
	downRefused(t, migrationNamed(t, "000511_mrp_receipts_late").Down, s.tenant, []stmt{s.queued(), s.lateLine("40", "20")},
		"run lines report receipts due late")
}
