package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Intercompany billings (ADR-0082 As built S2i2; lane scrsales): the
// list and a billing's page, for a person who may read billing
// documents, reached from the billing documents' list. A billing is made
// by createIntercompanyBilling from an issued intercompany stock
// transport order, which has no screen yet (the purchasing lanes').

// The screens' operations.
var (
	opICBillings = Operation{ID: "listIntercompanyBillings", HiddenBy: permReadBilling}
	opICBilling  = Operation{ID: "getIntercompanyBilling", HiddenBy: permReadBilling}
)

// icBillingScreens are the operations each route calls, by its pattern.
var icBillingScreens = map[string][]Operation{
	"GET /intercompany-billings":      {opMe, opCompanies, opICBillings},
	"GET /intercompany-billings/{id}": {opMe, opICBilling},
}

// icBillingRoutes routes the screens; routes.go's screenRoutes calls it.
func (s *Server) icBillingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ICBillingsPath, s.signedIn(s.icBillings))
	route("GET "+ui.ICBillingsPath+"/{id}", s.signedIn(s.icBilling))
}

// icBillings is the list, the latest billing date first, of a billing
// company or a receiving one where the person chose it.
func (s *Server) icBillings(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.ICBillingList{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Receiving: companyOptions(companies, q.Get(ui.FieldReceiving))}
	params := gen.ListIntercompanyBillingsParams{PageSize: gen.NewOptInt32(returnsPageSize), OrderBy: gen.NewOptString("billing_date desc"),
		PageToken: optText(q.Get(ui.FieldPage))}
	var companyOK, receivingOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.ReceivingLegalEntityID, receivingOK = idParam(q.Get(ui.FieldReceiving))
	status := http.StatusOK
	if !companyOK || !receivingOK {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.ICBillings(s.page(i18n.ICBillingTitle, ui.BillingPath, p, m), l))
		return
	}
	res, err := s.API.ListIntercompanyBillings(ctx, params)
	if page, listed := res.(*gen.IntercompanyBillingPage); listed {
		l.Rows, l.More = icBillingRows(page.Items), nextList(ui.ICBillingsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, opICBillings.ID, res, err)
		if !show {
			return
		}
		l.Refusal, status = explain(i18n.ICBillingRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.ICBillings(s.page(i18n.ICBillingTitle, ui.BillingPath, p, m), l))
}

// icBillingRows are the billings as the list shows them.
func icBillingRows(items []gen.IntercompanyBilling) []ui.ICBillingRow {
	out := make([]ui.ICBillingRow, 0, len(items))
	for _, b := range items {
		out = append(out, ui.ICBillingRow{Path: ui.ICBillingPath(b.ID.String()), Number: b.DocumentNumber, Company: b.CompanyCode,
			Receiving: b.ReceivingCompanyCode, Order: b.PurchaseOrderNumber, Invoice: b.CustomerInvoiceNumber,
			Customer: ui.PartyName{Name: b.CustomerName, Number: b.CustomerNumber}, Date: b.BillingDate, Gross: moneyOf(b.GrossAmount)})
	}
	return out
}

// icBilling is a billing's page, its documents linked for a person who
// may read each.
func (s *Server) icBilling(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetIntercompanyBilling(r.Context(), gen.GetIntercompanyBillingParams{ID: id})
	got, ok := res.(*gen.GetIntercompanyBillingOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, opICBilling.ID, res, err, ui.ICBillingsPath, i18n.ICBillingDocTitle, i18n.ICBillingDocRefused, i18n.ReturnsBack)
		return
	}
	s.render(w, r, http.StatusOK, ui.ICBilling(s.page(i18n.ICBillingDocTitle, ui.BillingPath, p, m), icBillingPage(got.Response, m)))
}

// icBillingPage is the billing as its page shows it.
func icBillingPage(b gen.IntercompanyBilling, m me) ui.ICBillingPage {
	bp := ui.ICBillingPage{Number: b.DocumentNumber, Company: b.CompanyCode, Receiving: b.ReceivingCompanyCode,
		Customer: b.CustomerNumber + " " + b.CustomerName, Order: b.PurchaseOrderNumber, Issue: b.IssueDocumentNumber, Invoice: b.CustomerInvoiceNumber,
		Entry: b.JournalEntryNumber, Date: b.BillingDate, Posting: b.PostingDate, Net: moneyOf(b.NetAmount), Tax: moneyOf(b.TaxAmount),
		Gross: moneyOf(b.GrossAmount), Audit: auditLink(m, b.ID)}
	if m.may(permReadSuppliers) {
		bp.CustomerPath = ui.CustomerPath(b.CustomerID.String())
	}
	if m.may(permReadOrders) {
		bp.OrderPath = ui.PurchaseOrderPath(b.PurchaseOrderID.String())
	}
	if m.may(permReadStock) {
		bp.IssuePath = ui.MovementPath(b.IssueDocumentID.String())
	}
	bp.InvoicePath, bp.EntryPath = invoiceAndEntry(m, gen.NewOptUUID(b.CustomerInvoiceID), gen.NewOptUUID(b.JournalEntryID))
	for _, it := range b.Items {
		bp.Items = append(bp.Items, ui.ICBillingItem{No: it.ItemNo, OrderItem: it.PoItemNo, Description: it.Description, Quantity: it.Quantity.Value,
			Unit: it.Quantity.Unit, Price: moneyOf(it.UnitPrice), PriceUnit: it.PriceUnit, Net: moneyOf(it.NetAmount), Tax: moneyOf(it.TaxAmount),
			Account: codeName(it.AccountNumber, it.AccountName), TaxCode: it.TaxCode.Or(""), Jurisdiction: it.TaxJurisdiction.Or("")})
	}
	return bp
}
