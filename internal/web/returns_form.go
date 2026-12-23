package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that returns a posted billing document's items
// (createReturnsOrder, T85a): the document's page links to it by the
// document's id. It shows a line for each billed item, asks for the
// quantity returned of each (an item left empty is not returned), the
// reason and the reason's words; the API holds each quantity to what is
// billed and not returned yet.

// maxReturnsText is the most characters a reason's words have
// (ReturnsOrderCreate.reason_text), checked before the API is called.
const maxReturnsText = 500

// returnsSent is what the form's address or the form sent: the billing
// document, the reason, its words and the quantities by billed item, and
// what is wrong with them.
type returnsSent struct {
	billing, reason, text string
	reasonErr, textErr    i18n.Key
	linesErr              i18n.Key
	quantity              map[int32]string
	errs                  map[int32]i18n.Key
}

// newReturnsOrder is the form for the billing document its address names.
func (s *Server) newReturnsOrder(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showReturnsForm(w, r, p, m, http.StatusOK, returnsSent{billing: r.URL.Query().Get(ui.ReturnsBilling), reason: ui.ReturnReasons[0]}, nil)
}

// showReturnsForm renders the form with status: the document and its
// items, a fresh idempotency key, what was sent and the API's refusal of
// it. A person who may not create returns orders gets no form and
// nothing read.
func (s *Server) showReturnsForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t returnsSent, refused *ui.Refusal) {
	page := s.page(i18n.ReturnsNewTitle, ui.ReturnsPath, p, m)
	if !m.may(permWriteSalesReturns) {
		s.render(w, r, http.StatusForbidden, ui.NewReturns(page, ui.ReturnsForm{Barred: true}))
		return
	}
	f := ui.ReturnsForm{BillingID: t.billing, CSRF: p.CSRF, Key: uuid.NewString(), Reason: t.reason, Text: t.text, ReasonError: t.reasonErr,
		TextError: t.textErr, LinesError: t.linesErr, Refusal: refused}
	doc, read, ok := s.billedDocument(w, r, p, m, t.billing, &f.NoBilling, &f.Invalid, &f.BillingRefusal, i18n.ReturnsProblems)
	if !ok {
		return
	}
	status = max(status, read)
	if doc != nil {
		f.Billing = billingView(*doc, m)
		for _, it := range doc.Items {
			f.Lines = append(f.Lines, ui.ReturnsFormLine{No: it.ItemNo, Key: it.ItemKey.Or(""), Description: it.Description, Unit: it.Quantity.Unit,
				Billed: it.Quantity.Value, Quantity: t.quantity[it.ItemNo], Error: t.errs[it.ItemNo]})
		}
	}
	s.render(w, r, status, ui.NewReturns(page, f))
}

// billedDocument reads the billing document a form starts from
// (getBillingDocument), for a person who may read it; a refusal is said
// in its place, its status returned. noDoc and invalid are set for an
// address that names none, or no id. ok is false when the answer is
// already written: the document is not found, or the API cannot answer.
func (s *Server) billedDocument(w http.ResponseWriter, r *http.Request, p *person, m me, billing string, noDoc, invalid *bool, refusal **ui.Refusal,
	problems map[string]i18n.Key) (*gen.BillingDocument, int, bool) {
	id, err := uuid.Parse(billing)
	switch {
	case billing == "":
		*noDoc = true
		return nil, 0, true
	case err != nil:
		*invalid = true
		return nil, http.StatusBadRequest, true
	case !m.may(permReadBilling):
		return nil, 0, true
	}
	res, err := s.API.GetBillingDocument(r.Context(), gen.GetBillingDocumentParams{ID: id})
	got, ok := res.(*gen.GetBillingDocumentOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getBillingDocument", res, err)
		switch {
		case !show:
			return nil, 0, false
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
			return nil, 0, false
		}
		*refusal = explainIn(problems, i18n.ReturnsBillingRefused, prob, m)
		return nil, int(prob.Status), true
	}
	return &got.Response, 0, true
}

// billingView is the billing document a form starts from, as the form
// shows it.
func billingView(d gen.BillingDocument, m me) *ui.ReturnsBillingView {
	v := &ui.ReturnsBillingView{Number: d.DocumentNumber, Customer: codeName(d.CustomerNumber, d.CustomerName), Company: codeName(d.CompanyCode, d.CompanyName)}
	if m.may(permReadBilling) {
		v.Path = billingDocumentPath(d.ID)
	}
	return v
}

