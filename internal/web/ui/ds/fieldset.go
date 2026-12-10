package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Fieldset is a group of fields under a legend that a form repeats: one
// line of a document being changed. Hidden travel with the group; Below
// is what follows its fields (what was refused of it, its box to leave
// it out).
type Fieldset struct {
	Legend Msg
	Hidden []Hidden
	Fields []Field
	Below  templ.Component
}

// Render draws the group.
func (f Fieldset) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }
