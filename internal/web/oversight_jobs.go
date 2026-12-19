package web

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The background jobs (ADR-0012): the tenant's long-running operations,
// newest first, by status and kind, and a job's page. While a job is
// still to finish its page asks for its status again (part=status, htmx
// every two seconds): an answer while it still runs is 204, which htmx
// leaves in place and a screen reader does not read out again; once it has
// ended, the browser loads the page again (HX-Redirect), which shows what
// the job left: a check of the audit chain's verdict, any other result as
// the API wrote it, or the problem that failed it. Without script the page
// has a link to itself.
//
// A person who may cancel operations cancels a job that is still to
// finish at its version read when the cancellation is sent, since that
// moves with the job's progress (as a payment run's progress does): the
// person asked to cancel this job, whatever it has done since. The API
// refuses a job that has ended meanwhile, and one of a kind another
// operation cancels (an agent's run), with why.

// oversightJobList is the jobs' list.
func (s *Server) oversightJobList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	asked, kind := q.Get(ui.FieldStatus), q.Get(ui.FieldOversightKind)
	l := ui.OversightJobList{Tabs: statusTabsOf(ui.OversightJobsFor, q, oversightJobViews, operationStatuses, i18n.OversightTabAll),
		Status: asked, Kind: kind, Invalid: !slices.Contains(oversightJobViews, asked)}
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		params := gen.ListOperationsParams{PageSize: gen.NewOptInt32(oversightPageSize)}
		setString(&params.Status, asked)
		setString(&params.Kind, kind)
		setString(&params.PageToken, q.Get(ui.FieldPage))
		res, err := s.API.ListOperations(r.Context(), params)
		page, isPage := res.(*gen.OperationPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listOperations", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.OversightProblems, i18n.OversightJobsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = s.oversightJobRows(r, p, page.Items), nextList(ui.OversightJobsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.OversightJobs(s.page(i18n.OversightJobsTitle, ui.OversightJobsPath, p, m), l))
}

// oversightJobRows are a page of jobs as the list shows them, who started
// each by name, read once for the page.
func (s *Server) oversightJobRows(r *http.Request, p *person, items []gen.Operation) []ui.OversightJobRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, op := range items {
		ids = append(ids, op.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.OversightJobRow, 0, len(items))
	for _, op := range items {
		out = append(out, ui.OversightJobRow{Path: ui.OversightJobPath(op.ID.String()), Kind: labelOf(oversightKinds, op.Kind),
			Status: labelOf(operationStatuses, op.Status), Done: op.Progress.Done, Total: oversightTotal(op), By: names[op.CreatedBy],
			Started: op.CreatedAt})
	}
	return out
}

// oversightTotal is a job's total units of work, nil while it does not
// know them.
func oversightTotal(op gen.Operation) *int64 {
	if total, ok := op.Progress.Total.Get(); ok {
		return &total
	}
	return nil
}

// oversightJobDocument is a job's page; asked for its status alone by its
// waiting page, the answer htmx takes.
func (s *Server) oversightJobDocument(w http.ResponseWriter, r *http.Request, p *person) {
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
	s.showOversightJob(w, r, p, m, id, http.StatusOK, nil)
}

// oversightJobRead is how a job's page answers its read refused.
var oversightJobRead = docRead{op: "getOperation", list: ui.OversightJobsPath, title: i18n.OversightJobTitle, heading: i18n.OversightJobRefused,
	back: i18n.OversightJobsBack}

// showOversightJob reads the job and renders its page with status and
// the refusal of what was just asked; asked for its status alone, the
// poll's answer.
func (s *Server) showOversightJob(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	res, err := s.API.GetOperation(r.Context(), gen.GetOperationParams{ID: id})
	got, ok := res.(*gen.GetOperationOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.OversightProblems, oversightJobRead, res, err)
		return
	}
	d := s.oversightJobOf(r, p, m, got.Response)
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.OversightPart) == ui.OversightPartStatus {
		s.oversightPollAnswer(w, r, d.Running, ui.OversightJobPath(d.ID), ui.OversightJobStatus(d))
		return
	}
	d.Notice, d.Refusal = oversightDone[r.URL.Query().Get("done")], refused
	s.render(w, r, status, ui.OversightJob(s.page(i18n.OversightJobTitle, ui.OversightJobsPath, p, m), d))
}

