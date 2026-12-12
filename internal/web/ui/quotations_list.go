package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Quotations is the quotations' list (ADR-0067 §2, ADR-0085): by status
// as tabs, filtered by company and document number, the latest first,
// each linked to its page; a person who may write quotations makes a new
// one from here.
func Quotations(s Shell, l QuotationList) templ.Component {
	return Screen(s, quotationsPage(l))
}

// quotationsPage fills the list.
func quotationsPage(l QuotationList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.QuotationsTitle), Sub: ds.M(i18n.QuotationsLead), Tabs: statusTabs(i18n.QuotationStatusNav, l.Tabs)},
		Filters: quotationFilters(l.Filters),
	}
	if l.CanWrite {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.QuotationNew), Kind: ds.Primary, Icon: "add", Href: NewQuotationPath,
			Attrs: templ.Attributes{"id": "quotation-new-button"}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.QuotationsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = quotationsTable(l)
	}
	return p
}

// quotationFilters are the list's filters, a plain GET form keeping the
// status. The companies are not offered when they could not be listed.
func quotationFilters(f QuotationFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: QuotationsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}},
		Clear: QuotationsFor(url.Values{FieldStatus: {f.Status}})}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("quotations-company", f.Companies))
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "quotations-number", Name: FieldDocumentNumber, Label: ds.M(i18n.QuotationNumber), Value: f.Number,
		Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}})
	return bar
}

// quotationsTable is a page of quotations. The customer's and the
// company's names are data.
func quotationsTable(l QuotationList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.QuotationsTitle),
		Columns: columns([]i18n.Key{i18n.QuotationNumber, i18n.QuotationCustomer, i18n.InvoiceCompany, i18n.QuotationDate, i18n.QuotationValidUntil,
			i18n.QuotationNet, i18n.PeriodStatus}, i18n.QuotationNet),
		Empty:      ds.Empty{Icon: "document-text", Title: ds.M(i18n.QuotationsEmpty), Body: ds.M(i18n.QuotationsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), partyCell(r.Customer), party(r.Company), ds.Date(r.Date),
			ds.Date(r.ValidUntil), money(r.Net), labelTag(r.Status, quotationTone(r.Status))}})
	}
	return t
}

// quotationTone is the tone of a quotation's status; the word says it.
func quotationTone(l Label) string {
	switch l.Key {
	case i18n.QuotationStatusOpen:
		return ds.Info
	case i18n.QuotationStatusAccepted:
		return ds.Success
	case i18n.QuotationStatusRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}
