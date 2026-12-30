package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestWalkthrough runs the pilot walkthrough (scripts/walkthrough.sh, make
// walkthrough) as CI would show it to the product owner: without pauses,
// against binaries built from this tree, on a database of its own, so the
// story cannot drift from what the API does. It is the slowest test of the
// package (about a minute and a half, two builds of the binaries
// included), so -short skips it.
func TestWalkthrough(t *testing.T) {
	if testing.Short() {
		t.Skip("the walkthrough builds the binaries and tells the whole story; it runs without -short")
	}
	db := pgtest.EmptyDatabase(t)
	bin, times := t.TempDir(), filepath.Join(t.TempDir(), "times")
	// Every binary the script runs, in one go build, which compiles their
	// packages in parallel: the script would build the stand-ins one by
	// one, and a race job builds them cold (walkrace).
	build := exec.CommandContext(t.Context(), "go", append([]string{"build", "-o", bin + string(filepath.Separator)}, walkthroughBinaries...)...)
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	// Stopped a minute before go test's -timeout would stop the whole
	// binary, the script says which step it was in (its cleanup's
	// "stopped in"), and the log its slowest and last finished steps: the
	// timeout's panic prints none of them (PR #186, walkrace).
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-time.Minute))
		defer cancel()
	}
	run := exec.CommandContext(ctx, "bash", "../../scripts/walkthrough.sh")
	// SIGTERM, not exec's default kill, which would end bash without its
	// EXIT trap and leave the server and the stand-ins running, holding
	// their ports and database connections while pgtest cleans up; the
	// trap stops them. WaitDelay bounds a foreground child of bash (a
	// poll's sleep) that still holds the output pipe.
	run.Cancel = func() error { return run.Process.Signal(syscall.SIGTERM) }
	run.WaitDelay = 30 * time.Second
	// Every listener the walkthrough starts gets a free port: other lanes
	// run make walkthrough on its default ports on the same machine
	// (ci:batch56, the SFTP stand-in's 127.0.0.1:18022 taken). The last
	// value of a variable wins: a developer's own walkthrough settings
	// (keep the server, stop early, a work directory) do not apply.
	env := []string{"DATABASE_URL=" + db, "WALKTHROUGH_PAUSE=0", "WALKTHROUGH_BIN=" + bin, "WALKTHROUGH_KEEP=0", "WALKTHROUGH_UNTIL=", "WALKTHROUGH_DIR=",
		"WALKTHROUGH_TIMES=" + times}
	addrs := freeAddrs(t, len(walkthroughListeners))
	for i, name := range walkthroughListeners {
		env = append(env, name+"="+addrs[i])
	}
	run.Env = append(os.Environ(), env...)
	start := time.Now()
	out, err := run.CombinedOutput()
	t.Logf("the slowest steps (seconds, erp calls, seconds in them):\n%s", slowest(t, times, 15))
	if err != nil {
		t.Fatalf("walkthrough: %v after %s\n%s", err, time.Since(start).Round(time.Second), failure(string(out)))
	}
	for _, want := range []string{"Step 15 — GR/IR maintenance", "Step 16 — SAP's open down payment", "Step 17 — The audit trail", "Step 18 — A scanned invoice above the request limit is captured by upload",
		"Step 19 — Asset accounting", "Step 20 — The asset master", "Step 21 — The liquidity forecast by liquidity item", "Step 22 — Asset acquisitions", "Step 23 — The liquidity forecast opened, converted and drilled down",
		"Step 24 — Asset corrections", "Step 25 — Depreciation schedule and preview", "Step 26 — Snapshots of the liquidity forecast", "Step 27 — Cash actuals", "Step 28 — Forecast variance", "Step 29 — The depreciation run", "Step 30 — Variance comments", "Step 31 — Asset retirements", "Step 32 — Asset transfers", "Step 33 — Purchase orders", "Step 34 — The asset history sheet", "Step 35 — The treasury connector", "verified true, a changed body refused true", "Step 36 — The group liquidity forecast", "Step 37 — Cash actuals in analytics", "Step 38 — The forecast in analytics", "Step 39 — The forecast agent", "Step 40 — Group reporting", "Step 43 — E-invoices fetched", "a redelivery with other bytes recorded as its change once", "Step 44 — A change in estimate", "closing rate 1.4, 0 period rates; net book value 0.00 -> 0.00, exchange differences 0.00 and 0.00", "Step 45 — Held for sale", "Step 46 — An asset bought on an order at its full cost", "the clearing shows the asset clearing account 1690", "Step 47 — A customer with its data in a company", "Step 48 — Customer invoices", "Step 49 — Internal orders", "internal order FAIR-", "Step 50 — An order's budget", "budget 5000.00, actual 1500.00, remaining 3500.00 CAD", "Step 51 — An order's settlement", "settled up to", "1500.00 CAD to CC-1100 on 1 account", "nothing to settle", "Step 52 — A distribution cycle", "999.99 CAD from CC-1200 on 1 account", "599.99 on cost center CC-1100", "400.00 on cost center CC-1300", "Step 53 — An assessment cycle", "1000.01 CAD from CC-1400, the costs of 1 account", "6990 Assessed facility costs 700.01 on cost center CC-1100", "6990 Assessed facility costs 300.00 on cost center CC-1300", "receiver CC-1100 (order version", "on order FAIR-", "totals: debit 1500.00, credit 0.00, balance 1500.00 CAD", "Step 54 — Incoming payments", "Step 55 — Customer credit memos", "Step 56 — AR aging", "Step 57 — Dunning", "Step 58 — The collection worklist", "Step 59 — Credit limits", "Step 60 — Sourcing", "Step 61 — Catalog items", "catalog item CHAIR-ERGO of ", "CHAIR-ERGO at 450.00 CAD, total 900.00 CAD", "2 EA of CHAIR-ERGO at 450.00 CAD, sent back as read", "Step 62 — Quotations", "Step 63 — Sales orders", "delivery 2 of sales order SO", "Step 64 — Billing documents", "Step 65 — Sales prices", "250 EA at 1174.99 per 100 (price_list) = 2937.48", "K007 Customer discount: 5 percent = -146.87 CAD", "Step 76 — Controls", "control PAY-01, Payments, owned by Tara Treasury Manager: continuous, automated, active", "Step 77 — The control matrix", "link of PAY-01 to the permission payments.run.release (Release payment runs): holds true", "Step 70 — Sales metrics", "They agree: ", "Step 71 — Spend", "nothing under contract.", "Step 72 — The credit scoring agent", "recommendations made 1, refused 1.", "Step 73 — The access agent", "Remove: tax.return.prepare", "Step 78 — The margin report", "cost of sales accounts: 5000", "PC-MTL: revenue ", "Step 79 — A planning version", "copied from PLAN at 105 percent.", "The governed metric expenses by cost center agrees with the report: CC-1100 ", "The governed metric expenses by hierarchy node agrees with the report: ADMIN ", "The governed metrics agree with the report row for row: CC-1100 ", "Step 80 — Drill-through", "journal entries make up month ", "Step 81 — A follow-up question in the same analysis", "and by supplier? -> ", "The agent answers the plan variance of the category the question named: ", "Step 82 — Recognition schedule and run", "1260 Contract assets: 5000.00 CAD", "obligation 1 Machined bracket M8, point_in_time: allocated 1446.43 = recognized 1446.43 + planned 0.00 + not yet scheduled 0.00", "Step 83 — The access agent: a role analysed", "Step 84 — The access agent: an access review prepared", "Step 85 — Credit memo requests", "Step 86 — Credit memo posted", "Final step — Financial close", "Today's month is open in Maple and the previous one locked, in every ledger:", "none failed", "posted as customer invoice CI", "Step 66 — Award", "Step 67 — Revenue contracts", "obligation 2 Support for the fiscal year: order value 1200.00, stand-alone selling price 1300.00, allocated 1253.57 CAD", "obligation 2 (order item 2) SUPPORT-1Y Support for the fiscal year: point_in_time, order value 1200.00, stand-alone selling price 1200.00 CAD", "Step 68 — Order credit blocks", "net 5000.00 CAD, credit block blocked", "credit block released by Ruth Receivables at ", "Step 69 — Scheduling agreements", "Step 74 — Returns orders", "billed 120 EA, returned 20 EA", "Step 75 — Return receipts", "returned 20 EA, received 20, still expected 0", "250 EA at 11.00 per 1 (manual), net 2750.00", "award on rfq ", "Step 87 — The regulatory agent", "Paths: companies[1000].tax_codes[V0]", "ready_to_submit on change_request ", "Step 88 — The support agent", "replies refused 1.", "Step 89 — The risk register", "Step 90 — Retention rules", "past retention true, archived true", "Step 91 — The personal data inventory", "risk Supplier bank details changed by fraud: closed, Bank details changes need the vendor master approver", "Step 92 — A saved report", `Ran "Revenue by company" in erp-server`, ": succeeded, as Carla Controller", "shared Revenue of every company with Vera Viewer: active", "Vera sees ", "share with Vera Viewer: ended", "Step 93 — Forecast of a governed metric", "each period is the average of the last", "Step 94 — Metric watchers", "Step 95 — Dispute cases", "raised false: alert ", "Step 96 — Lease contracts", "36 payments, 180000.00 CAD in all", "totals: payments 180000.00, interest ", "1 contracts read, 1 posted; interest ", "Northwind Traders: tax_registration_number", "Step 97 — Expense reports", "Step 98 — Net revenue by profitability segment", "gross 315.00, tax 15.00, net 300.00 CAD", "Step 99 — Order capture", "found by customer_number", "Step 100 — The collections agent", "Step 101 — The purchase-to-pay event log", "Step 102 — The integration agent", "on webhook_subscription", "Step 103 — An agent host uses the API through erp mcp", "Step 104 — The savings opportunity agent", "bring_under_contract on business_partner ", "Step 105 — The control monitoring agent", "(ORG-01): Broken links: ", "Step 106 — The risk agent", "Step 107 — The planning agent", "plan_proposal on plan_category", "Step 108 — The enablement agent", "Step 109 — Partial payments", "Step 110 — Payments on account", "left 80.00 on account", "residual 400.00 (disputed: The second day of consulting is disputed.) on line 3", "Step 111 — Dunning charges and interest", "Step 112 — Dunning blocks", "Step 118 — Promises to pay", "Step 119 — Contacts with customers", "process_document on config_version ", "Description written to purchase_to_pay.md.", "(Duplicate payments to suppliers): Rate inherent: likelihood 2, impact 4", "Step 113 — Sales orders changed and cancelled", "item 1: 40 > 50 EA, 15.00 > 14.00, 600.00 > 700.00", "Step 114 — Billing documents cancelled", "Step 115 — An RFQ from a requisition", "Step 116 — One receipt for several customers", "Northwind Logistics: 300.00", "Step 117 — Undoing an application", "reset, version 2, reversed by entry ", "Step 120 — A revenue contract follows its sales order", "Step 121 — Sales order items added and removed", "Step 122 — The material master", "alternative unit BOX (Box): 20 base units per 1", "Step 123 — Material governance", "possible duplicate MA", "Step 124 — Valuation", "Step 125 — Goods movements", "line 1: MA", "reverses MD", "stock 1000 EA worth 550.00 CAD", "(551 Scrapping): -2 EA, reason 0001 Damaged", "(552) reverses MD", ", own reason 0010 Usable after all, line reason 0001 Damaged", "materials, each in its own unit, never added across units.", "Step 130 — Goods receipt into stock", "(101 Goods receipt for a purchase order), reference ", "(122 Return delivery to the supplier), reference ", "item 1: 20 EA, over 10%, under 5%", "item 1: 19 received, 0 open, delivered completely true", "item 1: 10 EA into quality_inspection", "Step 126 — Customer debit memos", "Step 127 — Credit and debit memos reversed", "Step 128 — Scales on price records", "K007 Customer discount: 2 percent, scale level 1 from 1000.00 CAD = -72.00", "Step 129 — Prices per customer price group", "PR00 Price: 11.75 per 1, found by price_group 01 Wholesale = 1175.00", "Step 131 — Credit limit validity and reviews", "Step 132 — Approval of credit limit changes", "Step 133 — AR aging as at a key date", "Step 134 — AR aging by profit center or segment", "PC-MTL Montreal office: 1 items, 200.00 CAD", "Step 135 — Items by material", "Step 136 — A receipt in another currency than the items", "Step 137 — Payment-difference reasons from configuration", "Step 138 — Dunning charges and interest posted, and a confirmed run cancelled", "Step 139 — A dispute case over several invoices", "Step 140 — Resolving an accepted dispute case", "Step 141 — Physical inventory", "pending_approval: 60.02 CAD", "Step 142 — Outbound delivery and picking", "Step 143 — Goods issue", "item 1: issued 10, received 9 EA, 1 short", "Step 144 — E-invoices received through Evatra", "Step 145 — PINT AE e-invoices rendered", "Step 146 — PINT AE e-invoices sent through Evatra", "legal registration TL …8811, Dubai Department of Economy and Tourism", "Step 147 — Stock transport order", "Step 148 — A UAE sales order billed under S5", "Step 149 — Batches", "Step 150 — Available-to-promise", "Step 151 — Serial numbers", "Step 152 — Material requirements planning", "the nut's weekly lots: 30 EA by ", "Step 153 — The replenishment agent", "order on requisition ", "Step 154 — The count planning agent", "Step 155 — Intercompany stock transport order", "count_proposal on plant ", "Step 156 — A cash discount a UAE customer takes", "Step 157 — Bad debt relief", "Step 158 — The demand forecasting agent", "demand_forecast on material ", "Step 159 — S&OP review", "Step 160 — WMS connector", ", sent after 1 attempt", "outbound inbound_receipt ", "goods_receipt WMS-GR-1: posted, ", "Step 161 — TMS connector", "outbound transport_request ", "shipment TMS-SH-1: recorded, ", "shipment SH-20261123-01 by NLX, freight 185.40 CAD", "Step 162 — Trade compliance connector", "trade compliance pending", "GTS-SC-2: recorded", "trade compliance blocked, reason SPL-HIT", "trade compliance released by Carla Controller", "Step 166 — Customer returns into stock", "(653 Customer return into stock), reference RO", ": goods_issue_reversed on ", "(602 Reversal of a goods issue for a delivery) of MD", "batch CO-2611 of ", "serial numbers TW-5001, TW-5002", "Step 163 — Cost object custom fields", "benefiting_cost_center (cost_center), benefiting_profit_center (profit_center)", "benefiting_internal_order (internal_order)", "benefiting internal order ", "Step 164 — The controlling agent", "50 confirmed, 30 of it on the lead time until ", "line 2: 4 EA on ", "4 of it for ", "line 1 3 EA from batch CO-2611", "(602): serial numbers TW-5001", "reason Northwind takes the 2 on next week's truck; 0 EA open, goods issue none",
		"Step 165 — Receipts from customers in the liquidity forecast", "receivable_blocked counted false 800.00 CAD", "partial goods issue 1 on ", "1 partial goods issue before",
		"line 2 -10000.00 AED S5 in AE-DU", "line 1 500.00 AED IM5, declared base 10000.00 AED (10000.00 AED)", "AE-DU: 10000.00 AED", "cleared by 0199999970 of ", "refused: 403 ledger.proposal_decided_by_person", "term exceptions: 0 ",
		"Step 167 — The FTA VAT Audit File", "GOI-1003,2000.00,100.00,RC,XXX", "Office chairs within the designated zone,1500.00,0.00,OS", "Step 169 — Open orders and backlog", "Step 171 — A person bound to the tenant's identity provider", "principal Bea Newhire: subject 00u-bea at http://", "refused: 403 identity.bind_approver", "Step 170 — Work in progress for the screens", "order change: draft, 1250.00 -> 1562.50 CAD", "  TRAINING-KIT  62.50 CAD  -", "the nut's dating: planned delivery 8 days, order by ",
		"ordered, the promise kept, lines ", "(701): line 1 reason FOUND Found in another bin",
		"refused: 409 tenancy.legal_hold: The tenant has 1 active legal hold; it is not offboarded while any legal hold stands.",
		"Revenue planned by account alone: PLAN -5000.00, REV -5500.00 CAD", "Plan loaded from a file: 3 lines, the same file again replayed.",
		"Step 194 — Delivery blocks on sales orders", "change 1: Prepayment received, delivery block PREPAY > none",
		"Step 195 — Partial delivery rules per customer", "partial delivery complete_item, complete true",
		"Step 215 — A requested delivery date per order item", "item 2 5 on the order's day",
		"TY-7001: parked, source capture, 1638.00 CAD", "TY-7001: on_hold, exception request ", "run of invoices on ", "completed, claimed by Invoice exceptions agent", "  request_credit_note, open", "TY-7002.pdf is left in ",
		"not invoiced yet: 120.00 CAD, proposed, evidence SI", "530000 IT Services against prior_period: proposed, citing "} {
		if !strings.Contains(string(out), want) {
			t.Errorf("walkthrough output: got\n%s\nwant it to contain %q", tail(string(out), 40), want)
		}
	}
	if strings.Contains(string(out), "UNEXPECTED") {
		t.Errorf("walkthrough output: got an unexpected result\n%s", tail(string(out), 60))
	}
	t.Logf("walkthrough passed in %s", time.Since(start).Round(time.Second))
}

