package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Data is another party's text shown as it is (a supplier's reference, a
// description, a reason someone wrote, an agent's text): escaped, never
// translated, and htmx reads no attribute in it (ADR-0052 §7). Nothing
// when it is empty.
func Data(s string) templ.Component { return personName(s) }

// DataLink is a link whose text is another party's (a supplier's name
// that filters a list by it).
type DataLink struct {
	Text string
	Href string
}

// Render draws the link.
func (l DataLink) Render(ctx context.Context, w io.Writer) error {
	return draw(ctx, w, rowLink(l.Href, Data(l.Text)))
}
