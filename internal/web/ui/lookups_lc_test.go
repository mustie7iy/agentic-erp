package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the Controlling screens (lookup roll-out, wave 3,
// lane lc): each form and filter drawn with its lists, as a person who
// reads them sees it. allocComponents takes them in, so the guard of
// typed fields (TestFixedFieldsArePickLists) sees every field picked.

// lcPeriods are a company's fiscal years and period numbers, read; and
// lcUnread the lists of a person who may not read them.
var (
	lcPeriods = PeriodPicks{Years: pickYears, Periods: pickPeriods}
	lcUnread  = PeriodPicks{Years: pickUnread, Periods: pickUnread}
)

// lcAllocPicks are an allocation form's lists in company c1, read.
func lcAllocPicks() AllocPicks {
	return AllocPicks{Company: "c1", Centers: listedOf(LookupCostCenter), Accounts: listedOf(LookupAccount)}
}

// lcAllocComponents are the allocations' forms and filters with their
// lists.
func lcAllocComponents() map[string]templ.Component {
	cycle, post, run, key := allocCycleForm(true), allocPostForm(true), allocRunForm(false), allocKeyForm(false)
	cycle.Picks, post.Picks, post.Period, run.Period = lcAllocPicks(), lcAllocPicks(), lcPeriods, lcPeriods
	key.Units = listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "M2", Name: "Square metre"})
	runs, values := allocRunList(true), allocKeyPage(true)
	runs.Picks, values.Picks = lcPeriods, lcPeriods
	unread, bar := allocRunForm(false), allocRunList(true)
	unread.Period, bar.Picks = lcUnread, lcUnread
	return map[string]templ.Component{
		"picked alloc cycle": allocCycleFormPage(cycle), "picked alloc post": allocPostFormPage(post), "picked alloc run": allocRunFormPage(run),
		"picked alloc key": allocKeyFormPage(key), "picked alloc runs": allocRunsPage(runs), "picked alloc values": allocKeyDocumentPage(values),
		"unread alloc run": allocRunFormPage(unread), "unread alloc runs": allocRunsPage(bar),
		"picked alloc values of none": allocPeriodFilter(AllocKeyPage{Picks: lcPeriods}),
	}
}

// lcPlanPicks are the plans' lists in company e1, read; periods with the
// numbers of its periods for a form whose lines name one.
func lcPlanPicks(periods bool) CostPlanPicks {
	p := CostPlanPicks{Company: "e1", Period: PeriodPicks{Years: pickYears}, Centers: listedOf(LookupCostCenter), Profits: listedOf(LookupProfitCenter),
		Accounts: listedOf(LookupAccount)}
	if periods {
		p.Period.Periods = pickPeriods
	}
	return p
}

// lcPlanComponents are the plans' forms and filters with their lists.
func lcPlanComponents() map[string]templ.Component {
	batch, copied, upload := costPlanBatchOf(true), costPlanCopyOf(false), costPlanUploadOf(false)
	batch.Picks, copied.Years, upload.Years = lcPlanPicks(true), pickYears, pickYears
	lines, version, alone := costPlanLinesOf(), costPlanPageOf(true), costPlanFilters(true)
	lines.Filters.Picks, version.Filters.Picks, alone.Picks, alone.Companies = lcPlanPicks(false), lcPlanPicks(false), lcPlanPicks(false), nil
	unread, bar := costPlanBatchOf(true), costPlanLinesOf()
	unread.Picks = CostPlanPicks{Company: "e1", Period: lcUnread, Centers: unreadOf(LookupCostCenter), Profits: unreadOf(LookupProfitCenter),
		Accounts: unreadOf(LookupAccount)}
	bar.Filters.Picks = unread.Picks
	return map[string]templ.Component{
		"picked plan batch": costPlanBatchPage(batch), "picked plan copy": costPlanCopyPage(copied), "picked plan upload": costPlanUploadPage(upload),
		"picked plan lines": costPlanLinesPage(lines), "picked plan version": costPlanDocumentPage(version),
		"picked plan lines of one company": costPlanLineFilters(alone), "picked plan version of none": costPlanDocumentPage(CostPlanPage{Filters: alone}),
		"unread plan batch": costPlanBatchPage(unread), "unread plan lines": costPlanLinesPage(bar),
	}
}

