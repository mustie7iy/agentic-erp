package web

import (
	"context"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A report's schedule (scheduleReport; ADR-0076 §4) and its shares
// (createReportShare; §7), each its owner's form. A schedule runs the
// report daily, weekly on a weekday or monthly on a day (1 to 28, so
// every month has it), dated in a company's time zone; the worker runs
// it as its owner and keeps each run. A share gives one person, or a
// role's holders on the day they read, the report's rows within their
// own access; it is a person's decision alone (x-agent: false), so the
// people offered are people (kind human) and the owner is not among
// them. People and roles are listed for a person who may read access
// (identity.access.read); for another their ids are typed. Every rule
// (an owner's report alone, an active one, a share once at a time) is
// the API's, said above the form. The schedule is posted at the version
// read; both forms keep their idempotency key through the screen's own
// checks and take a new one after the API's refusal. A person who may
// not change reports is told so with 403 and nothing more is read.

// savedRepMaxPeople is the most people and roles the share's form
// offers, the API's largest page.
const savedRepMaxPeople = 500

// savedRepScheduleFields and savedRepShareFields are the forms' fields.
var (
	savedRepScheduleFields = []string{ui.FieldSavedRepFrequency, ui.FieldSavedRepCompany, ui.FieldSavedRepWeekday, ui.FieldSavedRepDay}
	savedRepShareFields    = []string{ui.FieldSavedRepPerson, ui.FieldSavedRepRole}
)

// savedRepScheduleBarred and savedRepShareBarred are the forms' pages
// for a person who may not change reports.
func savedRepScheduleBarred(shell ui.Shell) templ.Component {
	return ui.SavedRepSchedulePage(shell, ui.SavedRepScheduleForm{Barred: true})
}

func savedRepShareBarred(shell ui.Shell) templ.Component {
	return ui.SavedRepSharePage(shell, ui.SavedRepShareForm{Barred: true})
}

// savedRepFormStart is a report's form's start: the report's id, the
// person who may change reports, and the report read; ok is false when
// the answer is already written.
func (s *Server) savedRepFormStart(w http.ResponseWriter, r *http.Request, p *person, title i18n.Key,
	barred func(ui.Shell) templ.Component) (me, gen.Report, string, bool) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return me{}, gen.Report{}, "", false
	}
	m, ok := s.savedRepMay(w, r, p, title, barred)
	if !ok {
		return m, gen.Report{}, "", false
	}
	rep, tag, ok := s.readSavedRep(w, r, p, m, id)
	return m, rep, tag, ok
}

// savedRepScheduleForm is the report's schedule's form, holding its
// schedule (a new one daily).
func (s *Server) savedRepScheduleForm(w http.ResponseWriter, r *http.Request, p *person) {
	m, rep, tag, ok := s.savedRepFormStart(w, r, p, i18n.SavedRepScheduleTitle, savedRepScheduleBarred)
	if !ok {
		return
	}
	t := savedRepEntry{v: map[string]string{ui.FieldSavedRepFrequency: "daily"}}
	if sc, set := rep.Schedule.Get(); set {
		t.v[ui.FieldSavedRepFrequency], t.v[ui.FieldSavedRepCompany] = sc.Frequency, sc.Company
		t.v[ui.FieldSavedRepWeekday], t.v[ui.FieldSavedRepDay] = savedRepNumber(sc.Weekday), savedRepNumber(sc.DayOfMonth)
	}
	s.showSavedRepSchedule(w, r, p, m, http.StatusOK, rep, tag, t)
}

// savedRepNumber is a number the API may leave out, "" when it does.
func savedRepNumber(n gen.OptInt32) string {
	if v, ok := n.Get(); ok {
		return strconv.Itoa(int(v))
	}
	return ""
}

// showSavedRepSchedule renders the schedule's form with status, holding
// what was typed, with the companies by code (the only one chosen).
func (s *Server) showSavedRepSchedule(w http.ResponseWriter, r *http.Request, p *person, m me, status int, rep gen.Report, tag string,
	t savedRepEntry) {
	f := ui.SavedRepScheduleForm{ID: rep.ID.String(), Title: rep.Title, CSRF: p.CSRF, ETag: tag, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs,
		Refusal: t.refusal}
	if entities := s.entities(r.Context(), m); entities != nil {
		f.Companies = []ui.Option{}
		for _, e := range entities {
			chosen := t.v[ui.FieldSavedRepCompany] == e.Code || len(entities) == 1
			f.Companies = append(f.Companies, ui.Option{Value: e.Code, Text: codeName(e.Code, e.Name), Selected: chosen})
		}
		sortOptions(f.Companies)
	}
	s.render(w, r, status, ui.SavedRepSchedulePage(s.page(i18n.SavedRepScheduleTitle, ui.SavedReportsPath, p, m), f))
}

