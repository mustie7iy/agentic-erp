package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Closes is the close cockpit's list (ADR-0058 §6, ADR-0085): the period
// closes by status as tabs, filtered by company and fiscal year in a
// plain GET form, each linked to its page, and above them the start of a
// close for a person who may manage closes.
func Closes(s Shell, l CloseList) templ.Component {
	return Screen(s, closesPage(l))
}

// closesPage fills the list: the start of a close and the refusals are
// its notices.
func closesPage(l CloseList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.ClosingTitle), Sub: ds.M(i18n.ClosingLead), Tabs: statusTabs(i18n.ClosingStatusNav, l.Tabs),
			Actions: ds.Group(ds.Button{Label: ds.M(i18n.ClosingTasksTitle), Icon: "clipboard-task", Href: ClosingTasksPath},
				ds.Button{Label: ds.M(i18n.ClosingCalendarTitle), Icon: "calendar", Href: ClosingCalendarPath})},
		Filters: closeFilters(l.Filters),
	}
	var notices []templ.Component
	if l.StartRefusal != nil {
		notices = append(notices, RefusalMessage(*l.StartRefusal))
	}
	if l.Start != nil {
		notices = append(notices, ds.Card{Body: closeStartForm(*l.Start)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = closesTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// companyChoice is a list's choice of company, every company first.
func companyChoice(id string, companies []Option) ds.Field {
	all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Options: append(all, options(companies)...)}
}

// closeFilters are the list's filters, a plain GET form keeping the
// status. The companies are not offered when they could not be listed.
func closeFilters(f CloseFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ClosingPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}, Clear: ClosingFor(statusOnly(f.Status))}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("closes-company", f.Companies))
	}
	bar.Fields = append(bar.Fields, filtered(msgError(ds.Field{ID: "closes-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint),
		Value: f.Year, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years.Filter(f.Year, i18n.InvoicesStatusAll)))
	return bar
}

// closesTable is a page of closes, the latest period first.
func closesTable(l CloseList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingPeriod)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.PeriodEnd)},
			{Label: ds.M(i18n.PeriodStatus)}, {Label: ds.M(i18n.ClosingTasks)}, {Label: ds.M(i18n.ClosingSignedOffBy)}, {Label: ds.M(i18n.ClosingSignedOffAt)}},
		Empty:      ds.Empty{Icon: "tasks-app", Title: ds.M(i18n.ClosingEmpty), Body: ds.M(i18n.ClosingEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		// The day of the sign-off in UTC, as the periods' list shows a
		// change's: no screen states a time's zone yet.
		signed := none
		if r.SignedOffAt != nil {
			signed = ds.Date(r.SignedOffAt.UTC())
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)), party(r.Company), ds.Date(r.PeriodEnd), labelTag(r.Status, closeTone(r.Status)),
			taskCounts(r.Done, r.Total, r.Overdue), party(r.SignedOffBy), signed,
		}})
	}
	return t
}

// taskCounts are a close's tasks done of all, as the API counts them,
// and how many are overdue.
func taskCounts(done, total, overdue int32) templ.Component {
	counts := []templ.Component{ds.M(i18n.ClosingTasksDone, done, total)}
	if overdue > 0 {
		counts = append(counts, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingTasksOverdue, overdue), Tone: ds.Danger, Small: true})
	}
	return ds.Group(counts...)
}

