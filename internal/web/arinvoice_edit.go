package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Changing a draft customer document (lane scrcoll; updateCustomerInvoice,
// ADR-0063 As built V002): the new document's form (arinvoices_form.go)
// filled with the draft, its company, kind and customer shown and sent
// as they are, sent at the draft's version. Its items replace the
// draft's; the API refuses fewer than the draft has, so every line is
// offered again and a line left empty is not sent.

// arDraft reads the draft a person may change: the draft, its ETag, and
// whether it is one (a document entered from another context's, or no
// longer a draft, is not: its page says what it is); ok is false when the
// answer is already written.
func (s *Server) arDraft(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.CustomerInvoice, string, bool) {
	res, err := s.API.GetCustomerInvoice(r.Context(), gen.GetCustomerInvoiceParams{ID: id})
	got, ok := res.(*gen.GetCustomerInvoiceOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getCustomerInvoice", res: res, err: err, title: i18n.ArInvoiceNav, nav: ui.ArInvoicesPath,
			heading: i18n.ArInvoiceRefused, backText: i18n.ArInvoiceBack})
		return gen.CustomerInvoice{}, "", false
	}
	inv := got.Response
	if inv.Status != "draft" || inv.SourceDocumentID.Set {
		http.Redirect(w, r, arInvoicePath(id), http.StatusSeeOther)
		return gen.CustomerInvoice{}, "", false
	}
	return inv, got.ETag.Or(etag.Format(inv.Version)), true
}

// editArInvoice is the draft's form, filled with the draft.
func (s *Server) editArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	inv, tag, ok := s.arDraft(w, r, p, m, id)
	if !ok {
		return
	}
	t := arSent{company: inv.LegalEntityID.String(), kind: inv.Kind, customer: inv.CustomerNumber, reference: inv.ReferenceInvoiceNumber.Or(""),
		date: inv.InvoiceDate.Format("2006-01-02"), currency: inv.Currency, term: inv.PaymentTermCode.Or("")}
	if day := optionalDay(inv.PostingDate); day != nil {
		t.posting = day.Format("2006-01-02")
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	for _, it := range inv.Items {
		t.lines = append(t.lines, arLine{description: it.Description.Or(""), account: it.AccountNumber, amount: loc.AmountInput(it.NetAmount.Amount),
			taxCode: it.TaxCode.Or(""), region: it.TaxJurisdiction.Or("")})
	}
	s.showArDraftForm(w, r, p, m, inv, tag, http.StatusOK, t, nil)
}

// showArDraftForm renders the draft's form with status, what was typed
// and the API's refusal.
func (s *Server) showArDraftForm(w http.ResponseWriter, r *http.Request, p *person, m me, inv gen.CustomerInvoice, tag string, status int, t arSent,
	refused *ui.Refusal) {
	edit := &ui.ArInvoiceDraft{Number: inv.DocumentNumber, ETag: tag, Company: inv.LegalEntityID.String(), CompanyName: inv.CompanyName, Kind: labelOf(arInvoiceKinds, inv.Kind)}
	s.showArInvoiceFormOf(w, r, p, m, status, t, refused, false, edit, ui.ArInvoiceActionPath(inv.ID.String(), ui.ArInvoiceEdit))
}

// updateArInvoice changes the draft, or adds a line to its form: done,
// the person goes to the draft's page, which says so; refused, the form
// says why with what was typed.
func (s *Server) updateArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, arInvoicePath(id), i18n.ArInvoiceBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	inv, _, ok := s.arDraft(w, r, p, m, id)
	if !ok {
		return
	}
	t := readArSent(r)
	t.company, t.kind, t.customer = inv.LegalEntityID.String(), inv.Kind, inv.CustomerNumber
	if r.PostForm.Get(ui.FieldOp) == ui.OpAdd || !m.may(permWriteArInvoices) {
		if len(t.lines) < maxArLines {
			t.lines = append(t.lines, arLine{})
		}
		s.showArDraftForm(w, r, p, m, inv, ifMatch, http.StatusOK, t, nil)
		return
	}
	body, sent := s.checkArSent(r, m, &t)
	if body == nil {
		s.showArDraftForm(w, r, p, m, inv, ifMatch, http.StatusUnprocessableEntity, t, nil)
		return
	}
	arKeepItemFields(body, sent, inv.Items)
	res, err := s.API.UpdateCustomerInvoice(r.Context(), arUpdateOf(body), gen.UpdateCustomerInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateCustomerInvoiceOKHeaders); ok {
		http.Redirect(w, r, arInvoicePath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateCustomerInvoice", res, err); show {
		arRefusedLines(&t, sent, prob)
		s.showArDraftForm(w, r, p, m, inv, ifMatch, int(prob.Status), t, explainIn(i18n.ArInvoiceProblems, i18n.ArDocEditRefused, prob, m))
	}
}

// arKeepItemFields carries into each item sent what the form does not
// hold of the draft's item at the same line: its cost and profit centres,
// GTIN and goods type. The items replace the draft's as a whole, so an
// item sent without them would clear them. The form's lines are the
// draft's in their order, lines added after them; sent are the indexes
// of the lines sent, in the order of body's items.
func arKeepItemFields(body *gen.CustomerInvoiceCreate, sent []int, draft []gen.CustomerInvoiceItem) {
	for k, i := range sent {
		if i >= len(draft) {
			continue
		}
		it, d := &body.Items[k], draft[i]
		it.CostCenterID, it.ProfitCenterID, it.Gtin, it.GoodsType = d.CostCenterID, d.ProfitCenterID, d.Gtin, d.GoodsType
	}
}

// arUpdateOf is the change the checked form makes: its dates, currency,
// term and the invoice a memo names set or cleared, its items replacing
// the draft's.
func arUpdateOf(body *gen.CustomerInvoiceCreate) *gen.CustomerInvoiceUpdate {
	u := &gen.CustomerInvoiceUpdate{InvoiceDate: gen.NewOptDate(body.InvoiceDate), Currency: gen.NewOptString(body.Currency), Items: body.Items}
	u.PostingDate.SetToNull()
	if day, ok := body.PostingDate.Get(); ok {
		u.PostingDate.SetTo(day)
	}
	u.PaymentTermCode.SetToNull()
	if term, ok := body.PaymentTermCode.Get(); ok {
		u.PaymentTermCode.SetTo(term)
	}
	u.ReferenceInvoiceID.SetToNull()
	if ref, ok := body.ReferenceInvoiceID.Get(); ok {
		u.ReferenceInvoiceID.SetTo(ref)
	}
	return u
}
