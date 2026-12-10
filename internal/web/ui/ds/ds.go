// Package ds is the ERP design system (Carbon × Fluent, ADR-0085) as typed
// templ components: the application shell, the components of a screen and
// the four page templates (list, document, form, dashboard) every screen
// of the web workspace is built from (ADR-0052 §4). The classes it writes
// are those of internal/web/static/css/erpds.css, on the tokens of
// tokens.css; nothing here carries a colour, a size or a style of its own,
// and no element carries an inline style or handler (the workspace's
// Content Security Policy refuses both, ADR-0052 §8).
//
// A component is a struct that renders itself (it is a templ.Component):
// a screen fills its fields and puts it in a template's slot. Text is a
// Msg: a catalog message (M) or a value shown as it is (Raw), escaped
// either way. Amounts are the API's decimal strings and never pass through
// a floating-point number (ADR-0005); charts take integers.
//
// As in package ui, the generated code counts in the 100% coverage gate,
// so templates write text only through components, set dynamic attributes
// only through the attribute spreads built in Go, and take their content
// as component fields, never as children blocks.
package ds

//go:generate go tool templ generate

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Msg is a text of the interface: a message of the catalog with its
// arguments, or a value (a name, a number, a code) shown as it is. It
// renders itself, escaped.
type Msg struct {
	Key  i18n.Key
	Args []any
	Text string // shown when Key is ""
}

// M is the catalog's message for k.
func M(k i18n.Key, args ...any) Msg { return Msg{Key: k, Args: args} }

// Raw is a value shown as it is.
func Raw(s string) Msg { return Msg{Text: s} }

// Dash stands for a value that is empty: an en dash.
var Dash = Raw("–")

// OrDash is the value, or the dash when it is empty.
func OrDash(s string) Msg {
	if s == "" {
		return Dash
	}
	return Raw(s)
}

// Empty reports whether the text is none.
func (m Msg) Empty() bool { return m.Key == "" && m.Text == "" }

// String is the text in the request's locale.
func (m Msg) String(ctx context.Context) string {
	if m.Key == "" {
		return m.Text
	}
	return i18n.T(ctx, m.Key, m.Args...)
}

// Render writes the text, escaped.
func (m Msg) Render(ctx context.Context, w io.Writer) error {
	return write(w, templ.EscapeString(m.String(ctx)))
}

// T writes the message for k in the request's locale, escaped.
func T(k i18n.Key, args ...any) templ.Component { return M(k, args...) }

// Value writes s, escaped.
func Value(s string) templ.Component { return Raw(s) }

// Text writes the string value gives, escaped.
func Text(value func(context.Context) string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		return write(w, templ.EscapeString(value(ctx)))
	})
}

// write writes s, naming the package in a failure.
func write(w io.Writer, s string) error {
	if _, err := io.WriteString(w, s); err != nil {
		return fmt.Errorf("ds: write: %w", err)
	}
	return nil
}

// slot is a template's optional content: nothing when the screen gave none.
func slot(c templ.Component) templ.Component {
	if c == nil {
		return templ.NopComponent
	}
	return c
}

// when is c when on, else nothing.
func when(on bool, c templ.Component) templ.Component {
	if !on {
		return templ.NopComponent
	}
	return c
}

// Group renders components one after another.
func Group(cs ...templ.Component) templ.Component { return templ.Join(cs...) }

// class is a class attribute of the names that are not empty.
func class(names ...string) templ.Attributes {
	return templ.Attributes{"class": classes(names...)}
}

// classes joins the names that are not empty.
func classes(names ...string) string {
	var out []string
	for _, n := range names {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// mod is a block's modifier class ("erp-tag--success"), or none.
func mod(block, modifier string) string {
	if modifier == "" {
		return ""
	}
	return block + "--" + modifier
}

// href is an href, sanitised by templ (a javascript: URL becomes
// about:invalid).
func href(path string) string { return string(templ.URL(path)) }

// merge is a's attributes with each of more's over them.
func merge(a templ.Attributes, more ...templ.Attributes) templ.Attributes {
	for _, m := range more {
		for k, v := range m {
			a[k] = v
		}
	}
	return a
}

// idAttr is an id attribute.
func idAttr(id string) templ.Attributes { return templ.Attributes{"id": id} }

// Tones are the states a tag, a status or a message can say; the word or
// icon beside the colour says it too (never colour alone).
const (
	Neutral = ""
	Info    = "info"
	Success = "success"
	Warning = "warning"
	Severe  = "severe"
	Danger  = "danger"
)

// toneIcons are the solid icons of the tones.
var toneIcons = map[string]string{Neutral: "circle", Info: "info", Success: "checkmark-circle", Warning: "warning", Severe: "warning", Danger: "error-circle"}

// toneIcon is the tone's solid icon; an unknown tone's is the neutral one.
func toneIcon(tone string) templ.Component {
	name, ok := toneIcons[tone]
	if !ok {
		name = toneIcons[Neutral]
	}
	return Glyph{Name: name, Filled: true, Small: true}
}

// draw renders a component's template, naming the package in a failure.
func draw(ctx context.Context, w io.Writer, c templ.Component) error {
	if err := c.Render(ctx, w); err != nil {
		return fmt.Errorf("ds: render: %w", err)
	}
	return nil
}
