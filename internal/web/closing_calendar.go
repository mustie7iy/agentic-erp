package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The close calendar (ADR-0058 §3, getCloseCalendar; lane scrclose, PO
// 2026-12-22): a company's fiscal year of the leading ledger's regular
// periods, each with its posting status, the first and last due dates of
// its close's tasks (or the template's, before a close is started) and
// its close, linked. The closes' list leads to it. It opens on the
// company the page before named (defaultCompanyIn) and on that company's
// year today; every date and count is the API's.

// opCloseCalendar are the calendar's reads: who the person is, the
// companies to choose from, the company's date for the default year, and
// the calendar.
var opCloseCalendar = []Operation{opMe, opCompanies, opToday, opPickList, {ID: "getCloseCalendar", HiddenBy: permReadCloses}}

// weekdays are the weekend days the catalog names.
var weekdays = map[string]i18n.Key{"monday": i18n.WeekdayMonday, "tuesday": i18n.WeekdayTuesday, "wednesday": i18n.WeekdayWednesday,
	"thursday": i18n.WeekdayThursday, "friday": i18n.WeekdayFriday, "saturday": i18n.WeekdaySaturday, "sunday": i18n.WeekdaySunday}

// closeCalendar is the calendar of the company and year the address
// names: without a company to choose, the page says so; a filter that is
// no company or no year is said on it, and nothing is read.
func (s *Server) closeCalendar(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.CalendarFilters{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Year: strings.TrimSpace(q.Get(ui.FieldYear))}
	v := ui.CloseCalendarPage{Filters: f}
	company := defaultCompanyIn(q, recentCompany(r), v.Filters.Companies)
	if company == "" {
		s.render(w, r, http.StatusOK, ui.CloseCalendar(s.page(i18n.ClosingCalendarTitle, ui.ClosingPath, p, m), v))
		return
	}
	if v.Filters.Year == "" {
		v.Filters.Year = s.year(ctx, m, company)
	}
	v.Filters.Years = s.fiscalYears(ctx, m, company, nil)
	id, err := uuid.Parse(company)
	_, year, yearErr := yearOf(v.Filters.Year)
	v.Filters.YearError = yearErr
	status := http.StatusOK
	switch {
	case err != nil:
		v.Invalid, status = true, http.StatusBadRequest
	case yearErr != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.GetCloseCalendar(ctx, gen.GetCloseCalendarParams{LegalEntityID: id, FiscalYear: year})
		cal, isCal := res.(*gen.CloseCalendar)
		if !isCal {
			prob, show := s.refusal(w, r, p, "getCloseCalendar", res, err)
			if !show {
				return
			}
			v.Refusal, status = explainIn(i18n.ClosingProblems, i18n.ClosingCalendarRefused, prob, m), int(prob.Status)
			break
		}
		v.Calendar = calendarOf(*cal)
	}
	s.render(w, r, status, ui.CloseCalendar(s.page(i18n.ClosingCalendarTitle, ui.ClosingPath, p, m), v))
}

// calendarOf is the calendar as the page shows it: its periods in their
// order, each close linked to its page.
func calendarOf(cal gen.CloseCalendar) *ui.CalendarYear {
	out := &ui.CalendarYear{Company: strings.TrimSpace(cal.CompanyCode.Or("") + " " + cal.CompanyName.Or("")), Year: cal.FiscalYear,
		Ledger: cal.LedgerCode + " " + cal.LedgerName}
	for _, d := range cal.Weekend {
		out.Weekend = append(out.Weekend, labelOf(weekdays, d))
	}
	for _, pd := range cal.Periods {
		row := ui.CalendarPeriod{Period: pd.Period, Start: pd.StartDate, End: pd.EndDate, Status: labelOf(periodStatuses, pd.Status),
			FirstDue: optionalDay(pd.FirstDueOn), LastDue: optionalDay(pd.LastDueOn)}
		if c, ok := pd.Close.Get(); ok {
			row.Close = &ui.CalendarClose{Path: closePath(c.ID), Status: labelOf(closeStatuses, c.Status), Total: c.TasksTotal, Done: c.TasksDone,
				Overdue: c.TasksOverdue}
		}
		out.Periods = append(out.Periods, row)
	}
	return out
}
