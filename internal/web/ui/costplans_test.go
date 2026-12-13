package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// costPlanComponents are the lane costplans's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func costPlanComponents() map[string]templ.Component {
	r := refusal()
	f := costPlanFilters(true)
	return map[string]templ.Component{
		"CostPlans":                 CostPlans(signedIn(), costPlanList(true)),
		"costplans plain":           costPlansPage(costPlanList(false)),
		"costplans refused":         costPlansPage(CostPlanList{Refusal: &r}),
		"costplans code wrong":      costPlansPage(CostPlanList{Code: "x!", CodeError: i18n.CostPlanCodeInvalid}),
		"CostPlanDocument":          CostPlanDocument(signedIn(), costPlanPageOf(true)),
		"costplan plain":            costPlanDocumentPage(costPlanPageOf(false)),
		"costplan no company":       costPlanDocumentPage(CostPlanPage{NoCompany: true, Why: i18n.CostPlanNotYours}),
		"costplan lines refused":    costPlanDocumentPage(CostPlanPage{LinesError: &r, Filters: f}),
		"costplan filter wrong":     costPlanDocumentPage(CostPlanPage{Filters: CostPlanFilters{Year: "x", Errors: map[string]i18n.Key{FieldYear: i18n.ConsolYearInvalid}}}),
		"CostPlanFormPage":          CostPlanFormPage(signedIn(), CostPlanForm{CSRF: "c", Key: "k", Refusal: &r, Values: map[string]string{FieldCostPlanCode: "x"}, Errors: map[string]FormSaid{FieldCostPlanCode: {Key: i18n.CostPlanCodeInvalid}}}),
		"costplan form plain":       costPlanFormPage(CostPlanForm{CSRF: "c", Key: "k", Values: map[string]string{}}),
		"costplan form barred":      costPlanFormPage(CostPlanForm{Barred: true}),
		"CostPlanCopyPage":          CostPlanCopyPage(signedIn(), costPlanCopyOf(false)),
		"costplan copy replace":     costPlanCopyPage(costPlanCopyOf(true)),
		"costplan copy barred":      costPlanCopyPage(CostPlanCopyForm{ID: "1", Barred: true}),
		"costplan copy no target":   costPlanCopyPage(CostPlanCopyForm{ID: "1", Code: "PLAN", NoTarget: true, Refusal: &r}),
		"CostPlanLinesPage":         CostPlanLinesPage(signedIn(), costPlanLinesOf()),
		"costplan lines plain":      costPlanLinesPage(CostPlanLines{Filters: CostPlanFilters{Year: "2026"}}),
		"costplan lines none":       costPlanLinesPage(CostPlanLines{NoCompany: true}),
		"costplan lines refused2":   costPlanLinesPage(CostPlanLines{Refusal: &r}),
		"costplan lines wrong":      costPlanLinesPage(CostPlanLines{Wrong: true, Filters: f}),
		"CostPlanUploadPage":        CostPlanUploadPage(signedIn(), costPlanUploadOf(true)),
		"costplan upload plain":     costPlanUploadPage(costPlanUploadOf(false)),
		"costplan upload barred":    costPlanUploadPage(CostPlanUploadForm{Barred: true}),
		"CostPlanBatchPage":         CostPlanBatchPage(signedIn(), costPlanBatchOf(true)),
		"costplan batch plain":      costPlanBatchPage(costPlanBatchOf(false)),
		"costplan batch barred":     costPlanBatchPage(CostPlanBatchForm{Barred: true}),
		"costplan batch no company": costPlanBatchPage(CostPlanBatchForm{NoCompany: true, Refusal: &r}),
		"costplan batch choice":     costPlanBatchPage(CostPlanBatchForm{Companies: []Option{{Value: "e1", Text: "2000 Acme"}}, Versions: []Option{{Value: "v1", Text: "PLAN Budget", Selected: true}, {Value: "v2", Text: "FC"}}}),
	}
}

// costPlanList is the versions' list: an open and a locked version with
// a next page and the way to a new one, or one row alone.
func costPlanList(full bool) CostPlanList {
	row := CostPlanRow{Path: "/plan-categories/1", Code: "PLAN", Name: "Budget", Updated: day}
	if !full {
		return CostPlanList{Rows: []CostPlanRow{row}}
	}
	locked := row
	locked.Code, locked.Locked = "FC", true
	return CostPlanList{Code: "PLAN", Rows: []CostPlanRow{row, locked}, More: "/plan-categories?page=t", New: "/plan-categories/new"}
}

// costPlanFilters are the lines' filters: with companies, versions, the
// codes typed, a batch and an error, or the year alone.
func costPlanFilters(full bool) CostPlanFilters {
	if !full {
		return CostPlanFilters{Year: "2026"}
	}
	return CostPlanFilters{Companies: []Option{{Value: "e1", Text: "Acme", Selected: true}}, Versions: []Option{{Value: "v1", Text: "PLAN Budget"}},
		Year: "2026", CostCenter: "1000", ProfitCenter: "PC1", Account: "610000", Batch: "b1",
		Errors: map[string]i18n.Key{FieldCostPlanAccount: i18n.EntryAccountUnknown}}
}

