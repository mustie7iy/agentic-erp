package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// FixedAsset is one asset on the document template: its cancellation
// first for a person who may take it, its facts and the postings' forms
// that may take it, and its views in tabs: the overview (its values and
// terms per ledger and its changes in estimate), its depreciation
// schedule in a ledger and fiscal year, and its movements.
func FixedAsset(s Shell, fp FixedAssetPage) templ.Component {
	return Screen(s, fixedAssetDocument(fp))
}

// fixedAssetDocument fills the document.
func fixedAssetDocument(fp FixedAssetPage) ds.DocumentPage {
	var decisions []ds.ActionForm
	if fp.Cancel != nil {
		decisions = append(decisions, fixedAssetCancelForm(*fp.Cancel))
	}
	body := []templ.Component{ds.Decisions{Label: ds.M(i18n.FixedAssetDecisions), Forms: decisions},
		ds.Card{Title: ds.M(i18n.FixedAssetFactsTitle), Body: ds.Facts{Rows: true, Items: fixedAssetFacts(fp)}}}
	if links := journalLinks(journalLink{fp.Acquire, i18n.FixedAssetAcquire}, journalLink{fp.Impair, i18n.FixedAssetImpair},
		journalLink{fp.Retire, i18n.FixedAssetRetire}, journalLink{fp.Transfer, i18n.FixedAssetTransfer}); len(links) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetPostings), Body: ds.Group(links...)})
	}
	if links := journalLinks(journalLink{fp.Documents.Acquisitions, i18n.AssetPostNav}, journalLink{fp.Documents.Impairments, i18n.AssetPostImpNav},
		journalLink{fp.Documents.Retirements, i18n.AssetRetNav}, journalLink{fp.Documents.Transfers, i18n.AssetRetNavTransfers},
		journalLink{fp.Documents.Runs, i18n.DeprRunNav}); len(links) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetDocuments), Body: ds.Group(links...)})
	}
	switch fp.View {
	case FixedAssetViewSchedule:
		body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetScheduleTitle), Body: fixedAssetSchedule(fp)})
	case FixedAssetViewMovements:
		body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetMovementsTitle), Body: fixedAssetMovements(fp)})
	default:
		body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetValuesTitle), Body: fixedAssetValues(fp.Values)},
			ds.Card{Title: ds.M(i18n.FixedAssetTermsTitle), Body: fixedAssetTerms(fp.Terms)})
		if len(fp.Estimates) > 0 {
			body = append(body, ds.Card{Title: ds.M(i18n.FixedAssetEstimatesTitle), Body: fixedAssetEstimates(fp.Estimates)})
		}
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.FixedAssetTitle), Href: FixedAssetsPath}, {Label: ds.Raw(fp.Number)}},
		Title:      ds.M(i18n.FixedAssetDocTitle), Code: fp.Number, Status: fixedAssetStatus(fp.Status, fp.State),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.FixedAssetDescription), Value: ds.Data(fp.Description)}}},
		Tabs:  statusTabs(i18n.FixedAssetViews, fp.Views),
	}
	if fp.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.FixedAssetEditTitle), Icon: "edit", Href: fp.Edit}
	}
	return ds.DocumentPage{Header: header, Notice: journalNotice("fixedasset-done", fp.Done, fp.Refusal), Body: ds.Group(body...)}
}

// fixedAssetFacts are the asset's facts: its company, its class, its
// cost center (linked to its page for a person who may open it), its
// profit center and when it was capitalised.
func fixedAssetFacts(fp FixedAssetPage) []ds.Fact {
	center := codeOrNone(fp.Center)
	if fp.Center != "" {
		center = codeLink(fp.Center, fp.CenterPath)
	}
	return []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: ds.Code(fp.Company)}, {Label: ds.M(i18n.FixedAssetClass), Value: ds.Data(fp.Class)},
		{Label: ds.M(i18n.FixedAssetCenter), Value: center}, {Label: ds.M(i18n.FixedAssetProfit), Value: codeOrNone(fp.Profit)},
		{Label: ds.M(i18n.FixedAssetCapitalised), Value: fixedAssetDate(fp.Capitalised)}}
}

// fixedAssetCancelForm cancels a planned asset created in error: the
// dangerous kind, what follows said before the button.
func fixedAssetCancelForm(a FixedAssetAction) ds.ActionForm {
	return ds.ActionForm{ID: "fixedasset-cancel", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.FixedAssetCancelHint),
		Submit: ds.Button{Label: ds.M(i18n.FixedAssetCancelButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "fixedasset-cancel-button"}}}
}

