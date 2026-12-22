// Package plaintext keeps values written into plain-text documents a
// reader is sent (a purchase order's text, ADR-0054; a dunning letter,
// ADR-0065 As built V071) on the line they were written on and in the
// order they were written: a name or a reference a user entered may hold
// a line break, which would forge another line (or, in a mail subject,
// another header), or a bidirectional override, which would reorder how
// the figures beside it display.
package plaintext

import (
	"strings"
	"unicode"
)

// bidiControls are the Unicode bidirectional formatting characters: the
// Arabic letter mark (U+061C), the left-to-right and right-to-left marks
// (U+200E, U+200F), the embeddings and overrides (U+202A-U+202E) and the
// isolates (U+2066-U+2069). Joiners (ZWJ, ZWNJ) stay: names need them.
var bidiControls = &unicode.RangeTable{R16: []unicode.Range16{{Lo: 0x061c, Hi: 0x061c, Stride: 1}, {Lo: 0x200e, Hi: 0x200f, Stride: 1},
	{Lo: 0x202a, Hi: 0x202e, Stride: 1}, {Lo: 0x2066, Hi: 0x2069, Stride: 1}}}

// Unsafe tells whether r would break a line or reorder one: a control
// character, a line or paragraph separator, or a bidirectional control.
func Unsafe(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, bidiControls)
}

// Line is s with every rune Unsafe refuses replaced by a space.
func Line(s string) string {
	return strings.Map(func(r rune) rune {
		if Unsafe(r) {
			return ' '
		}
		return r
	}, s)
}
