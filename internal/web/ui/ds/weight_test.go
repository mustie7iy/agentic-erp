package ds

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
)

// TestIconSprite: the set as one file holds a symbol for every icon and
// for every Filled one, each id once, and is an SVG document a browser
// reads; a page that knows the file's path names each icon by reference,
// in the weight asked where the set has it, decoration or named as the
// inline drawing is.
func TestIconSprite(t *testing.T) {
	ctx := WithIconSprite(locale(t), "/static/img/icons.0123456789ab.svg")
	ids := map[string]int{}
	d := xml.NewDecoder(strings.NewReader(string(IconSprite())))
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("the sprite is not well-formed: %v", err)
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "symbol" {
			attrs := map[string]string{}
			for _, a := range el.Attr {
				attrs[a.Name.Local] = a.Value
			}
			if got := attrs["viewBox"]; got != "0 0 20 20" {
				t.Errorf("symbol %q: view box %q, want the set's 0 0 20 20", attrs["id"], got)
			}
			ids[attrs["id"]]++
		}
	}
	if ids[""] != 0 {
		t.Errorf("symbols: %d without an id", ids[""])
	}
	if got, want := len(ids), len(regular)+len(filled); got != want {
		t.Errorf("symbols: got %d, want %d (every icon, and every Filled one)", got, want)
	}
	for _, name := range IconNames() {
		_, solid := filled[name]
		for _, isFilled := range []bool{false, true} {
			id := name
			if isFilled && solid {
				id = name + "-filled"
			}
			if ids[id] != 1 {
				t.Errorf("%s: %d symbols in the sprite, want 1", id, ids[id])
			}
			want := `<span class="erp-icon" aria-hidden="true"><svg><use href="/static/img/icons.0123456789ab.svg#` + id + `"/></svg></span>`
			if got := html(t, ctx, Glyph{Name: name, Filled: isFilled}); got != want {
				t.Errorf("%s (filled %v): got %q, want %q", name, isFilled, got, want)
			}
		}
	}
	want := `<span class="erp-icon erp-icon--sm erp-icon--flip" role="img" aria-label="Automated"><svg><use href="/static/img/icons.0123456789ab.svg#bot"/></svg></span>`
	if got := html(t, ctx, Glyph{Name: "bot", Small: true, Flip: true, Label: Raw("Automated")}); got != want {
		t.Errorf("a labelled icon: got %q, want %q", got, want)
	}
}

// wideTable is a table of one column more than the stylesheet aligns by
// place, the last two numeric, with a row and a foot.
func wideTable() Table {
	wide := Table{Rows: []Row{{}}}
	for i := range NumericColumns + 1 {
		wide.Columns = append(wide.Columns, Column{Label: Raw("N"), Numeric: i >= NumericColumns-1})
		wide.Rows[0].Cells = append(wide.Rows[0].Cells, Raw("0"))
		wide.Foot = append(wide.Foot, Raw("0"))
	}
	return wide
}

// TestNumericColumns: a table names its numeric columns once and their
// cells, in the body and the foot, carry no class; a numeric column past
// the places the stylesheet has a rule for has the class on each cell; a
// table without a numeric column names none.
func TestNumericColumns(t *testing.T) {
	ctx := locale(t)
	table := Table{Columns: []Column{{Label: Raw("A")}, {Label: Raw("B"), Numeric: true}, {Label: Raw("C"), Numeric: true}},
		Rows: []Row{{Cells: []templ.Component{Raw("a"), Raw("1"), Raw("2")}}}, Foot: []templ.Component{Raw("f"), Raw("3"), Raw("4")}}
	got := html(t, ctx, table)
	for _, want := range []string{`<table class="erp-table" data-num="2 3">`, `<th class="erp-num" scope="col">B</th>`,
		`<tbody><tr><td>a</td><td>1</td><td>2</td></tr></tbody>`, `<tfoot><tr><td>f</td><td>3</td><td>4</td></tr></tfoot>`} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, want it to hold %s", got, want)
		}
	}
	got = html(t, ctx, wideTable())
	for _, want := range []string{`<table class="erp-table" data-num="16">`, `<td>0</td><td class="erp-num">0</td></tr></tbody>`, `<td>0</td><td class="erp-num">0</td></tr></tfoot>`} {
		if !strings.Contains(got, want) {
			t.Errorf("a table of %d columns: got %s, want it to hold %s", NumericColumns+1, got, want)
		}
	}
	if strings.Count(got, `<td class="erp-num">`) != 2 {
		t.Errorf("a table of %d columns: got %s, want the class on the last column's two cells alone", NumericColumns+1, got)
	}
	if got := html(t, ctx, Table{Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("a")}}}}); !strings.Contains(got, `<table class="erp-table">`) {
		t.Errorf("no numeric column: got %s, want no data-num", got)
	}
}

