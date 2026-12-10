package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// ActionForm is one action on a document, or on a row of a table, as a
// small form of its own: what the action does, what it asks for (a
// reason, a comment) and its button. It posts the session's CSRF token
// and its hidden fields (the document's If-Match, the idempotency key).
// Form is the layout of a page that is a form; this is an action among
// others in a card or a cell.
type ActionForm struct {
	Action  string
	CSRF    string
	Hidden  []Hidden
	Help    Msg // what the action does, above its fields
	Fields  []Field
	Actions templ.Component // its button
}

// Render draws the form.
func (f ActionForm) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }

func (f ActionForm) attrs() templ.Attributes {
	return templ.Attributes{"class": "erp-stack", "method": "post", "action": href(f.Action), "novalidate": true}
}

// hidden are the form's hidden fields, the CSRF token first: every
// ActionForm changes state.
func (f ActionForm) hidden() []Hidden {
	return append([]Hidden{{Name: CSRFField, Value: f.CSRF}}, f.Hidden...)
}

func (f ActionForm) help() templ.Component { return when(!f.Help.Empty(), Hint(f.Help)) }

func actionFormExhibit() Exhibit {
	return Exhibit{"ActionForm", Group(
		ActionForm{Action: "#", CSRF: "sample-token", Hidden: []Hidden{{Name: "if_match", Value: `"3"`}}, Help: Raw("Rejecting ends the run; its items stay open."),
			Fields:  []Field{{Kind: TextAreaField, ID: "gallery-reject-reason", Name: "comment", Label: Raw("Reason"), Required: true}},
			Actions: Button{Label: Raw("Reject run"), Submit: true}},
		ActionForm{Action: "#", Actions: Button{Label: Raw("Send to the bank"), Submit: true}})}
}
