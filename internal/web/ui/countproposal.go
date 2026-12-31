package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// RecommendationDecidePath is where a count proposal's decision is sent.
func RecommendationDecidePath(id string) string { return RecommendationPath(id) + "/decide" }

// CountProposalRow is a material the count planning agent proposes to
// count, as the API has it: its number, description and page, its plant
// and storage location by code and the storage location's id, and whether
// it is counted by serial number; Why is the agent's own words.
type CountProposalRow struct {
	Material, Description, Path, Place, Location, Why string
	Serial                                            bool
}

// CountProposalPlace is the count of a proposal's materials at a storage
// location: the place by code and the new count document's form with them.
type CountProposalPlace struct{ Place, Path string }

// CountProposal is what a count proposal's page adds to a
// recommendation's: its materials, the agent's reasons (Unconfirmed: with
// lines whose material or place is not what they say, or could not be
// read, which no count is offered for), the decision (nil
// once decided or for a person who may not decide, Why then saying so),
// the counts an accepted one leads to, what was just done and the API's
// refusal of it.
type CountProposal struct {
	Rows        []CountProposalRow
	Reasons     string
	Unconfirmed bool
	Decide      *RecommendationForm
	Why         i18n.Key
	Counts      []CountProposalPlace
	Done        i18n.Key
	Refusal     *Refusal
}

// countProposalNotices are what was just done, or why it was refused; nil
// for neither.
func countProposalNotices(c CountProposal) templ.Component {
	switch {
	case c.Refusal != nil:
		return RefusalMessage(*c.Refusal)
	case c.Done != "":
		return ds.Message{Tone: ds.Success, Body: ds.M(c.Done)}
	}
	return nil
}

// countProposalCards are the proposal's parts: the count it leads to once
// accepted, its materials, the agent's reasons, and the decision.
func countProposalCards(c CountProposal) []templ.Component {
	var cards []templ.Component
	if len(c.Counts) > 0 {
		cards = append(cards, countProposalNext(c.Counts))
	}
	if len(c.Rows) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CountProposalTitle), Body: ds.Group(ds.Message{Tone: ds.Warning, Body: ds.M(i18n.AgentText)},
			countProposalTable(c.Rows))})
	}
	if c.Reasons != "" {
		said := []templ.Component{ds.Note{Body: ds.Data(c.Reasons), Data: true}}
		if c.Unconfirmed {
			said = append([]templ.Component{ds.Message{Tone: ds.Warning, Body: ds.M(i18n.CountProposalUnconfirmed)}}, said...)
		}
		if len(c.Rows) == 0 {
			said = append([]templ.Component{ds.Message{Tone: ds.Warning, Body: ds.M(i18n.AgentText)}}, said...)
		}
		cards = append(cards, ds.Card{Title: ds.M(i18n.CountProposalReasons), Body: ds.Group(said...)})
	}
	switch {
	case c.Decide != nil:
		cards = append(cards, ds.Card{Title: ds.M(i18n.RecOutcome), Body: ds.Group(ds.Note{Body: ds.M(i18n.CountProposalDecideHint)}, invoiceRecForm(*c.Decide))})
	case c.Why != "":
		cards = append(cards, ds.Card{Title: ds.M(i18n.RecOutcome), Body: ds.M(c.Why)})
	}
	return cards
}

// countProposalNext leads to the new count document's form for each
// storage location, the first the primary one.
func countProposalNext(counts []CountProposalPlace) ds.Card {
	body := []templ.Component{ds.Note{Body: ds.M(i18n.CountProposalNextHint)}}
	for i, p := range counts {
		b := ds.Button{Label: ds.M(i18n.CountProposalCount, p.Place), Icon: "add", Href: p.Path}
		if i == 0 {
			b.Kind = ds.Primary
		}
		body = append(body, b)
	}
	return ds.Card{Title: ds.M(i18n.CountProposalNext), Body: ds.Group(body...)}
}

// countProposalTable are the materials proposed, in the agent's order.
func countProposalTable(rows []CountProposalRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CountProposalTitle),
		Columns: columns([]i18n.Key{i18n.InvCountMaterial, i18n.InvCountDescription, i18n.InvCountLocation, i18n.CountProposalWhy})}
	for _, r := range rows {
		why := templ.Component(ds.Data(r.Why))
		if r.Serial {
			why = ds.Group(why, ds.Note{Body: ds.M(i18n.CountProposalSerial), Muted: true})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Material, r.Path), ds.Data(r.Description), ds.Code(r.Place), why}})
	}
	return t
}
