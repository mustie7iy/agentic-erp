package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CloseCockpit is one period close (ADR-0058 §6-§7) on the document
// template (ADR-0085): its summary in the header, then the task the page
// is about with the person's decisions on it, the checklist, the
// sign-off, the ledgers it covers and its accrual proposals; its
// sign-offs are its history.
func CloseCockpit(s Shell, cp ClosePage) templ.Component {
	return Screen(s, closeDocument(cp))
}

// closeDocument fills the document.
func closeDocument(cp ClosePage) ds.DocumentPage {
	p := ds.DocumentPage{Header: closeHeader(cp.Header), Notice: closeNotice(cp), Body: ds.Group(closeCards(cp)...),
		Timeline: signOffTimeline(cp.SignOffs), History: ds.M(i18n.ClosingSignOffsTitle)}
	if cp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Audit, Icon: "history"}
	}
	return p
}

// closeHeader is a close's header: its period and status, its summary as
// the key facts, and its pages as tabs.
func closeHeader(h CloseHeader) ds.PageHeader {
	period := ds.M(i18n.PeriodHeading, h.Period, yearText(h.Year))
	return ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath}, {Label: period}},
		Title:      ds.M(i18n.ClosingCloseHeading, h.Period, yearText(h.Year)),
		Status:     labelTag(h.Status, closeTone(h.Status)),
		Facts: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.InvoiceCompany), Value: party(h.Company)},
			{Label: ds.M(i18n.PeriodEnd), Value: ds.Date(h.PeriodEnd)},
			{Label: ds.M(i18n.ClosingTasks), Value: taskCounts(h.Done, h.Total, h.Overdue)},
			// The company's own date, on which the API judges what is
			// overdue, with the time zone it is the date in.
			{Label: ds.M(i18n.ClosingReadDate), Value: ds.Group(ds.Date(h.ReadDate), ds.Value(" "), ds.Code(h.TimeZone))},
		}},
		Tabs: statusTabs(i18n.ClosingCloseNav, h.Tabs),
	}
}

// closeNotice are the page's notices: what was just done (a check that
// did not pass is said as a warning) and the API's refusal.
func closeNotice(cp ClosePage) templ.Component {
	var notices []templ.Component
	switch {
	case cp.Done != "" && cp.Failed:
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "close-done", Title: ds.M(i18n.ClosingCheckFailed), Body: ds.M(cp.Done)})
	case cp.Done != "":
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "close-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(cp.Done)})
	}
	if cp.Refusal != nil {
		notices = append(notices, RefusalMessage(*cp.Refusal))
	}
	return noticeGroup(notices)
}

// closeCards are the close's sections.
func closeCards(cp ClosePage) []templ.Component {
	var cards []templ.Component
	if cp.Task != nil {
		cards = append(cards, ds.Region{ID: TaskAnchor, Body: taskCard(*cp.Task)})
	}
	h := cp.Header
	cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingChecklistTitle), Body: ds.Group(
		ds.Progress{Label: ds.M(i18n.ClosingTasksDone, h.Done, h.Total), Done: int64(h.Done), Total: int64(h.Total)}, checklistTable(cp.Tasks))})
	switch {
	case cp.SignOff != nil:
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingSignOffTitle), Body: signOffForm(*cp.SignOff)})
	case cp.Why != "":
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingSignOffTitle), Body: ds.Note{Body: ds.M(cp.Why)}})
	}
	cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingLedgersTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.ClosingLedgersLead)}, ledgersTable(cp.Ledgers))},
		ds.Card{Title: ds.M(i18n.ClosingNavAccruals), Body: ds.Note{Body: ds.M(i18n.ClosingAccrualsOfCloseLead)},
			Foot: ds.Link{Label: ds.M(i18n.ClosingAccrualsOfClose), Href: cp.Accruals, Standalone: true}})
	return cards
}

// checklistTable is the close's tasks in the template's order, each
// linked to the page with the task chosen; the chosen one is marked.
func checklistTable(tasks []TaskRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingChecklistTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingTask)}, {Label: ds.M(i18n.ClosingTaskKind)}, {Label: ds.M(i18n.ClosingTaskDue)},
			{Label: ds.M(i18n.ClosingTaskAssignee)}, {Label: ds.M(i18n.PeriodStatus)}},
		Density: "compact",
	}
	for _, r := range tasks {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Selected: r.Selected,
			Cells: []templ.Component{ds.Data(r.Name), labelMsg(r.Kind), ds.Date(r.Due), party(r.Assignee), taskState(r)}})
	}
	return t
}