// fixedAssetValues are the asset's values per ledger, in the company's
// currency and in group currency, as the API wrote them.
func fixedAssetValues(values []FixedAssetValues) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.FixedAssetValuesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.FixedAssetLedger, i18n.FixedAssetCost, i18n.FixedAssetAccumulated, i18n.FixedAssetNetValue,
			i18n.FixedAssetCostGroup, i18n.FixedAssetAccumulatedGroup, i18n.FixedAssetNetGroup}, i18n.FixedAssetCost, i18n.FixedAssetAccumulated,
			i18n.FixedAssetNetValue, i18n.FixedAssetCostGroup, i18n.FixedAssetAccumulatedGroup, i18n.FixedAssetNetGroup),
		Empty: ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.FixedAssetValuesNone)}}
	for _, v := range values {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(v.Ledger), money(v.Cost), money(v.Accumulated), money(v.Net), money(v.CostGroup),
			money(v.AccumulatedGroup), money(v.NetGroup)}})
	}
	return t
}

// fixedAssetTerms are the asset's depreciation terms per ledger.
func fixedAssetTerms(terms []FixedAssetTerms) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.FixedAssetTermsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.FixedAssetLedger, i18n.FixedAssetMethod, i18n.FixedAssetLife, i18n.FixedAssetFactor, i18n.FixedAssetResidual,
			i18n.FixedAssetStart, i18n.FixedAssetBooked, i18n.FixedAssetHeld}, i18n.FixedAssetLife, i18n.FixedAssetFactor, i18n.FixedAssetResidual)}
	for _, l := range terms {
		start := templ.Component(ds.M(i18n.FixedAssetStartCapitalised))
		if !l.Start.IsZero() {
			start = ds.Date(l.Start)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(l.Ledger), labelMsg(l.Method), number(l.Life), code(l.Factor), money(l.Residual),
			start, code(l.Booked), fixedAssetDate(l.Held)}})
	}
	return t
}

// fixedAssetEstimates are the changes in estimate of the asset's terms,
// per ledger, oldest first.
func fixedAssetEstimates(changes []FixedAssetEstimate) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.FixedAssetEstimatesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.FixedAssetLedger, i18n.FixedAssetFrom, i18n.FixedAssetMethod, i18n.FixedAssetLife, i18n.FixedAssetFactor,
			i18n.FixedAssetResidual}, i18n.FixedAssetLife, i18n.FixedAssetFactor, i18n.FixedAssetResidual)}
	for _, c := range changes {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(c.Ledger), ds.M(i18n.FixedAssetPeriodOf, strconv.Itoa(int(c.Period)), strconv.Itoa(int(c.Year))), labelMsg(c.Method),
			number(c.Life), code(c.Factor), money(c.Residual)}})
	}
	return t
}

// fixedAssetViewForm is a view's plain GET form: the ledger, the fiscal
// year, chosen from the company's (the movements' may be every year),
// and the view's own fields, keeping the view.
func fixedAssetViewForm(fp FixedAssetPage, more ...ds.Field) ds.Form {
	years := fp.Years.Choose(fp.Year, false, "")
	if fp.View == FixedAssetViewMovements {
		years = fp.Years.Filter(fp.Year, i18n.InvoicesStatusAll)
	}
	fields := []ds.Field{{Kind: ds.SelectField, ID: "fixedasset-ledger", Name: FieldLedger, Label: ds.M(i18n.FixedAssetLedger),
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.FixedAssetLedgerDefault)}}, options(fp.Ledgers)...)},
		picked(msgError(ds.Field{ID: "fixedasset-year", Name: FieldYear, Label: ds.M(i18n.FixedAssetYear), Value: fp.Year, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, fp.YearError), years)}
	return ds.Form{ID: "fixedasset-view-form", Action: fp.Path, Get: true, Hidden: []ds.Hidden{{Name: FieldFixedAssetView, Value: fp.View}},
		Sections: []ds.Section{{Fields: append(fields, more...)}}, Actions: ds.Button{Label: ds.M(i18n.FixedAssetShow), Submit: true}}
}

