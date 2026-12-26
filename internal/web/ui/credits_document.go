package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MemoRequestsPage is a credit memo request's page: what the API says of it,
// the pages it leads to (each "" where the person may not open it), the
// person's actions on it, and what was just done or refused.
type MemoRequestsPage struct {
	ID, Number, Company, Customer, BillingDoc, Order, Returns string
	BillTo, Payer                                             string // the billing document's bill-to party and payer (V251); "" where the API names none
	Date                                                      time.Time
	Posting                                                   *time.Time
	Reason, Rejection                                         string
	Amount                                                    Money
	Status                                                    Label
	Debit                                                     bool // a debit memo request (V302)
	Memo, EntryNumber                                         string
	Items                                                     []MemoRequestsItem
	Links                                                     MemoRequestsLinks
	Release, Decline, Post                                    *MemoRequestsAction
	Why                                                       i18n.Key
	Done                                                      i18n.Key
	Refusal                                                   *Refusal
}

// MemoRequestsLinks are the pages a request leads to; Refund is lane
// scrcoll's form that pays a posted request's credit out, with the
// request named.
type MemoRequestsLinks struct {
	BillingDoc, Order, Returns, Customer, Memo, Entry, Audit, Refund string
}

// MemoRequestRefundFor is the refund form of a posted request: its
// company and its number filled in.
func MemoRequestRefundFor(company, number string) string {
	return MemoRequestRefundsPath + "/new?" + url.Values{FieldCompany: {company}, FieldCollRequest: {number}}.Encode()
}

// MemoRequestsItem is an item of a request: the billed item it credits, the
// quantity credited (by returns order), what was billed and what is
// credited, its account and tax code.
type MemoRequestsItem struct {
	No, BillingItem, OrderItem     int32
	Key, Description               string
	Quantity, Unit                 string
	Billed, Amount                 Money
	Account, TaxCode, Jurisdiction string
}

// MemoRequestsAction is one action's form on a request: where it posts, the
// CSRF token, the request's ETag as If-Match and the form's own
// idempotency key, and what was typed in it and what is wrong.
type MemoRequestsAction struct {
	Action, CSRF, ETag, Key string
	Text, Date              string
	TextError, DateError    i18n.Key
}

// CreditRequest is a request on the document template (ADR-0085).
func CreditRequest(s Shell, cp MemoRequestsPage) templ.Component {
	return Screen(s, memoRequestsDocument(cp))
}

// memoRequestsDocument fills the document.
func memoRequestsDocument(cp MemoRequestsPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(cp.Customer)},
		{Label: ds.M(i18n.SalesOrderBillTo), Value: party(cp.BillTo)},
		{Label: ds.M(i18n.SalesOrderPayer), Value: party(cp.Payer)},
		{Label: ds.M(i18n.ReturnsBillingDoc), Value: codeLink(cp.BillingDoc, cp.Links.BillingDoc)},
		{Label: ds.M(i18n.BillingOrder), Value: codeLink(cp.Order, cp.Links.Order)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(cp.Company)},
		{Label: ds.M(i18n.MemoRequestsDate), Value: ds.Date(cp.Date)},
		{Label: ds.M(i18n.BillingAmount), Value: ds.Amount{Value: cp.Amount.Amount, Currency: cp.Amount.Currency, Large: true}},
	}
	if cp.Returns != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MemoRequestsReturnsOrder), Value: codeLink(cp.Returns, cp.Links.Returns)})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MemoRequestsNav), Href: MemoRequestsPath}, {Label: ds.Raw(cp.Number)}},
			Title: ds.M(memoRequestsTitle(cp.Debit)), Code: cp.Number, Status: memoRequestsStatus(cp.Status), Facts: ds.Facts{Items: facts}},
		Notice: doneOrRefused("credits-done", cp.Done, cp.Refusal),
		Body:   ds.Group(memoRequestsCards(cp)...),
		Lines:  memoRequestsLines(cp),
	}
	if cp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Links.Audit, Icon: "history"}
	}
	return p
}

// memoRequestsTitle is the page's title by the request's kind (V302).
func memoRequestsTitle(debit bool) i18n.Key {
	if debit {
		return i18n.MemoRequestsDebitDocTitle
	}
	return i18n.MemoRequestsDocTitle
}

// memoRequestsWords are the texts that name what a request posts and how
// its tax is reckoned.
type memoRequestsWords struct{ postHint, postButton, memo i18n.Key }

// memoRequestsWordsOf are a request's words: a debit memo request posts a
// debit memo (V302), and a request without a billing document takes its
// tax from its items' own codes (V303), not the billing document's.
func memoRequestsWordsOf(cp MemoRequestsPage) memoRequestsWords {
	switch {
	case cp.Debit:
		return memoRequestsWords{i18n.MemoRequestsPostHintDebit, i18n.MemoRequestsPostButtonDebit, i18n.MemoRequestsMemoDebit}
	case cp.BillingDoc == "":
		return memoRequestsWords{i18n.MemoRequestsPostHintOwn, i18n.MemoRequestsPostButton, i18n.MemoRequestsMemo}
	}
	return memoRequestsWords{i18n.MemoRequestsPostHint, i18n.MemoRequestsPostButton, i18n.MemoRequestsMemo}
}