// TestWalkthroughDates: the walkthrough dates what it sends as the pilot
// company's day on the company's date in its zone, not UTC's
// (scripts/walkthrough/dates.sh). At 23:30 in Toronto UTC is already
// tomorrow; a return filed on UTC's date was refused as filed in the
// future (tax.invalid_filed_on), so the walkthrough failed every evening.
// The payment runs are dated on the company's day too: the migration
// loads the suppliers' bank accounts valid from the day before UTC's
// (partner.Migration, ADR-0051 As built; PO 2026-11-02), which is never
// after the company's day, in winter, in summer and on New Year's Eve,
// when the walkthrough used to stop. The instants are read with the
// system's date, GNU's or BSD's, and so is a day's week's Monday
// (week_start).
func TestWalkthroughDates(t *testing.T) {
	for name, c := range map[string]struct {
		at        time.Time
		want, utc string
	}{
		"23:30 in Toronto, winter": {time.Date(2026, 11, 2, 4, 30, 0, 0, time.UTC), "2026-11-01", "2026-11-02"},
		"23:30 in Toronto, summer": {time.Date(2026, 7, 1, 3, 30, 0, 0, time.UTC), "2026-06-30", "2026-07-01"},
		"00:30 in Toronto":         {time.Date(2026, 11, 2, 5, 30, 0, 0, time.UTC), "2026-11-02", "2026-11-02"},
		"New Year's Eve, 23:30":    {time.Date(2027, 1, 1, 4, 30, 0, 0, time.UTC), "2026-12-31", "2027-01-01"},
	} {
		t.Run(name, func(t *testing.T) {
			script := `. ../../scripts/walkthrough/dates.sh && company_day "$1" && utc_day "$1" && date_add "$(utc_day "$1")" -1`
			out, err := exec.CommandContext(t.Context(), "bash", "-c", script, "dates", strconv.FormatInt(c.at.Unix(), 10)).CombinedOutput()
			if err != nil {
				t.Fatalf("dates: %v\n%s", err, out)
			}
			days := strings.Fields(string(out))
			if len(days) != 3 {
				t.Fatalf("dates at %s: got %q, want the company's day, UTC's and the migrated bank accounts' first", c.at.Format(time.RFC3339), out)
			}
			runDay, utcDay, bankFrom := days[0], days[1], days[2]
			if runDay != c.want {
				t.Errorf("company_day at %s: got %s, want %s", c.at.Format(time.RFC3339), runDay, c.want)
			}
			if utcDay != c.utc {
				t.Errorf("utc_day at %s: got %s, want %s", c.at.Format(time.RFC3339), utcDay, c.utc)
			}
			// ISO dates compare as strings.
			if bankFrom > runDay {
				t.Errorf("at %s: the migrated bank accounts start %s, after the payment run's date %s (no_bank_account)", c.at.Format(time.RFC3339), bankFrom, runDay)
			}
		})
	}
	out, err := exec.CommandContext(t.Context(), "bash", "-c", `. ../../scripts/walkthrough/dates.sh && date_add 2026-12-31 1 && date_add 2026-03-01 -1`).CombinedOutput()
	if err != nil {
		t.Fatalf("date_add: %v\n%s", err, out)
	}
	if got, want := strings.Fields(string(out)), []string{"2027-01-01", "2026-02-28"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("date_add: got %v, want %v", got, want)
	}
	// week_start is the Monday of a day's ISO week (step_mrp's lots dated
	// at their weeks' start, S2k5): a Monday itself, a Sunday's the six
	// days before, across a month's and a year's end.
	out, err = exec.CommandContext(t.Context(), "bash", "-c", `. ../../scripts/walkthrough/dates.sh && for d in "$@"; do week_start "$d"; done`, "dates",
		"2026-11-23", "2026-11-29", "2026-12-02", "2027-01-01", "2027-01-04").CombinedOutput()
	if err != nil {
		t.Fatalf("week_start: %v\n%s", err, out)
	}
	if got, want := strings.Fields(string(out)), []string{"2026-11-23", "2026-11-23", "2026-11-30", "2026-12-28", "2027-01-04"}; strings.Join(got, " ") !=
		strings.Join(want, " ") {
		t.Errorf("week_start: got %v, want %v", got, want)
	}
}

