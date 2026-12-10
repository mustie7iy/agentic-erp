package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// Progress is how far a job that takes a while has come: what it counts,
// in words ("4 of 10 payments"), over a bar. The bar is the browser's own
// progress element, whose value is an attribute: no inline style sets a
// width (the Content Security Policy refuses one). A job whose total is
// not known yet says its count in words alone (a Paragraph), without a
// bar.
type Progress struct {
	Label Msg
	Done  int64
	Total int64
}

// Render draws the progress.
func (p Progress) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

func (p Progress) bar(ctx context.Context) templ.Attributes {
	return templ.Attributes{"class": "erp-progress-track", "value": strconv.FormatInt(p.Done, 10), "max": strconv.FormatInt(p.Total, 10),
		"aria-label": p.Label.String(ctx)}
}

func progressExhibit() Exhibit {
	return Exhibit{"Progress", Progress{Label: Raw("4 of 10 payments"), Done: 4, Total: 10}}
}
