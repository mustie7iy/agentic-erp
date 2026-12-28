package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The close cockpit: the period closes with their tasks and sign-off, and the accrual proposals (batch 117, lane closing; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, the closes' list with the start
// of a close, and the worklist of tasks. A close's page, its decisions
// and its variances are in closing_close.go, the accrual proposals in
// closing_accruals.go. The existing period close screens (/close:
// periods, checks, revaluation) are linked from a close's ledgers and are
// not changed. Segregation of duties is the API's (a preparer is refused
// as the signer where the company separates them), and the page says so
// by the problem's code.

// The permissions the cockpit hides by, each the x-permission of the
// operation it stands for. Every read of a close needs ledger.entry.read
// besides (x-also-permissions), which the API decides.
const (
	permReadCloses     = "closing.close.read"
	permManageCloses   = "closing.close.manage"
	permSignOffCloses  = "closing.close.sign_off"
	permDecideAccruals = "closing.accrual.decide"
)

// closingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) closingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ClosingPath, s.signedIn(s.closes))
	route("POST "+ui.ClosingStartPath, s.signedIn(s.csrf(s.startClose)))
	route("GET "+ui.ClosingTasksPath, s.signedIn(s.closeTasks))
	route("GET "+ui.ClosingCalendarPath, s.signedIn(s.closeCalendar))
	route("GET "+ui.ClosingPath+"/{id}", s.signedIn(s.periodClose))
	route("GET "+ui.ClosingPath+"/{id}"+ui.VariancesSuffix, s.signedIn(s.closeVariances))
	for verb := range closeOps {
		route("POST "+ui.ClosingPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideClose(verb))))
	}
	route("POST "+ui.ClosingPath+"/{id}/"+ui.TaskAssign, s.signedIn(s.csrf(s.assignCloseTask)))
	route("GET "+ui.AccrualsPath, s.signedIn(s.accruals))
	route("GET "+ui.AccrualsPath+"/{id}", s.signedIn(s.accrual))
	route("POST "+ui.AccrualsPath+"/{id}/"+ui.AccrualReject, s.signedIn(s.csrf(s.rejectAccrual)))
	s.commentRoutes(route)
}

// The cockpit's reads: opCloses those of the closes' list (the company's
// date gives the start form its year), opClose those of a close's page
// and opAccrual those of an accrual proposal's.
var (
	opGetClose = Operation{ID: "getPeriodClose", HiddenBy: permReadCloses}
	opCloses   = []Operation{opMe, opCompanies, opToday, opPickList, {ID: "listPeriodCloses", HiddenBy: permReadCloses}}
	opClose    = append([]Operation{opMe, opGetClose}, opPeople...)
	opAccrual  = []Operation{opMe, {ID: "getAccrualProposal", HiddenBy: permReadCloses}}
)

// closeOps are the operations of the decisions on a close and its tasks,
// by verb, each hidden by its x-permission; all are people's alone.
var closeOps = map[string]Operation{
	ui.TaskComplete: {ID: "completeCloseTask", HiddenBy: permManageCloses, HumanOnly: true},
	ui.TaskCheck:    {ID: "checkCloseTask", HiddenBy: permManageCloses, HumanOnly: true},
	ui.TaskReopen:   {ID: "reopenCloseTask", HiddenBy: permManageCloses, HumanOnly: true},
	ui.CloseSignOff: {ID: "signOffPeriodClose", HiddenBy: permSignOffCloses, HumanOnly: true},
}

// closingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var closingScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /closing":                opCloses,
		"POST /closing/start":         append([]Operation{{ID: "createPeriodClose", HiddenBy: permManageCloses, HumanOnly: true}}, opCloses...),
		"GET /closing/tasks":          {opMe, opCompanies, {ID: "listCloseTasks", HiddenBy: permReadCloses}},
		"GET /closing/calendar":       opCloseCalendar,
		"GET /closing/{id}":           opClose,
		"GET /closing/{id}/variances": opVariances,
		"GET /accruals":               {opMe, opCompanies, {ID: "listAccrualProposals", HiddenBy: permReadCloses}},
		"GET /accruals/{id}":          opAccrual,
		"POST /accruals/{id}/reject":  append([]Operation{{ID: "rejectAccrualProposal", HiddenBy: permDecideAccruals, HumanOnly: true}}, opAccrual...),
	}
	for verb, op := range closeOps {
		screens["POST /closing/{id}/"+verb] = append([]Operation{op}, opClose...)
	}
	screens["POST /closing/{id}/"+ui.TaskAssign] = append([]Operation{{ID: "updateCloseTask", HiddenBy: permManageCloses, HumanOnly: true}}, opClose...)
	commentScreens(screens)
	return screens
}()

// A list page of the cockpit shows closingPageSize rows.
const closingPageSize = 25

// The statuses and kinds the catalog names, and the closes' tabs (every
// status first).
var (
	closeStatuses = map[string]i18n.Key{"open": i18n.ClosingStatusOpen, "signed_off": i18n.ClosingStatusSignedOff}
	closeTabs     = []string{"", "open", "signed_off"}
	taskStatuses  = map[string]i18n.Key{"open": i18n.ClosingTaskOpen, "done": i18n.ClosingTaskDone}
	taskKinds     = map[string]i18n.Key{"manual": i18n.ClosingKindManual, "check": i18n.ClosingKindCheck}
)

// closePath is a close's page.
func closePath(id uuid.UUID) string { return ui.ClosingPath + "/" + id.String() }

// taskPath is a close's page with the task chosen, at the task.
func taskPath(id uuid.UUID, code string) string {
	return closePath(id) + "?" + url.Values{ui.FieldTask: {code}}.Encode() + "#" + ui.TaskAnchor
}

// closeStart is what the person sent in the start form, and what is wrong
// with it; the form is rendered again with it.
type closeStart struct {
	company, year, period          string
	fresh                          bool // not sent yet: its year is its company's
	companyErr, yearErr, periodErr i18n.Key
	refusal                        *ui.Refusal
}

// closes is the period closes' list.
func (s *Server) closes(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCloses(w, r, p, m, http.StatusOK, closeStart{fresh: true})
}

// showCloses renders the list as the query asks, with the start form
// holding what was sent, and its refusal.
func (s *Server) showCloses(w http.ResponseWriter, r *http.Request, p *person, m me, status int, st closeStart) {
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	l := ui.CloseList{Tabs: closeStatusTabs(q), StartRefusal: st.refusal, Filters: ui.CloseFilters{Status: q.Get(ui.FieldStatus),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Year: strings.TrimSpace(q.Get(ui.FieldYear))}}
	l.Filters.Years = s.fiscalYears(r.Context(), m, q.Get(ui.FieldCompany), l.Filters.Companies)
	if m.may(permManageCloses) && len(companies) > 0 {
		l.Start = s.startForm(r.Context(), p, m, companies, q.Get(ui.FieldCompany), st)
	}
	params, valid := closeParams(q, &l.Filters)
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.Filters.YearError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListPeriodCloses(r.Context(), params)
		page, ok := res.(*gen.PeriodClosePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listPeriodCloses", res, err)
			if !show {
				return
			}
			l.Refusal = explainIn(i18n.ClosingProblems, i18n.ClosingRefusedTitle, prob, m)
			if status == http.StatusOK {
				status = int(prob.Status)
			}
			break
		}
		l.Rows = closeRows(page.Items)
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.ClosingFor(with(q, "page", next))
		}
	}
	s.render(w, r, status, ui.Closes(s.page(i18n.ClosingTitle, ui.ClosingPath, p, m), l))
}

