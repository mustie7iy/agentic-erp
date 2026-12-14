package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConnectorList is the connectors' list on the list template (ADR-0085):
// every connector of the tenant by name, filtered by kind, each linked to
// its page, with the new connector's form for a person who may create
// one.
func ConnectorList(s Shell, l ConnList) templ.Component {
	return Screen(s, connListPage(l))
}

// connListPage fills the list: the API's refusal takes the table's place.
func connListPage(l ConnList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ConnTitle), Sub: ds.M(i18n.ConnLead)}, Filters: connListFilters(l)}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ConnNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	if l.Refusal != nil {
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	p.Table = connListTable(l)
	return p
}

// connListFilters is the kind to list, a plain GET form.
func connListFilters(l ConnList) ds.FilterBar {
	bar := ds.FilterBar{Action: ConnectorsPath, Fields: []ds.Field{{Kind: ds.SelectField, ID: "conn-kind", Name: FieldConnKind,
		Label: ds.M(i18n.ConnKind), Options: labelOptions(i18n.ConnKindAll, l.Kinds)}}}
	if l.Kind != "" {
		bar.Clear = ConnectorsPath
	}
	return bar
}

// connListTable is a page of connectors.
func connListTable(l ConnList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ConnListLabel), Columns: columns([]i18n.Key{i18n.ConnName, i18n.ConnKind, i18n.ConnStatus, i18n.ConnUpdated}),
		Empty:      ds.Empty{Icon: "puzzle-piece", Title: ds.M(i18n.ConnEmpty), Body: ds.M(i18n.ConnEmptyBody)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Name), labelMsg(r.Kind), connStatus(r.Status, r.State),
			ds.DateTime(r.Updated.UTC())}})
	}
	return t
}

// connStatus is a connector's status in its words: active exchanges
// messages, disabled holds them.
func connStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"active": ds.Success, "disabled": ds.Warning}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}
