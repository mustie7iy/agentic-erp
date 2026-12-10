package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// Live is a part of a page that the server draws again without a reload
// (ADR-0052 §8): htmx asks Get for the part alone, once the page has
// loaded or every few seconds, and puts the answer in the part's place.
// The answer is the part again (Part, which keeps asking) or what ends it
// (its content alone). Without script the part stays as the page drew it,
// so its content holds a link that leads to the same. Status announces
// what changes inside to assistive technology; the announcing element
// stays while its content is replaced.
type Live struct {
	Get    string // the part's own address; "": drawn once, never asked for again
	Every  int    // seconds between two asks; 0: asked once, when the page has loaded
	Status bool
	Body   templ.Component
}

// Render draws the part where a page holds it.
func (l Live) Render(ctx context.Context, w io.Writer) error {
	if l.Status {
		return draw(ctx, w, liveStatus(l.Part()))
	}
	return draw(ctx, w, l.Part())
}

// Part is the part as its own address answers: what htmx replaces.
func (l Live) Part() templ.Component { return l.view() }

func (l Live) attrs() templ.Attributes {
	a := class("erp-live")
	if l.Get == "" {
		return a
	}
	a["hx-get"], a["hx-trigger"], a["hx-swap"] = href(l.Get), "load", "outerHTML"
	if l.Every > 0 {
		a["hx-trigger"] = "every " + strconv.Itoa(l.Every) + "s"
	}
	return a
}
