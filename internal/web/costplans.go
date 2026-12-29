package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Plan versions (plan categories: new, lock, unlock, copy) and plan lines (by
// batch or upload) (batch 121, lane costplans; ADR-0050, ADR-0064, ADR-0085).
// Plan amounts are amounts, not postings. This file is the lane's: its
// routes, its inventory and what its pages share; the versions' list, page,
// form and lock are in costplans_versions.go, the copy in
// costplans_copy.go, the lines' list in costplans_lines.go, the batch form
// in costplans_batch.go and the file's in costplans_upload.go. routes.go
// and operations.go already call both and need no further change.
//
// A plan version is the API's plan category (ADR-0050 §8, SAP's version
// and plan category): open, or locked so its plan does not move. Its
// plan is lines of a company's fiscal year, each an amount in the
// company's currency on a cost center, a profit center or neither, an
// account and a period; a batch replaces the plan of the centers it
// names. Every write is a person's alone (x-agent: false). Every amount
// is the API's decimal string, shown as it wrote it: the workspace adds,
// rounds and compares none.

// The permissions the lane's screens hide by, each the x-permission of
// the operation it stands for; the plans' read is permReadPlans.
const (
	permCostPlanWrite = "controlling.plan.write"
	permCostPlanLock  = "controlling.plan.lock"
)

// costPlanPageSize is how many versions or lines a page shows;
// costPlanMaxVersions how many versions a choice offers, the API's
// largest page.
const (
	costPlanPageSize    = 25
	costPlanMaxVersions = 500
)

// The lane's operations: the versions' reads, the version's two actions
// by verb (both people's alone), and the reads of each page.
var (
	opCostPlanVersions = Operation{ID: "listPlanCategories", HiddenBy: permReadPlans}
	opCostPlanVersion  = Operation{ID: "getPlanCategory", HiddenBy: permReadPlans}
	opCostPlanLines    = Operation{ID: "listPlanLines", HiddenBy: permReadPlans}
	opCostPlanActions  = map[string]Operation{
		ui.CostPlanLock:   {ID: "lockPlanCategory", HiddenBy: permCostPlanLock, HumanOnly: true},
		ui.CostPlanUnlock: {ID: "unlockPlanCategory", HiddenBy: permCostPlanLock, HumanOnly: true},
	}
	opCostPlanDocument  = []Operation{opMe, opCostPlanVersion, opCompanies, opToday, opCostPlanLines, opPickList}
	opCostPlanCopyForm  = []Operation{opMe, opCostPlanVersion, opCostPlanVersions, opCompanies, opToday, opPickList}
	opCostPlanBatchForm = []Operation{opMe, opCompanies, opToday, opCostPlanVersions, opAccounts,
		{ID: "listCostCenters", HiddenBy: permReadCenters}, opPickList}
	opCostPlanUploadForm = []Operation{opMe, opCompanies, opToday, opCostPlanVersions, opPickList}
	// opCostPlanLookups turn the codes a filter or a line names into their
	// ids: accounts by number, cost and profit centers by code.
	opCostPlanLookups = []Operation{{ID: "listAccounts", Lookup: true}, {ID: "listCostCenters", Lookup: true},
		{ID: "listProfitCenters", Lookup: true}}
)

// costPlanRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) costPlanRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.PlanCategoriesPath, s.signedIn(s.costPlanList))
	route("GET "+ui.NewPlanCategoryPath, s.signedIn(s.costPlanNew))
	route("POST "+ui.NewPlanCategoryPath, s.signedIn(s.csrf(s.costPlanCreate)))
	route("GET "+ui.PlanCategoriesPath+"/{id}", s.signedIn(s.costPlanDocument))
	for verb := range opCostPlanActions {
		route("POST "+ui.PlanCategoriesPath+"/{id}/"+verb, s.signedIn(s.csrf(s.costPlanAct(verb))))
	}
	route("GET "+ui.PlanCategoriesPath+"/{id}/"+ui.CostPlanCopy, s.signedIn(s.costPlanCopyForm))
	route("POST "+ui.PlanCategoriesPath+"/{id}/"+ui.CostPlanCopy, s.signedIn(s.csrf(s.costPlanCopy)))
	route("GET "+ui.PlanLinesPath, s.signedIn(s.costPlanLineList))
	route("GET "+ui.NewPlanLinesPath, s.signedIn(s.costPlanBatchNew))
	route("POST "+ui.NewPlanLinesPath, s.signedIn(s.csrf(s.costPlanBatchSend)))
	route("GET "+ui.UploadPlanLinesPath, s.signedIn(s.costPlanUploadNew))
	route("POST "+ui.UploadPlanLinesPath, s.signedIn(s.csrfUpload(s.costPlanUploadSend)))
}

// costPlanScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var costPlanScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /plan-categories":           {opMe, opCostPlanVersions},
		"GET /plan-categories/new":       {opMe},
		"POST /plan-categories/new":      {{ID: "createPlanCategory", HiddenBy: permCostPlanWrite, HumanOnly: true}, opMe},
		"GET /plan-categories/{id}":      opCostPlanDocument,
		"GET /plan-categories/{id}/copy": opCostPlanCopyForm,
		"POST /plan-categories/{id}/copy": slices.Concat([]Operation{{ID: "copyPlanCategory", HiddenBy: permCostPlanWrite, HumanOnly: true}},
			opCostPlanCopyForm),
		"GET /plan-lines":     slices.Concat([]Operation{opMe, opCompanies, opToday, opCostPlanVersions, opCostPlanLines, opPickList}, opCostPlanLookups),
		"GET /plan-lines/new": opCostPlanBatchForm,
		"POST /plan-lines/new": slices.Concat([]Operation{{ID: "applyPlanBatch", HiddenBy: permCostPlanWrite, HumanOnly: true}}, opCostPlanBatchForm,
			opCostPlanLookups),
		"GET /plan-lines/upload": opCostPlanUploadForm,
		"POST /plan-lines/upload": slices.Concat([]Operation{{ID: "uploadPlanLines", HiddenBy: permCostPlanWrite, HumanOnly: true}},
			opCostPlanUploadForm),
	}
	for verb, op := range opCostPlanActions {
		screens["POST /plan-categories/{id}/"+verb] = slices.Concat([]Operation{op}, opCostPlanDocument)
	}
	return screens
}()

// The notices of what was just done, on a version's page and on the
// lines' list.
var costPlanDone = map[string]i18n.Key{"created": i18n.CostPlanDoneCreated, ui.CostPlanLock: i18n.CostPlanDoneLocked,
	ui.CostPlanUnlock: i18n.CostPlanDoneUnlocked, "applied": i18n.CostPlanDoneApplied, "replayed": i18n.CostPlanDoneReplayed,
	"uploaded": i18n.CostPlanDoneUploaded, "copied": i18n.CostPlanDoneCopied}

// costPlanVersions are the tenant's plan versions by code, a page of the
// API's largest; nil when they could not be read (logged): a choice of
// them is no reason to refuse a page.
func (s *Server) costPlanVersions(ctx context.Context, m me) []gen.PlanCategory {
	page, ok := listed[*gen.PlanCategoryPage](ctx, s, m, permReadPlans, "listPlanCategories", func() (any, error) {
		return s.API.ListPlanCategories(ctx, gen.ListPlanCategoriesParams{PageSize: gen.NewOptInt32(costPlanMaxVersions), OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return nil
	}
	return page.Items
}

// costPlanOptions are the versions as a choice, the chosen one marked and
// the one left out ("" none) not offered; nil when none could be read.
func costPlanOptions(versions []gen.PlanCategory, chosen, without string) []ui.Option {
	if versions == nil {
		return nil
	}
	out := []ui.Option{}
	for _, v := range versions {
		if id := v.ID.String(); id != without {
			out = append(out, ui.Option{Value: id, Text: codeName(v.Code, v.Name), Selected: id == chosen})
		}
	}
	return out
}

// costPlanCodes are the versions' codes by id.
func costPlanCodes(versions []gen.PlanCategory) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(versions))
	for _, v := range versions {
		out[v.ID] = v.Code
	}
	return out
}

// costPlanLineRows are a page of plan lines as a table shows them: each
// center and account by its code (or number) and name, the version by
// its code.
func costPlanLineRows(items []gen.PlanLine, versions map[uuid.UUID]string) []ui.CostPlanLineRow {
	out := make([]ui.CostPlanLineRow, 0, len(items))
	for _, l := range items {
		row := ui.CostPlanLineRow{Period: l.FiscalPeriod, Version: versions[l.PlanCategoryID], Account: codeName(l.AccountNumber, l.AccountName),
			Amount: moneyOf(l.Amount)}
		if c, ok := l.CostCenterCode.Get(); ok {
			row.CostCenter = codeName(c, l.CostCenterName.Or(""))
		}
		if c, ok := l.ProfitCenterCode.Get(); ok {
			row.ProfitCenter = codeName(c, l.ProfitCenterName.Or(""))
		}
		if q, ok := l.Quantity.Get(); ok {
			row.Quantity, row.Unit = q.Value, q.Unit
		}
		out = append(out, row)
	}
	return out
}

// costPlanScope is the company and year a page plans or lists in: the
// company the address names, else the default (defaultCompany), and the
// year typed, else the company's year today. company is "" when there
// is none to choose, id the company's id once it is one; the filters
// say what is wrong with either.
type costPlanScope struct {
	filters ui.CostPlanFilters
	company string
	id      uuid.UUID
	year    int32
}

func (s *Server) costPlanScope(ctx context.Context, m me, q url.Values, recent string) costPlanScope {
	f := ui.CostPlanFilters{Errors: map[string]i18n.Key{}, Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	sc := costPlanScope{company: defaultCompanyIn(q, recent, f.Companies)}
	f.Year = strings.TrimSpace(q.Get(ui.FieldYear))
	if f.Year == "" && sc.company != "" {
		f.Year = s.year(ctx, m, sc.company)
	}
	var err error
	if sc.id, err = uuid.Parse(sc.company); err != nil && sc.company != "" {
		f.Errors[ui.FieldCompany] = i18n.CostPlanCompanyInvalid
	}
	var why i18n.Key
	if sc.year, why = fiscalYear(f.Year); why != "" {
		f.Errors[ui.FieldYear] = why
	}
	f.Picks = s.costPlanPicks(ctx, m, sc.company, false)
	sc.filters = f
	return sc
}

// costPlanLinks are the query a version's or the lines' page passes on to
// the ways of planning lines: the version and the company.
func costPlanLinks(version, company string) url.Values {
	return url.Values{ui.FieldPlanVersion: {version}, ui.FieldCompany: {company}}
}
