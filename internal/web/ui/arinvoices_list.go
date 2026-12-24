package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ArInvoices is the customer invoices' list (ADR-0063, ADR-0085): the
// invoices, credit memos and debit memos by status as tabs, filtered by
// company, kind and number, each linked to its page, with the form of a
// new one for a person who may enter one.
func ArInvoices(s Shell, l ArInvoiceList) templ.Component {
	return Screen(s, arInvoicesPage(l))
}

// arInvoicesPage fills the list.
func arInvoicesPage(l ArInvoiceList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.ArInvoiceNav), Sub: ds.M(i18n.ArInvoiceListLead),
			Tabs: statusTabs(i18n.ArInvoiceStatusNav, l.Tabs)},
		Filters: arInvoiceFilters(l),
		// The receivables documents of lane scrcoll, read with the list's
		// own permission.
		Toolbar: ds.Toolbar{Start: ds.Group(arLinkOf(ArLink{Kind: ArDownPayments}), arLinkOf(ArLink{Kind: ArRefunds}), arLinkOf(ArLink{Kind: ArReliefs}))},
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ArInvoiceNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ArInvoiceListRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = arInvoicesTable(l)
	}
	return p
}

// arInvoiceFilters are the list's filters, a plain GET form keeping the
// status, and the customer and the invoice a link filtered it by.
func arInvoiceFilters(l ArInvoiceList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: ArInvoicesPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: FieldArInvoiceCustomer, Value: f.Customer},
		{Name: FieldArInvoiceReference, Value: f.Reference}}, Clear: ArInvoicesFor(statusOnly(f.Status))}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("arinvoices-company", f.Companies))
	}
	bar.Fields = append(bar.Fields,
		ds.Field{Kind: ds.SelectField, ID: "arinvoices-kind", Name: FieldArInvoiceKind, Label: ds.M(i18n.ArInvoiceKind),
			Options: choices(i18n.ArInvoiceKindAll, l.Kinds, f.Kind)},
		ds.Field{ID: "arinvoices-number", Name: FieldDocumentNumber, Label: ds.M(i18n.ArInvoiceNumber), Value: f.Number, Code: true,
			Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}})
	return bar
}

// arInvoicesTable is a page of documents, the latest first. A customer's
// name is data.
func arInvoicesTable(l ArInvoiceList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ArInvoiceNav),
		Columns: columns([]i18n.Key{i18n.ArInvoiceNumber, i18n.ArInvoiceKind, i18n.ArInvoiceCustomer, i18n.InvoiceCompany, i18n.ArInvoiceDate,
			i18n.ArInvoiceDue, i18n.ArInvoiceGross, i18n.PeriodStatus}, i18n.ArInvoiceGross),
		Empty:      ds.Empty{Icon: "receipt-money", Title: ds.M(i18n.ArInvoiceEmpty), Body: ds.M(i18n.ArInvoiceEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), labelMsg(r.Kind), partyCell(r.Customer), party(r.Company), ds.Date(r.Date), optionalDate(r.Due), money(r.Gross),
			arInvoiceStatus(r.Status),
		}})
	}
	return t
}

// arInvoiceStatus is a document's status in words, its tone beside it.
func arInvoiceStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.ArInvoiceStatusPosted:
		return labelTag(l, ds.Success)
	case i18n.ArInvoiceStatusDraft:
		return labelTag(l, ds.Info)
	default:
		return labelTag(l, ds.Neutral)
	}
}
