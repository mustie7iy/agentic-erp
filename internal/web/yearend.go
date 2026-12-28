package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Year-end: the year closes with their tasks and sign-off, and the balance carry-forwards (batch 117, lane yearend; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, what its two lists share, and
// the year closes' list with the start of a year close (ADR-0060 §8). A
// year close's page and the actions on it are yearend_close.go, the
// carry-forwards yearend_carry.go. Every figure and count shown is the
// API's; segregation of duties at the sign-off is the API's too, and the
// page says so by the problem's code.

// The permissions the lane's screens hide by, each the x-permission of
// the operation it stands for.
const (
	permYearEndRead    = "closing.close.read"
	permYearEndManage  = "closing.close.manage"
	permYearEndSignOff = "closing.close.sign_off"
	permCarryRun       = "ledger.carry_forward.run"
)

// A list page shows yearEndPageSize closes or runs; with
// getCurrentPrincipal and listLegalEntities it makes three calls
// (ADR-0052 §10: six).
const yearEndPageSize = 25

// The year close statuses the catalog names, and the list's tabs (every
// status first).
var (
	yearCloseStatuses = map[string]i18n.Key{"open": i18n.YearEndStatusOpen, "signed_off": i18n.YearEndStatusSignedOff}
	yearCloseTabs     = []string{"", "open", "signed_off"}
)

// yearTaskOps are the operations of the actions on a year close's task,
// by verb, each hidden by its x-permission; all are people's alone.
var yearTaskOps = map[string]Operation{
	ui.YearTaskComplete: {ID: "completeYearCloseTask", HiddenBy: permYearEndManage, HumanOnly: true},
	ui.YearTaskCheck:    {ID: "checkYearCloseTask", HiddenBy: permYearEndManage, HumanOnly: true},
	ui.YearTaskReopen:   {ID: "reopenYearCloseTask", HiddenBy: permYearEndManage, HumanOnly: true},
}

// The reads of the lane's pages: the year closes' list and a year close's
// page, the carry-forward runs' list and a run's page. The API names the
// companies, ledgers and people on each, so none is looked up besides.
var (
	opYearCloses    = []Operation{opMe, opCompanies, opPickList, {ID: "listYearCloses", HiddenBy: permYearEndRead}}
	opYearClose     = append([]Operation{opMe, {ID: "getYearClose", HiddenBy: permYearEndRead}}, opPeople...)
	opCarryForwards = []Operation{opMe, opCompanies, opPickList, {ID: "listBalanceCarryForwards", HiddenBy: permReadEntries}}
	opCarryForward  = []Operation{opMe, {ID: "getBalanceCarryForward", HiddenBy: permReadEntries},
		{ID: "listBalanceCarryForwardBalances", HiddenBy: permReadEntries}}
)

// yearEndRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// A form is posted under the page it is on, so a sign-in again comes back
// to that page (its path's parent).
func (s *Server) yearEndRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.YearEndPath, s.signedIn(s.yearCloses))
	route("POST "+ui.YearEndStartPath, s.signedIn(s.csrf(s.startYearClose)))
	route("GET "+ui.YearEndPath+"/{id}", s.signedIn(s.yearClose))
	for verb := range yearTaskOps {
		route("POST "+ui.YearEndPath+"/{id}/"+verb, s.signedIn(s.csrf(s.actYearTask(verb))))
	}
	route("POST "+ui.YearEndPath+"/{id}/"+ui.YearEndSignOff, s.signedIn(s.csrf(s.signOffYearClose)))
	route("POST "+ui.YearEndPath+"/{id}/"+ui.TaskAssign, s.signedIn(s.csrf(s.assignYearTask)))
	route("GET "+ui.CarryForwardsPath, s.signedIn(s.carryForwards))
	route("POST "+ui.CarryRunPath, s.signedIn(s.csrf(s.runCarryForward)))
	route("GET "+ui.CarryForwardsPath+"/{id}", s.signedIn(s.carryForward))
}

// yearEndScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var yearEndScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET " + ui.YearEndPath:           opYearCloses,
		"POST " + ui.YearEndStartPath:     append([]Operation{{ID: "createYearClose", HiddenBy: permYearEndManage, HumanOnly: true}}, opYearCloses...),
		"GET " + ui.YearEndPath + "/{id}": opYearClose,
		"POST " + ui.YearEndPath + "/{id}/" + ui.YearEndSignOff: append([]Operation{{ID: "signOffYearClose", HiddenBy: permYearEndSignOff, HumanOnly: true}},
			opYearClose...),
		"GET " + ui.CarryForwardsPath:           opCarryForwards,
		"POST " + ui.CarryRunPath:               append([]Operation{{ID: "runBalanceCarryForward", HiddenBy: permCarryRun, HumanOnly: true}}, opCarryForwards...),
		"GET " + ui.CarryForwardsPath + "/{id}": opCarryForward,
	}
	for verb, op := range yearTaskOps {
		screens["POST "+ui.YearEndPath+"/{id}/"+verb] = append([]Operation{op}, opYearClose...)
	}
	screens["POST "+ui.YearEndPath+"/{id}/"+ui.TaskAssign] = append([]Operation{{ID: "updateYearCloseTask", HiddenBy: permYearEndManage, HumanOnly: true}},
		opYearClose...)
	return screens
}()

