package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// YearClose is one year close (ADR-0060 §8) on the document template: its
// summary in the header, then its checklist, the person's work on each
// task, the sign-off, the ledgers it covers with their periods, and its
// sign-offs.
func YearClose(s Shell, yp YearClosePage) templ.Component {
	return Screen(s, yearCloseDocument(yp))
}

// yearCloseDocument fills the document.
func yearCloseDocument(yp YearClosePage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.YearEndNav), Href: YearEndPath}, {Label: ds.M(i18n.YearEndCloseTitle)}},
			Title:      ds.M(i18n.YearEndCloseHeading, yearText(yp.Year)),
			Status:     labelTag(yp.Status, yearEndTone(yp.Status)),
			Facts:      yearCloseFacts(yp),
		},
		Notice: doneOrRefused("year-end-done", yp.DoneNotice, yp.Refusal),
		Body:   ds.Group(yearCloseCards(yp)...),
	}
	var actions []templ.Component
	if yp.CarryForwards != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.YearEndCarryLink), Href: yp.CarryForwards, Icon: "arrow-right"})
	}
	if yp.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: yp.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		p.Header.Actions = ds.Group(actions...)
	}
	return p
}

// yearCloseFacts are a year close's key facts: the counts are the API's,
// and overdue is judged on the company's date it names.
func yearCloseFacts(yp YearClosePage) ds.Facts {
	items := []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: yearEndCompany(yp.CompanyCode, yp.Company)},
		{Label: ds.M(i18n.YearEndColYearEnd), Value: ds.Date(yp.YearEnd)},
		{Label: ds.M(i18n.YearEndColTasks), Value: ds.M(i18n.YearEndTasksOf, yp.Done, yp.Total)},
		{Label: ds.M(i18n.YearEndColOverdue), Value: ds.Count(yp.Overdue)},
		{Label: ds.M(i18n.YearEndFactReadDate), Value: ds.Date(yp.ReadDate)},
		{Label: ds.M(i18n.YearEndFactTimeZone), Value: ds.Code(yp.TimeZone)},
	}
	if yp.SignedOffBy != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.YearEndColSignedOffBy), Value: party(yp.SignedOffBy)},
			ds.Fact{Label: ds.M(i18n.YearEndColSignedOffAt), Value: yearEndDay(yp.SignedOffAt)})
	}
	return ds.Facts{Items: items}
}

// yearCloseCards are the close's sections.
func yearCloseCards(yp YearClosePage) []templ.Component {
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.YearEndTasksTitle),
		Body: ds.Group(ds.Progress{Label: ds.M(i18n.YearEndProgress, yp.Done, yp.Total), Done: int64(yp.Done), Total: int64(yp.Total)}, yearTasksTable(yp.Tasks))}}
	if work := yearTaskFolds(yp.Tasks); len(work) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.YearEndWorkTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.YearEndWorkLead), Muted: true}, work)})
	}
	if yp.SignOff != nil || yp.Why != "" {
		var body []templ.Component
		if yp.Why != "" {
			body = append(body, ds.Message{ID: "year-end-why", Body: ds.M(yp.Why)})
		}
		if yp.SignOff != nil {
			body = append(body, yearEndFormView(*yp.SignOff))
		}
		cards = append(cards, ds.Card{Title: ds.M(i18n.YearEndSignOffTitle), Body: ds.Group(body...)})
	}
	if len(yp.Ledgers) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.YearEndLedgersTitle),
			Body: ds.Group(ds.Note{Body: ds.M(i18n.YearEndLedgersLead), Muted: true}, yearLedgerFolds(yp.Ledgers))})
	}
	if len(yp.SignOffs) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.YearEndSignOffsTitle), Body: yearSignOffsTable(yp.SignOffs)})
	}
	return cards
}

// yearTasksTable is the checklist in the template's order.
func yearTasksTable(tasks []YearEndTask) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.YearEndTasksTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.YearEndTaskSeq), Numeric: true}, {Label: ds.M(i18n.YearEndTaskName)}, {Label: ds.M(i18n.YearEndTaskKind)},
			{Label: ds.M(i18n.YearEndTaskDue)}, {Label: ds.M(i18n.YearEndColStatus)}, {Label: ds.M(i18n.YearEndTaskAssignee)},
			{Label: ds.M(i18n.YearEndTaskDoneBy)}, {Label: ds.M(i18n.YearEndTaskDoneAt)}},
		Empty: ds.Empty{Icon: "tasks-app", Title: ds.M(i18n.YearEndTasksNone)},
	}
	for _, task := range tasks {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			number(task.Seq), ds.Group(ds.Code(task.Code), ds.Value(" "), ds.Data(task.Name)), labelMsg(task.Kind), ds.Date(task.DueOn),
			yearTaskState(task), party(task.Assignee), party(task.CompletedBy), yearEndDay(task.CompletedAt),
		}})
	}
	return t
}

// yearTaskState is a task's state in words: its status, that it is
// overdue, and the tasks it waits for by their codes.
func yearTaskState(task YearEndTask) templ.Component {
	state := []templ.Component{labelTag(task.Status, yearTaskTone(task.Status))}
	if task.Overdue {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.YearEndTaskOverdue), Tone: ds.Danger})
	}
	if len(task.BlockedBy) > 0 {
		state = append(state, ds.Value(" "), ds.M(i18n.YearEndTaskWaits))
		for _, c := range task.BlockedBy {
			state = append(state, ds.Value(" "), ds.Code(c))
		}
	}
	return ds.Group(state...)
}