// lcOrderPicks are an internal order's lists in company e1: read, or
// those of a person who may not read them.
func lcOrderPicks(read bool) IntOrderPicks {
	if !read {
		return IntOrderPicks{Company: "e1", Centers: unreadOf(LookupCostCenter), Orders: unreadOf(LookupInternalOrder),
			Types: unreadOf(LookupInternalOrderType), Years: unreadOf(LookupFiscalYear)}
	}
	return IntOrderPicks{Company: "e1", Centers: listedOf(LookupCostCenter), Orders: listedOf(LookupInternalOrder), Years: pickYears,
		Types: listedOf(LookupInternalOrderType, ds.Entry{Code: "INV", Name: "Investment"}, ds.Entry{Code: "OVH", Name: "Overhead"})}
}

// lcOrderComponents are the internal orders' forms and filters with
// their lists.
func lcOrderComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for name, read := range map[string]bool{"picked": true, "unread": false} {
		picks := lcOrderPicks(read)
		fresh, form, sent, list, doc := intOrderNewOf(false), intOrderFormOf(false), intOrderFormOf(true), intOrderListOf(true), intOrderPageOf(true)
		fresh.Picks, form.Picks, sent.Picks, list.Types, doc.Years = picks, picks, picks, picks.Types, picks.Years
		fresh.Values[FieldIntOrderType], list.Filters.Type = "OVH", "INV"
		form.Values[FieldIntOrderYear], form.Values[FieldIntOrderTarget], form.Values[FieldIntOrderCenter] = "2026", "IO-2", "2000"
		out[name+" new order"], out[name+" order budget"] = newIntOrderPage(fresh), IntOrderSetBudget(signedIn(), sent)
		out[name+" order change"], out[name+" order transfer"] = IntOrderChangeBudget(signedIn(), form), IntOrderTransferBudget(signedIn(), form)
		out[name+" order rule"], out[name+" orders"], out[name+" order"] = IntOrderSetRule(signedIn(), form), intOrdersPage(list), intOrderDocument(doc)
	}
	return out
}

// lcSettleComponents are the settlements' forms with their lists.
func lcSettleComponents() map[string]templ.Component {
	one, run, typed, asked := settleFormOf(false), settleRunFormOf(true), settleFormOf(false), settleRunFormOf(false)
	one.Picks, run.Picks, typed.Picks, asked.Picks = lcPeriods, lcPeriods, lcUnread, lcUnread
	one.Period = "3"
	return map[string]templ.Component{"picked settle form": settleFormPage(one), "picked settle run": settleRunFormPage(run),
		"unread settle form": settleFormPage(typed), "unread settle run": settleRunFormPage(asked)}
}

// lcReportComponents are the Controlling reports' filters with their
// lists: with the choice of a company, without it, and those of a
// person who may not read the lists.
func lcReportComponents() map[string]templ.Component {
	picks := CoReportPicks{Company: "e1", Period: lcPeriods, Accounts: listedOf(LookupAccount), Customers: listedOf(LookupCustomer)}
	chosen, alone, unread, plain := coReportFilters(CoReportCost), coReportFilters(CoReportCost), coReportFilters(CoReportCost), CoReportFilters{Picks: picks}
	chosen.Picks, alone.Picks, alone.Companies = picks, picks, nil
	unread.Picks = CoReportPicks{Company: "e1", Period: lcUnread, Accounts: unreadOf(LookupAccount), Customers: unreadOf(LookupCustomer)}
	return map[string]templ.Component{"picked report": coReportFilterBar(chosen), "picked report of one company": coReportFilterBar(alone),
		"unread report": coReportFilterBar(unread), "picked report of none": coReportFilterBar(plain)}
}

// lcCenterComponents are a cost center's forms with the categories:
// read, and those of a person who may not read them.
func lcCenterComponents() map[string]templ.Component {
	read := listedOf(LookupCostCenterCategory, ds.Entry{Code: "ADMIN", Name: "Administration"}, ds.Entry{Code: "SALES", Name: "Sales"})
	fresh, move, typed, moved := centerFormOf(false), centerRequestOf(CenterMove, false), centerFormOf(false), centerRequestOf(CenterMove, false)
	fresh.Categories, move.Categories = read, read
	typed.Categories, moved.Categories = unreadOf(LookupCostCenterCategory), unreadOf(LookupCostCenterCategory)
	fresh.Values[FieldCenterCategory], move.Values[FieldCenterCategory], typed.Values[FieldCenterCategory] = "SALES", "ADMIN", "SALES"
	return map[string]templ.Component{"picked center": centerFormPage(fresh), "picked center move": centerRequestPage(move),
		"unread center": centerFormPage(typed), "unread center move": centerRequestPage(moved)}
}

// lcPickComponents are the lane's forms and filters with their lists.
func lcPickComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for _, family := range []map[string]templ.Component{lcAllocComponents(), lcPlanComponents(), lcOrderComponents(), lcSettleComponents(), lcReportComponents(), lcCenterComponents()} {
		for name, c := range family {
			out[name] = c
		}
	}
	return out
}

