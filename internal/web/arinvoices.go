package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Customer invoices: the list, an invoice, credit memo or debit memo with
// its e-invoices, its form, its posting and reversal, and its e-invoice's
// rendering and sending (batch 119, lane arinvoices; ADR-0052 §2, ADR-0063,
// ADR-0061 §9, ADR-0085). This file is the lane's: its handlers, its
// routes and its inventory. routes.go and operations.go already call both
// and need no further change. Every amount, every tax figure and every
// rule about them is the API's: the screens show what it returns and
// explain what it refuses.

// The permissions the lane's screens hide by, each the x-permission of
// the operation it stands for (the read, receivables.invoice.read, is
// permReadReceivables, receivables.go's).
const (
	permWriteArInvoices = "receivables.invoice.write"
	permPostArInvoices  = "receivables.invoice.post"
	permReadEInvoices   = "einvoicing.outgoing.read"
	permRenderEInvoices = "einvoicing.outgoing.render"
	permSendEInvoices   = "einvoicing.outgoing.send"
	permReadConnectors  = "integration.connector.read"
)

// arInvoicePageSize is how many documents a page of the list shows.
const arInvoicePageSize = 25

// arInvoiceRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) arInvoiceRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ArInvoicesPath, s.signedIn(s.arInvoices))
	route("GET "+ui.NewArInvoicePath, s.signedIn(s.newArInvoice))
	route("POST "+ui.NewArInvoicePath, s.signedIn(s.csrf(s.createArInvoice)))
	route("GET "+ui.ArInvoicesPath+"/{id}", s.signedIn(s.arInvoice))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoicePost, s.signedIn(s.csrf(s.postArInvoice)))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceReverse, s.signedIn(s.csrf(s.reverseArInvoice)))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceCancel, s.signedIn(s.csrf(s.cancelArInvoice)))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceEInvoice, s.signedIn(s.csrf(s.renderArEInvoice)))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceEInvoiceSend, s.signedIn(s.csrf(s.sendArEInvoice)))
	route("GET "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceEInvoiceContent, s.signedIn(s.arEInvoiceContent))
}

// The operations of the lane's pages: the documents' list, a document's
// page (the document, its company's country, its e-invoice and the
// provider connectors it may be sent through), and the form (the
// companies with their currencies, the chosen company's accounts to
// suggest and its date today), whose send looks the customer, the
// accounts and the invoice a credit memo names up by their numbers.
var (
	opArInvoiceList = Operation{ID: "listCustomerInvoices", HiddenBy: permReadReceivables}
	opArInvoicePage = []Operation{opMe, {ID: "getCustomerInvoice", HiddenBy: permReadReceivables}, opCompanies,
		{ID: "listOutgoingEInvoices", HiddenBy: permReadEInvoices}, {ID: "listConnectors", HiddenBy: permReadConnectors},
		// The written-off cases a bad debt relief names (lane scrcoll).
		{ID: "listDisputeCases", HiddenBy: permReadDisputes}}
	opArInvoiceForm    = []Operation{opMe, opCompanies, opAccounts, opToday, opPickList}
	opArInvoiceLookups = []Operation{{ID: "listBusinessPartners", Lookup: true}, {ID: "listAccounts", Lookup: true},
		{ID: "listCustomerInvoices", Lookup: true}}
)

// arInvoiceScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var arInvoiceScreens = func() map[string][]Operation {
	write := func(id, perm string) []Operation {
		return append([]Operation{{ID: id, HiddenBy: perm, HumanOnly: true}}, opArInvoicePage...)
	}
	doc := "/{id}/"
	return map[string][]Operation{
		"GET " + ui.ArInvoicesPath:   {opMe, opCompanies, opArInvoiceList},
		"GET " + ui.NewArInvoicePath: opArInvoiceForm,
		"POST " + ui.NewArInvoicePath: append(append([]Operation{{ID: "createCustomerInvoice", HiddenBy: permWriteArInvoices, HumanOnly: true}},
			opArInvoiceLookups...), opArInvoiceForm...),
		"GET " + ui.ArInvoicesPath + "/{id}":                         opArInvoicePage,
		"POST " + ui.ArInvoicesPath + doc + ui.ArInvoicePost:         write("postCustomerInvoice", permPostArInvoices),
		"POST " + ui.ArInvoicesPath + doc + ui.ArInvoiceReverse:      write("reverseCustomerInvoice", permPostArInvoices),
		"POST " + ui.ArInvoicesPath + doc + ui.ArInvoiceCancel:       write("cancelCustomerInvoice", permWriteArInvoices),
		"POST " + ui.ArInvoicesPath + doc + ui.ArInvoiceEInvoice:     append(write("createOutgoingEInvoice", permRenderEInvoices), opPickList),
		"POST " + ui.ArInvoicesPath + doc + ui.ArInvoiceEInvoiceSend: write("sendOutgoingEInvoice", permSendEInvoices),
		"GET " + ui.ArInvoicesPath + doc + ui.ArInvoiceEInvoiceContent: {opMe, {ID: "listOutgoingEInvoices", HiddenBy: permReadEInvoices},
			{ID: "getOutgoingEInvoiceContent", HiddenBy: permReadEInvoices, HumanOnly: true}},
	}
}()

