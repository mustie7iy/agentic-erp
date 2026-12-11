package ds

import (
	"context"
	"io"
)

// Actions are a row's ways on (a house bank's statements and its
// reconciliation): links side by side, each set apart from the next by
// a rule, never run together into one line of text, kept to one line in
// a table (polish 2). A table gives them one column, its header for
// assistive technology alone; a list's item has them at its end.
type Actions []Link

// Render draws the links; none, nothing.
func (a Actions) Render(ctx context.Context, w io.Writer) error {
	if len(a) == 0 {
		return nil
	}
	if err := write(w, `<span class="erp-actions">`); err != nil {
		return err
	}
	for _, l := range a {
		if err := draw(ctx, w, l); err != nil {
			return err
		}
	}
	return write(w, `</span>`)
}
