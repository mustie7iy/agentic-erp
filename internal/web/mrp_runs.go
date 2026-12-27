package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The planning runs (lane mrp; ADR-0084 §3): their list, the form that
// starts one of a plant (startMrpRun, an Operation whose resource is the
// run), and a run's page with what it counted and proposed per material,
// each proposed requisition linked to its page (Purchasing's). While a
// run is queued its page asks for its status again (part=status, htmx
// every two seconds): an answer while it still waits is 204, which htmx
// leaves in place and a screen reader does not read out again; once it
// has ended, the browser loads the page again (HX-Redirect), which shows
// what the run left. Without script the page has a link to itself.

// mrpRunErrors are the problems that fail a run (MrpRunError) in the
// person's words. They are not the API's answers to a call, so they are
// no problem map of the catalog: a code they do not name is shown by the
// API's own detail.
var mrpRunErrors = map[string]i18n.Key{"mrp.run_cancelled": i18n.MrpRunErrorCancelled, "mrp.unit_not_convertible": i18n.MrpRunErrorUnit,
	"mrp.too_many_lots": i18n.MrpRunErrorLots, "identity.principal_blocked": i18n.MrpRunErrorBlocked,
	"procurement.account_not_postable": i18n.MrpRunErrorAccount, "config.no_number_range": i18n.MrpRunErrorNumbers,
	"config.number_range_exhausted": i18n.MrpRunErrorNumbers}

// mrpRunRows are runs in a list, each with who started it by name.
func (s *Server) mrpRunRows(ctx context.Context, p *person, items []gen.MrpRun) []ui.MrpRunRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.CreatedBy)
	}
	names := s.names(ctx, p, ids)
	out := make([]ui.MrpRunRow, 0, len(items))
	for _, it := range items {
		out = append(out, ui.MrpRunRow{Path: mrpRunPath(it.ID), Plant: it.PlantCode + " " + it.PlantName, Company: it.CompanyCode,
			Status: labelOf(mrpStatuses, it.Status), RunDate: optionalDay(it.RunDate), Planned: optionalInt32(it.MaterialsPlanned),
			Proposed: optionalInt32(it.ProposalsCreated), Started: it.CreatedAt, By: names[it.CreatedBy]})
	}
	return out
}

// mrpRunStatusTabs are the list's statuses, each keeping the plant and
// starting at its first page.
func mrpRunStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(mrpRunTabs))
	for _, st := range mrpRunTabs {
		k := mrpStatuses[st]
		if st == "" {
			k = i18n.MrpRunsAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.PlanningRunsFor(with(with(q, ui.FieldStatus, st), ui.FieldPage, "")),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// mrpRunList is the planning runs' list: every run the person may see,
// or a plant's, the latest first, by status.
func (s *Server) mrpRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MrpRunList{Tabs: mrpRunStatusTabs(q), Status: q.Get(ui.FieldStatus), Plants: s.plantOptions(ctx, m, q.Get(ui.FieldPlant))}
	if m.may(permMrpRunStart) {
		l.New = ui.NewPlanningRunFor(q.Get(ui.FieldPlant))
	}
	params := gen.ListMrpRunsParams{PageSize: gen.NewOptInt32(mrpPageSize), OrderBy: gen.NewOptString("created_at desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	status, valid := http.StatusOK, false
	if params.PlantID, valid = idParam(q.Get(ui.FieldPlant)); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListMrpRuns(ctx, params)
		page, isPage := res.(*gen.MrpRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listMrpRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MrpProblems, i18n.MrpRunsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = s.mrpRunRows(ctx, p, page.Items)
			l.More = nextList(ui.PlanningRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.MrpRuns(s.page(i18n.MrpRunsTitle, ui.PlanningRunsPath, p, m), l))
}

// mrpRunDoc is a planning run's page; asked for its status alone by the
// queued page, the answer htmx takes.
func (s *Server) mrpRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetMrpRun(r.Context(), gen.GetMrpRunParams{ID: id})
	got, ok := res.(*gen.MrpRunHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getMrpRun", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.MrpRunTitle, ui.PlanningRunsPath, p, m), i18n.MrpRunRefusedTitle,
				ui.PlanningRunsPath, i18n.MrpRunsTitle, *explainIn(i18n.MrpProblems, i18n.MrpRunRefusedTitle, prob, m)))
		}
		return
	}
	run := got.Response
	d := s.mrpRunOf(r.Context(), p, m, run)
	d.Done = mrpDone[r.URL.Query().Get("done")]
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.MrpPart) == ui.MrpPartStatus {
		s.mrpPollAnswer(w, r, d)
		return
	}
	s.render(w, r, http.StatusOK, ui.MrpRun(s.page(i18n.MrpRunTitle, ui.PlanningRunsPath, p, m), d))
}

