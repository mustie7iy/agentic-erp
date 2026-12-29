package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// FixedAssets is the fixed assets' list on the list template (ADR-0085):
// the assets of the companies the person may act in, the active ones
// first, by status in tabs, filtered by company, class, cost center and
// number, each linked to its page.
func FixedAssets(s Shell, l FixedAssetList) templ.Component {
	return Screen(s, fixedAssetsPage(l))
}

// fixedAssetsPage fills the list: the new asset is the page's primary
// action for a person who may create one; a filter that is not valid or
// the API's refusal takes the table's place.
func fixedAssetsPage(l FixedAssetList) ds.ListPage {
	p := ds.ListPage{Filters: fixedAssetFilters(l),
		Header: ds.PageHeader{Title: ds.M(i18n.FixedAssetTitle), Sub: ds.M(i18n.FixedAssetLead), Tabs: statusTabs(i18n.FixedAssetTabs, l.Tabs)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.FixedAssetNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.FixedAssetRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = fixedAssetsTable(l)
	}
	return p
}

// fixedAssetFilters are the list's filters, a plain GET form keeping the
// status: the company and the class (each not offered when they could
// not be listed), the chosen company's cost centers, and a number,
// searched among the chosen company's assets.
func fixedAssetFilters(l FixedAssetList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: FixedAssetsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}}
	if f.Company != "" || f.Class != "" || f.Center != "" || f.Number != "" {
		bar.Clear = FixedAssetsFor(map[string][]string{FieldStatus: {f.Status}})
	}
	choose := func(id, name string, label, all i18n.Key, in []Option) {
		if len(in) > 0 {
			bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label),
				Options: append([]ds.Option{{Value: "", Label: ds.M(all)}}, options(in)...)})
		}
	}
	choose("fixedasset-company", FieldCompany, i18n.FilterCompany, i18n.FilterCompanyAll, l.Companies)
	choose("fixedasset-class", FieldFixedAssetClass, i18n.FixedAssetClass, i18n.FixedAssetClassAll, l.Classes)
	choose("fixedasset-center", FieldCostCenter, i18n.FixedAssetCenter, i18n.FixedAssetCenterAll, l.Centers)
	bar.Fields = append(bar.Fields, filtered(ds.Field{ID: "fixedasset-number", Name: FieldFixedAssetNumber, Label: ds.M(i18n.FixedAssetNumber),
		Value: f.Number, Code: true}, l.Assets.Search("#fixedasset-company")))
	return bar
}

// fixedAssetsTable is a page of assets.
func fixedAssetsTable(l FixedAssetList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.FixedAssetListLabel),
		Columns: columns([]i18n.Key{i18n.FixedAssetNumber, i18n.FixedAssetDescription, i18n.FilterCompany, i18n.FixedAssetClass, i18n.FixedAssetCenter,
			i18n.FixedAssetCapitalised, i18n.FixedAssetNetValue, i18n.FixedAssetStatus}, i18n.FixedAssetNetValue),
		Empty:      ds.Empty{Icon: "building-factory", Title: ds.M(i18n.FixedAssetEmpty), Body: ds.M(i18n.FixedAssetEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Data(r.Description), party(r.Company),
			ds.Data(r.Class), code(r.Center), fixedAssetDate(r.Capitalised), optionalMoney(r.Value), fixedAssetStatus(r.Status, r.State)}})
	}
	return t
}

// fixedAssetDate is a day the API may leave out, or the dash.
func fixedAssetDate(d time.Time) templ.Component {
	if d.IsZero() {
		return none
	}
	return ds.Date(d)
}

// fixedAssetStatus is an asset's status in words, toned by the API's
// value: planned waits for its first acquisition, active holds value,
// retired and cancelled are done.
func fixedAssetStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"planned": ds.Info, "active": ds.Success}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}
