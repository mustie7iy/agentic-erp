package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// BillingDocuments is the billing documents' list (ADR-0085): their
// statuses as tabs, filtered by company and document number, or those of
// one sales order, each linked to its page.
func BillingDocuments(s Shell, l BillingList) templ.Component {
	return Screen(s, billingListPage(l))
}

// billingListPage fills the list.
func billingListPage(l BillingList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.BillingTitle), Sub: ds.M(i18n.BillingLead), Tabs: statusTabs(i18n.BillingStatusNav, l.Tabs)},
		Filters: billingFilters(l.Filters),
	}
	var actions []templ.Component
	if l.Order != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.BillingOrderOpen), Href: l.Order})
	}
	if l.Intercompany != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ICBillingLink), Href: l.Intercompany, Icon: "building-multiple"})
	}
	p.Header.Actions = ds.Group(actions...)
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.BillingRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = billingTable(l)
	}
	return p
}

// billingFilters are the list's filters, a plain GET form keeping the
// status and the order the list is of.
func billingFilters(f BillingFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: BillingPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: BillingOrder, Value: f.Order}},
		Clear: BillingFor(url.Values{FieldStatus: {f.Status}, BillingOrder: {f.Order}})}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("billing-company", f.Companies))
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "billing-number", Name: FieldNumber, Label: ds.M(i18n.BillingNumberFilter), Value: f.Number, Code: true})
	return bar
}

// billingTable is a page of billing documents, the latest first. The
// customer's and the company's names are data.
func billingTable(l BillingList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.BillingTitle),
		Columns: columns([]i18n.Key{i18n.BillingNumber, i18n.BillingDate, i18n.BillingCustomer, i18n.BillingOrder, i18n.InvoiceCompany, i18n.BillingAmount,
			i18n.PeriodStatus, i18n.BillingInvoice}, i18n.BillingAmount),
		Empty:      ds.Empty{Icon: "document-arrow-right", Title: ds.M(i18n.BillingEmpty), Body: ds.M(i18n.BillingEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer), code(r.Order),
			ds.Data(r.Company), money(r.Amount), labelTag(r.Status, billingTone(r.Status)), code(r.Invoice)}})
	}
	return t
}

// billingTone is the tone of a document's status; the word says it.
func billingTone(l Label) string {
	switch l.Key {
	case i18n.BillingStatusPosted:
		return ds.Success
	case i18n.BillingStatusCreated:
		return ds.Info
	default:
		return ds.Neutral
	}
}
