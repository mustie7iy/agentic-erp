package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Datalist are the suggestions of a text field (the company's accounts by
// number): a field names it in its list attribute. The suggestions are
// data, never translated.
type Datalist struct {
	ID      string
	Options []Option
}

// Render draws the list.
func (d Datalist) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, d.view()) }

func (o Option) suggestion() templ.Attributes { return templ.Attributes{"value": o.Value} }