// createReturnsOrder creates the returns order typed (createReturnsOrder):
// done, the person goes to its page, which says so; refused, the form
// says why with what was typed kept.
func (s *Server) createReturnsOrder(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ReturnsPath, i18n.ReturnsBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, body, sent := returnsOf(r)
	if !m.may(permWriteSalesReturns) || t.reasonErr != "" || t.textErr != "" || t.linesErr != "" || len(t.errs) > 0 {
		// Barred, the form answers 403 and calls nothing.
		s.showReturnsForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateReturnsOrder(r.Context(), body, gen.CreateReturnsOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ReturnsOrderHeaders); ok {
		http.Redirect(w, r, returnsOrderPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "createReturnsOrder", res, err)
	if !show {
		return
	}
	for i, fields := range refusedFields(prob, "items", len(sent)) {
		t.errs[sent[i]] = i18n.ReturnsLineRefused
		if k, ok := i18n.ReturnsProblems[fields[0].reason]; ok {
			t.errs[sent[i]] = k
		}
	}
	s.showReturnsForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.ReturnsProblems, i18n.ReturnsCreateRefused, prob, m))
}

// returnsOf is the returns order the form sent, checked before the API is
// called: a reason the form offers, words of at most 500 characters, and
// the lines with a quantity; sent are the billed items' numbers of the
// body's items, in its order.
func returnsOf(r *http.Request) (returnsSent, *gen.ReturnsOrderCreate, []int32) {
	f := r.PostForm
	t := returnsSent{billing: f.Get(ui.ReturnsBilling), reason: f.Get(ui.FieldRetReason), text: strings.TrimSpace(f.Get(ui.FieldRetText)),
		quantity: map[int32]string{}, errs: map[int32]i18n.Key{}}
	body := &gen.ReturnsOrderCreate{Reason: t.reason}
	if !slices.Contains(ui.ReturnReasons, t.reason) {
		t.reasonErr = i18n.ReturnsReasonNeeded
	}
	switch {
	case utf8.RuneCountInString(t.text) > maxReturnsText:
		t.textErr = i18n.BillingReasonTooLong
	case t.text != "":
		body.ReasonText = gen.NewOptString(t.text)
	}
	id, err := uuid.Parse(t.billing)
	if err != nil {
		t.linesErr = i18n.ReturnsLinesNone
		return t, body, nil
	}
	body.BillingDocumentID = id
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	sent := t.lines(f[ui.FieldRetItem], f[ui.FieldRetUnit], f[ui.FieldRetQuantity], loc.Quantity, func(no int32, unit, q string) {
		body.Items = append(body.Items, gen.ReturnsOrderItemCreate{BillingItemNo: no, Quantity: gen.Quantity{Value: q, Unit: unit}})
	})
	return t, body, sent
}

// lines reads the form's lines, each by the billed item's number and
// unit sent beside it, keeping what was typed: a line whose quantity (or
// amount) parse reads as more than zero is added; sent are their items'
// numbers, in order.
func (t *returnsSent) lines(items, units, typed []string, parse func(string) (string, bool), add func(no int32, unit, value string)) []int32 {
	var sent []int32
	for i, v := range items {
		no, err := strconv.ParseInt(v, 10, 32)
		if err != nil || i >= len(units) || i >= len(typed) {
			// Not the page's form: its lines are rendered from the document.
			t.linesErr = i18n.ReturnsLinesNone
			return nil
		}
		q := strings.TrimSpace(typed[i])
		t.quantity[int32(no)] = q
		if q == "" {
			continue
		}
		v, ok := positive(q, parse)
		if !ok {
			t.errs[int32(no)] = i18n.ReturnsQuantityInvalid
			continue
		}
		add(int32(no), units[i], v)
		sent = append(sent, int32(no))
	}
	if len(sent) == 0 && len(t.errs) == 0 {
		t.linesErr = i18n.ReturnsLinesNone
	}
	return sent
}

// positive is what parse reads of typed where it is more than zero.
func positive(typed string, parse func(string) (string, bool)) (string, bool) {
	v, ok := parse(typed)
	if !ok || strings.HasPrefix(v, "-") || strings.Trim(v, "0.") == "" {
		return "", false
	}
	return v, true
}
