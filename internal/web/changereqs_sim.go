package web

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A simulation's progress (getOperation, platform.operation.read): a
// change request's simulation runs as an operation of its own
// (config.simulate, ADR-0012), whose resource is itself, so the page is
// the request's and names the operation. While it is queued or running
// the page asks for its status every two seconds (htmx, a live region),
// answered 204 while nothing changed; once it has stopped, the page is
// loaded again (HX-Redirect) and shows its outcome: a draft's preview,
// passed or not with its summary (the operation's result; nothing is
// recorded), or, for a request awaiting evidence, that the evidence is on
// the request's page; a failed one says the problem in the person's
// words. The request is read for its number; with getCurrentPrincipal
// three calls.

// changeReqSimKind is the operation kind of a simulation; an operation
// of another kind is not this page's.
const changeReqSimKind = "config.simulate"

// changeReqOpStatuses are the words of an operation's status.
var changeReqOpStatuses = map[string]i18n.Key{"queued": i18n.ChangeReqOpQueued, "running": i18n.ChangeReqOpRunning,
	"succeeded": i18n.ChangeReqOpSucceeded, "failed": i18n.ChangeReqOpFailed, "cancelled": i18n.ChangeReqOpCancelled}

// changeReqSimulation is a simulation's page, or its status alone when
// the page asks for it.
func (s *Server) changeReqSimulation(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.changeReqID(w, r)
	if !ok {
		return
	}
	operation, err := uuid.Parse(r.PathValue("operation"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	c, _, ok := s.readChangeReq(w, r, p, m, id)
	if !ok {
		return
	}
	v := ui.ChangeReqSimulation{ID: id.String(), Number: c.Number, Operation: operation.String()}
	status := http.StatusOK
	res, err := s.API.GetOperation(r.Context(), gen.GetOperationParams{ID: operation})
	got, ok := res.(*gen.GetOperationOKHeaders)
	switch {
	case !ok:
		prob, show := s.refusal(w, r, p, "getOperation", res, err)
		if !show {
			return
		}
		v.Refusal, status = explainIn(i18n.ChangeReqProblems, i18n.ChangeReqSimulationRefused, prob, m), int(prob.Status)
	case got.Response.Kind != changeReqSimKind:
		s.notFound(w, r)
		return
	default:
		changeReqSimOf(&v, got.Response, m)
	}
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.FieldChangeReqPart) == ui.ChangeReqPartStatus {
		s.changeReqPollAnswer(w, r, v)
		return
	}
	s.render(w, r, status, ui.ChangeReqSimulationPage(s.page(i18n.ChangeReqSimulationTitle, ui.ChangeRequestsPath, p, m), v))
}

// changeReqSimOf is the operation as the page shows it: its status, its
// outcome and the problem that failed it.
func changeReqSimOf(v *ui.ChangeReqSimulation, op gen.Operation, m me) {
	v.Status, v.State, v.Running = labelOf(changeReqOpStatuses, op.Status), op.Status, running(op)
	if prob, ok := op.Error.Get(); ok {
		v.Error = explainIn(i18n.ChangeReqProblems, i18n.ChangeReqSimulationFailed, prob, m)
		v.Error.ID = "changereq-simulation-error"
	}
	result, ok := op.Result.Get()
	if !ok {
		return
	}
	var draft string
	// A result of another shape is read as no preview: the request's page
	// holds what the simulation recorded.
	if json.Unmarshal(result["status"], &draft) != nil || draft != "draft" || json.Unmarshal(result["passed"], &v.Passed) != nil {
		return
	}
	v.Preview = true
	_ = json.Unmarshal(result["summary"], &v.Summary) // a preview without its summary shows none
}

// changeReqPollAnswer answers the page's ask for the simulation's status:
// 204 while it still runs, so nothing is put in place or read out again;
// once it has stopped (or cannot be read), the page is loaded again to
// show its outcome.
func (s *Server) changeReqPollAnswer(w http.ResponseWriter, r *http.Request, v ui.ChangeReqSimulation) {
	if v.Running && v.Refusal == nil {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", ui.ChangeReqSimulationPath(v.ID, v.Operation))
	s.render(w, r, http.StatusOK, ui.ChangeReqSimulationStatus(v))
}
