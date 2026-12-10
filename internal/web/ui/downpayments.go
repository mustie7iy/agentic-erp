package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// DownPaymentsVerb is the route, under a posted invoice's path, of the
// screen that clears the supplier's down payments against it (T73e4,
// ADR-0037, SAP F-54).
const DownPaymentsVerb = "down-payments"

// FieldDownPayment is a down payment chosen (its fiscal year, journal
// entry and line, DownPaymentValue); FieldPage the page of them the form
// lists, so a refused form lists them again.
const (
	FieldDownPayment = "down_payment"
	FieldPage        = "page"
)

// DownPaymentChoice is one of the supplier's open down payments: its
// value in the form ("" when it is not offered, Why saying why), its
// request's number, its payment entry's number, posting date and
// reference, what was paid and the input tax it includes (the request's,
// the amounts the clearing weighs against the invoice's gross amount;
// nil without a request), and whether the person chose it.
type DownPaymentChoice struct {
	Value     string
	Request   string
	Entry     string
	Reference string
	Posting   time.Time
	Amount    *Money
	Tax       *Money
	Why       i18n.Key
	Chosen    bool
}

// DownPaymentsPage is the clearing of the supplier's down payments
// against a posted invoice: the invoice's supplier and gross amount, a
// page of the supplier's open down payments to choose from (the next
// page's path), the posting date of the transfer, and the form's ETag and
// idempotency key; the API's refusal to list them or to clear them.
type DownPaymentsPage struct {
	Back, Number string
	Supplier     Supplier
	Gross        Money
	Closed       bool // not a posted invoice: nothing is cleared against it
	Action       string
	CSRF         string
	ETag         string
	Key          string
	Page         string
	Date         string
	DateError    i18n.Key
	ChooseError  i18n.Key
	Items        []DownPaymentChoice
	ItemsRefusal *Refusal
	More         string
	Refusal      *Refusal
}

// downPaymentID is a down payment's box's id, by its place in the page.
func downPaymentID(i int) string { return "down-payment-" + strconv.Itoa(i+1) }

// Offered reports whether any down payment of the page may be chosen.
func (v DownPaymentsPage) Offered() bool {
	for _, c := range v.Items {
		if c.Value != "" {
			return true
		}
	}
	return false
}

// downPaymentsError is the id of what is wrong with the choice, which
// every box is described by.
const downPaymentsError = "down-payments-error"

// DownPayments is the clearing of the supplier's down payments against a
// posted invoice (T73e4, ADR-0037): the person chooses them from the
// supplier's open down payments and the transfer's posting date. While
// one may be chosen it is the form template (ADR-0085); otherwise the
// document template says why nothing is to choose.
func DownPayments(s Shell, v DownPaymentsPage) templ.Component {
	return Screen(s, downPaymentsPage(v))
}

// downPaymentsPage fills the page for the state the clearing is in.
func downPaymentsPage(v DownPaymentsPage) templ.Component {
	header, notice := downPaymentsHeader(v), templ.Component(nil)
	if v.Refusal != nil {
		notice = RefusalMessage(*v.Refusal)
	}
	list := ds.Card{Title: ds.M(i18n.DownPaymentsListTitle)}
	switch {
	case v.Closed:
		list.Body = ds.Note{Body: ds.M(i18n.DownPaymentsClosed)}
	case v.ItemsRefusal != nil:
		list.Body = RefusalMessage(*v.ItemsRefusal)
	case len(v.Items) == 0:
		list.Body = ds.Note{Body: ds.M(i18n.DownPaymentsNone)}
	case !v.Offered():
		list.Body = ds.Group(ds.Note{Body: ds.M(i18n.DownPaymentsLead)}, downPaymentsTable(v))
	default:
		return ds.FormPage{Header: header, Notice: notice, Form: downPaymentsForm(v)}
	}
	return ds.DocumentPage{Header: header, Notice: notice, Body: list}
}

// downPaymentsHeader is where the page is (the invoices, the invoice by
// its number, the clearing) and the invoice's facts the clearing is
// weighed against.
func downPaymentsHeader(v DownPaymentsPage) ds.PageHeader {
	invoice := ds.Raw(v.Number)
	if v.Number == "" {
		invoice = ds.M(i18n.OrderBack)
	}
	return ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NavInvoices), Href: InvoicesPath}, {Label: invoice, Href: v.Back}, {Label: ds.M(i18n.DownPaymentsTitle)}},
		Title:      ds.M(i18n.DownPaymentsTitle),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceSupplier), Value: payData(supplierText(v.Supplier))},
			{Label: ds.M(i18n.InvoiceGross), Value: payMoney(v.Gross)}}},
	}
}

// downPaymentsForm is the choice: a real form posting the CSRF token, the
// invoice's ETag as If-Match and the form's own idempotency key, the page
// of down payments it lists, each a box, and the transfer's posting date.
func downPaymentsForm(v DownPaymentsPage) ds.Form {
	f := ds.Form{Action: v.Action, CSRF: v.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIfMatch, Value: v.ETag}, {Name: FieldIdempotency, Value: v.Key}, {Name: FieldPage, Value: v.Page}},
		Sections: []ds.Section{{Title: ds.M(i18n.DownPaymentsChoose), Help: ds.M(i18n.DownPaymentsLead), Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "down-payments-date", Name: FieldDate, Label: ds.M(i18n.DownPaymentsDate),
				Help: ds.M(i18n.DownPaymentsDateHint), Value: v.Date, Required: true}, v.DateError)}}},
		Body:    ds.Card{Title: ds.M(i18n.DownPaymentsListTitle), Body: downPaymentsTable(v)},
		Actions: ds.Button{Label: ds.M(i18n.DownPaymentsClear), Kind: ds.Primary, Submit: true}}
	if v.ChooseError != "" {
		f.Errors = &ds.Message{ID: downPaymentsError, Title: ds.M(v.ChooseError)}
	}
	return f
}

// downPaymentsTable is the page of the supplier's open down payments,
// each with its box or why it is not offered. The references are the
// supplier's or the source system's: data.
func downPaymentsTable(v DownPaymentsPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DownPaymentsListTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.DownPaymentsRequest)}, {Label: ds.M(i18n.DownPaymentsEntry)}, {Label: ds.M(i18n.EntryReference)},
			{Label: ds.M(i18n.EntryPostingDate)}, {Label: ds.M(i18n.DownPaymentsAmount), Numeric: true}, {Label: ds.M(i18n.DownPaymentsTax), Numeric: true}},
		Pagination: ds.Pagination{Next: v.More},
	}
	for i, c := range v.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{downPaymentChoice(i, c, v.ChooseError), ds.Code(c.Entry), payData(c.Reference),
			ds.Date(c.Posting), payOptional(c.Amount), payOptional(c.Tax)}})
	}
	return t
}

// downPaymentChoice is a down payment's first cell: its box labelled by
// its request's number, checked when it was chosen and described by the
// choice's error when there is one; or the number and why it is not
// offered.
func downPaymentChoice(i int, c DownPaymentChoice, err i18n.Key) templ.Component {
	if c.Value == "" {
		return ds.Group(payCode(c.Request), ds.Note{Body: ds.M(c.Why), Muted: true})
	}
	box := ds.Check{ID: downPaymentID(i), Name: FieldDownPayment, Value: c.Value, Label: ds.Code(c.Request), Checked: c.Chosen}
	if err != "" {
		box.DescribedBy = downPaymentsError
	}
	return box
}
