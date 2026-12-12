package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Quotation is one quotation on the document template (ADR-0067 §2,
// ADR-0085): what is offered to whom and until when, its items with the
// API's net values, the customer's answer while it is open (accepted, the
// page's one primary action; declined, a destructive one), its revision,
// the sales orders made from it and its revisions with what each changed.
func Quotation(s Shell, qp QuotationPage) templ.Component {
	return Screen(s, quotationDocument(qp))
}

// quotationDocument fills the document.
func quotationDocument(qp QuotationPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.QuotationNav), Href: QuotationsPath}, {Label: ds.M(i18n.QuotationTitle)}},
			Title:      ds.M(i18n.QuotationTitle), Code: qp.Number, Status: labelTag(qp.Status, quotationTone(qp.Status)),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.QuotationCustomer), Value: party(qp.Customer)},
				{Label: ds.M(i18n.InvoiceCompany), Value: party(qp.Company)},
				{Label: ds.M(i18n.QuotationDate), Value: ds.Date(qp.Date)},
				{Label: ds.M(i18n.QuotationValidUntil), Value: ds.Date(qp.ValidUntil)},
				{Label: ds.M(i18n.QuotationNet), Value: ds.Amount{Value: qp.Net.Amount, Currency: qp.Net.Currency, Large: true}},
				{Label: ds.M(i18n.QuotationRevision), Value: number(qp.Revision)},
			}},
		},
		Notice: doneOrRefused("quotation-done", qp.Done, qp.Refusal),
		Lines:  &ds.LineItems{Table: quotationItems(qp.Items), Totals: []ds.Total{{Label: ds.M(i18n.QuotationNet), Value: money(qp.Net), Grand: true}}},
		Body:   ds.Group(quotationCards(qp)...),
	}
	if qp.Revise != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.QuotationReviseButton), Icon: "edit", Href: qp.Revise, Attrs: templ.Attributes{"id": "quotation-revise-button"}}
	}
	return p
}

// quotationItems are the quotation's items as the API values them: the
// quantity in its unit, the unit price per its price unit and where it
// came from, the net value, the revenue account and the tax code. What
// is sold is the person's text: data.
func quotationItems(items []QuotationItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.QuotationItems), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.QuotationItemKey, i18n.QuotationItemDescription, i18n.LineQuantity, i18n.QuotationItemPrice,
			i18n.QuotationItemPriceUnit, i18n.QuotationItemSource, i18n.QuotationNet, i18n.QuotationItemAccount, i18n.LineTaxCode},
			i18n.LineQuantity, i18n.QuotationItemPrice, i18n.QuotationItemPriceUnit, i18n.QuotationNet)}
	for _, it := range items {
		tax := codeOrNone(it.TaxCode)
		if it.TaxArea != "" {
			tax = ds.Group(codeOrNone(it.TaxCode), ds.Value(" "), ds.Code(it.TaxArea))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), code(it.Key), ds.Data(it.Description), ds.Money(it.Quantity, it.Unit),
			money(it.Price), number(it.PriceUnit), labelMsg(it.Source), money(it.Net), ds.Data(it.Account), tax}})
	}
	return t
}

// quotationCards are the quotation's sections: the customer's answer, the
// orders made from it, its revisions and its audit trail.
func quotationCards(qp QuotationPage) []templ.Component {
	var cards []templ.Component
	switch {
	case qp.Accept != nil || qp.Decline != nil:
		cards = append(cards, ds.Card{Title: ds.M(i18n.QuotationAnswerTitle), Body: ds.Group(quotationAnswers(qp)...)})
	case qp.Why != "":
		cards = append(cards, ds.Card{Title: ds.M(i18n.QuotationAnswerTitle), Body: ds.Note{Body: ds.M(qp.Why)}})
	}
	if qp.OrdersShown {
		cards = append(cards, ds.Card{Title: ds.M(i18n.QuotationOrdersTitle), Body: quotationOrders(qp)})
	}
	cards = append(cards, ds.Card{Title: ds.M(i18n.QuotationRevisionsTitle), Body: quotationRevisions(qp)})
	return append(cards, journalLinks(journalLink{qp.Audit, i18n.AuditLink})...)
}