// ledgersTable are the ledgers the close covers, each with its period's
// posting status now and its period's page, where it is closed.
func ledgersTable(ledgers []CloseLedger) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ClosingLedgersTitle), Columns: []ds.Column{{Label: ds.M(i18n.PeriodLedger)}, {Label: ds.M(i18n.ClosingLedgerPeriod)}},
		Density: "compact"}
	for _, l := range ledgers {
		name := []templ.Component{ds.Data(l.Name)}
		if l.Leading {
			name = append(name, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingLedgerLeading), Small: true})
		}
		t.Rows = append(t.Rows, ds.Row{Href: l.Path, Cells: []templ.Component{ds.Group(name...), labelTag(l.Status, periodTone(l.Status))}})
	}
	return t
}

// taskSpec is what an action on a close asks, a period's or a year's: its
// button and hint, and its note or reason, "" for none, which Required
// makes a reason; Primary is the page's primary action whenever offered.
type taskSpec struct {
	Button, Hint   i18n.Key
	Text, TextHint i18n.Key
	Required       bool
	Primary        bool
}

// textField is the note or reason the action takes, named after the
// form's id, with what the person typed and its error.
func (spec taskSpec) textField(id, text string, textError i18n.Key) []ds.Field {
	return []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: id + "-text", Name: FieldComment, Label: ds.M(spec.Text),
		Help: ds.M(spec.TextHint), Value: text, Required: spec.Required, Optional: !spec.Required}, textError)}
}

var taskSpecs = map[string]taskSpec{
	TaskComplete: {Button: i18n.ClosingCompleteButton, Hint: i18n.ClosingCompleteHint, Text: i18n.ClosingCompleteNote, TextHint: i18n.ClosingNoteHint},
	TaskCheck:    {Button: i18n.ClosingCheckButton, Hint: i18n.ClosingCheckHint},
	TaskReopen: {Button: i18n.ClosingReopenButton, Hint: i18n.ClosingReopenHint, Text: i18n.ClosingReopenReason, TextHint: i18n.ActionReasonHint,
		Required: true},
}

// TaskTakesText reports whether a decision on a task takes a text, and
// whether it needs one: a completion's note is optional, a reopening's
// reason required (ReasonInput), a check takes none.
func TaskTakesText(verb string) (takes, required bool) {
	spec := taskSpecs[verb]
	return spec.Text != "", spec.Required
}

// taskCard is the task the page is about: what it is and who did it, its
// check's latest result, and the person's decisions on it or why there
// are none.
func taskCard(t TaskDetail) ds.Card {
	body := []templ.Component{taskFacts(t)}
	if t.Result != nil {
		body = append(body, closeCheckResult(*t.Result)...)
	}
	if t.Why != "" {
		body = append(body, ds.Message{ID: "task-why", Body: ds.M(t.Why)})
	}
	for _, f := range t.Forms {
		body = append(body, taskForm(f))
	}
	if t.Assign != nil {
		form := assignForm("task-assign", *t.Assign)
		form.Title = ds.M(i18n.ClosingAssignTitle)
		body = append(body, form)
	}
	return ds.Card{Title: ds.M(i18n.ClosingTask), Aside: taskState(TaskRow{Status: t.Status, Overdue: t.Overdue, Blocked: len(t.BlockedBy) > 0}),
		Body: ds.Group(body...)}
}

// taskFacts are a task's facts. Its name and its note are data: the
// configuration's text and a person's.
func taskFacts(t TaskDetail) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.ClosingTask), Value: ds.Data(t.Name)}, {Label: ds.M(i18n.ClosingTaskCode), Value: ds.Code(t.Code)},
		{Label: ds.M(i18n.ClosingTaskKind), Value: labelMsg(t.Kind)}}
	if t.Check != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingTaskCheck), Value: labelMsg(*t.Check)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingTaskDue), Value: ds.Date(t.Due)},
		ds.Fact{Label: ds.M(i18n.ClosingTaskAssignee), Value: party(t.Assignee)})
	if len(t.DependsOn) > 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingTaskDependsOn), Value: codes(t.DependsOn)})
	}
	if len(t.BlockedBy) > 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingTaskBlockedBy), Value: codes(t.BlockedBy)})
	}
	if t.CompletedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingTaskCompletedBy), Value: party(t.CompletedBy)},
			ds.Fact{Label: ds.M(i18n.ClosingTaskCompletedAt), Value: ds.Date(t.CompletedAt.UTC())})
	}
	if t.Note != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingCompleteNote), Value: ds.Data(t.Note)})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// checkResult is a check's latest result: whether it passed, the API's
