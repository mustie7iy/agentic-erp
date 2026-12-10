package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// runParts are the templates of the components a job's progress and a
// table's choices are made of (Progress, Check), each rendered alone.
func runParts() map[string]templ.Component {
	return map[string]templ.Component{
		"progress": Progress{Label: Raw("4 of 10"), Done: 4, Total: 10},
		"check":    Check{ID: "c", Name: "n", Value: "v", Label: Raw("l")},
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

// TestRunParts: a progress bar's value is an attribute and never a
// style; a box carries its own value and is marked invalid by what
// describes it.
func TestRunParts(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
		not  []string
	}{
		"progress": {Progress{Label: Raw("4 of 10"), Done: 4, Total: 10}, []string{`<progress`, `value="4"`, `max="10"`, `aria-label="4 of 10"`, `class="erp-progress-track"`},
			[]string{"style="}},
		"check":          {Check{ID: "c1", Name: "n", Value: "v:1", Label: Code("DP1"), Checked: true}, []string{`type="checkbox"`, `id="c1"`, `name="n"`, `value="v:1"`, ` checked`, "DP1"}, []string{"aria-invalid"}},
		"check in error": {Check{ID: "c1", Name: "n", Value: "v", DescribedBy: "e"}, []string{`aria-describedby="e"`, `aria-invalid="true"`}, []string{" checked"}},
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