// TestWalkthroughWorkingDays: the walkthrough's step 35 records a receipt
// on the first working day among a week, a month (30 days) and no days
// from today, and step 38 expects today's snapshot to forecast one of
// today, a week and a month on exactly when one of them is a working day
// (first_working_day, scripts/walkthrough/dates.sh). The forecast moves
// every flow to a working day, so on Remembrance Day 2026, a Wednesday,
// the story had a flow on none of the three and the walkthrough stopped
// (ci:batch64); it had one on other days only by their weekday. The
// script's working days are the product's, config.BusinessDay, on the
// Canada pack's holidays of the winter (packs/ca, calendar.yaml).
func TestWalkthroughWorkingDays(t *testing.T) {
	canada := &config.Calendar{Company: "3000", Holidays: []config.Holiday{{Date: "2026-11-11", Name: "Remembrance Day"},
		{Date: "2026-12-25", Name: "Christmas Day"}, {Date: "2026-12-26", Name: "Boxing Day"}, {Date: "2027-01-01", Name: "New Year's Day"}}}
	gulf := &config.Calendar{Company: "3000", Weekend: []string{"friday", "saturday"}, Holidays: []config.Holiday{}}
	receipt, read := []int{7, 30, 0}, []int{0, 7, 30}
	for name, c := range map[string]struct {
		calendar *config.Calendar
		day      string
		lags     []int
		want     string
	}{
		"a Monday":                                    {canada, "2026-11-09", receipt, "2026-11-16"},
		"a Friday":                                    {canada, "2026-11-13", receipt, "2026-11-20"},
		"a Saturday, its month a Monday":              {canada, "2026-11-14", receipt, "2026-12-14"},
		"a Sunday, its month a Tuesday":               {canada, "2026-11-15", receipt, "2026-12-15"},
		"a month's end":                               {canada, "2026-11-30", receipt, "2026-12-07"},
		"Remembrance Day":                             {canada, "2026-11-11", receipt, "2026-11-18"},
		"Remembrance Day, as step 38 reads":           {canada, "2026-11-11", read, "2026-11-18"},
		"New Year's Eve":                              {canada, "2026-12-31", receipt, "2027-01-07"},
		"a week before Christmas, its month a Sunday": {canada, "2026-12-18", receipt, "2026-12-18"},
		"Christmas Day, no working day":               {canada, "2026-12-25", receipt, ""},
		"Christmas Day, as step 38 reads":             {canada, "2026-12-25", read, ""},
		"a weekend of Friday and Saturday":            {gulf, "2026-11-13", []int{0, 1, 2}, "2026-11-15"},
		"no calendar":                                 {nil, "2026-11-14", []int{0, 1, 2}, "2026-11-16"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, file := &config.Config{}, []byte("{}")
			if c.calendar != nil {
				doc.Calendars = []config.Calendar{*c.calendar}
				var err error
				if file, err = json.Marshal(c.calendar); err != nil {
					t.Fatalf("the calendar as JSON: %v", err)
				}
			}
			if got := firstBusinessDay(t, doc, c.day, c.lags); got != c.want {
				t.Fatalf("config.BusinessDay from %s at %v: got %q, want %q (the case's own want is wrong)", c.day, c.lags, got, c.want)
			}
			path := filepath.Join(t.TempDir(), "calendar.json")
			if err := os.WriteFile(path, file, 0o600); err != nil {
				t.Fatalf("write the calendar: %v", err)
			}
			args := []string{"-c", `. ../../scripts/walkthrough/dates.sh && first_working_day "$@"`, "dates", path, c.day}
			for _, lag := range c.lags {
				args = append(args, strconv.Itoa(lag))
			}
			// A machine in another language names its weekdays differently
			// (jq's strftime follows the locale; a Saturday counted as a
			// working day under de_DE): the helper must not. A locale the
			// machine lacks reads as C, and bash then warns on standard
			// error, which is why only standard output is the answer (the
			// GitHub runner has no de_DE; pull request 112's check).
			for _, locale := range []string{"C", "de_DE.UTF-8"} {
				run := exec.CommandContext(t.Context(), "bash", args...)
				run.Env = append(os.Environ(), "LC_ALL="+locale)
				var stderr strings.Builder
				run.Stderr = &stderr
				out, err := run.Output()
				if err != nil {
					t.Fatalf("first_working_day under LC_ALL=%s: %v\n%s", locale, err, stderr.String())
				}
				if got := strings.TrimSpace(string(out)); got != c.want {
					t.Errorf("first_working_day from %s at %v under LC_ALL=%s: got %q, want %q", c.day, c.lags, locale, got, c.want)
				}
			}
		})
	}
}

