package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// CSRFField is the name of the CSRF token's form field; CSRFHeader the
// header htmx sends it in (ADR-0052 §5).
const (
	CSRFField  = "csrf_token"
	CSRFHeader = "X-CSRF-Token"
)

// Kinds of field.
const (
	TextField     = ""
	DateField     = "date"
	AmountField   = "amount"
	SelectField   = "select"
	CheckboxField = "checkbox"
	TextAreaField = "textarea"
	SearchField   = "search"
)

// Option is one choice of a select field.
type Option struct {
	Value    string
	Label    Msg
	Selected bool
}

// Field is a form field with its label, helper text and error. The label
// is always visible; the error says what to enter ("Enter a posting date
// in an open period"), is tied to the input and marks it invalid. An
// amount is typed as text in the locale's signs (i18n.Locale.Amount reads
// it) beside its currency or unit; the server validates everything, so no
// field uses the browser's own validation.
type Field struct {
	Kind        string // TextField, DateField, AmountField, SelectField, CheckboxField, TextAreaField, SearchField
	ID          string
	Name        string // default: ID
	Label       Msg
	Help        Msg
	Error       Msg
	Required    bool
	Optional    bool // says "(optional)" where most fields are required
	Wide        bool // two columns of the form's grid
	Value       string
	Unit        string // an amount's currency code or unit
	Code        bool   // a code: monospaced
	ReadOnly    bool
	Disabled    bool
	Checked     bool // a checkbox's state
	Placeholder Msg
	Options     []Option
	Pick        *Pick            // a pick list of codes (pick.go): a drop-down, a search, or typed by a person who may not read the list
	Attrs       templ.Attributes // more of the input's attributes: autocomplete, hx-*
}

// Render draws the field.
func (f Field) Render(ctx context.Context, w io.Writer) error {
	if f.Kind == CheckboxField {
		return draw(ctx, w, f.checkbox())
	}
	return draw(ctx, w, f.view())
}

func (f Field) name() string {
	if f.Name == "" {
		return f.ID
	}
	return f.Name
}

func (f Field) fieldClass() templ.Attributes {
	wide := ""
	if f.Wide {
		wide = "erp-span-2"
	}
	return class("erp-field", wide)
}

// described are what every kind of input shares: its id and name, its
// state, and its helper text and error by id.
func (f Field) described(ctx context.Context) templ.Attributes {
	a := merge(templ.Attributes{"id": f.ID, "name": f.name(), "disabled": f.Disabled}, f.Pick.attrs(f.ID, f.name()))
	by := ""
	if !f.Help.Empty() {
		by = f.ID + "-help"
	}
	if f.Pick.mode() == PickTyped {
		by = classes(by, f.ID+"-unread")
	}
	if !f.Error.Empty() {
		by, a["aria-invalid"] = classes(by, f.ID+"-error"), "true"
	}
	if by != "" {
		a["aria-describedby"] = by
	}
	if f.Required {
		a["aria-required"] = "true"
	}
	if !f.Placeholder.Empty() {
		a["placeholder"] = f.Placeholder.String(ctx)
	}
	return merge(a, f.Attrs)
}

// input are a single-line input's attributes.
func (f Field) input(ctx context.Context) templ.Attributes {
	num, code := "", ""
	if f.Kind == AmountField {
		num = "erp-input--num"
	}
	if f.Code {
		code = "erp-input--code"
	}
	a := merge(class("erp-input", num, code), templ.Attributes{"type": "text", "value": f.Value, "readonly": f.ReadOnly})
	switch f.Kind {
	case DateField:
		a["type"] = "date"
	case SearchField:
		a["type"] = "search"
	case AmountField:
		a["inputmode"] = "decimal"
	}
	return merge(a, f.described(ctx))
}

func (f Field) control() templ.Component {
	switch f.Pick.mode() {
	case PickList:
		f.Options = f.Pick.Options
		return f.selectBox()
	case PickSearch:
		return Group(f.textInput(), f.Pick.own(f.ID))
	case PickTyped:
		return Group(f.textInput(), f.Pick.unread(f.ID+"-unread"))
	}
	switch f.Kind {
	case SelectField:
		return f.selectBox()
	case TextAreaField:
		return f.textArea()
	case AmountField:
		return f.amount()
	}
	return f.textInput()
}

