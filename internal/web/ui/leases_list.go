package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Leases is the lease contracts' list on the list template (ADR-0085):
// the contracts of the companies the person may act in, the active ones
// first, by status in tabs, filtered by company and lessor, each linked
// to its page; the new contract is the page's primary action, the
// liability's split a second one.
func Leases(s Shell, l LeaseList) templ.Component {
	return Screen(s, leasesPage(l))
}

// leasesPage fills the list: a filter that is not valid or the API's
// refusal takes the table's place.
func leasesPage(l LeaseList) ds.ListPage {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.LeaseSplitTitle), Icon: "scales", Href: l.Split}}
	if l.New != "" {
		actions = append([]templ.Component{ds.Button{Label: ds.M(i18n.LeaseNew), Kind: ds.Primary, Icon: "add", Href: l.New}}, actions...)
	}
	p := ds.ListPage{Filters: leaseFilters(l), Header: ds.PageHeader{Title: ds.M(i18n.LeaseNav), Sub: ds.M(i18n.LeaseLead),
		Tabs: statusTabs(i18n.LeaseTabs, l.Tabs), Actions: ds.Group(actions...)}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.LeaseListRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.LessorError != "":
		p.Notice = ds.Message{Tone: ds.Warning, ID: "lease-lessor-error", Title: ds.M(i18n.LeaseListRefused), Body: ds.M(l.LessorError)}
	default:
		p.Notice, p.Table = leaseTerms(l.Rows), leasesTable(l)
	}
	return p
}

// leaseTerms are the page's contracts from commencement to end on one
// time axis, as a Gantt chart (PO 11 Dec 2026, the design system's
// complex charts): which run together, which end first and which have not
// begun, that a column of dates does not show at a glance. A contract is
// its number and lessor; its status is in its tooltip and the chart's
// table, all in one colour. Without a contract, nothing.
func leaseTerms(rows []LeaseRow) ds.Gantt {
	g := ds.Gantt{Title: ds.M(i18n.LeaseTermsChart), Sub: ds.M(i18n.LeaseTermsChartSub), Category: ds.M(i18n.LeaseNumber), Start: ds.M(i18n.LeaseStart),
		End: ds.M(i18n.LeaseEnd), State: ds.M(i18n.LeaseStatus), Span: 12}
	for _, r := range rows {
		label := r.Number
		if r.Lessor.Name != "" {
			label += " " + r.Lessor.Name
		}
		g.Rows = append(g.Rows, ds.GanttBar{Label: label, Start: r.Start, End: r.End, State: labelMsg(r.Status)})
	}
	return g
}

// leaseFilters are the list's filters, a plain GET form keeping the
// status: the company (not offered when the companies could not be
// listed) and the lessor, searched among the suppliers (the chosen
// company's).
func leaseFilters(l LeaseList) ds.FilterBar {
	bar := ds.FilterBar{Action: LeasesPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}}
	if l.Company != "" || l.Lessor != "" {
		bar.Clear = LeasesFor(map[string][]string{FieldStatus: {l.Status}})
	}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("lease-company", l.Companies))
	}
	bar.Fields = append(bar.Fields, filtered(rehinted(msgError(ds.Field{ID: "lease-lessor", Name: FieldLeaseLessor, Label: ds.M(i18n.LeaseLessor),
		Help: ds.M(i18n.LeaseLessorFilterHint), Value: l.Lessor, Code: true, Attrs: templ.Attributes{"translate": "no"}}, l.LessorError), l.Lessors, ""),
		l.Lessors.Search("#lease-company")))
	return bar
}

// leasesTable is a page of contracts.
func leasesTable(l LeaseList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.LeaseNav),
		Columns: columns([]i18n.Key{i18n.LeaseNumber, i18n.LeaseLessor, i18n.FilterCompany, i18n.LeaseStart, i18n.LeaseEnd, i18n.LeasePayment,
			i18n.LeaseFrequency, i18n.LeaseStatus}, i18n.LeasePayment),
		Empty:      ds.Empty{Icon: "key", Title: ds.M(i18n.LeaseEmpty), Body: ds.M(i18n.LeaseEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), partyCell(r.Lessor), code(r.Company), ds.Date(r.Start),
			ds.Date(r.End), money(r.Payment), labelMsg(r.Frequency), leaseStatus(r.Status, r.State)}})
	}
	return t
}

// leaseStatus is a contract's status in words, toned by the API's value:
// a draft has posted nothing, an active contract has.
func leaseStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"draft": ds.Info, "active": ds.Success}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}
