package web

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Management reporting: plan/actual and plan comparison by cost or profit
// center (and on the accounts planned without one), center balances, the
// margin and profitability reports, all reads behind one filter bar
// (batch 121, lane coreports; ADR-0050 §7-§8, ADR-0075, ADR-0085).
// Amounts are the API's as it wrote them: the workspace adds none up,
// computes no variance or percentage, and never puts two currencies into
// one figure. This file is the lane's: its routes, its inventory and what
// the five reports share; coreports_plan.go holds plan/actual and the
// comparison, coreports_ledger.go the balances, the margin and the
// profitability.

// The permissions of the margin and the profitability reports, the
// x-permission of each; the plans' read is permReadPlans and the
// balances' permReadCenters (operations.go).
const (
	permCoReportMargin        = "controlling.margin.read"
	permCoReportProfitability = "controlling.profitability.read"
)

// coReportPageSize is how many rows a page of a report shows (the
// screens' 25, within the page-weight budget); coReportLookupSize how many
// plan versions, hierarchies or centers a filter offers.
const (
	coReportPageSize   = 25
	coReportLookupSize = 200
)

// coReportRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// Each report by profit center, and the comparison on accounts, is a page
// of its own: each is its own operation, so its own reads.
func (s *Server) coReportRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.PlanActualPath, s.signedIn(s.coReportPlanActual(ui.CoReportCost)))
	route("GET "+ui.PlanActualProfitPath, s.signedIn(s.coReportPlanActual(ui.CoReportProfit)))
	route("GET "+ui.PlanComparisonPath, s.signedIn(s.coReportComparison(ui.CoReportCost)))
	route("GET "+ui.PlanComparisonProfitPath, s.signedIn(s.coReportComparison(ui.CoReportProfit)))
	route("GET "+ui.PlanComparisonAccountsPath, s.signedIn(s.coReportComparison(ui.CoReportAccount)))
	route("GET "+ui.CenterBalancesPath, s.signedIn(s.coReportBalances(ui.CoReportCost)))
	route("GET "+ui.CenterBalancesProfitPath, s.signedIn(s.coReportBalances(ui.CoReportProfit)))
	route("GET "+ui.MarginReportPath, s.signedIn(s.coReportMargin))
	route("GET "+ui.ProfitabilityPath, s.signedIn(s.coReportProfitability))
}

// The filters' reads: the plan versions, the hierarchies (each offered by
// its top node) and the company's cost or profit centers.
var (
	opCoReportVersions      = Operation{ID: "listPlanCategories", HiddenBy: permReadPlans}
	opCoReportHierarchies   = Operation{ID: "listHierarchies", HiddenBy: permReadCenters}
	opCoReportCostCenters   = Operation{ID: "listCostCenters", HiddenBy: permReadCenters}
	opCoReportProfitCenters = Operation{ID: "listProfitCenters", HiddenBy: permReadCenters}
)

// coReportScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A report by
// center reads the person, the companies, the versions or the accounts,
// the hierarchies, the centers and the report: six; the comparison on
// accounts and the two reports by company read the company's day for the
// default year instead of the centers.
var coReportScreens = map[string][]Operation{
	"GET " + ui.PlanActualPath: {opMe, opCompanies, opCoReportVersions, opCoReportHierarchies, opCoReportCostCenters,
		{ID: "listCostCenterPlanActual", HiddenBy: permReadPlans}, opPickList},
	"GET " + ui.PlanActualProfitPath: {opMe, opCompanies, opCoReportVersions, opCoReportHierarchies, opCoReportProfitCenters,
		{ID: "listProfitCenterPlanActual", HiddenBy: permReadPlans}, opPickList},
	"GET " + ui.PlanComparisonPath: {opMe, opCompanies, opCoReportVersions, opCoReportHierarchies, opCoReportCostCenters,
		{ID: "listCostCenterPlanComparison", HiddenBy: permReadPlans}, opPickList},
	"GET " + ui.PlanComparisonProfitPath: {opMe, opCompanies, opCoReportVersions, opCoReportHierarchies, opCoReportProfitCenters,
		{ID: "listProfitCenterPlanComparison", HiddenBy: permReadPlans}, opPickList},
	"GET " + ui.PlanComparisonAccountsPath: {opMe, opCompanies, opToday, opCoReportVersions, opAccounts,
		{ID: "listAccountPlanComparison", HiddenBy: permReadPlans}, opPickList},
	"GET " + ui.CenterBalancesPath: {opMe, opCompanies, opCoReportHierarchies, opCoReportCostCenters, opAccounts,
		{ID: "listCostCenterBalances", HiddenBy: permReadCenters}, opPickList},
	"GET " + ui.CenterBalancesProfitPath: {opMe, opCompanies, opCoReportHierarchies, opCoReportProfitCenters, opAccounts,
		{ID: "listProfitCenterBalances", HiddenBy: permReadCenters}, opPickList},
	"GET " + ui.MarginReportPath:  {opMe, opCompanies, opToday, {ID: "getMarginReport", HiddenBy: permCoReportMargin}, opPickList},
	"GET " + ui.ProfitabilityPath: {opMe, opCompanies, opToday, opSupplier, {ID: "getProfitabilityReport", HiddenBy: permCoReportProfitability}, opPickList},
}

