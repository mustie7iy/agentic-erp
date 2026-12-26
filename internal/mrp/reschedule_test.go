package mrp

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// kinds are the tests' short names of the demand kinds.
var kinds = map[string]string{"so": FromSalesOrders, "ic": FromIntercompany, "st": FromTransports, "sp": FromSopPlan}

// sourced are dated quantities with their sources, "source:quantity@day
// ...": a purchase order's item as "PO1.10", a requisition as "PR7", a
// demand by its kind's short name, nothing for no source.
func sourced(t *testing.T, v string) []dated {
	t.Helper()
	var out []dated
	for _, f := range strings.Fields(v) {
		name, rest, _ := strings.Cut(f, ":")
		x := due(t, rest)[0]
		number, item, isItem := strings.Cut(name, ".")
		switch {
		case isItem:
			no, err := strconv.ParseInt(item, 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			x.src = Source{Kind: PurchaseOrder, ID: uuid.NewSHA1(uuid.Nil, []byte(number)), Number: number, ItemNo: int32(no)}
		case strings.HasPrefix(name, "PR"):
			x.src = Source{Kind: TakenRequisition, ID: uuid.NewSHA1(uuid.Nil, []byte(name)), Number: name}
		case name != "":
			x.src = Source{Kind: kinds[name]}
		}
		out = append(out, x)
	}
	return out
}

// TestReschedule (V462; ADR-0084 As built V462): by hand, on a run of
// 25 November 2026, which receipts a line proposes to move, where to and
// for which requirement, as "action document quantity present>proposed
// requirement; ...".
func TestReschedule(t *testing.T) {
	days := func(n int32) *int32 { return &n }
	for _, c := range []struct {
		name, stock, reorderPoint, receipts, demand string
		tolerance                                   *int32
		want                                        string
	}{
		{"an order due after the demand it covers", "0", "0", "PO1.1:50@2026-12-15", "so:30@2026-12-01", nil,
			"bring_forward PO1.1 50 2026-12-15>2026-12-01 sales_order"},
		{"an order due on the demand's day", "0", "0", "PO1.1:50@2026-12-01", "so:30@2026-12-01", nil, ""},
		{"the stock covers the first demand, the order is needed for the second", "30", "0", "PO1.1:50@2026-12-15", "so:30@2026-12-01 ic:20@2026-12-08",
			nil, "bring_forward PO1.1 50 2026-12-15>2026-12-08 intercompany_order"},
		{"two orders, each by the day it is first needed", "0", "0", "PO1.1:30@2026-12-10 PO2.2:30@2026-12-20", "so:30@2026-12-01 sp:30@2026-12-05", nil,
			"bring_forward PO1.1 30 2026-12-10>2026-12-01 sales_order; bring_forward PO2.2 30 2026-12-20>2026-12-05 sop_plan"},
		{"an order's two items and a requisition due on one day, in that order", "0", "0", "PO1.1:10@2026-12-15 PO1.2:10@2026-12-15 PR7:10@2026-12-15",
			"so:10@2026-12-01 so:10@2026-12-05 so:10@2026-12-08", nil, "bring_forward PO1.1 10 2026-12-15>2026-12-01 sales_order; " +
				"bring_forward PO1.2 10 2026-12-15>2026-12-05 sales_order; bring_forward PR7 10 2026-12-15>2026-12-08 sales_order"},
		{"an order due before the demand, no tolerance", "0", "0", "PO1.1:50@2026-11-27", "so:30@2026-12-08", nil,
			"push_out PO1.1 50 2026-11-27>2026-12-08 sales_order"},
		{"an order due before the demand by more than the tolerance", "0", "0", "PO1.1:50@2026-11-27", "so:30@2026-12-08", days(10),
			"push_out PO1.1 50 2026-11-27>2026-12-08 sales_order"},
		{"an order due before the demand by the tolerance", "0", "0", "PO1.1:50@2026-11-27", "so:30@2026-12-08", days(11), ""},
		{"an order nothing needs", "100", "0", "PO1.1:50@2026-12-15", "so:30@2026-12-01", nil, ""},
		{"an order pushed out only as far as the reorder point allows", "60", "50", "PO1.1:40@2026-11-26", "so:20@2026-12-10 so:60@2026-12-20", nil,
			"push_out PO1.1 40 2026-11-26>2026-12-10 sales_order"},
		{"a plant below its reorder point on the run's day keeps its order", "10", "50", "PO1.1:40@2026-12-01", "so:5@2026-12-20", nil, ""},
		{"an overdue order needed later", "0", "0", "PO1.1:50@2026-11-01", "so:30@2026-12-08", nil, "push_out PO1.1 50 2026-11-01>2026-12-08 sales_order"},
		{"an overdue order for an overdue demand", "0", "0", "PO1.1:50@2026-11-01", "so:30@2026-11-20", nil, ""},
		{"a requisition's items together", "0", "0", "PR7:20@2026-12-15 PR7:30@2026-12-15", "so:40@2026-12-01", nil,
			"bring_forward PR7 50 2026-12-15>2026-12-01 sales_order"},
		{"receipts without a date of their own are counted first and never moved", "0", "0", ":30@2026-11-25 :10@2026-11-25 PO1.1:30@2026-12-15",
			"st:30@2026-11-25 so:20@2026-12-10", nil, "bring_forward PO1.1 30 2026-12-15>2026-12-10 sales_order"},
		{"an order of less than a quantity's last decimal", "0", "0", "PO1.1:0.0000001@2026-12-15", "so:30@2026-12-01", nil, ""},
		{"a quantity rounded down", "0", "0", "PO1.1:10.1234567@2026-12-15", "so:30@2026-12-01", nil,
			"bring_forward PO1.1 10.123456 2026-12-15>2026-12-01 sales_order"},
		{"a stock below nothing on the run's day", "-5", "0", "PO1.1:50@2026-12-15", "", nil, "bring_forward PO1.1 50 2026-12-15>2026-11-25 stock"},
	} {
		t.Run(c.name, func(t *testing.T) {
			events := timeline(date(t, runDay), sourced(t, c.receipts), sourced(t, c.demand))
			var got []string
			for _, p := range reschedule(money.ParseRat(c.stock), money.ParseRat(c.reorderPoint), events, c.tolerance) {
				doc := p.Receipt.Number
				if item := p.Receipt.item(); item != nil {
					doc = fmt.Sprintf("%s.%d", doc, *item)
				}
				got = append(got, strings.Join([]string{p.Action, doc, p.Quantity,
					p.Present.Format(time.DateOnly) + ">" + p.Proposed.Format(time.DateOnly), p.Requirement}, " "))
			}
			if s := strings.Join(got, "; "); s != c.want {
				t.Errorf("got %q, want %q", s, c.want)
			}
		})
	}
}