// lcControl is what a page of the lane's holds of a control.
type lcControl struct {
	page, id string
	wants    []string
}

// lcCheck holds the pages to what their controls and they themselves
// hold, and to what they hold no longer.
func lcCheck(t *testing.T, controls []lcControl, holds, lacks map[string][]string) {
	t.Helper()
	pages := map[string]string{}
	for name, c := range lcPickComponents() {
		pages[name] = markup(t, c)
	}
	for _, tc := range controls {
		got := field(t, pages[tc.page], tc.id)
		for _, want := range tc.wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s, %s: got %s, want %s in it", tc.page, tc.id, got, want)
			}
		}
	}
	for page, wants := range holds {
		for _, want := range wants {
			if !strings.Contains(pages[page], want) {
				t.Errorf("%s: got no %s in the page", page, want)
			}
		}
	}
	for page, unwanted := range lacks {
		for _, no := range unwanted {
			if strings.Contains(pages[page], no) {
				t.Errorf("%s: got %s in the page, want none", page, no)
			}
		}
	}
}

// TestAllocationPickLists: on the allocations' screens a person who
// reads the lists types no code of one. A cycle's sender, its assessment
// account and each receiver, and a posting's cost centers, are searched
// in the company's list, asked with the company's id since no field of
// the form chooses it, and the form draws no suggestions of its own; a
// run's and a posting's fiscal year and period, and a key figure's unit,
// are drop-downs; the runs' and a key figure's filters offer every year
// and period. A person who may not read a list types the field, which
// says so in a form and stays as it was in a filter bar.
func TestAllocationPickLists(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked alloc cycle", "alloc-cycle-sender", []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=c1"`, `aria-required="true"`}},
		{"picked alloc cycle", "alloc-cycle-account", []string{`data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=c1"`}},
		{"picked alloc cycle", "line-1-receiver", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=c1"`, `value="2000"`}},
		{"picked alloc cycle", "alloc-cycle-basis-accounts-1", []string{`<input`, `name="basis_accounts"`, `data-erp-pick="search"`,
			`hx-get="/lookups/account?legal_entity_id=c1"`, `value="699000"`}},
		{"picked alloc post", "line-1-cost_center", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=c1"`}},
		{"picked alloc post", "alloc-post-year", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		{"picked alloc post", "alloc-post-period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc run", "alloc-run-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc run", "alloc-run-period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc key", "alloc-key-unit", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		{"picked alloc runs", "alloc-runs-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc runs", "alloc-runs-period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc values", "alloc-key-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked alloc values", "alloc-key-period", []string{`<select`, `data-erp-pick="list"`}},
		{"unread alloc run", "alloc-run-year", []string{`<input`, `data-erp-pick="typed"`, `inputmode="numeric"`}},
		{"unread alloc runs", "alloc-runs-period", []string{`<input`, `inputmode="numeric"`}},
	}, map[string][]string{
		"picked alloc run":    {`<option selected value="2026">2026 2026-01-01/2026-12-31</option>`, `<option selected value="">Choose</option>`},
		"picked alloc key":    {`<option value="M2">M2 Square metre</option>`},
		"picked alloc runs":   {`<option value="">All</option>`, `<option selected value="11">11</option>`},
		"picked alloc values": {`<option selected value="2026">`},
		"unread alloc run":    {"You may not see this list: type the code."},
	}, map[string][]string{
		"picked alloc cycle": {`id="alloc-centers"`, `id="alloc-accounts"`, `list="alloc-centers"`},
		"picked alloc post":  {`id="alloc-centers"`},
		"picked alloc run":   {"A regular posting period"},
		"picked alloc key":   {"A unit of measure's code"},
		"unread alloc runs":  {"You may not see this list", `data-erp-pick`},
	})
}

// TestCostPlanPickLists: on the plans' screens a person who reads the
// lists types no code of one. The batch form's year and each line's
// period are drop-downs of the company's, a line's cost center, profit
// center and account searches of its lists, asked with the company's id,
// and the form draws no suggestions of its own; the copy's and the
// file's year are asked for again when the form's company changes; the
// lines' filters search the three codes with the bar's company, or the
// page's own without the choice of one, and say nothing of typing. A
// person who may not read a list types the field: the form says so, the
// bar's field stays as it was, hint and all.
func TestCostPlanPickLists(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked plan batch", "costplan-batch-year", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		{"picked plan batch", "costplan-line-2-line_cost_center", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=e1"`, `value="1000"`}},
		{"picked plan batch", "costplan-line-1-line_profit_center", []string{`data-erp-pick="search"`, `hx-get="/lookups/profit-center?legal_entity_id=e1"`}},
		{"picked plan batch", "costplan-line-1-line_account", []string{`data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=e1"`}},
		{"picked plan batch", "costplan-line-1-line_period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked plan copy", "costplan-copy-year", []string{`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#costplan-copy-company"`}},
		{"picked plan upload", "costplan-upload-year", []string{`<select`, `hx-include="#costplan-upload-company"`}},
		{"picked plan lines", "costplan-lines-year", []string{`<select`, `hx-include="#costplan-lines-company"`}},
		{"picked plan lines", "costplan-lines-cost", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#costplan-lines-company"`, `value="1000"`}},
		{"picked plan lines", "costplan-lines-profit", []string{`data-erp-pick="search"`, `hx-get="/lookups/profit-center"`}},
		{"picked plan lines", "costplan-lines-account", []string{`data-erp-pick="search"`, `hx-get="/lookups/account"`}},
		{"picked plan lines of one company", "costplan-lines-account", []string{`hx-get="/lookups/account?legal_entity_id=e1"`}},
		{"picked plan lines of one company", "costplan-lines-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked plan version", "costplan-year", []string{`<select`, `hx-include="#costplan-company"`}},
		{"unread plan batch", "costplan-batch-year", []string{`<input`, `data-erp-pick="typed"`}},
		{"unread plan batch", "costplan-line-1-line_cost_center", []string{`<input`, `data-erp-pick="typed"`, `list="costplan-centers"`}},
		{"unread plan batch", "costplan-line-1-line_period", []string{`<input`, `inputmode="numeric"`}},
		{"unread plan lines", "costplan-lines-cost", []string{`<input`, `name="cost_center"`}},
	}, map[string][]string{
		"picked plan batch": {`<option selected value="2026">2026 2026-01-01/2026-12-31</option>`, `<option value="3">3</option>`},
		"unread plan batch": {`id="costplan-centers"`, "You may not see this list: type the code."},
		"unread plan lines": {"Its code, such as 1000."},
	}, map[string][]string{
		"picked plan batch": {`id="costplan-centers"`, `id="costplan-accounts"`, `list="costplan-centers"`},
		"picked plan lines": {"Its code, such as 1000.", "Its number, such as 610000."},
		"unread plan lines": {"You may not see this list", `data-erp-pick`},
	})
}

// TestInternalOrderPickLists: on the internal orders' screens a person
// who reads the lists types no code of one. A new order's cost center
// is a search of the cost centers of the company the form chooses, its
// type a drop-down of that company's types, both asked again when the
// company changes; an order's forms, which choose no company, ask with
// the order's: the rule's receiver searches its cost centers, a
// transfer's order its internal orders, one not released among them,
// and a budget's year, on its field and on each line, is a drop-down of
// its fiscal years, empty for none. The list filters by a type chosen,
// the order's page shows a year chosen. The hints that say what a field
// means stay. A person who may not read a list types the field: a form
// says so, the list's bar keeps the field as it was.
func TestInternalOrderPickLists(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked new order", "intorder-new-center", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#intorder-new-company"`,
			`value="1000"`, `aria-required="true"`}},
		{"picked new order", "intorder-new-type", []string{`<select`, `data-erp-pick="list"`, `hx-get="/lookups/internal-order-type"`,
			`hx-include="#intorder-new-company"`}},
		{"picked order rule", "intorder-receiver", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=e1"`, `value="2000"`,
			`&#34;form&#34;:&#34;1&#34;`}},
		{"picked order transfer", "intorder-target", []string{`data-erp-pick="search"`, `hx-get="/lookups/internal-order?legal_entity_id=e1"`,
			`value="IO-2"`}},
		{"picked order transfer", "intorder-budget-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked order change", "intorder-budget-year", []string{`<select`}},
		{"picked order budget", "intorder-year-1", []string{`<select`, `data-erp-pick="list"`, `name="year_1"`}},
		{"picked order budget", "intorder-year-2", []string{`<select`, `aria-invalid="true"`}},
		{"picked orders", "intorder-type", []string{`<select`, `name="order_type"`}},
		{"picked order", "intorder-year", []string{`<select`, `name="fiscal_year"`}},
		{"unread new order", "intorder-new-center", []string{`<input`, `data-erp-pick="typed"`}},
		{"unread new order", "intorder-new-type", []string{`<input`, `data-erp-pick="typed"`, `value="OVH"`}},
		{"unread order transfer", "intorder-target", []string{`<input`, `data-erp-pick="typed"`}},
		{"unread order budget", "intorder-year-1", []string{`<input`, `inputmode="numeric"`, `value="2026"`}},
		{"unread orders", "intorder-type", []string{`<input`, `value="INV"`}},
		{"unread order", "intorder-year", []string{`<input`, `data-erp-pick="typed"`}},
	}, map[string][]string{
		"picked new order":      {`<option selected value="OVH">OVH Overhead</option>`, "numbers the order from its range."},
		"picked order transfer": {`<option selected value="2026">`, "Only when both orders have budgets by fiscal year.", "Its code; it needs a budget of its own."},
		"picked orders":         {`<option selected value="INV">INV Investment</option>`},
		"unread new order":      {"You may not see this list: type the code."},
	}, map[string][]string{
		"picked order transfer": {`&#34;form&#34;`}, // its search is one among what exists: an order not released too
		"unread orders":         {"You may not see this list", `data-erp-pick`},
	})
}