// fixedAssetSchedule is the schedule's view: its form, the terms in
// force, and the year's periods with its totals; the API's refusal in
// their place.
func fixedAssetSchedule(fp FixedAssetPage) templ.Component {
	form := fixedAssetViewForm(fp)
	switch {
	case fp.ScheduleError != nil:
		return ds.Group(form, RefusalMessage(*fp.ScheduleError))
	case fp.Schedule == nil:
		return form
	}
	sc := *fp.Schedule
	start := templ.Component(ds.M(i18n.FixedAssetStartCapitalised))
	if !sc.Start.IsZero() {
		start = ds.Date(sc.Start)
	}
	facts := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.FixedAssetLedger), Value: ds.Code(sc.Ledger)},
		{Label: ds.M(i18n.FixedAssetMethod), Value: labelMsg(sc.Method)}, {Label: ds.M(i18n.FixedAssetLife), Value: number(sc.Life)},
		{Label: ds.M(i18n.FixedAssetFactor), Value: code(sc.Factor)}, {Label: ds.M(i18n.FixedAssetResidual), Value: money(sc.Residual)},
		{Label: ds.M(i18n.FixedAssetStart), Value: start}}}
	t := ds.Table{Caption: ds.M(i18n.FixedAssetScheduleTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.FixedAssetPeriod, i18n.FixedAssetPeriodStart, i18n.FixedAssetPeriodEnd, i18n.FixedAssetPlanned,
			i18n.FixedAssetBookedAmount, i18n.FixedAssetNetValue}, i18n.FixedAssetPeriod, i18n.FixedAssetPlanned, i18n.FixedAssetBookedAmount,
			i18n.FixedAssetNetValue),
		Empty: ds.Empty{Icon: "calendar", Title: ds.M(i18n.FixedAssetScheduleNone)}}
	for _, p := range sc.Periods {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(p.Period), ds.Date(p.Start), ds.Date(p.End), money(p.Planned), money(p.Booked),
			money(p.Value)}})
	}
	if len(sc.Periods) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.FixedAssetTotal), none, none, money(sc.Planned), money(sc.Booked), none}
	}
	return ds.Group(form, facts, t)
}

// fixedAssetMovements is the movements' view: its form, and a page of
// the movements in the asset's posting order, each with its journal
// entry and its document; the API's refusal in their place.
func fixedAssetMovements(fp FixedAssetPage) templ.Component {
	form := fixedAssetViewForm(fp, ds.Field{Kind: ds.SelectField, ID: "fixedasset-kind", Name: FieldFixedAssetKind, Label: ds.M(i18n.FixedAssetKind),
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.FixedAssetKindAll)}}, fixedAssetKinds(fp.Kinds)...)})
	switch {
	case fp.MovementsError != nil:
		return ds.Group(form, RefusalMessage(*fp.MovementsError))
	case fp.YearError != "":
		return form
	}
	t := ds.Table{Caption: ds.M(i18n.FixedAssetMovementsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.FixedAssetSeq, i18n.FixedAssetLedger, i18n.FixedAssetKind, i18n.FixedAssetValueDate, i18n.FixedAssetPosted,
			i18n.FixedAssetCost, i18n.FixedAssetAccumulated, i18n.FixedAssetEntry, i18n.FixedAssetDocument}, i18n.FixedAssetSeq, i18n.FixedAssetCost,
			i18n.FixedAssetAccumulated),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.FixedAssetMovementsNone)},
		Pagination: ds.Pagination{Next: fp.MovementsMore},
	}
	for _, mv := range fp.Movements {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(mv.Seq), ds.Code(mv.Ledger), fixedAssetKind(mv), ds.Date(mv.Value),
			ds.Date(mv.Posted), money(mv.Cost), money(mv.Accumulated), fixedAssetEntry(mv), fixedAssetDocLink(mv.Document)}})
	}
	return ds.Group(form, t)
}

// fixedAssetKinds are the movements' kinds to filter by, each in its
// words.
func fixedAssetKinds(in []FixedAssetChoice) []ds.Option {
	out := make([]ds.Option, 0, len(in))
	for _, o := range in {
		out = append(out, ds.Option{Value: o.Value, Label: labelMsg(o.Label), Selected: o.Selected})
	}
	return out
}

// fixedAssetKind is a movement's kind, marked when it reverses another
// or is reversed.
func fixedAssetKind(mv FixedAssetMovement) templ.Component {
	switch {
	case mv.Reverses:
		return ds.Group(labelMsg(mv.Kind), ds.Value(" "), ds.Tag{Label: ds.M(i18n.FixedAssetReversal), Tone: ds.Warning, Small: true})
	case mv.Reversed:
		return ds.Group(labelMsg(mv.Kind), ds.Value(" "), ds.Tag{Label: ds.M(i18n.FixedAssetReversed), Tone: ds.Neutral, Small: true})
	}
	return labelMsg(mv.Kind)
}

// fixedAssetEntry is a movement's journal entry by its document number,
// linked to the entry; the dash for a catch-up of zero, which has none.
func fixedAssetEntry(mv FixedAssetMovement) templ.Component {
	if mv.Entry == "" {
		return code(mv.Number)
	}
	number := mv.Number
	if number == "" {
		return ds.Link{Label: ds.M(i18n.FixedAssetEntryOpen), Href: mv.Entry}
	}
	return codeLink(number, mv.Entry)
}

// fixedAssetDocLink is the way to the document a movement belongs to,
// the dash for one of a kind the workspace does not know.
func fixedAssetDocLink(path string) templ.Component {
	if path == "" {
		return none
	}
	return ds.Link{Label: ds.M(i18n.FixedAssetDocumentOpen), Href: path}
}
