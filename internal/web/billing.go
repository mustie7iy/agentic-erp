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

// Billing documents: the list, a document, the form that bills a sales order,
// its posting and cancellation (batch 119, lane billing; ADR-0052 §2,
// ADR-0085). This file is the lane's: its routes, its inventory and the list.
// routes.go and operations.go already call both and need no further change.
// A document's page and its actions are in billing_document.go, the form
// that bills an order in billing_form.go. Every rule is the API's: what is
// billable (delivered and not billed yet), the amounts, the invoice a
// posting enters and the credit memo a cancellation posts; the workspace
// adds and compares no amounts.

// The permissions the billing screens hide by, each the x-permission of the
// operation it stands for. sales.order.read and receivables.invoice.read are
// the order's and the customer invoice's, which other Sales lanes declare
// too: integration makes them one.
const (
	permReadBilling         = "sales.billing.read"
	permWriteBilling        = "sales.billing.write"
	permPostBilling         = "sales.billing.post"
	permBillingReadOrders   = "sales.order.read"
	permBillingReadInvoices = "receivables.invoice.read"
)

// billingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) billingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.BillingPath, s.signedIn(s.billingDocuments))
	route("GET "+ui.NewBillingPath, s.signedIn(s.newBillingDocument))
	route("POST "+ui.NewBillingPath, s.signedIn(s.csrf(s.createBillingDocument)))
	route("GET "+ui.BillingPath+"/{id}", s.signedIn(s.billingDocument))
	for verb := range billingOps {
		route("POST "+ui.BillingPath+"/{id}/"+verb, s.signedIn(s.csrf(s.billingDocumentAct(verb))))
	}
}

// The billing screens' reads: opBillingDocument those of a document's page
// (the name of who cancelled it), opBillingForm those of the form that
// bills an order (the order, and its company's date today for the billing
// date).
var (
	opBillingDocument = []Operation{opMe, {ID: "getBillingDocument", HiddenBy: permReadBilling}, opNames}
	opBillingForm     = []Operation{opMe, {ID: "getSalesOrder", HiddenBy: permBillingReadOrders}, opToday}
)

// billingOps are the operations of a document's actions, by verb; both are
// people's alone.
var billingOps = map[string]Operation{
	ui.BillingPost:   {ID: "postBillingDocument", HiddenBy: permPostBilling, HumanOnly: true},
	ui.BillingCancel: {ID: "cancelBillingDocument", HiddenBy: permPostBilling, HumanOnly: true},
}

// billingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var billingScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /billing":      {opMe, opCompanies, {ID: "listBillingDocuments", HiddenBy: permReadBilling}},
		"GET /billing/new":  opBillingForm,
		"POST /billing/new": append([]Operation{{ID: "createBillingDocument", HiddenBy: permWriteBilling, HumanOnly: true}}, opBillingForm...),
		"GET /billing/{id}": opBillingDocument,
	}
	for verb, op := range billingOps {
		screens["POST /billing/{id}/"+verb] = append([]Operation{op}, opBillingDocument...)
	}
	return screens
}()

// A page of the billing documents' list shows billingPageSize rows.
const billingPageSize = 25

// The statuses the catalog names, the list's tabs (every status first)
// and where a document in each stands.
var (
	billingStatuses = map[string]i18n.Key{"created": i18n.BillingStatusCreated, "posted": i18n.BillingStatusPosted,
		"cancelled": i18n.BillingStatusCancelled}
	billingTabs = []string{"", "created", "posted", "cancelled"}
	billingNext = map[string]i18n.Key{"created": i18n.BillingNextCreated, "posted": i18n.BillingNextPosted,
		"cancelled": i18n.BillingNextCancelled}
)

// billingDocumentPath is a billing document's page.
func billingDocumentPath(id uuid.UUID) string { return ui.BillingDocumentPath(id.String()) }

// billingDocuments is the billing documents' list (listBillingDocuments),
// the latest billing date first: a company's or every company's the person
// may see, of one status, one order or one document number.
func (s *Server) billingDocuments(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.BillingList{Tabs: billingStatusTabs(q), Filters: ui.BillingFilters{Status: q.Get(ui.FieldStatus), Order: q.Get(ui.BillingOrder),
		Number: strings.TrimSpace(q.Get(ui.FieldNumber)), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}}
	status := http.StatusOK
	params, valid := billingParams(q, l.Filters)
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		if order, ok := params.SalesOrderID.Get(); ok && m.may(permBillingReadOrders) {
			l.Order = ui.SalesOrderPath(order.String())
		}
		res, err := s.API.ListBillingDocuments(ctx, params)
		page, ok := res.(*gen.BillingDocumentPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listBillingDocuments", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.BillingProblems, i18n.BillingRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = billingRows(page.Items), nextList(ui.BillingFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.BillingDocuments(s.page(i18n.BillingTitle, ui.BillingPath, p, m), l))
}

// billingStatusTabs are the document statuses, each keeping the other
// filters.
func billingStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(billingTabs))
	for _, st := range billingTabs {
		k := billingStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.BillingFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// billingParams are the API's filters the query asks for, and whether its
// company and order are ids.
func billingParams(q url.Values, f ui.BillingFilters) (gen.ListBillingDocumentsParams, bool) {
	params := gen.ListBillingDocumentsParams{PageSize: gen.NewOptInt32(billingPageSize), OrderBy: gen.NewOptString("billing_date desc")}
	var companyOK, orderOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.SalesOrderID, orderOK = idParam(f.Order)
	if f.Status != "" {
		params.Status = gen.NewOptString(f.Status)
	}
	if f.Number != "" {
		params.DocumentNumber = gen.NewOptString(f.Number)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, companyOK && orderOK
}

// billingRows are a page of billing documents as the list shows them.
func billingRows(items []gen.BillingDocument) []ui.BillingRow {
	out := make([]ui.BillingRow, 0, len(items))
	for _, d := range items {
		out = append(out, ui.BillingRow{Path: billingDocumentPath(d.ID), Number: d.DocumentNumber, Company: codeName(d.CompanyCode, d.CompanyName),
			Customer: codeName(d.CustomerNumber, d.CustomerName), Order: d.SalesOrderNumber, Invoice: d.CustomerInvoiceNumber.Or(""), Date: d.BillingDate,
			Amount: moneyOf(d.NetAmount), Status: labelOf(billingStatuses, d.Status)})
	}
	return out
}