// firstBusinessDay is the first of the days lags days after day on which
// company 3000 does business by the product's rule, or "".
func firstBusinessDay(t *testing.T, doc *config.Config, day string, lags []int) string {
	t.Helper()
	from, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatalf("the day %q: %v", day, err)
	}
	for _, lag := range lags {
		if d := from.AddDate(0, 0, lag); doc.BusinessDay("3000", d) {
			return d.Format(time.DateOnly)
		}
	}
	return ""
}

// walkthroughBinaries are the packages of every binary the walkthrough
// runs: erp, erp-server and the stand-ins, which the script builds itself
// when WALKTHROUGH_BIN lacks one. TestWalkthroughBinaries keeps the
// stand-ins equal to those the script names.
var walkthroughBinaries = []string{"./cmd/erp", "./cmd/erp-server", "./internal/einvoicing/einvoicetest/providerstub",
	"./internal/integration/wmstest/wmsstub", "./internal/llm/llmtest/modelstub", "./internal/platform/authn/authntest/signinstub", "./internal/platform/natsbus/natstest/natsstub",
	"./internal/platform/secrets/vaulttest/vaultstub", "./internal/platform/sftpclient/sftptest/sftpstub",
	"./internal/platform/smtpclient/smtptest/smtpstub", "./internal/platform/webhook/webhooktest/webhookstub"}

