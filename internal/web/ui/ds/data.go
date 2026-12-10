package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Data is another party's text shown as it is (a supplier's reference, a
// line's text, a reason someone wrote): escaped, never translated, kept
// in its own direction in a right-to-left page, and htmx reads no
// attribute in it. A text that is empty is the dash.
func Data(value string) templ.Component {
	if value == "" {
		return Dash
	}
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		return write(w, `<bdi translate="no" hx-disable>`+templ.EscapeString(value)+`</bdi>`)
	})
}
