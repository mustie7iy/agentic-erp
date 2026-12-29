package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The lane's lists (ADR-0057 §6, As built, impairment): the asset
// acquisitions, the asset clearing account's lines each acquired from,
// and the impairments. Amounts are the API's, each in its own currency,
// never summed.

// assetPostTones are the tones of the acquisitions' statuses and the
// impairments' kinds the catalog names.
var assetPostTones = map[string]string{"posted": ds.Success, "reversed": ds.Info, "loss": ds.Warning, "reversal": ds.Info}

// assetPostTag is a status or a kind in its words, toned.
func assetPostTag(l Label) ds.Tag { return labelTag(l, assetPostTones[l.Raw]) }

// assetPostDoc is a document's number, linked where the person may open
// it, or the dash.
func assetPostDoc(d *AssetPostDoc) templ.Component {
	if d == nil || d.Number == "" {
		return none
	}
	return codeLink(d.Number, d.Path)
}

// assetPostFilters are a list's filters: the company and the posting
// dates, keeping its status and asset, a plain GET form.
func assetPostFilters(action, id string, f AssetPostFilters) ds.FilterBar {
	bar := companyFilter(action, id+"-company", f.Companies, []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: FieldAsset, Value: f.Asset}})
	bar.Fields = append(bar.Fields,
		msgError(ds.Field{Kind: ds.DateField, ID: id + "-from", Name: FieldFrom, Label: ds.M(i18n.AssetPostFrom), Value: f.From}, f.FromErr),
		msgError(ds.Field{Kind: ds.DateField, ID: id + "-to", Name: FieldTo, Label: ds.M(i18n.AssetPostTo), Value: f.To}, f.ToErr))
	bar.Clear = action
	return bar
}

// assetPostListNotice is what takes a list's table's place: a filter
// that is not valid, or the API's refusal; nil when the table is shown.
func assetPostListNotice(invalid bool, title i18n.Key, r *Refusal) templ.Component {
	switch {
	case invalid:
		return ds.Message{Tone: ds.Danger, Title: ds.M(title), Body: ds.M(i18n.FilterInvalid)}
	case r != nil:
		return RefusalMessage(*r)
	}
	return nil
}

// AssetPostAcquisitions is the asset acquisitions' list on the list
// template: by status, the latest posted first, each linked to its
// page, with the way to the clearing items to acquire from and to the
// impairments.
func AssetPostAcquisitions(s Shell, l AssetPostAcqList) templ.Component {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.AssetPostImpNav), Href: ImpairmentsPath, Attrs: templ.Attributes{"id": "assetpost-impairments"}}}
	if l.Worklist != "" {
		actions = append([]templ.Component{ds.Button{Label: ds.M(i18n.AssetPostAcquireButton), Kind: ds.Primary, Icon: "add", Href: l.Worklist,
			Attrs: templ.Attributes{"id": "assetpost-acquire"}}}, actions...)
	}
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.AssetPostNav), Sub: ds.M(i18n.AssetPostAcqLead), Tabs: statusTabs(i18n.AssetPostAcqTabs, l.Tabs), Actions: ds.Group(actions...)},
		Filters: assetPostFilters(AcquisitionsPath, "assetpost-acq", l.Filters),
		Notice:  assetPostListNotice(l.Invalid, i18n.AssetPostAcqRefusedTitle, l.Refusal),
	}
	if p.Notice == nil {
		p.Table = assetPostAcqTable(l)
	}
	return Screen(s, p)
}

// assetPostAcqTable is a page of acquisitions.
func assetPostAcqTable(l AssetPostAcqList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.AssetPostNav),
		Columns: columns([]i18n.Key{i18n.AssetPostPosted, i18n.InvoiceCompany, i18n.AssetPostAsset, i18n.AssetPostOrigin, i18n.AssetPostAmount,
			i18n.AssetPostStatus}, i18n.AssetPostAmount),
		Empty:      ds.Empty{Icon: "add-circle", Title: ds.M(i18n.AssetPostAcqEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Posted), ds.Code(r.Company),
			ds.Party{Name: r.AssetText, Number: r.Asset}, code(r.Origin), money(r.Amount), assetPostTag(r.Status)}})
	}
	return t
}

// AssetPostClearing is the asset clearing account's lines of a company
// and fiscal year on the list template, the worklist acquisitions take
// their amounts from: open lines first, each with the way to acquire
// from it.
func AssetPostClearing(s Shell, l AssetPostClearingList) templ.Component {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.AssetPostNavClearing), Sub: ds.M(i18n.AssetPostClearingLead), Tabs: statusTabs(i18n.AssetPostClearingTabs, l.Tabs)},
		Filters: assetPostClearingFilters(l),
	}
	switch {
	case l.NoCompany:
		p.Notice = ds.Message{Tone: ds.Info, ID: "assetpost-choose", Title: ds.M(i18n.AssetPostChooseCompany)}
	case l.YearErr != "":
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AssetPostClearingRefusedTitle), Body: ds.M(l.YearErr)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = assetPostClearingTable(l)
	}
	return Screen(s, p)
}