// costPlanRowsOf are three lines: a cost center's with a quantity, a
// profit center's, and one of the company as a whole.
func costPlanRowsOf() []CostPlanLineRow {
	return []CostPlanLineRow{
		{Period: 1, Version: "PLAN", CostCenter: "1000 Admin", Account: "610000 Office", Amount: Money{Amount: "1200.00", Currency: "EUR"}, Quantity: "3",
			Unit: "EA"},
		{Period: 2, Version: "PLAN", ProfitCenter: "PC1 Retail", Account: "400000 Sales", Amount: Money{Amount: "-500.00", Currency: "EUR"}},
		{Period: 3, Account: "400000 Sales", Amount: Money{Amount: "-20.00", Currency: "EUR"}},
	}
}

// costPlanPageOf is a version: open with its lock, lines and links, or
// locked and bare with its unlock.
func costPlanPageOf(full bool) CostPlanPage {
	cp := CostPlanPage{ID: "1", Code: "PLAN", Name: "Budget", Updated: day, Filters: costPlanFilters(false)}
	if !full {
		cp.Locked, cp.Unlock = true, &CostPlanAction{Action: "/plan-categories/1/unlock", CSRF: "c", ETag: `"2"`, Key: "k"}
		return cp
	}
	r := refusal()
	cp.Filters.Companies = []Option{{Value: "e1", Text: "Acme", Selected: true}}
	cp.Lines, cp.LinesMore, cp.Done, cp.Refusal = costPlanRowsOf(), "/plan-lines?page=t", i18n.CostPlanDoneLocked, &r
	cp.Lock = &CostPlanAction{Action: "/plan-categories/1/lock", CSRF: "c", ETag: `"2"`, Key: "k"}
	cp.Links = CostPlanLinks{Lines: "/plan-lines?plan_category_id=1", New: "/plan-lines/new?plan_category_id=1", Upload: "/plan-lines/upload",
		Copy: "/plan-categories/1/copy", Audit: "/audit?object=1"}
	return cp
}

// costPlanCopyOf is the copy's form, holding an error, or the question
// whether to replace the target's plan.
func costPlanCopyOf(replace bool) CostPlanCopyForm {
	r := refusal()
	return CostPlanCopyForm{ID: "1", Code: "PLAN", Name: "Budget", CSRF: "c", Key: "k", ETag: `"2"`, Refusal: &r, Replace: replace,
		Targets: []Option{{Value: "v2", Text: "FC Forecast"}}, Companies: []Option{{Value: "e1", Text: "Acme"}},
		Values: map[string]string{FieldCostPlanTarget: "v2", FieldCompany: "e9", FieldYear: "2026", FieldCostPlanPercentage: "x"},
		Errors: map[string]FormSaid{FieldCostPlanPercentage: {Key: i18n.CostPlanPercentageInvalid}}}
}

// costPlanLinesOf is the lines' list with every notice and its two ways
// of planning.
func costPlanLinesOf() CostPlanLines {
	f := costPlanFilters(true)
	f.Errors = nil
	return CostPlanLines{Filters: f, Rows: costPlanRowsOf(), More: "/plan-lines?page=t", New: "/plan-lines/new", Upload: "/plan-lines/upload",
		AllLines: "/plan-lines?fiscal_year=2026", Done: i18n.CostPlanDoneApplied}
}

