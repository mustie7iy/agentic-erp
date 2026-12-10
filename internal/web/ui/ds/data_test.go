package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// TestDataAndFormParts: another party's text is escaped, never translated
// and inert to htmx, also as a link; a frame is sandboxed; a lazy section
// is a link htmx replaces on load; a radio group names its options by its
// id and its error; a check sends its own value; a region carries its id
// or its out-of-band swap; and each refuses a cancelled request.
func TestDataAndFormParts(t *testing.T) {
	ctx := locale(t)
	radios := Radios{ID: "r", Legend: Raw("Outcome"), Error: Raw("Choose."), Options: []Option{{Value: "a", Label: Raw("A"), Selected: true}}}
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"data":      {Data("<b>x"), []string{`<bdi translate="no" hx-disable>&lt;b&gt;x</bdi>`}},
		"data link": {DataLink{Text: "Acme", Href: "javascript:x"}, []string{`href="about:invalid#TemplFailedSanitizationURL"`, `<bdi translate="no" hx-disable>Acme</bdi>`}},
		"frame":     {Frame{Src: "/d", Title: Raw("Document")}, []string{`<iframe class="erp-frame" sandbox=""`, `src="/d"`, `title="Document"`}},
		"lazy":      {Lazy{Href: "/o", Label: Raw("Show")}, []string{`hx-get="/o"`, `hx-trigger="load"`, `hx-swap="outerHTML"`, `href="/o"`}},
		"radios":    {radios, []string{`aria-describedby="r-error"`, `id="r-a"`, `name="r"`, ` checked`, `id="r-error"`}},
		"radios plain": {Radios{ID: "r", Name: "outcome", Legend: Raw("Outcome"), Options: []Option{{Value: "a", Label: Raw("A")}}},
			[]string{`<fieldset class="erp-fieldset">`, `name="outcome"`}},
		"check": {Check{ID: "c", Name: "n", Value: "2", Label: Raw("Leave out"), Attrs: templ.Attributes{"hx-trigger": "change"}},
			[]string{`type="checkbox"`, `value="2"`, `hx-trigger="change"`}},
		"fieldset": {Fieldset{Legend: Raw("Line 1"), Hidden: []Hidden{{Name: "from", Value: "1"}}, Fields: []Field{{ID: "f", Label: Raw("F")}}, Below: Raw("below")},
			[]string{`name="from"`, `id="f"`, "below"}},
		"region": {Region{ID: "items", Body: Raw("x")}, []string{`<div class="erp-region" id="items">`}},
		"swap":   {Region{Swap: "innerHTML:#b"}, []string{`hx-swap-oob="innerHTML:#b"`}},
		"table": {Table{Caption: Raw("Lines"), Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("1")}}}},
			[]string{`<div class="erp-table-wrap" aria-label="Lines" role="region" tabindex="0">`}},
		"inline form": {InlineForm{Action: "/post", CSRF: "c", Hidden: []Hidden{{Name: "if_match", Value: "1"}}, Note: Raw("note"), Body: Raw("body"), Actions: Raw("go")},
			[]string{`action="/post"`, `method="post"`, `name="csrf_token" type="hidden" value="c"`, `name="if_match"`, "<p>note</p>", `<div class="erp-row">go</div>`}},
		"datalist": {Datalist{ID: "l", Options: []Option{{Value: "1", Label: Raw("One")}}}, []string{`<datalist translate="no" id="l">`, `<option value="1">`}},
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, tc.c)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("got %s, want it to hold %s", got, want)
				}
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if err := tc.c.Render(cancelled, &bytes.Buffer{}); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled: got %v, want context.Canceled", err)
			}
		})
	}
	if got := html(t, ctx, radios); strings.Contains(html(t, ctx, Radios{ID: "r", Options: radios.Options}), "aria-describedby") || !strings.Contains(got, "Choose.") {
		t.Errorf("got %s, want the error said and named only where there is one", got)
	}
}