// TestWalkthroughBinaries: TestWalkthrough builds every binary the
// script would build, so a new stand-in cannot fall back to the script's
// build, one by one inside the walkthrough's time. Every `go build` of
// the script names its package, or is stub's, `"./$2"`, whose packages
// are the second words of the `stub NAME PKG` calls; a build in another
// form fails here rather than go unseen.
func TestWalkthroughBinaries(t *testing.T) {
	b, err := os.ReadFile("../../scripts/walkthrough.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	var named []string
	builds := regexp.MustCompile(`go build -o \S+ (\./[A-Za-z0-9_/.-]+|"\./\$2")`).FindAllStringSubmatch(script, -1)
	if got := strings.Count(script, "go build"); got != len(builds) {
		t.Fatalf("go builds in scripts/walkthrough.sh: got %d, want each of them a `go build -o OUT ./PKG` or stub's (%d are)", got, len(builds))
	}
	for _, m := range builds {
		if m[1] != `"./$2"` {
			named = append(named, m[1])
		}
	}
	for _, m := range regexp.MustCompile(`\bstub [a-z]+ ([^\s"#;)]+)`).FindAllStringSubmatch(script, -1) {
		named = append(named, "./"+strings.TrimPrefix(m[1], "./"))
	}
	slices.Sort(named)
	if want := slices.Sorted(slices.Values(walkthroughBinaries)); !slices.Equal(slices.Compact(named), want) {
		t.Errorf("binaries scripts/walkthrough.sh runs: got %v, want %v (TestWalkthrough's walkthroughBinaries)", named, want)
	}
}

// slowest is the n slowest steps of a walkthrough's WALKTHROUGH_TIMES
// file, one a line: its seconds, its erp calls and their seconds.
func slowest(t *testing.T, path string, n int) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		return "none recorded: " + err.Error()
	}
	type step struct {
		name         string
		ms, calls, c int
	}
	var steps []step
	total := 0
	for line := range strings.Lines(string(b)) {
		var s step
		if _, err := fmt.Sscan(line, &s.name, &s.ms, &s.calls, &s.c); err != nil {
			t.Errorf("WALKTHROUGH_TIMES line %q: %v", line, err)
			continue
		}
		steps = append(steps, s)
		total += s.ms
	}
	var out strings.Builder
	fmt.Fprintf(&out, "  %d steps, %.0f s", len(steps), float64(total)/1000)
	if len(steps) > 0 {
		fmt.Fprintf(&out, ", the last finished %s", steps[len(steps)-1].name)
	}
	slices.SortFunc(steps, func(a, b step) int { return b.ms - a.ms })
	for _, s := range steps[:min(n, len(steps))] {
		fmt.Fprintf(&out, "\n  %-32s %6.1f %5d %6.1f", s.name, float64(s.ms)/1000, s.calls, float64(s.c)/1000)
	}
	return out.String()
}