// yearTaskTone is the tone of a task's status; the word says it.
func yearTaskTone(l Label) string {
	switch l.Key {
	case i18n.YearEndTaskDone:
		return ds.Success
	case i18n.YearEndTaskOpen:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// yearTaskFolds are the tasks a person can do something with or read
// more of, each folded under its code and name: its note, what its check
// last found, and the person's actions on it. A task holding what the
// person typed is shown unfolded.
func yearTaskFolds(tasks []YearEndTask) ds.Accordion {
	var folds ds.Accordion
	for _, task := range tasks {
		if task.Note == "" && task.Result == nil && len(task.Actions) == 0 {
			continue
		}
		var body []templ.Component
		if facts := yearTaskFacts(task); len(facts.Items) > 0 {
			body = append(body, facts)
		}
		open := false
		for _, f := range task.Actions {
			body = append(body, yearEndFormView(f))
			open = open || f.Text != "" || f.TextError != ""
		}
		folds = append(folds, ds.Fold{Summary: ds.Raw(task.Code + " " + task.Name), Body: ds.Group(body...), Open: open})
	}
	return folds
}

// yearTaskFacts are a task's note and what its check last found: the
// note and the finding are another party's text.
func yearTaskFacts(task YearEndTask) ds.Facts {
	f := ds.Facts{Rows: true}
	if task.Note != "" {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.YearEndNote), Value: ds.Data(task.Note)})
	}
	if r := task.Result; r != nil {
		result := ds.Tag{Label: ds.M(i18n.YearEndCheckFailed), Tone: ds.Danger}
		if r.Passed {
			result = ds.Tag{Label: ds.M(i18n.YearEndCheckPassed), Tone: ds.Success}
		}
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.YearEndCheckResult), Value: result},
			ds.Fact{Label: ds.M(i18n.YearEndCheckFound), Value: ds.Data(r.Summary)},
			ds.Fact{Label: ds.M(i18n.YearEndCheckBy), Value: party(r.By)},
			ds.Fact{Label: ds.M(i18n.YearEndCheckAt), Value: ds.Date(r.At.UTC())})
	}
	return f
}

// yearEndFormView is one action on a year close: a real form posting the
// CSRF token, the close's ETag as If-Match and the form's own idempotency
// key, with its note or reason where it takes one. Its button is named by
// id, so focus stays on it; the sign-off's is the page's primary action.
func yearEndFormView(f YearEndForm) ds.ActionForm {
	spec := yearEndSpecs[f.Verb]
	form := ds.ActionForm{ID: f.ID, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(spec.Hint)}
	if f.Task != "" {
		form.Hidden = append(form.Hidden, ds.Hidden{Name: FieldYearTask, Value: f.Task})
	}
	if spec.Text != "" {
		form.Fields = []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: f.ID + "-text", Name: FieldComment, Label: ds.M(spec.Text),
			Help: ds.M(spec.TextHint), Value: f.Text, Required: spec.Required, Optional: !spec.Required}, f.TextError)}
	}
	form.Submit = ds.Button{Label: ds.M(spec.Button), Submit: true, Attrs: templ.Attributes{"id": f.ID + "-button"}}
	if spec.Primary {
		form.Submit.Kind = ds.Primary
	}
	return form
}

// yearLedgerFolds are the ledgers the close covers, the leading one
// first, each with its periods of the year folded under its name.
func yearLedgerFolds(ledgers []YearEndLedger) ds.Accordion {
	var folds ds.Accordion
	for _, l := range ledgers {
		summary := ds.Raw(l.Ledger)
		if l.Leading {
			summary = ds.M(i18n.YearEndLedgerLeading, l.Ledger)
		}
		t := ds.Table{
			Caption: ds.M(i18n.YearEndPeriodsCaption),
			Columns: []ds.Column{{Label: ds.M(i18n.PeriodNumber), Numeric: true}, {Label: ds.M(i18n.YearEndPeriodKind)}, {Label: ds.M(i18n.YearEndColStatus)}},
			Density: "compact",
		}
		for _, p := range l.Periods {
			kind := ds.M(i18n.YearEndPeriodRegular)
			if p.Special {
				kind = ds.M(i18n.YearEndPeriodSpecial)
			}
			t.Rows = append(t.Rows, ds.Row{Href: p.Path, Cells: []templ.Component{number(p.Period), kind, labelTag(p.Status, periodTone(p.Status))}})
		}
		folds = append(folds, ds.Fold{Summary: summary, Body: t})
	}
	return folds
}

// yearSignOffsTable are the close's sign-offs, oldest first: a second one
// follows a period's unlock. The note is the signer's text.
func yearSignOffsTable(rows []YearEndSignOffRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.YearEndSignOffsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.YearEndColSignedOffBy)}, {Label: ds.M(i18n.YearEndColSignedOffAt)}, {Label: ds.M(i18n.YearEndNote)}},
	}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{party(r.By), ds.Date(r.At.UTC()), ds.Data(r.Note)}})
	}
	return t
}
