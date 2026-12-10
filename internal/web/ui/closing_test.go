package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// closingComponents are the lane closing's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func closingComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Closes":             Closes(signedIn(), closeList(true)),
		"closes plain":       closesPage(closeList(false)),
		"closes invalid":     closesPage(CloseList{Invalid: true}),
		"closes refused":     closesPage(CloseList{Refusal: &r, Filters: CloseFilters{Year: "26", YearError: i18n.PeriodYearInvalid}}),
		"close unknown":      labelTag(Label{Raw: "frozen"}, closeTone(Label{Raw: "frozen"})),
		"CloseTasks":         CloseTasks(signedIn(), taskList(true)),
		"tasks plain":        closeTasksPage(taskList(false)),
		"tasks invalid":      closeTasksPage(TaskList{Invalid: true}),
		"tasks refused":      closeTasksPage(TaskList{Refusal: &r}),
		"CloseCockpit":       CloseCockpit(signedIn(), closePage(true)),
		"close plain":        closeDocument(closePage(false)),
		"close check failed": closeNotice(ClosePage{Done: i18n.ClosingDoneFailed, Failed: true}),
		"close not yours":    ds.Group(closeCards(ClosePage{Why: i18n.ClosingSignOffNotYours})...),
		"check failed":       ds.Group(closeCheckResult(CheckResult{At: day, Summary: "1 parked entry"})...),
		"Variances":          Variances(signedIn(), variancePage(true)),
		"variances plain":    variancesPage(variancePage(false)),
		"variances invalid":  variancesPage(VariancePage{Invalid: true, Basis: "plan"}),
		"variances refused":  variancesPage(VariancePage{Refusal: &r, Basis: "prior_year", Rows: RowsUnexplained}),
		"Accruals":           Accruals(signedIn(), accrualList(true)),
		"accruals plain":     accrualsPage(accrualList(false)),
		"accruals invalid":   accrualsPage(AccrualList{Invalid: true}),
		"accruals refused":   accrualsPage(AccrualList{Refusal: &r}),
		"Accrual":            Accrual(signedIn(), accrualPage(true)),
		"accrual plain":      accrualDocument(accrualPage(false)),
		"accrual not yours":  ds.Group(accrualCards(AccrualPage{Why: i18n.ClosingAccrualNotYours})...),
	}
}

// closeList is the closes' list: everything, or a page of one open close.
func closeList(full bool) CloseList {
	open := CloseRow{Path: "/closing/1", Year: 2026, Period: 3, Company: "Acme GmbH", PeriodEnd: day, Status: Label{Key: i18n.ClosingStatusOpen}, Total: 3, Done: 1}
	if !full {
		return CloseList{Rows: []CloseRow{open}}
	}
	r := refusal()
	signed := open
	signed.Status, signed.Overdue, signed.SignedOffBy, signed.SignedOffAt = Label{Key: i18n.ClosingStatusSignedOff}, 2, "Carla", &day
	companies := []Option{{Value: "c1", Text: "Acme", Selected: true}}
	return CloseList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/closing", Current: true}}, Filters: CloseFilters{Companies: companies, Year: "2026"},
		Rows: []CloseRow{open, signed}, More: "/closing?page=t", StartRefusal: &r,
		Start: &CloseStartForm{CSRF: "c", Key: "k", Companies: companies, Year: "2026", Period: "13", PeriodError: i18n.ClosingStartPeriodInvalid}}
}

// taskRow is a task of a list: overdue and waiting, or plain and done.
func taskRow(full bool) TaskRow {
	r := TaskRow{Path: "/closing/1?task=REVIEW#task", Code: "REVIEW", Name: "Balances reviewed", Company: "Acme GmbH", Year: 2026, Period: 3,
		Kind: Label{Key: i18n.ClosingKindManual}, Due: day, Status: Label{Key: i18n.ClosingTaskDone}}
	if full {
		r.Status, r.Overdue, r.Blocked, r.Assignee, r.Selected = Label{Key: i18n.ClosingTaskOpen}, true, true, "Carla", true
	}
	return r
}

// taskList is a worklist: everything, or a page of one task.
func taskList(full bool) TaskList {
	if !full {
		return TaskList{Rows: []TaskRow{taskRow(false)}}
	}
	return TaskList{Views: []StatusTab{{Label: i18n.ClosingViewMine, Path: "/closing/tasks", Current: true}}, More: "/closing/tasks?page=t",
		Filters: TaskFilters{Status: "done", Companies: []Option{{Value: "c1", Text: "Acme"}}}, Rows: []TaskRow{taskRow(true), taskRow(false)}}
}

