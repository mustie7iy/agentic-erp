package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The withdrawal of a request for quotation's award (withdrawRfqAward,
// T82j, ADR-0069 As built; lane scrpur): a form of an awarded request's
// page for a person who may award requests, with the reason the API
// requires, sent at the request's version as If-Match with the form's
// own idempotency key. The API cancels what the award created and
// publishes the request again; done, the page says so; refused (the
// contract active already, goods received against the order), it says
// why and keeps the reason. The awards withdrawn before are listed with
// their reasons, as the API keeps them. Human-only, as the award is.

// rfqWithdrawRoutes routes the withdrawal.
func (s *Server) rfqWithdrawRoutes(route func(string, http.HandlerFunc)) {
	route("POST "+ui.RfqsPath+"/{id}/"+ui.RfqWithdraw, s.signedIn(s.csrf(s.rfqWithdraw)))
}

// rfqWithdrawScreens are the operations the route calls.
var rfqWithdrawScreens = map[string][]Operation{
	"POST /purchasing/rfqs/{id}/withdraw-award": append([]Operation{{ID: "withdrawRfqAward", HiddenBy: permAwardRfqs, HumanOnly: true}}, opRfq...),
}

// rfqWithdrawal puts the awards withdrawn before on the request's page,
// and, on an awarded request's, the withdrawal's form for a person who
// may award requests (advisory, ADR-0052 §7: the API decides).
func rfqWithdrawal(rp *ui.RfqPage, rfq gen.Rfq, m me, p *person, tag string, t rfqTyped) {
	for _, w := range rfq.WithdrawnAwards {
		rp.Withdrawn = append(rp.Withdrawn, ui.RfqWithdrawn{Supplier: w.SupplierNumber + " " + w.SupplierName, To: labelOf(rfqTargets, w.AwardTo),
			Document: w.ContractDocumentNumber.Or(w.PurchaseOrderDocumentNumber.Or("")), AwardReason: w.AwardReason.Or(""), Reason: w.Reason,
			At: w.WithdrawnAt})
	}
	if rfq.Status != "awarded" || !m.may(permAwardRfqs) {
		return
	}
	a := &ui.RfqAction{Action: ui.RfqActionPath(rfq.ID.String(), ui.RfqWithdraw), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if t.verb == ui.RfqWithdraw {
		a.Reason, a.ReasonError = t.reason, t.reasonErr
	}
	rp.Withdraw = a
}

// rfqWithdraw withdraws the request's award at the version its page was
// read at, with the reason typed: done, the page says so; without a
// reason, or refused, the page says why and keeps what was typed.
func (s *Server) rfqWithdraw(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, rfqPath(id), i18n.RfqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := rfqTyped{verb: ui.RfqWithdraw}
	if t.reason, t.reasonErr = rfqReason(r.PostForm.Get(ui.FieldComment), true); t.reasonErr != "" {
		s.showRfq(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.WithdrawRfqAward(r.Context(), &gen.RfqAwardWithdrawal{Reason: t.reason},
		gen.WithdrawRfqAwardParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AwardRfqOKHeaders); ok { // the withdrawal answers the request, as the award does
		http.Redirect(w, r, rfqPath(id)+"?done="+ui.RfqWithdraw, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "withdrawRfqAward", res, err); show {
		s.showRfq(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.RfqProblems, i18n.RfqWithdrawRefusedTitle, prob, m))
	}
}
