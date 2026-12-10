package ds

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/a-h/templ"
)

// Glyph is an icon of the design system's set, drawn inline by the server
// in the text's colour: Regular, or Filled for the selected navigation
// entry and the solid status icons. It is decoration beside a word
// (aria-hidden) unless Label names it, as the only content of a button
// needs. A name the set does not hold fails the render, and so the test of
// any screen that uses it.
type Glyph struct {
	Name   string
	Filled bool // the Filled variant, where the set has one
	Small  bool // 16px instead of 20px
	Large  bool // 32px
	Flip   bool // points in the reading direction: mirrored in a right-to-left page
	Label  Msg  // the icon's accessible name; empty: decoration
}

// Icon is the Regular icon of that name, as decoration.
func Icon(name string) templ.Component { return Glyph{Name: name} }

// IconNames are the names of the set, sorted.
func IconNames() []string {
	names := make([]string, 0, len(regular))
	for name := range regular {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// HasIcon reports whether the set holds the icon.
func HasIcon(name string) bool { _, ok := regular[name]; return ok }

// Render draws the icon.
func (g Glyph) Render(ctx context.Context, w io.Writer) error {
	body, ok := regular[g.Name]
	if !ok {
		return fmt.Errorf("ds: unknown icon %q: the design system's set has no such name (ds.IconNames)", g.Name)
	}
	if solid, ok := filled[g.Name]; ok && g.Filled {
		body = solid
	}
	size := ""
	switch {
	case g.Small:
		size = "erp-icon--sm"
	case g.Large:
		size = "erp-icon--lg"
	}
	flip := ""
	if g.Flip {
		flip = "erp-icon--flip"
	}
	name := ` aria-hidden="true"`
	if !g.Label.Empty() {
		name = ` role="img" aria-label="` + templ.EscapeString(g.Label.String(ctx)) + `"`
	}
	return write(w, `<span class="`+classes("erp-icon", size, flip)+`"`+name+
		`><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" aria-hidden="true" focusable="false">`+body+`</svg></span>`)
}