func (f Field) group() templ.Attributes {
	a := class("erp-input-group")
	if !f.Error.Empty() {
		a["data-invalid"] = true
	}
	return a
}

func (f Field) mark() templ.Component {
	switch {
	case f.Required:
		return requiredMark()
	case f.Optional:
		return optionalMark()
	}
	return templ.NopComponent
}

func (f Field) help() templ.Component {
	return when(!f.Help.Empty(), fieldHelp(f.ID+"-help", f.Help))
}

func (f Field) problem() templ.Component {
	return when(!f.Error.Empty(), fieldError(f.ID+"-error", f.Error))
}

func (o Option) attrs() templ.Attributes {
	return templ.Attributes{"value": o.Value, "selected": o.Selected}
}

// Hidden is a hidden form field.
type Hidden struct {
	Name  string
	Value string
}

func (h Hidden) attrs() templ.Attributes {
	return templ.Attributes{"type": "hidden", "name": h.Name, "value": h.Value}
}

// Section is a group of a form's fields under a title, with a line on
// what they are.
type Section struct {
	Title  Msg
	Help   Msg
	Fields []Field
}

func (s Section) help() templ.Component { return when(!s.Help.Empty(), paragraph(s.Help)) }

// Form is the form layout: an error summary first (a Danger Message whose
// Items link to the fields), the sections, what follows them (a
// document's lines), and the actions in a bar that stays in view: one
// primary button, the rest default, Cancel last. A form that changes
// state is a POST with the session's CSRF token.
type Form struct {
	ID        string
	Action    string
	Get       bool // a GET form: it reads, and carries no CSRF token
	Multipart bool // it uploads a file
	CSRF      string
	Hidden    []Hidden
	Errors    *Message
	Sections  []Section
	Body      templ.Component
	Note      Msg // beside the actions: "Draft saved 10:42"
	Actions   templ.Component
	Attrs     templ.Attributes
}

// Render draws the form.
func (f Form) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, f.view()) }

func (f Form) attrs() templ.Attributes {
	a := templ.Attributes{"class": "erp-form", "method": "post", "action": href(f.Action), "novalidate": true}
	if f.Get {
		a["method"] = "get"
	}
	if f.Multipart {
		a["enctype"] = "multipart/form-data"
	}
	if f.ID != "" {
		a["id"] = f.ID
	}
	return merge(a, f.Attrs)
}

func (f Form) hidden() []Hidden {
	if f.Get || f.CSRF == "" {
		return f.Hidden
	}
	return append([]Hidden{{Name: CSRFField, Value: f.CSRF}}, f.Hidden...)
}

func (f Form) errors() templ.Component {
	if f.Errors == nil {
		return templ.NopComponent
	}
	m := *f.Errors
	m.Tone = Danger
	return m
}

// Chip is one active filter, with the address of the list without it.
type Chip struct {
	Label  Msg
	Remove string
}

func (c Chip) remove(ctx context.Context) templ.Attributes {
	return templ.Attributes{"href": href(c.Remove), "aria-label": i18n.T(ctx, i18n.DSRemoveFilter, c.Label.String(ctx))}
}

// FilterBar is the filters above a list: a GET form of a few labelled
// fields that the list's address then carries, the button that applies
// them, and under it what is filtered by, each filter removable, with the
// count of what matches. Hidden keeps what is not a filter (the view, the
// sort).
type FilterBar struct {
	Action  string
	Fields  []Field
	Hidden  []Hidden
	Clear   string // the list's address without filters; "": nothing to clear
	Summary Msg    // "37 of 1,284 invoices"
	Chips   []Chip
}

// Render draws the filter bar; without fields, nothing.
func (f FilterBar) Render(ctx context.Context, w io.Writer) error {
	if len(f.Fields) == 0 {
		return nil
	}
	return draw(ctx, w, f.view())
}

func (f FilterBar) attrs(ctx context.Context) templ.Attributes {
	return templ.Attributes{"class": "erp-filterbar", "method": "get", "action": href(f.Action), "role": "search",
		"aria-label": i18n.T(ctx, i18n.DSFilters)}
}

func (f FilterBar) clear() templ.Component {
	return when(f.Clear != "", Button{Label: M(i18n.DSClearFilters), Kind: LinkKind, Size: "xs", Href: f.Clear})
}

func (f FilterBar) chips() templ.Component {
	return when(!f.Summary.Empty() || len(f.Chips) > 0, filterChips(f))
}
