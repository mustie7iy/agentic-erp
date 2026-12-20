package ds

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// Choice is one thing to choose: its value in the form and what it is,
// which may hold codes and amounts.
type Choice struct {
	Value   string
	Label   templ.Component
	Checked bool
}

// Choices is a group of radio buttons under its legend: one of a few
// things to choose, each said in full. Its error says what to choose and
// is tied to the group. A choice's id is the group's with its position
// ("match-0").
type Choices struct {
	ID     string
	Name   string // default: ID
	Legend Msg
	Error  Msg
	Items  []Choice
}

// Render draws the group.
func (c Choices) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, c.view()) }

// attrs are the group's attributes: always a radio group, so a screen
// reader names the group the same way before and after a refusal;
// refused, marked invalid (aria-invalid, which a fieldset's own role does
// not take) and described by its error, as a refused field is.
func (c Choices) attrs() templ.Attributes {
	a := class("erp-fieldset")
	a["id"], a["role"] = c.ID, "radiogroup"
	if !c.Error.Empty() {
		a["aria-invalid"], a["aria-describedby"] = "true", c.ID+"-error"
	}
	return a
}

// radio are the i-th choice's attributes. The value is what the form
// sends, never translated.
func (c Choices) radio(i int) templ.Attributes {
	name := c.Name
	if name == "" {
		name = c.ID
	}
	return templ.Attributes{"id": c.ID + "-" + strconv.Itoa(i), "name": name, "value": c.Items[i].Value, "checked": c.Items[i].Checked, "translate": "no"}
}

func (c Choices) problem() templ.Component {
	return when(!c.Error.Empty(), fieldError(c.ID+"-error", c.Error))
}