// quotationAnswers record the customer's answer: accepted, the page's
// primary action; declined, which cannot be undone. Each is a real form
// posting the CSRF token, the quotation's ETag as If-Match and its own
// idempotency key; neither takes a text.
func quotationAnswers(qp QuotationPage) []templ.Component {
	var out []templ.Component
	if a := qp.Accept; a != nil {
		out = append(out, ds.ActionForm{ID: "quotation-accept", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.QuotationAcceptHint), Submit: ds.Button{Label: ds.M(i18n.QuotationAcceptButton), Kind: ds.Primary,
				Attrs: templ.Attributes{"id": "quotation-accept-button"}}})
	}
	if d := qp.Decline; d != nil {
		out = append(out, ds.ActionForm{ID: "quotation-decline", Action: d.Action, CSRF: d.CSRF, Hidden: sentHidden(d.ETag, d.Key),
			Help: ds.M(i18n.QuotationDeclineHint), Submit: ds.Button{Label: ds.M(i18n.QuotationDeclineButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "quotation-decline-button"}}})
	}
	return out
}

// quotationOrders are the sales orders made from the quotation, each
// linked to its page; none yet, an accepted quotation offers to make it
// (createSalesOrder with the quotation alone: the API copies the rest)
// to a person who may.
func quotationOrders(qp QuotationPage) templ.Component {
	if qp.OrdersRefusal != nil {
		return RefusalMessage(*qp.OrdersRefusal)
	}
	if len(qp.Orders) == 0 {
		empty := ds.Empty{Icon: "handshake", Title: ds.M(i18n.QuotationOrdersEmpty), Body: ds.M(i18n.QuotationOrdersEmptyBody)}
		if a := qp.NewOrder; a != nil {
			empty.Actions = ds.ActionForm{ID: "quotation-order", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden("", a.Key),
				Help: ds.M(i18n.QuotationMakeOrderHint), Submit: ds.Button{Label: ds.M(i18n.QuotationMakeOrder), Kind: ds.Primary,
					Attrs: templ.Attributes{"id": "quotation-order-button"}}}
		}
		return empty
	}
	t := ds.Table{Caption: ds.M(i18n.QuotationOrdersTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.QuotationOrderNumber, i18n.QuotationOrderDate, i18n.QuotationNet, i18n.PeriodStatus}, i18n.QuotationNet)}
	for _, o := range qp.Orders {
		t.Rows = append(t.Rows, ds.Row{Href: o.Path, Cells: []templ.Component{ds.Code(o.Number), ds.Date(o.Date), money(o.Net), labelTag(o.Status, ds.Neutral)}})
	}
	return t
}

// quotationRevisions are the quotation's revisions, the latest first,
// each with who made it, when and why (a person's text: data), its net
// value and validity before and after, then the items they changed.
func quotationRevisions(qp QuotationPage) templ.Component {
	if qp.RevisionsRefusal != nil {
		return RefusalMessage(*qp.RevisionsRefusal)
	}
	t := ds.Table{Caption: ds.M(i18n.QuotationRevisionsTitle), Density: "compact", Pagination: ds.Pagination{Next: qp.MoreRevisions},
		Columns: columns([]i18n.Key{i18n.QuotationRevision, i18n.QuotationRevisedAt, i18n.QuotationRevisedBy, i18n.QuotationReason,
			i18n.QuotationNetBefore, i18n.QuotationNetAfter, i18n.QuotationUntilBefore, i18n.QuotationUntilAfter},
			i18n.QuotationNetBefore, i18n.QuotationNetAfter),
		Empty: ds.Empty{Icon: "history", Title: ds.M(i18n.QuotationRevisionsEmpty), Body: ds.M(i18n.QuotationRevisionsEmptyBody)}}
	items := ds.Table{Caption: ds.M(i18n.QuotationRevisedItems), Density: "compact",
		Columns: columns([]i18n.Key{i18n.QuotationRevision, i18n.LineNo, i18n.QuotationItemDescription, i18n.QuotationChange, i18n.QuotationQtyBefore,
			i18n.QuotationQtyAfter, i18n.QuotationNetBefore, i18n.QuotationNetAfter},
			i18n.QuotationQtyBefore, i18n.QuotationQtyAfter, i18n.QuotationNetBefore, i18n.QuotationNetAfter)}
	for _, r := range qp.Revisions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(r.No), ds.DateTime(r.At), party(r.By), ds.Data(r.Reason), money(r.NetBefore),
			money(r.NetAfter), ds.Date(r.UntilBefore), ds.Date(r.UntilAfter)}})
		for _, it := range r.Items {
			items.Rows = append(items.Rows, ds.Row{Cells: []templ.Component{number(r.No), number(it.No), ds.Data(it.Description), labelMsg(it.Change),
				ds.Money(it.QtyBefore, it.UnitBefore), ds.Money(it.QtyAfter, it.Unit), money(it.NetBefore), money(it.NetAfter)}})
		}
	}
	if len(items.Rows) == 0 {
		return t
	}
	return ds.Group(t, items)
}
