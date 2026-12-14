package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OrgUnits is the org units' list on the list template (ADR-0085): the
// purchasing organisations, plants, storage locations and sales
// organisations of the companies the person has access to, by code,
// filtered by company, kind and status, each linked to its page; the
// companies themselves are a link away.
func OrgUnits(s Shell, l OrgUnitList) templ.Component {
	return Screen(s, orgUnitsPage(l))
}

// orgUnitsPage fills the list: the new unit is the page's primary action
// for a person who may create one; a filter that is not valid or the
// API's refusal takes the table's place.
func orgUnitsPage(l OrgUnitList) ds.ListPage {
	companies := ds.Button{Label: ds.M(i18n.OrgUnitCompanies), Icon: "building", Href: CompaniesPath}
	p := ds.ListPage{Filters: orgUnitFilters(l),
		Header: ds.PageHeader{Title: ds.M(i18n.OrgUnitTitle), Sub: ds.M(i18n.OrgUnitLead), Actions: companies}}
	if l.New != "" {
		p.Header.Actions = ds.Group(ds.Button{Label: ds.M(i18n.OrgUnitNew), Kind: ds.Primary, Icon: "add", Href: l.New}, companies)
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.OrgUnitRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = orgUnitTable(l.Rows, true)
		p.Table.Pagination = ds.Pagination{Next: l.More}
	}
	return p
}

// orgUnitFilters are the list's filters, a plain GET form: the company
// (not offered when the companies could not be listed), the kind and the
// status.
func orgUnitFilters(l OrgUnitList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: OrgUnitsPath}
	if f.Company != "" || f.Kind != "" || f.Status != "" {
		bar.Clear = OrgUnitsPath
	}
	if len(l.Companies) > 0 {
		bar.Fields = append(bar.Fields, companyChoice("orgunit-company", l.Companies))
	}
	bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "orgunit-kind", Name: FieldOrgUnitKind, Label: ds.M(i18n.OrgUnitKind),
		Options: choices(i18n.OrgUnitKindAll, OrgUnitKinds, f.Kind)}, statusField("orgunit-status", f.Status))
	return bar
}

// orgUnitTable is a table of org units: the list's, with each unit's
// company, or a unit's children, without.
func orgUnitTable(rows []OrgUnitRow, company bool) ds.Table {
	labels := []i18n.Key{i18n.OrgUnitCode, i18n.OrgUnitName, i18n.OrgUnitKind}
	if company {
		labels = append(labels, i18n.FilterCompany)
	}
	t := ds.Table{
		Caption: ds.M(i18n.OrgUnitListLabel),
		Columns: columns(append(labels, i18n.MasterStatus)),
		Empty:   ds.Empty{Icon: "organization", Title: ds.M(i18n.OrgUnitEmpty), Body: ds.M(i18n.OrgUnitEmptyBody)},
	}
	if !company {
		t.Caption, t.Empty = ds.M(i18n.OrgUnitChildren), ds.Empty{Title: ds.M(i18n.OrgUnitChildrenNone)}
	}
	for _, r := range rows {
		cells := []templ.Component{ds.Code(r.Code), ds.Data(r.Name), labelMsg(r.Kind)}
		if company {
			cells = append(cells, party(r.Company))
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, masterStatus(r.Status))})
	}
	return t
}