// closeTone is the tone of a close's status; the word says it.
func closeTone(l Label) string {
	switch l.Key {
	case i18n.ClosingStatusSignedOff:
		return ds.Success
	case i18n.ClosingStatusOpen:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// closeStartForm starts a close: the company, one of its fiscal years
// and the number of a period, both chosen from the company's, posted with the CSRF token and a fresh idempotency key. Its
// button is the list's primary action.
func closeStartForm(f CloseStartForm) ds.Form {
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "start-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Options: options(f.Companies),
			Required: true}, f.CompanyError),
		picked(msgError(ds.Field{ID: "start-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint), Value: f.Year, Required: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years.Choose(f.Year, false, "#start-company")),
		picked(msgError(ds.Field{ID: "start-period", Name: FieldFiscalPeriod, Label: ds.M(i18n.ClosingPeriod), Help: ds.M(i18n.ClosingStartPeriodHint), Value: f.Period,
			Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.PeriodError), f.Periods.Choose(f.Period, false, "")),
	}
	// The list holds the regular periods alone (the workspace leaves the
	// special periods out); the hint says which a close is of.
	fields[2].Help = ds.M(i18n.ClosingStartPeriodHint)
	return ds.Form{Action: ClosingStartPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ClosingStartTitle), Help: ds.M(i18n.ClosingStartLead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(i18n.ClosingStartSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "close-start-button"}}}
}

// CloseTasks is a worklist of close tasks (listCloseTasks): the person's
// own or everyone's as tabs, filtered by status and company, each linked
// to its close's page with the task chosen.
func CloseTasks(s Shell, l TaskList) templ.Component {
	return Screen(s, closeTasksPage(l))
}

// closeTasksPage fills the worklist.
func closeTasksPage(l TaskList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath}, {Label: ds.M(i18n.ClosingTasksTitle)}},
			Title:      ds.M(i18n.ClosingTasksTitle), Sub: ds.M(i18n.ClosingTasksLead), Tabs: statusTabs(i18n.ClosingTasksViewNav, l.Views)},
		Filters: taskFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingTasksRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = worklistTable(l)
	}
	return p
}

// taskFilters are the worklist's filters, a plain GET form keeping whose
// tasks it shows: open tasks unless another status is chosen.
func taskFilters(f TaskFilters) ds.FilterBar {
	status := func(value string, label i18n.Key) ds.Option {
		return ds.Option{Value: value, Label: ds.M(label), Selected: f.Status == value}
	}
	bar := ds.FilterBar{Action: ClosingTasksPath, Hidden: []ds.Hidden{{Name: FieldAssignee, Value: f.Assignee}},
		Fields: []ds.Field{{Kind: ds.SelectField, ID: "tasks-status", Name: FieldStatus, Label: ds.M(i18n.PeriodStatus),
			Options: []ds.Option{status("", i18n.ClosingTaskOpen), status("done", i18n.ClosingTaskDone), status(StatusAll, i18n.InvoicesStatusAll)}}}}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("tasks-company", f.Companies))
	}
	return bar
}

// worklistTable is a page of tasks, the earliest due first.
func worklistTable(l TaskList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingTasksTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingTask)}, {Label: ds.M(i18n.ClosingPeriod)}, {Label: ds.M(i18n.InvoiceCompany)},
			{Label: ds.M(i18n.ClosingTaskDue)}, {Label: ds.M(i18n.PeriodStatus)}, {Label: ds.M(i18n.ClosingTaskKind)}, {Label: ds.M(i18n.ClosingTaskAssignee)}},
		Empty:      ds.Empty{Icon: "clipboard-task", Title: ds.M(i18n.ClosingTasksEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Data(r.Name), ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)), party(r.Company), ds.Date(r.Due), taskState(r), labelMsg(r.Kind),
			party(r.Assignee),
		}})
	}
	return t
}

// taskState is a task's state in words: its status, and beside it that
// it is overdue or waits for another task.
func taskState(r TaskRow) templ.Component {
	state := []templ.Component{labelTag(r.Status, taskTone(r.Status))}
	if r.Overdue {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingTaskOverdue), Tone: ds.Danger})
	}
	if r.Blocked {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingTaskBlocked), Tone: ds.Warning})
	}
	return ds.Group(state...)
}

// taskTone is the tone of a task's status; the word says it.
func taskTone(l Label) string {
	if l.Key == i18n.ClosingTaskDone {
		return ds.Success
	}
	return ds.Neutral
}