// savedRepScheduleSend sets the report's schedule. Done, its page says
// so; not valid or refused, the form says why and keeps what was typed.
func (s *Server) savedRepScheduleSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.SavedRepPart(id.String(), ui.SavedRepSchedule), i18n.SavedRepBack)
	if !ok {
		return
	}
	m, rep, tag, ok := s.savedRepFormStart(w, r, p, i18n.SavedRepScheduleTitle, savedRepScheduleBarred)
	if !ok {
		return
	}
	t := savedRepEntryOf(r.PostForm, savedRepScheduleFields...)
	body := t.checkSchedule()
	if len(t.errs) > 0 {
		t.key = key
		s.showSavedRepSchedule(w, r, p, m, http.StatusUnprocessableEntity, rep, tag, t)
		return
	}
	res, err := s.API.ScheduleReport(r.Context(), &body, gen.ScheduleReportParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.RemoveReportOKHeaders); ok {
		http.Redirect(w, r, ui.SavedReportPath(id.String())+"?"+savedRepDoneField+"=scheduled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "scheduleReport", res, err); show {
		t.refuse(prob, m, i18n.SavedRepScheduleRefused)
		s.showSavedRepSchedule(w, r, p, m, int(prob.Status), rep, tag, t)
	}
}

// checkSchedule checks the schedule's fields as the contract has them
// and answers the schedule they make: a weekday for a weekly one alone,
// a day of the month for a monthly one alone.
func (t *savedRepEntry) checkSchedule() gen.ReportScheduleSet {
	body := gen.ReportScheduleSet{Frequency: t.v[ui.FieldSavedRepFrequency], Company: t.v[ui.FieldSavedRepCompany]}
	if _, known := savedRepFrequencies[body.Frequency]; !known {
		t.fail(ui.FieldSavedRepFrequency, i18n.SavedRepFrequencyNeeded)
	}
	t.checkText(ui.FieldSavedRepCompany, 20, i18n.SavedRepCompanyNeeded, i18n.SavedRepCompanyNeeded)
	switch body.Frequency {
	case "weekly":
		body.Weekday = t.checkDay(ui.FieldSavedRepWeekday, 7, i18n.SavedRepWeekdayNeeded)
	case "monthly":
		body.DayOfMonth = t.checkDay(ui.FieldSavedRepDay, 28, i18n.SavedRepDayNeeded)
	}
	return body
}

