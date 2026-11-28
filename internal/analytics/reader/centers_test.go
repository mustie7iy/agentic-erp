package reader

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// taxLine is a gl_lines row as the extractor wrote it with the tax columns
// and before the centers' (batch 95).
type taxLine struct {
	TenantID        uuid.UUID    `parquet:"tenant_id,uuid"`
	DocumentID      uuid.UUID    `parquet:"document_id,uuid"`
	LineNo          int32        `parquet:"line_no"`
	LedgerID        uuid.UUID    `parquet:"ledger_id,uuid"`
	Company         string       `parquet:"company"`
	PostingDate     int32        `parquet:"posting_date,date"`
	Account         string       `parquet:"account"`
	DocumentType    string       `parquet:"document_type"`
	Vendor          *string      `parquet:"vendor,optional"`
	AmountMinor     money.Minor  `parquet:"amount_minor"`
	Currency        string       `parquet:"currency"`
	Exponent        int32        `parquet:"exponent"`
	PostedXID       uint64       `parquet:"posted_xid"`
	TaxJurisdiction *string      `parquet:"tax_jurisdiction,optional"`
	TaxBaseMinor    *money.Minor `parquet:"tax_base_minor,optional"`
}

// TestCenterColumns: the journal's lines are grouped and filtered by their
// cost center, profit center and segment, a line without one under none.
// A file written before the columns existed does not bind, so the store
// answers from the database until the extractor has written the journal
// again (ADR-0044 As built T56i1).
func TestCenterColumns(t *testing.T) {
	e := setup(t)
	cc, pc, seg := "1100", "PC-MTL", "CA"
	cost, sale := line(e.a, "1000", "2026-04-02", "610000", nil, 300), line(e.a, "1000", "2026-04-03", "400000", nil, -1000)
	cost.CostCenter, cost.ProfitCenter, cost.Segment = &cc, &pc, &seg
	sale.ProfitCenter, sale.Segment = &pc, &seg
	newer := encode(t, []glLine{cost, sale})
	m := e.manifs[e.a]
	gl := m.Datasets["gl_lines"]
	gl.Files = append(gl.Files, e.put(part(e.a, "gl_lines", "2026-04", newer), newer))
	m.Datasets["gl_lines"] = gl
	e.keys[e.a] = e.publish(e.a, m)
	// The tenant's other lines, adding up to 157 (1.57 EUR), carry no center.
	for name, c := range map[string]struct {
		plan Plan
		want map[string]money.Minor
	}{
		"by cost center": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"cost_center"}},
			map[string]money.Minor{"|EUR": -843, "1100|EUR": 300}},
		"by profit center and segment": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"profit_center", "segment"}},
			map[string]money.Minor{"||EUR": 157, "PC-MTL|CA|EUR": -700}},
		"of the cost center": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "cost_center", Op: "in", Values: []string{cc}}}},
			map[string]money.Minor{"|EUR": 300}},
		"not of the segment": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "segment", Op: "not_in", Values: []string{seg}}}},
			map[string]money.Minor{"|EUR": 157}},
		// Whether a line carries a center, null being none (T56i3).
		"assigned to a cost center": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "cost_center_assigned", Op: "in", Values: []string{"true"}}}},
			map[string]money.Minor{"|EUR": 300}},
		"assigned to no cost center": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "cost_center_assigned", Op: "in", Values: []string{"false"}}}},
			map[string]money.Minor{"|EUR": -843}},
		"assigned to a profit center": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "profit_center_assigned", Op: "in", Values: []string{"true"}}}},
			map[string]money.Minor{"|EUR": -700}},
	} {
		t.Run(name, func(t *testing.T) { wantSums(t, e.query(e.request(e.a, c.plan)), c.want) })
	}
	t.Run("a file written before them", func(t *testing.T) {
		older := encode(t, []taxLine{{TenantID: e.b, DocumentID: uuid.New(), LineNo: 1, Company: "1000", PostingDate: day("2026-05-01"),
			Account: "400000", DocumentType: "SA", AmountMinor: -5, Currency: "EUR", Exponent: 2, PostedXID: 7}})
		m := e.manifs[e.b]
		gl := m.Datasets["gl_lines"]
		gl.Files = append(gl.Files, e.put(part(e.b, "gl_lines", "2026-05", older), older))
		m.Datasets["gl_lines"] = gl
		byCenter := Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"cost_center"}}
		_, err := e.r.Query(context.Background(), Request{TenantID: e.b, ManifestKey: e.publish(e.b, m), Scope: everything, Plan: byCenter})
		if err == nil || !strings.Contains(err.Error(), `"cost_center"`) {
			t.Errorf("query: got %v, want the view not bound for the missing cost_center, so the store answers from the database", err)
		}
	})
}

