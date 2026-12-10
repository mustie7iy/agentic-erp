package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Fold is one section of an accordion: what it holds, in a few words, and
// its content, folded until the person opens it. Open shows it unfolded
// (it holds what the person typed, or an error to read).
type Fold struct {
	Summary Msg
	Body    templ.Component
	Open    bool
}

// Accordion folds what a person opens one at a time: the decisions on a
// line, the details of a check. It is the browser's own disclosure, so it
// works without script and by keyboard.
type Accordion []Fold

// Render draws the accordion; none draws nothing.
func (a Accordion) Render(ctx context.Context, w io.Writer) error {
	if len(a) == 0 {
		return nil
	}
	return draw(ctx, w, a.view())
}

func (f Fold) attrs() templ.Attributes { return templ.Attributes{"open": f.Open} }