// walkthroughListeners are the variables naming every address
// scripts/walkthrough.sh listens on (its header lists them with their
// defaults); TestWalkthroughListeners keeps them equal to the
// WALKTHROUGH_*_ADDR variables the script names.
var walkthroughListeners = []string{"WALKTHROUGH_API_ADDR", "WALKTHROUGH_ADMIN_ADDR", "WALKTHROUGH_MODEL_ADDR",
	"WALKTHROUGH_SFTP_ADDR", "WALKTHROUGH_NATS_ADDR", "WALKTHROUGH_HOOK_ADDR", "WALKTHROUGH_PROVIDER_ADDR", "WALKTHROUGH_WMS_ADDR", "WALKTHROUGH_VAULT_ADDR",
	"WALKTHROUGH_SIGNIN_ADDR", "WALKTHROUGH_SMTP_ADDR"}

// TestWalkthroughListeners: TestWalkthrough gives a free port to every
// listener the walkthrough configures through a WALKTHROUGH_*_ADDR
// variable, wherever the script names one (a default, a local, the
// header), so a stand-in added that way cannot fall back to a fixed port
// another lane's walkthrough holds (ci:batch56). A stand-in started on a
// literal address escapes the check: every listener the script starts so
// far has its variable, listed in the script's header.
func TestWalkthroughListeners(t *testing.T) {
	b, err := os.ReadFile("../../scripts/walkthrough.sh")
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`WALKTHROUGH_[A-Z0-9_]+_ADDR`).FindAllString(string(b), -1)
	slices.Sort(named)
	named = slices.Compact(named)
	want := slices.Sorted(slices.Values(walkthroughListeners))
	if !slices.Equal(named, want) {
		t.Errorf("listener addresses scripts/walkthrough.sh names: got %v, want %v (TestWalkthrough's walkthroughListeners)", named, want)
	}
}

