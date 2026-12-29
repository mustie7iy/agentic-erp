package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Movement is one material document on the document template
// (ADR-0085): its number, movement type and key facts in the header,
// what was done or refused, its reversal for a person who may post, its
// facts, the pages it leads to and its lines.
func Movement(s Shell, mp MovementPage) templ.Component {
	return Screen(s, movementDocument(mp))
}

// movementDocument fills the document.
func movementDocument(mp MovementPage) ds.DocumentPage {
	header := []ds.Fact{{Label: ds.M(i18n.MovementCompany), Value: code(mp.Company)}, {Label: ds.M(i18n.MovementPosting), Value: ds.Date(mp.Posting)},
		{Label: ds.M(i18n.MovementYear), Value: number(mp.Year)}}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MovementNav), Href: MovementsPath}, {Label: ds.Raw(mp.Number)}},
			Title:      ds.M(i18n.MovementDocTitle), Code: mp.Number, Status: movementKind(mp.Movement, mp.Reversal), Facts: ds.Facts{Items: header},
		},
		Notice: doneOrRefused("movement-done", mp.Done, mp.Refusal),
		Body:   ds.Group(movementCards(mp)...),
		Lines:  movementLines(mp.Lines, mp.LinePages),
	}
	if mp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: mp.Audit, Icon: "history"}
	}
	return p
}

// movementCards are the document's sections: its reversal first (the
// one decision it takes), its facts, and the pages it leads to.
func movementCards(mp MovementPage) []templ.Component {
	var cards []templ.Component
	if mp.Reverse != nil {
		cards = append(cards, ds.Decisions{Label: ds.M(i18n.MovementActionsTitle), Forms: []ds.ActionForm{movementReverseForm(*mp.Reverse)}})
	}
	cards = append(cards, ds.Card{Title: ds.M(i18n.MovementFactsTitle), Body: movementFacts(mp)})
	return append(cards, journalLinks(journalLink{mp.Entry, i18n.MovementEntryLink}, journalLink{mp.ReversalOf, i18n.MovementReversalOfLink},
		journalLink{mp.ReversedBy, i18n.MovementReversedByLink}, journalLink{mp.Source, i18n.MovementSourceLink})...)
}

// movementFacts are what the document says besides its lines: its text
// and its reversal's reason (a colleague's words: data), what it stands
// for, the documents it reverses and that reverse it and the entry it
// posted, by their numbers, and who posted it when.
func movementFacts(mp MovementPage) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.MovementText), Value: movementText(mp.Text)}}
	if mp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MovementReversalReason), Value: ds.Data(mp.Reason)})
	}
	for _, f := range []struct {
		label i18n.Key
		value string
	}{{i18n.MovementReference, mp.Reference}, {i18n.MovementReversalOf, mp.OfNumber},
		{i18n.MovementReversedBy, mp.ByNumber}, {i18n.MovementEntry, mp.EntryNumber}} {
		if f.value != "" {
			facts = append(facts, ds.Fact{Label: ds.M(f.label), Value: ds.Code(f.value)})
		}
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.MovementBy), Value: principal(mp.By)}, ds.Fact{Label: ds.M(i18n.MovementAt), Value: ds.DateTime(mp.At)})
	return ds.Facts{Rows: true, Items: facts}
}

// movementLines are the document's lines, each a stock effect at a
// storage location: the material linked to its page where the person
// may open it, then first what a reader looks for, the quantity in the
// base unit (signed) and as entered and the value it moved, then where.
// Descriptions and names are data. A document of more lines than a page
// shows says which it shows and leads to the others.
func movementLines(lines []MovementLine, pages MovementLinePages) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.MovementLinesTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.MovementItem, i18n.MovementMaterial, i18n.MovementDescription, i18n.MovementQuantity,
			i18n.MovementEntered, i18n.MovementAmount, i18n.MovementDifference, i18n.MovementStockType, i18n.MovementPlant, i18n.MovementLocation,
			i18n.MovementCenter, i18n.MovementBatch, i18n.MovementReason},
			i18n.MovementItem, i18n.MovementQuantity, i18n.MovementEntered, i18n.MovementAmount, i18n.MovementDifference),
	}
	for _, l := range lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(l.No), number(l.Item), codeLink(l.Material, l.MaterialRef), ds.Data(l.Description),
			ds.Money(l.Quantity.Value, l.Quantity.Unit), ds.Money(l.Entered.Value, l.Entered.Unit), optionalMoney(l.Amount), optionalMoney(l.Difference),
			movementStock(l), ds.Data(l.Plant), ds.Data(l.Location), code(l.Center), code(l.Batch), movementReason(l.Reason)}})
	}
	if pages.Total > len(lines) {
		t.Pagination = ds.Pagination{Range: ds.M(i18n.MovementLinesRange, pages.From, pages.From+len(lines)-1, pages.Total), Prev: pages.Prev,
			Next: pages.Next}
	}
	return &ds.LineItems{Table: t}
}

// movementStock is a line's stock type in words, and that it moves
// stock in transit where it does.
func movementStock(l MovementLine) templ.Component {
	if l.InTransit {
		return ds.Group(labelMsg(l.StockType), ds.Value(" "), ds.Tag{Label: ds.M(i18n.MovementInTransit)})
	}
	return labelMsg(l.StockType)
}

// movementReason is a line's reason, its code and its description as
// the configuration names it, or the dash.
func movementReason(reason string) templ.Component {
	if reason == "" {
		return none
	}
	return ds.Data(reason)
}

// movementReverseForm reverses the document as a whole: a real form
// posting the CSRF token, the document's ETag as If-Match and the form's
// own idempotency key, with the reversal's reason where the
// configuration asks for one. A reversal is not undone, so its button is
// the danger kind, and its help says what it posts.
func movementReverseForm(f MovementReverseForm) ds.ActionForm {
	return ds.ActionForm{ID: "movement-reverse", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.MovementReverseHint),
		Fields: []ds.Field{picked(msgError(ds.Field{ID: "movement-reverse-reason", Name: FieldMovementReason, Label: ds.M(i18n.MovementReverseReason),
			Help: ds.M(i18n.MovementReverseReasonHint), Value: f.Reason, Code: true, Optional: true,
			Attrs: templ.Attributes{"autocomplete": "off", "translate": "no"}}, f.ReasonError), f.Reasons.Choose(f.Reason, true, ""))},
		Submit: ds.Button{Label: ds.M(i18n.MovementReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "movement-reverse-button"}}}
}
