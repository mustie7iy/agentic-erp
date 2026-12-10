package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GalleryPath is the developer page of the design system's components,
// which erp-web serves in development only (ADR-0085).
const GalleryPath = "/dev/design-system"

// Gallery is every component and page template of the design system with
// sample data, inside the shell: what a lane looks at before it builds a
// screen, in both themes and both directions.
func Gallery(s Shell) templ.Component {
	return Screen(s, ds.GalleryPage(ds.Gallery()))
}
