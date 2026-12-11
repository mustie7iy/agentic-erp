package web

import (
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An order's match (batch 118, lane orders) reads the order, its GR/IR
// positions, a page of its goods movements and a page of its supplier
// invoices: with getCurrentPrincipal five calls (ADR-0052 §10). Every
// figure of it is one the API answers: what is ordered, received and
// open from the order's read, what is invoiced and the balance from the
// item's GR/IR position. Nothing is added up or subtracted here
// (ADR-0052 §7), so an item without a position shows the dash.

// poPositions is the most GR/IR positions the match reads: one per order
// item, the API's largest page.
const poPositions = 500

// poValuedGRIR is the valuation of an order whose items have GR/IR
// positions.
const poValuedGRIR = "gr_ir"

// purchaseOrderMatch is an order's match of ordered, received and
// invoiced.
func (s *Server) purchaseOrderMatch(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	po, _, ok := s.readPurchaseOrder(w, r, p, m, id)
	if !ok {
		return
	}
	base := ui.PurchaseOrderMatchPath(id.String())
	mp := ui.POMatchPage{Order: purchaseOrderPath(id), Number: po.DocumentNumber, Status: labelOf(poStatuses, po.Status)}
	positions, ok := s.poPositions(w, r, p, m, po, &mp)
	if !ok {
		return
	}
	mp.Items = poMatchItems(po, positions)
	if mp.Receipts, mp.ReceiptsList, ok = s.poReceipts(w, r, p, m, id, base); !ok {
		return
	}
	if !s.poInvoices(w, r, p, m, id, base, &mp) {
		return
	}
	s.render(w, r, http.StatusOK, ui.POMatch(s.page(i18n.POMatchTitle, ui.PurchaseOrdersPath, p, m), mp))
}

// poPositions reads the GR/IR position of each item of an order valued
// through GR/IR, by item number, for a person who may read ledger
// entries; none for another order or person. ok is false when the answer
// is already written; a refusal is shown under the match.
func (s *Server) poPositions(w http.ResponseWriter, r *http.Request, p *person, m me, po gen.PurchaseOrder, mp *ui.POMatchPage) (map[int32]gen.GrIrBalance, bool) {
	if po.Valuation.Or("") != poValuedGRIR || !m.may(permReadEntries) {
		return nil, true
	}
	res, err := s.API.ListGrIrBalances(r.Context(), gen.ListGrIrBalancesParams{LegalEntityID: po.LegalEntityID, PurchaseOrderID: gen.NewOptUUID(po.ID),
		PageSize: gen.NewOptInt32(poPositions)})
	page, ok := res.(*gen.GrIrBalancePage)
	if !ok {
		mp.Positions, ok = s.inPlace(w, r, p, m, i18n.POProblems, "listGrIrBalances", res, err, i18n.POBalance, "positions-refusal")
		return nil, ok
	}
	out := make(map[int32]gen.GrIrBalance, len(page.Items))
	for _, b := range page.Items {
		out[b.PoItemNo] = b
	}
	return out, true
}

// poMatchItems are the order's items with what the API says of each:
// ordered, received and open on the order's read, invoiced and the
// balance on its GR/IR position.
func poMatchItems(po gen.PurchaseOrder, positions map[int32]gen.GrIrBalance) []ui.POMatchItem {
	out := make([]ui.POMatchItem, 0, len(po.Items))
	for i, it := range po.Items {
		v := ui.POMatchItem{No: it.ItemNo.Or(int32(i + 1)), Description: it.Description, Unit: it.Quantity.Unit, Ordered: it.Quantity.Value,
			Received: it.ReceivedQuantity.Or(gen.Quantity{}).Value, Open: it.OpenQuantity.Or(gen.Quantity{}).Value,
			Completed: it.DeliveryCompleted.Or(false)}
		if b, ok := positions[v.No]; ok {
			balance := moneyOf(b.Balance)
			v.Invoiced, v.InvoicedUnit, v.Balance = b.InvoicedQuantity.Value, b.InvoicedQuantity.Unit, &balance
		}
		out = append(out, v)
	}
	return out
}

// poInvoices reads a page of the supplier invoices of the order, the
// latest first, for a person who may read invoices: a row per line that
// names an item of the order, and one for an invoice without such a
// line. ok is false when the answer is already written; a refusal is
// shown in the list's place.
func (s *Server) poInvoices(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, base string, mp *ui.POMatchPage) bool {
	if !m.may(permReadInvoices) {
		return true
	}
	q := r.URL.Query()
	params := gen.ListSupplierInvoicesParams{PurchaseOrderID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(poListSize),
		OrderBy: gen.NewOptString("invoice_date desc")}
	if v := q.Get(ui.FieldPOInvoices); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	mp.InvoicesList.Shown = true
	res, err := s.API.ListSupplierInvoices(r.Context(), params)
	page, ok := res.(*gen.SupplierInvoicePage)
	if !ok {
		mp.InvoicesList.Error, ok = s.inPlace(w, r, p, m, i18n.POProblems, "listSupplierInvoices", res, err, i18n.POInvoicesTitle, "invoices-refusal")
		return ok
	}
	mp.InvoicesList.More = poNext(base, q, ui.FieldPOInvoices, page.NextPageToken)
	for _, inv := range page.Items {
		mp.Invoices = append(mp.Invoices, poInvoiceLines(inv, id)...)
	}
	return true
}

// poInvoiceLines are an invoice's lines that name an item of the order
// (a line names its own order, else the invoice's), or the invoice alone
// when it has none.
func poInvoiceLines(inv gen.SupplierInvoice, order uuid.UUID) []ui.POInvoiceLine {
	head := ui.POInvoiceLine{Path: invoicePath(inv.ID), Number: inv.DocumentNumber, Reference: inv.SupplierReference, Date: inv.InvoiceDate,
		Status: labelOf(invoiceStatuses, inv.Status)}
	var out []ui.POInvoiceLine
	for _, it := range inv.Items {
		item, named := it.PoItemNo.Get()
		if !named || it.PurchaseOrderID.Or(inv.PurchaseOrderID.Or(order)) != order {
			continue
		}
		line, amount := head, moneyOf(it.Amount)
		line.Item, line.Quantity, line.Unit, line.Amount = item, it.Quantity.Value, it.Quantity.Unit, &amount
		out = append(out, line)
	}
	if len(out) == 0 {
		return []ui.POInvoiceLine{head}
	}
	return out
}

// purchaseOrderDocument is the download of the order's document for the
// supplier (getPurchaseOrderDocument): plain text the API renders from
// the stored order, served as a file and never shown as a page, so
// nothing of it is read as markup. Only a released or closed order has
// one; the API's refusal is said on a page with the way back.
func (s *Server) purchaseOrderDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetPurchaseOrderDocument(r.Context(), gen.GetPurchaseOrderDocumentParams{ID: id})
	doc, ok := res.(*gen.GetPurchaseOrderDocumentOK)
	if !ok {
		prob, show := s.refusal(w, r, p, "getPurchaseOrderDocument", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.POOne, ui.PurchaseOrdersPath, p, m), i18n.PODocumentRefused,
				purchaseOrderPath(id), i18n.POBackOrder, *explainIn(i18n.POProblems, i18n.PODocumentRefused, prob, m)))
		}
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="purchase-order-`+id.String()+`.txt"`)
	h.Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, doc.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}
