package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// LeaseSplitPage is the lease liability's split into current and
// non-current at a key date, on the document template: the company, key
// date and ledger asked (a plain GET form), then the totals, the
// reconciliation to the lease liability account and a page of the
// contracts, every figure the API's.
func LeaseSplitPage(s Shell, f LeaseSplit) templ.Component {
	return Screen(s, leaseSplitPage(f))
}

// leaseSplitPage fills the document.
func leaseSplitPage(f LeaseSplit) ds.DocumentPage {
	title := ds.M(i18n.LeaseSplitTitle)
	p := ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNav), Href: LeasesPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.LeaseSplitLead)}}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	body := []templ.Component{ds.Card{Body: leaseSplitAsk(f)}}
	if r := f.Report; r != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.LeaseSplitTotals), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.FilterCompany), Value: ds.Data(r.Company)}, {Label: ds.M(i18n.LeaseLedger), Value: ds.Data(r.Ledger)},
			{Label: ds.M(i18n.LeaseKeyDate), Value: ds.Date(r.KeyDate)}, {Label: ds.M(i18n.LeaseUntil), Value: ds.Date(r.Until)},
			{Label: ds.M(i18n.LeaseLiability), Value: money(r.Liability)}, {Label: ds.M(i18n.LeaseCurrent), Value: money(r.Current)},
			{Label: ds.M(i18n.LeaseNonCurrent), Value: money(r.NonCurrent)}, {Label: ds.M(i18n.LeaseNotPosted), Value: money(r.NotPosted)}}}},
			ds.Card{Title: ds.M(i18n.LeaseReconTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
				{Label: ds.M(i18n.LeaseAccount), Value: ds.Data(r.Account)}, {Label: ds.M(i18n.LeaseBalance), Value: money(r.Balance)},
				{Label: ds.M(i18n.LeasePostedLiability), Value: money(r.Posted)}, {Label: ds.M(i18n.LeaseDifference), Value: money(r.Difference)}}}},
			ds.Card{Title: ds.M(i18n.LeaseSplitItems), Body: leaseSplitTable(*r)})
	}
	p.Body = ds.Group(body...)
	return p
}

// leaseSplitAsk asks for the company, the key date and the ledger: a GET
// form, which reads the split.
func leaseSplitAsk(f LeaseSplit) ds.Form {
	company := msgError(ds.Field{Kind: ds.SelectField, ID: "lease-split-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.LeaseCompanyChoose)}}, options(f.Companies)...)}, f.CompanyError)
	date := msgError(ds.Field{Kind: ds.DateField, ID: "lease-split-date", Name: FieldLeaseKeyDate, Label: ds.M(i18n.LeaseKeyDate),
		Help: ds.M(i18n.LeaseKeyDateHint), Value: f.KeyDate, Required: true}, f.DateError)
	fields := []ds.Field{company, date}
	if f.Ledgers != nil {
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "lease-split-ledger", Name: FieldLedger, Label: ds.M(i18n.LeaseLedger),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.LeaseLedgerLeading)}}, options(f.Ledgers)...)})
	}
	return ds.Form{ID: "lease-split-ask", Action: LeaseSplitPath, Get: true, Sections: []ds.Section{{Fields: fields}},
		Actions: ds.Button{Label: ds.M(i18n.LeaseSplitShow), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "lease-split-show"}}}
}

// leaseSplitTable is a page of the split's contracts.
func leaseSplitTable(r LeaseSplitReport) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.LeaseSplitItems), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LeaseNumber, i18n.LeaseLessor, i18n.LeaseCenter, i18n.LeaseEnd, i18n.LeaseLiability, i18n.LeaseCurrent,
			i18n.LeaseNonCurrent, i18n.LeaseNotPosted}, i18n.LeaseLiability, i18n.LeaseCurrent, i18n.LeaseNonCurrent, i18n.LeaseNotPosted),
		Empty:      ds.Empty{Icon: "scales", Title: ds.M(i18n.LeaseSplitNone)},
		Pagination: ds.Pagination{Prev: r.Prev, Next: r.More}}
	for _, it := range r.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(it.Number, it.Path), partyCell(it.Lessor), code(it.Center), ds.Date(it.End),
			money(it.Liability), money(it.Current), money(it.NonCurrent), money(it.NotPosted)}})
	}
	return t
}
