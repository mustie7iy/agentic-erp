package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// A field whose values are fixed or come from master data is never free
// text (product owner 2026-12-27; ADR-0087): Field.Pick and EditCell.Pick
// make it a pick list, in one of two components.
//
// The drop-down, for a short list: a select of Options (Choose builds
// them: "CODE Name" each, an empty choice, the only allowed value chosen),
// which sends the code.
//
// The search picker, for a long list: a text input with the browser's own
// combobox (an input with a list is one to assistive technology, and
// the arrow keys, Enter and Escape are the browser's), whose list is the
// matches the workspace's lookup answers as the person types the start
// of a code or of a name (Search, read by htmx into the list), or a list
// drawn once for a whole column (List, a Suggestions). It sends the code.
// Without scripts it is a typed field, which the server validates either
// way. A listbox of the design system's own drawing would need a script
// of the pages (static/js, ADR-0085), which this component does not add.
//
// Unread is the person who may not read the list: the field stays typed
// and says so, never an empty drop-down on a field that must be filled.

// PickAttr marks every control a Pick draws, by its component: PickList
// a drop-down, PickSearch a search picker, PickTyped the typed field of
// a person who may not read the list. The guard of typed fields
// (internal/web/ui's TestTypedLookupFields) reads it.
const (
	PickAttr   = "data-erp-pick"
	PickList   = "list"
	PickSearch = "search"
	PickTyped  = "typed"
)

// PickQuery is the lookup's parameter that names the field searching: a
// search sends what was typed under the field's own name, and this says
// which name that is.
const PickQuery = "field"

// PickChoose is the lookup's parameter by which a drop-down asks for its
// options (Choose) in place of a search's matches: PickRequired for the
// empty choice of a required field, PickOptional for an optional one's.
const (
	PickChoose   = "choose"
	PickRequired = "required"
	PickOptional = "optional"
)

// PickForm is the lookup's parameter by which a form's search says so:
// its matches are the entries still chosen anew, since a form refuses
// any other (the picker's rule). A filter's search (Pick.Filter) leaves
// it out and is offered every entry: what exists may name any of them.
const PickForm = "form"

// pickDelay is how long after the last key a search waits before it asks.
const pickDelay = "300ms"

// Pick is a field's pick list.
type Pick struct {
	Options  []Option // a drop-down's choices, or a search's first matches
	Search   string   // the lookup's address (GET): a search's matches, or a drop-down's options for another company
	With     string   // the selector of the company's field, sent with what the lookup is asked
	Listed   bool     // a drop-down although Search is set: its options are asked for again when the company changes
	Optional bool     // a drop-down's empty choice, when it is asked for again, is an optional field's
	List     string   // the id of a list drawn once (Suggestions) that several fields search
	Unread   bool     // the person may not read the list: a typed field that says so
	Filter   bool     // a filter's search: it offers the entries no longer chosen anew too
}

// Entry is one value of a pick list: the code a field sends and the name
// shown beside it. Both are data, never translated. Inactive is an entry
// no longer chosen anew (a retired unit or reason), which what exists
// may still name.
//
// Country is the country an entry is of, for a list narrowed by one, and
// Default the entry a form offers first in it (a tax number's scheme).
type Entry struct {
	Code     string
	Name     string
	Inactive bool
	Country  string
	Default  bool
}

// Current are the entries a form offers: those still chosen anew, and
// the one the field holds (held) though it is chosen no longer, so that
// what a document names is shown as it is and not as another entry. A
// filter offers every entry (Among): what exists may name any of them.
func Current(entries []Entry, held string) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if !e.Inactive || (held != "" && e.Code == held) {
			out = append(out, e)
		}
	}
	return out
}

// label is the entry as a list shows it: its code, then its name.
func (e Entry) label() Msg {
	if e.Name == "" || e.Name == e.Code {
		return Raw(e.Code)
	}
	return Raw(e.Code + " " + e.Name)
}

// Choose are a form's drop-down options of entries, in their order, for
// a field that holds value: the entries still chosen anew (Current). A
// list of one such entry on a required field that
// holds nothing has that entry chosen; every other list starts with the
// empty choice ("Choose" on a required field, "None" on an optional
// one), so nothing is sent that the person did not choose. A value that
// is no entry of the list stays an option of its own, chosen: what the
// person sent is shown as sent, and the server says what is wrong with it.
func Choose(entries []Entry, value string, optional bool) []Option {
	return Among(Current(entries, value), value, optional)
}

// Among is Choose over every entry, one no longer chosen anew too: a
// filter's drop-down, which finds what exists by any of them.
func Among(entries []Entry, value string, optional bool) []Option {
	if len(entries) == 1 && !optional && value == "" {
		return []Option{{Value: entries[0].Code, Label: entries[0].label(), Selected: true}}
	}
	empty := M(i18n.DSPickChoose)
	if optional {
		empty = M(i18n.DSPickNone)
	}
	out, held := []Option{{Value: "", Label: empty, Selected: value == ""}}, value == ""
	for _, e := range entries {
		out = append(out, Option{Value: e.Code, Label: e.label(), Selected: e.Code == value})
		held = held || e.Code == value
	}
	if !held {
		out = append(out, Option{Value: value, Label: Raw(value), Selected: true})
	}
	return out
}

// Matches are a search's options, as the lookup answers them and as a
// list holds them: each entry's code as the value filled in, its code
// and name as what is shown and matched.
func Matches(entries []Entry) []Option {
	out := make([]Option, 0, len(entries))
	for _, e := range entries {
		out = append(out, Option{Value: e.Code, Label: e.label()})
	}
	return out
}

