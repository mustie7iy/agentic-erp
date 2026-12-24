package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Changing an open dispute case's assignee and note (lane scrcoll;
// updateDisputeCase, ADR-0065 As built): a form on the case's page for a
// person who may write cases. It sends both, as the form holds them (a
// JSON Merge Patch: nobody and an empty note clear them), at the version
// the page was read at; the API refuses a change that changes nothing.

// disputeUpdateForm is the open case's form for a person who may write
// cases, holding what was typed or the case's assignee and note.
func (s *Server) disputeUpdateForm(ctx context.Context, c gen.DisputeCase, m me, p *person, tag string, typed *ui.DisputeUpdateForm) *ui.DisputeUpdateForm {
	if !m.may(permWriteDisputes) {
		return nil
	}
	f := typed
	if f == nil {
		f = &ui.DisputeUpdateForm{Note: c.Note.Or("")}
		if id, ok := c.AssigneeID.Get(); ok {
			f.Assignee = id.String()
		}
	}
	f.Action, f.CSRF, f.ETag, f.Key = disputePath(c.ID)+"/"+ui.DisputeUpdate, p.CSRF, tag, uuid.NewString()
	f.People = s.peopleChoices(ctx, p, m)
	if _, err := uuid.Parse(f.Assignee); err == nil && !slices.ContainsFunc(f.People, func(o ui.Option) bool { return o.Value == f.Assignee }) {
		// The case's assignee, who the people read may not hold: by name.
		f.People = append(f.People, ui.Option{Value: f.Assignee, Text: cmp.Or(c.AssigneeName.Or(""), f.Assignee)})
	}
	return f
}

// updateDispute changes the case's assignee and note: done, its page
// says so; refused, the form says why with what was typed kept.
func (s *Server) updateDispute(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, disputePath(id), i18n.CollectionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	typed := &ui.DisputeUpdateForm{Assignee: strings.TrimSpace(r.PostForm.Get(ui.FieldCollAssignee)), Note: strings.TrimSpace(r.PostForm.Get(ui.FieldCollNote))}
	body := gen.DisputeCaseUpdate{}
	body.AssigneeID.SetToNull()
	body.Note.SetToNull()
	if assignee, err := uuid.Parse(typed.Assignee); err == nil {
		body.AssigneeID.SetTo(assignee)
	}
	if typed.Note != "" {
		body.Note.SetTo(typed.Note)
	}
	if utf8.RuneCountInString(typed.Note) > maxContactNote {
		typed.NoteError = i18n.CollRecTooLong
		s.showDispute(w, r, p, m, id, http.StatusUnprocessableEntity, nil, disputeTyped{update: typed})
		return
	}
	res, err := s.API.UpdateDisputeCase(r.Context(), &body, gen.UpdateDisputeCaseParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateDisputeCaseOKHeaders); done {
		http.Redirect(w, r, disputePath(id)+"?done=updated", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateDisputeCase", res, err); show {
		s.showDispute(w, r, p, m, id, int(prob.Status), explainIn(i18n.CollRecProblems, i18n.CollRecActRefused, prob, m), disputeTyped{update: typed})
	}
}