// assetPostClearingFilters are the worklist's company and fiscal year,
// both needed, keeping its view.
func assetPostClearingFilters(l AssetPostClearingList) ds.FilterBar {
	bar := ds.FilterBar{Action: ClearingItemsPath, Hidden: []ds.Hidden{{Name: FieldAssetPostShow, Value: l.Show}}}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "assetpost-clearing-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(l.Companies)})
	}
	bar.Fields = append(bar.Fields, yearFilter(msgError(ds.Field{ID: "assetpost-clearing-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Value: l.Year,
		Attrs: templ.Attributes{"inputmode": "numeric"}}, l.YearErr), l.Years, "", "#assetpost-clearing-company"))
	return bar
}

// assetPostClearingTable is a page of lines: amounts in the line's
// currency as the API wrote them.
func assetPostClearingTable(l AssetPostClearingList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.AssetPostNavClearing),
		Columns: columns([]i18n.Key{i18n.AssetPostPosted, i18n.AssetPostEntry, i18n.AssetPostOrigin, i18n.AssetPostAccount, i18n.AssetPostAmount,
			i18n.AssetPostUsed, i18n.AssetPostRemaining, i18n.AssetPostAssets, i18n.AssetPostActions}, i18n.AssetPostAmount, i18n.AssetPostUsed,
			i18n.AssetPostRemaining),
		Empty:      ds.Empty{Icon: "clipboard-paste", Title: ds.M(i18n.AssetPostClearingEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		entry := r.Entry
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.Posted), ds.Group(assetPostDoc(&entry), ds.Data(" "), ds.M(i18n.AssetPostLineNo, r.Line)),
			assetPostOrigin(r.Origin, r.Context), code(r.Account), money(r.Amount), money(r.Used), money(r.Remaining), assetPostAssets(r.Assets), assetPostClearingActions(r)}})
	}
	return t
}

// assetPostOrigin is where a line came from: the supplier and its
// reference, else the context that posted it in its words.
func assetPostOrigin(supplier string, context Label) templ.Component {
	if supplier != "" {
		return party(supplier)
	}
	return labelMsg(context)
}

// assetPostAssets are the assets a line went onto, each linked to its
// acquisition; the dash for none.
func assetPostAssets(docs []AssetPostDoc) templ.Component {
	if len(docs) == 0 {
		return none
	}
	out := make([]templ.Component, 0, len(docs))
	for i := range docs {
		out = append(out, assetPostDoc(&docs[i]))
	}
	return ds.Group(out...)
}

// assetPostClearingActions are the ways on from a line: to acquire from
// it, or, for a reversed line, to take each asset's offer off again; a
// reversed line says so.
func assetPostClearingActions(r AssetPostClearingRow) templ.Component {
	var out []templ.Component
	if r.Reversed {
		out = append(out, ds.Tag{Label: ds.M(i18n.AssetPostReversedLine), Tone: ds.Warning})
	}
	if r.Acquire != "" {
		out = append(out, ds.Link{Label: ds.M(i18n.AssetPostAcquireLink), Href: r.Acquire})
	}
	for _, o := range r.Offers {
		out = append(out, ds.Link{Label: ds.M(i18n.AssetPostOfferLink, o.Asset), Href: o.Acquire}, money(o.Amount))
	}
	if out == nil {
		return none
	}
	return ds.Group(out...)
}

// AssetPostImpairments is the impairments' list on the list template:
// losses and reversals, the latest posted first, each linked to its
// page.
func AssetPostImpairments(s Shell, l AssetPostImpList) templ.Component {
	p := ds.ListPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AssetPostNav), Href: AcquisitionsPath}, {Label: ds.M(i18n.AssetPostImpNav)}},
			Title: ds.M(i18n.AssetPostImpNav), Sub: ds.M(i18n.AssetPostImpLead), Tabs: statusTabs(i18n.AssetPostImpTabs, l.Tabs)},
		Filters: assetPostFilters(ImpairmentsPath, "assetpost-imp", l.Filters),
		Notice:  assetPostListNotice(l.Invalid, i18n.AssetPostImpRefusedTitle, l.Refusal),
	}
	if p.Notice == nil {
		p.Table = assetPostImpTable(l)
	}
	return Screen(s, p)
}

// assetPostImpTable is a page of impairments: amounts in the company's
// local currency as the API wrote them.
func assetPostImpTable(l AssetPostImpList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.AssetPostImpNav),
		Columns: columns([]i18n.Key{i18n.AssetPostPosted, i18n.InvoiceCompany, i18n.AssetPostAsset, i18n.AssetPostLedger, i18n.AssetPostKind,
			i18n.AssetPostAmount, i18n.AssetPostBefore, i18n.AssetPostAfter}, i18n.AssetPostAmount, i18n.AssetPostBefore, i18n.AssetPostAfter),
		Empty:      ds.Empty{Icon: "arrow-trending-down", Title: ds.M(i18n.AssetPostImpEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Posted), ds.Code(r.Company),
			ds.Party{Name: r.AssetText, Number: r.Asset}, code(r.Ledger), assetPostTag(r.Kind), money(r.Amount), money(r.Before), money(r.After)}})
	}
	return t
}
