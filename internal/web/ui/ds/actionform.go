package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// ActionForm is one action on a document as a form of its own, where a
// page offers several (approve and reject, open and close): what the
// action does, the few fields it needs (a reason), what else it asks for
// (a choice), and its one button; a form with lines has, after it, the
// button that asks for one more (Also). It
// is a POST with the session's CSRF token first, then the hidden fields
// in their order (the document's version as If-Match, the form's
// idempotency key). The page's one primary action is the form whose
// Submit is Primary; an action that cannot be undone is DangerKind.
type ActionForm struct {
	ID     string
	Action string
	CSRF   string
	Hidden []Hidden
	Title  Msg // a heading, where the action is a section of its own
	Help   Msg // what the action does and what follows from it
	Fields []Field
	Body   templ.Component // what it asks for besides, under its fields
	Submit Button          // the form's button; it always submits, and is the form's first: the one Enter presses
	Also   templ.Component // what stands beside the button, after it: a form with lines' button for more of them
	Attrs  templ.Attributes
}

// Render draws the form.
func (f ActionForm) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }

func (f ActionForm) attrs() templ.Attributes {
	a := templ.Attributes{"class": "erp-action-form", "method": "post", "action": href(f.Action), "novalidate": true}
	if f.ID != "" {
		a["id"] = f.ID
	}
	return merge(a, f.Attrs)
}

func (f ActionForm) hidden() []Hidden {
	return append([]Hidden{{Name: CSRFField, Value: f.CSRF}}, f.Hidden...)
}

func (f ActionForm) title() templ.Component { return when(!f.Title.Empty(), actionTitle(f.Title)) }

func (f ActionForm) help() templ.Component { return when(!f.Help.Empty(), paragraph(f.Help)) }

func (f ActionForm) submit() Button {
	b := f.Submit
	b.Submit, b.Href = true, ""
	return b
}
