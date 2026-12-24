package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Sales orders: the list, an order with its changes, deliveries, credit
// exposure and billing documents, its confirmation, cancellation and delivery,
// the release and rejection of its credit block, and the credit block worklist
// (batch 119, lane salesorders; ADR-0052 §2, ADR-0085). This file is the
// lane's: its routes, its inventory and the orders' list; an order's pages
// are in salesorders_order.go, the actions on it in salesorders_actions.go
// and the worklist in salesorders_blocks.go. Every figure is the API's
// (ADR-0067): the workspace adds, nets and rounds nothing, and who may
// confirm, cancel, release, reject or deliver is the API's to decide; the
// pages only hide what the person's permissions do not hold (advisory,
// ADR-0052 §7).

// The permissions the lane's screens hide by: each the x-permission of
// the operation it stands for. The orders' read and write are
// declared here for every Sales screen; billing documents' are
// billing.go's, the credit limit's customers.go's.
const (
	permReadSalesOrders    = "sales.order.read"
	permWriteSalesOrders   = "sales.order.write"
	permConfirmSalesOrders = "sales.order.confirm"
	permReleaseSalesCredit = "sales.order.credit_release"
	permConfirmDeliveries  = "sales.delivery.confirm"
	salesOrderPageSize     = 25
	// salesOrderChangesSize is a page of changes: each is a card with its
	// items, so fewer than a list's rows.
	salesOrderChangesSize = 10
	// salesOrderCardSize is a page of an order's deliveries or billing
	// documents, as of a quotation's revisions and orders: an order's
	// page with its 25 items and 25 of each weighed 93 KB, over the
	// screens' 80 KB (TestSalesPagesWeigh).
	salesOrderCardSize = 10
)

// The values of the lane's open enumerations the catalog names, and the
// list's tabs (every status first).
var (
	salesOrderStatuses = map[string]i18n.Key{"draft": i18n.SalesOrderStatusDraft, "confirmed": i18n.SalesOrderStatusConfirmed,
		"cancelled": i18n.SalesOrderStatusCancelled}
	salesOrderTabs    = []string{"", "draft", "confirmed", "cancelled"}
	salesCreditBlocks = map[string]i18n.Key{"none": i18n.SalesOrderCreditNone, "blocked": i18n.SalesOrderCreditBlocked,
		"released": i18n.SalesOrderCreditReleased, "rejected": i18n.SalesOrderCreditRejected}
)

// salesOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) salesOrderRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SalesOrdersPath, s.signedIn(s.salesOrders))
	route("GET "+ui.SalesOrdersPath+"/{id}", s.signedIn(s.salesOrder))
	route("GET "+ui.SalesOrdersPath+"/{id}/"+ui.SalesOrderChanges, s.signedIn(s.salesOrderChanges))
	for verb := range salesOrderOps {
		route("POST "+ui.SalesOrdersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.salesOrderAct(verb))))
	}
	route("POST "+ui.SalesOrdersPath+"/{id}/"+ui.SalesOrderDeliver, s.signedIn(s.csrf(s.salesOrderDeliver)))
	route("GET "+ui.CreditBlocksPath, s.signedIn(s.creditBlocks))
}

// The reads of the lane's pages: the list's, an order's own page's (its
// deliveries, its billing documents and, while it is blocked, its
// customer's exposure), its changes' (with the names of who made them)
// and the worklist's. opSalesOrder and opSalesOrders are every Sales
// screen's read of one order and of a list of orders.
var (
	opSalesOrder     = Operation{ID: "getSalesOrder", HiddenBy: permReadSalesOrders}
	opSalesOrders    = Operation{ID: "listSalesOrders", HiddenBy: permReadSalesOrders}
	opSalesOrderList = []Operation{opMe, opCompanies, opSalesOrders}
	opSalesOrderPage = []Operation{opMe, opSalesOrder, {ID: "listSalesDeliveries", HiddenBy: permReadSalesOrders},
		opExposure, opBillingDocuments}
	opSalesOrderChanges = []Operation{opMe, opSalesOrder, {ID: "listSalesOrderChanges", HiddenBy: permReadSalesOrders}, opNames}
	opCreditBlocks      = []Operation{opMe, opCompanies, {ID: "getCreditBlockWorklist", HiddenBy: permReadSalesOrders}}
)

// salesOrderOps are the operations of the actions on an order that take
// its ETag, by verb, each hidden by its x-permission; all are people's
// alone.
var salesOrderOps = map[string]Operation{
	ui.SalesOrderConfirm:  {ID: "confirmSalesOrder", HiddenBy: permConfirmSalesOrders, HumanOnly: true},
	ui.SalesOrderCancel:   {ID: "cancelSalesOrder", HiddenBy: permWriteSalesOrders, HumanOnly: true},
	ui.SalesOrderRelease:  {ID: "releaseSalesOrderCreditBlock", HiddenBy: permReleaseSalesCredit, HumanOnly: true},
	ui.SalesOrderReject:   {ID: "rejectSalesOrderCreditBlock", HiddenBy: permReleaseSalesCredit, HumanOnly: true},
	ui.SalesOrderWithdraw: {ID: "withdrawSalesOrderItemRejection", HiddenBy: permWriteSalesOrders, HumanOnly: true},
}

