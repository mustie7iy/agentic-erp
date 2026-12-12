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

// The forms of the S&OP screens: a new review (createSopPlan), the
// company and the months of its horizon, 3 unless typed; and a draft's
// consensus (updateSopPlan), a line a row, typed in the line's unit in
// the person's locale. The consensus form sends only the lines whose
// consensus was changed, as the API reads them: what is unchanged it
// leaves as it is. A person without permWriteSop gets neither form, and
// nothing is read or sent for them (403).

// sopMonths is a new review's horizon when the form is first drawn, the
// API's default.
const sopMonths = "3"

// sopNewTyped is what the new review's form sent, and what is wrong with
// it by its field's name.
type sopNewTyped struct {
	company, months string
	errs            map[string]i18n.Key
}

// newSopPlan is the form of a new review, of the company its address
// names, if any.
func (s *Server) newSopPlan(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSopForm(w, r, p, m, http.StatusOK, sopNewTyped{company: r.URL.Query().Get(ui.FieldCompany), months: sopMonths}, nil)
}

// showSopForm renders the form with status: the companies, a fresh
// idempotency key, what was sent and the API's refusal of it; for a
// person who may not start a review, the notice alone, nothing read.
func (s *Server) showSopForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t sopNewTyped, refused *ui.Refusal) {
	page := s.page(i18n.SopNewTitle, ui.SopPlansPath, p, m)
	if !m.may(permWriteSop) {
		s.render(w, r, http.StatusForbidden, ui.NewSopPlan(page, ui.SopForm{Barred: true}))
		return
	}
	f := ui.SopForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(s.companies(r.Context(), m), t.company), Months: t.months,
		Errors: t.errs, Refusal: refused}
	s.render(w, r, status, ui.NewSopPlan(page, f))
}

// createSopPlan starts the review: done, the person goes to the new
// version's page, which says so; refused (no material planned, a review
// started at the same moment), the form says why with what was typed.
func (s *Server) createSopPlan(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.SopPlansPath, i18n.SopBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := sopNewTyped{company: r.PostForm.Get(ui.FieldCompany), months: strings.TrimSpace(r.PostForm.Get(ui.FieldSopMonths)), errs: map[string]i18n.Key{}}
	company, err := uuid.Parse(t.company)
	if err != nil {
		t.errs[ui.FieldCompany] = i18n.SopCompanyNeeded
	}
	months, err := strconv.ParseInt(t.months, 10, 32)
	if err != nil || months < 1 || months > 12 {
		t.errs[ui.FieldSopMonths] = i18n.SopMonthsInvalid
	}
	if !m.may(permWriteSop) || len(t.errs) > 0 {
		// Barred, the form answers 403 and calls nothing.
		s.showSopForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateSopPlan(r.Context(), &gen.SopPlanCreate{LegalEntityID: company, Months: gen.NewOptInt32(int32(months))},
		gen.CreateSopPlanParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SopPlanHeaders); ok {
		http.Redirect(w, r, sopPlanPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSopPlan", res, err); show {
		s.showSopForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.SopProblems, i18n.SopCreateRefusedTitle, prob, m))
	}
}

// sopEditTyped is what the consensus form sent: the version it was sent
// at, each line's consensus as typed by the line's key, and what is wrong
// with each and with the lines as a whole. A nil typed is a form not
// sent: the lines hold the version's consensus.
type sopEditTyped struct {
	etag   string
	typed  map[string]string
	errs   map[string]i18n.Key
	linesE i18n.Key
}

// sopPlanEdit is the form that changes a draft's consensus.
func (s *Server) sopPlanEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permWriteSop) {
		s.sopEditBarred(w, r, p, m, id)
		return
	}
	v, tag, ok := s.readSopPlan(w, r, p, m, id)
	if !ok {
		return
	}
	s.showSopEdit(w, r, p, m, id, v, http.StatusOK, sopEditTyped{etag: tag}, nil)
}

// sopEditBarred is the consensus form's page for a person who may not
// change plans: the notice, nothing read, 403.
func (s *Server) sopEditBarred(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) {
	s.render(w, r, http.StatusForbidden, ui.EditSopPlan(s.page(i18n.SopEditTitle, ui.SopPlansPath, p, m),
		ui.SopEditForm{Barred: true, Back: sopPlanPath(id)}))
}

