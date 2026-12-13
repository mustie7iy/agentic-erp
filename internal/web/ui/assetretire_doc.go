package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AssetRetDocument is a retirement's or a transfer's page on the
// document template (ADR-0057 §8): what was just done or refused, the
// reversal of a posted one, what it took per ledger in local and in
// group currency (each its own table: never two currencies in a
// column), its journal entries and, once reversed, its reversal.
func AssetRetDocument(s Shell, d AssetRetDoc) templ.Component {
	return Screen(s, assetRetDocPage(d))
}

// assetRetDocPage fills the document.
func assetRetDocPage(d AssetRetDoc) ds.DocumentPage {
	title, list, listText := i18n.AssetRetRetirementTitle, RetirementsPath, i18n.AssetRetNav
	if d.Transfer {
		title, list, listText = i18n.AssetRetTransferTitle, TransfersPath, i18n.AssetRetNavTransfers
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(listText), Href: list}, {Label: ds.M(title)}}, Title: ds.M(title),
			Code: d.Asset.Number, Sub: ds.Raw(d.Asset.Description), Status: assetRetTag(d.Status), Facts: ds.Facts{Items: assetRetFacts(d)}},
		Notice: assetRetNotices(d),
		Body:   ds.Group(assetRetBody(d)...),
	}
}

// assetRetFacts are the document's facts: its company and asset, its
// kind, what it took or where it went, its dates, its period and who
// posted it when.
func assetRetFacts(d AssetRetDoc) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(d.Company)},
		{Label: ds.M(i18n.AssetRetAssetCol), Value: codeLink(d.Asset.Number, d.Asset.Path)}, {Label: ds.M(i18n.AssetRetKind), Value: assetRetWord(d.Kind)}}
	if d.Share != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetShare), Value: assetRetShareText(d.Share)})
	}
	if d.Proceeds != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetProceeds), Value: money(*d.Proceeds)},
			ds.Fact{Label: ds.M(i18n.AssetRetProceedsGroup), Value: optionalMoney(d.ProceedsGroup)})
	}
	if d.Receiver != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetReceiver), Value: ds.Group(codeLink(d.Receiver.Number, d.Receiver.Path),
			ds.Value(" "), ds.Excerpt(d.Receiver.Description))}, ds.Fact{Label: ds.M(i18n.AssetRetReceiverClass), Value: code(d.ReceiverClass)})
	}
	facts = append(facts, assetRetCenterFacts(d)...)
	facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetValueDate), Value: ds.Date(d.ValueDate)},
		ds.Fact{Label: ds.M(i18n.AssetRetPosted), Value: ds.Date(d.Posted)},
		ds.Fact{Label: ds.M(i18n.AssetRetPeriod), Value: ds.M(i18n.PeriodHeading, d.Period, yearText(d.Year))},
		ds.Fact{Label: ds.M(i18n.AssetRetBy), Value: ds.Group(principal(d.By), ds.Value(" "), ds.DateTime(d.At))})
	if d.Text != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetText), Value: ds.Excerpt(d.Text)})
	}
	return facts
}

// assetRetCenterFacts are a center transfer's centers before and after,
// and whether the profit center changed; none for any other document.
func assetRetCenterFacts(d AssetRetDoc) []ds.Fact {
	var facts []ds.Fact
	if d.From != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetFrom), Value: assetRetCentersText(*d.From)})
	}
	if d.To != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetTo), Value: assetRetCentersText(*d.To)})
	}
	if d.ProfitCenterChange != nil {
		k := i18n.AssetRetProfitSame
		if *d.ProfitCenterChange {
			k = i18n.AssetRetProfitMoved
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetProfitChange), Value: ds.M(k)})
	}
	return facts
}

// assetRetCentersText is a side's cost center (or the word for none) and
// profit center, each by its code linked where the person may open it,
// and its name.
func assetRetCentersText(c AssetRetCenters) templ.Component {
	cost := codeOrNone(c.CostCenter)
	if c.CostCenter != "" {
		cost = ds.Group(codeLink(c.CostCenter, c.CostCenterPath), ds.Value(" "), ds.Data(c.CostCenterName))
	}
	return ds.Group(ds.M(i18n.AssetRetCostCenterShort), ds.Value(" "), cost, ds.Value(" · "), ds.M(i18n.AssetRetProfitCenterShort), ds.Value(" "),
		codeLink(c.ProfitCenter, c.ProfitCenterPath), ds.Value(" "), ds.Data(c.ProfitCenterName))
}

// assetRetNotices are what was just done and the API's refusal of the
// reversal.
func assetRetNotices(d AssetRetDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "assetret-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	return ds.Group(notices...)
}