// closePage is a close: with a done check task and everything about it,
// or plain without a task.
func closePage(full bool) ClosePage {
	h := CloseHeader{Year: 2026, Period: 3, Company: "Acme GmbH", Status: Label{Key: i18n.ClosingStatusOpen}, PeriodEnd: day, ReadDate: day, TimeZone: "UTC",
		Total: 2, Done: 1, Tabs: []StatusTab{{Label: i18n.ClosingTabTasks, Path: "/closing/1", Current: true}}}
	if !full {
		return ClosePage{Header: h, Tasks: []TaskRow{taskRow(false)}, Accruals: "/accruals?close_id=1"}
	}
	r := refusal()
	count := int32(21)
	m := Money{Amount: "25.00", Currency: "EUR"}
	task := TaskDetail{Code: "PARKED", Name: "No parked entries", Kind: Label{Key: i18n.ClosingKindCheck}, Check: &Label{Key: i18n.ClosingCheckNoParked}, Due: day,
		Status: Label{Key: i18n.ClosingTaskDone}, DependsOn: []string{"AP_CUTOFF", "REVIEW"}, BlockedBy: []string{"REVIEW"}, Assignee: "Carla", CompletedBy: "Carla",
		CompletedAt: &day, Note: "Checked twice", Why: i18n.ClosingTaskBlockedWhy,
		Result: &CheckResult{Passed: true, At: day, By: "Carla", Summary: "Nothing parked.", Count: &count, Warnings: []string{"Asset 1 has no depreciation."},
			Found: []Finding{{Name: "Rent accrual", Note: Label{Key: i18n.ClosingFoundPosted}, Amount: &m, Path: "/journal/parked/1"}, {Name: "0L Leading"}}},
		Forms: []TaskForm{{Verb: TaskCheck, Action: "/closing/1/check", CSRF: "c", ETag: `"3"`, Key: "k", Task: "PARKED", Primary: true},
			{Verb: TaskReopen, Action: "/closing/1/reopen", CSRF: "c", ETag: `"3"`, Key: "k", Task: "PARKED", Text: "t", TextError: i18n.ActionReasonNeeded},
			{Verb: TaskComplete, Action: "/closing/1/complete", CSRF: "c", ETag: `"3"`, Key: "k", Task: "PARKED"}}}
	h.Overdue = 1
	return ClosePage{Header: h, Task: &task, Tasks: []TaskRow{taskRow(true), taskRow(false)},
		SignOff:  &SignOffForm{Action: "/closing/1/sign-off", CSRF: "c", ETag: `"3"`, Key: "k", Text: "t", TextError: i18n.DecideTooLong, Primary: true},
		SignOffs: []SignOffView{{By: "Dana", At: day, Note: "March closed", Locked: []string{"0L", "2L"}}, {By: "Dana", At: day}},
		Ledgers:  []CloseLedger{{Name: "0L Leading ledger", Leading: true, Status: Label{Key: i18n.PeriodStatusClosed}, Path: "/close/periods/1"}, {Name: "2L Local"}},
		Accruals: "/accruals?close_id=1", Audit: "/reports/audit?object_id=1", Done: i18n.ClosingDoneCompleted, Refusal: &r}
}

// variancePage is a variance report: against the plan with every kind of
// row, or against a basis the workspace does not know, empty.
func variancePage(full bool) VariancePage {
	h := closePage(false).Header
	m := Money{Amount: "-25.00", Currency: "EUR"}
	if !full {
		return VariancePage{Header: h, Action: "/closing/1/variances", Back: "/closing/1", Basis: "rolling_forecast", Report: &VarianceReport{Ledger: "0L Leading",
			CompareYear: 2026, ComparePeriod: 2, Threshold: m, Actual: m, Comparison: m, Variance: m}}
	}
	row := VarianceRow{Number: "520000", Name: "Office supplies", Actual: m, Comparison: m, Variance: m}
	explained, stale, requires := row, row, row
	explained.Percent, explained.Explained, explained.Comment, explained.CommentBy, explained.Proposed = "12.50", true, "The new office", Name{Text: "Close agent", Agent: true}, 2
	stale.Stale, stale.Comment = true, "Last month's"
	requires.Requires = true
	return VariancePage{Header: h, Action: "/closing/1/variances", Back: "/closing/1", Basis: "plan", Rows: RowsRequiring, Report: &VarianceReport{
		Ledger: "0L Leading", CompareYear: 2026, ComparePeriod: 3, Plan: "PLAN0 Budget", Threshold: m, ThresholdPercent: "10.00", Actual: m, Comparison: m,
		Variance: m, Count: 4, Requiring: 3, Explained: 1, Rows: []VarianceRow{explained, stale, requires, row}, More: "/closing/1/variances?page=t"}}
}

