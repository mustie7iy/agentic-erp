package ds

import (
	"strings"
	"testing"
)

// described is the options as value=label, a chosen one starred.
func described(t *testing.T, options []Option) string {
	t.Helper()
	var out []string
	ctx := locale(t)
	for _, o := range options {
		s := o.Value + "=" + o.Label.String(ctx)
		if o.Selected {
			s = "*" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, "|")
}

// TestChoose: a drop-down's options start with the empty choice, in the
// words of a required or an optional field, but for the one entry of a
// required field that holds nothing, which is chosen; the value the
// field holds is chosen, and one the list does not hold stays as sent.
// An entry no longer chosen anew is left out of a form's list unless
// the field holds it, and kept in a filter's.
func TestChoose(t *testing.T) {
	two := []Entry{{Code: "N30", Name: "30 days"}, {Code: "EUR"}, {Code: "X", Name: "X"}}
	one := []Entry{{Code: "EUR", Name: "Euro"}}
	old := []Entry{{Code: "EA", Name: "Each"}, {Code: "GRO", Name: "Gross", Inactive: true}}
	for name, c := range map[string]struct {
		entries  []Entry
		value    string
		optional bool
		want     string
	}{
		"required, nothing held": {two, "", false, "*=Choose|N30=N30 30 days|EUR=EUR|X=X"},
		"optional, nothing held": {two, "", true, "*=None|N30=N30 30 days|EUR=EUR|X=X"},
		"a value of the list":    {two, "EUR", false, "=Choose|N30=N30 30 days|*EUR=EUR|X=X"},
		"a value of no entry":    {two, "usd", true, "=None|N30=N30 30 days|EUR=EUR|X=X|*usd=usd"},
		"the only entry":         {one, "", false, "*EUR=EUR Euro"},
		"the only, optional":     {one, "", true, "*=None|EUR=EUR Euro"},
		"the only, another held": {one, "CAD", false, "=Choose|EUR=EUR Euro|*CAD=CAD"},
		"an empty list":          {nil, "", false, "*=Choose"},
		"one retired, left out":  {old, "", true, "*=None|EA=EA Each"},
		"one retired, the other": {old, "", false, "*EA=EA Each"},
		"the retired one held":   {old, "GRO", false, "=Choose|EA=EA Each|*GRO=GRO Gross"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := described(t, Choose(c.entries, c.value, c.optional)); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	// A filter's search does not say it is a form's.
	if got := (&Pick{Search: "/lookups/unit", Filter: true}).attrs("f", "unit")["hx-vals"]; got != `{"field":"unit"}` {
		t.Errorf("a filter's search: got it asking %v, want the field alone", got)
	}
	// A filter's drop-down offers every entry, a retired one too.
	if got, want := described(t, Among(old, "", true)), "*=None|EA=EA Each|GRO=GRO Gross"; got != want {
		t.Errorf("a filter: got %s, want %s", got, want)
	}
}

// TestPickField: a field's pick list is a select of its options, marked
// a list; a search is a text input marked a search, with its own list of
// its first matches and the lookup htmx asks as the person types, the
// field's name and the company's field sent with it; a shared list is
// named and not drawn again; and the field of a person who may not read
// the list is a typed input that says so, described by the hint.
func TestPickField(t *testing.T) {
	ctx := locale(t)
	centers := Matches([]Entry{{Code: "CC-1", Name: "<Sales>"}})
	for name, c := range map[string]struct {
		field   Field
		want    []string
		without []string
	}{
		"drop-down": {Field{ID: "term", Label: Raw("Term"), Pick: &Pick{Options: Choose([]Entry{{Code: "N30", Name: "30 days"}}, "", true)}},
			[]string{`<select class="erp-select"`, `data-erp-pick="list"`, `<option value="N30">N30 30 days</option>`}, []string{"<input", "hx-get"}},
		"drop-down of a company's list": {Field{ID: "tax", Name: "exp_tax", Label: Raw("Tax"), Pick: &Pick{Listed: true, Optional: true, Search: "/lookups/tax-code", With: "#company",
			Options: Choose(nil, "", true)}},
			[]string{`<select`, `data-erp-pick="list"`, `hx-get="/lookups/tax-code"`, `hx-trigger="change from:#company"`, `hx-target="this"`, `hx-include="#company"`,
				`hx-vals="{&#34;field&#34;:&#34;exp_tax&#34;,&#34;choose&#34;:&#34;optional&#34;}"`}, []string{"<input", "list="}},
		"required drop-down of a company's list": {Field{ID: "type", Label: Raw("Type"), Pick: &Pick{Listed: true, Search: "/lookups/expense-type", With: "#company"}},
			[]string{`hx-vals="{&#34;field&#34;:&#34;type&#34;,&#34;choose&#34;:&#34;required&#34;}"`}, nil},
		"drop-down without a company": {Field{ID: "unit", Label: Raw("Unit"), Pick: &Pick{Listed: true, Search: "/lookups/unit"}},
			[]string{`<select`, `data-erp-pick="list"`}, []string{"hx-get"}},
		"search": {Field{ID: "center", Name: "exp_center", Label: Raw("Center"), Help: Raw("How"), Value: "CC", Pick: &Pick{Search: "/lookups/cost-center", With: "#company", Options: centers}},
			[]string{`<input`, `type="text"`, `value="CC"`, `data-erp-pick="search"`, `list="center-list"`, `autocomplete="off"`, `hx-get="/lookups/cost-center"`,
				`hx-target="#center-list"`, `hx-swap="innerHTML"`, `hx-trigger="input changed delay:300ms, focus"`, `hx-sync="this:replace"`,
				`hx-vals="{&#34;field&#34;:&#34;exp_center&#34;,&#34;form&#34;:&#34;1&#34;}"`, `hx-include="#company"`, `aria-describedby="center-help"`,
				`<datalist translate="no" id="center-list"><option value="CC-1">CC-1 &lt;Sales&gt;</option></datalist>`}, []string{"<select"}},
		"search of a shared list": {Field{ID: "currency", Label: Raw("Currency"), Pick: &Pick{List: "currencies"}},
			[]string{`data-erp-pick="search"`, `list="currencies"`}, []string{"<datalist", "hx-get", "hx-include"}},
		"search without a company": {Field{ID: "unit", Label: Raw("Unit"), Pick: &Pick{Search: "/lookups/unit"}},
			[]string{`hx-get="/lookups/unit"`, `<datalist translate="no" id="unit-list"></datalist>`}, []string{"hx-include"}},
		"unread": {Field{ID: "center", Label: Raw("Center"), Help: Raw("How"), Pick: &Pick{Unread: true, Search: "/lookups/cost-center"}},
			[]string{`<input`, `data-erp-pick="typed"`, `aria-describedby="center-help center-unread"`,
				`<span class="erp-help" id="center-unread">You may not see this list: type the code.</span>`}, []string{"<select", "hx-get", "list="}},
		"unread, no help": {Field{ID: "center", Label: Raw("Center"), Pick: &Pick{Unread: true}},
			[]string{`aria-describedby="center-unread"`}, nil},
		"no pick list": {Field{ID: "text", Label: Raw("Text")}, []string{`<input`}, []string{"data-erp-pick", "<datalist"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, c.field)
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("got no %s in %s", want, got)
				}
			}
			for _, without := range c.without {
				if strings.Contains(got, without) {
					t.Errorf("got %s in %s, want none", without, got)
				}
			}
			cancelledRefused(t, c.field)
		})
	}
}

