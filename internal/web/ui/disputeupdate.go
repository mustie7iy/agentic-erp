package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// DisputeUpdate is the verb of the form that changes an open case's
// assignee and note (lane scrcoll), under the case's page.
const DisputeUpdate = "update"

// DisputeUpdateForm changes an open case's assignee and note: the people
// it may be assigned to, the values the case holds or were typed, and
// what is wrong with the note.
type DisputeUpdateForm struct {
	Action    string
	CSRF      string
	ETag      string
	Key       string
	People    []Option
	Assignee  string // the person's id, "" for nobody
	Note      string
	NoteError i18n.Key
}

// disputeUpdateForm is the form: the assignee among the people, nobody
// unassigning the case, and the note, emptied to remove it. Its button is
// a plain one: resolving the case stays the page's primary action.
func disputeUpdateForm(f DisputeUpdateForm) ds.ActionForm {
	people := append([]ds.Option{{Value: "", Label: ds.M(i18n.CollRecNobody)}}, collOptions(f.People, f.Assignee)...)
	return ds.ActionForm{ID: "case-update", Action: f.Action, CSRF: f.CSRF, Title: ds.M(i18n.CollRecUpdateTitle), Help: ds.M(i18n.CollRecUpdateHint),
		Hidden: sentHidden(f.ETag, f.Key),
		Fields: []ds.Field{
			{Kind: ds.SelectField, ID: "case-assignee", Name: FieldCollAssignee, Label: ds.M(i18n.CollectionAssignee), Options: people, Optional: true},
			msgError(ds.Field{Kind: ds.TextAreaField, ID: "case-note", Name: FieldCollNote, Label: ds.M(i18n.CollectionNote), Value: f.Note,
				Optional: true}, f.NoteError)},
		Submit: ds.Button{Label: ds.M(i18n.CollRecUpdateButton), Attrs: templ.Attributes{"id": "case-update-button"}}}
}