// The centers' snapshots as the extractor writes them (T56i2).
type (
	costCenterRow struct {
		TenantID       uuid.UUID `parquet:"tenant_id,uuid"`
		Company        string    `parquet:"company"`
		CostCenter     string    `parquet:"cost_center"`
		CostCenterName string    `parquet:"cost_center_name"`
		CostCenterNode *string   `parquet:"cost_center_node,optional"`
	}
	profitCenterRow struct {
		TenantID         uuid.UUID `parquet:"tenant_id,uuid"`
		ProfitCenter     string    `parquet:"profit_center"`
		ProfitCenterName string    `parquet:"profit_center_name"`
		ProfitCenterNode *string   `parquet:"profit_center_node,optional"`
	}
	segmentRow struct {
		TenantID    uuid.UUID `parquet:"tenant_id,uuid"`
		Segment     string    `parquet:"segment"`
		SegmentName string    `parquet:"segment_name"`
	}
)

// TestCenterSnapshots: a journal line takes its cost center's name and
// node by its company and the center's code, so two companies' centers of
// one code keep their own; its profit center's and segment's by code; a
// line without a center is under none. A scope of one company names none
// of another's centers, and a manifest without the snapshots, written
// before them, refuses the plan, so the store answers from the database
// (ADR-0044 As built T56i2).
func TestCenterSnapshots(t *testing.T) {
	e := setup(t)
	cc, pc, seg, admin, east := "1100", "PC-MTL", "CA", "ADMIN", "EAST"
	detroit, berlin := line(e.a, "1000", "2026-04-02", "610000", nil, 300), line(e.a, "2000", "2026-04-03", "620000", nil, 20)
	detroit.CostCenter, detroit.ProfitCenter, detroit.Segment = &cc, &pc, &seg
	berlin.CostCenter = &cc
	lines := encode(t, []glLine{detroit, berlin})
	centers := encode(t, []costCenterRow{{TenantID: e.a, Company: "1000", CostCenter: cc, CostCenterName: "Detroit office", CostCenterNode: &admin},
		{TenantID: e.a, Company: "2000", CostCenter: cc, CostCenterName: "Berlin office"}})
	profit := encode(t, []profitCenterRow{{TenantID: e.a, ProfitCenter: pc, ProfitCenterName: "Montreal office", ProfitCenterNode: &east}})
	segments := encode(t, []segmentRow{{TenantID: e.a, Segment: seg, SegmentName: "Canada"}})
	m := e.manifs[e.a]
	older := e.keys[e.a] // the seed's manifest, written before the snapshots
	gl := m.Datasets["gl_lines"]
	gl.Files = append(gl.Files, e.put(part(e.a, "gl_lines", "2026-04", lines), lines))
	m.Datasets["gl_lines"] = gl
	m.Datasets["cost_centers"] = dataset(e.put(part(e.a, "cost_centers", "", centers), centers))
	m.Datasets["profit_centers"] = dataset(e.put(part(e.a, "profit_centers", "", profit), profit))
	m.Datasets["segments"] = dataset(e.put(part(e.a, "segments", "", segments), segments))
	e.keys[e.a] = e.publish(e.a, m)
	// The tenant's other lines, 157 in all, carry no center.
	for name, c := range map[string]struct {
		plan Plan
		want map[string]money.Minor
	}{
		"by cost center name and node": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"cost_center_name", "cost_center_node"}},
			map[string]money.Minor{"||EUR": 157, "Detroit office|ADMIN|EUR": 300, "Berlin office||EUR": 20}},
		"by profit center and segment": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"profit_center_name", "profit_center_node", "segment_name"}},
			map[string]money.Minor{"|||EUR": 177, "Montreal office|EAST|Canada|EUR": 300}},
		"of a node": {Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "cost_center_node", Op: "in", Values: []string{admin}}}},
			map[string]money.Minor{"|EUR": 300}},
	} {
		t.Run(name, func(t *testing.T) { wantSums(t, e.query(e.request(e.a, c.plan)), c.want) })
	}
	t.Run("a company not granted", func(t *testing.T) {
		only := Scope{Companies: []string{"2000"}, Datasets: []string{"gl_lines"}}
		byName := Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"cost_center_name"}}
		res, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: e.keys[e.a], Scope: only, Plan: byName})
		if err != nil {
			t.Fatal(err)
		}
		wantSums(t, res.Rows, map[string]money.Minor{"|EUR": 7, "Berlin office|EUR": 20})
		tampered := Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", Where: []Filter{{Column: "cost_center_name", Op: "in", Values: []string{"Detroit office"}}}}
		res, err = e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: e.keys[e.a], Scope: only, Plan: tampered})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Rows) != 0 {
			t.Errorf("1000's center asked for within 2000: got %v, want none", res.Rows)
		}
	})
	t.Run("a manifest written before them", func(t *testing.T) {
		byName := Plan{Dataset: "gl_lines", Ledger: nilLedger, Aggregate: "sum", By: []string{"segment_name"}}
		_, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: older, Scope: everything, Plan: byName})
		refusedErr(t, err)
	})
}
