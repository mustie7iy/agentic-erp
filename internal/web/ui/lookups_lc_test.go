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

// lcPickComponents are the lane's forms and filters with their lists.
func lcPickComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for _, family := range []map[string]templ.Component{lcAllocComponents(), lcPlanComponents()} {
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
		{"picked alloc cycle", "alloc-cycle-basis-accounts", []string{`<input`, `name="basis_accounts"`}},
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