// failure is what a failed walkthrough said: from a little before its
// first UNEXPECTED report (which names the step and the reason) to the
// end, the last answer and the server log fail prints after it included;
// or its last lines when it reported none.
func failure(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "UNEXPECTED") })
	if at < 0 {
		return tail(out, 120)
	}
	return strings.Join(lines[max(at-10, 0):], "\n")
}

// freeAddrs are n distinct loopback addresses no one listens on at the
// moment: each listener stays open until all are picked.
func freeAddrs(t *testing.T, n int) []string {
	t.Helper()
	addrs := make([]string, 0, n)
	for range n {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := l.Close(); err != nil {
				t.Error(err)
			}
		}()
		addrs = append(addrs, l.Addr().String())
	}
	return addrs
}

// tail is the last n lines of s.
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// TestWalkthroughExitStatus: the walkthrough exits 0 only when every step
// of its story ran and passed or skipped, since its run is a slice's
// acceptance evidence (ADR-0053). A lane saw it stop on an unbound
// variable and exit 0 (review:T61j): macOS's bash 3.2 runs the EXIT trap
// with status 0 after an expansion error (scripts/lib/on-exit.sh), and a
// failed command or an unbound variable inside a command substitution
// stopped nothing when the substitution was an argument, a local's value
// or printed text (stop_unseen). The script runs here with its story
// replaced by three small steps, the failure injected into one, and its
// own helpers, cleanup and summary.
func TestWalkthroughExitStatus(t *testing.T) {
	for name, c := range map[string]struct {
		start, two, until string
		ok                bool
		want, unwanted    string
	}{
		"every step passes":                        {two: `passed`, ok: true, want: "3 steps passed, 0 skipped, none failed.", unwanted: "stopped in"},
		"a signal stops a step":                    {two: `kill -TERM $$; passed`, want: "walkthrough: stopped in Step 2", unwanted: "none failed"},
		"a step skips":                             {two: `skipped "not built"`, ok: true, want: "2 steps passed, 1 skipped, none failed."},
		"an unbound variable":                      {two: `echo "$CA_PACK_NOT_SET"; passed`, unwanted: "none failed"},
		"an unbound variable at start":             {start: `echo "$CA_PACK_NOT_SET"`, two: `passed`, unwanted: "Step 1"},
		"a failed command":                         {two: `false; passed`, unwanted: "none failed"},
		"a check failed in a command substitution": {two: `expect "the account" "$(fail "no account 4711")" ""; passed`, want: "no account 4711", unwanted: "none failed"},
		"an unbound variable in a captured helper used as an argument": {two: `h() { echo "$CA_PACK_NOT_SET"; }; expect "the pack" "$(h)" ""; passed`, want: "a command substitution stopped with status 1", unwanted: "none failed"},
		"an unbound variable in a captured helper assigned to a local": {two: `h() { echo "$CA_PACK_NOT_SET"; }; local pack=$(h); passed`, want: "a command substitution stopped with status 1", unwanted: "none failed"},
		"a failed command in a captured helper only printed":           {two: `h() { false; echo 4711; }; say "the account: $(h)"; passed`, want: "the command `false` failed with status 1", unwanted: "none failed"},
		"a failed command in a captured helper assigned":               {two: `h() { false; echo 4711; }; account=$(h); say "$account"; passed`, want: "the command `false` failed with status 1", unwanted: "none failed"},
		"a failure tolerated inside a substitution":                    {two: `x=$(false || true); say "$x$(grep -c x /dev/null || true)"; passed`, ok: true, want: "3 steps passed, 0 skipped, none failed."},
		"an unbound variable in a subshell":                            {two: `( echo "$CA_PACK_NOT_SET" ); passed`, unwanted: "none failed"},
		"an unbound variable in a pipeline's function":                 {two: `h() { echo "$CA_PACK_NOT_SET"; }; h | cat; passed`, unwanted: "none failed"},
		"an unbound variable in a subshell inside a substitution":      {two: `h() { echo "$CA_PACK_NOT_SET"; }; say "$( ( h ) )"; passed`, want: "a command substitution stopped with status 1", unwanted: "none failed"},
		"a failure tolerated outside a substitution stops the run":     {two: `x=$(false) || true; passed`, unwanted: "none failed"},
		"a step neither passes nor skips":                              {two: `:`, want: "step_two ended having recorded 0 results", unwanted: "none failed"},
		"a step passes twice":                                          {two: `passed; passed`, want: "step_two ended having recorded 2 results", unwanted: "none failed"},
		"WALKTHROUGH_UNTIL stops early":                                {two: `passed`, until: "step_one", ok: true, want: "Stopped after step_one (WALKTHROUGH_UNTIL): 1 of the 3 steps ran", unwanted: "none failed"},
		"WALKTHROUGH_UNTIL names the last step":                        {two: `passed`, until: "step_three", ok: true, want: "3 steps passed, 0 skipped, none failed."},
	} {
		t.Run(name, func(t *testing.T) {
			script := stubWalkthrough(t, "start() {\nheading start\n"+c.start+"\n}\n"+
				"step_one() { heading \"Step 1\"; passed; }\n"+
				"step_two() {\nheading \"Step 2\"\n"+c.two+"\n}\n"+
				"step_three() { heading \"Step 3\"; passed; }\n"+
				"STORY='step_one step_two step_three'\n")
			run := exec.CommandContext(t.Context(), "bash", script)
			run.Env = append(os.Environ(), "TMPDIR="+t.TempDir(), "WALKTHROUGH_PAUSE=0", "WALKTHROUGH_KEEP=0", "WALKTHROUGH_DIR=", "WALKTHROUGH_UNTIL="+c.until)
			out, err := run.CombinedOutput()
			if got := err == nil; got != c.ok {
				t.Errorf("walkthrough exited 0: got %v, want %v (%v)\n%s", got, c.ok, err, out)
			}
			if c.want != "" && !strings.Contains(string(out), c.want) {
				t.Errorf("walkthrough output: got\n%s\nwant it to contain %q", out, c.want)
			}
			if c.unwanted != "" && strings.Contains(string(out), c.unwanted) {
				t.Errorf("walkthrough output: got\n%s\nwant it without %q", out, c.unwanted)
			}
		})
	}
}

// stubWalkthrough is scripts/walkthrough.sh with story put before its last
// line, main "$@", in a copy of the scripts it reads.
func stubWalkthrough(t *testing.T, story string) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range []string{"walkthrough.sh", "walkthrough/dates.sh", "lib/on-exit.sh"} {
		b, err := os.ReadFile(filepath.Join("../../scripts", f))
		if err != nil {
			t.Fatal(err)
		}
		if f == "walkthrough.sh" {
			const last = "\nmain \"$@\"\n"
			if !strings.HasSuffix(string(b), last) {
				t.Fatalf("scripts/walkthrough.sh: got a last line other than %q", strings.TrimSpace(last))
			}
			b = []byte(strings.TrimSuffix(string(b), last) + "\n" + story + last)
		}
		dst := filepath.Join(root, "scripts", f)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "scripts", "walkthrough.sh")
}
