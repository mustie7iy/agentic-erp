package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// assetRetTones are the tones of the documents' and the assets'
// statuses the catalog names.
var assetRetTones = map[string]string{"posted": ds.Success, "reversed": ds.Info, "planned": ds.Neutral, "active": ds.Success,
	"retired": ds.Info, "cancelled": ds.Danger}

// assetRetTag is a status in its words, or the dash for none.
func assetRetTag(l Label) templ.Component {
	if l == (Label{}) {
		return none
	}
	return labelTag(l, assetRetTones[l.Raw])
}

// assetRetWord is an open enumeration's value in its words, or the dash
// for none (a retirement's entry has no part).
func assetRetWord(l Label) templ.Component {
	if l == (Label{}) {
		return none
	}
	return labelMsg(l)
}

// assetRetShareText is a share in words: all of it, a percentage as the
// API wrote it, or a cost; the dash for none.
func assetRetShareText(sh *AssetRetShare) templ.Component {
	switch {
	case sh == nil:
		return none
	case sh.Full:
		return ds.M(i18n.AssetRetShareAll)
	case sh.Percent != "":
		return ds.M(i18n.AssetRetSharePercent, sh.Percent)
	default:
		return optionalMoney(sh.Cost)
	}
}

// assetRetAssetCells are an asset's number, linked to its page, and its
// description, as data.
func assetRetAssetCells(a AssetRetAsset) []templ.Component {
	return []templ.Component{codeLink(a.Number, a.Path), ds.Excerpt(a.Description)}
}

// AssetRetRetirements is the asset retirements' list (ADR-0057 §8) on the
// list template: a company's or every retirement, the latest posting
// first, by status, each linked to its page, with the way to retire an
// asset.
func AssetRetRetirements(s Shell, l AssetRetList) templ.Component {
	return Screen(s, assetRetList(l, i18n.AssetRetNav, i18n.AssetRetRetirementsLead, i18n.AssetRetRetireNew, RetirementsPath, func() ds.Table {
		t := assetRetTable(l, i18n.AssetRetNav, i18n.AssetRetRetirementsEmpty, "document-dismiss", i18n.AssetRetProceeds)
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: assetRetRowCells(r, optionalMoney(r.Proceeds))})
		}
		return t
	}))
}

// AssetRetTransfers is the asset transfers' list (ADR-0057 §8) on the
// list template, as the retirements' is: where each went in place of the
// proceeds.
func AssetRetTransfers(s Shell, l AssetRetList) templ.Component {
	return Screen(s, assetRetList(l, i18n.AssetRetNavTransfers, i18n.AssetRetTransfersLead, i18n.AssetRetMoveNew, TransfersPath, func() ds.Table {
		t := assetRetTable(l, i18n.AssetRetNavTransfers, i18n.AssetRetTransfersEmpty, "arrow-redo", i18n.AssetRetTo)
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: assetRetRowCells(r, code(r.To))})
		}
		return t
	}))
}

// assetRetList fills the list template, its tabs by status and its
// filter by company.
func assetRetList(l AssetRetList, title, lead, newLabel i18n.Key, path string, table func() ds.Table) ds.ListPage {
	return statusList{Title: title, Lead: lead, TabsLabel: i18n.AssetRetTabs, NewLabel: newLabel, RefusedTitle: i18n.AssetRetListRefused, Path: path,
		FilterID: "assetret-company", New: l.New, Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(table)
}

// assetRetTable is a list's table without its rows: its columns, the
// one before the status the list's own (proceeds, or where a transfer
// went).
func assetRetTable(l AssetRetList, caption, empty i18n.Key, icon string, own i18n.Key) ds.Table {
	numeric := []i18n.Key{}
	if own == i18n.AssetRetProceeds {
		numeric = append(numeric, own)
	}
	return ds.Table{
		Caption: ds.M(caption),
		Columns: columns([]i18n.Key{i18n.AssetRetPosted, i18n.InvoiceCompany, i18n.AssetRetAssetCol, i18n.AssetRetDescription, i18n.AssetRetKind,
			i18n.AssetRetShare, own, i18n.AssetRetStatus}, numeric...),
		Empty:      ds.Empty{Icon: icon, Title: ds.M(empty)},
		Pagination: ds.Pagination{Next: l.More},
	}
}

// assetRetRowCells are a row's cells, own in the list's own column.
func assetRetRowCells(r AssetRetRow, own templ.Component) []templ.Component {
	cells := []templ.Component{ds.Date(r.Posted), ds.Code(r.Company)}
	cells = append(cells, assetRetAssetCells(r.Asset)...)
	return append(cells, assetRetWord(r.Kind), assetRetShareText(r.Share), own, assetRetTag(r.Status))
}
