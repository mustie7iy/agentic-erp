package ds

import "github.com/a-h/templ"

// Paragraph is a sentence or two of running text in a card or a panel:
// what the section is, or why it holds nothing to do.
func Paragraph(m Msg) templ.Component { return paragraph(m) }

// Hint is a line of secondary text: what an action does, what happens
// next.
func Hint(m Msg) templ.Component { return hint(m) }

func proseExhibit() Exhibit {
	return Exhibit{"Paragraph, Hint", Card{Title: Raw("Second approval"), Body: Group(
		Paragraph(Raw("This run is above the company's limit, so a second person approves its release.")),
		Hint(Raw("The request is decided in the approvals inbox.")))}}
}
