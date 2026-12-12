package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A delivery's partial goods issue (S2b5; ADR-0083 As built S2b5), a page
// of its own: the quantity of each item to issue now, at most what is
// picked of it and not issued yet, leaving something picked for the goods
// issue, which issues the rest (the API's rule: shipping.issues_whole_delivery).
// An item left empty issues nothing. Done, the delivery's page says so;
// refused, the form is rendered again with the refusal, the lines it
// names marked and what was typed.

// outboundPartial is the partial goods issue's form.
func (s *Server) outboundPartial(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showOutboundPartial(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showOutboundPartial reads the delivery and renders the form with
// status, fresh (its current ETag, a new idempotency key) or holding what
// was typed. A person who may not post goods issues gets no form and
// nothing read; a delivery not open, or with nothing picked, gets none.
func (s *Server) showOutboundPartial(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed *outboundLines,
	refused *ui.Refusal) {
	page := s.page(i18n.OutboundPartialTitle, ui.OutboundDeliveriesPath, p, m)
	if !m.may(permPostOutbound) {
		s.render(w, r, http.StatusForbidden, ui.OutboundPartialIssueForm(page, ui.OutboundPartialForm{ID: id.String(), Barred: true}))
		return
	}
	d, tag, ok := s.readOutbound(w, r, p, m, id)
	if !ok {
		return
	}
	pf := ui.OutboundPartialForm{ID: id.String(), Number: d.Number, Refusal: refused}
	if d.Status == "created" && d.PickingStatus != "not_picked" {
		if typed == nil {
			typed = newOutboundLines()
		}
		f := &ui.OutboundLinesForm{Action: ui.OutboundPartialPath(id.String()), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), LinesError: typed.linesErr}
		for _, it := range d.Items {
			f.Lines = append(f.Lines, ui.OutboundLine{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Value: typed.quantities[it.ItemNo],
				Error: typed.errs[it.ItemNo], Shown: []ui.OutboundQty{outboundQty(it.Quantity), outboundQty(it.PickedQuantity), outboundQty(it.OpenQuantity)}})
		}
		pf.Form = f
	}
	s.render(w, r, status, ui.OutboundPartialIssueForm(page, pf))
}

// postOutboundPartial posts the partial goods issue typed
// (postOutboundDeliveryPartialGoodsIssue).
func (s *Server) postOutboundPartial(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.OutboundPartialPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.OutboundDocBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	l, body := newOutboundLines(), &gen.OutboundDeliveryPartialGoodsIssue{}
	var sent []int32
	outboundQuantities(r, l, func(no int32, q gen.Quantity) {
		body.Items = append(body.Items, gen.OutboundDeliveryGoodsIssueItem{ItemNo: no, Quantity: q})
		sent = append(sent, no)
	})
	if len(body.Items) == 0 && l.linesErr == "" && len(l.errs) == 0 {
		l.linesErr = i18n.OutboundPartialNoneTyped
	}
	if l.wrong() || !m.may(permPostOutbound) {
		// Barred, the form answers 403 and calls nothing.
		s.showOutboundPartial(w, r, p, m, id, http.StatusUnprocessableEntity, l, nil)
		return
	}
	res, err := s.API.PostOutboundDeliveryPartialGoodsIssue(r.Context(), body,
		gen.PostOutboundDeliveryPartialGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.CancelOutboundDeliveryOKHeaders); ok {
		http.Redirect(w, r, outboundPath(id)+"?done=partial", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, opOutboundPartialPost.ID, res, err)
	if !show {
		return
	}
	l.mark(prob, sent)
	s.showOutboundPartial(w, r, p, m, id, int(prob.Status), l, explainIn(i18n.OutboundProblems, i18n.OutboundPartialRefused, prob, m))
}

// outboundQty is a quantity as a form's line shows it.
func outboundQty(q gen.Quantity) ui.OutboundQty { return ui.OutboundQty{Value: q.Value, Unit: q.Unit} }
