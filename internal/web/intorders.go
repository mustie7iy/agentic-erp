package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Internal orders: the list, an order's page with its budget, settlement
// rule and actual costs, and its writes (new, release, close, budget,
// supplement or return, transfer, settlement rule) (batch 121, lane
// intorders; ADR-0064, ADR-0085; SAP KO01-KO03, KO22, KO24, KO26,
// KOB1-light). Its names begin with IntOrder: order… are Purchasing's and
// Sales'. This file is the lane's: its routes, its inventory and the
// orders' list. An order's page is in intorders_doc.go, its release and
// close in intorders_act.go, the new order's form in intorders_new.go and
// an order's forms in intorders_form.go. Settling an order and its
// settlements are the lane settlements' pages, which the order's page
// links to. routes.go and operations.go already call both and need no
// further change.

// intOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) intOrderRoutes(route func(string, http.HandlerFunc)) {
	order := ui.InternalOrdersPath + "/{id}"
	route("GET "+ui.InternalOrdersPath, s.signedIn(s.intOrderList))
	route("GET "+ui.NewInternalOrderPath, s.signedIn(s.intOrderNew))
	route("POST "+ui.NewInternalOrderPath, s.signedIn(s.csrf(s.intOrderCreate)))
	route("GET "+order, s.signedIn(s.intOrderDoc))
	route("POST "+order+"/"+ui.IntOrderRelease, s.signedIn(s.csrf(s.intOrderRelease)))
	route("POST "+order+"/"+ui.IntOrderClose, s.signedIn(s.csrf(s.intOrderClose)))
	for _, k := range intOrderForms {
		route("GET "+order+"/"+k.segment, s.signedIn(s.intOrderFormOf(k)))
		route("POST "+order+"/"+k.segment, s.signedIn(s.csrf(s.intOrderSendOf(k))))
	}
}

// The x-permissions of the internal orders' writes: creating an order and
// setting its settlement rule; releasing it; settling and closing it;
// setting, supplementing, returning and transferring its budget (closing
// needs controlling.order.settle, permSettlePost in settlements.go: one
// constant per permission). The forms are refused and the actions hidden
// without them (advisory, ADR-0052 §7; the API decides).
const (
	permIntOrderWrite   = "controlling.order.write"
	permIntOrderRelease = "controlling.order.release"
	permIntOrderBudget  = "controlling.order.budget"
)

// intOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. An order's
// page reads the order, its budget, its settlement rule, its actual costs
// in a fiscal year and its budget's changes; its release and close draw
// it again when refused. An order's forms read the budget (the rule's
// form the rule), and look up the order or the cost center typed by its
// code. Every write is a person's alone (x-agent: false).
var intOrderScreens = func() map[string][]Operation {
	write := func(id, perm string) Operation { return Operation{ID: id, HiddenBy: perm, HumanOnly: true} }
	budget := Operation{ID: "getInternalOrderBudget", HiddenBy: permReadIntOrders}
	rule := Operation{ID: "getInternalOrderSettlementRule", HiddenBy: permReadIntOrders}
	page := []Operation{opMe, {ID: "getInternalOrder", HiddenBy: permReadIntOrders}, budget, rule,
		{ID: "listInternalOrderBalances", HiddenBy: permReadIntOrders}, {ID: "listInternalOrderBudgetChanges", HiddenBy: permReadIntOrders}, opPickList}
	centers := Operation{ID: "listCostCenters", Lookup: true}
	order := ui.InternalOrdersPath + "/{id}/"
	return map[string][]Operation{
		"GET " + ui.InternalOrdersPath: {opMe, {ID: "listInternalOrders", HiddenBy: permReadIntOrders}, opCompanies,
			{ID: "listCostCenters", HiddenBy: permReadCenters}, opPickList},
		"GET " + ui.NewInternalOrderPath:          {opMe, opCompanies, opPickList},
		"POST " + ui.NewInternalOrderPath:         {write("createInternalOrder", permIntOrderWrite), opMe, opCompanies, centers, opPickList},
		"GET " + ui.InternalOrdersPath + "/{id}":  page,
		"POST " + order + ui.IntOrderRelease:      append([]Operation{write("releaseInternalOrder", permIntOrderRelease)}, page...),
		"POST " + order + ui.IntOrderClose:        append([]Operation{write("closeInternalOrder", permSettlePost)}, page...),
		"GET " + order + ui.IntOrderBudget:        {opMe, budget, opPickList},
		"POST " + order + ui.IntOrderBudget:       {write("updateInternalOrderBudget", permIntOrderBudget), opMe, budget, opPickList},
		"GET " + order + ui.IntOrderBudgetChange:  {opMe, budget, opPickList},
		"POST " + order + ui.IntOrderBudgetChange: {write("createInternalOrderBudgetChange", permIntOrderBudget), opMe, budget, opPickList},
		"GET " + order + ui.IntOrderTransfer:      {opMe, budget, opPickList},
		"POST " + order + ui.IntOrderTransfer: {write("createInternalOrderBudgetTransfer", permIntOrderBudget), opMe, budget,
			{ID: "listInternalOrders", Lookup: true}, opPickList},
		"GET " + order + ui.IntOrderRule:  {opMe, rule},
		"POST " + order + ui.IntOrderRule: {write("updateInternalOrderSettlementRule", permIntOrderWrite), opMe, rule, centers, opPickList},
	}
}()

// intOrderPageSize is how many orders a list page shows.
const intOrderPageSize = 25