// oversightJobOf is the job as its page shows it: who started it and who
// changed it last by name, what it left, and its cancellation while it
// is still to finish, for a person who may cancel operations.
func (s *Server) oversightJobOf(r *http.Request, p *person, m me, op gen.Operation) ui.OversightJobPage {
	names := s.names(r.Context(), p, []uuid.UUID{op.CreatedBy, op.UpdatedBy})
	d := ui.OversightJobPage{ID: op.ID.String(), Resource: op.Resource.Or(""), Kind: labelOf(oversightKinds, op.Kind),
		Status: labelOf(operationStatuses, op.Status), State: op.Status, Running: running(op), Done: op.Progress.Done, Total: oversightTotal(op),
		By: names[op.CreatedBy], UpdatedBy: names[op.UpdatedBy], Started: op.CreatedAt, Updated: op.UpdatedAt}
	if prob, ok := op.Error.Get(); ok {
		d.Error = explainIn(i18n.OversightProblems, i18n.OversightJobFailed, prob, m)
		d.Error.ID = "oversight-job-error"
	}
	if result, ok := op.Result.Get(); ok {
		d.Chain, d.Result = oversightResultOf(op.Kind, result)
	}
	if d.Running && m.may(permCancelOperations) {
		d.Cancel = &ui.OversightAction{Action: ui.OversightJobCancelPath(d.ID), CSRF: p.CSRF, Key: uuid.NewString()}
	}
	if op.Kind == "audit.verify" && m.may(permOversightExport) {
		d.Exports = ui.OversightExportsPath
	}
	return d
}

// oversightResultOf is what a job left: a check of the audit chain's
// verdict (AuditVerify's description names its members), or, for any
// other kind or a check's result of another shape, its members by name
// as the API wrote them.
func oversightResultOf(kind string, result gen.OperationResult) (*ui.OversightChain, []ui.OversightResult) {
	if kind == "audit.verify" {
		if c, ok := oversightChainOf(result); ok {
			return c, nil
		}
	}
	out := make([]ui.OversightResult, 0, len(result))
	for _, name := range slices.Sorted(maps.Keys(result)) {
		out = append(out, ui.OversightResult{Name: name, Value: string(result[name])})
	}
	return nil, out
}

// oversightChainOf is a check's verdict; ok is false when a member it
// needs is missing or not of its type.
func oversightChainOf(result gen.OperationResult) (*ui.OversightChain, bool) {
	var c ui.OversightChain
	for name, into := range map[string]any{"verified": &c.Verified, "last_seq": &c.LastSeq, "checked": &c.Checked, "anchors_checked": &c.Anchors} {
		if json.Unmarshal(result[name], into) != nil {
			return nil, false
		}
	}
	if raw, broken := result["first_broken_seq"]; broken {
		var seq int64
		if json.Unmarshal(raw, &seq) != nil {
			return nil, false
		}
		c.FirstBroken = &seq
	}
	return &c, true
}

// oversightPollAnswer answers a waiting page's ask for its status: 204
// while it still waits, so nothing is put in place or read out again;
// once it has ended, its page is loaded again to show what it left.
func (s *Server) oversightPollAnswer(w http.ResponseWriter, r *http.Request, waiting bool, page string, status templ.Component) {
	if waiting {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", page)
	s.render(w, r, http.StatusOK, status)
}

// oversightJobCancel cancels the job (cancelOperation) at its version
// read now: done, its page says so; refused, the page is drawn as the job
// now stands, with why.
func (s *Server) oversightJobCancel(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, ui.OversightJobPath(id.String()), i18n.OversightJobsBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetOperation(r.Context(), gen.GetOperationParams{ID: id})
	got, ok := res.(*gen.GetOperationOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.OversightProblems, oversightJobRead, res, err)
		return
	}
	cres, err := s.API.CancelOperation(r.Context(), gen.CancelOperationParams{ID: id, IfMatch: got.ETag.Or(etag.Format(got.Response.Version)),
		IdempotencyKey: key})
	if _, done := cres.(*gen.CancelOperationOKHeaders); done {
		http.Redirect(w, r, ui.OversightJobPath(id.String())+"?done=cancelled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "cancelOperation", cres, err); show {
		s.showOversightJob(w, r, p, m, id, int(prob.Status), explainIn(i18n.OversightProblems, i18n.OversightCancelRefused, prob, m))
	}
}