// yearClosePath is a year close's page.
func yearClosePath(id uuid.UUID) string { return ui.YearEndPath + "/" + id.String() }

// yearEndTyped is what the person sent in a year-end list's form (the
// start of a year close, the run of a carry-forward) and what is wrong
// with it; the form is rendered again with it.
type yearEndTyped struct {
	company, year       string
	fresh               bool // not sent yet: of the company and year the list is filtered by
	companyErr, yearErr i18n.Key
	refusal             *ui.Refusal
}

// check is what is wrong with what was typed, checked before the API is
// called so it stays on the page, and the company and year to send.
func (t *yearEndTyped) check() (uuid.UUID, int32) {
	company, err := uuid.Parse(t.company)
	if err != nil {
		t.companyErr = i18n.ProposeCompanyNeeded
	}
	var year int32
	_, year, t.yearErr = yearOf(t.year)
	return company, year
}

// yearEndSent reads a year-end list's form as it was posted.
func yearEndSent(r *http.Request) yearEndTyped {
	return yearEndTyped{company: r.PostForm.Get(ui.FieldCompany), year: strings.TrimSpace(r.PostForm.Get(ui.FieldYear))}
}

// yearEndStart is a year-end list's form, fresh (a new idempotency key)
// and holding what was sent; a form not sent yet is of the company and
// year the list is filtered by, or the only company.
func (s *Server) yearEndStart(ctx context.Context, p *person, m me, companies map[uuid.UUID]string, q url.Values, t yearEndTyped) *ui.YearEndStart {
	if t.fresh {
		t.company, t.year = datedCompany(q.Get(ui.FieldCompany), companyOptions(companies, "")), q.Get(ui.FieldYear)
	}
	options := companyOptions(companies, t.company)
	return &ui.YearEndStart{CSRF: p.CSRF, Key: uuid.NewString(), Companies: options, Year: t.year,
		CompanyError: t.companyErr, YearError: t.yearErr, Years: s.fiscalYears(ctx, m, formCompany(options), nil)}
}

// yearEndQuery is a year-end list's query: its filters as chosen, the
// company and year to ask the API for, and whether the company is an id;
// a year that is none is the filter's error.
type yearEndQuery struct {
	filters ui.YearEndFilters
	company gen.OptUUID
	year    gen.OptInt32
	status  gen.OptString
	page    gen.OptString
	valid   bool
}

func yearEndQueryOf(q url.Values, companies map[uuid.UUID]string) yearEndQuery {
	out := yearEndQuery{valid: true, filters: ui.YearEndFilters{Status: q.Get(ui.FieldStatus), Companies: companyOptions(companies, q.Get(ui.FieldCompany)),
		Year: strings.TrimSpace(q.Get(ui.FieldYear))}}
	out.company, out.valid = idParam(q.Get(ui.FieldCompany))
	if out.filters.Year != "" {
		var year int32
		_, year, out.filters.YearError = yearOf(out.filters.Year)
		out.year = gen.NewOptInt32(year)
	}
	if out.filters.Status != "" {
		out.status = gen.NewOptString(out.filters.Status)
	}
	if v := q.Get("page"); v != "" {
		out.page = gen.NewOptString(v)
	}
	return out
}