// opSalesDelivery confirms a delivery on the order, a person's alone.
var opSalesDelivery = Operation{ID: "confirmSalesDelivery", HiddenBy: permConfirmDeliveries, HumanOnly: true}

// salesOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var salesOrderScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /sales-orders":                  opSalesOrderList,
		"GET /sales-orders/{id}":             opSalesOrderPage,
		"GET /sales-orders/{id}/changes":     opSalesOrderChanges,
		"POST /sales-orders/{id}/deliveries": append([]Operation{opSalesDelivery}, opSalesOrderPage...),
		"GET /credit-blocks":                 opCreditBlocks,
	}
	for verb, op := range salesOrderOps {
		screens["POST /sales-orders/{id}/"+verb] = append([]Operation{op}, opSalesOrderPage...)
	}
	return screens
}()

// salesOrderPath is an order's page.
func salesOrderPath(id uuid.UUID) string { return ui.SalesOrderPath(id.String()) }

// salesOrders is the sales orders' list (listSalesOrders), the latest
// first.
func (s *Server) salesOrders(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.SalesOrderList{Tabs: salesOrderStatusTabs(q), New: m.may(permWriteSalesOrders), Capture: m.may(permCaptureSalesOrders), Filters: ui.SalesOrderFilters{Status: q.Get(ui.FieldStatus),
		Number: q.Get(ui.FieldDocumentNumber), Customer: q.Get(ui.FieldSalesCustomer), Credit: choices(salesCreditBlocks, q.Get(ui.FieldCreditBlock)),
		Blocked:   choices(deliveryBlockedChoices, q.Get(ui.FieldDeliveryBlocked)),
		Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}}
	status := http.StatusOK
	if params, valid := salesOrderParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListSalesOrders(r.Context(), params)
		page, ok := res.(*gen.SalesOrderPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listSalesOrders", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.SalesOrderProblems, i18n.SalesOrderListRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = salesOrderRows(page.Items)
			l.More = nextList(ui.SalesOrdersFor, q, page.NextPageToken)
			if len(page.Items) > 0 && params.CustomerID.Set {
				l.Filters.CustomerName = page.Items[0].CustomerName
			}
		}
	}
	s.render(w, r, status, ui.SalesOrders(s.page(i18n.SalesOrderListTitle, ui.SalesOrdersPath, p, m), l))
}

// salesOrderStatusTabs are the order statuses, each keeping the other
// filters.
func salesOrderStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(salesOrderTabs))
	for _, st := range salesOrderTabs {
		k := salesOrderStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.SalesOrdersFor(with(without(q, ui.FieldPage), ui.FieldStatus, st)),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// deliveryBlockedChoices are the list's choices by delivery block (V259).
var deliveryBlockedChoices = map[string]i18n.Key{"true": i18n.SalesOrderBlockedFilter, "false": i18n.SalesOrderNotBlockedFilter}

// salesOrderParams are the API's filters the query asks for, the latest
// order first, and whether its company and customer are ids.
func salesOrderParams(q url.Values) (gen.ListSalesOrdersParams, bool) {
	params := gen.ListSalesOrdersParams{PageSize: gen.NewOptInt32(salesOrderPageSize), OrderBy: gen.NewOptString("order_date desc")}
	var companyOK, customerOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.CustomerID, customerOK = idParam(q.Get(ui.FieldSalesCustomer))
	setString(&params.Status, q.Get(ui.FieldStatus))
	setString(&params.CreditBlock, q.Get(ui.FieldCreditBlock))
	blockedOK := true
	switch q.Get(ui.FieldDeliveryBlocked) {
	case "":
	case "true", "false":
		params.DeliveryBlocked = gen.NewOptBool(q.Get(ui.FieldDeliveryBlocked) == "true")
	default:
		blockedOK = false
	}
	setString(&params.DocumentNumber, q.Get(ui.FieldDocumentNumber))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, companyOK && customerOK && blockedOK
}

// salesOrderRows are a page of orders as the list shows them.
func salesOrderRows(items []gen.SalesOrder) []ui.SalesOrderRow {
	out := make([]ui.SalesOrderRow, 0, len(items))
	for _, o := range items {
		row := ui.SalesOrderRow{Path: salesOrderPath(o.ID), Number: o.DocumentNumber, Date: o.OrderDate, Customer: ui.PartyName{Number: o.CustomerNumber, Name: o.CustomerName},
			Company: codeName(o.CompanyCode, o.CompanyName), Net: moneyOf(o.NetAmount), Status: labelOf(salesOrderStatuses, o.Status),
			Credit: labelOf(salesCreditBlocks, o.CreditBlock)}
		if d, ok := o.RequestedDeliveryDate.Get(); ok {
			row.Requested = &d
		}
		out = append(out, row)
	}
	return out
}
