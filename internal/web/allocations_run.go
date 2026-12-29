package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that runs a cycle for a period (runAllocationCycle; ADR-0064 §5,
// SAP KSU5/KSV5): it posts one journal entry, dated the period's last day,
// that charges the sender's costs of the period to the receivers. So it is
// a danger form, sent with the cycle's ETag as If-Match and an idempotency
// key: a resubmitted form replays the first answer and posts nothing more.
// The fiscal year is the company's year today; both it and the period are
// chosen from the company's (ADR-0087), typed by a person who may not read
// the lists. Posted, the run's page says so; a sender without costs posts
// nothing and the cycle's page says so; refused, the form says why with
// what was typed and a fresh key. A person who may not run cycles is told
// so with 403 and nothing is read.

// allocRunMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not run cycles, the
// page that says so with 403 and no form.
func (s *Server) allocRunMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permAllocRun) {
		s.render(w, r, http.StatusForbidden, ui.AllocRunFormPage(s.page(i18n.AllocRunTitle, ui.AllocationCyclesPath, p, m), ui.AllocRunForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// allocRunNew is the form, the year the company's today.
func (s *Server) allocRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.allocRunMay(w, r, p)
	if !ok {
		return
	}
	c, tag, ok := s.readAllocCycle(w, r, p, m, id)
	if !ok {
		return
	}
	f := s.allocRunForm(r.Context(), m, c, p, tag, uuid.NewString())
	f.Values[ui.FieldYear] = s.year(r.Context(), m, c.LegalEntityID.String())
	s.render(w, r, http.StatusOK, ui.AllocRunFormPage(s.page(i18n.AllocRunTitle, ui.AllocationCyclesPath, p, m), f))
}

// allocRunForm is the form of the cycle, with its ETag and the key, and
// the fiscal years and periods of the cycle's company to choose from.
func (s *Server) allocRunForm(ctx context.Context, m me, c gen.AllocationCycle, p *person, tag, key string) ui.AllocRunForm {
	return ui.AllocRunForm{Action: ui.AllocationCycleRunPath(c.ID.String()), CSRF: p.CSRF, ETag: tag, Key: key, Cycle: c.Code,
		CyclePath: ui.AllocationCyclePath(c.ID.String()), Name: c.Name, Kind: labelOf(allocKinds, c.Kind), Sender: c.SenderCostCenterCode,
		Values: map[string]string{}, Period: s.periodPicks(ctx, m, c.LegalEntityID.String(), "", nil)}
}

// allocRunPost runs the cycle for the period typed.
func (s *Server) allocRunPost(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.AllocationCycleRunPath(id.String()), i18n.AllocBackCycles)
	if !ok {
		return
	}
	m, ok := s.allocRunMay(w, r, p)
	if !ok {
		return
	}
	c, tag, ok := s.readAllocCycle(w, r, p, m, id)
	if !ok {
		return
	}
	typed := map[string]string{ui.FieldYear: strings.TrimSpace(r.PostForm.Get(ui.FieldYear)), ui.FieldPeriod: strings.TrimSpace(r.PostForm.Get(ui.FieldPeriod))}
	period := allocPeriodOf(typed[ui.FieldYear], typed[ui.FieldPeriod])
	if period.yearErr != "" || period.periodErr != "" {
		f := s.allocRunForm(r.Context(), m, c, p, ifMatch, key)
		f.Values, f.Errors = typed, allocPeriodErrors(period)
		s.render(w, r, http.StatusUnprocessableEntity, ui.AllocRunFormPage(s.page(i18n.AllocRunTitle, ui.AllocationCyclesPath, p, m), f))
		return
	}
	res, err := s.API.RunAllocationCycle(r.Context(), &gen.AllocationCycleRun{FiscalYear: period.year, FiscalPeriod: period.period},
		gen.RunAllocationCycleParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.AllocationRunResultHeaders); ok {
		http.Redirect(w, r, allocRunDone(got.Response), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "runAllocationCycle", res, err); show {
		f := s.allocRunForm(r.Context(), m, c, p, tag, uuid.NewString())
		f.Values, f.Refusal = typed, explainIn(i18n.AllocProblems, i18n.AllocRunRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.AllocRunFormPage(s.page(i18n.AllocRunTitle, ui.AllocationCyclesPath, p, m), f))
	}
}

// allocPeriodErrors are what is wrong with a period typed, by field.
func allocPeriodErrors(p allocPeriod) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	if p.yearErr != "" {
		errs[ui.FieldYear] = ui.FormSaid{Key: p.yearErr}
	}
	if p.periodErr != "" {
		errs[ui.FieldPeriod] = ui.FormSaid{Key: p.periodErr}
	}
	return errs
}

// allocRunDone is where a run's answer leads: the run posted, or the
// cycle's page saying the period had nothing to post.
func allocRunDone(res gen.AllocationRunResult) string {
	if run, ok := res.Run.Get(); ok && res.Posted {
		return ui.AllocationRunPath(run.ID.String()) + "?done=posted"
	}
	return ui.AllocationCyclePath(res.AllocationCycleID.String()) + "?" + url.Values{"done": {"nothing"},
		ui.FieldYear: {strconv.Itoa(int(res.FiscalYear))}, ui.FieldPeriod: {strconv.Itoa(int(res.FiscalPeriod))}}.Encode()
}