// mrpPollAnswer answers the queued page's ask for the run's status: 204
// while it still waits, so nothing is put in place or read out again;
// once it has ended, its page is loaded again to show what it left.
func (s *Server) mrpPollAnswer(w http.ResponseWriter, r *http.Request, d ui.MrpRunDoc) {
	if d.Queued {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", ui.PlanningRunPath(d.ID))
	s.render(w, r, http.StatusOK, ui.MrpRunStatus(d))
}

// mrpRunOf is the run as its page shows it: who started it by name, its
// lines with their requisitions linked for a person who may read
// requisitions, its rescheduling proposals (mrp_resched.go), and the
// problem that failed it in the person's words.
func (s *Server) mrpRunOf(ctx context.Context, p *person, m me, run gen.MrpRun) ui.MrpRunDoc {
	d := ui.MrpRunDoc{ID: run.ID.String(), Plant: run.PlantCode + " " + run.PlantName, Company: run.CompanyCode, Status: labelOf(mrpStatuses, run.Status),
		Queued: run.Status == "queued", RunDate: optionalDay(run.RunDate), Planned: optionalInt32(run.MaterialsPlanned),
		Proposed: optionalInt32(run.ProposalsCreated), Replacements: optionalInt32(run.ProposalsReplaced), SopDemand: run.SopPlanDemand,
		SopPlan: optionalInt32(run.SopPlanNumber), Started: run.CreatedAt, By: s.names(ctx, p, []uuid.UUID{run.CreatedBy})[run.CreatedBy]}
	if e, ok := run.Error.Get(); ok {
		d.Error = &ui.Refusal{ID: "mrp-run-error", Title: i18n.MrpRunErrorTitle, Message: mrpRunErrors[e.Code], Fallback: e.Detail, Code: e.Code}
	}
	reqs := m.may(permReadRequisitions)
	requisition := func(id uuid.UUID) string {
		if !reqs {
			return ""
		}
		return requisitionPath(id)
	}
	for _, l := range run.Lines {
		line := ui.MrpRunLine{Material: l.MaterialNumber, Description: l.MaterialDescription, Unit: l.Proposed.Unit, Reorder: l.ReorderPoint.Value,
			Demand: l.Demand.Value, Stock: l.Stock.Value, Receipts: l.Receipts.Value, Shortage: l.Shortage.Value, Proposed: l.Proposed.Value,
			LotSize: labelOf(mrpLots, l.LotSize), Lots: optionalInt32(l.Lots), OrderBy: optionalDay(l.OrderBy),
			PushOut: optionalInt32(l.PushOutToleranceDays), Requisition: l.RequisitionNumber.Or("")}
		if id, ok := l.RequisitionID.Get(); ok {
			line.RequisitionPath = requisition(id)
		}
		d.Lines = append(d.Lines, line)
	}
	d.Reschedules = mrpReschedules(m, run.Lines)
	for _, x := range run.Replaced {
		d.Replaced = append(d.Replaced, ui.MrpReplaced{Requisition: x.RequisitionNumber, Path: requisition(x.RequisitionID), Material: x.MaterialNumber})
	}
	return d
}

// mrpRunBarred answers a person who may not start runs with no form, and
// says so; it reports whether it did. Nothing but the person is read.
func (s *Server) mrpRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permMrpRunStart) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.MrpRunFormPage(s.page(i18n.MrpRunNewTitle, ui.PlanningRunsPath, p, m), ui.MrpRunForm{Barred: true}))
	return true
}

// mrpRunNew is the form that starts a run, of the plant the address
// names (a plan's page links to it so).
func (s *Server) mrpRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpRunBarred(w, r, p, m) {
		return
	}
	s.showMrpRunForm(w, r, p, m, http.StatusOK, ui.MrpRunForm{}, r.URL.Query().Get(ui.FieldPlant))
}

// showMrpRunForm renders the run's form with status, the plant chosen
// and a fresh idempotency key.
func (s *Server) showMrpRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.MrpRunForm, plant string) {
	f.CSRF, f.Key, f.Plants = p.CSRF, uuid.NewString(), s.plantOptions(r.Context(), m, plant)
	s.render(w, r, status, ui.MrpRunFormPage(s.page(i18n.MrpRunNewTitle, ui.PlanningRunsPath, p, m), f))
}

// mrpRunStart starts a run of the plant chosen (startMrpRun): started,
// the person goes to the run's page, which says so and shows it queued
// until it has ended; refused (a run of the plant already queued, a
// plant not active), the form says why with what was chosen.
func (s *Server) mrpRunStart(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewPlanningRunPath, i18n.MrpRunsTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpRunBarred(w, r, p, m) {
		return
	}
	chosen := r.PostForm.Get(ui.FieldPlant)
	f := ui.MrpRunForm{SopDemand: r.PostForm.Get(ui.FieldMrpSopDemand) != ""}
	plant, err := uuid.Parse(chosen)
	if err != nil {
		f.PlantError = i18n.MrpPlantNeeded
		s.showMrpRunForm(w, r, p, m, http.StatusUnprocessableEntity, f, chosen)
		return
	}
	res, err := s.API.StartMrpRun(r.Context(), &gen.MrpRunStart{PlantID: plant, SopPlanDemand: gen.NewOptBool(f.SopDemand)},
		gen.StartMrpRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, mrpStarted(got.Response), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "startMrpRun", res, err); show {
		f.Refusal = explainIn(i18n.MrpProblems, i18n.MrpRunStartRefusedTitle, prob, m)
		s.showMrpRunForm(w, r, p, m, int(prob.Status), f, chosen)
	}
}

// mrpStarted is where a started run is shown: its page, by the
// Operation's resource (/v1/mrp-runs/{id}); the runs' list should the
// resource name none.
func mrpStarted(op gen.Operation) string {
	id, err := uuid.Parse(strings.TrimPrefix(op.Resource.Value, "/v1/mrp-runs/"))
	if err != nil {
		return ui.PlanningRunsPath
	}
	return mrpRunPath(id) + "?done=started"
}