// accrualList is the proposals' list: of one close with totals, or a page
// of one proposal.
func accrualList(full bool) AccrualList {
	m := Money{Amount: "1200.00", Currency: "EUR"}
	row := AccrualRow{Path: "/accruals/1", Description: "Courier of March", Company: "Acme GmbH", Year: 2026, Period: 3, Account: "520000 Office supplies",
		Amount: m, Status: Label{Key: i18n.ClosingAccrualStatusProposed}, Agent: "Close agent"}
	if !full {
		return AccrualList{Rows: []AccrualRow{row}}
	}
	posted := row
	posted.Status, posted.Modified, posted.Supplier = Label{Key: i18n.ClosingAccrualStatusPosted}, true, "Tyrell"
	return AccrualList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/accruals", Current: true}}, More: "/accruals?page=t", Close: "/closing/1",
		Filters: AccrualFilters{Status: "posted", Close: "c1", Companies: []Option{{Value: "c1", Text: "Acme"}}}, Rows: []AccrualRow{row, posted},
		Totals: []AccrualTotal{{Status: Label{Key: i18n.ClosingAccrualStatusPosted}, Count: 1, Amount: m, Posted: &m, Modified: 1},
			{Status: Label{Key: i18n.ClosingAccrualStatusRejected}, Count: 1, Amount: m}, {Status: Label{Raw: "on_hold"}, Count: 1, Amount: m}}}
}

// accrualPage is a proposal: with everything a status can show, or plain
// in a status the workspace does not know.
func accrualPage(full bool) AccrualPage {
	m := Money{Amount: "1200.00", Currency: "EUR"}
	ap := AccrualPage{Description: "Courier of March", Reason: "March's invoice has not arrived.", Status: Label{Raw: "on_hold"}, Company: "Acme GmbH", Year: 2026,
		Period: 3, Close: "/closing/1", Agent: "Close agent", Account: "520000 Office supplies", AccrualAccount: "219500 Accrued liabilities", Amount: m, Posting: day,
		Parked: "/journal/parked/1"}
	if !full {
		return ap
	}
	r := refusal()
	ap.Status, ap.CostCenter, ap.Profit, ap.Supplier = Label{Key: i18n.ClosingAccrualStatusProposed}, "CC100 Hundred", "PC10 Ten", "BP1 Tyrell"
	ap.Evidence = []Evidence{{Kind: Label{Key: i18n.ClosingEvidenceInvoice}, Number: "5100000001", Supplier: "BP1 Tyrell", Path: "/invoices/1"},
		{Kind: Label{Key: i18n.ClosingEvidenceOrder}, Number: "4500000001"}}
	ap.Next, ap.Entry, ap.EntryNumber, ap.Reversal, ap.ReversalNo = i18n.ClosingAccrualNextProposed, "/journal/entries/1", "100000001", "/journal/entries/2", "100000002"
	ap.Posted, ap.Modified, ap.DecidedBy, ap.DecidedAt, ap.DecisionReason = &m, true, "Carla", &day, "Already invoiced"
	ap.Reject = &RejectForm{Action: "/accruals/1/reject", CSRF: "c", ETag: `"3"`, Key: "k", Text: "t", TextError: i18n.ActionReasonNeeded}
	ap.Audit, ap.Done, ap.Refusal = "/reports/audit?object_id=1", i18n.ClosingAccrualDoneRejected, &r
	return ap
}