// showSopEdit renders the form of the version with status: its lines as
// typed (or as the version has them), a fresh idempotency key, the ETag
// the form is sent at, and the API's refusal; a version that is no draft
// says it changes no more, and offers no form.
func (s *Server) showSopEdit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, v gen.SopPlan, status int, t sopEditTyped,
	refused *ui.Refusal) {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := ui.SopEditForm{Back: sopPlanPath(id), Company: v.CompanyCode, Number: v.Number, Status: labelOf(sopStatuses, v.Status), CSRF: p.CSRF,
		ETag: t.etag, Key: uuid.NewString(), Error: t.linesE, Refusal: refused, Closed: v.Status != "draft"}
	for _, l := range v.Lines {
		line := ui.SopEditLine{Key: l.Key, Group: l.MaterialGroup, Unit: l.Unit, Month: l.Month, Forecast: loc.Decimal(l.Forecast.Value),
			Value: loc.AmountInput(l.Consensus.Value), Error: t.errs[l.Key]}
		if typed, ok := t.typed[l.Key]; ok {
			line.Value = typed
		}
		f.Lines = append(f.Lines, line)
	}
	s.render(w, r, status, ui.EditSopPlan(s.page(i18n.SopEditTitle, ui.SopPlansPath, p, m), f))
}

// sopPlanUpdate saves the consensus of the lines changed at the version
// the form was read at: done, the version's page says so; a quantity that
// is not one, or no line changed, is refused before the API is asked;
// refused by the API, the form says why with what was typed, or, when
// someone changed the version meanwhile, with the version as it is now.
func (s *Server) sopPlanUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, sopPlanPath(id), i18n.SopEditBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permWriteSop) {
		s.sopEditBarred(w, r, p, m, id)
		return
	}
	v, tag, ok := s.readSopPlan(w, r, p, m, id)
	if !ok {
		return
	}
	if v.Status != "draft" {
		s.showSopEdit(w, r, p, m, id, v, http.StatusConflict, sopEditTyped{etag: tag}, nil)
		return
	}
	t, consensus := sopConsensus(r, v.Lines, ifMatch)
	if len(t.errs) > 0 || t.linesE != "" {
		s.showSopEdit(w, r, p, m, id, v, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.UpdateSopPlan(r.Context(), &gen.SopPlanUpdate{Consensus: consensus}, gen.UpdateSopPlanParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.GetSopPlanOKHeaders); ok {
		http.Redirect(w, r, sopPlanPath(id)+"?done=updated", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateSopPlan", res, err)
	if !show {
		return
	}
	if prob.Code == "request.version_mismatch" {
		t = sopEditTyped{etag: tag} // the version as it is now, to check and change again
	}
	s.showSopEdit(w, r, p, m, id, v, int(prob.Status), t, explainIn(i18n.SopProblems, i18n.SopEditRefusedTitle, prob, m))
}

// sopConsensus reads the form's lines against the version's: each line's
// consensus as typed, what is wrong with it (not a quantity of zero or
// more in the API's shape), and the consensus of the lines whose typed
// value differs from the version's, as the API takes them; none changed
// is said of the lines as a whole.
func sopConsensus(r *http.Request, lines []gen.SopPlanLine, etag string) (sopEditTyped, gen.SopPlanUpdateConsensus) {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	t := sopEditTyped{etag: etag, typed: map[string]string{}, errs: map[string]i18n.Key{}}
	consensus := gen.SopPlanUpdateConsensus{}
	for _, l := range lines {
		typed := r.PostForm.Get(ui.FieldSopConsensus + l.Key)
		t.typed[l.Key] = typed
		q, ok := loc.Quantity(typed)
		switch {
		case !ok || strings.HasPrefix(q, "-"):
			t.errs[l.Key] = i18n.SopQuantityInvalid
		case q != l.Consensus.Value:
			consensus[l.Key] = q
		}
	}
	if len(t.errs) == 0 && len(consensus) == 0 {
		t.linesE = i18n.SopNothingChanged
	}
	return t, consensus
}
