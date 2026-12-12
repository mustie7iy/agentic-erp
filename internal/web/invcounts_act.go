package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A count document's actions (batch 120, lane invcounts): the counts
// entered (enterPhysicalInventoryCount; SAP MI04), counted items sent for
// a recount on the document (recountPhysicalInventoryItems) or by a new
// one (createPhysicalInventoryRecountDocument; SAP MI11), and the
// differences posted (postPhysicalInventoryDifferences; SAP MI07), each
// at the version the page read with the form's own idempotency key.
// Done, the page says so; refused, it is drawn again fresh from the API
// with the refusal and what was typed. Every rule is the API's: a
// reason a difference needs, the company's tolerance above which the
// differences wait for approval, the price a gain is valued at.

// invCountForm is a posted form's document, If-Match and idempotency
// key, and who sends it; ok is false when the answer is already written.
func (s *Server) invCountForm(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, invCountPath(id), i18n.InvCountBack); !ok {
		return uuid.Nil, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// invCountEnter enters the counts typed: a line left empty is not
// counted now; a quantity that is no number of zero or more in the
// person's locale is said on its line before any call.
func (s *Server) invCountEnter(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.invCountForm(w, r, p)
	if !ok {
		return
	}
	d, _, ok := s.readInvCount(w, r, p, m, id)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	t := invCountSent{form: r.PostForm, quantity: map[int32]i18n.Key{}}
	body := &gen.PhysicalInventoryCountEntry{}
	for _, it := range d.Items {
		typed := strings.TrimSpace(t.typed(ui.FieldInvCountQuantity, it.ItemNo))
		if !invCountOpen(it) || typed == "" {
			continue
		}
		q, valid := loc.Quantity(typed)
		if !valid || strings.HasPrefix(q, "-") {
			t.quantity[it.ItemNo] = i18n.InvCountQuantityInvalid
			continue
		}
		body.Items = append(body.Items, gen.PhysicalInventoryCountInput{ItemNo: gen.NewOptInt32(it.ItemNo),
			Quantity: gen.Quantity{Value: q, Unit: it.BookQuantity.Unit}, ReasonCode: optional(strings.ToUpper(strings.TrimSpace(t.typed(ui.FieldInvCountItemWhy, it.ItemNo))))})
	}
	if len(t.quantity) == 0 && len(body.Items) == 0 {
		t.entryErr = i18n.InvCountEnterNeeded
	}
	if t.entryErr != "" || len(t.quantity) > 0 {
		s.showInvCount(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.EnterPhysicalInventoryCount(r.Context(), body, gen.EnterPhysicalInventoryCountParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.EnterPhysicalInventoryCountOKHeaders); ok {
		http.Redirect(w, r, invCountPath(id)+"?done=counted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "enterPhysicalInventoryCount", res, err); show {
		s.showInvCount(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.InvCountProblems, i18n.InvCountEnterRefused, prob, m))
	}
}

// invCountRecount sends the items ticked for a recount: on the document,
// which is counting again, or by a new count document, whose page the
// person goes to.
func (s *Server) invCountRecount(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.invCountForm(w, r, p)
	if !ok {
		return
	}
	t := invCountSent{chosen: r.PostForm[ui.FieldInvCountItem]}
	body := &gen.PhysicalInventoryRecount{}
	for _, v := range t.chosen {
		if no, err := strconv.ParseInt(v, 10, 32); err == nil {
			body.Items = append(body.Items, gen.PhysicalInventoryRecountInput{ItemNo: int32(no)})
		}
	}
	if len(body.Items) == 0 {
		t.recountErr = i18n.InvCountRecountNeeded
		s.showInvCount(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	ctx, op := r.Context(), "recountPhysicalInventoryItems"
	var res any
	var err error
	if r.PostForm.Get(ui.FieldOp) == ui.InvCountRecountDocument {
		op = "createPhysicalInventoryRecountDocument"
		res, err = s.API.CreatePhysicalInventoryRecountDocument(ctx, body,
			gen.CreatePhysicalInventoryRecountDocumentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	} else {
		res, err = s.API.RecountPhysicalInventoryItems(ctx, body, gen.RecountPhysicalInventoryItemsParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	switch got := res.(type) {
	case *gen.PhysicalInventoryDocumentHeaders:
		http.Redirect(w, r, invCountPath(got.Response.ID)+"?done=recount_created", http.StatusSeeOther)
		return
	case *gen.EnterPhysicalInventoryCountOKHeaders:
		http.Redirect(w, r, invCountPath(id)+"?done=recounted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showInvCount(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.InvCountProblems, i18n.InvCountRecountRefused, prob, m))
	}
}

// invCountPost posts the differences, each item keeping the reason its
// count names: posted, or waiting for approval above the company's
// tolerance, the page says which.
func (s *Server) invCountPost(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.invCountForm(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.PostPhysicalInventoryDifferences(r.Context(), gen.OptPhysicalInventoryDifferencePosting{},
		gen.PostPhysicalInventoryDifferencesParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.EnterPhysicalInventoryCountOKHeaders); ok {
		done := "posted"
		if got.Response.Status == "pending_approval" {
			done = "pending"
		}
		http.Redirect(w, r, invCountPath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "postPhysicalInventoryDifferences", res, err); show {
		s.showInvCount(w, r, p, m, id, int(prob.Status), invCountSent{}, explainIn(i18n.InvCountProblems, i18n.InvCountPostRefused, prob, m))
	}
}
