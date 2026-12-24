package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// cancelledRefused: a template refuses a cancelled request before writing.
func cancelledRefused(t *testing.T, c templ.Component) {
	t.Helper()
	ctx, cancel := context.WithCancel(locale(t))
	cancel()
	var out bytes.Buffer
	if err := c.Render(ctx, &out); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: got %v, want context.Canceled", err)
	}
}

// TestEditLines: each input is named by its line's and its column's
// headers, described by the lines' help and, in error, by its own error
// under the line, which names the column; a checkbox sends its value; a
// line without errors has no row under it; and a cell beyond the columns
// has no label to say.
func TestEditLines(t *testing.T) {
	lines := EditLines{ID: "l", Title: Raw("Lines"), Help: Raw("How"), Columns: []Column{{Label: Raw("Line")}, {Label: Raw("Account")}, {Label: Raw("Leave out")}},
		Lines: []EditLine{
			{Head: Raw("Line 1"), Cells: []EditCell{{ID: "a1", Name: "account", Value: "520000"}, {ID: "x1", Name: "remove", Value: "1", Check: true}}},
			{Head: Raw("Line 2"), Cells: []EditCell{{ID: "a2", Name: "account", Error: Raw("Enter the account.")}, {ID: "x2", Name: "remove", Value: "2", Check: true}}},
		}}
	got := html(t, locale(t), lines)
	for _, want := range []string{
		`<section class="erp-edit-lines" id="l">`, `<span class="erp-help" id="l-help">`, `<th id="l-c1" scope="col">`, `<th id="l-r2" scope="row">`,
		`aria-describedby="l-help" aria-labelledby="l-r1 l-c1" class="erp-input" id="a1" name="account" type="text" value="520000"`,
		`aria-describedby="l-help a2-error" aria-invalid="true" aria-labelledby="l-r2 l-c1"`,
		`<input aria-labelledby="l-r2 l-c2" id="x2" name="remove" type="checkbox" value="2">`,
		`<td colspan="3"><span class="erp-error" id="a2-error">`, `<b>Account</b> Enter the account.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the lines lack %s:\n%s", want, got)
		}
	}
	if n := strings.Count(got, `class="erp-row-child"`); n != 1 {
		t.Errorf("rows under a line: got %d, want the one of the line in error", n)
	}
	if !lines.label(5).Empty() {
		t.Error("a cell beyond the columns has no label")
	}
	bare := html(t, locale(t), EditLines{ID: "b", Title: Raw("Lines"), Columns: []Column{{Label: Raw("Line")}, {Label: Raw("Amount"), Numeric: true}},
		Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{{ID: "m", Name: "amount", Numeric: true, Code: true}}}}})
	if strings.Contains(bare, "aria-describedby") || !strings.Contains(bare, `class="erp-input erp-input--num erp-input--code"`) {
		t.Errorf("lines without help: got %s, want an amount's input described by nothing", bare)
	}
	chosen := html(t, locale(t), EditLines{ID: "s", Title: Raw("Lines"), Columns: []Column{{Label: Raw("Line")}, {Label: Raw("Location")}},
		Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{{ID: "loc", Name: "location", Value: "ignored", Error: Raw("Choose one."),
			Options: []Option{{Value: "", Label: Raw("None")}, {Value: "sl1", Label: Raw("0001 Main"), Selected: true}}}}}}})
	for _, want := range []string{`<select aria-describedby="loc-error" aria-invalid="true" aria-labelledby="s-r1 s-c1" class="erp-select" id="loc" name="location">`,
		`<option selected value="sl1">0001 Main</option>`} {
		if !strings.Contains(chosen, want) {
			t.Errorf("a cell with options lacks %s:\n%s", want, chosen)
		}
	}
	if strings.Contains(chosen, `value="ignored"`) || strings.Contains(chosen, `type="text"`) {
		t.Errorf("a cell with options: got %s, want its value carried by its options alone", chosen)
	}
	cancelledRefused(t, lines)
}