// coSpec is what a report's page offers besides the company, the year and
// the periods: its address, the centers its rows are by (and so the
// center and node filters), how many plan versions it names, an account or
// a customer by number. With today the default year is the company's
// (opToday), else the workspace clock's: a report by center has no read
// left for it (the clock's year differs from the company's only in the
// hours around the new year, and the filter shows it).
type coSpec struct {
	path      string
	kind      string
	versions  int
	accounts  bool
	customers bool
	itemKeys  bool
	today     bool
}

// coQuery is what a report is asked for: the company, the year and the
// periods, the versions, a center, a node, an account and a customer, and
// the company's chart where the page reads it (an account's number and
// name by its id).
type coQuery struct {
	company          uuid.UUID
	year             int32
	from, to         gen.OptInt32
	version, compare uuid.UUID
	center, node     gen.OptUUID
	account          gen.OptUUID
	customer         gen.OptUUID
	itemKey          gen.OptString
	chart            chart
}

// coReportQuery reads a report's query into the page's filters: the
// companies (the default, defaultCompany, until chosen), the year and the
// periods, then the page's own filters. valid is false when the address names an id that is
// none; a year, a period, an account or a customer that is wrong is its
// field's error. Without a company to show, the query's company is
// uuid.Nil.
func (s *Server) coReportQuery(ctx context.Context, m me, q url.Values, recent string, sp coSpec, f *ui.CoReportFilters) (coQuery, bool) {
	*f = ui.CoReportFilters{Action: sp.path, Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Year: q.Get(ui.FieldYear),
		From: q.Get(ui.FieldPeriodFrom), To: q.Get(ui.FieldPeriodTo), Kind: sp.kind, Accounts: sp.accounts,
		Account: strings.TrimSpace(q.Get(ui.FieldCoReportAccount)), Customers: sp.customers, Customer: strings.TrimSpace(q.Get(ui.FieldCoReportCustomer)),
		ItemKeys: sp.itemKeys, ItemKey: strings.TrimSpace(q.Get(ui.FieldCoReportItemKey))}
	var cq coQuery
	asked := defaultCompanyIn(q, recent, f.Companies)
	if asked == "" {
		return cq, true
	}
	company, err := uuid.Parse(asked)
	if err != nil {
		return cq, false
	}
	cq.company = company
	s.coReportPeriods(ctx, m, sp.today, asked, f, &cq)
	f.Picks = ui.CoReportPicks{Company: asked, Period: s.periodPicks(ctx, m, asked, f.Year, nil), Accounts: s.lookupOf(m, ui.LookupAccount),
		Customers: s.lookupOf(m, ui.LookupCustomer), ItemKeys: s.lookupOf(m, ui.LookupItemKey)}
	valid := s.coReportVersions(ctx, m, q, sp.versions, f, &cq)
	valid = s.coReportCenters(ctx, m, q, sp, f, &cq) && valid
	s.coReportTyped(ctx, m, sp, f, &cq)
	if sp.itemKeys && f.ItemKey != "" {
		cq.itemKey = gen.NewOptString(f.ItemKey)
	}
	f.Keep = url.Values{ui.FieldCompany: {asked}, ui.FieldYear: {f.Year}, ui.FieldPeriodFrom: {f.From}, ui.FieldPeriodTo: {f.To},
		ui.FieldPlanVersion: {coReportIDText(cq.version)}, ui.FieldCoReportCompare: {coReportIDText(cq.compare)}}
	return cq, valid
}

