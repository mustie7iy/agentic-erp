package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Returns orders (ADR-0067, As built T85a, T85b; V432, V433; lane
// scrsales): the list, the form that returns a posted billing document's
// items (its page links to it), and a returns order's page, where it is
// confirmed, what came back is received (each item, optionally, at the
// cost of the delivery it returns) and a wrong receipt reversed. This
// file holds the routes, the inventory and the list; the page and its
// actions are returns_document.go's, the form returns_form.go's. Every
// rule is the API's: what may be returned, received and reversed, and
// what it costs.

// The permissions the returns screens hide by, each the x-permission of
// the operation it stands for.
const (
	permReadSalesReturns    = "sales.return.read"
	permWriteSalesReturns   = "sales.return.write"
	permConfirmSalesReturns = "sales.return.confirm"
	permReceiveSalesReturns = "sales.return.receive"
)

// returnsRoutes routes the returns screens; routes.go's screenRoutes
// calls it.
func (s *Server) returnsRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ReturnsPath, s.signedIn(s.returnsOrders))
	route("GET "+ui.NewReturnsPath, s.signedIn(s.newReturnsOrder))
	route("POST "+ui.NewReturnsPath, s.signedIn(s.csrf(s.createReturnsOrder)))
	route("GET "+ui.ReturnsPath+"/{id}", s.signedIn(s.returnsOrder))
	route("POST "+ui.ReturnsPath+"/{id}/"+ui.ReturnsConfirm, s.signedIn(s.csrf(s.returnsConfirm)))
	route("POST "+ui.ReturnsPath+"/{id}/"+ui.ReturnsReceipts, s.signedIn(s.csrf(s.returnsReceive)))
	route("POST "+ui.ReturnsPath+"/{id}/"+ui.ReturnsReceipts+"/{receipt}/"+ui.ReturnsReverse, s.signedIn(s.csrf(s.returnsReverse)))
}

// The returns screens' reads: a returns order's page reads the order, its
// receipts, its sales order's deliveries (a receipt's item names the one
// it returns), the storage locations a receipt goes into and the
// company's date today (the receipt's default date); the form
// reads the billing document it returns from.
var (
	opReturnsOrder = Operation{ID: "getReturnsOrder", HiddenBy: permReadSalesReturns}
	opReturnsPage  = []Operation{opMe, opReturnsOrder, {ID: "listReturnReceipts", HiddenBy: permReadSalesReturns},
		{ID: "listSalesDeliveries", HiddenBy: permReadSalesOrders}, {ID: "listOrgUnits", HiddenBy: permReadCompanies}, opToday}
	opReturnsForm = []Operation{opMe, {ID: "getBillingDocument", HiddenBy: permReadBilling}}
)

// returnsScreens are the operations each returns route calls, by its
// pattern; operations.go's Screens takes them in.
var returnsScreens = map[string][]Operation{
	"GET /returns-orders":      {opMe, opCompanies, {ID: "listReturnsOrders", HiddenBy: permReadSalesReturns}},
	"GET /returns-orders/new":  opReturnsForm,
	"POST /returns-orders/new": append([]Operation{{ID: "createReturnsOrder", HiddenBy: permWriteSalesReturns, HumanOnly: true}}, opReturnsForm...),
	"GET /returns-orders/{id}": opReturnsPage,
	"POST /returns-orders/{id}/confirm": append([]Operation{{ID: "confirmReturnsOrder", HiddenBy: permConfirmSalesReturns, HumanOnly: true}},
		opReturnsPage...),
	// A receipt's batch is held to the batch numbers' pick list (ADR-0087).
	"POST /returns-orders/{id}/receipts": append([]Operation{{ID: "confirmReturnReceipt", HiddenBy: permReceiveSalesReturns, HumanOnly: true}, opPickList},
		opReturnsPage...),
	"POST /returns-orders/{id}/receipts/{receipt}/reverse": append([]Operation{{ID: "reverseReturnReceipt", HiddenBy: permReceiveSalesReturns,
		HumanOnly: true}}, opReturnsPage...),
}

// A page of the returns orders' list shows returnsPageSize rows.
const returnsPageSize = 25

// The statuses the catalog names and the list's tabs (every status first).
var (
	returnsStatuses = map[string]i18n.Key{"draft": i18n.ReturnsStatusDraft, "confirmed": i18n.ReturnsStatusConfirmed}
	returnsTabs     = []string{"", "draft", "confirmed"}
)

// returnsOrderPath is a returns order's page.
func returnsOrderPath(id uuid.UUID) string { return ui.ReturnsOrderPath(id.String()) }

// returnsOrders is the returns orders' list (listReturnsOrders), the
// latest first: a company's or every company's the person may see, of
// one status, or those of one billing document.
func (s *Server) returnsOrders(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ReturnsList{Status: q.Get(ui.FieldStatus), Tabs: docStatusTabs(q, returnsTabs, returnsStatuses, ui.ReturnsFor),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permReadBilling) {
		l.Billing = ui.BillingFor(url.Values{ui.FieldStatus: {"posted"}})
	}
	if m.may(permWriteSalesReturns) {
		l.New = ui.NewReturnsPath // the form then asks for the billing document it starts from
	}
	params := gen.ListReturnsOrdersParams{PageSize: gen.NewOptInt32(returnsPageSize), OrderBy: gen.NewOptString("returns_date desc")}
	var companyOK, billingOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.BillingDocumentID, billingOK = idParam(q.Get(ui.ReturnsBilling))
	params.Status, params.PageToken = optText(l.Status), optText(q.Get(ui.FieldPage))
	status := http.StatusOK
	if !companyOK || !billingOK {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.Returns(s.page(i18n.ReturnsTitle, ui.ReturnsPath, p, m), l))
		return
	}
	res, err := s.API.ListReturnsOrders(ctx, params)
	if page, ok := res.(*gen.ReturnsOrderPage); ok {
		l.Rows, l.More = returnsRows(page.Items), nextList(ui.ReturnsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listReturnsOrders", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ReturnsProblems, i18n.ReturnsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.Returns(s.page(i18n.ReturnsTitle, ui.ReturnsPath, p, m), l))
}

// docStatusTabs are a list's statuses as tabs, every status first, each
// keeping the other filters.
func docStatusTabs(q url.Values, tabs []string, known map[string]i18n.Key, list func(url.Values) string) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(tabs))
	for _, st := range tabs {
		k := known[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		out = append(out, ui.StatusTab{Label: k, Path: list(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return out
}

// returnsRows are a page of returns orders as the list shows them.
func returnsRows(items []gen.ReturnsOrder) []ui.ReturnsRow {
	out := make([]ui.ReturnsRow, 0, len(items))
	for _, o := range items {
		out = append(out, ui.ReturnsRow{Path: returnsOrderPath(o.ID), Number: o.DocumentNumber, Company: codeName(o.CompanyCode, o.CompanyName),
			BillingDoc: o.BillingDocumentNumber, Order: o.SalesOrderNumber, Customer: ui.PartyName{Number: o.CustomerNumber, Name: o.CustomerName},
			Date: o.ReturnsDate, Reason: labelOf(ui.ReturnReasonKeys, o.Reason), Status: labelOf(returnsStatuses, o.Status)})
	}
	return out
}
