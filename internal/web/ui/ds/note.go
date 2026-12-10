package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Note is a paragraph of a card, a form or a fold: a hint on what a
// decision does, a reason someone gave. Muted is a secondary remark. Data
// is another party's text (a bank's, an agent's): never translated, and
// htmx reads no attribute in it.
type Note struct {
	Body  templ.Component
	Muted bool
	Data  bool
}

// Render draws the paragraph.
func (n Note) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, n.view()) }

func (n Note) attrs() templ.Attributes {
	muted := ""
	if n.Muted {
		muted = "erp-muted"
	}
	a := class("erp-note", muted)
	if n.Data {
		a["translate"], a["hx-disable"] = "no", true
	}
	return a
}
