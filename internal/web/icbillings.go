package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The intercompany billings a company receives, entered as its supplier
// invoices (enterIntercompanySupplierInvoice, payables.invoice.capture,
// human-only; lane scrpay), linked from the invoices' queue. The list is
// the sales billings' (listIntercompanyBillings, sales.billing.read):
// the billings the person's companies receive, in the API's order.

// permReadBillings is listIntercompanyBillings' x-permission.
const permReadBillings = "sales.billing.read"

// icBillingPageSize is how many billings a page shows.
const icBillingPageSize = 25

// icBillingRoutes routes the list and a billing's entry.
func (s *Server) icBillingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ICBillingsPath, s.signedIn(s.icBillings))
	route("POST "+ui.ICBillingsPath+"/{id}/"+ui.ICBillingEnter, s.signedIn(s.csrf(s.enterICBilling)))
}

// opICList are the list's reads.
var opICList = []Operation{opMe, opCompanies, {ID: "listIntercompanyBillings", HiddenBy: permReadBillings}}

// icBillingScreens are the operations each route calls.
var icBillingScreens = map[string][]Operation{
	"GET /intercompany-billings": opICList,
	"POST /intercompany-billings/{id}/enter": append([]Operation{{ID: "enterIntercompanySupplierInvoice", HiddenBy: permCaptureInvoices, HumanOnly: true}},
		opICList...),
}

// icBillings is the list.
func (s *Server) icBillings(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showICBillings(w, r, p, m, http.StatusOK, nil)
}

// showICBillings renders the list with status and an entry's refusal,
// the billings to the company the address names, or to every company.
func (s *Server) showICBillings(w http.ResponseWriter, r *http.Request, p *person, m me, status int, refused *ui.Refusal) {
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.ICBillingList{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Refusal: refused, Shown: refused != nil,
		FromInvoices: m.may(permReadInvoices)}
	params := gen.ListIntercompanyBillingsParams{PageSize: gen.NewOptInt32(icBillingPageSize)}
	var valid bool
	if params.ReceivingLegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListIntercompanyBillings(ctx, params)
		page, isPage := res.(*gen.IntercompanyBillingPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listIntercompanyBillings", res, err)
			if !show {
				return
			}
			l.Refusal, l.Shown, status = explainIn(i18n.InvoiceProblems, i18n.ICBillRefused, prob, m), false, int(prob.Status)
		} else {
			l.Rows, l.More = icBillingRows(page.Items, p, m, r.URL.RawQuery), nextList(ui.ICBillingsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ICBillings(s.page(i18n.ICBillTitle, ui.ICBillingsPath, p, m), l))
}

// icBillingRows are a page of billings, each with its entry for a person
// who may enter invoices; the entry keeps the list's query, so a refusal
// shows the same page.
func icBillingRows(items []gen.IntercompanyBilling, p *person, m me, query string) []ui.ICBillingRow {
	out := make([]ui.ICBillingRow, 0, len(items))
	for _, b := range items {
		row := ui.ICBillingRow{Path: ui.ICBillingPath(b.ID.String()), Number: b.DocumentNumber, Supplying: b.CompanyCode, Receiving: b.ReceivingCompanyCode, Order: b.PurchaseOrderNumber,
			Date: b.BillingDate, Net: moneyOf(b.NetAmount), Tax: moneyOf(b.TaxAmount), Gross: moneyOf(b.GrossAmount)}
		if m.may(permCaptureInvoices) {
			action := ui.ICBillingsPath + "/" + b.ID.String() + "/" + ui.ICBillingEnter
			if query != "" {
				action += "?" + query
			}
			row.Enter = &ui.ICBillingEnterForm{ID: "icbilling-" + b.ID.String(), Action: action, CSRF: p.CSRF, Key: uuid.NewString()}
		}
		out = append(out, row)
	}
	return out
}

// enterICBilling enters the billing as the receiving company's supplier
// invoice: done, the invoice's page says so; refused (entered before,
// say), the list says why.
func (s *Server) enterICBilling(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, ui.ICBillingsPath, i18n.NewInvBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.EnterIntercompanySupplierInvoice(r.Context(), gen.EnterIntercompanySupplierInvoiceParams{ID: id, IdempotencyKey: key})
	if got, ok := res.(*gen.SupplierInvoiceHeaders); ok {
		http.Redirect(w, r, invoicePath(got.Response.ID)+"?done=billing_entered", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "enterIntercompanySupplierInvoice", res, err); show {
		s.showICBillings(w, r, p, m, int(prob.Status), explainIn(i18n.InvoiceProblems, i18n.ICBillEnterRefused, prob, m))
	}
}
