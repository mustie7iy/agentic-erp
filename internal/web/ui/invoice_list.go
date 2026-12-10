package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Invoices is the supplier invoice queue (ADR-0052 §2, T73e): the
// invoices by status (on hold: the AP exceptions), filtered by the API's
// own filters, each linked to its page. It is a list of the design system
// (ds.ListPage, ADR-0085): the statuses as the header's tabs, the filters
// as a plain GET form, so a filtered queue is an address to keep or share.
func Invoices(s Shell, l InvoiceList) templ.Component {
	return Screen(s, invoicesPage(l))
}

// invoicesPage fills the list.
func invoicesPage(l InvoiceList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.InvoicesTitle), Sub: ds.M(i18n.InvoicesLead), Tabs: invoiceTabs(l.Tabs)},
		Filters: invoiceFilters(l.Filters, l.Companies),
	}
	if l.Capture {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CaptureLink), Href: CapturePath, Kind: ds.Primary, Icon: "add"}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, ID: "invoices-invalid", Title: ds.M(i18n.InvoicesRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = invoiceRefusal(*l.Refusal)
	default:
		p.Table = invoicesTable(l)
	}
	return p
}

// invoiceTabs are the queue's statuses, each a link keeping the filters.
func invoiceTabs(tabs []StatusTab) ds.Tabs {
	out := ds.Tabs{Label: ds.M(i18n.InvoicesStatusNav)}
	for _, t := range tabs {
		out.Items = append(out.Items, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// invoiceFilters are the queue's filters; the status and the supplier
// travel as they are, the supplier shown as a filter to remove. A choice
// of company that could not be listed is not offered.
func invoiceFilters(f InvoiceFilters, companies []Option) ds.FilterBar {
	bar := ds.FilterBar{Action: InvoicesPath, Hidden: []ds.Hidden{{Name: "status", Value: f.Status}}, Clear: QueuePath(statusOnly(f.Status))}
	if f.Supplier.ID != "" {
		bar.Hidden = append(bar.Hidden, ds.Hidden{Name: "supplier_id", Value: f.Supplier.ID})
		bar.Chips = []ds.Chip{{Label: ds.M(i18n.FilterSupplierChip, supplierText(f.Supplier)), Remove: f.SupplierClear}}
	}
	if companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-company", Name: "legal_entity_id", Label: ds.M(i18n.FilterCompany),
			Options: append([]ds.Option{{Label: ds.M(i18n.FilterCompanyAll)}}, options(companies)...), Attrs: invoiceTyped()})
	}
	return invoiceFilterFields(bar, f)
}

// invoiceFilterFields adds the filters a person types: the number and
// the invoice dates, each with what is wrong with it.
func invoiceFilterFields(bar ds.FilterBar, f InvoiceFilters) ds.FilterBar {
	bar.Fields = append(bar.Fields,
		ds.Field{ID: "filter-number", Name: "document_number", Label: ds.M(i18n.FilterNumber), Help: ds.M(i18n.FilterNumberHint), Value: f.Number,
			Attrs: invoiceTyped()},
		ds.Field{Kind: ds.DateField, ID: "filter-from", Name: "invoice_date_from", Label: ds.M(i18n.FilterFrom), Help: ds.M(i18n.FilterDateHint),
			Value: f.From, Error: invoiceMsg(f.FromError), Attrs: invoiceTyped()},
		ds.Field{Kind: ds.DateField, ID: "filter-to", Name: "invoice_date_to", Label: ds.M(i18n.FilterTo), Help: ds.M(i18n.FilterDateHint),
			Value: f.To, Error: invoiceMsg(f.ToError), Attrs: invoiceTyped()})
	return bar
}

// invoiceTyped marks a control whose value is what a person typed or the
// API's data: never translated.
func invoiceTyped() templ.Attributes { return templ.Attributes{"translate": "no"} }

// invoiceMsg is the message for k, none for no key.
func invoiceMsg(k i18n.Key) ds.Msg {
	if k == "" {
		return ds.Msg{}
	}
	return ds.M(k)
}

