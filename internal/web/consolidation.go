package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Consolidation: the group's runs, a run with its balances and entries, the intercompany differences and the consolidated statements (batch 117, lane consolidation; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, and the runs' list with the
// start of a run; a run's page and the decisions on it are in
// consolidation_run.go, its intercompany differences in
// consolidation_differences.go and its statements in
// consolidation_statement.go. Every figure is the API's (ADR-0059): the
// workspace adds, nets and rounds nothing, and who may start, finalize,
// discard and accept is the API's to decide; the pages only hide what the
// person's permissions do not hold (advisory, ADR-0052 §7).

// The permissions the lane's screens hide by: each the x-permission of
// the operation it stands for.
const (
	permReadConsolidation   = "consolidation.read"
	permManageRuns          = "consolidation.run.manage"
	permFinalizeRuns        = "consolidation.run.finalize"
	permAcceptDifferences   = "consolidation.difference.accept"
	consolidationPageSize   = 25
	consolidationGroupLimit = 50 // ADR-0059 §3: at most 50 groups exist
	// consolStatementSize is the API's largest page: a group chart of up
	// to that many accounts of a statement's types is one page, so its
	// sections are whole.
	consolStatementSize = 500
)

// The values of the lane's open enumerations the catalog names.
var (
	consolStatuses = map[string]i18n.Key{"queued": i18n.ConsolStatusQueued, "running": i18n.ConsolStatusRunning, "computed": i18n.ConsolStatusComputed,
		"failed": i18n.ConsolStatusFailed, "final": i18n.ConsolStatusFinal, "superseded": i18n.ConsolStatusSuperseded,
		"discarded": i18n.ConsolStatusDiscarded}
	consolTabs    = []string{"", "queued", "running", "computed", "failed", "final", "superseded", "discarded"}
	consolRoles   = map[string]i18n.Key{"parent": i18n.ConsolRoleParent, "member": i18n.ConsolRoleMember}
	consolKinds   = map[string]i18n.Key{"balance": i18n.ConsolKindBalance, "prior_results": i18n.ConsolKindPrior, "cta": i18n.ConsolKindCTA}
	consolEntries = map[string]i18n.Key{"intercompany": i18n.ConsolEntryIntercompany, "investment": i18n.ConsolEntryInvestment, "nci": i18n.ConsolEntryNCI}
	consolDiffs   = map[string]i18n.Key{"matched": i18n.ConsolDiffMatched, "within_tolerance": i18n.ConsolDiffWithin, "open": i18n.ConsolDiffOpen,
		"accepted": i18n.ConsolDiffAccepted, "outside_group": i18n.ConsolDiffOutside, "no_trading_partner": i18n.ConsolDiffNoPartner}
	consolDiffTabs = []string{"", "open", "accepted", "within_tolerance", "matched", "outside_group", "no_trading_partner"}
	accountRoles   = map[string]i18n.Key{"cta": i18n.ConsolRoleCTA, "retained_earnings": i18n.ConsolRoleRetained, "nci": i18n.ConsolRoleNCI,
		"goodwill": i18n.ConsolRoleGoodwill}
	consolDone = map[string]i18n.Key{"started": i18n.ConsolDoneStarted, "finalized": i18n.ConsolDoneFinalized, "discarded": i18n.ConsolDoneDiscarded,
		"accepted": i18n.ConsolDoneAccepted}
)

// consolidationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) consolidationRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ConsolidationPath, s.signedIn(s.consolidationRuns))
	route("POST "+ui.ConsolStartPath, s.signedIn(s.csrf(s.startConsolidation)))
	route("GET "+ui.ConsolidationPath+"/{id}", s.signedIn(s.consolidationRun))
	for verb := range consolRunOps {
		route("POST "+ui.ConsolidationPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideConsolidation(verb))))
	}
	route("GET "+ui.ConsolidationPath+"/{id}/differences", s.signedIn(s.consolidationDifferences))
	route("POST "+ui.ConsolidationPath+"/{id}/differences/accept", s.signedIn(s.csrf(s.acceptDifference)))
	route("GET "+ui.ConsolidationPath+"/{id}/statements/{statement}", s.signedIn(s.consolidationStatement))
	s.groupRoutes(route)
}

