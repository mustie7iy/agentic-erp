package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// RfqCompare is the comparison of a request's quotations
// (getRfqComparison, ADR-0069 §7) on the document template: the
// suppliers invited in the API's order with its ranks, each total in the
// quotation's own currency and as the API converted it into the
// company's; the prices of each item, a column a supplier; and the award.
// Every rank, amount and rate is the API's: the page adds, converts and
// compares nothing, and puts no amounts of different currencies
// together.
func RfqCompare(s Shell, c RfqComparisonPage) templ.Component {
	return Screen(s, rfqComparison(c))
}

// rfqComparison fills the document.
func rfqComparison(c RfqComparisonPage) ds.DocumentPage {
	body := []templ.Component{ds.Card{Title: ds.M(i18n.RfqRankingTitle), Body: rfqRanking(c)},
		ds.Card{Title: ds.M(i18n.RfqPricesTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.RfqPricesNote, c.ComparisonCurrency), Muted: true}, rfqPrices(c))}}
	if c.Award != nil {
		body = append(body, ds.Card{Body: rfqAwardForm(*c.Award)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RfqTitle), Href: RfqsPath}, {Label: ds.Raw(c.Number), Href: c.Back}, {Label: ds.M(i18n.RfqCompareTitle)}},
			Title:      ds.M(i18n.RfqCompareTitle), Code: c.Number, Status: rfqStatus(c.Status),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.InvoiceCompany), Value: party(c.Company)},
				{Label: ds.M(i18n.RfqCompareAsOf), Value: ds.Date(c.AsOf)},
				{Label: ds.M(i18n.RfqCompareCurrency), Value: ds.Code(c.ComparisonCurrency)},
				{Label: ds.M(i18n.RfqCompareRateType), Value: ds.Code(c.RateType)},
				{Label: ds.M(i18n.RfqCompareInvited), Value: number(c.Invited)},
				{Label: ds.M(i18n.RfqCompareAnswered), Value: number(c.Answered)},
				{Label: ds.M(i18n.RfqCompareRanked), Value: number(c.Ranked)}}},
		},
		Notice: journalNotice("", "", c.Refusal),
		Body:   ds.Group(body...),
	}
}

// rfqRanking are the suppliers invited, as the API orders them: the
// ranked quotations by rank, then those not ranked with why, then the
// suppliers that have not answered.
func rfqRanking(c RfqComparisonPage) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RfqRankingTitle),
		Columns: columns([]i18n.Key{i18n.RfqRank, i18n.RfqSupplier, i18n.RfqQuoteReference, i18n.RfqQuoteUntil, i18n.RfqCompareState, i18n.RfqQuoteTotal,
			i18n.RfqCompareConverted, i18n.RfqCompareRate}, i18n.RfqRank, i18n.RfqQuoteTotal, i18n.RfqCompareConverted)}
	for _, s := range c.Suppliers {
		rank := templ.Component(none)
		if s.Rank > 0 {
			rank = number(s.Rank)
		}
		rate := templ.Component(none)
		if r := s.Rate; r != nil {
			rate = ds.M(i18n.RfqRateText, r.From, r.Rate, r.To, isoDate(r.ValidFrom))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{rank, ds.Data(s.Supplier), ds.Data(s.Reference), optionalDate(s.Until), rfqState(s),
			optionalMoney(s.Total), optionalMoney(s.Converted), rate}})
	}
	return t
}

// rfqState says whether the API ranks a supplier's quotation, or why it
// does not: items left out (which), expired, no exchange rate, or no
// quotation.
func rfqState(s RfqCompared) ds.Tag {
	if s.Why == "" {
		return ds.Tag{Label: ds.M(i18n.RfqStateRanked), Tone: ds.Success}
	}
	if s.Why == i18n.RfqStateIncomplete {
		return ds.Tag{Label: rfqUnquoted(s.Unquoted), Tone: ds.Warning}
	}
	if s.Why == i18n.RfqStateUnanswered {
		return ds.Tag{Label: ds.M(s.Why)}
	}
	return ds.Tag{Label: ds.M(s.Why), Tone: ds.Warning}
}

