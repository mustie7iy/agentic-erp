package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An intercompany billing's page (ADR-0082 As built S2i2; lane
// scrsales), for a person who may read billing documents. The list it is
// reached from is lane scrpay's (icbillings.go), which batch 145 kept
// when both lanes built one. A billing is made by
// createIntercompanyBilling from an issued intercompany stock transport
// order, which has no screen yet (the purchasing lanes').

// opICBilling is the page's read.
var opICBilling = Operation{ID: "getIntercompanyBilling", HiddenBy: permReadBillings}

// icBillingPageScreens are the operations the page calls, by its pattern.
var icBillingPageScreens = map[string][]Operation{
	"GET /intercompany-billings/{id}": {opMe, opICBilling},
}

// icBillingPageRoutes routes the page; routes.go's screenRoutes calls it.
func (s *Server) icBillingPageRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ICBillingsPath+"/{id}", s.signedIn(s.icBilling))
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
	s.render(w, r, http.StatusOK, ui.ICBilling(s.page(i18n.ICBillingDocTitle, ui.ICBillingsPath, p, m), icBillingPage(got.Response, m)))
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
