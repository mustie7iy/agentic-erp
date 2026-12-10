package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Lazy is a section of a page that is a page of its own: a link to it,
// which htmx replaces with the section itself once the page has loaded
// (ADR-0052 §8). Without script the link is the way to it.
type Lazy struct {
	Href  string
	Label Msg
}

// Render draws the link in its place.
func (l Lazy) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, l.view()) }

func (l Lazy) attrs() templ.Attributes {
	return templ.Attributes{"hx-get": href(l.Href), "hx-trigger": "load", "hx-swap": "outerHTML"}
}