// rfqPrices are the request's items, each with the lowest converted
// amount the API found and every answering supplier's price in a column
// of its own; the table scrolls sideways inside its frame.
func rfqPrices(c RfqComparisonPage) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RfqPricesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RfqItemNo, i18n.RfqItemKey, i18n.RfqItemDescription, i18n.RfqItemQuantity, i18n.RfqItemUnit, i18n.RfqCompareLowest},
			i18n.RfqItemQuantity, i18n.RfqCompareLowest)}
	for _, name := range c.Columns {
		t.Columns = append(t.Columns, ds.Column{Label: ds.Raw(name), Numeric: true})
	}
	for _, it := range c.Items {
		cells := []templ.Component{number(it.No), ds.Data(it.Key), ds.Data(it.Description), ds.Number(it.Quantity), ds.Code(it.Unit), optionalMoney(it.Lowest)}
		for _, p := range it.Prices {
			cells = append(cells, rfqPrice(p))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// rfqPrice is a supplier's price of an item: its amount in the
// quotation's currency; beside it, for a quotation in another currency,
// the amount as the API converted it; and the API's mark of the lowest.
// The dash where the supplier gives none.
func rfqPrice(p *RfqPrice) templ.Component {
	if p == nil {
		return none
	}
	parts := []templ.Component{money(p.Amount)}
	if p.Converted != nil && p.Converted.Currency != p.Amount.Currency {
		parts = append(parts, ds.Value(" "), money(*p.Converted))
	}
	if p.Lowest {
		parts = append(parts, ds.Value(" "), ds.Tag{Label: ds.M(i18n.RfqLowest), Tone: ds.Success, Small: true})
	}
	return ds.Group(parts...)
}

// rfqAwardForm awards the request (the page's primary action): a real
// form posting the CSRF token, the request's ETag as If-Match and its own
// idempotency key, with the quotation that wins, what the award creates,
// a contract's validity and the reason. Which quotation may win, and
// whether it needs a reason, is the API's to say.
func rfqAwardForm(f RfqAwardForm) ds.ActionForm {
	targets := make([]ds.Option, 0, len(f.Targets))
	for _, t := range f.Targets {
		targets = append(targets, ds.Option{Value: t.Value, Label: labelMsg(t.Label), Selected: t.Selected})
	}
	return ds.ActionForm{ID: "rfq-award", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.RfqAwardTitle), Help: ds.M(i18n.RfqAwardHint),
		Fields: []ds.Field{
			rfqField(f.Errors, ds.Field{Kind: ds.SelectField, ID: "rfq-award-quotation", Name: FieldRfqQuotation, Label: ds.M(i18n.RfqAwardQuotation),
				Options: options(f.Quotations), Required: true}),
			rfqField(f.Errors, ds.Field{Kind: ds.SelectField, ID: "rfq-award-to", Name: FieldRfqAwardTo, Label: ds.M(i18n.RfqAwardTo),
				Help: ds.M(i18n.RfqAwardToHint), Options: targets, Required: true}),
			rfqField(f.Errors, ds.Field{Kind: ds.DateField, ID: "rfq-award-from", Name: FieldValidFrom, Label: ds.M(i18n.RfqAwardFrom),
				Help: ds.M(i18n.RfqAwardValidityHint), Value: f.ValidFrom, Optional: true}),
			rfqField(f.Errors, ds.Field{Kind: ds.DateField, ID: "rfq-award-until", Name: FieldRfqValidTo, Label: ds.M(i18n.RfqAwardUntil),
				Help: ds.M(i18n.RfqAwardValidityHint), Value: f.ValidTo, Optional: true}),
			rfqField(f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "rfq-award-reason", Name: FieldComment, Label: ds.M(i18n.RfqAwardReason),
				Help: ds.M(i18n.RfqAwardReasonHint), Value: f.Reason, Optional: true, Attrs: templ.Attributes{"maxlength": "500"}}),
		},
		Submit: ds.Button{Label: ds.M(i18n.RfqAwardSubmit), Kind: ds.Primary}}
}
