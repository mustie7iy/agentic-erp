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

// CompaniesManaged is the companies' list with the new company's form
// as its primary action for a person who may create one (batch 123, lane
// orgunits): "" in New offers none.
func CompaniesManaged(s Shell, l CompanyList, ma CompanyFormManage) templ.Component {
	p := companiesPage(l)
	if ma.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.OrgUnitCompanyNew), Kind: ds.Primary, Icon: "add", Href: ma.New}
	}
	return Screen(s, p)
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

// CompanyManaged is one company with what a person who may manage
// companies may do there (batch 123, lane orgunits): its change form and
// its org units in the header, its decisions in its status (activate an
// inactive one, block an active one with a reason, unblock a blocked
// one) first in its body, and what was just done or the API's refusal
// of a decision as its notice.
func CompanyManaged(s Shell, cp CompanyPage, ma CompanyFormManage) templ.Component {
	d := companyDocument(cp)
	actions := []templ.Component{}
	if ma.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OrgUnitCompanyEdit), Icon: "edit", Href: ma.Edit})
	}
	if ma.Units != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OrgUnitTitle), Icon: "organization", Href: ma.Units})
	}
	if d.Header.Actions != nil {
		actions = append(actions, d.Header.Actions)
	}
	if len(actions) > 0 {
		d.Header.Actions = ds.Group(actions...)
	}
	forms := make([]ds.ActionForm, 0, len(ma.Actions))
	for _, a := range ma.Actions {
		forms = append(forms, orgUnitDecision(a))
	}
	body := []templ.Component{ds.Decisions{Label: ds.M(i18n.OrgUnitCompanyDecisions), Forms: forms}}
	if d.Body != nil {
		body = append(body, d.Body)
	}
	d.Body = ds.Group(body...)
	d.Notice = journalNotice("company-done", ma.Done, ma.Refusal)
	return Screen(s, d)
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