// assetRetBody is the reversal's form, the ledgers in local and group
// currency, the entries and the reversal.
func assetRetBody(d AssetRetDoc) []templ.Component {
	var body []templ.Component
	if d.Reverse != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.AssetRetActions), Forms: []ds.ActionForm{assetRetReverseActionForm(d)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.AssetRetLedgersTitle), Body: assetRetLedgersTable(d)},
		ds.Card{Title: ds.M(i18n.AssetRetGroupTitle), Body: assetRetGroupTable(d)},
		ds.Card{Title: ds.M(i18n.AssetRetEntriesTitle), Body: assetRetEntriesTable(d.Entries)})
	if d.ReversedOn != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.AssetRetReversalTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.AssetRetReversedOn), Value: ds.Date(*d.ReversedOn)},
			{Label: ds.M(i18n.AssetRetReason), Value: ds.Excerpt(d.ReversalReason)}}}})
	}
	return body
}

// assetRetReverseActionForm reverses the document: a danger, saying what
// it posts back, with the reason the API requires and the date.
func assetRetReverseActionForm(d AssetRetDoc) ds.ActionForm {
	f := *d.Reverse
	help, id := i18n.AssetRetReverseRetireHint, "assetret-reverse"
	if d.Transfer {
		help = i18n.AssetRetReverseMoveHint
	}
	fields, _ := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.TextAreaField, ID: id + "-reason", Name: FieldAssetRetReason, Label: ds.M(i18n.AssetRetReason), Help: ds.M(i18n.AssetRetReasonHint),
			Required: true, Wide: true, Attrs: templ.Attributes{"maxlength": "2000"}},
		{Kind: ds.DateField, ID: id + "-date", Name: FieldAssetRetPostingDate, Label: ds.M(i18n.AssetRetReverseDate),
			Help: ds.M(i18n.AssetRetReverseDateHint), Optional: true}})
	return ds.ActionForm{ID: id, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(help), Fields: fields,
		Submit: ds.Button{Label: ds.M(i18n.AssetRetReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// assetRetLedgerName is a ledger by its code and name.
func assetRetLedgerName(l AssetRetLedger) templ.Component {
	return ds.Group(ds.Code(l.Code), ds.Value(" "), ds.Data(l.Name))
}

// assetRetLedgersTable is what the document took or moved per ledger in
// local currency, as the API wrote it: a retirement's gain (or loss,
// negative), a transfer's catch-up date.
func assetRetLedgersTable(d AssetRetDoc) ds.Table {
	last := i18n.AssetRetGain
	if d.Transfer {
		last = i18n.AssetRetCatchUpDate
	}
	t := ds.Table{Caption: ds.M(i18n.AssetRetLedgersTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AssetRetLedger, i18n.AssetRetFraction, i18n.AssetRetCatchUp, i18n.AssetRetCost, i18n.AssetRetAccumulated,
			i18n.AssetRetResidual, i18n.AssetRetNetBook, last}, i18n.AssetRetCatchUp, i18n.AssetRetCost, i18n.AssetRetAccumulated, i18n.AssetRetResidual,
			i18n.AssetRetNetBook, i18n.AssetRetGain),
		Empty: ds.Empty{Icon: "document-table", Title: ds.M(i18n.AssetRetLedgersEmpty)}}
	for _, l := range d.Ledgers {
		own := optionalMoney(l.Gain)
		if d.Transfer {
			own = optionalDate(l.CatchUpDate)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{assetRetLedgerName(l), code(l.Share), money(l.CatchUp), money(l.Cost),
			money(l.Accumulated), money(l.Residual), money(l.NetBook), own}})
	}
	return t
}

// assetRetGroupTable is the same per ledger in group currency.
func assetRetGroupTable(d AssetRetDoc) ds.Table {
	labels := []i18n.Key{i18n.AssetRetLedger, i18n.AssetRetCatchUp, i18n.AssetRetCost, i18n.AssetRetAccumulated, i18n.AssetRetNetBook}
	if !d.Transfer {
		labels = append(labels, i18n.AssetRetGain)
	}
	t := ds.Table{Caption: ds.M(i18n.AssetRetGroupTitle), Density: "compact",
		Columns: columns(labels, i18n.AssetRetCatchUp, i18n.AssetRetCost, i18n.AssetRetAccumulated, i18n.AssetRetNetBook, i18n.AssetRetGain),
		Empty:   ds.Empty{Icon: "document-table", Title: ds.M(i18n.AssetRetLedgersEmpty)}}
	for _, l := range d.Ledgers {
		cells := []templ.Component{assetRetLedgerName(l), money(l.Group.CatchUp), money(l.Group.Cost), money(l.Group.Accumulated),
			money(l.Group.NetBook)}
		if !d.Transfer {
			cells = append(cells, optionalMoney(l.Group.Gain))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// assetRetEntriesTable is the document's journal entries, each with its
// reversal's once reversed.
func assetRetEntriesTable(entries []AssetRetEntry) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AssetRetEntriesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AssetRetLedger, i18n.AssetRetPart, i18n.AssetRetEntry, i18n.AssetRetReversalEntry}),
		Empty:   ds.Empty{Icon: "document-table", Title: ds.M(i18n.AssetRetEntriesEmpty)}}
	for _, e := range entries {
		reversal := templ.Component(none)
		if e.Reversal != "" {
			reversal = codeLink(e.Reversal, e.ReversalPath)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(e.Ledger), assetRetWord(e.Part), codeLink(e.Number, e.Path), reversal}})
	}
	return t
}