// TestDateInstant: a date the API gives as a date (midnight in UTC) is
// its own machine-readable value; a day of an instant, and an instant to
// the minute, carry the instant.
func TestDateInstant(t *testing.T) {
	ctx := locale(t)
	toronto := time.FixedZone("EST", -5*60*60)
	for name, tc := range map[string]struct {
		c    templ.Component
		want string
	}{
		"a date":                    {Date(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)), `<time translate="no">2026-04-01</time>`},
		"an instant's day":          {Date(time.Date(2026, 4, 1, 10, 30, 0, 0, time.UTC)), `<time translate="no" datetime="2026-04-01T10:30:00Z">2026-04-01</time>`},
		"midnight in a zone":        {Date(time.Date(2026, 4, 1, 0, 0, 0, 0, toronto)), `<time translate="no" datetime="2026-04-01T00:00:00-05:00">2026-04-01</time>`},
		"UTC's midnight in a zone":  {Date(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC).In(toronto)), `<time translate="no" datetime="2026-03-31T19:00:00-05:00">2026-03-31</time>`},
		"an instant to the minute":  {DateTime(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)), `<time translate="no" datetime="2026-04-01T00:00:00Z">2026-04-01 00:00</time>`},
		"no date at all (the dash)": {Date(time.Time{}), html(t, ctx, Dash)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, ctx, tc.c); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNavGlyph: a navigation row's icon is the svg alone with the icon's
// class, decoration, inline or by reference to the sprite, in the weight
// asked; a name the set does not hold is refused with nothing written.
func TestNavGlyph(t *testing.T) {
	inline, sprite := locale(t), WithIconSprite(locale(t), "/static/img/icons.0123456789ab.svg")
	for name, tc := range map[string]struct {
		ctx          context.Context
		g            navGlyph
		prefix, want string
	}{
		"inline":          {inline, navGlyph{name: "people"}, `<svg class="erp-icon" aria-hidden="true" xmlns=`, `</svg>`},
		"by reference":    {sprite, navGlyph{name: "home"}, `<svg class="erp-icon" aria-hidden="true"><use `, `icons.0123456789ab.svg#home"/></svg>`},
		"filled":          {sprite, navGlyph{name: "home", filled: true}, `<svg class="erp-icon" aria-hidden="true"><use `, `#home-filled"/></svg>`},
		"no filled shape": {sprite, navGlyph{name: "server", filled: true}, `<svg class="erp-icon"`, `#server"/></svg>`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, tc.ctx, tc.g); !strings.HasPrefix(got, tc.prefix) || !strings.HasSuffix(got, tc.want) {
				t.Errorf("got %.140q…, want %q … %q", got, tc.prefix, tc.want)
			}
		})
	}
	var out bytes.Buffer
	if err := (navGlyph{name: "no-such-icon"}).Render(inline, &out); err == nil || out.Len() != 0 {
		t.Errorf("an unknown icon: got %v and %q, want it refused and nothing written", err, out.String())
	}
}