// The documents' kinds, statuses and the list's tabs (every status
// first), as the catalog names them; a value it does not name is shown
// as it is.
var (
	arInvoiceKinds    = map[string]i18n.Key{"invoice": i18n.ArInvoiceKindInvoice, "credit_memo": i18n.ArInvoiceKindCredit, "debit_memo": i18n.ArInvoiceKindDebit}
	arInvoiceKindList = []ui.EnumValue{{Value: "invoice", Label: i18n.ArInvoiceKindInvoice}, {Value: "credit_memo", Label: i18n.ArInvoiceKindCredit},
		{Value: "debit_memo", Label: i18n.ArInvoiceKindDebit}}
	arInvoiceStatuses = map[string]i18n.Key{"draft": i18n.ArInvoiceStatusDraft, "posted": i18n.ArInvoiceStatusPosted, "reversed": i18n.ArInvoiceStatusReversed,
		"cancelled": i18n.ArInvoiceStatusCancelled}
	arInvoiceTabs = []string{"", "draft", "posted", "reversed", "cancelled"}
)

// arInvoicePath is a document's page.
func arInvoicePath(id uuid.UUID) string { return ui.ArInvoicePath(id.String()) }

// arInvoices is the list (listCustomerInvoices), the latest invoice date
// first.
func (s *Server) arInvoices(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.ArInvoiceList{Tabs: arInvoiceStatusTabs(q), Kinds: arInvoiceKindList, Filters: ui.ArInvoiceFilters{Status: q.Get(ui.FieldStatus),
		Kind: q.Get(ui.FieldArInvoiceKind), Number: q.Get(ui.FieldDocumentNumber), Customer: q.Get(ui.FieldArInvoiceCustomer),
		Reference: q.Get(ui.FieldArInvoiceReference), Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}}
	if m.may(permWriteArInvoices) {
		l.New = ui.NewArInvoicePath
	}
	status := http.StatusOK
	if params, valid := arInvoiceParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCustomerInvoices(r.Context(), params)
		page, ok := res.(*gen.CustomerInvoicePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listCustomerInvoices", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceListRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = arInvoiceRows(page.Items), nextList(ui.ArInvoicesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ArInvoices(s.page(i18n.ArInvoiceNav, ui.ArInvoicesPath, p, m), l))
}

// arInvoiceStatusTabs are the statuses, each keeping the other filters.
func arInvoiceStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(arInvoiceTabs))
	for _, st := range arInvoiceTabs {
		k := arInvoiceStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.ArInvoicesFor(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// arInvoiceParams are the API's filters the query asks for, and whether
// its company, customer and invoice are ids.
func arInvoiceParams(q url.Values) (gen.ListCustomerInvoicesParams, bool) {
	params := gen.ListCustomerInvoicesParams{PageSize: gen.NewOptInt32(arInvoicePageSize), OrderBy: gen.NewOptString("invoice_date desc")}
	var companyOK, customerOK, referenceOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.CustomerID, customerOK = idParam(q.Get(ui.FieldArInvoiceCustomer))
	params.ReferenceInvoiceID, referenceOK = idParam(q.Get(ui.FieldArInvoiceReference))
	for name, set := range map[string]*gen.OptString{ui.FieldStatus: &params.Status, ui.FieldArInvoiceKind: &params.Kind,
		ui.FieldDocumentNumber: &params.DocumentNumber, ui.FieldPage: &params.PageToken} {
		if v := q.Get(name); v != "" {
			*set = gen.NewOptString(v)
		}
	}
	return params, companyOK && customerOK && referenceOK
}

// arInvoiceRows are a page of documents as the list shows them.
func arInvoiceRows(items []gen.CustomerInvoice) []ui.ArInvoiceRow {
	out := make([]ui.ArInvoiceRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.ArInvoiceRow{Path: arInvoicePath(c.ID), Number: c.DocumentNumber, Kind: labelOf(arInvoiceKinds, c.Kind),
			Status: labelOf(arInvoiceStatuses, c.Status), Customer: ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, Company: c.CompanyName,
			Date: c.InvoiceDate, Due: optionalDay(c.NetDueDate), Gross: moneyOf(c.GrossAmount)})
	}
	return out
}
