package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A billing document's page and its two actions (ADR-0067 §9, T79b,
// T79c): posting a created document enters and posts its customer
// invoice; cancelling a created or posted one creates its cancellation,
// and for a posted one posts a credit memo that reverses the invoice.
// Each is a real form with the document's ETag as If-Match and its own
// idempotency key, so a double click or a resubmit replays the first
// answer; done, the page says so; refused, it is read again and rendered
// with the refusal and what was typed. The document leads to its order,
// its customer, its invoice and that invoice's journal entry, and to the
// credit memo of its cancellation, each where the person may open it.

// maxBillingReason is the most characters a cancellation's reason has
// (BillingDocumentCancel.reason), checked before the API is called so it
// stays on the page.
const maxBillingReason = 500

// billingDone is the notice of what was just done to a document.
var billingDone = map[string]i18n.Key{"created": i18n.BillingDoneCreated, "posted": i18n.BillingDonePosted, "cancelled": i18n.BillingDoneCancelled}

// billingTyped is what the person sent in one of the document's forms
// (verb), and what is wrong with it; the form is rendered again with it.
type billingTyped struct {
	verb, text, date string
	textErr, dateErr i18n.Key
}

// billingDocument is a billing document's page.
func (s *Server) billingDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showBillingDocument(w, r, p, m, id, http.StatusOK, billingTyped{}, nil)
}

// showBillingDocument reads the document (getBillingDocument) and renders
// its page with status: its forms fresh (its current ETag, new
// idempotency keys) holding what the person typed, and the API's refusal
// of what they asked.
func (s *Server) showBillingDocument(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t billingTyped,
	refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetBillingDocument(ctx, gen.GetBillingDocumentParams{ID: id})
	got, ok := res.(*gen.GetBillingDocumentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getBillingDocument", res, err, ui.BillingPath, i18n.BillingDocTitle, i18n.BillingDocRefusedTitle, i18n.BillingBack)
		return
	}
	d := got.Response
	bp := billingPage(d, m)
	if c, ok := d.Cancellation.Get(); ok {
		bp.Cancellation = s.billingCancellation(ctx, p, m, c)
	}
	bp.Done, bp.Refusal = billingDone[r.URL.Query().Get("done")], refused
	billingForms(&bp, d, p, m, got.ETag.Or(etag.Format(d.Version)), t)
	s.render(w, r, status, ui.BillingDocument(s.page(i18n.BillingDocTitle, ui.BillingPath, p, m), bp))
}

// billingPage is a document as its page shows it: what the API says of it
// and the pages it leads to.
func billingPage(d gen.BillingDocument, m me) ui.BillingPage {
	bp := ui.BillingPage{ID: d.ID.String(), Number: d.DocumentNumber, Company: codeName(d.CompanyCode, d.CompanyName),
		Customer: codeName(d.CustomerNumber, d.CustomerName), Order: d.SalesOrderNumber, PaymentTerm: d.PaymentTermCode, Date: d.BillingDate,
		Amount: moneyOf(d.NetAmount), Status: labelOf(billingStatuses, d.Status), Invoice: d.CustomerInvoiceNumber.Or(""),
		EntryNumber: d.JournalEntryNumber.Or(""), EntryYear: d.JournalEntryYear.Or(0), Next: billingNext[d.Status], Items: billingItems(d.Items),
		Links: ui.BillingLinks{Audit: auditLink(m, d.ID)}, BillTo: optOrderParty(d.BillTo), Payer: optOrderParty(d.Payer)}
	if day, ok := d.PostingDate.Get(); ok {
		bp.Posting = &day
	}
	if m.may(permReadSalesOrders) {
		bp.Links.Order = ui.SalesOrderPath(d.SalesOrderID.String())
	}
	if m.may(permReadSuppliers) {
		bp.Links.Customer = ui.CustomerPath(d.CustomerID.String())
	}
	bp.Links.Invoice, bp.Links.Entry = invoiceAndEntry(m, d.CustomerInvoiceID, d.JournalEntryID)
	if d.Status == "posted" {
		returnsAndMemoRequests(&bp.Links, d.ID.String(), m)
	}
	return bp
}

// returnsAndMemoRequests are a posted document's ways to its returns and
// credits (lane scrsales), each where the person may open it.
func returnsAndMemoRequests(l *ui.BillingLinks, id string, m me) {
	if m.may(permWriteSalesReturns) {
		l.NewReturns = ui.NewReturnsFor(id)
	}
	if m.may(permReadSalesReturns) {
		l.Returns = ui.ReturnsFor(url.Values{ui.ReturnsBilling: {id}})
	}
	if m.may(permWriteMemoRequests) {
		l.NewCredit = ui.NewMemoRequestsFor(id, "")
	}
	if m.may(permReadMemoRequests) {
		l.Credits = ui.MemoRequestsFor(url.Values{ui.MemoRequestsBilling: {id}})
	}
}

