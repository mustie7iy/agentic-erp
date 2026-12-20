package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GoodsReceipt is one goods movement on the document template: its
// facts, the ways to its order, its journal entry and the movement it
// reverses, its items, and its reversal for a person who may post.
func GoodsReceipt(s Shell, gp GRPage) templ.Component {
	return Screen(s, grDocument(gp))
}

// grDocument fills the document. The reference and the reason are
// another party's or a colleague's words: data.
func grDocument(gp GRPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.GRDocDate), Value: ds.Date(gp.DocDate)}, {Label: ds.M(i18n.GRReference), Value: ds.Data(gp.Reference)}}
	if gp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GRReason), Value: ds.Data(gp.Reason)})
	}
	if gp.MaterialDocument != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GRMaterialDocument), Value: ds.Code(gp.MaterialDocument)})
	}
	if gp.ReversalOfNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GRReversalOf), Value: codeLink(gp.ReversalOfNumber, gp.ReversalOf)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.GRBy), Value: principal(gp.By)}, ds.Fact{Label: ds.M(i18n.GRAt), Value: ds.Date(gp.At.UTC())})
	body := []templ.Component{ds.Card{Title: ds.M(i18n.GRFactsTitle), Body: ds.Facts{Rows: true, Items: facts}}}
	body = append(body, journalLinks(journalLink{gp.Order, i18n.GROrderLink}, journalLink{gp.Entry, i18n.GREntryLink},
		journalLink{gp.ReversalOf, i18n.GRReversalOfLink})...)
	body = append(body, ds.Card{Title: ds.M(i18n.GRItemsTitle), Body: grItems(gp.Items)})
	if gp.Reverse != nil {
		body = append(body, ds.Card{Body: grReverseForm(*gp.Reverse)})
	}
	header := []ds.Fact{{Label: ds.M(i18n.GRPosting), Value: ds.Date(gp.Posting)}}
	if gp.Company != "" {
		header = append([]ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(gp.Company)}}, header...)
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.GRTitle), Href: GoodsReceiptsPath}, {Label: ds.Raw(gp.Number)}},
			Title:      ds.M(i18n.GRDocTitle), Code: gp.Number, Status: grMovement(gp.Movement, gp.Reversal), Facts: ds.Facts{Items: header},
		},
		Notice: journalNotice("gr-done", gp.Done, gp.Refusal),
		Body:   ds.Group(body...),
	}
}

// grItems are the movement's items: each names its order item and links
// to the order, by its number where the page could read it.
func grItems(items []GRItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.GRItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.GRItemNo, i18n.GRItemOrder, i18n.GRItemOrderItem, i18n.GRItemQuantity, i18n.GRItemStockType, i18n.GRItemBatch,
			i18n.GRItemSerials}, i18n.GRItemOrderItem, i18n.GRItemQuantity)}
	for _, it := range items {
		stock := none
		if it.StockType != nil {
			stock = labelMsg(*it.StockType)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), grOrder(it), number(it.OrderItem), ds.Money(it.Quantity.Value, it.Quantity.Unit),
			stock, code(it.Batch), code(strings.Join(it.Serials, " "))}})
	}
	return t
}

// grOrder is an item's order: its number, or the words for it where the
// number is not known, linked for a person who may read orders.
func grOrder(it GRItem) templ.Component {
	label := ds.M(i18n.GROrderUnnamed)
	if it.OrderNumber != "" {
		label = ds.Raw(it.OrderNumber)
	}
	if it.Order == "" {
		return label
	}
	return ds.Link{Label: label, Href: it.Order, Code: it.OrderNumber != ""}
}

// grReverseForm reverses the movement: a real form posting the CSRF
// token, the movement's ETag as If-Match and the form's own idempotency
// key, with the reversal's posting date. A reversal is not undone, so
// its button is the danger kind.
func grReverseForm(f GRReverseForm) ds.Form {
	return ds.Form{ID: "gr-reverse", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(i18n.GRReverseTitle), Help: ds.M(i18n.GRReverseHint), Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "gr-reverse-date", Name: FieldPostingDate, Label: ds.M(i18n.GRReverseDate),
				Help: ds.M(i18n.GRReverseDateHint), Value: f.Date, Optional: true}, f.DateError)}}},
		Actions: ds.Button{Label: ds.M(i18n.GRReverseButton), Kind: ds.DangerKind, Submit: true}}
}