// checkDay checks a day's number, 1 to max.
func (t *savedRepEntry) checkDay(field string, max int, wrong i18n.Key) gen.OptInt32 {
	n, err := strconv.ParseInt(t.v[field], 10, 32)
	if err != nil || n < 1 || n > int64(max) {
		t.fail(field, wrong)
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(int32(n))
}

// savedRepShareForm is the form that shares the report.
func (s *Server) savedRepShareForm(w http.ResponseWriter, r *http.Request, p *person) {
	m, rep, _, ok := s.savedRepFormStart(w, r, p, i18n.SavedRepShareTitle, savedRepShareBarred)
	if !ok {
		return
	}
	s.showSavedRepShare(w, r, p, m, http.StatusOK, rep, savedRepEntry{v: map[string]string{}})
}

// showSavedRepShare renders the share's form with status, holding what
// was typed, with the people and roles to choose from.
func (s *Server) showSavedRepShare(w http.ResponseWriter, r *http.Request, p *person, m me, status int, rep gen.Report, t savedRepEntry) {
	f := ui.SavedRepShareForm{ID: rep.ID.String(), Title: rep.Title, CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs, Refusal: t.refusal}
	if m.may(permSavedRepPeople) {
		f.People, f.Roles = s.savedRepPeople(r.Context(), m, t.v[ui.FieldSavedRepPerson]), s.savedRepRoles(r.Context(), t.v[ui.FieldSavedRepRole])
	}
	s.render(w, r, status, ui.SavedRepSharePage(s.page(i18n.SavedRepShareTitle, ui.SavedReportsPath, p, m), f))
}

// savedRepPeople are the tenant's active people but the person, by name,
// the chosen one (by its id) selected; nil when they could not be read
// (logged): their ids are typed then.
func (s *Server) savedRepPeople(ctx context.Context, m me, chosen string) []ui.Option {
	res, err := s.API.ListPrincipals(ctx, gen.ListPrincipalsParams{Kind: gen.NewOptString("human"), Status: gen.NewOptString("active"),
		PageSize: gen.NewOptInt32(savedRepMaxPeople)})
	page, ok := res.(*gen.PrincipalPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the people could not be read", unanswered("listPrincipals", res, err)...)
		return nil
	}
	out := []ui.Option{}
	for _, pr := range page.Items {
		if pr.ID != m.ID {
			out = append(out, ui.Option{Value: pr.ID.String(), Text: pr.DisplayName, Selected: pr.ID.String() == chosen})
		}
	}
	sortOptions(out)
	return out
}

// savedRepRoles are the tenant's active roles by code and name, the
// chosen one (by its id) selected; nil when they could not be read
// (logged).
func (s *Server) savedRepRoles(ctx context.Context, chosen string) []ui.Option {
	res, err := s.API.ListRoles(ctx, gen.ListRolesParams{Status: gen.NewOptString("active"), PageSize: gen.NewOptInt32(savedRepMaxPeople)})
	page, ok := res.(*gen.RolePage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the roles could not be read", unanswered("listRoles", res, err)...)
		return nil
	}
	out := []ui.Option{}
	for _, role := range page.Items {
		out = append(out, ui.Option{Value: role.ID.String(), Text: codeName(role.Code, role.Name), Selected: role.ID.String() == chosen})
	}
	sortOptions(out)
	return out
}

// savedRepShareSend shares the report. Done, its page says so and lists
// the share; not valid or refused, the form says why and keeps what was
// chosen.
func (s *Server) savedRepShareSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return
	}
	key, ok := s.formKey(w, r, ui.NewSavedRepSharePath(id.String()), i18n.SavedRepBack)
	if !ok {
		return
	}
	m, rep, _, ok := s.savedRepFormStart(w, r, p, i18n.SavedRepShareTitle, savedRepShareBarred)
	if !ok {
		return
	}
	t := savedRepEntryOf(r.PostForm, savedRepShareFields...)
	body := t.checkShare()
	if len(t.errs) > 0 {
		t.key = key
		s.showSavedRepShare(w, r, p, m, http.StatusUnprocessableEntity, rep, t)
		return
	}
	res, err := s.API.CreateReportShare(r.Context(), &body, gen.CreateReportShareParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ReportShareHeaders); ok {
		http.Redirect(w, r, ui.SavedReportPath(id.String())+"?"+savedRepDoneField+"=shared", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createReportShare", res, err); show {
		t.refuse(prob, m, i18n.SavedRepShareRefused)
		s.showSavedRepShare(w, r, p, m, int(prob.Status), rep, t)
	}
}

// checkShare checks the share's choice, one person or one role, each by
// its id, and answers the share it makes.
func (t *savedRepEntry) checkShare() gen.ReportShareCreate {
	person, role := t.v[ui.FieldSavedRepPerson], t.v[ui.FieldSavedRepRole]
	var body gen.ReportShareCreate
	switch {
	case person == "" && role == "":
		t.fail(ui.FieldSavedRepPerson, i18n.SavedRepShareNeeded)
	case person != "" && role != "":
		t.fail(ui.FieldSavedRepRole, i18n.SavedRepShareBoth)
	case person != "":
		body.PrincipalID = t.checkID(ui.FieldSavedRepPerson)
	default:
		body.RoleID = t.checkID(ui.FieldSavedRepRole)
	}
	return body
}

// checkID checks a field that is an id.
func (t *savedRepEntry) checkID(field string) gen.OptUUID {
	id, err := uuid.Parse(t.v[field])
	if err != nil {
		t.fail(field, i18n.SavedRepIDInvalid)
		return gen.OptUUID{}
	}
	return gen.NewOptUUID(id)
}
