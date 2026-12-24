package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The intercompany billings a company receives, to enter as its supplier
// invoices (enterIntercompanySupplierInvoice; lane scrpay): the billings
// to the companies the person chooses, each with the button that enters
// it. A billing already entered is refused by the API, which names the
// invoice: the list cannot tell, as a billing does not say.

// The list's address and the verb of an entry.
const (
	ICBillingsPath = "/intercompany-billings"
	ICBillingEnter = "enter"
	icBillingsID   = "icbillings"
)

// ICBillingsFor is the list's address with its query.
func ICBillingsFor(q url.Values) string { return listPath(ICBillingsPath, q) }

// ICBillingList is the list: the receiving companies to choose from, a
// page of billings, the API's refusal to list or to enter one, and a
// filter that is not valid.
type ICBillingList struct {
	Companies []Option
	Rows      []ICBillingRow
	More      string
	Invalid   bool
	Refusal   *Refusal
	Shown     bool // the refusal is an entry's: the list is still shown
	// FromInvoices: the person may read the supplier invoices, whose
	// queue the list is reached from; anyone else reaches it from the
	// billing documents, and its breadcrumb leads there.
	FromInvoices bool
}

// ICBillingRow is one billing: its page, who billed whom, for which
// order, when and how much, and its entry for a person who may enter
// invoices.
type ICBillingRow struct {
	Path, Number, Supplying, Receiving, Order string
	Date                                      time.Time
	Net, Tax, Gross                           Money
	Enter                                     *ICBillingEnterForm
}

// ICBillingEnterForm is a billing's entry: a button posting the CSRF
// token and its own key.
type ICBillingEnterForm struct {
	ID, Action, CSRF, Key string
}

// ICBillings is the list on the list template.
func ICBillings(s Shell, l ICBillingList) templ.Component {
	back := ds.Crumb{Label: ds.M(i18n.BillingNav), Href: BillingPath}
	if l.FromInvoices {
		back = ds.Crumb{Label: ds.M(i18n.InvoicesTitle), Href: InvoicesPath}
	}
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{back, {Label: ds.M(i18n.ICBillTitle)}},
		Title: ds.M(i18n.ICBillTitle), Sub: ds.M(i18n.ICBillLead)}
	t := ds.Table{Caption: ds.M(i18n.ICBillTitle),
		Columns: append(columns([]i18n.Key{i18n.ICBillNumber, i18n.ICBillDate, i18n.ICBillSupplying, i18n.ICBillReceiving, i18n.DPReqOrder, i18n.ExpNet,
			i18n.ExpTax, i18n.ExpGross}, i18n.ExpNet, i18n.ExpTax, i18n.ExpGross), ds.Column{Label: ds.M(i18n.ICBillEnterColumn), Hidden: true}),
		Empty: ds.Empty{Icon: "building-multiple", Title: ds.M(i18n.ICBillEmpty), Body: ds.M(i18n.ICBillEmptyHint)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		var enter templ.Component = ds.Raw("")
		if f := r.Enter; f != nil {
			enter = ds.ActionForm{ID: f.ID, Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
				Submit: ds.Button{Label: ds.M(i18n.ICBillEnter), Size: "xs", Attrs: templ.Attributes{"id": f.ID + "-button"}}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Number, r.Path), ds.Date(r.Date), code(r.Supplying), code(r.Receiving), code(r.Order),
			money(r.Net), money(r.Tax), money(r.Gross), enter}})
	}
	p := ds.ListPage{Header: header, Filters: companyFilter(ICBillingsPath, icBillingsID+"-company", l.Companies, nil)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ICBillRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	}
	if !l.Invalid && (l.Refusal == nil || l.Shown) {
		p.Table = t
	}
	return Screen(s, p)
}
