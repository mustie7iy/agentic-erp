package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ClosingCalendarPath is a company's close calendar of a fiscal year
// (getCloseCalendar), under the closes' list.
const ClosingCalendarPath = ClosingPath + "/calendar"

// CalendarFilters are the calendar's company and year as chosen, and
// what is wrong with the year.
type CalendarFilters struct {
	Companies []Option // nil: the companies could not be listed
	Year      string
	YearError i18n.Key
	Years     Lookup // the company's fiscal years
}

// CalendarClose is a period's close: its page, status and tasks' counts.
type CalendarClose struct {
	Path                 string
	Status               Label
	Total, Done, Overdue int32
}

// CalendarPeriod is one regular period of the calendar, as the API gives
// it.
type CalendarPeriod struct {
	Period            int32
	Start, End        time.Time
	Status            Label
	FirstDue, LastDue *time.Time // nil: no task is due in the period
	Close             *CalendarClose
}

// CalendarYear is a company's close calendar of a fiscal year.
type CalendarYear struct {
	Company, Ledger string
	Year            int32
	Weekend         []Label
	Periods         []CalendarPeriod
}

// CloseCalendarPage is the calendar's page: its filters and the calendar,
// or why there is none.
type CloseCalendarPage struct {
	Filters  CalendarFilters
	Calendar *CalendarYear
	Refusal  *Refusal
	Invalid  bool
}

// CloseCalendar is the close calendar on the list template (ADR-0085):
// the company and year as filters, what the calendar is of as the
// header's facts, when each period's close tasks are due as a Gantt chart
// with its table, and the periods with their closes. Without a company,
// the page says to choose one.
func CloseCalendar(s Shell, v CloseCalendarPage) templ.Component {
	return Screen(s, closeCalendarPage(v))
}

// closeCalendarPage fills the list.
func closeCalendarPage(v CloseCalendarPage) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClosingNav), Href: ClosingPath}, {Label: ds.M(i18n.ClosingCalendarTitle)}},
		Title:      ds.M(i18n.ClosingCalendarTitle), Sub: ds.M(i18n.ClosingCalendarLead)},
		Filters: calendarFilters(v.Filters)}
	switch {
	case v.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingCalendarRefused), Body: ds.M(i18n.FilterInvalid)}
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Calendar != nil:
		p.Header.Facts = calendarFacts(*v.Calendar)
		p.Notice, p.Table = calendarChart(*v.Calendar), calendarTable(*v.Calendar)
	case v.Filters.YearError == "":
		p.Notice = ds.Empty{Icon: "building", Title: ds.M(i18n.ClosingCalendarNoCompany)}
	}
	return p
}

// calendarFilters are the company (one company: the calendar is a
// company's) and the year, one of the company's fiscal years, a plain
// GET form.
func calendarFilters(f CalendarFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ClosingCalendarPath}
	if len(f.Companies) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "calendar-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(f.Companies)})
	}
	bar.Fields = append(bar.Fields, filtered(msgError(ds.Field{ID: "calendar-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint),
		Value: f.Year, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.YearError), f.Years.Choose(f.Year, false, "#calendar-company")))
	return bar
}

// calendarFacts are what the calendar is of: the company, the ledger
// whose periods it shows and the company's weekend, which its due dates
// avoid.
func calendarFacts(c CalendarYear) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(c.Company)}, {Label: ds.M(i18n.PeriodYear), Value: ds.Raw(yearText(c.Year))},
		{Label: ds.M(i18n.PeriodLedger), Value: ds.Data(c.Ledger)}}
	if len(c.Weekend) > 0 {
		days := make([]templ.Component, 0, 2*len(c.Weekend))
		for i, d := range c.Weekend {
			if i > 0 {
				days = append(days, ds.Value(", "))
			}
			days = append(days, labelMsg(d))
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingCalendarWeekend), Value: ds.Group(days...)})
	}
	return ds.Facts{Items: facts}
}

// calendarChart is when each period's close tasks are due, from the first
// to the last due date, on one time axis; a period without a task due is
// left out of it (the table says so).
func calendarChart(c CalendarYear) ds.Gantt {
	g := ds.Gantt{Title: ds.M(i18n.ClosingCalendarChart), Sub: ds.M(i18n.ClosingCalendarChartSub), Category: ds.M(i18n.ClosingPeriod),
		Start: ds.M(i18n.ClosingCalendarFirstDue), End: ds.M(i18n.ClosingCalendarLastDue), State: ds.M(i18n.ClosingCalendarClose), Span: 12}
	for _, pd := range c.Periods {
		if pd.FirstDue == nil || pd.LastDue == nil {
			continue
		}
		state := ds.M(i18n.ClosingCalendarNotStarted)
		if pd.Close != nil {
			state = labelMsg(pd.Close.Status)
		}
		g.Rows = append(g.Rows, ds.GanttBar{Label: yearText(pd.Period), Start: *pd.FirstDue, End: *pd.LastDue, State: state})
	}
	return g
}

// calendarTable is the year's periods in their order, each with its close
// linked where one is started.
func calendarTable(c CalendarYear) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingCalendarTitle),
		Columns: columns([]i18n.Key{i18n.ClosingPeriod, i18n.ClosingCalendarFrom, i18n.ClosingCalendarTo, i18n.PeriodStatus, i18n.ClosingCalendarFirstDue,
			i18n.ClosingCalendarLastDue, i18n.ClosingCalendarClose, i18n.ClosingTasks}),
		Empty: ds.Empty{Icon: "calendar", Title: ds.M(i18n.ClosingCalendarEmpty)},
	}
	for _, pd := range c.Periods {
		closeState, tasks, path := templ.Component(ds.M(i18n.ClosingCalendarNotStarted)), none, ""
		if pd.Close != nil {
			closeState, tasks, path = labelTag(pd.Close.Status, closeTone(pd.Close.Status)), taskCounts(pd.Close.Done, pd.Close.Total, pd.Close.Overdue),
				pd.Close.Path
		}
		t.Rows = append(t.Rows, ds.Row{Href: path, Cells: []templ.Component{ds.M(i18n.PeriodHeading, pd.Period, yearText(c.Year)), ds.Date(pd.Start),
			ds.Date(pd.End), labelTag(pd.Status, periodTone(pd.Status)), optionalDate(pd.FirstDue), optionalDate(pd.LastDue), closeState, tasks}})
	}
	return t
}
