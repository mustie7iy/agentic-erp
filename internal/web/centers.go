package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Cost centers: the list, a cost center's page with its hierarchy paths and
// pending changes, and its requests (new, texts, validity, lock, move), each
// but the texts a center change that waits in Approvals (batch 121, lane
// centers; ADR-0050, ADR-0085). This file is the lane's: its routes, its
// inventory and the list; a cost center's page is in centers_page.go, the
// form of a new one in centers_form.go, its texts' and requests' forms in
// centers_request.go. routes.go and operations.go already call both and
// need no further change.
//
// A cost center (SAP CSKS) is ledger master data of one company, with
// effective-dated periods: what a posting dated in each reads (its
// category, its profit center, its locks). A new one, a new validity, its
// locks and another profit center or category are requests a controller
// approves (ADR-0050 §11): the pages say so and link the change, and never
// show a request as done. Its texts are changed at once.

// centerPageSize is how many cost centers a page of the list shows.
const centerPageSize = 25

// The lane's reads, each hidden by its operation's x-permission, and its
// writes by verb (lockCostCenter is a person's decision alone).
var (
	opCenter        = Operation{ID: "getCostCenter", HiddenBy: permReadCenters}
	opCenterProfits = Operation{ID: "listProfitCenters", HiddenBy: permReadCenters}
	opCenterPage    = []Operation{opMe, opCenter, {ID: "listCostCenterPaths", HiddenBy: permReadCenters},
		{ID: "listCenterChanges", HiddenBy: permReadCenters}, opCompanies, opCenterProfits}
	opCenterForm = []Operation{opMe, opCompanies, opToday, {ID: "listHierarchies", HiddenBy: permReadCenters},
		{ID: "getHierarchy", HiddenBy: permReadCenters}, opCenterProfits, opPickList}
	opCenterVerbs = map[string]Operation{
		ui.CenterEdit:   {ID: "updateCostCenter", HiddenBy: permChangeCenters},
		ui.CenterRedate: {ID: "redateCostCenter", HiddenBy: permChangeCenters},
		ui.CenterLock:   {ID: "lockCostCenter", HiddenBy: permChangeCenters, HumanOnly: true},
		ui.CenterMove:   {ID: "moveCostCenter", HiddenBy: permChangeCenters},
	}
	opCenterVerbReads = map[string][]Operation{
		ui.CenterEdit:   {opMe, opCenter},
		ui.CenterRedate: {opMe, opCenter},
		ui.CenterLock:   {opMe, opCenter, opToday},
		ui.CenterMove:   {opMe, opCenter, opToday, opCenterProfits, opPickList},
	}
)

// centerRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// The new center's literal segment wins over a center's id.
func (s *Server) centerRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CostCentersPath, s.signedIn(s.centerList))
	route("GET "+ui.NewCostCenterPath, s.signedIn(s.centerNew))
	route("POST "+ui.NewCostCenterPath, s.signedIn(s.csrf(s.centerCreate)))
	route("GET "+ui.CostCentersPath+"/{id}", s.signedIn(s.centerDocument))
	for verb := range opCenterVerbs {
		route("GET "+ui.CostCentersPath+"/{id}/"+verb, s.signedIn(s.centerVerbForm(verb)))
		route("POST "+ui.CostCentersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.centerVerbSend(verb))))
	}
}

// centerScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var centerScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /cost-centers":      {opMe, {ID: "listCostCenters", HiddenBy: permReadCenters}, opCompanies},
		"GET /cost-centers/new":  opCenterForm,
		"POST /cost-centers/new": slices.Concat([]Operation{{ID: "createCostCenter", HiddenBy: permChangeCenters}}, opCenterForm),
		"GET /cost-centers/{id}": opCenterPage,
	}
	for verb, op := range opCenterVerbs {
		screens["GET /cost-centers/{id}/"+verb] = opCenterVerbReads[verb]
		screens["POST /cost-centers/{id}/"+verb] = slices.Concat([]Operation{op}, opCenterVerbReads[verb])
	}
	return screens
}()

// The words for a cost center's and a change's status and a change's
// kind, and the list's tabs: the active cost centers first, then the
// pending, the rejected and all.
var (
	centerStatuses = map[string]i18n.Key{"active": i18n.CenterStatusActive, "pending": i18n.CenterStatusPending,
		"rejected": i18n.CenterStatusRejected, "applied": i18n.CenterStatusApplied, "cancelled": i18n.CenterStatusCancelled}
	centerKinds = map[string]i18n.Key{"create": i18n.CenterKindCreate, "redate": i18n.CenterKindRedate, "lock": i18n.CenterKindLock,
		"move": i18n.CenterKindMove, "place": i18n.CenterKindPlace}
	centerTabs = []struct {
		status string
		label  i18n.Key
	}{{"", i18n.CenterStatusActive}, {"pending", i18n.CenterStatusPending}, {"rejected", i18n.CenterStatusRejected},
		{ui.CenterStatusAll, i18n.CenterStatusAll}}
)