// closeStatusTabs are the close statuses, each keeping the other filters.
func closeStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(closeTabs))
	for _, st := range closeTabs {
		k := closeStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.ClosingFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// idParam is a filter that is an id: unset when empty; ok is false when
// it is no id.
func idParam(v string) (gen.OptUUID, bool) {
	if v == "" {
		return gen.OptUUID{}, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return gen.OptUUID{}, false
	}
	return gen.NewOptUUID(id), true
}

// closeParams are the API's filters the query asks for, the latest
// period first, and whether its company is an id; a year that is none is
// the filter's error.
func closeParams(q url.Values, f *ui.CloseFilters) (gen.ListPeriodClosesParams, bool) {
	params := gen.ListPeriodClosesParams{PageSize: gen.NewOptInt32(closingPageSize), OrderBy: gen.NewOptString("period_end desc")}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	if f.Year != "" {
		var year int32
		if _, year, f.YearError = yearOf(f.Year); f.YearError == "" {
			params.FiscalYear = gen.NewOptInt32(year)
		}
	}
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid
}

// closeRows are a page of closes, each with its tasks' counts and its
// signer as the API gives them.
func closeRows(items []gen.PeriodCloseItem) []ui.CloseRow {
	out := make([]ui.CloseRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.CloseRow{Path: closePath(c.ID), Year: c.FiscalYear, Period: c.FiscalPeriod, Company: c.CompanyName, PeriodEnd: c.PeriodEnd,
			Status: labelOf(closeStatuses, c.Status), Total: c.TasksTotal, Done: c.TasksDone, Overdue: c.TasksOverdue,
			SignedOffBy: c.SignedOffByName.Or(""), SignedOffAt: instantOf(c.SignedOffAt)})
	}
	return out
}

// instantOf is an instant the API may leave out (a sign-off's of a close
// still open), nil without one.
func instantOf(at gen.OptDateTime) *time.Time {
	if v, ok := at.Get(); ok {
		return &v
	}
	return nil
}

// optionalDay is a date the API may leave out, nil when it does.
func optionalDay(d gen.OptDate) *time.Time {
	if v, ok := d.Get(); ok {
		return &v
	}
	return nil
}

// startForm is the start form, fresh (a new idempotency key; its year
// that of its company's date today, the company the list is filtered by
// or the only one) or holding what was sent.
func (s *Server) startForm(ctx context.Context, p *person, m me, companies map[uuid.UUID]string, filtered string, st closeStart) *ui.CloseStartForm {
	if st.fresh {
		st.company = datedCompany(filtered, companyOptions(companies, ""))
		if day, ok := s.companyDay(ctx, m, st.company); ok {
			st.year = strconv.Itoa(day.Year())
		}
	}
	options := companyOptions(companies, st.company)
	shown := formCompany(options)
	return &ui.CloseStartForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: options, Year: st.year, Period: st.period,
		CompanyError: st.companyErr, YearError: st.yearErr, PeriodError: st.periodErr,
		Years: s.fiscalYears(ctx, m, shown, nil), Periods: regularPeriods(s.fiscalPeriods(ctx, m, shown, ""))}
}

// lastRegularPeriod is the last period a close may be of: the API
// refuses a close of a special period (13 and up, the year close's) with
// 422 closing.special_period.
const lastRegularPeriod = 12

// regularPeriods is the periods' list without the special periods,
// which the API's list of a company's periods holds with the others: the
// start form offers only what a close may be of.
func regularPeriods(l ui.Lookup) ui.Lookup {
	l.Entries = slices.DeleteFunc(slices.Clone(l.Entries), func(e ds.Entry) bool {
		no, err := strconv.Atoi(e.Code)
		return err != nil || no > lastRegularPeriod
	})
	return listedOrTyped(l)
}

// check is what is wrong with the start form, checked before the API is
// called so it stays on the page, and the body to send: the API decides
// which periods a close may be of (a special period is its refusal).
func (st *closeStart) check() gen.PeriodCloseCreate {
	var body gen.PeriodCloseCreate
	var err error
	if body.LegalEntityID, err = uuid.Parse(st.company); err != nil {
		st.companyErr = i18n.ProposeCompanyNeeded
	}
	_, body.FiscalYear, st.yearErr = yearOf(st.year)
	period, err := strconv.ParseInt(st.period, 10, 32)
	if err != nil || period < 1 || period > 16 {
		st.periodErr = i18n.ClosingStartPeriodInvalid
		return body
	}
	body.FiscalPeriod = int32(period)
	return body
}

