package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Customer refunds (V011, V015; ADR-0063 As built V011, ADR-0085): the
// refunds of customers' credit balances, a refund's page with its
// cancellation, and the two places a credit controller asks for one: a
// posted credit memo's page and an incoming payment's page whose credit
// on account is still open. The pages are reached from the incoming
// payments' list, not from a side bar line of their own.

// The refunds' addresses and their actions' last segments.
const (
	CustomerRefundsPath = "/customer-refunds"
	RefundCancel        = "cancel"
	// ArInvoiceRefund pays a posted credit memo's open credit out.
	ArInvoiceRefund = "refund"
	// ArReceiptRefund pays what an incoming payment left on account out.
	ArReceiptRefund = "refund"
)

// CustomerRefundPath is a refund's page.
func CustomerRefundPath(id string) string { return CustomerRefundsPath + "/" + id }

// CustomerRefundsFor is the refunds' list with the filters q names.
func CustomerRefundsFor(q url.Values) string { return listPath(CustomerRefundsPath, q) }

// refundTones are the tones of a refund's statuses the catalog names.
var refundTones = map[string]string{"requested": ds.Info, "paid": ds.Success, "cancelled": ds.Neutral}

// CustomerRefundList is the refunds' list: its status tabs, the company
// filter, a page of refunds and the next page's path, and for a person who
// may ask for refunds the forms that request one of a customer's credit
// items and of a credit memo request (lane scrcoll's, collforms.go).
type CustomerRefundList struct {
	New           string
	RequestRefund string
	Tabs          []StatusTab
	Status        string
	Companies     []Option
	Rows          []CustomerRefundRow
	More          string
	Invalid       bool
	Refusal       *Refusal
}

// CustomerRefundRow is a refund on the list: its number and page, the day
// it was requested, its company and customer, the credit memo it pays
// out, its amount and status.
type CustomerRefundRow struct {
	Path      string
	Number    string
	Requested time.Time
	Company   string
	Customer  PartyName
	Memo      string
	Amount    Money
	Status    Label
}

// CustomerRefundItem is a credit item a refund pays out: its entry,
// linked for a person who may read entries, its line, posting date and
// amount.
type CustomerRefundItem struct {
	Entry  string
	Number string
	Line   int32
	Posted time.Time
	Amount Money
}

// CustomerRefundPage is a refund's page: what the API says of it, the
// documents it names linked where the person may open them, its items,
// the cancellation the person may make while it waits, what was just
// done and the API's refusal.
type CustomerRefundPage struct {
	Number       string
	Status       Label
	Company      string
	Customer     PartyName
	CustomerPath string
	Amount       Money
	Method       string
	Reference    string
	Requested    time.Time
	Memo         string
	MemoPath     string
	Run          string
	RunPath      string
	Entry        string
	EntryPath    string
	Paid         *time.Time
	CancelReason string
	Items        []CustomerRefundItem
	Cancel       *RefundCancelForm
	Done         i18n.Key
	Refusal      *Refusal
}

// RefundCancelForm cancels a requested refund with its reason, at the
// refund's version, and what was typed and is wrong with it.
type RefundCancelForm struct {
	Action      string
	CSRF        string
	ETag        string
	Key         string
	Reason      string
	ReasonError i18n.Key
}

// RefundOffer is the button that asks for a refund of a document's open
// credit: sent at the document's version with its own key. Nothing is
// typed: the payment run chooses the method, and the reference is the
// API's own.
type RefundOffer struct {
	Action string
	CSRF   string
	ETag   string
	Key    string
}

// CustomerRefunds is the refunds' list on the list template: a company's
// or every one, by status, each linked to its page. A refund is asked for
// on the credit's own document, or from the list's forms of a customer's
// credit items and of a credit memo request.
func CustomerRefunds(s Shell, l CustomerRefundList) templ.Component {
	p := statusList{Title: i18n.RefundTitle, Lead: i18n.RefundLead, TabsLabel: i18n.RefundTabs, NewLabel: i18n.ArDocRefundsNew,
		RefusedTitle: i18n.RefundListRefused, Path: CustomerRefundsPath, FilterID: "refunds-company", New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return refundsTable(l) })
	if l.RequestRefund != "" {
		p.Toolbar = ds.Toolbar{Start: ds.Link{Label: ds.M(i18n.ArDocRequestRefundLink), Href: l.RequestRefund, Standalone: true}}
	}
	return Screen(s, p)
}

// refundsTable is a page of refunds, amounts as the API wrote them.
func refundsTable(l CustomerRefundList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RefundTitle),
		Columns: columns([]i18n.Key{i18n.RefundNumber, i18n.RefundRequested, i18n.RefundCompany, i18n.RefundCustomer, i18n.RefundMemo,
			i18n.RefundAmount, i18n.RefundStatus}, i18n.RefundAmount),
		Empty:      ds.Empty{Icon: "money-hand", Title: ds.M(i18n.RefundEmpty), Body: ds.M(i18n.RefundEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Requested), party(r.Company),
			partyCell(r.Customer), codeOrNone(r.Memo), money(r.Amount), labelTag(r.Status, refundTones[r.Status.Raw])}})
	}
	return t
}

