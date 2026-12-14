package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A change request's page (getChangeRequest): its facts, the differences
// its submission computed, its evidence and notes, the proposed document
// read only, and its approval request. With getCurrentPrincipal and the
// people's names three calls. Its actions are real forms posted at the
// version read with the form's own idempotency key, each offered in the
// statuses the contract allows it in: simulate a draft (a preview) or a
// request awaiting evidence; submit a draft; withdraw one not yet active,
// rejected or withdrawn (a danger, with its reason); activate an approved
// one (config.change.activate, x-agent:false, a danger: a new
// configuration version for every company). Whether the person is the
// author, and every other rule, is the API's: its refusal is said above
// the page, drawn again fresh, with the fields of the proposal it names.
// A refusal of the screen's own (a withdrawal without its reason) keeps
// the form's key, nothing having been sent under it; the API's gives
// each form a new one (the API keeps its refusal under the old).

// changeReqDoneField names what was just done in the page's address.
const changeReqDoneField = "done"

// changeReqMaxReason is the contract's longest reason, in characters.
const changeReqMaxReason = 2000

// changeReqDoneOf is the notice of each action done, by its segment.
var changeReqDoneOf = map[string]string{ui.ChangeReqSubmit: "submitted", ui.ChangeReqWithdraw: "withdrawn", ui.ChangeReqActivate: "activated"}

// changeReqActTitles are the titles of each action's refusal.
var changeReqActTitles = map[string]i18n.Key{ui.ChangeReqSimulate: i18n.ChangeReqSimulateRefused, ui.ChangeReqSubmit: i18n.ChangeReqSubmitRefused,
	ui.ChangeReqWithdraw: i18n.ChangeReqWithdrawRefused, ui.ChangeReqActivate: i18n.ChangeReqActivateRefused}

// The statuses each action is offered in (the contract's).
var (
	changeReqEditable    = []string{"draft", "invalid"}
	changeReqSimulatable = []string{"draft", "awaiting_evidence"}
	changeReqWithdrawn   = []string{"draft", "validating", "invalid", "awaiting_evidence", "pending_approval", "approved"}
)

// changeReqShown is what a page drawn again keeps of what was asked: the
// API's refusal with the fields it named, and a withdrawal's reason with
// its key when the screen refused it.
type changeReqShown struct {
	refusal  *ui.Refusal
	findings []ui.ChangeReqFinding
	reason   string
	missing  bool
	key      string
}

// changeReqID is the change request's id in the address; ok is false,
// the answer written, when it is none.
func (s *Server) changeReqID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

// changeReqDocument is a change request's page.
func (s *Server) changeReqDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.changeReqID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showChangeReq(w, r, p, m, id, http.StatusOK, changeReqShown{})
}

// showChangeReq renders the request's page with status, fresh from the
// API, with what was asked and refused (none: what was just done, as the
// address says).
func (s *Server) showChangeReq(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, shown changeReqShown) {
	c, tag, ok := s.readChangeReq(w, r, p, m, id)
	if !ok {
		return
	}
	cp := s.changeReqPageOf(r.Context(), p, m, c, tag)
	cp.Refusal, cp.Findings, cp.Reason, cp.ReasonError = shown.refusal, shown.findings, shown.reason, shown.missing
	if cp.Withdraw != nil && shown.key != "" {
		cp.Withdraw.Key = shown.key
	}
	if shown.refusal == nil && !shown.missing {
		cp.Done = r.URL.Query().Get(changeReqDoneField)
	}
	s.render(w, r, status, ui.ChangeRequest(s.page(i18n.ChangeReqOne, ui.ChangeRequestsPath, p, m), cp))
}