// invoicesTable is a page of the queue. Its texts are data: the
// supplier's reference and name may come from a captured document. The
// supplier's name filters the queue by it; the agent that entered an
// invoice is named, a person is not (the list does not read them).
func invoicesTable(l InvoiceList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.InvoicesListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.FilterNumber)}, {Label: ds.M(i18n.InvoiceStatus)}, {Label: ds.M(i18n.InvoiceGross), Numeric: true},
			{Label: ds.M(i18n.InvoiceSupplier)}, {Label: ds.M(i18n.InvoiceReference)}, {Label: ds.M(i18n.InvoiceDate)}, {Label: ds.M(i18n.InvoiceCompany)},
			{Label: ds.M(i18n.InvoiceKind)}, {Label: ds.M(i18n.InvoiceHold)}, {Label: ds.M(i18n.InvoiceEnteredBy)}},
		Empty:      ds.Empty{Icon: "receipt", Title: ds.M(i18n.InvoicesEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		var agent templ.Component
		if r.Agent != nil {
			agent = ds.Principal{Name: r.Agent.Text, Agent: r.Agent.Agent}
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), invoiceStatus(r.Status), ds.Money(r.Gross.Amount, r.Gross.Currency), ds.DataLink{Text: supplierText(r.Supplier), Href: r.FilterPath},
			ds.Data(r.Reference), ds.Date(r.Date), ds.Data(r.Company), invoiceLabel(r.Kind), ds.Data(r.HoldReason), agent,
		}})
	}
	return t
}

// invoiceLabel is an open enumeration's value: the catalog's name for it,
// or the value as it is, a code never translated.
func invoiceLabel(l Label) templ.Component {
	if l.Key == "" {
		return ds.Code(l.Raw)
	}
	return ds.M(l.Key)
}

// invoiceStatus is an invoice's status as a tag: its word, and a tone for
// the posted and the held.
func invoiceStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.InvoiceStatusPosted:
		return ds.Tag{Label: labelMsg(l), Tone: ds.Success}
	case i18n.InvoiceStatusOnHold:
		return ds.Tag{Label: labelMsg(l), Tone: ds.Warning}
	case i18n.InvoiceStatusParked:
		return ds.Tag{Label: labelMsg(l), Tone: ds.Info}
	default:
		return ds.Tag{Label: labelMsg(l)}
	}
}

// invoiceRefusal is the API's refusal on an invoice's screens: the
// design system's message (RefusalMessage) with the figures and issues a
// refusal carries as fields (ADR-0052 decision D3): a refused tax's, and
// an outdated match's.
func invoiceRefusal(r Refusal) ds.Message {
	m := RefusalMessage(r)
	more := []templ.Component{m.Body}
	if r.Tax != nil {
		more = append(more, invoiceTax(*r.Tax))
	}
	if len(r.Issues) > 0 {
		more = append(more, invoiceIssues(r.Issues))
	}
	m.Body = ds.Group(more...)
	return m
}

// invoiceTax are a tax's figures (payables.tax_mismatch, ADR-0052
// decision D3): the tax the invoice states, the tax its codes' rates
// give, and each code's.
func invoiceTax(f TaxFigures) templ.Component {
	codes := ds.Table{Caption: ds.M(i18n.RefusalTaxCodes), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.LineTaxCode)}, {Label: ds.M(i18n.RefusalTaxCodeTax), Numeric: true}}}
	for _, c := range f.Codes {
		codes.Rows = append(codes.Rows, ds.Row{Cells: []templ.Component{ds.Code(c.Code), ds.Money(c.Tax.Amount, c.Tax.Currency)}})
	}
	return ds.Group(ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.RefusalTaxStated), Value: ds.Money(f.Stated.Amount, f.Stated.Currency)},
		{Label: ds.M(i18n.RefusalTaxCalculated), Value: ds.Money(f.Calculated.Amount, f.Calculated.Currency)}}}, codes)
}

// invoiceIssues are a match's issues: each one's words, the invoice line
// it concerns, and the API's explanation, shown as data.
func invoiceIssues(issues []Issue) ds.List {
	var list ds.List
	for _, is := range issues {
		title := []templ.Component{ds.Tag{Label: labelMsg(is.Label), Tone: ds.Warning}}
		if is.Line != 0 {
			title = append(title, ds.Value(" "), ds.M(i18n.MatchItem, is.Line))
		}
		list = append(list, ds.ListItem{Title: ds.Group(append(title, ds.Value(" "), ds.Data(is.Message))...)})
	}
	return list
}
