package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A risk's page (getRisk, listRiskRatings; batch 135, lane risks;
// ADR-0078 §10-§12, §15): its category and owner, its inherent and
// residual ratings, the controls that mitigate it and its ratings, the
// latest first, 25 to a page. With who the person is, three reads. For
// a person who may write risks while it is open: its change form, a new
// rating (inherent or residual, recorded with its own key: the API takes
// no If-Match on it and keeps every rating) and its closing for good
// (danger, with the reason the API records, at the version the page read
// with its own key).

// riskDone is the notice of what was just done, by the address's word.
var riskDone = map[string]i18n.Key{"created": i18n.RiskDoneCreated, "changed": i18n.RiskDoneChanged, ui.RiskRate: i18n.RiskDoneRated,
	ui.RiskClose: i18n.RiskDoneClosed}

// riskTyped is what the person sent in a decision's form that the screen
// refused before the API: the verb, the rating's kind and levels, the
// reason, what is wrong with them, and the key it was sent with (nothing
// was sent under it, so the form keeps it).
type riskTyped struct {
	verb, kind, likelihood, impact, text, key string
	likelihoodErr, impactErr, textErr         i18n.Key
}

// riskDoc is a risk's page.
func (s *Server) riskDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRisk(w, r, p, m, id, http.StatusOK, riskTyped{}, nil)
}

// riskRead is how a risk's read is answered when the API gives none.
var riskRead = docRead{op: "getRisk", list: ui.RisksPath, title: i18n.RiskOne, heading: i18n.RiskDocRefused, back: i18n.RiskBack}

