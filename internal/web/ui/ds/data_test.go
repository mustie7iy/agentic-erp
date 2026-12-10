package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// TestDataAndFormParts: another party's text as a link is escaped, never
// translated and inert to htmx; a frame is sandboxed; a check takes more
// attributes; a group of fields carries its hidden fields and what is
// below; and each refuses a cancelled request.
func TestDataAndFormParts(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"data link": {DataLink{Text: "Acme", Href: "javascript:x"}, []string{`href="about:invalid#TemplFailedSanitizationURL"`, `<bdi class="erp-data" translate="no" hx-disable>Acme</bdi>`}},
		"frame":     {Frame{Src: "/d", Title: Raw("Document")}, []string{`<iframe class="erp-frame" sandbox=""`, `src="/d"`, `title="Document"`}},
		"check": {Check{ID: "c", Name: "n", Value: "2", Label: Raw("Leave out"), Attrs: templ.Attributes{"hx-trigger": "change"}},
			[]string{`type="checkbox"`, `value="2"`, `hx-trigger="change"`}},
		"fieldset": {Fieldset{Legend: Raw("Line 1"), Hidden: []Hidden{{Name: "from", Value: "1"}}, Fields: []Field{{ID: "f", Label: Raw("F")}}, Below: Raw("below")},
			[]string{`name="from"`, `id="f"`, "below"}},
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
}