// invoiceAndEntry are the pages of a customer invoice and its journal
// entry, each "" where the API names none or the person may not open it.
func invoiceAndEntry(m me, invoice, entry gen.OptUUID) (string, string) {
	var ip, ep string
	if id, ok := invoice.Get(); ok && m.may(permReadReceivables) {
		ip = ui.ArInvoicePath(id.String())
	}
	if id, ok := entry.Get(); ok && m.may(permReadEntries) {
		ep = entryPath(id)
	}
	return ip, ep
}

// billingItems are the document's items as its page shows them.
func billingItems(items []gen.BillingDocumentItem) []ui.BillingItem {
	out := make([]ui.BillingItem, 0, len(items))
	for _, it := range items {
		out = append(out, ui.BillingItem{No: it.ItemNo, OrderItem: it.OrderItemNo, Key: it.ItemKey.Or(""), Description: it.Description,
			Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, UnitPrice: moneyOf(it.UnitPrice), PriceUnit: it.PriceUnit, Amount: moneyOf(it.NetAmount),
			Credited: moneyOf(it.CreditedAmount), Account: codeName(it.AccountNumber, it.AccountName), TaxCode: it.TaxCode.Or(""),
			Jurisdiction: it.TaxJurisdiction.Or("")})
	}
	return out
}

// billingCancellation is the document's cancellation as its page shows
// it: who cancelled it by name, and the credit memo and its entry linked.
func (s *Server) billingCancellation(ctx context.Context, p *person, m me, c gen.BillingCancellation) *ui.BillingCancellationView {
	v := &ui.BillingCancellationView{Number: c.DocumentNumber, Reason: c.Reason, Date: c.CancellationDate,
		By: s.names(ctx, p, []uuid.UUID{c.CreatedBy})[c.CreatedBy]}
	v.CreditMemo, v.CreditEntry = invoiceAndEntry(m, c.CustomerInvoiceID, c.JournalEntryID)
	return v
}

// billingForms are the document's actions in its status, or why there
// are none: a created document is posted or cancelled, a posted one
// cancelled, a cancelled one nothing; each form holds what was typed in
// it.
func billingForms(bp *ui.BillingPage, d gen.BillingDocument, p *person, m me, tag string, t billingTyped) {
	switch {
	case d.Status != "created" && d.Status != "posted":
	case !m.may(permPostBilling):
		bp.Why = i18n.BillingNotYours
	default:
		form := func(verb string) *ui.BillingAction {
			a := &ui.BillingAction{Action: billingDocumentPath(d.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Posted: d.Status == "posted"}
			if t.verb == verb {
				a.Text, a.Date, a.TextError, a.DateError = t.text, t.date, t.textErr, t.dateErr
			}
			return a
		}
		if d.Status == "created" {
			bp.Post = form(ui.BillingPost)
		}
		bp.Cancel = form(ui.BillingCancel)
	}
}

// billingDocumentAct takes the action verb on the document: done, its page
// says so; refused, it is rendered again with the refusal and what was
// typed.
func (s *Server) billingDocumentAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, billingDocumentPath(id), i18n.BillingDocBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := billingTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment), date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate))}
		date, ok := t.check()
		if !ok {
			s.showBillingDocument(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendBilling(r.Context(), id, ifMatch, key, t, date)
		if _, ok := res.(*gen.CancelBillingDocumentOKHeaders); ok {
			done := "cancelled"
			if verb == ui.BillingPost {
				done = "posted"
			}
			http.Redirect(w, r, billingDocumentPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, billingOps[verb].ID, res, err); show {
			s.showBillingDocument(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.BillingProblems, i18n.BillingActionRefusedTitle, prob, m))
		}
	}
}

// check checks what was sent before the API is called, so it stays on the
// page: a date, where one is typed, and a cancellation's reason, which it
// requires and holds to 500 characters.
func (t *billingTyped) check() (gen.OptDate, bool) {
	date, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	if t.verb == ui.BillingCancel {
		switch {
		case strings.TrimSpace(t.text) == "":
			t.textErr = i18n.ActionReasonNeeded
		case utf8.RuneCountInString(t.text) > maxBillingReason:
			t.textErr = i18n.BillingReasonTooLong
		}
	}
	return date, t.dateErr == "" && t.textErr == ""
}

// sendBilling calls the verb's operation: a posting with its posting date
// where one was typed, a cancellation with its reason and its date.
func (s *Server) sendBilling(ctx context.Context, id uuid.UUID, ifMatch, key string, t billingTyped, date gen.OptDate) (any, error) {
	if t.verb == ui.BillingPost {
		var body gen.OptBillingDocumentPost
		if date.Set {
			body = gen.NewOptBillingDocumentPost(gen.BillingDocumentPost{PostingDate: date})
		}
		return s.API.PostBillingDocument(ctx, body, gen.PostBillingDocumentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	// ui.BillingCancel: the routes are the verbs of billingOps.
	return s.API.CancelBillingDocument(ctx, &gen.BillingDocumentCancel{Reason: t.text, CancellationDate: date},
		gen.CancelBillingDocumentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
