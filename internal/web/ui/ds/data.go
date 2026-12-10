package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Data is another party's text: a request's title, a supplier's
// reference, a comment, perhaps an agent's (ADR-0052 §7). It is shown as
// it was written, escaped, with its line breaks, never translated, and
// htmx reads no attribute in it (§8); an empty one is the dash.
func Data(text string) templ.Component {
	if text == "" {
		text = Dash.Text
	}
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		return write(w, `<bdi class="erp-data" translate="no" hx-disable>`+templ.EscapeString(text)+`</bdi>`)
	})
}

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

// Inert holds a block of another party's values (a summary's rows, a
// table whose names are data): htmx reads no attribute anywhere in it,
// whatever a value holds (ADR-0052 §8). It has no box of its own.
func Inert(block templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if err := write(w, `<div class="erp-inert" hx-disable>`); err != nil {
			return err
		}
		if err := draw(ctx, w, slot(block)); err != nil {
			return err
		}
		return write(w, `</div>`)
	})
}

// Count is a whole number that is not an amount: how many lines, a
// line's number. It is written in the locale's digits and grouping and
// never translated; outside a request with a locale, in plain digits.
func Count[N ~int | ~int32 | ~int64](n N) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		out := strconv.FormatInt(int64(n), 10)
		if l, ok := i18n.From(ctx); ok {
			out = l.Decimal(out)
		}
		return write(w, `<bdi translate="no">`+templ.EscapeString(out)+`</bdi>`)
	})
}
