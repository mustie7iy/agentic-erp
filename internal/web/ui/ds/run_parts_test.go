package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// runParts are the templates of the components a document's actions and
// a job's progress are made of (ActionForm, Paragraph, Hint, Progress,
// Live, Poll, Check), each rendered alone.
func runParts() map[string]templ.Component {
	return map[string]templ.Component{
		"action form": actionFormExhibit().View, "hint": Hint(Raw("h")), "paragraph": Paragraph(Raw("p")),
		"progress": Progress{Label: Raw("4 of 10"), Done: 4, Total: 10}, "live": Live{Body: Raw("s")}, "poll": Poll{Href: "/x", Body: Raw("s")},
		"check": Check{ID: "c", Name: "n", Value: "v", Label: Raw("l")},
	}
}

// TestRunPartsRender: each renders, returns a refused write's error at
// every write, and refuses a cancelled request before writing.
func TestRunPartsRender(t *testing.T) {
	ctx := locale(t)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for name, c := range runParts() {
		t.Run(name, func(t *testing.T) {
			if got := html(t, ctx, c); got == "" {
				t.Fatal("rendered nothing")
			}
			for n := 0; ; n++ {
				if n > 400 {
					t.Fatal("no render succeeded within 400 writes")
				}
				err := c.Render(ctx, &failAfter{n: n})
				if err == nil {
					break
				}
				if !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
			}
			var out bytes.Buffer
			// templ's generated code replaces nil children with none.
			if err := c.Render(templ.WithChildren(ctx, nil), &out); err != nil {
				t.Errorf("render with nil children: %v", err)
			}
			if err := c.Render(cancelled, &out); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled: got %v, want context.Canceled", err)
			}
		})
	}
}

// TestRunParts: an action's form always posts the CSRF token, before its
// own hidden fields; a progress bar's value is an attribute and never a
// style; a status region holds its poll, which asks every two seconds
// and is replaced by its answer; a lazy link is followed once the page
// loaded; a box carries its own value and is marked invalid by what
// describes it; a table's frame is a tab stop, and a region when the
// table is named.
func TestRunParts(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
		not  []string
	}{
		"action form": {ActionForm{Action: "/x", CSRF: "t1", Hidden: []Hidden{{Name: "if_match", Value: `"3"`}}, Help: Raw("why"), Actions: Button{Label: Raw("Go"), Submit: true}},
			[]string{`method="post"`, `action="/x"`, `<input name="csrf_token" type="hidden" value="t1"><input name="if_match" type="hidden" value="&#34;3&#34;">`, `<p class="erp-muted">why</p>`, `type="submit"`}, nil},
		"action form bare": {ActionForm{Action: "/x"}, []string{`name="csrf_token"`}, []string{"erp-muted"}},
		"progress": {Progress{Label: Raw("4 of 10"), Done: 4, Total: 10}, []string{`<progress`, `value="4"`, `max="10"`, `aria-label="4 of 10"`, `class="erp-progress-track"`},
			[]string{"style="}},
		"live":  {Live{Body: Poll{Href: "/p?shown=1", Body: Raw("s")}}, []string{`<div class="erp-stack" role="status"><div class="erp-stack"`, `hx-get="/p?shown=1"`, `hx-trigger="every 2s"`, `hx-swap="outerHTML"`}, nil},
		"lazy":  {Button{Label: Raw("Show"), Href: "/f", Attrs: Lazy("/f")}, []string{`href="/f"`, `hx-get="/f"`, `hx-trigger="load"`, `hx-swap="outerHTML"`}, nil},
		"check": {Check{ID: "c1", Name: "n", Value: "v:1", Label: Code("DP1"), Checked: true}, []string{`type="checkbox"`, `id="c1"`, `name="n"`, `value="v:1"`, ` checked`, "DP1"}, []string{"aria-invalid"}},
		"table frame": {Table{Caption: Raw("Payments"), Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("1")}}}},
			[]string{`<div aria-label="Payments" class="erp-table-wrap" role="region" tabindex="0">`}, nil},
		"table frame unnamed": {Table{Columns: []Column{{Label: Raw("A")}}}, []string{`<div class="erp-table-wrap" tabindex="0">`}, []string{"role="}},
		"check in error":      {Check{ID: "c1", Name: "n", Value: "v", DescribedBy: "e"}, []string{`aria-describedby="e"`, `aria-invalid="true"`}, []string{" checked"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, tc.c)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("want %q in %q", want, got)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("want no %q in %q", not, got)
				}
			}
		})
	}
}
