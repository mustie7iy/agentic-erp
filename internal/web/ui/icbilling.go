package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Intercompany billings (ADR-0082, As built S2i2; lane scrsales): the
// supplying company's bills of the goods issues of intercompany stock
// transport orders, each posted at once as a customer invoice of the
// receiving company, listed and shown. The texts are the i18n keys that
// begin with ICBilling.

// ICBillingsPath is the billings' list; FieldReceiving its filter by the
// receiving company.
const (
	ICBillingsPath = "/intercompany-billings"
	FieldReceiving = "receiving"
)

// ICBillingPath is a billing's page.
func ICBillingPath(id string) string { return ICBillingsPath + "/" + id }

// ICBillingsFor is the list with the query, "" values left out.
func ICBillingsFor(q url.Values) string { return listPath(ICBillingsPath, q) }

// ICBillingList is a page of intercompany billings: the companies to
// filter by, as billing and as billed.
type ICBillingList struct {
	Companies, Receiving []Option
	Rows                 []ICBillingRow
	More                 string
	Invalid              bool
	Refusal              *Refusal
}

// ICBillingRow is a billing in the list.
type ICBillingRow struct {
	Path, Number, Company, Receiving, Order, Invoice string
	Customer                                         PartyName
	Date                                             time.Time
	Gross                                            Money
}

// ICBillings is the list (ADR-0082), the latest billing date first.
func ICBillings(s Shell, l ICBillingList) templ.Component {
	return Screen(s, icBillingsPage(l))
}

// icBillingsPage fills the list.
func icBillingsPage(l ICBillingList) ds.ListPage {
	bar := ds.FilterBar{Action: ICBillingsPath, Clear: ICBillingsPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("icbilling-company", l.Companies))
		receiving := companyChoice("icbilling-receiving", l.Receiving)
		receiving.Name, receiving.Label = FieldReceiving, ds.M(i18n.ICBillingReceiving)
		bar.Fields = append(bar.Fields, receiving)
	}
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ICBillingTitle), Sub: ds.M(i18n.ICBillingLead)}, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ICBillingRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = icBillingsTable(l)
	}
	return p
}

// icBillingsTable is a page of billings. Names are data.
func icBillingsTable(l ICBillingList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ICBillingTitle),
		Columns: columns([]i18n.Key{i18n.BillingNumber, i18n.BillingDate, i18n.InvoiceCompany, i18n.ICBillingReceiving, i18n.BillingCustomer,
			i18n.ICBillingOrder, i18n.InvoiceGross, i18n.BillingInvoice}, i18n.InvoiceGross),
		Empty:      ds.Empty{Icon: "building-multiple", Title: ds.M(i18n.ICBillingEmpty), Body: ds.M(i18n.ICBillingEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), ds.Data(r.Company), ds.Data(r.Receiving),
			partyCell(r.Customer), code(r.Order), money(r.Gross), code(r.Invoice)}})
	}
	return t
}

// ICBillingPage is one billing: its companies, customer, order and goods
// issue, dates and amounts, the customer invoice and journal entry it
// posted, each linked for a person who may read it ("" otherwise), and
// its items.
type ICBillingPage struct {
	Number, Company, Receiving, Customer, CustomerPath string
	Order, OrderPath, Issue, IssuePath                 string
	Invoice, InvoicePath, Entry, EntryPath, Audit      string
	Date, Posting                                      time.Time
	Net, Tax, Gross                                    Money
	Items                                              []ICBillingItem
}

// ICBillingItem is an item billed: the order item, the quantity issued
// at the transfer price, its tax and the revenue account credited.
type ICBillingItem struct {
	No, OrderItem                  int32
	Description, Quantity, Unit    string
	Price                          Money
	PriceUnit                      int32
	Net, Tax                       Money
	Account, TaxCode, Jurisdiction string
}

// ICBilling is a billing's page (ADR-0082). Nothing is decided on it: a
// billing is posted when it is made, and its customer invoice is
// reversed on the invoice's own page.
func ICBilling(s Shell, b ICBillingPage) templ.Component {
	return Screen(s, icBillingDocument(b))
}

// icBillingDocument fills the page.
func icBillingDocument(b ICBillingPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(b.Company)},
		{Label: ds.M(i18n.ICBillingReceiving), Value: ds.Data(b.Receiving)},
		{Label: ds.M(i18n.BillingCustomer), Value: codeLink(b.Customer, b.CustomerPath)},
		{Label: ds.M(i18n.ICBillingOrder), Value: codeLink(b.Order, b.OrderPath)},
		{Label: ds.M(i18n.ICBillingIssue), Value: codeLink(b.Issue, b.IssuePath)},
		{Label: ds.M(i18n.BillingDate), Value: ds.Date(b.Date)},
		{Label: ds.M(i18n.InvoicePosting), Value: ds.Date(b.Posting)},
		{Label: ds.M(i18n.BillingInvoice), Value: codeLink(b.Invoice, b.InvoicePath)},
		{Label: ds.M(i18n.ICBillingEntry), Value: codeLink(b.Entry, b.EntryPath)},
		{Label: ds.M(i18n.InvoiceGross), Value: ds.Amount{Value: b.Gross.Amount, Currency: b.Gross.Currency, Large: true}},
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ICBillingTitle), Href: ICBillingsPath}, {Label: ds.Raw(b.Number)}},
			Title: ds.M(i18n.ICBillingDocTitle), Code: b.Number, Status: ds.Tag{Label: ds.M(i18n.ICBillingPosted), Tone: ds.Success},
			Facts: ds.Facts{Items: facts}},
		Lines: icBillingLines(b),
	}
	if b.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: b.Audit, Icon: "history"}
	}
	return p
}

// icBillingLines are the items with the billing's totals.
func icBillingLines(b ICBillingPage) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.ICBillingOrderItem, i18n.LineDescription, i18n.LineQuantity, i18n.SalesOrderItemPrice, i18n.LineAmount,
			i18n.InvoiceTax, i18n.BillingAccount, i18n.LineTaxCode}, i18n.LineQuantity, i18n.SalesOrderItemPrice, i18n.LineAmount, i18n.InvoiceTax),
	}
	for _, it := range b.Items {
		price := templ.Component(money(it.Price))
		if it.PriceUnit > 1 {
			price = ds.Group(money(it.Price), ds.Value(" "), ds.M(i18n.SalesOrderItemPer, it.PriceUnit, it.Unit))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), number(it.OrderItem), ds.Data(it.Description), ds.Money(it.Quantity, it.Unit),
			price, money(it.Net), money(it.Tax), ds.Data(it.Account), billingTax(it.TaxCode, it.Jurisdiction)}})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.SalesOrderNet), Value: money(b.Net)}, {Label: ds.M(i18n.InvoiceTax), Value: money(b.Tax)},
		{Label: ds.M(i18n.InvoiceGross), Value: money(b.Gross), Grand: true}}}
}