// readRisk reads the risk and its ETag. ok is false when the answer is
// already written: not found, or the refusal on a page of its own with
// the way back to the register.
func (s *Server) readRisk(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Risk, string, bool) {
	res, err := s.API.GetRisk(r.Context(), gen.GetRiskParams{ID: id})
	return readTagged(s, w, r, p, m, riskRead, res, err, func(got *gen.GetRiskOKHeaders) (gen.Risk, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// showRisk reads the risk and renders its page with status: its
// decisions fresh (the risk's current ETag, a new idempotency key unless
// the screen refused what was sent) holding what the person typed, and
// the API's refusal of what they asked.
func (s *Server) showRisk(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t riskTyped, refused *ui.Refusal) {
	k, tag, ok := s.readRisk(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	rp := ui.RiskPage{Title: k.Title, Category: k.Category, Owner: k.OwnerName, Status: labelOf(riskStatuses, k.Status), Inherent: riskInherent(k),
		Residual: riskResidual(k), CloseReason: k.CloseReason.Or(""), ClosedBy: k.ClosedByName.Or(""), ClosedAt: k.ClosedAt.Or(time.Time{}),
		UpdatedAt: k.UpdatedAt, Done: riskDone[q.Get("done")], Refusal: refused}
	for _, c := range k.Controls {
		rp.Controls = append(rp.Controls, ui.RiskControlRow{Code: c.Code, Status: labelOf(riskControlStatuses, c.Status)})
	}
	s.riskRatingRows(r, id, q.Get(ui.FieldRiskRatings), &rp)
	if m.may(permRiskWrite) && k.Status == "open" {
		rp.Edit = ui.RiskPart(id.String(), ui.RiskEdit)
		rp.Rate, rp.Close = riskForms(id, p, tag, t)
	}
	s.render(w, r, status, ui.Risk(s.page(i18n.RiskOne, ui.RisksPath, p, m), rp))
}

// riskRatingRows reads a page of the risk's ratings into its page, the
// page after token's when the address names one; unread, the page says
// so (logged).
func (s *Server) riskRatingRows(r *http.Request, id uuid.UUID, token string, rp *ui.RiskPage) {
	ctx := r.Context()
	res, err := s.API.ListRiskRatings(ctx, gen.ListRiskRatingsParams{ID: id, PageSize: gen.NewOptInt32(riskPageSize), PageToken: optional(token)})
	page, ok := res.(*gen.RiskRatingPage)
	if !ok {
		s.warnUnread(ctx, "web: a risk's ratings could not be read", "listRiskRatings", res, err)
		rp.RatingsUnread = true
		return
	}
	for _, g := range page.Items {
		rp.Ratings = append(rp.Ratings, ui.RiskRatingRow{Kind: labelOf(riskKinds, g.Kind), RiskScore: ui.RiskScore{Likelihood: g.Likelihood,
			Impact: g.Impact, Score: g.Score, By: g.RatedByName, At: g.RatedAt}})
	}
	if next, more := page.NextPageToken.Get(); more {
		rp.RatingsMore = ui.RiskPath(id.String()) + "?" + url.Values{ui.FieldRiskRatings: {next}}.Encode()
	}
}

// riskForms are a risk's decisions, fresh at the ETag with their own
// keys, holding what was typed in the one the screen refused (and its
// key, under which nothing was sent).
func riskForms(id uuid.UUID, p *person, tag string, t riskTyped) (*ui.RiskRateForm, *ui.RiskCloseForm) {
	rate := &ui.RiskRateForm{Action: ui.RiskPart(id.String(), ui.RiskRate), CSRF: p.CSRF, Key: uuid.NewString()}
	closing := &ui.RiskCloseForm{Action: ui.RiskPart(id.String(), ui.RiskClose), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	switch t.verb {
	case ui.RiskRate:
		rate.Kind, rate.Likelihood, rate.Impact, rate.Key = t.kind, t.likelihood, t.impact, keptOrNew(t.key)
		rate.LikelihoodError, rate.ImpactError = t.likelihoodErr, t.impactErr
	case ui.RiskClose:
		closing.Text, closing.TextError, closing.Key = t.text, t.textErr, keptOrNew(t.key)
	}
	return rate, closing
}

// riskLevel is a likelihood or an impact as chosen: 1 to 5, or what is
// wrong with it.
func riskLevel(v string, needed i18n.Key) (int32, i18n.Key) {
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 || n > 5 {
		return 0, needed
	}
	return int32(n), ""
}

// riskRate records a new rating of the risk with the form's own key:
// done, the risk's page says so; a level not chosen, the page says so
// with the key kept; refused, the page is drawn again fresh with the
// refusal.
func (s *Server) riskRate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, riskPath(id), i18n.RiskBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := riskTyped{verb: ui.RiskRate, kind: r.PostForm.Get(ui.FieldRiskKind), likelihood: r.PostForm.Get(ui.FieldRiskLikelihood),
		impact: r.PostForm.Get(ui.FieldRiskImpact)}
	body := gen.RiskRatingCreate{Kind: optional(t.kind)}
	body.Likelihood, t.likelihoodErr = riskLevel(t.likelihood, i18n.RiskLikelihoodNeeded)
	body.Impact, t.impactErr = riskLevel(t.impact, i18n.RiskImpactNeeded)
	if t.likelihoodErr != "" || t.impactErr != "" {
		t.key = key
		s.showRisk(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateRiskRating(r.Context(), &body, gen.CreateRiskRatingParams{ID: id, IdempotencyKey: key})
	if _, done := res.(*gen.RiskRatingHeaders); done {
		http.Redirect(w, r, riskPath(id)+"?done="+ui.RiskRate, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createRiskRating", res, err); show {
		t.key = ""
		s.showRisk(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.RiskProblems, i18n.RiskDecisionRefused, prob, m))
	}
}

// riskClose closes the risk for good at the version the page read, with
// the reason and the form's own key: done, the risk's page says so;
// without its reason, the page says so with the key kept; refused, the
// page is drawn again fresh with the refusal.
func (s *Server) riskClose(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, riskPath(id), i18n.RiskBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := riskTyped{verb: ui.RiskClose, text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment))}
	if t.textErr = riskReasonError(t.text); t.textErr != "" {
		t.key = key
		s.showRisk(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CloseRisk(r.Context(), &gen.RiskClose{Reason: t.text}, gen.CloseRiskParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateRiskOKHeaders); done {
		http.Redirect(w, r, riskPath(id)+"?done="+ui.RiskClose, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "closeRisk", res, err); show {
		s.showRisk(w, r, p, m, id, int(prob.Status), riskTyped{verb: ui.RiskClose, text: t.text},
			explainIn(i18n.RiskProblems, i18n.RiskDecisionRefused, prob, m))
	}
}

// riskReasonError is what is wrong with a closing's reason: it is
// needed, and the API keeps at most 1,000 characters of it.
func riskReasonError(text string) i18n.Key {
	switch {
	case text == "":
		return i18n.ActionReasonNeeded
	case len([]rune(text)) > maxRiskReason:
		return i18n.RiskReasonTooLong
	}
	return ""
}

// maxRiskReason is the most characters a closing's reason has
// (RiskClose.reason's maxLength).
const maxRiskReason = 1000
