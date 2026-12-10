package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Check is one box of several under one name, each with its own value:
// the rows a person chooses in a table. Its label is what the row is (a
// document number). A single yes or no in a form is a Field of the
// checkbox kind. DescribedBy names the element that says what is wrong
// with the choice (a form's error summary), which marks the box invalid.
// Attrs are more of the input's attributes (hx-*). The value is what the
// form sends, never translated.
type Check struct {
	ID          string
	Name        string
	Value       string
	Label       templ.Component
	Checked     bool
	DescribedBy string
	Attrs       templ.Attributes
}

// Render draws the box and its label.
func (c Check) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, c.view()) }

func (c Check) attrs() templ.Attributes {
	a := templ.Attributes{"type": "checkbox", "id": c.ID, "name": c.Name, "value": c.Value, "checked": c.Checked, "translate": "no"}
	if c.DescribedBy != "" {
		a["aria-describedby"], a["aria-invalid"] = c.DescribedBy, "true"
	}
	return merge(a, c.Attrs)
}

func checkExhibit() Exhibit {
	return Exhibit{"Check", Group(Check{ID: "gallery-check-1", Name: "down_payment", Value: "2026:1", Label: Code("2100000001"), Checked: true},
		Check{ID: "gallery-check-2", Name: "down_payment", Value: "2026:2", Label: Code("2100000002"), DescribedBy: "gallery-errors"})}
}