// TestPickCells: a line's cell with a pick list is a select of its
// options, an empty list's too; a search is an input with its own list
// in the cell; a cell typed by a person who may not read the list is
// described by the hint, said once for the lines.
func TestPickCells(t *testing.T) {
	cell := func(id string, p *Pick) EditCell { return EditCell{ID: id, Name: "center", Value: "CC-1", Pick: p} }
	lines := EditLines{ID: "l", Title: Raw("Lines"), Columns: []Column{{Label: Raw("Line")}, {Label: Raw("A")}, {Label: Raw("B")}, {Label: Raw("C")}, {Label: Raw("D")}, {Label: Raw("E")}},
		Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{
			cell("list", &Pick{Options: Choose([]Entry{{Code: "CC-1", Name: "Sales"}}, "CC-1", true)}), cell("empty", &Pick{}),
			cell("search", &Pick{Search: "/lookups/cost-center", With: "#company"}), cell("typed1", &Pick{Unread: true}), cell("typed2", &Pick{Unread: true})}}}}
	got := html(t, locale(t), lines)
	for _, want := range []string{
		`<select aria-labelledby="l-r1 l-c1" class="erp-select" data-erp-pick="list" id="list" name="center"><option value="">None</option><option selected value="CC-1">CC-1 Sales</option></select>`,
		`<select aria-labelledby="l-r1 l-c2" class="erp-select" data-erp-pick="list" id="empty" name="center"></select>`,
		`id="search"`, `list="search-list"`, `hx-get="/lookups/cost-center"`, `hx-vals="{&#34;field&#34;:&#34;center&#34;,&#34;form&#34;:&#34;1&#34;}"`, `<datalist translate="no" id="search-list"></datalist>`,
		`id="typed1"`, `data-erp-pick="typed"`, `aria-describedby="l-unread"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got no %s in %s", want, got)
		}
	}
	if n := strings.Count(got, `id="l-unread"`); n != 1 {
		t.Errorf("got the hint %d times, want once for the lines", n)
	}
	cancelledRefused(t, lines)
	plain := EditLines{ID: "p", Title: Raw("Lines"), Columns: []Column{{Label: Raw("Line")}, {Label: Raw("A")}},
		Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{{ID: "a", Name: "account"}}}}}
	if got := html(t, locale(t), plain); strings.Contains(got, "p-unread") || strings.Contains(got, PickAttr) {
		t.Errorf("lines without a pick list: got %s, want no hint and no mark", got)
	}
}

// TestMatchList: the lookup's fragment is the options alone, escaped.
func TestMatchList(t *testing.T) {
	m := MatchList(Matches([]Entry{{Code: "CC-1", Name: "<Sales>"}, {Code: "EUR"}}))
	if got, want := html(t, locale(t), m), `<option value="CC-1">CC-1 &lt;Sales&gt;</option><option value="EUR">EUR</option>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	cancelledRefused(t, m)
}