// The reads of the lane's pages: the list's, a run's own page's (one of
// its balances and its entries, by the tab), its differences' and a
// statement's.
var (
	opConsolRun  = Operation{ID: "getConsolidationRun", HiddenBy: permReadConsolidation}
	opConsolList = []Operation{opMe, {ID: "listConsolidationGroups", HiddenBy: permReadConsolidation},
		{ID: "listConsolidationRuns", HiddenBy: permReadConsolidation}, opPickList}
	opConsolPage = []Operation{opMe, opConsolRun, {ID: "listConsolidationBalances", HiddenBy: permReadConsolidation},
		{ID: "listConsolidationEntries", HiddenBy: permReadConsolidation}, opPickList}
	opConsolDifferences = []Operation{opMe, opConsolRun, {ID: "listIntercompanyDifferences", HiddenBy: permReadConsolidation}}
)

// consolRunOps are the operations of the decisions on a run, by verb,
// each hidden by its x-permission; both are people's alone.
var consolRunOps = map[string]Operation{
	ui.ConsolFinalize: {ID: "finalizeConsolidationRun", HiddenBy: permFinalizeRuns, HumanOnly: true},
	ui.ConsolDiscard:  {ID: "discardConsolidationRun", HiddenBy: permManageRuns, HumanOnly: true},
}

// consolidationScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var consolidationScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /consolidation": opConsolList,
		"POST /consolidation/new": append([]Operation{{ID: "createConsolidationRun", HiddenBy: permManageRuns, HumanOnly: true}},
			opConsolList...),
		"GET /consolidation/{id}":             opConsolPage,
		"GET /consolidation/{id}/differences": opConsolDifferences,
		"POST /consolidation/{id}/differences/accept": append([]Operation{{ID: "acceptIntercompanyDifference",
			HiddenBy: permAcceptDifferences, HumanOnly: true}}, opConsolDifferences...),
		"GET /consolidation/{id}/statements/{statement}": {opMe, opConsolRun, {ID: "getConsolidatedStatement", HiddenBy: permReadConsolidation}},
	}
	for verb, op := range consolRunOps {
		screens["POST /consolidation/{id}/"+verb] = append([]Operation{op}, opConsolPage...)
	}
	groupScreens(screens)
	return screens
}()

// consolRunPath is a run's page.
func consolRunPath(id uuid.UUID) string { return ui.ConsolRunPath(id.String()) }

// runStart is what the person sent in the new run's form, and what is
// wrong with it; the form is rendered again with it.
type runStart struct {
	group, year, period          string
	groupErr, yearErr, periodErr i18n.Key
	refusal                      *ui.Refusal
}

// consolidationRuns is the consolidation runs' list.
func (s *Server) consolidationRuns(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showConsolidationRuns(w, r, p, m, http.StatusOK, runStart{})
}

// fiscalYear and regularPeriod are a filter's or the form's number, 0
// for none, and what is wrong with one that is not a year or a period.
func fiscalYear(v string) (int32, i18n.Key) {
	return numberIn(v, 1900, 2999, i18n.ConsolYearInvalid)
}

func regularPeriod(v string) (int32, i18n.Key) {
	return numberIn(v, 1, 12, i18n.ConsolPeriodInvalid)
}

