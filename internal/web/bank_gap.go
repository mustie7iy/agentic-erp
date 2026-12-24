package web

import (
	"maps"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A statement in gap accepted without the missing statement (ADR-0047
// Continuity, acceptBankStatementGap; lane scrpay): the statement's page
// offers it, with a required reason, to a person who may accept gaps
// while the statement is in gap, at the statement's version with the
// form's own key; once accepted, the page says by whom, when and why.

// permAcceptGaps is acceptBankStatementGap's x-permission.
const permAcceptGaps = "payments.statement.gap.accept"

// statementGapRoutes routes the acceptance.
func (s *Server) statementGapRoutes(route func(string, http.HandlerFunc)) {
	route("POST "+ui.UploadPath+"/{id}/"+ui.StatementGapVerb, s.signedIn(s.csrf(s.acceptGap)))
}

// statementGapScreens are the operations the route calls.
var statementGapScreens = map[string][]Operation{
	"POST /bank/statements/{id}/accept-gap": append([]Operation{{ID: "acceptBankStatementGap", HiddenBy: permAcceptGaps, HumanOnly: true}}, opStatement...),
}

// gapProblems are the acceptance's own messages before the statement
// screens'.
var gapProblems = func() map[string]i18n.Key {
	out := maps.Clone(i18n.BankProblems)
	maps.Copy(out, i18n.GapProblems)
	return out
}()

// statementGap puts on the statement's page the acceptance of its gap,
// holding what was typed when it is the form sent, and the gap accepted
// before.
func statementGap(sp *ui.StatementPage, st gen.BankStatement, m me, p *person, tag string, d decision, names map[uuid.UUID]ui.Name) {
	if at, ok := st.GapAcceptedAt.Get(); ok {
		sp.GapAccepted = &ui.GapAcceptance{At: at, Reason: st.GapReason.Or(""), By: names[st.GapAcceptedBy.Or(uuid.Nil)]}
	}
	if st.Status != "gap" || !m.may(permAcceptGaps) {
		return
	}
	f := &ui.GapForm{Action: statementPath(st.ID) + "/" + ui.StatementGapVerb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if d.verb == ui.StatementGapVerb {
		f.Reason, f.ReasonError = d.text, d.textErr
	}
	sp.AcceptGap = f
}

// acceptGap accepts the statement's gap with the reason typed: done, its
// page says so; a reason missing is said beside its field and nothing is
// sent; refused, the page says why.
func (s *Server) acceptGap(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, statementPath(id), i18n.StatementBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	d := decision{verb: ui.StatementGapVerb, text: r.PostForm.Get(ui.FieldComment)}
	if d.textErr = reasonError(d.text, true); d.textErr != "" {
		s.showStatement(w, r, p, m, id, http.StatusUnprocessableEntity, d, nil)
		return
	}
	res, err := s.API.AcceptBankStatementGap(r.Context(), &gen.ReasonInput{Reason: d.text},
		gen.AcceptBankStatementGapParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AcceptBankStatementGapOKHeaders); ok {
		http.Redirect(w, r, statementPath(id)+"?done=gap_accepted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "acceptBankStatementGap", res, err); show {
		s.showStatement(w, r, p, m, id, int(prob.Status), d, explainIn(gapProblems, i18n.GapAcceptRefused, prob, m))
	}
}
