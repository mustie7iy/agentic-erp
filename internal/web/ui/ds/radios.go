package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Radios is one choice of a few, all visible: a group under its legend,
// with the error that says what to choose. An option's id is the group's
// and its value ("decision-accepted").
type Radios struct {
	ID      string
	Name    string // default: ID
	Legend  Msg
	Error   Msg
	Options []Option
}

// Render draws the group.
func (r Radios) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, r.view()) }

func (r Radios) attrs() templ.Attributes {
	if r.Error.Empty() {
		return templ.Attributes{}
	}
	return templ.Attributes{"aria-describedby": r.ID + "-error"}
}

func (r Radios) problem() templ.Component {
	return when(!r.Error.Empty(), fieldError(r.ID+"-error", r.Error))
}

func (r Radios) input(o Option) templ.Attributes {
	name := r.Name
	if name == "" {
		name = r.ID
	}
	// The value is what the form sends, never translated.
	return templ.Attributes{"id": r.ID + "-" + o.Value, "name": name, "value": o.Value, "checked": o.Selected, "translate": "no"}
}
