package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// scr141Components are the screens lane scr141 added for what batches 140
// and 141 built, with the variants their branches need: components()
// takes them in, so TestComponentsRender runs every branch.
func scr141Components() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"CoReportSegmentMargin": CoReportSegmentMargin(signedIn(), coReportSegmentPage(true)),
		"segments unnamed":      CoReportSegmentMargin(signedIn(), coReportSegmentPage(false)),
		"segments filter error": CoReportSegmentMargin(signedIn(), CoReportSegmentPage{}),
		"segments refused":      CoReportSegmentMargin(signedIn(), CoReportSegmentPage{State: CoReportState{Refusal: &r}}),
		"CoReportMarginLevels":  CoReportMarginLevels(signedIn(), coReportLevelPage(true)),
		"levels unnamed":        CoReportMarginLevels(signedIn(), coReportLevelPage(false)),
		"levels filter error":   CoReportMarginLevels(signedIn(), CoReportLevelPage{}),
		"levels refused":        CoReportMarginLevels(signedIn(), CoReportLevelPage{State: CoReportState{NoCompany: true}}),
	}
	cancel := arInvoicePage(false)
	cancel.Cancel = &ArInvoiceCancelForm{Action: "/customer-invoices/1/cancel", CSRF: "c", ETag: `"1"`, Key: "k", Reason: "x",
		ReasonError: i18n.ActionReasonNeeded}
	cancelled := arInvoicePage(false)
	cancelled.CancellationReason = "Entered twice"
	out["ArInvoice cancel"], out["ArInvoice cancelled"] = ArInvoice(signedIn(), cancel), ArInvoice(signedIn(), cancelled)
	run := revRecRunOf(false)
	run.Reversal, run.Refusal = nil, &r
	run.Reverse = &RevRecReverseForm{Action: RevenueRunReversePath("1"), CSRF: "c", ETag: `"1"`, Key: "k", Reason: "", ReasonErr: i18n.ActionReasonNeeded}
	out["RevRecRun reverse"] = RevRecRun(signedIn(), run)
	out["ScheduleLinePage"] = ScheduleLinePage(signedIn(), ScheduleLineForm{Contract: "5100000123", ContractPath: ContractPath("c1"), Line: 2, Item: 1,
		Key: "CHAIR-01", Description: "Office chairs", Unit: "EA", CSRF: "c", ETag: `"2"`, Date: "x", Quantity: "y", DateError: i18n.ActionDateInvalid,
		QuantityError: i18n.EntryQuantityInvalid, Refusal: &r})
	out["ScheduleLinePage barred"] = ScheduleLinePage(signedIn(), ScheduleLineForm{Barred: true, ContractPath: ContractPath("c1"), Line: 2})
	schedule := contractPageOf(true)
	for i := range schedule.Schedule {
		schedule.Schedule[i].Edit = ScheduleLinePath("c1", schedule.Schedule[i].No)
	}
	out["Contract lines to change"] = Contract(signedIn(), schedule)
	count := invCountFormOf(true)
	count.StockTypes = []LabelOption{{Value: "unrestricted", Label: Label{Key: i18n.GRStockUnrestricted}},
		{Value: "blocked", Label: Label{Key: i18n.GRStockBlocked}, Selected: true}}
	count.StockTypeError = i18n.InvCountStockTypeWrong
	out["NewInvCount stock type"] = NewInvCount(signedIn(), count)
	counted := invCountPageOf(true)
	counted.Items[0].StockType = &Label{Key: i18n.GRStockQuality}
	out["InvCount stock type"] = InvCount(signedIn(), counted)
	for name, f := range priceBatchForms() {
		out["SalesPriceChangePage "+name] = SalesPriceChangePage(signedIn(), f)
		out["SalesPriceUploadPage "+name] = SalesPriceUploadPage(signedIn(), f)
	}
	return out
}

// priceBatchForms are a batch's pages: barred, without a company, asked
// with wrong fields and rows, a preview of more records than shown with
// a price changed from another, a fixed amount and an upload's line (a
// percentage of a scale), a preview of none, and refused.
func priceBatchForms() map[string]PriceBatchForm {
	r := refusal()
	m := Money{"12.94", "EUR"}
	before, amount := Money{"12.50", "EUR"}, Money{"5.00", "EUR"}
	companies := []Option{{Value: "1", Text: "2000 Acme"}}
	preview := &PricePreview{Company: "2000 Acme", Count: 300, Records: []PriceProposal{
		{ItemKey: "M-1", Customer: PartyName{Number: "BP1", Name: "Northwind"}, Kind: Label{Key: i18n.OrderEntryKindPrice}, Price: &m, PriceUnit: 1,
			Unit: "EA", From: "2027-01-01", To: "2027-12-31", Before: &before, BeforeFrom: "2026-11-01"},
		{ItemKey: "M-2", Group: "02", Kind: Label{Key: i18n.OrderEntryKindDiscountAmount}, Condition: "ZFIX", Price: &amount, Fixed: true,
			From: "2027-01-01", Before: &amount, BeforeIsAmount: true},
		{Line: 3, ItemKey: "M-3", Kind: Label{Key: i18n.OrderEntryKindDiscount}, Percent: "2", From: "2027-01-01", Scaled: true},
	}}
	return map[string]PriceBatchForm{
		"barred":     {Barred: true},
		"no company": {},
		"wrong": {CSRF: "c", Companies: companies, Values: map[string]string{FieldPriceReason: "x"},
			Errors:    map[string]FormSaid{FieldPriceReason: {Key: i18n.PriceBatchReasonNeeded}, FieldPriceFile: {Code: "sales.price_upload_invalid"}},
			RowErrors: []PriceRowError{{Line: "2", Column: "unit_price", Why: FormSaid{Key: i18n.PriceBatchProblemInvalid}}}},
		"preview": {CSRF: "c", Key: "k", Companies: companies, Preview: preview, Record: []ds.Hidden{{Name: FieldIdempotency, Value: "k"}}},
		"none":    {CSRF: "c", Companies: companies, Preview: &PricePreview{Company: "2000 Acme"}},
		"refused": {CSRF: "c", Companies: companies, Refusal: &r},
	}
}

// coReportSegmentPage is a segment margin of a customer's segment with
// every characteristic, an item key's alone and the lines without a
// segment; named says the chart names its cost of sales accounts.
func coReportSegmentPage(named bool) CoReportSegmentPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	f := coReportFilters("")
	f.ItemKeys, f.ItemKey = true, "K1"
	r := &CoReportSegments{Currency: "EUR", Named: named, Totals: CoReportMarginRow{Revenue: m("500.00"), CostOfSales: m("300.00"), Margin: m("200.00")},
		Rows: []CoReportSegmentRow{
			{Number: "BP1", Name: "Northwind", Path: CustomerPath("1"), ItemKey: "K1", Region: "BY", SalesOrg: "S100", ProductGroup: "PG7",
				Revenue: m("400.00"), CostOfSales: m("300.00"), Margin: m("100.00")},
			{ItemKey: "K2", Revenue: m("0.00"), CostOfSales: m("0.00"), Margin: m("0.00")},
			{Unassigned: true, Revenue: m("100.00"), CostOfSales: m("0.00"), Margin: m("100.00")},
		}}
	if named {
		r.CostAccounts = []string{"600000"}
	}
	return CoReportSegmentPage{Filters: f, Report: r, More: SegmentMarginPath + "?page=2"}
}

// coReportLevelPage is a margin by levels of a revenue group, an expense
// group, a level and a line of a kind the page does not know; named says
// the chart names its groups.
func coReportLevelPage(named bool) CoReportLevelPage {
	m := func(a string) Money { return Money{a, "EUR"} }
	r := &CoReportLevels{Currency: "EUR", Named: named, NotGrouped: m("-20.00"), PeriodResult: m("480.00")}
	if named {
		r.Lines = []CoReportLevelLine{{Kind: CoLevelGroup, Code: "REV", Name: "Revenue", Revenue: true, Accounts: []string{"400000"}, Amount: m("900.00")},
			{Kind: CoLevelGroup, Code: "COGS", Name: "Cost", Accounts: []string{"500000", "510000"}, Amount: m("400.00")},
			{Kind: CoLevelLevel, Code: "M1", Name: "Margin I", Amount: m("500.00")}, {Kind: "subtotal", Code: "X", Name: "Other", Amount: m("0.00")}}
	}
	return CoReportLevelPage{Filters: coReportFilters(""), Report: r}
}

// TestScr141Views: the segment margin shows every characteristic, links
// the customer and offers the item key; the margin levels tag each line
// by its kind, a kind unknown by its word, and close with the result.
func TestScr141Views(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"segments": {CoReportSegmentMargin(signedIn(), coReportSegmentPage(true)), []string{`href="/customers/1"`, "S100", "PG7", "Without a segment",
			`name="item_key"`, "600000"}},
		"levels": {CoReportMarginLevels(signedIn(), coReportLevelPage(true)), []string{"Revenue group", "Expense group", "Margin level", "subtotal",
			"500000 510000", "Period result", "Not grouped"}},
		"unnamed": {CoReportMarginLevels(signedIn(), coReportLevelPage(false)), []string{"No account groups"}},
		"preview": {SalesPriceChangePage(signedIn(), priceBatchForms()["preview"]), []string{"Record the change", "12.50", "from 2026-11-01",
			"Fixed discount", "The first 3 of 300 records are shown"}},
		"upload":  {SalesPriceUploadPage(signedIn(), priceBatchForms()["preview"]), []string{`enctype="multipart/form-data"`, "Record the prices"}},
		"cancel":  {scr141Components()["ArInvoice cancel"], []string{`action="/customer-invoices/1/cancel"`, "Cancel the draft", `name="comment"`}},
		"line":    {scr141Components()["ScheduleLinePage"], []string{"Schedule line 2", "CHAIR-01", `action="/purchasing/contracts/c1/lines/2/delete"`}},
		"lines":   {scr141Components()["Contract lines to change"], []string{`href="/purchasing/contracts/c1/lines/`}},
		"stock":   {scr141Components()["NewInvCount stock type"], []string{`name="stock_type"`, "Choose a stock type from the list."}},
		"counted": {scr141Components()["InvCount stock type"], []string{"Quality inspection", "Stock type"}},
		"reverse": {scr141Components()["RevRecRun reverse"], []string{`action="/revenue-runs/1/reverse"`, "Reverse the run", "Enter the reason"}},
	} {
		var b strings.Builder
		if err := tc.c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}
