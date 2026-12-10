package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Purchase orders: the list, an order with its receipts, down payment requests and changes, its release, closing and cancellation, its match of ordered, received and invoiced, and its document's download (batch 118, lane orders; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the list; an order's page and
// the decisions on it are in purchaseorders_document.go, its match and
// its document's download in purchaseorders_match.go. routes.go and
// operations.go already call both and need no further change.
//
// No page computes a quantity or an amount: each figure is one the API
// answers (ADR-0052 §7), and a page that has none shows the dash.

// The permissions the lane's screens hide by (advisory, ADR-0052 §7):
// each the x-permission of the operation it stands for. Every Purchasing
// screen that offers an order's write uses these: the order's form, its
// changes, a requisition's and an award's order, a contract's call-off.
const (
	permCreateOrders  = "procurement.order.create"
	permReleaseOrders = "procurement.order.release"
)

// opReadOrder is the read of one purchase order, which the order's own
// pages, its form, its changes and a goods receipt's form all make.
var opReadOrder = Operation{ID: "getPurchaseOrder", HiddenBy: permReadOrders}

// purchaseOrderOps are the operations of the decisions on an order, by
// verb, each hidden by its x-permission.
var purchaseOrderOps = map[string]Operation{
	ui.PORelease: {ID: "releasePurchaseOrder", HiddenBy: permReleaseOrders},
	ui.POClose:   {ID: "closePurchaseOrder", HiddenBy: permReleaseOrders},
	ui.POCancel:  {ID: "cancelPurchaseOrder", HiddenBy: permCreateOrders},
}

// purchaseOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) purchaseOrderRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.PurchaseOrdersPath, s.signedIn(s.purchaseOrders))
	route("GET "+ui.PurchaseOrdersPath+"/{id}", s.signedIn(s.purchaseOrder))
	route("GET "+ui.PurchaseOrdersPath+"/{id}/"+ui.PurchaseOrderMatch, s.signedIn(s.purchaseOrderMatch))
	route("GET "+ui.PurchaseOrdersPath+"/{id}/"+ui.PurchaseOrderDocument, s.signedIn(s.purchaseOrderDocument))
	for verb := range purchaseOrderOps {
		route("POST "+ui.PurchaseOrdersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decidePurchaseOrder(verb))))
	}
}

// purchaseOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. An order's
// page makes six calls (ADR-0052 §10): its supplier is named by the
// read's own expansion, and its company is not named, which would take a
// seventh; the match is a page of its own for the same reason.
var purchaseOrderScreens = func() map[string][]Operation {
	receipts := Operation{ID: "listGoodsReceipts", HiddenBy: permReadReceipts}
	page := []Operation{opMe, opReadOrder, receipts, {ID: "listDownPaymentRequests", HiddenBy: permReadInvoices},
		{ID: "listPurchaseOrderChanges", HiddenBy: permReadOrders}, opNames}
	screens := map[string][]Operation{
		"GET /purchasing/orders":               {opMe, {ID: "listPurchaseOrders", HiddenBy: permReadOrders}, opCompanies},
		"GET /purchasing/orders/{id}":          page,
		"GET /purchasing/orders/{id}/match":    {opMe, opReadOrder, receipts, {ID: "listSupplierInvoices", HiddenBy: permReadInvoices}, opListGRIR},
		"GET /purchasing/orders/{id}/document": {opMe, {ID: "getPurchaseOrderDocument", HiddenBy: permReadOrders}},
	}
	for verb, op := range purchaseOrderOps {
		screens["POST /purchasing/orders/{id}/"+verb] = append([]Operation{op}, page...)
	}
	return screens
}()

// A list page shows poPageSize orders; with getCurrentPrincipal and the
// companies it makes three calls.
const poPageSize = 25

