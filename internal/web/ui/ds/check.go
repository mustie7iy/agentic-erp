package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Check is a checkbox that sends a value of its own (the number of the
// line to leave out), where a Field's checkbox says yes or no.
type Check struct {
	ID      string
	Name    string
	Value   string
	Label   Msg
	Checked bool
	Attrs   templ.Attributes // more of the input's attributes: hx-*
}

// Render draws the checkbox.
func (c Check) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, c.view()) }

func (c Check) attrs() templ.Attributes {
	// The value is what the form sends, never translated.
	return merge(templ.Attributes{"id": c.ID, "name": c.Name, "value": c.Value, "checked": c.Checked, "translate": "no"}, c.Attrs)
}