// own sentence of what it found (data, never translated), who ran it and
// when, its warnings, and the first things it found. A check is a
// statement about the moment it ran, so the moment is said.
func closeCheckResult(r CheckResult) []templ.Component {
	tone, title := ds.Warning, i18n.ClosingCheckFailed
	if r.Passed {
		tone, title = ds.Success, i18n.ClosingCheckPassed
	}
	facts := []ds.Fact{{Label: ds.M(i18n.ClosingCheckedBy), Value: party(r.By)}, {Label: ds.M(i18n.ClosingCheckedAt), Value: ds.DateTime(r.At.UTC())}}
	if r.Count != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingCheckFound), Value: ds.Count(*r.Count)})
	}
	out := []templ.Component{ds.Message{Tone: tone, ID: "check-result", Title: ds.M(title),
		Body: ds.Group(ds.Note{Body: ds.Data(r.Summary), Data: true}, ds.Facts{Rows: true, Items: facts})}}
	if len(r.Warnings) > 0 {
		var list ds.List
		for _, w := range r.Warnings {
			list = append(list, ds.ListItem{Title: ds.Data(w)})
		}
		out = append(out, ds.Message{Tone: ds.Warning, ID: "check-warnings", Title: ds.M(i18n.ClosingCheckWarnings), Body: list})
	}
	if len(r.Found) > 0 {
		out = append(out, findingsTable(r.Found))
	}
	return out
}

// findingsTable is what a check found, the first of it: each by its
// name, linked where the workspace has its page.
func findingsTable(found []Finding) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ClosingCheckFound),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingCheckFound)}, {Label: ds.M(i18n.ClosingFoundNote)}, {Label: ds.M(i18n.ClosingFoundAmount), Numeric: true}},
		Density: "compact"}
	for _, f := range found {
		note := none
		if f.Note != (Label{}) {
			note = labelMsg(f.Note)
		}
		t.Rows = append(t.Rows, ds.Row{Href: f.Path, Cells: []templ.Component{ds.Data(f.Name), note, optionalMoney(f.Amount)}})
	}
	return t
}

// taskForm is one decision on a task: a real form posting the CSRF
// token, the close's ETag as If-Match, the form's own idempotency key and
// the task's code, with its note or reason. Its button is named by id.
func taskForm(f TaskForm) ds.ActionForm {
	spec := taskSpecs[f.Verb]
	button := ds.Button{Label: ds.M(spec.Button), Attrs: templ.Attributes{"id": "task-" + f.Verb + "-button"}}
	if f.Primary {
		button.Kind = ds.Primary
	}
	form := ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldTask, Value: f.Task}),
		Help: ds.M(spec.Hint), Submit: button}
	if spec.Text != "" {
		form.Fields = spec.textField("task-"+f.Verb, f.Text, f.TextError)
	}
	return form
}

// signOffForm signs the close off, with an optional note: the page's
// primary action once no task is open.
func signOffForm(f SignOffForm) ds.ActionForm {
	button := ds.Button{Label: ds.M(i18n.ClosingSignOffButton), Attrs: templ.Attributes{"id": "close-sign-off-button"}}
	if f.Primary {
		button.Kind = ds.Primary
	}
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.ClosingSignOffHint), Submit: button,
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "close-sign-off-text", Name: FieldComment, Label: ds.M(i18n.ClosingSignOffNote),
			Help: ds.M(i18n.ClosingNoteHint), Value: f.Text, Optional: true}, f.TextError)}}
}

// signOffTimeline are the close's sign-offs, oldest first: who, when,
// the ledgers whose periods each locked and its note, a person's text.
func signOffTimeline(signOffs []SignOffView) ds.Timeline {
	var t ds.Timeline
	for _, so := range signOffs {
		// Its day alone, in UTC, as the lists show it: no screen states a
		// time's zone yet.
		e := ds.Event{Icon: "signature", Tone: ds.Success, Who: ds.Raw(so.By), Quote: ds.Raw(so.Note),
			What: ds.Group(ds.M(i18n.ClosingSignedOff), ds.Value(" "), ds.Date(so.At.UTC()))}
		if len(so.Locked) > 0 {
			e.Note = ds.M(i18n.ClosingSignOffLocked, strings.Join(so.Locked, ", "))
		}
		t = append(t, e)
	}
	return t
}

// Variances is a close's variance report against a basis (ADR-0058 §9)
// on the list template: the basis and the rows as filters, what it
// compares as the header's facts, the rows a page at a time with the
// API's totals of the whole report. The workspace computes none of it.
func Variances(s Shell, vp VariancePage) templ.Component {
	return Screen(s, variancesPage(vp))
}

// variancesPage fills the report.
func variancesPage(vp VariancePage) ds.ListPage {
	h := closeHeader(vp.Header)
	h.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath},
		{Label: ds.M(i18n.PeriodHeading, vp.Header.Period, yearText(vp.Header.Year)), Href: vp.Back}, {Label: ds.M(i18n.ClosingVariancesTitle)}}
	p := ds.ListPage{Header: h, Filters: varianceFilters(vp)}
	var notices []templ.Component
	switch {
	case vp.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingVariancesRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case vp.Done != "" || vp.Refusal != nil:
		notices = append(notices, doneOrRefused("variances-done", vp.Done, vp.Refusal))
	}
	if vp.Report != nil {
		p.Header.Facts = varianceFacts(vp.Header, *vp.Report)
		p.Table = varianceTable(*vp.Report)
	}
	if vp.Comment != nil {
		notices = append(notices, commentForm(*vp.Comment))
	}
	if len(notices) > 0 {
		p.Notice = ds.Group(notices...)
	}
	return p
}

// varianceBases are the bases the API names, in its order.
var varianceBases = []struct {
	value string
	label i18n.Key
}{{"prior_period", i18n.ClosingBasisPriorPeriod}, {"prior_year", i18n.ClosingBasisPriorYear}, {"plan", i18n.ClosingBasisPlan}}

// varianceFilters are the report's basis and which of its rows, a plain
// GET form. A basis the address names that the workspace does not know
// (an open enumeration) is offered as it is.
func varianceFilters(vp VariancePage) ds.FilterBar {
	var bases []ds.Option
	known := false
	for _, b := range varianceBases {
		known = known || b.value == vp.Basis
		bases = append(bases, ds.Option{Value: b.value, Label: ds.M(b.label), Selected: b.value == vp.Basis})
	}
	if !known {
		bases = append(bases, ds.Option{Value: vp.Basis, Label: ds.Raw(vp.Basis), Selected: true})
	}
	rows := func(value string, label i18n.Key) ds.Option {
		return ds.Option{Value: value, Label: ds.M(label), Selected: vp.Rows == value}
	}
	return ds.FilterBar{Action: vp.Action, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "variances-basis", Name: FieldBasis, Label: ds.M(i18n.ClosingBasis), Options: bases},
		{Kind: ds.SelectField, ID: "variances-rows", Name: FieldRows, Label: ds.M(i18n.ClosingVarianceRows), Options: []ds.Option{
			rows("", i18n.ClosingVarianceRowsAll), rows(RowsRequiring, i18n.ClosingVarianceRowsRequiring), rows(RowsUnexplained, i18n.ClosingVarianceRowsUnexplained)}},
	}}
}

// varianceFacts are what the report compares and its counts, as the API
// gives them.
func varianceFacts(h CloseHeader, r VarianceReport) ds.Facts {
	threshold := []templ.Component{money(r.Threshold)}
	if r.ThresholdPercent != "" {
		threshold = append(threshold, ds.Value(" "), ds.M(i18n.ClosingThresholdPercent, r.ThresholdPercent))
	}
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(h.Company)}, {Label: ds.M(i18n.PeriodLedger), Value: ds.Data(r.Ledger)},
		{Label: ds.M(i18n.ClosingComparedWith), Value: ds.M(i18n.PeriodHeading, r.ComparePeriod, yearText(r.CompareYear))}}
	if r.Plan != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingBasisPlan), Value: ds.Data(r.Plan)})
	}
	return ds.Facts{Items: append(facts, ds.Fact{Label: ds.M(i18n.ClosingThreshold), Value: ds.Group(threshold...)},
		ds.Fact{Label: ds.M(i18n.ClosingVarianceCount), Value: ds.Count(r.Count)},
		ds.Fact{Label: ds.M(i18n.ClosingVarianceRequiring), Value: ds.Count(r.Requiring)},
		ds.Fact{Label: ds.M(i18n.ClosingVarianceExplained), Value: ds.Count(r.Explained)})}
}