// memoRequestsCards are the request's decisions or why there are none, where
// it stands, and its links.
func memoRequestsCards(cp MemoRequestsPage) []templ.Component {
	d, words := ds.Decisions{Label: ds.M(i18n.BillingActionsTitle)}, memoRequestsWordsOf(cp)
	if cp.Why != "" {
		d.Note = ds.Note{Body: ds.M(cp.Why)}
	}
	if a := cp.Release; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "credits-release", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.MemoRequestsReleaseHint), Submit: ds.Button{Label: ds.M(i18n.MemoRequestsReleaseButton), Kind: ds.Primary,
				Attrs: templ.Attributes{"id": "credits-release-button"}}})
	}
	if a := cp.Decline; a != nil {
		d.Forms = append(d.Forms, dangerFieldForm("credits-decline", a.Action, a.CSRF, sentHidden(a.ETag, a.Key), i18n.MemoRequestsDeclineHint,
			i18n.MemoRequestsDeclineButton, msgError(ds.Field{Kind: ds.TextAreaField, ID: "credits-decline-text", Name: FieldComment,
				Label: ds.M(i18n.MemoRequestsDeclineReason), Value: a.Text, Required: true}, a.TextError)))
	}
	if a := cp.Post; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "credits-post", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(words.postHint), Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "credits-post-date", Name: FieldDate,
				Label: ds.M(i18n.BillingPostingDate), Help: ds.M(i18n.BillingPostDateHint), Value: a.Date, Optional: true}, a.DateError)},
			Submit: ds.Button{Label: ds.M(words.postButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "credits-post-button"}}})
	}
	cards := []templ.Component{d, ds.Card{Title: ds.M(i18n.BillingNextTitle), Body: memoRequestsStanding(cp)}}
	l := cp.Links
	return append(cards, journalLinks(journalLink{l.BillingDoc, i18n.ReturnsLinkBilling}, journalLink{l.Returns, i18n.MemoRequestsLinkReturns},
		journalLink{l.Order, i18n.BillingOrderLink}, journalLink{l.Customer, i18n.BillingCustomerLink}, journalLink{l.Memo, i18n.BillingMemoLink},
		journalLink{l.Entry, i18n.BillingMemoEntryLink}, journalLink{l.Refund, i18n.RefundOfferButton})...)
}

// memoRequestsStanding is where the request stands: its reason, why it was
// rejected, and what its posting entered.
func memoRequestsStanding(cp MemoRequestsPage) templ.Component {
	var facts []ds.Fact
	if cp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MemoRequestsReason), Value: ds.Data(cp.Reason)})
	}
	if cp.Rejection != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MemoRequestsDeclineReason), Value: ds.Data(cp.Rejection)})
	}
	if cp.Posting != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingPostingDate), Value: ds.Date(*cp.Posting)})
	}
	if cp.Memo != "" {
		facts = append(facts, ds.Fact{Label: ds.M(memoRequestsWordsOf(cp).memo), Value: codeLink(cp.Memo, cp.Links.Memo)})
	}
	if cp.EntryNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingEntry), Value: codeLink(cp.EntryNumber, cp.Links.Entry)})
	}
	next := memoRequestsNext[cp.Status.Key]
	if debit, ok := memoRequestsNextDebit[next]; ok && cp.Debit {
		next = debit
	}
	return ds.Group(ds.Note{Body: ds.M(next)}, ds.Facts{Rows: true, Items: facts})
}

// memoRequestsNext says where a request in each status stands.
var memoRequestsNext = map[i18n.Key]i18n.Key{"": i18n.MemoRequestsNextOther, i18n.MemoRequestsStatusOpen: i18n.MemoRequestsNextOpen,
	i18n.MemoRequestsStatusApproved: i18n.MemoRequestsNextApproved, i18n.MemoRequestsStatusRejected: i18n.MemoRequestsNextRejected,
	i18n.MemoRequestsStatusPosted: i18n.MemoRequestsNextPosted, i18n.MemoRequestsStatusCancelled: i18n.MemoRequestsNextCancelled}

// memoRequestsNextDebit are the steps a debit memo request words its own
// way (V302): it posts a debit memo.
var memoRequestsNextDebit = map[i18n.Key]i18n.Key{i18n.MemoRequestsNextApproved: i18n.MemoRequestsNextApprovedDebit,
	i18n.MemoRequestsNextPosted: i18n.MemoRequestsNextPostedDebit}

// memoRequestsLines are the request's items with the API's net amount under
// them.
func memoRequestsLines(cp MemoRequestsPage) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.ReturnsBillingItem, i18n.LineDescription, i18n.LineQuantity, i18n.MemoRequestsBilled, i18n.LineAmount,
			i18n.BillingAccount, i18n.LineTaxCode}, i18n.LineQuantity, i18n.MemoRequestsBilled, i18n.LineAmount),
	}
	for _, it := range cp.Items {
		qty := templ.Component(none)
		if it.Quantity != "" {
			qty = ds.Money(it.Quantity, it.Unit)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), itemNoOrNone(it.BillingItem), billingItemText(it.Key, it.Description), qty,
			moneyOrNone(it.Billed), money(it.Amount), ds.Data(it.Account), billingTax(it.TaxCode, it.Jurisdiction)}})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.BillingAmount), Value: money(cp.Amount), Grand: true}}}
}

// itemNoOrNone is an item number, or nothing for 0: an item of a credit
// memo request without a billing document names no billing item (V303).
func itemNoOrNone(n int32) templ.Component {
	if n == 0 {
		return none
	}
	return number(n)
}

// moneyOrNone is an amount, or nothing where there is none (an item's
// billed amount on a request without a billing document, V303).
func moneyOrNone(m Money) templ.Component {
	if m.Amount == "" {
		return none
	}
	return money(m)
}
