package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// InlineForm is a small form inside a card of a document's page: one
// action on the document with the field or two it takes (a reason, a
// date), its note above and its button under them. Where Form is the
// page's form, with sections and a bar of actions that stays in view,
// several of these share a page, so nothing of them sticks. It posts with
// the session's CSRF token as a Form does.
type InlineForm struct {
	Action  string
	CSRF    string
	Hidden  []Hidden
	Note    Msg // what the action does, above its fields
	Body    templ.Component
	Actions templ.Component
}

// Render draws the form.
func (f InlineForm) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }

// form is the Form whose attributes and hidden fields the inline form
// shares.
func (f InlineForm) form() Form { return Form{Action: f.Action, CSRF: f.CSRF, Hidden: f.Hidden} }

func (f InlineForm) note() templ.Component { return when(!f.Note.Empty(), paragraph(f.Note)) }