// TestClosingTones: each status has its tone; its word says it too.
func TestClosingTones(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"close signed off":   {closeTone(Label{Key: i18n.ClosingStatusSignedOff}), ds.Success},
		"close open":         {closeTone(Label{Key: i18n.ClosingStatusOpen}), ds.Info},
		"close unknown":      {closeTone(Label{Raw: "frozen"}), ds.Neutral},
		"task done":          {taskTone(Label{Key: i18n.ClosingTaskDone}), ds.Success},
		"task open":          {taskTone(Label{Key: i18n.ClosingTaskOpen}), ds.Neutral},
		"accrual posted":     {accrualTone(Label{Key: i18n.ClosingAccrualStatusPosted}), ds.Success},
		"accrual proposed":   {accrualTone(Label{Key: i18n.ClosingAccrualStatusProposed}), ds.Info},
		"accrual pending":    {accrualTone(Label{Key: i18n.ClosingAccrualStatusPending}), ds.Info},
		"accrual rejected":   {accrualTone(Label{Key: i18n.ClosingAccrualStatusRejected}), ds.Danger},
		"accrual reversed":   {accrualTone(Label{Key: i18n.ClosingAccrualStatusReversed}), ds.Neutral},
		"accrual, a new one": {accrualTone(Label{Raw: "on_hold"}), ds.Neutral},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("tone: got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestTaskTakesText: a completion's note is optional, a reopening's
// reason required, and a check takes no text.
func TestTaskTakesText(t *testing.T) {
	for verb, want := range map[string][2]bool{TaskComplete: {true, false}, TaskReopen: {true, true}, TaskCheck: {false, false}, CloseSignOff: {false, false}} {
		t.Run(verb, func(t *testing.T) {
			takes, required := TaskTakesText(verb)
			if got := [2]bool{takes, required}; got != want {
				t.Errorf("takes a text, requires one: got %v, want %v", got, want)
			}
		})
	}
}

// TestClosingForms: each form of the cockpit posts the CSRF token first,
// then the version it was read at (If-Match) where it changes a
// document, its idempotency key, and its own fields, in this order; its
// button keeps its id and submits.
func TestClosingForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	task := func(verb string) templ.Component {
		return taskForm(TaskForm{Verb: verb, Action: "/c/" + verb, CSRF: "c", ETag: `"3"`, Key: "k", Task: "REVIEW"})
	}
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		button string
	}{
		"start": {closeStartForm(CloseStartForm{CSRF: "c", Key: "k"}), ClosingStartPath, "csrf_token idempotency_key legal_entity_id fiscal_year fiscal_period",
			"close-start-button"},
		"complete": {task(TaskComplete), "/c/complete", decide + " task comment", "task-complete-button"},
		"check":    {task(TaskCheck), "/c/check", decide + " task", "task-check-button"},
		"reopen":   {task(TaskReopen), "/c/reopen", decide + " task comment", "task-reopen-button"},
		"sign off": {signOffForm(SignOffForm{Action: "/c/sign-off", CSRF: "c", ETag: `"3"`, Key: "k"}), "/c/sign-off", decide + " comment", "close-sign-off-button"},
		"reject": {rejectAccrualForm(RejectForm{Action: "/a/reject", CSRF: "c", ETag: `"3"`, Key: "k"}), "/a/reject", decide + " comment",
			"accrual-reject-button"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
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
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
		})
	}
}

// TestClosingOnePrimary: a close's page has one primary button, the
// task's while a task is open and the sign-off's once none is; an
// accrual proposal's is the way to its parked entry, where it is
// accepted, never its rejection.
func TestClosingOnePrimary(t *testing.T) {
	open := closePage(true)
	open.SignOff.Primary = false
	done := closePage(true)
	for i := range done.Task.Forms {
		done.Task.Forms[i].Primary = false
	}
	for name, tc := range map[string]struct {
		page templ.Component
		want string
	}{
		"a task open":     {closeDocument(open), `id="task-check-button"`},
		"every task done": {closeDocument(done), `id="close-sign-off-button"`},
		"a proposal":      {accrualDocument(accrualPage(true)), `id="accrual-parked-button"`},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			if n := strings.Count(got, "erp-btn--primary"); n != 1 {
				t.Fatalf("primary buttons: got %d, want 1", n)
			}
			before, after, _ := strings.Cut(got, "erp-btn--primary")
			tag, _, _ := strings.Cut(before[strings.LastIndex(before, "<")+1:]+after, ">")
			if !strings.Contains(tag, tc.want) {
				t.Errorf("the primary button: got %s, want the one with %s", tag, tc.want)
			}
		})
	}
}

// TestAccrualNextStep: a proposal's page says how it is accepted, as the
// API tells it, and leads to its parked entry; another party's texts are
// data, never translated.
func TestAccrualNextStep(t *testing.T) {
	got := markup(t, accrualDocument(accrualPage(true)))
	for _, want := range []string{"To accept the accrual, a person posts the parked entry", `href="/journal/parked/1"`, `href="/closing/1"`,
		`<bdi class="erp-data" translate="no" hx-disable>March&#39;s invoice has not arrived.</bdi>`,
		`<bdi class="erp-data" translate="no" hx-disable>Already invoiced</bdi>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the proposal's page: got no %q in %s", want, got)
		}
	}
}
