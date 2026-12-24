package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scrcloseComponents are the screens lane scrclose added (PO 2026-12-22:
// a screen for every operation), with the variants their branches need:
// components() takes them in, so TestComponentsRender runs every branch.
func scrcloseComponents() map[string]templ.Component {
	r := refusal()
	assigned := closePage(true)
	task := *assigned.Task
	task.Assign = assignFormOf("", true)
	assigned.Task = &task
	year := yearClosePage(true)
	year.Assign = assignFormOf(i18n.ClosingAssignTaskNeeded, false)
	entry := entryForm(false)
	entry.CanTemplate, entry.TemplateName = true, "Stationery"
	tp := templatePage(true)
	tp.Change = templateChangeFormOf("bimonthly")
	plain := templatePage(true)
	plain.Change = templateChangeFormOf("")
	out := map[string]templ.Component{
		"entry as a template":      EntryFormPage(signedIn(), entry),
		"template change":          Template(signedIn(), tp),
		"template change plain":    Template(signedIn(), plain),
		"close assign":             CloseCockpit(signedIn(), assigned),
		"year close assign":        YearClose(signedIn(), year),
		"CloseCalendar":            CloseCalendar(signedIn(), CloseCalendarPage{Filters: CalendarFilters{Companies: []Option{{Value: "c", Text: "Acme"}}}, Calendar: calendarOf()}),
		"calendar without company": CloseCalendar(signedIn(), CloseCalendarPage{}),
		"calendar year wrong":      CloseCalendar(signedIn(), CloseCalendarPage{Filters: CalendarFilters{Year: "26", YearError: i18n.PeriodYearInvalid}}),
		"calendar invalid":         CloseCalendar(signedIn(), CloseCalendarPage{Invalid: true}),
		"calendar refused":         CloseCalendar(signedIn(), CloseCalendarPage{Refusal: &r}),
	}
	for name, c := range varCommentComponents() {
		out[name] = c
	}
	for name, c := range groupComponents() {
		out[name] = c
	}
	for name, c := range auditComponents() {
		out[name] = c
	}
	return out
}

// templateChangeFormOf is a template's change on a schedule of the
// frequency, every field wrong.
func templateChangeFormOf(frequency string) *TemplateChangeForm {
	return &TemplateChangeForm{Action: "/templates/1/change", CSRF: "c", ETag: `"3"`, Key: "k", Name: "Rent", Frequency: frequency, Day: "32",
		Errors: map[string]i18n.Key{FieldDayOfMonth: i18n.TemplateDayInvalid}}
}

// varCommentComponents are the variance comments' views: the list with its
// filters and without, the comment proposed and decided, and the report
// with its comment form.
func varCommentComponents() map[string]templ.Component {
	r := refusal()
	m := Money{Amount: "-25.00", Currency: "EUR"}
	h := closePage(false).Header
	row := VarCommentRow{Path: "/variance-comments/1", Account: "520000 Office supplies", Basis: Label{Key: i18n.ClosingBasisPriorPeriod},
		Status: Label{Key: i18n.ClosingCommentStatusProposed}, Text: "Courier", Author: Name{Text: "Close agent", Agent: true}, Variance: m, Created: day}
	stale := row
	stale.Stale, stale.Status = true, Label{Raw: "archived"}
	list := VarCommentList{Header: h, Action: "/closing/1/comments", Back: "/closing/1", Status: "proposed", Basis: "prior_period", Account: "a1",
		Rows: []VarCommentRow{row, stale}, More: "/closing/1/comments?page=t", ReportOfAll: "/closing/1/comments"}
	proposed := VarCommentPage{Close: "/closing/1", Comments: "/closing/1/comments", Company: "Acme GmbH", Year: 2026, Period: 3, Account: "520000 Office supplies",
		Basis: Label{Key: i18n.ClosingBasisPriorPeriod}, Status: Label{Key: i18n.ClosingCommentStatusProposed}, Stale: true, Text: "Courier",
		Author: Name{Text: "Close agent", Agent: true}, Actual: m, Comparison: m, Variance: m, Created: day,
		Citations: []Citation{{Number: "100001", Year: 2026, Posting: day, Path: "/journal/entries/1"}},
		Accept:    &RejectForm{Action: "/variance-comments/1/accept", CSRF: "c", ETag: `"1"`, Key: "k1", TextError: i18n.DecideTooLong},
		Reject:    &RejectForm{Action: "/variance-comments/1/reject", CSRF: "c", ETag: `"1"`, Key: "k2", TextError: i18n.ActionReasonNeeded},
		Done:      i18n.ClosingCommentDoneAccepted, Refusal: &r, Audit: "/reports/audit?object_id=1"}
	decided := proposed
	decided.Accept, decided.Reject, decided.Stale, decided.Refusal, decided.Citations = nil, nil, false, nil, nil
	decided.Status, decided.Edited, decided.ProposedText, decided.DecidedBy, decided.DecidedAt, decided.Reason, decided.Why =
		Label{Key: i18n.ClosingCommentStatusAccepted}, true, "Courier?", "Dana", &day, "Checked", i18n.ClosingCommentNotYours
	report := variancePage(true)
	report.Comment = &VarCommentForm{Action: "/closing/1/comments", CSRF: "c", Key: "k", Basis: "plan", AccountID: "a1", Account: "520000 Office supplies",
		TextError: i18n.ClosingCommentTextNeeded}
	report.Done = i18n.ClosingCommentDoneWritten
	report.Report.Rows[0].Comments, report.Report.Rows[0].Explain = "/closing/1/comments?account_id=a1", "/closing/1/variances?explain=a1"
	return map[string]templ.Component{
		"VarianceComments":         VarianceComments(signedIn(), list),
		"comments empty":           VarianceComments(signedIn(), VarCommentList{Header: h, Action: "/closing/1/comments", Back: "/closing/1"}),
		"comments refused":         VarianceComments(signedIn(), VarCommentList{Header: h, Refusal: &r, Invalid: true}),
		"VarianceComment":          VarianceComment(signedIn(), proposed),
		"comment decided":          VarianceComment(signedIn(), decided),
		"variances with a comment": Variances(signedIn(), report),
	}
}

// groupComponents are the group chart and the consolidated sheet, full,
// empty and refused.
func groupComponents() map[string]templ.Component {
	r := refusal()
	m := Money{Amount: "12.34", Currency: "EUR"}
	values := ConsolSheetValues{Cost: []Money{m, m, m, m, m, m}, Accumulated: []Money{m, m, m, m, m, m, m, m}}
	sheet := &ConsolSheet{Group: "ACME Acme group", Year: 2026, From: day, To: day, Currency: "EUR", RateType: "M",
		Rows: []ConsolSheetRow{{Code: "MACH", Name: "Machines", Values: values}, {Code: "LAND", Values: values}}, Totals: values,
		Companies: []ConsolSheetCompany{{Company: "2000 Acme GmbH", Role: Label{Key: i18n.ConsolRoleParent}, Currency: "EUR", ClosingRate: "1",
			Closing: m, Accumulated: m, NetBookValue: m}, {Company: "3000 Acme Inc", Role: Label{Raw: "partner"}, Currency: "USD", OpeningRate: "0.91",
			ClosingRate: "0.93", Closing: m, Accumulated: m, NetBookValue: m}}}
	groups := []Option{{Value: "ACME", Text: "ACME Acme group", Selected: true}}
	return map[string]templ.Component{
		"GroupAccounts": GroupAccounts(signedIn(), GroupAccountList{Type: "asset", Role: "cta", More: "/consolidation/accounts?page=t", Rows: []GroupAccountRow{
			{Number: "1000", Name: "Cash", Type: Label{Key: i18n.GroupAccountTypeAsset}, Mapped: 3},
			{Number: "3900", Name: "Reserve", Type: Label{Raw: "memo"}, Role: Label{Raw: "bridge"}, Elimination: "IC1 Receivables"}}}),
		"group accounts empty":   GroupAccounts(signedIn(), GroupAccountList{}),
		"group accounts refused": GroupAccounts(signedIn(), GroupAccountList{Refusal: &r, Invalid: true}),
		"ConsolAssetSheet":       ConsolAssetSheet(signedIn(), ConsolSheetPage{Filters: ConsolSheetFilters{Groups: groups, Year: "2026"}, Sheet: sheet}),
		"consol sheet chosen none": ConsolAssetSheet(signedIn(), ConsolSheetPage{Filters: ConsolSheetFilters{Groups: groups, Year: "26",
			YearError: i18n.PeriodYearInvalid}}),
		"consol sheet refused": ConsolAssetSheet(signedIn(), ConsolSheetPage{Refusal: &r}),
	}
}

// auditComponents are the audit files' list and a file's page in their
// states.
func auditComponents() map[string]templ.Component {
	r := refusal()
	size := int64(20480)
	lines := int32(12)
	row := AuditFileRow{Path: "/tax/audit-files/1", From: day, To: day, Status: Label{Key: i18n.TaxAuditReady}, RequestedBy: "Tariq", Requested: day,
		Size: &size}
	queued := row
	queued.Status, queued.Size = Label{Raw: "paused"}, nil
	ready := AuditFilePage{Registration: "/tax/registrations/1", RegistrationCode: "AE-VAT", Companies: []string{"3000 Acme FZE"}, From: day, To: day,
		Format: "FAFv1.0.0", Status: Label{Key: i18n.TaxAuditReady}, RequestedBy: "Tariq", Requested: day, Ready: &day, SHA256: "ab12",
		Size: &size, Purchases: &lines, Supplies: &lines, Ledger: &lines, Download: "/tax/audit-files/1/content", Done: i18n.TaxAuditDoneQueued}
	uncounted := ready
	uncounted.Purchases, uncounted.Supplies, uncounted.Ledger = nil, nil, nil
	failed := AuditFilePage{Registration: "/tax/registrations/1", From: day, To: day, Status: Label{Key: i18n.TaxAuditFailed},
		Failure: "tax.audit_file_tax_code_unmapped"}
	return map[string]templ.Component{
		"AuditFiles": AuditFiles(signedIn(), AuditFileList{Registration: "/tax/registrations/1", RegistrationCode: "AE-VAT", Rows: []AuditFileRow{row, queued},
			More: "/tax/registrations/1/audit-files?page=t", Done: i18n.TaxAuditDoneQueued,
			Generate:        &AuditGenerateForm{Action: "/tax/registrations/1/audit-files", CSRF: "c", Key: "k", From: "x", FromError: i18n.ActionDateInvalid, ToError: i18n.TaxAuditToBeforeFrom},
			GenerateRefusal: &r}),
		"audit files empty":    AuditFiles(signedIn(), AuditFileList{Registration: "/tax/registrations/1"}),
		"audit files refused":  AuditFiles(signedIn(), AuditFileList{Registration: "/tax/registrations/1", Refusal: &r}),
		"AuditFile":            AuditFile(signedIn(), ready),
		"audit file failed":    AuditFile(signedIn(), failed),
		"audit file uncounted": AuditFile(signedIn(), uncounted),
	}
}

// assignFormOf is a task's assignment, about one task or a choice of
// tasks, with what is wrong with it.
func assignFormOf(err i18n.Key, one bool) *AssignForm {
	f := &AssignForm{Action: "/closing/1/assign", CSRF: "c", ETag: `"7"`, Key: "k", People: []Option{{Value: "p1", Text: "Ada", Selected: true}}, Error: err}
	if one {
		f.Task, f.Unassigned = "REVIEW", true
	} else {
		f.Tasks = []Option{{Value: "REVIEW", Text: "REVIEW Balances reviewed"}}
	}
	return f
}

// calendarOf is a calendar of a period with its close started and one
// without a task due.
func calendarOf() *CalendarYear {
	day := func(m time.Month, d int) *time.Time { t := time.Date(2026, m, d, 0, 0, 0, 0, time.UTC); return &t }
	return &CalendarYear{Company: "2000 Acme GmbH", Ledger: "0L Leading ledger", Year: 2026,
		Weekend: []Label{{Key: i18n.WeekdaySaturday, Raw: "saturday"}, {Raw: "funday"}},
		Periods: []CalendarPeriod{
			{Period: 3, Start: *day(3, 1), End: *day(3, 31), Status: Label{Key: i18n.PeriodStatusClosed}, FirstDue: day(3, 30), LastDue: day(4, 3),
				Close: &CalendarClose{Path: "/closing/1", Status: Label{Key: i18n.ClosingStatusOpen}, Total: 4, Done: 1, Overdue: 2}},
			{Period: 5, Start: *day(5, 1), End: *day(5, 31), Status: Label{Raw: "frozen"}},
		}}
}

// TestScrcloseViews: each screen of the lane shows what it is about.
func TestScrcloseViews(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"assign":          {scrcloseComponents()["close assign"], []string{`action="/closing/1/assign"`, `value="REVIEW"`, "No one", "Assign the task"}},
		"year assign":     {scrcloseComponents()["year close assign"], []string{`name="task"`, "REVIEW Balances reviewed", "Choose a task from the list."}},
		"calendar":        {scrcloseComponents()["CloseCalendar"], []string{"Saturday, funday", `href="/closing/1"`, "Not started", "2026-04-03", "2 overdue"}},
		"as a template":   {scrcloseComponents()["entry as a template"], []string{`formaction="/journal/new/template"`, `value="Stationery"`}},
		"template change": {scrcloseComponents()["template change"], []string{`action="/templates/1/change"`, "No schedule", `value="bimonthly"`}},
		"comments":        {scrcloseComponents()["VarianceComments"], []string{`href="/variance-comments/1"`, "Comment out of date", "Oldest first"}},
		"comment":         {scrcloseComponents()["VarianceComment"], []string{`action="/variance-comments/1/accept"`, `action="/variance-comments/1/reject"`, "100001"}},
		"audit file":      {scrcloseComponents()["AuditFile"], []string{`href="/tax/audit-files/1/content"`, "FAFv1.0.0", "ab12"}},
		"sheet":           {scrcloseComponents()["ConsolAssetSheet"], []string{"MACH", "0.91", "12.34"}},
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
