package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostCenters is the cost centers' list (listCostCenters, SAP KS13): the
// active ones first, by code, each with its company, person responsible,
// validity and status, and whether a change of it waits for approval.
func CostCenters(s Shell, l CenterList) templ.Component { return Screen(s, centersPage(l)) }

// centersPage fills the list: the statuses are its tabs, the request of
// a new cost center its primary action; a filter that is not valid or
// the API's refusal takes the table's place.
func centersPage(l CenterList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.CenterTitle), Sub: ds.M(i18n.CenterLead), Tabs: statusTabs(i18n.CenterTabs, l.Tabs)},
		Filters: centerFilters(l), Notice: centerListNotice(l)}
	if p.Notice == nil {
		p.Table = centerTable(l)
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CenterNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	return p
}

// centerListNotice is what takes the table's place: a filter that is not
// valid or the API's refusal; nil when the table is shown.
func centerListNotice(l CenterList) templ.Component {
	if l.Invalid {
		return ds.Message{Tone: ds.Danger, Title: ds.M(i18n.CenterRefused), Body: ds.M(i18n.FilterInvalid)}
	}
	if l.Refusal != nil {
		return RefusalMessage(*l.Refusal)
	}
	return nil
}

// centerFilters are the list's company, offered only when the companies
// could be listed, and code, a plain GET form keeping the status.
func centerFilters(l CenterList) ds.FilterBar {
	bar := ds.FilterBar{Action: CostCentersPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}, Clear: CostCentersPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("centers-company", l.Companies))
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "centers-code", Name: FieldCenterCode, Label: ds.M(i18n.CenterCode), Help: ds.M(i18n.CenterCodeFilterHint),
		Value: l.Code, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}})
	return bar
}

// centerTable is a page of cost centers, each leading to its page.
func centerTable(l CenterList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CenterCaption),
		Columns: columns([]i18n.Key{i18n.CenterCode, i18n.CenterName, i18n.CenterCompany, i18n.CenterResponsible, i18n.CenterFrom, i18n.CenterTo,
			i18n.CenterStatus}),
		Empty:      ds.Empty{Icon: "organization", Title: ds.M(i18n.CenterEmpty), Body: ds.M(i18n.CenterEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		status := templ.Component(centerTag(r.Status, r.State))
		if r.Pending {
			status = ds.Group(status, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CenterChangePending), Tone: ds.Warning, Small: true})
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), party(r.Company), ds.Data(r.Responsible),
			ds.Date(r.From), centerEnd(r.From, r.To), status}})
	}
	return t
}

// centerTones are the tones of a cost center's or a change's status.
var centerTones = map[string]string{"active": ds.Success, "applied": ds.Success, "pending": ds.Warning, "rejected": ds.Danger}

// centerTag is a status in its words, with its tone.
func centerTag(l Label, state string) ds.Tag { return labelTag(l, centerTones[state]) }

// centerEnd is the end (exclusive) of a validity that starts at from:
// the words for an open end, or the dash where there is no validity yet.
func centerEnd(from, to time.Time) templ.Component {
	if to.IsZero() && !from.IsZero() {
		return ds.M(i18n.CenterOpenEnd)
	}
	return ds.Date(to)
}