// CustomerRefund is a refund on the document template: its facts, the
// documents it names, its items and, while it waits for its payment run,
// its cancellation.
func CustomerRefund(s Shell, rp CustomerRefundPage) templ.Component {
	return Screen(s, refundDocument(rp))
}

// refundDocument fills the document. Cancelling is the one decision: a
// danger, since the credit stays on the customer's account.
func refundDocument(rp CustomerRefundPage) ds.DocumentPage {
	var body []templ.Component
	if rp.Cancel != nil {
		c := rp.Cancel
		field := commentField("refund-cancel-text", i18n.RefundCancelReason, i18n.RefundCancelReasonHint, c.Reason, c.ReasonError)
		field.Required = true
		body = append(body, ds.Decisions{Label: ds.M(i18n.RefundCancelTitle), Forms: []ds.ActionForm{dangerFieldForm("refund-cancel", c.Action, c.CSRF,
			sentHidden(c.ETag, c.Key), i18n.RefundCancelHelp, i18n.RefundCancelButton, field)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.RefundFactsTitle), Body: ds.Facts{Rows: true, Items: refundFacts(rp)}},
		ds.Card{Title: ds.M(i18n.RefundItemsTitle), Body: refundItems(rp.Items)})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RefundTitle), Href: CustomerRefundsPath}, {Label: ds.Raw(rp.Number)}},
			Title:      ds.M(i18n.RefundDocTitle), Code: rp.Number, Status: labelTag(rp.Status, refundTones[rp.Status.Raw]), Sub: ds.Raw(rp.Customer.Name),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RefundRequested), Value: ds.Date(rp.Requested)},
				{Label: ds.M(i18n.RefundAmount), Value: money(rp.Amount)}}},
		},
		Notice: journalNotice("refund-done", rp.Done, rp.Refusal),
		Body:   ds.Group(body...),
	}
}

// refundFacts are the refund's company and customer, how and with what
// reference it is paid, the documents it names and, once paid or
// cancelled, when and why.
func refundFacts(rp CustomerRefundPage) []ds.Fact {
	facts := []ds.Fact{
		{Label: ds.M(i18n.RefundCompany), Value: party(rp.Company)},
		{Label: ds.M(i18n.RefundCustomer), Value: ds.Party{Name: rp.Customer.Name, Number: rp.Customer.Number, Href: rp.CustomerPath}},
		{Label: ds.M(i18n.RefundMethod), Value: refundMethod(rp.Method)},
		{Label: ds.M(i18n.RefundReference), Value: refundData(rp.Reference)},
		{Label: ds.M(i18n.RefundMemo), Value: optionalCodeLink(rp.Memo, rp.MemoPath)},
		{Label: ds.M(i18n.RefundRun), Value: optionalCodeLink(rp.Run, rp.RunPath)},
		{Label: ds.M(i18n.RefundEntry), Value: optionalCodeLink(rp.Entry, rp.EntryPath)},
		{Label: ds.M(i18n.RefundPaidOn), Value: optionalDate(rp.Paid)},
	}
	if rp.CancelReason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RefundCancelReasonFact), Value: ds.Data(rp.CancelReason)})
	}
	return facts
}

// refundMethod is the payment method a refund names, or that the run
// chooses it.
func refundMethod(method string) templ.Component {
	if method == "" {
		return ds.M(i18n.RefundMethodByRun)
	}
	return ds.Code(method)
}

// refundData is another party's text, or the dash for none.
func refundData(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}

// optionalCodeLink is a document's number linked to its page where the
// person may open it, or the dash when the API names none.
func optionalCodeLink(number, path string) templ.Component {
	if number == "" {
		return none
	}
	return codeLink(number, path)
}

// refundItems are the credit items the refund pays out.
func refundItems(items []CustomerRefundItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RefundItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RefundItemEntry, i18n.RefundItemLine, i18n.RefundItemPosted, i18n.RefundAmount}, i18n.RefundItemLine,
			i18n.RefundAmount),
		Empty: ds.Empty{Icon: "document", Title: ds.M(i18n.RefundItemsEmpty)}}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(it.Number, it.Entry), number(it.Line), ds.Date(it.Posted), money(it.Amount)}})
	}
	return t
}

// refundOfferForm is the action asking for a refund of a document's open
// credit (a credit memo's, or a payment's credit on account): a button
// that says what follows. id names the form for a test or a link.
func refundOfferForm(id string, o RefundOffer, help i18n.Key) ds.ActionForm {
	return ds.ActionForm{ID: id, Action: o.Action, CSRF: o.CSRF, Hidden: sentHidden(o.ETag, o.Key), Help: ds.M(help),
		Submit: ds.Button{Label: ds.M(i18n.RefundOfferButton), Icon: "money-hand", Attrs: templ.Attributes{"id": id + "-button"}}}
}
