package ds

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/a-h/templ"
)

// Glyph is an icon of the design system's set, drawn by the server in the
// text's colour, as a reference to the set's file on a page that knows
// its path (WithIconSprite) and inline otherwise: Regular, or Filled for
// the selected navigation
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

// drawing is the icon's paths, its Filled variant's where it has one and
// filled asks for it, and whether that variant was taken.
func drawing(name string, wantFilled bool) (string, bool, error) {
	body, ok := regular[name]
	if !ok {
		return "", false, fmt.Errorf("ds: unknown icon %q: the design system's set has no such name (ds.IconNames)", name)
	}
	solid, isFilled := filled[name]
	if isFilled = isFilled && wantFilled; isFilled {
		body = solid
	}
	return body, isFilled, nil
}

// Render draws the icon.
func (g Glyph) Render(ctx context.Context, w io.Writer) error {
	body, isFilled, err := drawing(g.Name, g.Filled)
	if err != nil {
		return err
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
	open := `<span class="` + classes("erp-icon", size, flip) + `"` + name + `>`
	if sprite := spriteOf(ctx); sprite != "" {
		return write(w, open+`<svg><use href="`+templ.EscapeString(sprite)+`#`+symbol(g.Name, isFilled)+`"/></svg></span>`)
	}
	return write(w, open+`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" aria-hidden="true" focusable="false">`+body+`</svg></span>`)
}

// The drawings are a page's weight when each icon carries its own: about
// 450 bytes an icon, a navigation row's largest part, and the reports'
// pages went over ADR-0052 §10's 100 KB with them (batch 117). So the set
// is also one SVG file of symbols, which the server serves under a
// content-hashed path and the browser keeps, and a page that knows the
// file's path (WithIconSprite) names an icon by reference. The reference
// is to this origin, which the Content Security Policy allows as it
// stands, and needs no script; currentColor and the sizes reach the
// symbol through the use element as they reach a path.

// filledSuffix ends the symbol of an icon's Filled variant.
const filledSuffix = "-filled"

// symbol is the id of the icon's symbol in the sprite.
func symbol(name string, filled bool) string {
	if filled {
		return name + filledSuffix
	}
	return name
}

// IconSprite is the set as one SVG document: a symbol for every Regular
// icon by its name and for every Filled one by its name and "-filled",
// in the order of the names.
func IconSprite() []byte {
	var b bytes.Buffer
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg">`)
	for _, name := range IconNames() {
		writeSymbol(&b, symbol(name, false), regular[name])
		if solid, ok := filled[name]; ok {
			writeSymbol(&b, symbol(name, true), solid)
		}
	}
	b.WriteString(`</svg>`)
	return b.Bytes()
}

func writeSymbol(b *bytes.Buffer, id, body string) {
	b.WriteString(`<symbol id="` + id + `" viewBox="0 0 20 20">` + body + `</symbol>`)
}

type spriteKey struct{}

// WithIconSprite gives the pages rendered with ctx the path the server
// serves IconSprite at: their icons refer to it. Without it (a component
// rendered outside a request) an icon is drawn inline.
func WithIconSprite(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, spriteKey{}, path)
}

func spriteOf(ctx context.Context) string {
	path, _ := ctx.Value(spriteKey{}).(string) // "" without a sprite: the icon is drawn inline
	return path
}

// navGlyph is a navigation row's icon, decoration beside the row's name:
// the svg alone, without Glyph's wrapping span or the icon's class (the
// stylesheet sizes `.erp-sidenav > :is(a, span) > svg` as `.erp-icon`). The
// navigation is on every page, a hundred rows and more, so each byte a row
// spends is spent a hundred times on every page (batch 123: Administration's
// fifteen rows took the reports' fullest pages over ADR-0052 §10's 100 KB;
// batch 135: the Compliance group's eight did it again).
type navGlyph struct {
	name   string
	filled bool
}

// Render draws the icon.
func (g navGlyph) Render(ctx context.Context, w io.Writer) error {
	body, isFilled, err := drawing(g.name, g.filled)
	if err != nil {
		return err
	}
	const open = `<svg aria-hidden="true"`
	if sprite := spriteOf(ctx); sprite != "" {
		return write(w, open+`><use href="`+templ.EscapeString(sprite)+`#`+symbol(g.name, isFilled)+`"/></svg>`)
	}
	return write(w, open+` xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" focusable="false">`+body+`</svg>`)
}