// varianceTable is a page of the report's rows in account order, and the
// whole report's totals as its foot.
func varianceTable(r VarianceReport) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingVariancesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingAccount)}, {Label: ds.M(i18n.ClosingAccountName)}, {Label: ds.M(i18n.ClosingActual), Numeric: true},
			{Label: ds.M(i18n.ClosingComparison), Numeric: true}, {Label: ds.M(i18n.ClosingVariance), Numeric: true},
			{Label: ds.M(i18n.ClosingVariancePercent), Numeric: true}, {Label: ds.M(i18n.ClosingCommentState)}, {Label: ds.M(i18n.ClosingComment)},
			{Label: ds.M(i18n.ClosingProposedComments), Numeric: true}, {Label: ds.M(i18n.ClosingCommentsColumn)}},
		Foot: []templ.Component{ds.M(i18n.ClosingVarianceTotal), ds.Value(""), money(r.Actual), money(r.Comparison), money(r.Variance), ds.Value(""),
			ds.Value(""), ds.Value(""), ds.Value(""), ds.Value("")},
		Empty:      ds.Empty{Title: ds.M(i18n.ClosingVariancesEmpty)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: r.More},
	}
	for _, row := range r.Rows {
		percent, comment := none, none
		if row.Percent != "" {
			percent = ds.Number(row.Percent)
		}
		if row.Comment != "" {
			comment = ds.Group(ds.Data(row.Comment), ds.Value(" "), principal(row.CommentBy))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(row.Number), ds.Data(row.Name), money(row.Actual), money(row.Comparison),
			money(row.Variance), percent, commentState(row), comment, ds.Count(row.Proposed), rowCommentLinks(row)}})
	}
	return t
}

// rowCommentLinks are the ways from a row to its comments: the row's
// comments, and its explanation for a person who may write one.
func rowCommentLinks(row VarianceRow) templ.Component {
	var links []templ.Component
	if row.Comments != "" {
		links = append(links, ds.Link{Label: ds.M(i18n.ClosingTabComments), Href: row.Comments})
	}
	if row.Explain != "" {
		if links != nil {
			links = append(links, ds.Value(" · "))
		}
		links = append(links, ds.Link{Label: ds.M(i18n.ClosingCommentExplain), Href: row.Explain})
	}
	if links == nil {
		return none
	}
	return ds.Group(links...)
}

// commentState is whether a row is explained, in words: an accepted
// comment that is current, one whose figures changed since, a row that
// needs a comment, or none of them.
func commentState(r VarianceRow) templ.Component {
	switch {
	case r.Explained:
		return ds.Tag{Label: ds.M(i18n.ClosingRowExplained), Tone: ds.Success}
	case r.Stale:
		return ds.Tag{Label: ds.M(i18n.ClosingRowStale), Tone: ds.Warning}
	case r.Requires:
		return ds.Tag{Label: ds.M(i18n.ClosingRowRequires), Tone: ds.Warning}
	}
	return none
}

// assignForm assigns a task to one of the people offered, or to no one,
// at the close's ETag with the form's own key: the task's code hidden
// when the form is about one task, else a choice of the close's tasks. A
// person without a name is offered by the id the API gave (activePeople).
func assignForm(id string, f AssignForm) ds.ActionForm {
	hidden := sentHidden(f.ETag, f.Key)
	var fields []ds.Field
	if f.Task != "" {
		hidden = append(hidden, ds.Hidden{Name: FieldTask, Value: f.Task})
	} else {
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: id + "-task", Name: FieldTask, Label: ds.M(i18n.ClosingTask), Options: options(f.Tasks),
			Required: true})
	}
	people := append([]ds.Option{{Value: "", Label: ds.M(i18n.ClosingAssignNoOne), Selected: f.Unassigned}}, options(f.People)...)
	fields = append(fields, msgError(ds.Field{Kind: ds.SelectField, ID: id + "-person", Name: FieldAssigneeID, Label: ds.M(i18n.ClosingTaskAssignee),
		Options: people}, f.Error))
	return ds.ActionForm{ID: id, Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Help: ds.M(i18n.ClosingAssignHelp), Fields: fields,
		Submit: ds.Button{Label: ds.M(i18n.ClosingAssignButton), Attrs: templ.Attributes{"id": id + "-button"}}}
}
