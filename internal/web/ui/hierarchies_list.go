package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HierRow is a hierarchy of the list: its code, name and kind, whether it
// is its kind's standard one, and when it last changed.
type HierRow struct {
	Path, Code, Name string
	Kind             Label
	Standard         bool
	Updated          time.Time
}

// HierList is a page of the hierarchies: the kinds as tabs, the code and
// standard filters as typed, the hierarchies with the next page's way, the
// API's refusal, or that a filter is no valid value; New is the new
// hierarchy's form for a person who may request center changes.
type HierList struct {
	Tabs       []StatusTab
	Kind, Code string
	Standard   string
	Rows       []HierRow
	More       string
	New        bool
	Invalid    bool
	Refusal    *Refusal
}

// Hierarchies is the hierarchies' list (ADR-0050 §3, ADR-0085): the
// standard and alternative hierarchies of cost and profit centers by
// code, each linked to its tree; the center changes, and the new
// hierarchy's form for a person who may request one.
func Hierarchies(s Shell, l HierList) templ.Component {
	return Screen(s, hierarchiesPage(l))
}

// hierarchiesPage fills the list.
func hierarchiesPage(l HierList) ds.ListPage {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.HierNavChanges), Href: CenterChangesPath, Icon: "history"}}
	if l.New {
		actions = append(actions, ds.Button{Label: ds.M(i18n.HierNew), Kind: ds.Primary, Href: NewHierarchyPath, Icon: "add"})
	}
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.HierTitle), Sub: ds.M(i18n.HierLead), Tabs: statusTabs(i18n.HierKindNav, l.Tabs),
			Actions: ds.Group(actions...)},
		Filters: ds.FilterBar{Action: HierarchiesPath, Hidden: []ds.Hidden{{Name: FieldHierKind, Value: l.Kind}},
			Clear: HierarchiesFor(url.Values{FieldHierKind: {l.Kind}}),
			Fields: []ds.Field{
				{Kind: ds.SelectField, ID: "hierarchies-standard", Name: FieldHierStandard, Label: ds.M(i18n.HierStandardFilter),
					Options: hierStandardOptions(l.Standard)},
				{ID: "hierarchies-code", Name: FieldHierCode, Label: ds.M(i18n.HierCode), Help: ds.M(i18n.HierCodeFilterHint), Value: l.Code, Code: true,
					Attrs: templ.Attributes{"autocomplete": "off", "translate": "no"}},
			}},
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.HierRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = hierarchiesTable(l)
	}
	return p
}

// hierStandardOptions are the standard filter's choices: either, the
// standard hierarchies or the alternative ones.
func hierStandardOptions(chosen string) []ds.Option {
	return []ds.Option{{Label: ds.M(i18n.HierStandardAll)}, {Value: "true", Label: ds.M(i18n.HierStandard), Selected: chosen == "true"},
		{Value: "false", Label: ds.M(i18n.HierAlternative), Selected: chosen == "false"}}
}

// hierarchiesTable is a page of hierarchies, each linked to its tree. A
// name is the tenant's text, shown as data.
func hierarchiesTable(l HierList) ds.Table {
	t := ds.Table{
		Caption:    ds.M(i18n.HierTitle),
		Columns:    columns([]i18n.Key{i18n.HierCode, i18n.HierName, i18n.HierKind, i18n.HierType, i18n.HierUpdated}),
		Empty:      ds.Empty{Icon: "branch", Title: ds.M(i18n.HierEmpty), Body: ds.M(i18n.HierEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Code), ds.Data(r.Name), labelMsg(r.Kind),
			hierType(r.Standard), ds.Date(r.Updated)}})
	}
	return t
}

// hierType says whether a hierarchy is its kind's standard one, which
// every active center sits in, or an alternative one.
func hierType(standard bool) ds.Tag {
	if standard {
		return ds.Tag{Label: ds.M(i18n.HierStandard), Tone: ds.Info}
	}
	return ds.Tag{Label: ds.M(i18n.HierAlternative)}
}