// costPlanUploadOf is the file's form: refused with its rows and a file
// error, or fresh.
func costPlanUploadOf(full bool) CostPlanUploadForm {
	f := CostPlanUploadForm{CSRF: "c", Key: "k", BatchKey: "web-1", Year: "2026", Companies: []Option{{Value: "e1", Text: "Acme"}},
		Versions: []Option{{Value: "v1", Text: "PLAN Budget"}}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Again = &r, true
	f.Rows = []CostPlanUploadRow{{Row: "2", Column: "account", Reason: "unknown"}}
	f.Errors = map[string]FormSaid{FieldFile: {Key: i18n.CostPlanFileTooLarge}, FieldYear: {Code: "x"}}
	return f
}

// costPlanBatchOf is the batch form of a company: with lines in error, a
// refusal and suggestions, or fresh with no line to add.
func costPlanBatchOf(full bool) CostPlanBatchForm {
	f := CostPlanBatchForm{Company: "e1", CompanyName: "2000 Acme", Currency: "EUR", CSRF: "c", Key: "k", BatchKey: "web-1", Year: "2026",
		Versions: []Option{{Value: "v1", Text: "PLAN Budget"}}, Lines: []CostPlanBatchLine{{No: 1, Values: map[string]string{}}}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.CanAdd, f.LinesError = &r, true, i18n.CostPlanLinesNeeded
	f.Errors = map[string]FormSaid{FieldPlanVersion: {Key: i18n.CostPlanVersionNeeded}}
	f.Accounts, f.Centers = []Option{{Value: "610000", Text: "610000 Office"}}, []Option{{Value: "1000", Text: "1000 Admin"}}
	f.Lines = append(f.Lines, CostPlanBatchLine{No: 2, Values: map[string]string{FieldCostPlanLineCost: "1000", FieldCostPlanLineAmount: "x"},
		Errors: map[string]FormSaid{FieldCostPlanLineAmount: {Key: i18n.EntryAmountInvalid}, FieldCostPlanLineAccount: {Code: "unknown"}}})
	return f
}

// TestCostPlanForms: each form posts what its operation needs: the CSRF
// token first, the version's ETag as If-Match where the API takes one,
// the form's own idempotency key, the batch's key where it has one, and
// the fields the person fills.
func TestCostPlanForms(t *testing.T) {
	act := CostPlanAction{Action: "/plan-categories/1/lock", CSRF: "c", ETag: `"2"`, Key: "k"}
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"lock": {costPlanActions(CostPlanPage{Lock: &act}), "csrf_token if_match idempotency_key", "costplan-lock-button"},
		"new":  {costPlanFormPage(CostPlanForm{CSRF: "c", Key: "k"}), "csrf_token idempotency_key code name", "costplan-save"},
		"copy": {costPlanCopyPage(costPlanCopyOf(false)), "csrf_token if_match idempotency_key target_plan_category_id legal_entity_id fiscal_year percentage",
			"costplan-copy-save"},
		"replace": {costPlanCopyPage(costPlanCopyOf(true)), "csrf_token if_match idempotency_key target_plan_category_id legal_entity_id fiscal_year " +
			"percentage replace", "costplan-replace-button"},
		"upload": {costPlanUploadPage(costPlanUploadOf(false)), "csrf_token idempotency_key batch_key plan_category_id legal_entity_id fiscal_year file",
			"costplan-upload-save"},
		"batch": {costPlanBatchPage(costPlanBatchOf(false)), "csrf_token idempotency_key legal_entity_id batch_key plan_category_id fiscal_year " +
			"line_cost_center line_profit_center line_account line_period line_amount line_remove", "costplan-batch-save"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"2"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			if got, has := values[FieldCostPlanBatchKey]; has && got != "web-1" {
				t.Errorf("batch key: got %q, want the form's", got)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestCostPlanShows: a version's page offers its lock or its unlock (the
// dangerous kind) and its links, and lists its lines with the dash where
// a line has no center; the replace is the dangerous kind and keeps what
// was typed; the batch form names the currency the amounts are in; the
// file's refused rows are listed; the lines' list leads back to every
// line from a batch's.
func TestCostPlanShows(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"open":    {costPlanDocumentPage(costPlanPageOf(true)), []string{`id="costplan-lock-button"`, `href="/plan-categories/1/copy"`, `href="/plan-lines/new?plan_category_id=1"`, "1000 Admin", "(500.00)", `href="/plan-lines?page=t"`, "The version was locked."}},
		"locked":  {costPlanDocumentPage(costPlanPageOf(false)), []string{`id="costplan-unlock-button"`, "erp-btn--danger", "Locked"}},
		"replace": {costPlanCopyPage(costPlanCopyOf(true)), []string{"erp-btn--danger", "FC Forecast", "e9", `value="true"`, "Replace the target"}},
		"batch":   {costPlanBatchPage(costPlanBatchOf(true)), []string{"Amounts are in EUR", `list="costplan-accounts"`, "Refused by the ERP (unknown).", `id="costplan-batch-add"`}},
		"upload":  {costPlanUploadPage(costPlanUploadOf(true)), []string{"The rows refused", "unknown", "larger than 1 MB", `enctype="multipart/form-data"`}},
		"lines":   {costPlanLinesPage(costPlanLinesOf()), []string{"Show every line", `name="plan_batch_id" type="hidden" value="b1"`, "The batch was applied", `href="/plan-lines/upload"`}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q in %s", want, got)
				}
			}
		})
	}
	if n := strings.Count(markup(t, costPlanDocumentPage(costPlanPageOf(false))), `method="post"`); n != 1 {
		t.Errorf("a locked version: got %d forms that post, want its unlock alone", n)
	}
}

// TestCostPlanPaths: the lane's addresses, empty filters left out.
func TestCostPlanPaths(t *testing.T) {
	for got, want := range map[string]string{
		CostPlanCopyPath("1"): "/plan-categories/1/copy",
		PlanLinesFor(url.Values{FieldCompany: {"e1"}, FieldPlanVersion: {""}}): "/plan-lines?legal_entity_id=e1",
		NewPlanLinesFor(url.Values{FieldPlanVersion: {"v1"}}):                  "/plan-lines/new?plan_category_id=v1",
		UploadPlanLinesFor(url.Values{}):                                       "/plan-lines/upload",
		PlanCategoriesFor(url.Values{FieldPage: {"t"}}):                        "/plan-categories?page=t",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