func numberIn(v string, lowest, highest int64, invalid i18n.Key) (int32, i18n.Key) {
	if v == "" {
		return 0, ""
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < lowest || n > highest {
		return 0, invalid
	}
	return int32(n), ""
}

// neededNumber is a fiscal year or a period typed, and what is wrong
// with it: needed when it is empty, invalid when it is not a whole number
// from lowest to highest.
func neededNumber(v string, lowest, highest int64, needed, invalid i18n.Key) (int32, i18n.Key) {
	if v == "" {
		return 0, needed
	}
	return numberIn(v, lowest, highest, invalid)
}

// groupOptions are the groups as a select's choices, by code: nil when
// they could not be listed.
func (s *Server) groupOptions(r *http.Request, chosen string) []ui.Option {
	res, err := s.API.ListConsolidationGroups(r.Context(), gen.ListConsolidationGroupsParams{PageSize: gen.NewOptInt32(consolidationGroupLimit)})
	page, ok := res.(*gen.ConsolidationGroupPage)
	if !ok {
		// Without the groups the list still shows; the filter and the new
		// run are not offered.
		s.Log.WarnContext(r.Context(), "web: the consolidation groups could not be read", unanswered("listConsolidationGroups", res, err)...)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, g := range page.Items {
		out = append(out, ui.Option{Value: g.Code, Text: g.Code + " " + g.Name, Selected: g.Code == chosen})
	}
	return out
}

// showConsolidationRuns renders the list as the query asks, with the new
// run's form holding what was sent, and its refusal.
func (s *Server) showConsolidationRuns(w http.ResponseWriter, r *http.Request, p *person, m me, status int, st runStart) {
	q := r.URL.Query()
	f := ui.ConsolFilters{Status: q.Get(ui.FieldStatus), Year: strings.TrimSpace(q.Get(ui.FieldYear)), Period: strings.TrimSpace(q.Get(ui.FieldPeriod)),
		Groups: s.groupOptions(r, q.Get(ui.FieldGroup))}
	f.Picks = s.groupPicks(r.Context(), m, q.Get(ui.FieldGroup), f.Groups)
	// The group's asset history sheet also reads the companies' journals
	// and assets (x-also-permissions): its link is for a person who may
	// read all three, as the API decides.
	l := ui.ConsolList{Tabs: consolStatusTabs(q), StartRefusal: st.refusal,
		AssetSheet: m.may(permReadEntries) && m.may(permReadAssets)}
	if m.may(permManageRuns) && len(f.Groups) > 0 {
		groups := make([]ui.Option, 0, len(f.Groups))
		for _, g := range f.Groups {
			groups = append(groups, ui.Option{Value: g.Value, Text: g.Text, Selected: g.Value == st.group})
		}
		l.Start = &ui.ConsolStartForm{CSRF: p.CSRF, Key: uuid.NewString(), Groups: groups, Year: st.year, Period: st.period,
			GroupError: st.groupErr, YearError: st.yearErr, PeriodError: st.periodErr, Picks: s.groupPicks(r.Context(), m, formCompany(groups), nil)}
	}
	params := gen.ListConsolidationRunsParams{PageSize: gen.NewOptInt32(consolidationPageSize)}
	var year, period int32
	year, f.YearError = fiscalYear(f.Year)
	period, f.PeriodError = regularPeriod(f.Period)
	l.Filters = f
	if f.YearError != "" || f.PeriodError != "" {
		l.Invalid = true
		if status == http.StatusOK {
			status = http.StatusBadRequest
		}
		s.render(w, r, status, ui.ConsolidationRuns(s.page(i18n.ConsolTitle, ui.ConsolidationPath, p, m), l))
		return
	}
	setString(&params.GroupCode, q.Get(ui.FieldGroup))
	setString(&params.Status, f.Status)
	setString(&params.PageToken, q.Get("page"))
	setNumber(&params.FiscalYear, year)
	setNumber(&params.Period, period)
	res, err := s.API.ListConsolidationRuns(r.Context(), params)
	page, ok := res.(*gen.ConsolidationRunPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listConsolidationRuns", res, err)
		if !show {
			return
		}
		l.Refusal = explainIn(i18n.ConsolProblems, i18n.ConsolRefusedTitle, prob, m)
		if status == http.StatusOK {
			status = int(prob.Status)
		}
	} else {
		l.Rows = consolRunRows(page.Items)
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.ConsolRunsPath(with(q, "page", next))
		}
	}
	s.render(w, r, status, ui.ConsolidationRuns(s.page(i18n.ConsolTitle, ui.ConsolidationPath, p, m), l))
}

// setString and setNumber set an optional parameter that is given.
func setString(o *gen.OptString, v string) {
	if v != "" {
		*o = gen.NewOptString(v)
	}
}

func setNumber(o *gen.OptInt32, v int32) {
	if v != 0 {
		*o = gen.NewOptInt32(v)
	}
}

// consolStatusTabs are the run statuses, each keeping the other filters.
func consolStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(consolTabs))
	for _, st := range consolTabs {
		k := consolStatuses[st]
		if st == "" {
			k = i18n.ConsolStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.ConsolRunsPath(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// consolRunRows are a page of runs; the open differences of each are the
// API's count of them, nil when it counts none open.
func consolRunRows(items []gen.ConsolidationRun) []ui.ConsolRunRow {
	out := make([]ui.ConsolRunRow, 0, len(items))
	for _, run := range items {
		row := ui.ConsolRunRow{Path: consolRunPath(run.ID), Group: run.GroupCode, GroupName: run.GroupName, Year: run.FiscalYear, Period: run.Period,
			End: run.PeriodEnd, Status: labelOf(consolStatuses, run.Status), Stale: run.Stale.Or(false), Started: run.CreatedAt}
		for _, c := range run.DifferenceCounts {
			if c.Status == "open" {
				row.Open = &c.Count
			}
		}
		out = append(out, row)
	}
	return out
}

// check is what is wrong with the new run, checked before the API is
// called so it stays on the page, and the body to send.
func (st *runStart) check() gen.ConsolidationRunStart {
	body := gen.ConsolidationRunStart{GroupCode: st.group}
	if st.group == "" {
		st.groupErr = i18n.ConsolGroupNeeded
	}
	if body.FiscalYear, st.yearErr = fiscalYear(st.year); body.FiscalYear == 0 {
		st.yearErr = i18n.ConsolYearInvalid
	}
	if body.Period, st.periodErr = regularPeriod(st.period); body.Period == 0 {
		st.periodErr = i18n.ConsolPeriodInvalid
	}
	return body
}

// startConsolidation starts a run (createConsolidationRun, an operation):
// done, the person goes to the run's page; refused, the list says why and
// keeps what was sent.
func (s *Server) startConsolidation(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ConsolidationPath, i18n.ConsolBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	st := runStart{group: f.Get(ui.FieldGroup), year: strings.TrimSpace(f.Get(ui.FieldYear)), period: strings.TrimSpace(f.Get(ui.FieldPeriod))}
	body := st.check()
	if st.groupErr != "" || st.yearErr != "" || st.periodErr != "" {
		s.showConsolidationRuns(w, r, p, m, http.StatusUnprocessableEntity, st)
		return
	}
	res, err := s.API.CreateConsolidationRun(r.Context(), &body, gen.CreateConsolidationRunParams{IdempotencyKey: key})
	if op, ok := res.(*gen.OperationHeaders); ok {
		// The operation names its run from the start; one that does not
		// leaves the list to find it in.
		next := ui.ConsolidationPath
		if rest, found := strings.CutPrefix(op.Response.Resource.Value, consolRunResource); found && !op.Response.Resource.Null {
			if id, err := uuid.Parse(rest); err == nil {
				next = consolRunPath(id) + "?done=started"
			}
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createConsolidationRun", res, err); show {
		st.refusal = explainIn(i18n.ConsolProblems, i18n.ConsolStartRefusedTitle, prob, m)
		st.refusal.ID = "start-refusal"
		s.showConsolidationRuns(w, r, p, m, int(prob.Status), st)
	}
}

// consolRunResource is the API path of a consolidation run, as its
// operation names it.
const consolRunResource = "/v1/consolidation-runs/"