// coReportIDText is an id as the address names it, "" for none.
func coReportIDText(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

// coReportPeriods reads the fiscal year (the default year until chosen)
// and the periods, each a whole number in its range, the last not before
// the first.
func (s *Server) coReportPeriods(ctx context.Context, m me, today bool, company string, f *ui.CoReportFilters, cq *coQuery) {
	if f.Year == "" {
		f.Year = strconv.Itoa(s.now().Year())
		if today {
			f.Year = s.year(ctx, m, company)
		}
	}
	cq.year, f.YearError = numberIn(f.Year, 1900, 2999, i18n.CoReportYearInvalid)
	from, fromError := numberIn(f.From, 1, 16, i18n.CoReportPeriodInvalid)
	to, toError := numberIn(f.To, 1, 16, i18n.CoReportPeriodInvalid)
	f.FromError, f.ToError = fromError, toError
	if from > 0 {
		cq.from = gen.NewOptInt32(from)
	}
	if to > 0 {
		cq.to = gen.NewOptInt32(to)
		if to < from {
			f.ToError = i18n.CoReportPeriodOrder
		}
	}
}

// coReportVersions offers the plan versions (the tenant's plan categories,
// by code) and reads the version chosen, the first until chosen, and with
// two the one compared with it, the next other until chosen. Without a
// version to show the query's version is uuid.Nil; false when the address
// names one that is no id.
func (s *Server) coReportVersions(ctx context.Context, m me, q url.Values, n int, f *ui.CoReportFilters, cq *coQuery) bool {
	if n == 0 {
		return true
	}
	items := s.costPlanVersions(ctx, m)
	first := q.Get(ui.FieldPlanVersion)
	if first == "" && len(items) > 0 {
		first = items[0].ID.String()
	}
	f.Versions = coReportChosen(costPlanOptions(items, "", ""), first)
	valid := coReportID(first, &cq.version)
	if n < 2 {
		return valid
	}
	second := q.Get(ui.FieldCoReportCompare)
	for _, c := range items {
		if second == "" && c.ID.String() != first {
			second = c.ID.String()
		}
	}
	f.Compares = coReportChosen(costPlanOptions(items, "", ""), second)
	return coReportID(second, &cq.compare) && valid
}

// coReportChosen marks the choice chosen among the options, and adds it by
// its id when none is (a link's, or one the list did not hold).
func coReportChosen(opts []ui.Option, chosen string) []ui.Option {
	if chosen == "" {
		return opts
	}
	for i := range opts {
		if opts[i].Value == chosen {
			opts[i].Selected = true
			return opts
		}
	}
	return append(opts, ui.Option{Value: chosen, Text: chosen, Selected: true})
}

// coReportID reads an id the address names into dst; "" leaves it, false
// when it is no id.
func coReportID(v string, dst *uuid.UUID) bool {
	if v == "" {
		return true
	}
	id, err := uuid.Parse(v)
	*dst = id
	return err == nil
}

// coReportCenters offers the company's centers of the page's kind and
// the hierarchies' top nodes, and reads the ones
// chosen; false when the address names one that is no id.
func (s *Server) coReportCenters(ctx context.Context, m me, q url.Values, sp coSpec, f *ui.CoReportFilters, cq *coQuery) bool {
	if sp.kind != ui.CoReportCost && sp.kind != ui.CoReportProfit {
		return true
	}
	field := ui.FieldCostCenter
	if sp.kind == ui.CoReportProfit {
		field = ui.FieldProfitCenter
	}
	chosen := q.Get(field)
	var valid, nodeValid bool
	cq.center, valid = idParam(chosen)
	f.Centers = coReportChosen(s.coReportCenterOptions(ctx, m, sp.kind, cq.company), chosen)
	f.Node = q.Get(ui.FieldHierarchyNode)
	cq.node, nodeValid = idParam(f.Node)
	f.Nodes = s.coReportNodeOptions(ctx, m, sp.kind, f.Node)
	f.OtherNode = cq.node.Set && ui.ChosenText(f.Nodes) == ""
	if f.OtherNode && f.Nodes == nil {
		f.Nodes = []ui.Option{}
	}
	return valid && nodeValid
}

// coReportCenterOptions are the company's cost or profit centers as a
// filter's choices by code and name, nil when they could not be read.
func (s *Server) coReportCenterOptions(ctx context.Context, m me, kind string, company uuid.UUID) []ui.Option {
	size := gen.NewOptInt32(coReportLookupSize)
	if kind == ui.CoReportProfit {
		page, ok := listed[*gen.ProfitCenterPage](ctx, s, m, permReadCenters, "listProfitCenters", func() (any, error) {
			return s.API.ListProfitCenters(ctx, gen.ListProfitCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: size})
		})
		if !ok {
			return nil
		}
		out := make([]ui.Option, 0, len(page.Items))
		for _, c := range page.Items {
			out = append(out, ui.Option{Value: c.ID.String(), Text: c.Code + " " + c.Name})
		}
		return out
	}
	page, ok := listed[*gen.CostCenterPage](ctx, s, m, permReadCenters, "listCostCenters", func() (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: size})
	})
	if !ok {
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, ui.Option{Value: c.ID.String(), Text: c.Code + " " + c.Name})
	}
	return out
}