// yearEndKept are the filters of a year-end list's query alone: a tab or
// a next page keeps them, and not the notice of what was just done.
func yearEndKept(q url.Values) url.Values {
	out := url.Values{}
	for _, k := range []string{ui.FieldStatus, ui.FieldCompany, ui.FieldYear} {
		if v := q.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out
}

// yearEndTabs are a year-end list's statuses as tabs, each keeping the
// other filters.
func yearEndTabs(list func(url.Values) string, q url.Values, statuses []string, names map[string]i18n.Key) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(statuses))
	for _, st := range statuses {
		k := names[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: list(with(yearEndKept(q), ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// yearCloses is the year closes' list.
func (s *Server) yearCloses(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showYearCloses(w, r, p, m, http.StatusOK, yearEndTyped{fresh: true})
}

// showYearCloses renders the list as the query asks, with the start's
// form holding what was sent, and its refusal.
func (s *Server) showYearCloses(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t yearEndTyped) {
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	yq := yearEndQueryOf(q, companies)
	yq.filters.Years = s.fiscalYears(r.Context(), m, q.Get(ui.FieldCompany), yq.filters.Companies)
	l := ui.YearCloseList{Tabs: yearEndTabs(ui.YearClosesPath, q, yearCloseTabs, yearCloseStatuses), Filters: yq.filters, StartRefusal: t.refusal}
	if m.may(permReadEntries) {
		l.CarryForwards = ui.CarryForwardsPath
	}
	if m.may(permYearEndManage) && len(companies) > 0 {
		l.Start = s.yearEndStart(r.Context(), p, m, companies, q, t)
	}
	got, ok := s.yearEndRead(w, r, p, m, yq, status, "listYearCloses", i18n.YearEndRefusedTitle, func() (any, bool, error) {
		res, err := s.API.ListYearCloses(r.Context(), gen.ListYearClosesParams{LegalEntityID: yq.company, FiscalYear: yq.year, Status: yq.status,
			PageSize: gen.NewOptInt32(yearEndPageSize), PageToken: yq.page, OrderBy: gen.NewOptString("year_end desc")})
		page, ok := res.(*gen.YearClosePage)
		if ok {
			l.Rows, l.More = yearCloseRows(page.Items), nextList(ui.YearClosesPath, yearEndKept(q), page.NextPageToken)
		}
		return res, ok, err
	})
	if !ok {
		return
	}
	l.Invalid, l.Refusal = got.invalid, got.refusal
	s.render(w, r, got.status, ui.YearCloses(s.page(i18n.YearEndNav, ui.YearEndPath, p, m), l))
}

// yearEndListing is how a year-end list's read went: the page's status,
// a filter in the address that is not valid, and the API's refusal.
type yearEndListing struct {
	status  int
	invalid bool
	refusal *ui.Refusal
}

// yearEndRead reads a year-end list's page with read, which says whether
// the API listed it, unless a filter is wrong: a company that is no id
// refuses the filters, a year that is none is the filter's error, and
// neither asks the API. The API's refusal is the list's, and its status
// the page's unless the page already has one (a form's refusal). ok is
// false when the answer is already written.
func (s *Server) yearEndRead(w http.ResponseWriter, r *http.Request, p *person, m me, yq yearEndQuery, status int, operation string, title i18n.Key,
	read func() (res any, listed bool, err error)) (yearEndListing, bool) {
	out := yearEndListing{status: status}
	switch {
	case !yq.valid:
		out.invalid, out.status = true, http.StatusBadRequest
	case yq.filters.YearError != "":
		out.status = http.StatusUnprocessableEntity
	default:
		res, listed, err := read()
		if listed {
			break
		}
		prob, show := s.refusal(w, r, p, operation, res, err)
		if !show {
			return out, false
		}
		out.refusal = explainIn(i18n.YearEndProblems, title, prob, m)
		if status == http.StatusOK {
			out.status = int(prob.Status)
		}
	}
	return out, true
}

// yearCloseRows are a page of year closes, each as the API names and
// counts it.
func yearCloseRows(items []gen.YearCloseItem) []ui.YearCloseRow {
	out := make([]ui.YearCloseRow, 0, len(items))
	for _, yc := range items {
		out = append(out, ui.YearCloseRow{Path: yearClosePath(yc.ID), CompanyCode: yc.CompanyCode, Company: yc.CompanyName, Year: yc.FiscalYear,
			YearEnd: yc.YearEnd, Status: labelOf(yearCloseStatuses, yc.Status), Done: yc.TasksDone, Total: yc.TasksTotal, Overdue: yc.TasksOverdue,
			SignedOffBy: yc.SignedOffByName.Or(""), SignedOffAt: instantOf(yc.SignedOffAt)})
	}
	return out
}

// startYearClose opens a company's year close (createYearClose, people
// only): done, the person goes to its page; refused, the list says why
// and keeps what was sent.
func (s *Server) startYearClose(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.YearEndPath, i18n.YearEndBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := yearEndSent(r)
	company, year := t.check()
	if t.companyErr != "" || t.yearErr != "" {
		s.showYearCloses(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CreateYearClose(r.Context(), &gen.YearCloseCreate{LegalEntityID: company, FiscalYear: year}, gen.CreateYearCloseParams{IdempotencyKey: key})
	if got, ok := res.(*gen.YearCloseHeaders); ok {
		http.Redirect(w, r, yearClosePath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createYearClose", res, err); show {
		t.refusal = explainIn(i18n.YearEndProblems, i18n.YearEndStartRefusedTitle, prob, m)
		t.refusal.ID = "year-end-start-refusal"
		s.showYearCloses(w, r, p, m, int(prob.Status), t)
	}
}

// yearEndYear is a fiscal year as a query holds it.
func yearEndYear(y int32) string { return strconv.Itoa(int(y)) }