// TestSettlementPickLists: a settlement's and a run's fiscal year and
// period are chosen from the company's years and period numbers, a
// run's years asked again when its company changes; the period keeps
// the hint that says what it means and the year loses the one that
// says how it is typed. A person who may not read the lists types both,
// and is told so.
func TestSettlementPickLists(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked settle form", "settle-year", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		{"picked settle form", "settle-period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked settle run", "settle-run-year", []string{`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#settle-run-company"`}},
		{"picked settle run", "settle-run-period", []string{`<select`, `name="period"`}},
		{"unread settle form", "settle-year", []string{`<input`, `data-erp-pick="typed"`, `inputmode="numeric"`}},
		{"unread settle run", "settle-run-period", []string{`<input`, `data-erp-pick="typed"`}},
	}, map[string][]string{
		"picked settle form": {`<option selected value="3">3</option>`, "The period the costs are settled up to."},
		"unread settle form": {"As 2026.", "You may not see this list: type the code."},
	}, map[string][]string{
		"picked settle form": {"As 2026."},
	})
}

// TestCoReportPickLists: a Controlling report's fiscal year is chosen
// from the company's years, asked again when the bar's company changes,
// its periods from the year's, every period the empty choice, and its
// account and customer are searched in the company's lists, as a
// filter's: nothing says how a code is typed. Without the choice of a
// company the lists are asked with the report's own. A person who may
// not read the lists keeps the bar as it was.
func TestCoReportPickLists(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked report", "co-year", []string{`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#co-company"`}},
		{"picked report", "co-from", []string{`<select`, `name="period_from"`}},
		{"picked report", "co-to", []string{`<select`, `name="period_to"`}},
		{"picked report", "co-account", []string{`data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#co-company"`, `value="520000"`}},
		{"picked report", "co-customer", []string{`data-erp-pick="search"`, `hx-get="/lookups/customer"`, `hx-include="#co-company"`}},
		{"picked report of one company", "co-account", []string{`hx-get="/lookups/account?legal_entity_id=e1"`}},
		{"picked report of one company", "co-customer", []string{`hx-get="/lookups/customer?legal_entity_id=e1"`}},
		{"unread report", "co-year", []string{`<input`, `value="2026"`}},
		{"unread report", "co-account", []string{`<input`, `value="520000"`}},
	}, map[string][]string{
		"picked report": {`<option selected value="6">6</option>`},
		"unread report": {"1 to 16; empty for every period", "An account&#39;s number"},
	}, map[string][]string{
		"picked report": {"1 to 16; empty for every period", "An account&#39;s number", "A customer&#39;s number", `&#34;form&#34;`},
		"unread report": {"You may not see this list", `data-erp-pick`},
	})
}

// TestCostCenterCategoryPickList: a new cost center's category, and the
// one a move asks for, are chosen from the tenant's categories; a move's
// empty choice still means the category stays, and says so. A person
// who may not read the list types the category, and is told so.
func TestCostCenterCategoryPickList(t *testing.T) {
	t.Parallel()
	lcCheck(t, []lcControl{
		{"picked center", "center-category", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		{"picked center move", "center-category", []string{`<select`, `data-erp-pick="list"`}},
		{"unread center", "center-category", []string{`<input`, `data-erp-pick="typed"`, `value="SALES"`}},
		{"unread center move", "center-category", []string{`<input`, `data-erp-pick="typed"`}},
	}, map[string][]string{
		"picked center":      {`<option selected value="SALES">SALES Sales</option>`},
		"picked center move": {`<option selected value="ADMIN">ADMIN Administration</option>`, "Empty: the category stays as it is."},
		"unread center":      {"such as ADMIN or SALES", "You may not see this list: type the code."},
	}, map[string][]string{
		"picked center": {"such as ADMIN or SALES"},
	})
}