// coReportNodeOptions are the hierarchies of the kind's centers, each
// offered by its top node (the whole hierarchy; a node further down is
// one a link names), nil when they could not be read.
func (s *Server) coReportNodeOptions(ctx context.Context, m me, kind, chosen string) []ui.Option {
	of := "cost_center"
	if kind == ui.CoReportProfit {
		of = "profit_center"
	}
	page, ok := listed[*gen.HierarchyPage](ctx, s, m, permReadCenters, "listHierarchies", func() (any, error) {
		return s.API.ListHierarchies(ctx, gen.ListHierarchiesParams{Kind: gen.NewOptString(of), PageSize: gen.NewOptInt32(coReportLookupSize),
			OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, h := range page.Items {
		out = append(out, ui.Option{Value: h.RootNodeID.String(), Text: h.Code + " " + h.Name, Selected: h.RootNodeID.String() == chosen})
	}
	return out
}

// coReportTyped reads the company's chart where the page offers an
// account, and what the account's and the customer's filters name: for
// a person who reads the kind's pick list the entry of the company's
// list, one no longer chosen anew too (pickedBy, a filter's: what was
// posted may still name it), or the picker's sentence on the field; for
// anyone else the account by its number in the chart and the customer
// typed, an id as it is, else looked up by its number or name.
func (s *Server) coReportTyped(ctx context.Context, m me, sp coSpec, f *ui.CoReportFilters, cq *coQuery) {
	if sp.accounts {
		cq.chart = s.chartOf(ctx, m, cq.company)
		if f.Account != "" {
			cq.account, f.AccountError = s.coReportAccount(ctx, m, cq, f.Account)
		}
	}
	if sp.customers && f.Customer != "" {
		cq.customer, f.CustomerError = s.coReportCustomer(ctx, m, cq.company, f.Customer)
	}
}

// coReportPicked is the id of the entry a filter names in the company's
// list of the kind, or why there is none; picks is false for a person
// who may not read the list.
func (s *Server) coReportPicked(ctx context.Context, m me, kind string, company uuid.UUID, typed string) (id gen.OptUUID, why i18n.Key, picks bool) {
	find, picks := s.pickedBy(ctx, m, kind, company, true)
	if !picks {
		return gen.OptUUID{}, "", false
	}
	found, _, why := find(typed)
	if why != "" {
		return gen.OptUUID{}, why, true
	}
	return gen.NewOptUUID(found), "", true
}

// coReportAccount is the account the filter names.
func (s *Server) coReportAccount(ctx context.Context, m me, cq *coQuery, typed string) (gen.OptUUID, i18n.Key) {
	if id, why, picks := s.coReportPicked(ctx, m, ui.LookupAccount, cq.company, typed); picks {
		return id, why
	}
	id, known := cq.chart.byNumber[typed]
	switch {
	case known:
		return gen.NewOptUUID(id), ""
	case !m.may(permReadAccounts):
		return gen.OptUUID{}, i18n.EntryLookupRefused
	}
	return gen.OptUUID{}, i18n.CoReportAccountUnknown
}

// coReportCustomer is the customer the filter names.
func (s *Server) coReportCustomer(ctx context.Context, m me, company uuid.UUID, typed string) (gen.OptUUID, i18n.Key) {
	if id, why, picks := s.coReportPicked(ctx, m, ui.LookupCustomer, company, typed); picks {
		return id, why
	}
	id, err := uuid.Parse(typed)
	switch {
	case err == nil:
		return gen.NewOptUUID(id), ""
	case m.may(permReadSuppliers):
		id, why := s.typedCustomer(ctx, typed)
		return gen.NewOptUUID(id), why
	}
	// A number typed by a person who may not look customers up: said,
	// rather than looked up with a permission they lack.
	return gen.OptUUID{}, i18n.EntryLookupRefused
}

// coReportReady is whether the report is asked for, and else the page's
// status and why not: an id in the address that is none, no company, no
// version or no second one, or a filter's own error.
func coReportReady(valid bool, cq coQuery, sp coSpec, f ui.CoReportFilters, st *ui.CoReportState) (int, bool) {
	switch {
	case !valid:
		st.Invalid = true
		return http.StatusBadRequest, false
	case cq.company == uuid.Nil:
		st.NoCompany = true
		return http.StatusOK, false
	case sp.versions > 0 && cq.version == uuid.Nil:
		st.NoVersion = true
		return http.StatusOK, false
	case sp.versions > 1 && cq.compare == uuid.Nil:
		st.NoCompare = true
		return http.StatusOK, false
	case ui.CoReportFieldError(f):
		return http.StatusUnprocessableEntity, false
	}
	return http.StatusOK, true
}

// coRun is one report's page: what it offers, its operation, the title of
// its refusal and its read of a page.
type coRun struct {
	spec    coSpec
	op      string
	refused i18n.Key
	read    func(ctx context.Context, cq coQuery, token gen.OptString) (any, error)
}

// coReportRun is what every report's page does: it reads the person and
// the query into the filters, asks for the report when it may, and puts
// the answer into the page (into, false when the answer is none) with its
// next page's address in more, or the API's refusal into the state. It
// returns the person and the page's status; ok is false when the answer
// was written instead.
func (s *Server) coReportRun(w http.ResponseWriter, r *http.Request, p *person, run coRun, f *ui.CoReportFilters, st *ui.CoReportState, more *string,
	into func(res any, m me, cq coQuery) (gen.OptString, bool)) (me, int, bool) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return m, 0, false
	}
	ctx, q := r.Context(), r.URL.Query()
	cq, valid := s.coReportQuery(ctx, m, q, recentCompany(r), run.spec, f)
	status, ask := coReportReady(valid, cq, run.spec, *f, st)
	if !ask {
		return m, status, true
	}
	res, err := run.read(ctx, cq, coReportPage(q))
	next, read := into(res, m, cq)
	if !read && !s.coReportRefused(w, r, p, m, run.op, run.refused, res, err, st, &status) {
		return m, 0, false
	}
	*more = coReportNext(run.spec.path, coReportKept(q, f.Keep), next)
	return m, status, true
}

// coReportKept is the query with the filters the page chose itself (the
// company, the year, the versions) where the address left them out, so
// the next page is of the same report.
func coReportKept(q, keep url.Values) url.Values {
	out := maps.Clone(q)
	for k, v := range keep {
		if out.Get(k) == "" {
			out[k] = v
		}
	}
	return out
}

// coReportRefused is the API's refusal of a report as the page says it, in
// the lane's words where it has its own, with its status; false when the
// answer was written instead (refusal).
func (s *Server) coReportRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, title i18n.Key, res any, err error,
	st *ui.CoReportState, status *int) bool {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return false
	}
	st.Refusal, *status = explainIn(i18n.CoReportProblems, title, prob, m), int(prob.Status)
	return true
}

// coReportNext is a report's next page's address, "" on the last.
func coReportNext(path string, q url.Values, token gen.OptString) string {
	return nextList(func(v url.Values) string { return ui.CoReportFor(path, v) }, q, token)
}

// coReportPage is a page's token as the API takes it, unset for the first.
func coReportPage(q url.Values) gen.OptString {
	if t := q.Get(ui.FieldPage); t != "" {
		return gen.NewOptString(t)
	}
	return gen.OptString{}
}

// coCenterPath is a center's page by its id when the person may open it,
// "" otherwise.
func coCenterPath(may bool, path func(string) string, id uuid.UUID) string {
	if !may {
		return ""
	}
	return path(id.String())
}
