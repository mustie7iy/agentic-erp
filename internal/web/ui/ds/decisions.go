package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Decisions are a document's decisions in its status as one compact row
// at the head of its page, the same on every object page (polish 2,
// ADR-0085 As built). A decision that asks for nothing but its button
// is that button, a form of its own, its consequence in the button's
// title and described to assistive technology. One that asks for more
// (a reason, a date, a choice) or cannot be undone (DangerKind) is a
// fold: its name as a button that opens the whole ActionForm, what
// follows from it, its fields and its button, under the row; it opens by
// itself when a field of it is in error. Note is what stands before the
// decisions (that one is pending) or in their place (why there is none).
type Decisions struct {
	Label Msg // names the row for assistive technology
	Note  templ.Component
	Forms []ActionForm
}

// Render draws the row; with neither a decision nor a note, nothing.
func (d Decisions) Render(ctx context.Context, w io.Writer) error {
	if len(d.Forms) == 0 && d.Note == nil {
		return nil
	}
	return draw(ctx, w, d.view())
}

func (d Decisions) attrs(ctx context.Context) templ.Attributes {
	a := class("erp-decisions")
	a["role"] = "group"
	if !d.Label.Empty() {
		a["aria-label"] = d.Label.String(ctx)
	}
	return a
}

// entry is one decision: its button, or its fold.
func entry(f ActionForm) templ.Component {
	if len(f.Fields) > 0 || f.Body != nil || f.Submit.Kind == DangerKind {
		return decisionFold(f)
	}
	return decisionButton(f)
}

// inline is the button of a decision that is its button alone: its
// consequence as its title and its description.
func (f ActionForm) inline(ctx context.Context) Button {
	b := f.submit()
	if f.Help.Empty() {
		return b
	}
	more := templ.Attributes{"title": f.Help.String(ctx)}
	if f.ID != "" {
		more["aria-describedby"] = f.ID + "-help"
	}
	b.Attrs = merge(templ.Attributes{}, b.Attrs, more)
	return b
}

// inlineAttrs are the attributes of a decision that is its button alone.
func (f ActionForm) inlineAttrs() templ.Attributes {
	a := f.attrs()
	a["class"] = "erp-action-form erp-action-form--inline"
	return a
}

// helpID is the id of the help a decision's button is described by.
func (f ActionForm) helpID() templ.Attributes {
	return templ.Attributes{"id": f.ID + "-help", "class": "erp-sr"}
}

// fold are the attributes of a decision's fold: open when a field is in
// error, a danger one marked.
func (f ActionForm) fold() templ.Attributes {
	a := class("erp-decision", mod("erp-decision", f.Submit.Kind))
	for _, field := range f.Fields {
		if !field.Error.Empty() {
			a["open"] = true
		}
	}
	return a
}

// opener is the fold's button: the decision's name, as its button says.
func (f ActionForm) opener() templ.Attributes {
	a := class("erp-btn", mod("erp-btn", f.openerKind()))
	if f.ID != "" {
		a["id"] = f.ID + "-open"
	}
	return a
}

// folded is the decision's form in its fold: the button that opens it is
// the page's one primary action where the decision is, so the form's own
// button, beside nothing else, is a plain one.
func (f ActionForm) folded() ActionForm {
	if f.Submit.Kind == Primary {
		f.Submit.Kind = ""
	}
	return f
}

// openerKind is the kind of a fold's button: the page's primary action
// stays primary; any other, the danger one included, is a secondary
// button until its form is open.
func (f ActionForm) openerKind() string {
	if f.Submit.Kind == Primary {
		return Primary
	}
	return ""
}
