package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Frame shows a document beside what was entered from it (a scanned
// invoice), in a sandboxed frame: nothing in it runs or reaches the
// workspace, besides the document's own sandboxing policy (ADR-0052 §7).
// Title names it for assistive technology.
type Frame struct {
	Src   string
	Title Msg
}

// Render draws the frame.
func (f Frame) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }

func (f Frame) attrs(ctx context.Context) templ.Attributes {
	return templ.Attributes{"src": href(f.Src), "title": f.Title.String(ctx)}
}
