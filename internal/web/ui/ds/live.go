package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Live is a status region: content that changes while the person looks at
// it (a job's progress), which assistive technology reads out as it
// changes. The region itself stays; what changes is inside it (a Poll).
type Live struct {
	Body templ.Component
}

// Render draws the region.
func (l Live) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, l.view()) }

// Poll is content htmx asks for again every two seconds while it may
// change: the answer from Href takes its place (so an answer that is a
// Poll goes on asking, and any other ends it), and an answer of 204
// leaves it as it is. Without script it stays as rendered, so the page
// offers a link that loads it again.
type Poll struct {
	Href string
	Body templ.Component
}

// Render draws the content with its poll.
func (p Poll) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

func (p Poll) attrs() templ.Attributes {
	return templ.Attributes{"class": "erp-stack", "hx-get": href(p.Href), "hx-trigger": "every 2s", "hx-swap": "outerHTML"}
}

// Lazy are the attributes of a link (a Button with Href) that htmx
// follows by itself once the page has loaded, putting the answer in the
// link's place: a section the page does not wait for. Without script the
// link stays, to the section as a page of its own.
func Lazy(path string) templ.Attributes {
	return templ.Attributes{"hx-get": href(path), "hx-trigger": "load", "hx-swap": "outerHTML"}
}

// liveExhibit shows the region and the poll; Lazy is not shown, since the
// gallery would follow it.
func liveExhibit() Exhibit {
	return Exhibit{"Live, Poll", Group(Live{Body: Poll{Href: "#", Body: Status{Label: Raw("Running"), Tone: Info}}}, Live{}, Poll{Href: "#"})}
}
