package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An S&OP plan version's page (getSopPlan, ADR-0084 As built S2n): its
// company, day and horizon, where it stands, who fixed it and its
// approval request, its lines as the API counted them, and a draft's two
// decisions for a person who may change plans: submitting it for approval
// (submitSopPlan; where the company's plans need none it is fixed at once)
// and fixing it without one (fixSopPlan; refused where they need one).
// Each is a real form with the version's ETag as If-Match and its own
// idempotency key; done, the page says so; refused, it is read again and
// rendered with the refusal. Which status takes which decision is the
// API's rule; the page offers them by the status it read (advisory,
// ADR-0052 §7).

// sopDone is the notice of what was just done to a version.
var sopDone = map[string]i18n.Key{"created": i18n.SopDoneCreated, "updated": i18n.SopDoneUpdated, "submitted": i18n.SopDoneSubmitted,
	"fixed": i18n.SopDoneFixed}

// sopRefusedTitles are the titles of a decision's refusal.
var sopRefusedTitles = map[string]i18n.Key{ui.SopFix: i18n.SopFixRefusedTitle, ui.SopSubmit: i18n.SopSubmitRefusedTitle}

// sopPlanDoc is a version's page.
func (s *Server) sopPlanDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSopPlan(w, r, p, m, id, http.StatusOK, nil)
}

// readSopPlan reads the version with its ETag; ok is false when the answer
// is already written: not found, or the refusal on a page of its own.
func (s *Server) readSopPlan(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.SopPlan, string, bool) {
	res, err := s.API.GetSopPlan(r.Context(), gen.GetSopPlanParams{ID: id})
	return readTagged(s, w, r, p, m, sopPlanRead, res, err, func(got *gen.GetSopPlanOKHeaders) (gen.SopPlan, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// sopPlanRead is how a version's page answers its read refused.
var sopPlanRead = docRead{op: "getSopPlan", list: ui.SopPlansPath, title: i18n.SopDocTitle, heading: i18n.SopDocRefusedTitle, back: i18n.SopBack}

// showSopPlan reads the version and renders its page with status: its
// forms fresh (the version's current ETag, new idempotency keys) and the
// API's refusal of what was asked.
func (s *Server) showSopPlan(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	v, tag, ok := s.readSopPlan(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	sp := ui.SopPlanPage{Company: codeName(v.CompanyCode, s.companies(ctx, m)[v.LegalEntityID]), Number: v.Number, Status: labelOf(sopStatuses, v.Status),
		Next: sopNext[v.Status], AsOf: v.AsOf, First: v.FirstDay, Last: v.LastDay, Months: v.Months, FixedAt: instantOf(v.FixedAt), Lines: sopLines(v.Lines),
		Done: sopDone[r.URL.Query().Get("done")], Refusal: refused, Audit: auditLink(m, v.ID)}
	if by, ok := v.FixedBy.Get(); ok {
		name := s.names(ctx, p, []uuid.UUID{by})[by]
		sp.FixedBy = &name
	}
	if req, ok := v.ApprovalRequestID.Get(); ok && m.may(permReadApprovals) {
		sp.Approval = ui.ApprovalsPath + "/" + req.String()
	}
	switch {
	case v.Status != "draft":
	case !m.may(permWriteSop):
		sp.Why = i18n.SopNotYours
	default:
		action := func(verb string) *ui.SopAction {
			return &ui.SopAction{Action: ui.SopPlanActionPath(id.String(), verb), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		}
		sp.Edit, sp.Submit, sp.Fix = ui.SopPlanEditPath(id.String()), action(ui.SopSubmit), action(ui.SopFix)
	}
	s.render(w, r, status, ui.SopPlan(s.page(i18n.SopDocTitle, ui.SopPlansPath, p, m), sp))
}

// sopLines are a version's lines as its page shows them, each quantity the
// API's decimal string in the line's unit.
func sopLines(lines []gen.SopPlanLine) []ui.SopLine {
	out := make([]ui.SopLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, ui.SopLine{Group: l.MaterialGroup, Unit: l.Unit, Month: l.Month, Materials: l.Materials, Forecast: l.Forecast.Value,
			Orders: l.Orders.Value, Opening: l.OpeningStock.Value, Purchases: l.PurchaseOrders.Value, Transports: l.StockTransports.Value,
			Proposals: l.Proposals.Value, Consensus: l.Consensus.Value, Projected: l.ProjectedStock.Value})
	}
	return out
}

// sopPlanDecide takes the decision verb on the version at the version its
// page was read at: done, the page says so (a submission the company's
// plans need no approval for says the version was fixed); refused
// (another status, approval required, a version passed), the page says
// why.
func (s *Server) sopPlanDecide(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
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
		var res any
		if verb == ui.SopFix {
			res, err = s.API.FixSopPlan(r.Context(), gen.FixSopPlanParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else {
			res, err = s.API.SubmitSopPlan(r.Context(), gen.SubmitSopPlanParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if got, ok := res.(*gen.GetSopPlanOKHeaders); ok {
			done := "submitted"
			if got.Response.Status == "fixed" {
				done = "fixed"
			}
			http.Redirect(w, r, sopPlanPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, sopVerbs[verb].ID, res, err); show {
			s.showSopPlan(w, r, p, m, id, int(prob.Status), explainIn(i18n.SopProblems, sopRefusedTitles[verb], prob, m))
		}
	}
}
