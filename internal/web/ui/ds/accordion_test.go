package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"
)

// folded are the components a screen folds, groups and anchors its
// content with (Accordion, Choices, Note), each rendered alone.
func folded() map[string]templ.Component {
	return map[string]templ.Component{
		"accordion": Accordion{{Summary: Raw("Reject"), Body: Raw("why"), Open: true}, {Summary: Raw("Exclude")}},
		"choices": Choices{ID: "c", Name: "target", Legend: Raw("Clears"), Error: Raw("Choose one."),
			Items: []Choice{{Value: "a", Label: Raw("A"), Checked: true}, {Value: "b"}}},
		"choices plain": Choices{ID: "c", Legend: Raw("Clears"), Items: []Choice{{Value: "a", Label: Raw("A")}}},
		"note":          Note{Body: Raw("text"), Muted: true, Data: true},
		"note plain":    Note{},
	}
}

// TestFoldedRender renders each of them as a page would, then into a
// writer that refuses its first, second, … write until one succeeds, so
// every write's error path in the generated code runs, and with a
// cancelled context, which a template refuses before writing.
func TestFoldedRender(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	// One byte: every write reaches the failing writer at once.
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for name, c := range folded() {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := c.Render(ctx, &out); err != nil || out.Len() == 0 {
				t.Fatalf("render: %v, %d bytes", err, out.Len())
			}
			if err := c.Render(templ.WithChildren(ctx, nil), &out); err != nil {
				t.Errorf("render with nil children: %v", err)
			}
			if err := c.Render(cancelled, &out); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled: got %v, want context.Canceled", err)
			}
			for n := 0; ; n++ {
				if n > 4000 {
					t.Fatal("no render succeeded within 4000 writes")
				}
				var b templruntime.Buffer
				b.Reset(&failAfter{n: n})
				err := c.Render(ctx, &b)
				if err == nil {
					err = b.Flush()
				}
				if err == nil {
					break
				}
				if !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
			}
		})
	}
}

// TestFolded: an accordion is the browser's own disclosure, open where it
// says; a group of choices is a radio group, refused or not, names each
// radio by the group's id and ties its error to the group; another
// party's text in a note is never translated and inert for htmx; a
// region carries its id; an accordion without folds draws nothing.
func TestFolded(t *testing.T) {
	ctx := locale(t)
	parts := folded()
	for name, wants := range map[string][]string{
		"accordion":     {`<div class="erp-accordion"><details open><summary>Reject</summary><div class="erp-accordion-body">why</div></details><details><summary>Exclude</summary>`},
		"choices":       {`<fieldset aria-describedby="c-error" aria-invalid="true" class="erp-fieldset" id="c" role="radiogroup">`, `<input type="radio" checked id="c-0" name="target" translate="no" value="a">`, `id="c-1" name="target" translate="no" value="b"`, `id="c-error"`, "Choose one."},
		"choices plain": {`<fieldset class="erp-fieldset" id="c" role="radiogroup">`, `<input type="radio" id="c-0" name="c" translate="no" value="a">`},
		"note":          {`<p class="erp-note erp-muted" hx-disable translate="no">text</p>`},
		"note plain":    {`<p class="erp-note"></p>`},
	} {
		got := html(t, ctx, parts[name])
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s: got %s, want %s in it", name, got, want)
			}
		}
	}
	if got := html(t, ctx, parts["choices plain"]); strings.Contains(got, "aria-describedby") || strings.Contains(got, "erp-error") ||
		strings.Contains(got, "aria-invalid") {
		t.Errorf("choices without an error: got %s, want no error", got)
	}
	if got := html(t, ctx, Accordion{}); got != "" {
		t.Errorf("an accordion without folds: got %q, want nothing", got)
	}
}