// intOrderStatuses are an internal order's statuses the API names (an
// open enumeration), in the pages' words.
var intOrderStatuses = map[string]i18n.Key{"created": i18n.IntOrderStatusCreated, "released": i18n.IntOrderStatusReleased,
	"closed": i18n.IntOrderStatusClosed}

// intOrderTabs are the list's views, in order: the released orders (the
// list's own, without a status in the address), those created and not
// released yet, the closed ones, and every order.
var intOrderTabs = []struct {
	status string
	label  i18n.Key
}{{"", i18n.IntOrderStatusReleased}, {"created", i18n.IntOrderStatusCreated}, {"closed", i18n.IntOrderStatusClosed},
	{ui.IntOrderStatusAll, i18n.IntOrderTabAll}}

// intOrderPath is an internal order's page.
func intOrderPath(id uuid.UUID) string { return ui.InternalOrderPath(id.String()) }

// intOrderStatusParam is the status the API is asked for by the list's
// tab: released for the list's own, none for every order.
func intOrderStatusParam(tab string) gen.OptString {
	switch tab {
	case "":
		return gen.NewOptString("released")
	case ui.IntOrderStatusAll:
		return gen.OptString{}
	}
	return gen.NewOptString(tab)
}

// intOrderParams are the API's filters the address asks for; valid is
// false when the company or the cost center is no id.
func intOrderParams(q url.Values, f ui.IntOrderFilters) (params gen.ListInternalOrdersParams, valid bool) {
	params = gen.ListInternalOrdersParams{PageSize: gen.NewOptInt32(intOrderPageSize), Status: intOrderStatusParam(f.Status), Code: optional(f.Code),
		OrderType: optional(f.Type), PageToken: optional(q.Get(ui.FieldPage)), OrderBy: gen.NewOptString("code")}
	var company, center bool
	params.LegalEntityID, company = idParam(f.Company)
	params.ResponsibleCostCenterID, center = idParam(f.Center)
	return params, company && center
}

// intOrderList is the internal orders' list: those of a status, a
// company, a responsible cost center, a code or a type, the released
// ones when the address names no status, by code.
func (s *Server) intOrderList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.IntOrderFilters{Company: q.Get(ui.FieldCompany), Center: q.Get(ui.FieldCostCenter), Status: q.Get(ui.FieldStatus),
		Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldIntOrderCode))), Type: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldIntOrderType)))}
	companies := s.companies(ctx, m)
	l := ui.IntOrderList{Filters: f, Companies: companyOptions(companies, f.Company), Tabs: intOrderTabsOf(q, f.Status)}
	l.Types = s.listAmong(ctx, m, ui.LookupInternalOrderType, f.Company, l.Companies)
	if m.may(permIntOrderWrite) {
		l.New = ui.NewInternalOrderPath
	}
	params, valid := intOrderParams(q, f)
	status := http.StatusBadRequest
	if l.Invalid = !valid; valid {
		l.Centers = s.intOrderCenters(ctx, m, params.LegalEntityID, f.Center)
		status = s.intOrderRows(w, r, p, m, q, params, companies, &l)
	}
	if status != 0 {
		s.render(w, r, status, ui.IntOrders(s.page(i18n.IntOrderTitle, ui.InternalOrdersPath, p, m), l))
	}
}

// intOrderTabsOf are the list's status tabs, each keeping the other
// filters and leaving the page.
func intOrderTabsOf(q url.Values, current string) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(intOrderTabs))
	for _, t := range intOrderTabs {
		out = append(out, ui.StatusTab{Label: t.label, Path: ui.IntOrdersFor(with(with(q, ui.FieldPage, ""), ui.FieldStatus, t.status)),
			Current: t.status == current})
	}
	return out
}

// intOrderCenters are the chosen company's cost centers to filter by, by
// code (entry_lookup.go's first page of them); none before a company is
// chosen, for a person who may not read cost centers, or when they could
// not be read (logged).
func (s *Server) intOrderCenters(ctx context.Context, m me, company gen.OptUUID, chosen string) []ui.Option {
	if !company.Set || !m.may(permReadCenters) {
		return nil
	}
	known, _ := s.costCenters(ctx, company.Value)
	out := make([]ui.Option, 0, len(known.ids))
	for code, id := range known.ids {
		out = append(out, ui.Option{Value: id.String(), Text: code, Selected: id.String() == chosen})
	}
	sortOptions(out)
	return out
}

// intOrderRows reads a page of orders into the list, and is the page's
// status: 0 when the answer was written instead.
func (s *Server) intOrderRows(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, params gen.ListInternalOrdersParams,
	companies map[uuid.UUID]string, l *ui.IntOrderList) int {
	res, err := s.API.ListInternalOrders(r.Context(), params)
	page, ok := res.(*gen.InternalOrderPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listInternalOrders", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.IntOrderProblems, i18n.IntOrderRefused, prob, m)
		return int(prob.Status)
	}
	for _, o := range page.Items {
		l.Rows = append(l.Rows, ui.IntOrderRow{Path: intOrderPath(o.ID), Code: o.Code, Name: o.Name, Company: companies[o.LegalEntityID],
			Type: o.OrderType.Or(""), Center: o.ResponsibleCostCenterCode, Status: labelOf(intOrderStatuses, o.Status), State: o.Status})
	}
	l.More = nextList(ui.IntOrdersFor, q, page.NextPageToken)
	return http.StatusOK
}
