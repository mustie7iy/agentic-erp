package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Sales and operations planning: the plans, one with its lines, its form,
// fixing and submission for approval (batch 120, lane sop; ADR-0052 §2,
// ADR-0084, ADR-0085). This file is the lane's: its routes, its inventory
// and the list. A plan's page and its decisions are in sop_plan.go, the
// forms of a new review and of a draft's consensus in sop_form.go.
// routes.go and operations.go already call both and need no further
// change. Every figure is the API's (the forecast, the supply, the
// projected stock): the workspace adds, compares and converts no
// quantity.

// permWriteSop is the x-permission of every write on S&OP plans: starting
// a review, changing a draft's consensus, fixing and submitting it. The
// read is permReadSop (operations.go).
const permWriteSop = "mrp.sop.write"

// sopRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) sopRoutes(route func(string, http.HandlerFunc)) {
	plan := ui.SopPlansPath + "/{id}"
	for pattern, h := range map[string]http.HandlerFunc{
		"GET " + ui.SopPlansPath:            s.signedIn(s.sopPlanList),
		"GET " + ui.NewSopPlanPath:          s.signedIn(s.newSopPlan),
		"POST " + ui.NewSopPlanPath:         s.signedIn(s.csrf(s.createSopPlan)),
		"GET " + plan:                       s.signedIn(s.sopPlanDoc),
		"GET " + plan + "/" + ui.SopEdit:    s.signedIn(s.sopPlanEdit),
		"POST " + plan + "/" + ui.SopEdit:   s.signedIn(s.csrf(s.sopPlanUpdate)),
		"POST " + plan + "/" + ui.SopFix:    s.signedIn(s.csrf(s.sopPlanDecide(ui.SopFix))),
		"POST " + plan + "/" + ui.SopSubmit: s.signedIn(s.csrf(s.sopPlanDecide(ui.SopSubmit))),
	} {
		route(pattern, h)
	}
}

// The lane's reads, a page's at most six (ADR-0052 §10): the list names
// its companies; a plan's page names its company and who fixed it; the
// consensus form reads the plan alone; a new review's form offers the
// companies.
var (
	opGetSopPlan = Operation{ID: "getSopPlan", HiddenBy: permReadSop}
	opSopList    = []Operation{opMe, opCompanies, {ID: "listSopPlans", HiddenBy: permReadSop}}
	opSopPlan    = []Operation{opMe, opGetSopPlan, opCompanies, opNames}
	opSopEdit    = []Operation{opMe, opGetSopPlan}
	opSopForm    = []Operation{opMe, opCompanies}
)

// sopVerbs are a draft's decisions on its page, by their route's last
// segment: the operation each calls, both people's alone (x-agent: false).
var sopVerbs = map[string]Operation{
	ui.SopFix:    {ID: "fixSopPlan", HiddenBy: permWriteSop, HumanOnly: true},
	ui.SopSubmit: {ID: "submitSopPlan", HiddenBy: permWriteSop, HumanOnly: true},
}

// sopScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var sopScreens = func() map[string][]Operation {
	out := map[string][]Operation{
		"GET /planning/sop":            opSopList,
		"GET /planning/sop/new":        opSopForm,
		"POST /planning/sop/new":       append([]Operation{{ID: "createSopPlan", HiddenBy: permWriteSop, HumanOnly: true}}, opSopForm...),
		"GET /planning/sop/{id}":       opSopPlan,
		"GET /planning/sop/{id}/edit":  opSopEdit,
		"POST /planning/sop/{id}/edit": append([]Operation{{ID: "updateSopPlan", HiddenBy: permWriteSop, HumanOnly: true}}, opSopEdit...),
	}
	for verb, op := range sopVerbs {
		out["POST /planning/sop/{id}/"+verb] = append([]Operation{op}, opSopPlan...)
	}
	return out
}()

// sopPageSize is how many versions a list page shows.
const sopPageSize = 25

// The statuses the catalog names, the list's tabs (every status first)
// and where a version in each stands.
var (
	sopStatuses = map[string]i18n.Key{"draft": i18n.SopStatusDraft, "submitted": i18n.SopStatusSubmitted, "fixed": i18n.SopStatusFixed}
	sopTabs     = []string{"", "draft", "submitted", "fixed"}
	sopNext     = map[string]i18n.Key{"draft": i18n.SopNextDraft, "submitted": i18n.SopNextSubmitted, "fixed": i18n.SopNextFixed}
)

// sopPlanPath is a plan version's page.
func sopPlanPath(id uuid.UUID) string { return ui.SopPlanPath(id.String()) }

// sopPlanList is the versions' list: a company's or every company's, in a
// status or in every one, the latest started first.
func (s *Server) sopPlanList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.SopList{Status: q.Get(ui.FieldStatus), Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	for _, st := range sopTabs {
		k := sopStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.SopPlansFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	if m.may(permWriteSop) {
		l.New = ui.NewSopPlanPath
	}
	params := gen.ListSopPlansParams{PageSize: gen.NewOptInt32(sopPageSize), OrderBy: gen.NewOptString("created_at desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListSopPlans(ctx, params)
		page, ok := readList[gen.SopPlanPage](s, w, r, p, m, "listSopPlans", res, err, i18n.SopRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, v := range page.Items {
				l.Rows = append(l.Rows, ui.SopRow{Path: sopPlanPath(v.ID), Company: codeName(v.CompanyCode, companies[v.LegalEntityID]), Number: v.Number,
					AsOf: v.AsOf, First: v.FirstDay, Last: v.LastDay, Lines: len(v.Lines), Status: labelOf(sopStatuses, v.Status)})
			}
			l.More = nextList(ui.SopPlansFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.SopPlans(s.page(i18n.SopTitle, ui.SopPlansPath, p, m), l))
}