// readChangeReq reads the request and its ETag. ok is false when the
// answer is already written: not found, or the API's refusal on a page
// of its own.
func (s *Server) readChangeReq(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.ChangeRequest, string, bool) {
	res, err := s.API.GetChangeRequest(r.Context(), gen.GetChangeRequestParams{ID: id})
	return readTagged(s, w, r, p, m, changeReqRead, res, err, func(got *gen.GetChangeRequestOKHeaders) (gen.ChangeRequest, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// changeReqRead is how a request's page answers its read refused.
var changeReqRead = docRead{op: "getChangeRequest", list: ui.ChangeRequestsPath, title: i18n.ChangeReqOne, heading: i18n.ChangeReqReadRefused,
	back: i18n.ChangeReqTitle}

// changeReqPageOf is the request as its page shows it, its people by
// name, with the actions the person may take in its status.
func (s *Server) changeReqPageOf(ctx context.Context, p *person, m me, c gen.ChangeRequest, tag string) ui.ChangeReqPage {
	ids := []uuid.UUID{c.AuthorID}
	for _, e := range c.Evidence {
		ids = append(ids, e.RecordedBy)
	}
	names := s.names(ctx, p, ids)
	id := c.ID.String()
	cp := ui.ChangeReqPage{ID: id, Number: c.Number, Title: c.Title, Rationale: c.Rationale, Status: labelOf(changeReqStatuses, c.Status), State: c.Status,
		Author: names[c.AuthorID], Base: c.BaseVersion, Tier: c.Tier, Activated: c.ActivatedVersion.Or(0), Created: c.CreatedAt, Updated: c.UpdatedAt,
		Document: changeReqText(c.Proposed)}
	for _, it := range c.Items {
		cp.Items = append(cp.Items, ui.ChangeReqItem{No: it.ItemNo, Path: it.Path, Old: it.OldValue.Or(""), New: it.NewValue.Or(""), Tier: it.Tier})
	}
	for _, e := range c.Evidence {
		cp.Evidence = append(cp.Evidence, ui.ChangeReqEvidence{Kind: labelOf(changeReqEvidenceKinds, e.Kind), Passed: e.Passed, Summary: e.Summary,
			Recorded: e.RecordedAt, By: names[e.RecordedBy]})
	}
	for _, n := range c.Notes {
		cp.Notes = append(cp.Notes, ui.ChangeReqNote{Path: n.Path, Message: n.Message})
	}
	if req, ok := c.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		cp.Approval = ui.ApprovalsPath + "/" + req.String()
	}
	changeReqActions(&cp, c.Status, p, m, tag)
	return cp
}

// changeReqActions are the actions the person may take on the request in
// its status, each a form of its own with a new key.
func changeReqActions(cp *ui.ChangeReqPage, status string, p *person, m me, tag string) {
	act := func(segment string) *ui.ChangeReqAction {
		return &ui.ChangeReqAction{Action: ui.ChangeReqPart(cp.ID, segment), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if m.may(permChangeReqPropose) {
		if slices.Contains(changeReqEditable, status) {
			cp.Edit = ui.ChangeReqPart(cp.ID, ui.ChangeReqEdit)
		}
		if slices.Contains(changeReqSimulatable, status) {
			cp.Simulate = act(ui.ChangeReqSimulate)
		}
		if status == "draft" {
			cp.Submit = act(ui.ChangeReqSubmit)
		}
		if slices.Contains(changeReqWithdrawn, status) {
			cp.Withdraw = act(ui.ChangeReqWithdraw)
		}
	}
	if status == "approved" && m.may(permChangeReqActivate) {
		cp.Activate = act(ui.ChangeReqActivate)
	}
}

// changeReqAct takes the page's action of the segment: a simulation is
// followed on its progress page; a submission, withdrawal or activation
// is answered by the page saying so; a refusal by the page drawn again
// with it.
func (s *Server) changeReqAct(segment string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, ok := s.changeReqID(w, r)
		if !ok {
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.ChangeRequestPath(id.String()), i18n.ChangeReqBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		reason := strings.TrimSpace(r.PostForm.Get(ui.FieldChangeReqReason))
		if segment == ui.ChangeReqWithdraw && (reason == "" || utf8.RuneCountInString(reason) > changeReqMaxReason) {
			s.showChangeReq(w, r, p, m, id, http.StatusUnprocessableEntity, changeReqShown{reason: reason, missing: true, key: key})
			return
		}
		res, err := s.changeReqSend(r, segment, id, ifMatch, key, reason)
		switch got := res.(type) {
		case *gen.OperationHeaders:
			http.Redirect(w, r, s.changeReqSimulated(m, id, got.Response), http.StatusSeeOther) // #nosec G710 -- a fixed path and two UUIDs
			return
		case *gen.UpdateChangeRequestOKHeaders:
			http.Redirect(w, r, ui.ChangeRequestPath(id.String())+"?"+changeReqDoneField+"="+changeReqDoneOf[segment], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opChangeReqActs[segment].ID, res, err); show {
			s.showChangeReq(w, r, p, m, id, int(prob.Status), changeReqShown{refusal: explainIn(i18n.ChangeReqProblems, changeReqActTitles[segment], prob, m),
				findings: changeReqFindingsOf(prob)})
		}
	}
}

// changeReqSend sends the action of the segment at the version read.
func (s *Server) changeReqSend(r *http.Request, segment string, id uuid.UUID, ifMatch, key, reason string) (any, error) {
	ctx := r.Context()
	switch segment {
	case ui.ChangeReqSimulate:
		return s.API.SimulateChangeRequest(ctx, gen.SimulateChangeRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.ChangeReqSubmit:
		return s.API.SubmitChangeRequest(ctx, gen.SubmitChangeRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.ChangeReqWithdraw:
		return s.API.WithdrawChangeRequest(ctx, &gen.ReasonInput{Reason: reason}, gen.WithdrawChangeRequestParams{ID: id, IfMatch: ifMatch,
			IdempotencyKey: key})
	}
	return s.API.ActivateChangeRequest(ctx, gen.ActivateChangeRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// changeReqSimulated is where a simulation started is followed: its
// progress page, for a person who may read operations; otherwise the
// request's page, saying that it runs.
func (s *Server) changeReqSimulated(m me, id uuid.UUID, op gen.Operation) string {
	if !m.may(permReadOperations) {
		return ui.ChangeRequestPath(id.String()) + "?" + changeReqDoneField + "=simulating"
	}
	return ui.ChangeReqSimulationPath(id.String(), op.ID.String())
}

// changeReqFindingsOf are what a refusal names in the API's words: its
// detail (the company and code a reverse charge needs signed off for),
// then each field with its code: a proposal's validation findings
// (config.validation_failed, the field its path under proposed), a key
// a running replica lacks, an unknown key.
func changeReqFindingsOf(prob gen.Problem) []ui.ChangeReqFinding {
	out := make([]ui.ChangeReqFinding, 0, len(prob.Errors)+1)
	if detail, ok := prob.Detail.Get(); ok && detail != "" {
		out = append(out, ui.ChangeReqFinding{Code: prob.Code, Message: detail})
	}
	for _, fe := range prob.Errors {
		out = append(out, ui.ChangeReqFinding{Path: fe.Field, Code: fe.Code, Message: fe.Message})
	}
	return out
}
