package ds

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// Suggestions are values a text input offers as the person types (a
// company's accounts by number): the browser's own list, which needs no
// script. An input takes them by its list attribute
// (Field.Attrs or EditCell.Attrs: "list": ID); any other value may still
// be typed, and the server validates it. They are data, never
// translated.
type Suggestions struct {
	ID      string
	Options []Option // Value is what is filled in, Label what is shown beside it
}

// Render draws the list, which shows nothing by itself.
func (s Suggestions) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, s.view()) }

func (s Suggestions) option(i int) templ.Attributes {
	return templ.Attributes{"value": s.Options[i].Value}
}

// suggestionsExhibit is the gallery's entry: an account's field with a
// company's accounts suggested.
func suggestionsExhibit() Exhibit {
	return Exhibit{"Suggestions", Group(
		Field{ID: "gallery-account", Label: Raw("Account"), Code: true, Attrs: templ.Attributes{"list": "gallery-accounts", "autocomplete": "off"}},
		Suggestions{ID: "gallery-accounts", Options: []Option{{Value: "520000", Label: Raw("520000 Office supplies")}, {Value: "100000", Label: Raw("100000 Bank")}}})}
}