// The values of the orders' open enumerations the catalog names, and the
// list's tabs (every status first).
var (
	poStatuses = map[string]i18n.Key{"draft": i18n.POStatusDraft, "pending_approval": i18n.POStatusPending, "released": i18n.POStatusReleased,
		"closed": i18n.POStatusClosed, "cancelled": i18n.POStatusCancelled}
	poTabs = []string{"", "draft", "pending_approval", "released", "closed", "cancelled"}
)

// purchaseOrderPath is a purchase order's page.
func purchaseOrderPath(id uuid.UUID) string { return ui.PurchaseOrderPath(id.String()) }

// purchaseOrders is the orders' list: a company's, or every company's
// the person may see, the latest order date first.
func (s *Server) purchaseOrders(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	l := ui.POList{Tabs: poStatusTabs(q), Filters: ui.POFilters{Status: q.Get(ui.FieldStatus), Number: strings.TrimSpace(q.Get(ui.FieldPONumber)),
		From: strings.TrimSpace(q.Get(ui.FieldPOFrom)), To: strings.TrimSpace(q.Get(ui.FieldPOTo)),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany))}}
	if m.may(permCreateOrders) {
		l.New = ui.NewPurchaseOrderPath
	}
	status := http.StatusOK
	params, valid := poParams(q, &l.Filters)
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.Filters.FromError != "" || l.Filters.ToError != "":
		status = http.StatusBadRequest
	default:
		res, err := s.API.ListPurchaseOrders(r.Context(), params)
		page, ok := res.(*gen.PurchaseOrderPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listPurchaseOrders", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.POProblems, i18n.PORefusedTitle, prob, m), int(prob.Status)
			break
		}
		l.Rows = poRows(page.Items, companies)
		l.More = nextList(ui.PurchaseOrdersFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.PurchaseOrders(s.page(i18n.PONav, ui.PurchaseOrdersPath, p, m), l))
}

// poParams are the API's filters the query asks for, each order with its
// supplier named (expand), and whether its company is an id; a date that
// is none is its filter's error.
func poParams(q url.Values, f *ui.POFilters) (gen.ListPurchaseOrdersParams, bool) {
	params := gen.ListPurchaseOrdersParams{PageSize: gen.NewOptInt32(poPageSize), OrderBy: gen.NewOptString("order_date desc"),
		Expand: []string{"supplier"}}
	var valid bool
	params.LegalEntityID, params.PageToken, valid = companyAndPage(q)
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if f.Number != "" {
		params.DocumentNumber = gen.NewOptString(f.Number)
	}
	params.OrderDateFrom, f.FromError = dateParam(f.From)
	params.OrderDateTo, f.ToError = dateParam(f.To)
	return params, valid
}

// poStatusTabs are the orders' statuses, each keeping the other filters.
func poStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(poTabs))
	for _, st := range poTabs {
		k := poStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.PurchaseOrdersFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// poSupplierOf is an order's supplier, named by the API's expansion, and
// linked to its page with link (a person who may read suppliers; a row
// that is itself a link names it without one).
func poSupplierOf(po gen.PurchaseOrder, link bool) ui.Supplier {
	out := ui.Supplier{ID: po.SupplierID.String()}
	if e, ok := po.Expanded.Get(); ok {
		if sup, ok := e.Supplier.Get(); ok {
			out.Number, out.Name = sup.Number, sup.Name
			if link {
				out.Path = ui.SuppliersPath + "/" + po.SupplierID.String()
			}
		}
	}
	return out
}

// poRows are a page of orders, each as the API answers it.
func poRows(items []gen.PurchaseOrder, companies map[uuid.UUID]string) []ui.PORow {
	out := make([]ui.PORow, 0, len(items))
	for _, po := range items {
		out = append(out, ui.PORow{Path: purchaseOrderPath(po.ID), Number: po.DocumentNumber, Supplier: poSupplierOf(po, false),
			Company: companies[po.LegalEntityID], Date: po.OrderDate, Status: labelOf(poStatuses, po.Status), Total: moneyOf(po.TotalAmount)})
	}
	return out
}