// The shapes of a cost center's code and of its category, as the
// contract has them.
var (
	centerCodeForm     = regexp.MustCompile(`^[0-9A-Z_-]{1,10}$`)
	centerCategoryForm = regexp.MustCompile(`^[0-9A-Z_]{1,10}$`)
)

// centerPath is a cost center's page.
func centerPath(id uuid.UUID) string { return ui.CostCenterPath(id.String()) }

// centerLink is a cost center's page for a person who may read cost
// centers, "" otherwise (its code is shown without a link): the other
// lanes' pages link the centers they name by it.
func centerLink(m me, id uuid.UUID) string {
	if !m.may(permReadCenters) {
		return ""
	}
	return centerPath(id)
}

// centerList is the cost centers' list (listCostCenters), by code: a
// company's or every one the person may read, of a status (the active
// ones unless another is asked for), or the one with a code.
func (s *Server) centerList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.CenterList{Tabs: centerStatusTabs(q), Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Status: q.Get(ui.FieldStatus),
		Code: strings.TrimSpace(q.Get(ui.FieldCenterCode))}
	if m.may(permChangeCenters) {
		l.New = ui.NewCostCenterFor(q.Get(ui.FieldCompany))
	}
	status := http.StatusOK
	if params, valid := centerParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCostCenters(ctx, params)
		page, ok := res.(*gen.CostCenterPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listCostCenters", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CenterProblems, i18n.CenterRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = centerRows(page.Items, companies), nextList(ui.CostCentersFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.CostCenters(s.page(i18n.CenterTitle, ui.CostCentersPath, p, m), l))
}

// centerStatusTabs are the list's statuses, each keeping the other
// filters.
func centerStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(centerTabs))
	for _, t := range centerTabs {
		tabs = append(tabs, ui.StatusTab{Label: t.label, Path: ui.CostCentersFor(with(q, ui.FieldStatus, t.status)), Current: q.Get(ui.FieldStatus) == t.status})
	}
	return tabs
}

// centerParams are the API's filters the query asks for, by code, and
// whether each is of the form the contract takes: a company's id, a code
// in capitals, a status (none: the active ones; all: any).
func centerParams(q url.Values) (gen.ListCostCentersParams, bool) {
	params := gen.ListCostCentersParams{PageSize: gen.NewOptInt32(centerPageSize), OrderBy: gen.NewOptString("code")}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	code := strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldCenterCode)))
	setString(&params.Code, code)
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("active")
	case ui.CenterStatusAll:
	default:
		params.Status, valid = gen.NewOptString(st), valid && len(st) <= 20
	}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, valid && (code == "" || centerCodeForm.MatchString(code))
}

// centerRows are a page of cost centers as the list shows them, each
// with its company by name.
func centerRows(items []gen.CostCenter, companies map[uuid.UUID]string) []ui.CenterRow {
	out := make([]ui.CenterRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.CenterRow{Path: centerPath(c.ID), Code: c.Code, Name: c.Name, Company: companies[c.LegalEntityID], Responsible: c.Responsible,
			Status: labelOf(centerStatuses, c.Status), State: c.Status, From: c.ValidFrom.Or(time.Time{}), To: c.ValidTo.Or(time.Time{}),
			Pending: c.PendingChangeID.Set})
	}
	return out
}

// centerProfits are the company's profit centers by code (all of them, or
// those of the status), up to the API's largest page; nil when they could
// not be read (logged): a page or a form is not refused for them.
func (s *Server) centerProfits(ctx context.Context, company uuid.UUID, status string) []gen.ProfitCenter {
	params := gen.ListProfitCentersParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxCenters), OrderBy: gen.NewOptString("code")}
	setString(&params.Status, status)
	res, err := s.API.ListProfitCenters(ctx, params)
	page, ok := res.(*gen.ProfitCenterPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the profit centers could not be read", unanswered("listProfitCenters", res, err)...)
		return nil
	}
	return page.Items
}

// centerProfitOptions are the company's active profit centers to choose
// from, by code and name, the chosen one (by its id) selected; nil when
// they could not be read.
func (s *Server) centerProfitOptions(ctx context.Context, company uuid.UUID, chosen string) []ui.Option {
	profits := s.centerProfits(ctx, company, "active")
	if profits == nil {
		return nil
	}
	out := make([]ui.Option, 0, len(profits))
	for _, pc := range profits {
		out = append(out, ui.Option{Value: pc.ID.String(), Text: codeName(pc.Code, pc.Name), Selected: pc.ID.String() == chosen})
	}
	return out
}
