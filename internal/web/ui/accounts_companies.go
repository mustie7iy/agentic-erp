package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Companies is the companies' list (batch 117, ADR-0085) on the list
// template: the legal entities the person has access to, by code, each
// linked to its page. Companies are read only here.
func Companies(s Shell, l CompanyList) templ.Component {
	return Screen(s, companiesPage(l))
}

// companiesPage fills the list.
func companiesPage(l CompanyList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.MasterCompaniesTitle), Sub: ds.M(i18n.MasterCompaniesLead)},
		Filters: ds.FilterBar{Action: CompaniesPath, Clear: CompaniesPath, Fields: []ds.Field{statusField("companies-status", l.Status)}}}
	if l.Refusal != nil {
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	p.Table = ds.Table{
		Caption: ds.M(i18n.MasterCompaniesCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.MasterCompanyCode)}, {Label: ds.M(i18n.MasterName)}, {Label: ds.M(i18n.MasterCompanyCountry)},
			{Label: ds.M(i18n.MasterCompanyCurrency)}, {Label: ds.M(i18n.MasterStatus)}},
		Empty:      ds.Empty{Icon: "building", Title: ds.M(i18n.MasterCompaniesEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		p.Table.Rows = append(p.Table.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Code), ds.Data(r.Name), ds.Code(r.Country), ds.Code(r.Currency), masterStatus(r.Status),
		}})
	}
	return p
}

// Company is one company on the document template, read only: its code,
// name, country, currency and status, its date today in its time zone
// and the ledgers it keeps. It shows what the API returns of a company
// and nothing else.
func Company(s Shell, cp CompanyPage) templ.Component {
	return Screen(s, companyDocument(cp))
}

// companyDocument fills the document.
func companyDocument(cp CompanyPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.MasterName), Value: ds.Data(cp.Name)},
		{Label: ds.M(i18n.MasterCompanyCountry), Value: ds.Code(cp.Country)},
		{Label: ds.M(i18n.MasterCompanyCurrency), Value: ds.Code(cp.Currency)},
	}
	if cp.Today != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MasterCompanyToday), Value: ds.Date(cp.Today.Date)},
			ds.Fact{Label: ds.M(i18n.MasterCompanyZone), Value: ds.Code(cp.Today.Zone)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.MasterUpdated), Value: ds.Date(cp.UpdatedAt.UTC())})
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MasterNavCompanies), Href: CompaniesPath}, {Label: ds.M(i18n.MasterCompanyTitle)}},
		Title:      ds.M(i18n.MasterCompanyTitle), Code: cp.Code, Status: masterStatus(cp.Status), Facts: ds.Facts{Items: facts},
	}
	if cp.Accounts != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MasterCompanyAccounts), Href: cp.Accounts}
	}
	var body templ.Component
	if cp.Ledgers != nil {
		body = ds.Card{Title: ds.M(i18n.MasterCompanyLedgers), Body: companyLedgers(cp.Ledgers)}
	}
	return ds.DocumentPage{Header: header, Body: body}
}

// companyLedgers are the ledgers the company keeps, the leading one
// first.
func companyLedgers(ledgers []CompanyLedger) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MasterCompanyLedgers),
		Columns: []ds.Column{{Label: ds.M(i18n.PeriodLedger)}, {Label: ds.M(i18n.MasterName)}, {Label: ds.M(i18n.MasterLedgerPrinciple)},
			{Label: ds.M(i18n.MasterLedgerRole)}},
		Empty: ds.Empty{Title: ds.M(i18n.MasterLedgersEmpty)},
	}
	for _, l := range ledgers {
		role := ds.Tag{Label: ds.M(i18n.MasterLedgerParallel)}
		if l.Leading {
			role = ds.Tag{Label: ds.M(i18n.MasterLedgerLeading), Tone: ds.Info}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(l.Code), ds.Data(l.Name), ds.Code(l.Principle), role}})
	}
	return t
}
