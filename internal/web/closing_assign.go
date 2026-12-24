package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Assigning a close's task to a person (ADR-0058 §6, ADR-0060 §8;
// updateCloseTask, updateYearCloseTask; lane scrclose, PO 2026-12-22): a
// period close's page offers it on the task it is about, a year close's
// page for any of its tasks, to a person who may manage closes while the
// close still changes. The people offered are the tenant's active people
// (activePeople), the task's assignee always among them, and "no one",
// which unassigns the task. The API judges whoever is chosen (an agent, a
// blocked person or one without the company is closing.assignee_invalid)
// and refuses a change on a stale view of the close (If-Match is the
// close's ETag).

// The reads the assignment adds to a close's page: the people to choose
// from and, when the person is not among them, their own name.
var opPeople = []Operation{{ID: "listPrincipals", HiddenBy: permReadAccess}, opNames}

// assigneeOf is the merge patch the chosen value asks for: "" unassigns
// the task (null); ok is false when the value is no person's id.
func assigneeOf(v string) (gen.CloseTaskUpdate, bool) {
	var body gen.CloseTaskUpdate
	if v == "" {
		body.AssigneeID.SetToNull()
		return body, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return body, false
	}
	body.AssigneeID = gen.NewOptNilUUID(id)
	return body, true
}

// assignForm is the form assigning a task at the close's ETag with a
// fresh idempotency key: the people offered with the chosen one selected
// (what the person sent when it was refused, else the task's assignee),
// and what is wrong with the choice.
func (s *Server) assignForm(ctx context.Context, p *person, m me, action, tag string, current ui.Option, sent *string, err i18n.Key) *ui.AssignForm {
	chosen := current.Value
	if sent != nil {
		chosen = *sent
	}
	return &ui.AssignForm{Action: action, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), People: s.activePeople(ctx, p, m, chosen, current),
		Unassigned: chosen == "", Error: err}
}

// notTheForm answers a posted form that is not the page's (its task is
// none of the close's): nothing to keep or explain.
func (s *Server) notTheForm(w http.ResponseWriter, r *http.Request, back string, backText i18n.Key) {
	s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, back, backText))
}

// assignCloseTask assigns the task the form names (updateCloseTask):
// done, the close's page says so with the task chosen; refused, it is
// rendered again with the refusal and the person chosen.
func (s *Server) assignCloseTask(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, closePath(id), i18n.ClosingCloseBack)
	if !ok {
		return
	}
	t := closeTyped{verb: ui.TaskAssign, task: r.PostForm.Get(ui.FieldTask), assignee: r.PostForm.Get(ui.FieldAssigneeID)}
	if !taskCode.MatchString(t.task) {
		s.notTheForm(w, r, closePath(id), i18n.ClosingCloseBack)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	body, valid := assigneeOf(t.assignee)
	if !valid {
		t.assigneeErr = i18n.ClosingAssigneeInvalid
		s.showClose(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.UpdateCloseTask(r.Context(), &body, gen.UpdateCloseTaskParams{ID: id, Code: t.task, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.CloseTaskHeaders); done {
		http.Redirect(w, r, closePath(id)+"?"+url.Values{"done": {"assigned"}, ui.FieldTask: {t.task}}.Encode(), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateCloseTask", res, err); show {
		t.assigneeErr = assigneeRefused(prob)
		s.showClose(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ClosingProblems, i18n.ClosingActionRefusedTitle, prob, m))
	}
}

// assigneeRefused is the message at the person's field when the API
// refuses whoever was chosen, "" for a refusal of anything else.
func assigneeRefused(prob gen.Problem) i18n.Key {
	if prob.Code == "closing.assignee_invalid" {
		return i18n.ClosingProblemAssignee
	}
	return ""
}

// closeAssign is the assignment of the task a close's page is about, for
// a person who may manage closes while the close still changes; nil
// otherwise.
func (s *Server) closeAssign(ctx context.Context, f closeForms, k gen.CloseTask) *ui.AssignForm {
	if f.locked || !f.m.may(permManageCloses) {
		return nil
	}
	var sent *string
	var err i18n.Key
	if f.typed.verb == ui.TaskAssign && f.typed.task == k.Code {
		sent, err = &f.typed.assignee, f.typed.assigneeErr
	}
	form := s.assignForm(ctx, f.p, f.m, closePath(f.id)+"/"+ui.TaskAssign, f.tag, assigneeOption(k.AssigneeID, k.AssigneeName), sent, err)
	form.Task = k.Code
	return form
}

// assigneeOption is a task's assignee as an option, zero for none.
func assigneeOption(id gen.OptUUID, name gen.OptString) ui.Option {
	if v, ok := id.Get(); ok {
		return ui.Option{Value: v.String(), Text: name.Or("")}
	}
	return ui.Option{}
}

// yearAssigned is what the person sent in a year close's assignment that
// the API refused or that was not valid: the task and the person chosen.
type yearAssigned struct {
	task, assignee string
	err            i18n.Key
}

// yearAssign is the assignment of a year close's tasks: the tasks to
// choose from (the one sent chosen), the people, and what is wrong.
func (s *Server) yearAssign(ctx context.Context, p *person, m me, yc gen.YearClose, tag string, sent *yearAssigned) *ui.AssignForm {
	var current ui.Option
	var chosen *string
	var err i18n.Key
	task := ""
	if sent != nil {
		task, chosen, err = sent.task, &sent.assignee, sent.err
	}
	tasks := make([]ui.Option, 0, len(yc.Tasks))
	for _, k := range yc.Tasks {
		tasks = append(tasks, ui.Option{Value: k.Code, Text: k.Code + " " + k.Name, Selected: k.Code == task})
		if k.Code == task {
			current = assigneeOption(k.AssigneeID, k.AssigneeName)
		}
	}
	form := s.assignForm(ctx, p, m, yearClosePath(yc.ID)+"/"+ui.TaskAssign, tag, current, chosen, err)
	form.Tasks = tasks
	return form
}

// assignYearTask assigns the year close's task the form names
// (updateYearCloseTask): done, the close's page says so; refused, it is
// rendered again with the refusal, the task and the person chosen.
func (s *Server) assignYearTask(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, yearClosePath(id), i18n.YearEndBack)
	if !ok {
		return
	}
	sent := yearAssigned{task: r.PostForm.Get(ui.FieldTask), assignee: r.PostForm.Get(ui.FieldAssigneeID)}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	body, valid := assigneeOf(sent.assignee)
	switch {
	case !yearTaskCode.MatchString(sent.task):
		sent.err = i18n.ClosingAssignTaskNeeded
	case !valid:
		sent.err = i18n.ClosingAssigneeInvalid
	}
	if sent.err != "" {
		s.showYearClose(w, r, p, m, id, http.StatusUnprocessableEntity, yearEndText{assign: &sent}, nil)
		return
	}
	res, err := s.API.UpdateYearCloseTask(r.Context(), &body, gen.UpdateYearCloseTaskParams{ID: id, Code: sent.task, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.YearCloseTaskHeaders); done {
		http.Redirect(w, r, yearClosePath(id)+"?done=assigned", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateYearCloseTask", res, err); show {
		sent.err = assigneeRefused(prob)
		s.showYearClose(w, r, p, m, id, int(prob.Status), yearEndText{assign: &sent},
			explainIn(i18n.YearEndProblems, i18n.YearEndActionRefusedTitle, prob, m))
	}
}
