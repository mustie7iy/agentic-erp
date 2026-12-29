package web

import (
	"net/http"
	"net/url"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Quotations: the list, a quotation with its revisions, its form, its
// acceptance, decline and revision (batch 119, lane quotations; ADR-0052 §2,
// ADR-0067 §2-§4, ADR-0085). This file is the lane's: its handlers, its
// routes and its inventory. routes.go and operations.go already call both
// and need no further change.
//
// Every write of a quotation is human-only (x-agent: false) and the API's
// alone decides it: the workspace sends what was typed, adds no amounts
// and shows the net values the API calculated. Accepting a quotation
// creates no sales order: an order is made from an accepted quotation on
// the order's form (createSalesOrder with quotation_id), and the
// quotation's page lists the orders made from it (listSalesOrders by
// quotation_id), each linked to its page.

// The permissions the quotation screens hide by: the quotations' read and
// write; the sales orders' read (the orders made from a quotation) and
// write (the order's form an accepted quotation leads to) are
// salesorders.go's.
const (
	permReadQuotations  = "sales.quotation.read"
	permWriteQuotations = "sales.quotation.write"
)

// quotationPageSize is how many quotations a page of the list shows;
// quotationCardSize how many revisions and orders the quotation's page
// shows a page of, beside items that may be many: the page stays within
// its 100 KB budget (ADR-0052 §10).
const (
	quotationPageSize = 25
	quotationCardSize = 10
)

// quotationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) quotationRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.QuotationsPath, s.signedIn(s.quotations))
	route("GET "+ui.NewQuotationPath, s.signedIn(s.newQuotation))
	route("POST "+ui.NewQuotationPath, s.signedIn(s.csrf(s.createQuotation)))
	route("GET "+ui.QuotationsPath+"/{id}", s.signedIn(s.quotation))
	route("POST "+ui.QuotationsPath+"/{id}/"+ui.QuotationAccept, s.signedIn(s.csrf(s.answerQuotation(ui.QuotationAccept))))
	route("POST "+ui.QuotationsPath+"/{id}/"+ui.QuotationDecline, s.signedIn(s.csrf(s.answerQuotation(ui.QuotationDecline))))
	route("POST "+ui.QuotationsPath+"/{id}/"+ui.QuotationToOrder, s.signedIn(s.csrf(s.orderQuotation)))
	route("GET "+ui.QuotationsPath+"/{id}/"+ui.QuotationRevise, s.signedIn(s.reviseQuotationForm))
	route("POST "+ui.QuotationsPath+"/{id}/"+ui.QuotationRevise, s.signedIn(s.csrf(s.reviseQuotation)))
}

// The operations of the quotation screens: a quotation's page reads it,
// its revisions and the orders made from it; the form reads the
// companies, a company's date today, a page of customers and of the
// company's accounts to suggest, and looks the customer and the accounts
// typed up before its write (Lookup).
var (
	opGetQuotation = Operation{ID: "getQuotation", HiddenBy: permReadQuotations}
	opQuotation    = []Operation{opMe, opGetQuotation, {ID: "listQuotationRevisions", HiddenBy: permReadQuotations},
		opSalesOrders}
	opQuotationNew = []Operation{opMe, opCompanies, opToday, opSupplier, opAccounts, opPickList}
	opQuotationRev = []Operation{opMe, opGetQuotation, opAccounts, opPickList}
	opQuotationLk  = []Operation{{ID: "listAccounts", Lookup: true}, {ID: "listBusinessPartners", Lookup: true}}
)

// quotationScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var quotationScreens = map[string][]Operation{
	"GET /quotations":     {opMe, opCompanies, {ID: "listQuotations", HiddenBy: permReadQuotations}},
	"GET /quotations/new": opQuotationNew,
	"POST /quotations/new": append(append([]Operation{{ID: "createQuotation", HiddenBy: permWriteQuotations, HumanOnly: true}}, opQuotationNew...),
		opQuotationLk...),
	"GET /quotations/{id}": opQuotation,
	"POST /quotations/{id}/accept": append([]Operation{{ID: "acceptQuotation", HiddenBy: permWriteQuotations, HumanOnly: true}},
		opQuotation...),
	"POST /quotations/{id}/decline": append([]Operation{{ID: "declineQuotation", HiddenBy: permWriteQuotations, HumanOnly: true}},
		opQuotation...),
	"POST /quotations/{id}/order": append([]Operation{{ID: "createSalesOrder", HiddenBy: permWriteSalesOrders, HumanOnly: true}},
		opQuotation...),
	"GET /quotations/{id}/revise": opQuotationRev,
	"POST /quotations/{id}/revise": append(append([]Operation{{ID: "changeQuotation", HiddenBy: permWriteQuotations, HumanOnly: true}},
		opQuotationRev...), opQuotationLk...),
}

// The quotation statuses the catalog names, and the list's tabs, every
// status first.
var (
	quotationStatuses = map[string]i18n.Key{"open": i18n.QuotationStatusOpen, "accepted": i18n.QuotationStatusAccepted,
		"rejected": i18n.QuotationStatusRejected}
	quotationTabs = []string{"", "open", "accepted", "rejected"}
)

// quotations is the quotations' list (listQuotations), the latest first.
func (s *Server) quotations(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.QuotationList{Tabs: quotationStatusTabs(q), CanWrite: m.may(permWriteQuotations), Filters: ui.QuotationFilters{Status: q.Get(ui.FieldStatus),
		Number: q.Get(ui.FieldDocumentNumber), Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}}
	status := http.StatusOK
	if params, valid := quotationParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListQuotations(r.Context(), params)
		page, ok := res.(*gen.QuotationPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listQuotations", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.QuotationProblems, i18n.QuotationsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = quotationRows(page.Items), nextList(ui.QuotationsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Quotations(s.page(i18n.QuotationsTitle, ui.QuotationsPath, p, m), l))
}

// quotationStatusTabs are the statuses, each keeping the other filters.
func quotationStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(quotationTabs))
	for _, st := range quotationTabs {
		k := quotationStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.QuotationsFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// quotationParams are the API's filters the query asks for, the latest
// quotation first, and whether its company is an id.
func quotationParams(q url.Values) (gen.ListQuotationsParams, bool) {
	params := gen.ListQuotationsParams{PageSize: gen.NewOptInt32(quotationPageSize), OrderBy: gen.NewOptString("quotation_date desc")}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	params.Status, params.DocumentNumber, params.PageToken = optional(q.Get(ui.FieldStatus)), optional(q.Get(ui.FieldDocumentNumber)),
		optional(q.Get(ui.FieldPage))
	return params, valid
}

// quotationRows are a page of quotations as the list shows them.
func quotationRows(items []gen.Quotation) []ui.QuotationRow {
	out := make([]ui.QuotationRow, 0, len(items))
	for _, q := range items {
		out = append(out, ui.QuotationRow{Path: ui.QuotationPath(q.ID.String()), Number: q.DocumentNumber, Company: q.CompanyName,
			Customer: ui.PartyName{Number: q.CustomerNumber, Name: q.CustomerName}, Date: q.QuotationDate, ValidUntil: q.ValidUntil, Net: moneyOf(q.NetAmount),
			Status: labelOf(quotationStatuses, q.Status), Revision: q.Revision})
	}
	return out
}
