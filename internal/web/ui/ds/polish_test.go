package ds

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// TestTableCollapse: a column of text empty on every row is left out,
// with its foot's empty cell; the first column, a numeric one, a sortable one,
// one the foot fills and one with a control, an icon or any text are
// kept (polish 2).
func TestTableCollapse(t *testing.T) {
	ctx := locale(t)
	t.Run("columns", func(t *testing.T) {
		got := html(t, ctx, Table{
			Columns: []Column{{Label: Raw("First")}, {Label: Raw("Empty")}, {Label: Raw("Dash")}, {Label: Raw("Sum"), Numeric: true}, {Label: Raw("Sorted"), Sort: "/s"},
				{Label: Raw("Footed")}, {Label: Raw("Control")}, {Label: Raw("Text")}},
			Rows: []Row{{Cells: []templ.Component{nil, nil, Data(""), nil, nil, nil, Button{Label: Raw("Go")}, Raw("t")}},
				{Cells: []templ.Component{nil, Raw(" "), Dash, nil, nil, nil, nil, nil, Raw("beyond")}}},
			Foot: []templ.Component{nil, nil, nil, nil, nil, Raw("f")},
		})
		for _, want := range []string{">First<", ">Sum<", ">Sorted<", ">Footed<", ">Control<", ">Text<", "beyond"} {
			if !strings.Contains(got, want) {
				t.Errorf("got %s, want %s kept", got, want)
			}
		}
		for _, not := range []string{">Empty<", ">Dash<"} {
			if strings.Contains(got, not) {
				t.Errorf("got %s, want %s left out", got, not)
			}
		}
	})
	t.Run("a cell that fails", func(t *testing.T) {
		boom := errors.New("boom")
		err := Table{Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{templ.ComponentFunc(func(context.Context, io.Writer) error { return boom })}}}}.
			Render(ctx, io.Discard)
		if !errors.Is(err, boom) {
			t.Errorf("got %v, want the cell's error", err)
		}
	})
	t.Run("blank", func(t *testing.T) {
		for html, want := range map[string]bool{"": true, "<bdi>–</bdi>": true, "<span>\n</span>": true, "<svg></svg>": false, "<input>": false, "a": false} {
			if got := blank(html); got != want {
				t.Errorf("blank(%q): got %v, want %v", html, got, want)
			}
		}
	})
}

// TestPolishValues: a party's number stands under its name, or alone
// for a party the API did not name; an excerpt keeps the whole text in
// its title; actions are links set apart, none nothing.
func TestPolishValues(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		c    templ.Component
		want string
	}{
		"party linked":    {Party{Name: "Tyrell", Number: "BP1", Href: "/s"}, `<a class="erp-link" href="/s"><bdi class="erp-data" translate="no" hx-disable>Tyrell</bdi></a><small class="erp-sub"><bdi class="erp-code" translate="no">BP1</bdi></small>`},
		"party plain":     {Party{Name: "Tyrell"}, `<bdi class="erp-data" translate="no" hx-disable>Tyrell</bdi>`},
		"party unnamed":   {Party{Number: "id-1", Href: "/s"}, `<a class="erp-link" href="/s"><bdi class="erp-data" translate="no" hx-disable>id-1</bdi></a>`},
		"excerpt":         {Excerpt(`a "b" <c>`), `<bdi class="erp-data erp-excerpt" translate="no" hx-disable title="a &#34;b&#34; &lt;c&gt;">a &#34;b&#34; &lt;c&gt;</bdi>`},
		"excerpt empty":   {Excerpt(""), `<bdi class="erp-data" translate="no" hx-disable>–</bdi>`},
		"actions":         {Actions{{Label: Raw("A"), Href: "/a"}, {Label: Raw("B"), Href: "/b"}}, `<span class="erp-actions"><a class="erp-link" href="/a">A</a><a class="erp-link" href="/b">B</a></span>`},
		"actions, none":   {Actions{}, ``},
		"decisions, none": {Decisions{}, ``},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, ctx, tc.c); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
	if got := html(t, ctx, Party{Name: "N", Number: "1"}); strings.Contains(got, "erp-link") {
		t.Errorf("got %s, want no link without Href", got)
	}
}
