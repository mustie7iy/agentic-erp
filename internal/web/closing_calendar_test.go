package web

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// calendarStub is a company in Berlin whose close calendar of 2026 has a
// period closed with its close started, one of a status the workspace
// does not know and none due, and a weekend day it does not know.
func calendarStub(t *testing.T, company, closeID uuid.UUID) map[string]http.HandlerFunc {
	t.Helper()
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	cal := gen.CloseCalendar{LegalEntityID: company, CompanyCode: gen.NewOptString("2000"), CompanyName: gen.NewOptString("Acme GmbH"), FiscalYear: 2026,
		LedgerCode: "0L", LedgerName: "Leading ledger", Weekend: []string{"saturday", "funday"},
		Periods: []gen.CloseCalendarPeriod{
			{Period: 3, StartDate: day(3, 1), EndDate: day(3, 31), Status: "closed", FirstDueOn: gen.NewOptDate(day(3, 30)), LastDueOn: gen.NewOptDate(day(4, 3)),
				Close: gen.NewOptCloseCalendarClose(gen.CloseCalendarClose{ID: closeID, Status: "open", TasksTotal: 4, TasksDone: 1, TasksOverdue: 2})},
			{Period: 4, StartDate: day(4, 1), EndDate: day(4, 30), Status: "frozen", FirstDueOn: gen.NewOptDate(day(4, 29)), LastDueOn: gen.NewOptDate(day(5, 5))},
			{Period: 5, StartDate: day(5, 1), EndDate: day(5, 31), Status: "open"},
		}}
	return map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadCloses, permReadCompanies)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/" + company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-04-02","time_zone":"Europe/Berlin"}`,
			company)),
		"GET /v1/close-calendar": answerOf(t, &cal),
	}
}

// TestCloseCalendar: the calendar opens on the only company and its year
// today; each period with its dates, its status and its close linked, a
// status and a weekday the workspace does not know as they are, a period
// without a task due without dates and left out of the chart; the
// closes' list leads to it. A company that is none, a year that is none,
// the API's refusal and an API that cannot answer are each said; without
// a company the page says there is none.
func TestCloseCalendar(t *testing.T) {
	company, closeID := uuid.New(), uuid.New()
	st := &stubbed{routes: calendarStub(t, company, closeID)}
	_, b, _ := stubStack(t, st)
	r := b.get("/closing/calendar")
	status(t, "the calendar", r, http.StatusOK)
	holds(t, "the calendar", r.page(t).mainText(), "2000 Acme GmbH", "0L Leading ledger", "Saturday, funday", "Period 3 of 2026", "2026-03-30",
		"2026-04-03", "Closed", "1 of 4 done", "Period 4 of 2026", "frozen", "Not started", "Period 5 of 2026", "When each close's tasks are due")
	holds(t, "the calendar's links", r.body, `href="/closing/`+closeID.String()+`"`)
	if got := st.queries[len(st.queries)-1]; got.Get("fiscal_year") != "2026" || got.Get("legal_entity_id") != company.String() {
		t.Errorf("the calendar asked for %v, want the company's year today", got)
	}
	st.routes["GET /v1/period-closes"] = answer(200, `{"items":[]}`)
	holds(t, "the closes' list", b.get("/closing").body, `href="/closing/calendar"`)

	for name, tc := range map[string]struct {
		route   string
		h       http.HandlerFunc
		path    string
		want    int
		message string
	}{
		"a company that is none": {"", nil, "/closing/calendar?legal_entity_id=x", http.StatusBadRequest, "The close calendar cannot be shown"},
		"a year that is none":    {"", nil, "/closing/calendar?fiscal_year=26", http.StatusUnprocessableEntity, "four digits"},
		"refused": {"GET /v1/close-calendar", answer(403, problemJSON(403, "identity.permission_missing")), "/closing/calendar?fiscal_year=2026",
			http.StatusForbidden, "The close calendar cannot be shown"},
		"unavailable": {"GET /v1/close-calendar", answer(503, problemJSON(503, "platform.unavailable")), "/closing/calendar", http.StatusServiceUnavailable, ""},
		"no company":  {"GET /v1/legal-entities", answer(200, `{"items":[]}`), "/closing/calendar", http.StatusOK, "No company to show a close calendar for."},
		"who am I":    {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), "/closing/calendar", http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			routes := calendarStub(t, company, closeID)
			if tc.route != "" {
				routes[tc.route] = tc.h
			}
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.want)
			if tc.message != "" {
				holds(t, name, r.page(t).mainText(), tc.message)
			}
		})
	}
}