// MatchList is the fragment a lookup answers: the options alone, which
// htmx puts in the searching field's list.
type MatchList []Option

// Render draws the options.
func (m MatchList) Render(ctx context.Context, w io.Writer) error {
	return draw(ctx, w, listOptions(m))
}

// mode is the component the pick draws: PickTyped, PickSearch or
// PickList; "" for a field that is no pick list.
func (p *Pick) mode() string {
	switch {
	case p == nil:
		return ""
	case p.Unread:
		return PickTyped
	case p.Listed:
		return PickList
	case p.Search != "" || p.List != "":
		return PickSearch
	}
	return PickList
}

// listID is the id of the list an input with id searches: the shared
// one, else its own.
func (p *Pick) listID(id string) string {
	if p.List != "" {
		return p.List
	}
	return id + "-list"
}

// attrs are what the pick adds to the control with id and name: its
// mark; for a search the list it offers and the lookup htmx asks when the
// person types or comes to the field (a newer answer replaces one still
// on its way); for a drop-down of a company's list (Search and With) the
// same lookup asked again when the company's field changes, which
// answers the options of the other company.
func (p *Pick) attrs(id, name string) templ.Attributes {
	mode := p.mode()
	if mode == "" {
		return templ.Attributes{}
	}
	a := templ.Attributes{PickAttr: mode}
	switch {
	case mode == PickSearch:
		a["list"], a["autocomplete"], a["translate"] = p.listID(id), "off", "no"
		if p.Search != "" {
			merge(a, p.asks("#"+p.listID(id), "input changed delay:"+pickDelay+", focus", name, ""))
		}
	case mode == PickList && p.Search != "" && p.With != "":
		empty := PickRequired
		if p.Optional {
			empty = PickOptional
		}
		merge(a, p.asks("this", "change from:"+p.With, name, empty))
	}
	return a
}

// asks are htmx's attributes of a control that asks the lookup on
// trigger and puts the answer's options in target: the field's name,
// under which what it holds is sent, the empty choice a drop-down's
// answer starts with or that a form's search asks (PickForm), and the
// company's field.
func (p *Pick) asks(target, trigger, name, empty string) templ.Attributes {
	vals := "{" + strconv.Quote(PickQuery) + ":" + strconv.Quote(name)
	switch {
	case empty != "":
		vals += "," + strconv.Quote(PickChoose) + ":" + strconv.Quote(empty)
	case !p.Filter:
		vals += "," + strconv.Quote(PickForm) + `:"1"`
	}
	a := templ.Attributes{"hx-get": href(p.Search), "hx-target": target, "hx-swap": "innerHTML", "hx-trigger": trigger, "hx-sync": "this:replace",
		"hx-vals": vals + "}"}
	if p.With != "" {
		a["hx-include"] = p.With
	}
	return a
}

// own is the list of a search that shares none: the input's own, which
// holds its first matches and then the lookup's.
func (p *Pick) own(id string) templ.Component {
	if p.mode() != PickSearch || p.List != "" {
		return templ.NopComponent
	}
	return Suggestions{ID: p.listID(id), Options: p.Options}
}

// unread is the hint of a list the person may not read, with id.
func (p *Pick) unread(id string) templ.Component {
	return when(p.mode() == PickTyped, fieldHelp(id, M(i18n.DSPickUnread)))
}

// pickExhibit is the gallery's entry: a drop-down of two payment terms,
// an optional one, a list of one, a search of a company's cost centers,
// the field of a person who may not read them, a lookup's answer, and
// the three in a line's cells.
func pickExhibit() Exhibit {
	terms := []Entry{{Code: "N30", Name: "30 days net"}, {Code: "N60", Name: "60 days net"}}
	centers := Matches([]Entry{{Code: "CC-100", Name: "Marketing"}, {Code: "CC-200", Name: "Sales"}})
	lines := EditLines{ID: "gallery-pick-lines", Title: Raw("Lines"),
		Columns: []Column{{Label: Raw("Line")}, {Label: Raw("Paid in")}, {Label: Raw("Cost center")}, {Label: Raw("Tax code")}},
		Lines: []EditLine{{Head: Raw("Line 1"), Cells: []EditCell{
			{ID: "gallery-pick-currency", Name: "currency", Pick: &Pick{Options: Choose([]Entry{{Code: "AED"}, {Code: "EUR"}}, "", true)}},
			{ID: "gallery-pick-center", Name: "center", Code: true, Pick: &Pick{Search: "/lookups/cost-center", Options: centers}},
			{ID: "gallery-pick-tax", Name: "tax", Code: true, Pick: &Pick{Unread: true}}}}}}
	return Exhibit{"Pick", Group(
		Field{ID: "gallery-term", Label: Raw("Payment term"), Required: true, Pick: &Pick{Options: Choose(terms, "", false)}},
		Field{ID: "gallery-term-optional", Label: Raw("Payment term"), Optional: true,
			Pick: &Pick{Options: Choose(terms, "N60", true), Listed: true, Optional: true, Search: "/lookups/payment-term", With: "#gallery-term"}},
		Field{ID: "gallery-currency", Label: Raw("Currency"), Required: true, Pick: &Pick{Options: Choose([]Entry{{Code: "EUR"}}, "", false)}},
		Field{ID: "gallery-center", Label: Raw("Cost center"), Help: Raw("Type the start of a code or of a name."), Code: true,
			Pick: &Pick{Search: "/lookups/cost-center", With: "#gallery-term", Options: centers}},
		Field{ID: "gallery-center-typed", Label: Raw("Cost center"), Code: true, Pick: &Pick{Unread: true}},
		MatchList(centers), lines)}
}