// startClose starts a close (createPeriodClose): done, the person goes to
// the close's page; refused, the list says why and keeps what was sent.
func (s *Server) startClose(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ClosingPath, i18n.ClosingBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	st := closeStart{company: f.Get(ui.FieldCompany), year: strings.TrimSpace(f.Get(ui.FieldYear)), period: strings.TrimSpace(f.Get(ui.FieldFiscalPeriod))}
	body := st.check()
	if st.companyErr != "" || st.yearErr != "" || st.periodErr != "" {
		s.showCloses(w, r, p, m, http.StatusUnprocessableEntity, st)
		return
	}
	res, err := s.API.CreatePeriodClose(r.Context(), &body, gen.CreatePeriodCloseParams{IdempotencyKey: key})
	if created, ok := res.(*gen.PeriodCloseHeaders); ok {
		http.Redirect(w, r, closePath(created.Response.ID)+"?done=started", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPeriodClose", res, err); show {
		st.refusal = explainIn(i18n.ClosingProblems, i18n.ClosingStartRefusedTitle, prob, m)
		st.refusal.ID = "start-refusal"
		s.showCloses(w, r, p, m, int(prob.Status), st)
	}
}

// closeTasks is a worklist of close tasks (listCloseTasks): the person's
// own open tasks unless the query asks for everyone's or another status.
func (s *Server) closeTasks(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.TaskList{Views: taskViews(q), Filters: ui.TaskFilters{Assignee: q.Get(ui.FieldAssignee), Status: q.Get(ui.FieldStatus),
		Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}}
	status := http.StatusOK
	if params, valid := taskParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCloseTasks(r.Context(), params)
		page, ok := res.(*gen.CloseTaskPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listCloseTasks", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ClosingProblems, i18n.ClosingTasksRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = taskRows(page.Items, "")
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.ClosingTasksFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.CloseTasks(s.page(i18n.ClosingTasksTitle, ui.ClosingPath, p, m), l))
}

// taskViews are whose tasks the worklist shows, each keeping the other
// filters: the person's own, or everyone's.
func taskViews(q url.Values) []ui.StatusTab {
	asked := q.Get(ui.FieldAssignee)
	return []ui.StatusTab{
		{Label: i18n.ClosingViewMine, Path: ui.ClosingTasksFor(with(q, ui.FieldAssignee, "")), Current: asked == ""},
		{Label: i18n.ClosingViewAll, Path: ui.ClosingTasksFor(with(q, ui.FieldAssignee, ui.AssigneeAll)), Current: asked == ui.AssigneeAll},
	}
}

// taskParams are the API's filters the worklist's query asks for, and
// whether they are valid: the person's own tasks (assignee=me) unless
// everyone's are asked for, open ones unless another status is.
func taskParams(q url.Values) (gen.ListCloseTasksParams, bool) {
	params := gen.ListCloseTasksParams{PageSize: gen.NewOptInt32(closingPageSize)}
	assignee := q.Get(ui.FieldAssignee)
	if assignee == "" {
		params.Assignee = gen.NewOptString("me")
	}
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("open")
	case ui.StatusAll:
	default:
		params.Status = gen.NewOptString(st)
	}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid && (assignee == "" || assignee == ui.AssigneeAll)
}

// taskRows are tasks as a list shows them, each linked to its close's
// page with it chosen; the one whose code is chosen is marked.
func taskRows(items []gen.CloseTask, chosen string) []ui.TaskRow {
	out := make([]ui.TaskRow, 0, len(items))
	for _, k := range items {
		out = append(out, ui.TaskRow{Path: taskPath(k.CloseID, k.Code), Code: k.Code, Name: k.Name, Company: k.CompanyName, Year: k.FiscalYear,
			Period: k.FiscalPeriod, Kind: labelOf(taskKinds, k.Kind), Due: k.DueOn, Status: labelOf(taskStatuses, k.Status), Overdue: k.Overdue,
			Blocked: len(k.BlockedBy) > 0, Assignee: k.AssigneeName.Or(""), Selected: chosen != "" && k.Code == chosen})
	}
	return out
}
