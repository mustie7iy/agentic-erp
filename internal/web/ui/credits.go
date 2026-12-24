package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Credit memo requests (ADR-0067, As built T85c, T85d, V306; lane
// scrsales): the list, the form that asks to credit a posted billing
// document's items by amount or what a returns order received, and a
// request's page, where it is approved or rejected, posted as a customer
// credit memo and its credit paid out to the customer. The texts are the
// i18n keys that begin with Credits.

// MemoRequestsPath is the requests' list, NewMemoRequestsPath the form, which takes
// the billing document in MemoRequestsBilling and a returns order in
// MemoRequestsReturns.
const (
	MemoRequestsPath    = "/credit-memo-requests"
	NewMemoRequestsPath = MemoRequestsPath + "/new"
	MemoRequestsBilling = "billing"
	MemoRequestsReturns = "returns"
)

// The verbs of a request's actions, each the last segment of the path its
// form posts to, and the reason's field.
const (
	MemoRequestsRelease     = "release"
	MemoRequestsDecline     = "decline"
	MemoRequestsPost        = "post"
	FieldMemoRequestsReason = "reason"
)

// CreditRequestPath is a request's page.
func CreditRequestPath(id string) string { return MemoRequestsPath + "/" + id }

// MemoRequestsFor is the requests' list with the query, "" values left out.
func MemoRequestsFor(q url.Values) string { return listPath(MemoRequestsPath, q) }

// NewMemoRequestsFor is the form for the billing document, crediting what the
// returns order received where one is named ("" for a request by
// amount).
func NewMemoRequestsFor(billing, returns string) string {
	q := url.Values{MemoRequestsBilling: {billing}}
	if returns != "" {
		q.Set(MemoRequestsReturns, returns)
	}
	return NewMemoRequestsPath + "?" + q.Encode()
}

// MemoRequestsList is a page of credit memo requests.
type MemoRequestsList struct {
	Status    string
	Tabs      []StatusTab
	Companies []Option
	Rows      []MemoRequestsRow
	More      string
	Billing   string
	New       string // the new form, for a person who may create one
	Invalid   bool
	Refusal   *Refusal
}

// MemoRequestsRow is a request in the list.
type MemoRequestsRow struct {
	Path, Number, Company, BillingDoc, Returns, Memo string
	Customer                                         PartyName
	Date                                             time.Time
	Amount                                           Money
	Status                                           Label
	Debit                                            bool // a debit memo request (V302)
}

// Credits is the requests' list (ADR-0085), the latest first.
func Credits(s Shell, l MemoRequestsList) templ.Component {
	return Screen(s, memoRequestsListPage(l))
}

// memoRequestsListPage fills the list; a request starts from a posted billing
// document or a returns order, which the header leads to.
func memoRequestsListPage(l MemoRequestsList) ds.ListPage {
	p := statusList{Title: i18n.MemoRequestsTitle, Lead: i18n.MemoRequestsLead, TabsLabel: i18n.MemoRequestsStatusNav, RefusedTitle: i18n.MemoRequestsRefused,
		Path: MemoRequestsPath, FilterID: "credits-company", Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return memoRequestsTable(l) })
	p.Header.Actions = listActions(l.Billing, l.New, i18n.MemoRequestsNewTitle)
	return p
}

// memoRequestsTable is a page of requests.
func memoRequestsTable(l MemoRequestsList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MemoRequestsTitle),
		Columns: columns([]i18n.Key{i18n.MemoRequestsNumber, i18n.MemoRequestsDate, i18n.BillingCustomer, i18n.ReturnsBillingDoc, i18n.MemoRequestsReturnsOrder,
			i18n.InvoiceCompany, i18n.BillingAmount, i18n.PeriodStatus, i18n.MemoRequestsKind, i18n.MemoRequestsMemo}, i18n.BillingAmount),
		Empty:      ds.Empty{Icon: "receipt-money", Title: ds.M(i18n.MemoRequestsEmpty), Body: ds.M(i18n.MemoRequestsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer),
			code(r.BillingDoc), code(r.Returns), ds.Data(r.Company), money(r.Amount), memoRequestsStatus(r.Status), ds.M(memoRequestsKind(r.Debit)), code(r.Memo)}})
	}
	return t
}

// memoRequestsKind names a request's kind: a credit or a debit memo (V302).
func memoRequestsKind(debit bool) i18n.Key {
	if debit {
		return i18n.MemoRequestsKindDebit
	}
	return i18n.MemoRequestsKindCredit
}

// memoRequestsStatus is a request's status in words.
func memoRequestsStatus(l Label) ds.Tag {
	return labelTag(l, memoRequestsTones[l.Key])
}

// memoRequestsTones are the tones of the statuses that are not neutral.
var memoRequestsTones = map[i18n.Key]string{i18n.MemoRequestsStatusOpen: ds.Warning, i18n.MemoRequestsStatusApproved: ds.Info,
	i18n.MemoRequestsStatusPosted: ds.Success, i18n.MemoRequestsStatusRejected: ds.Danger}

// MemoRequestsForm is the form that creates a request: the billing document
// and, crediting what it received, the returns order; by amount, a line
// for each billed item; the reason; and what is wrong.
type MemoRequestsForm struct {
	Barred, NoBilling, Invalid bool
	BillingID, ReturnsID       string
	ReturnsNumber, ReturnsPath string
	CSRF, Key                  string
	Billing                    *ReturnsBillingView
	BillingRefusal             *Refusal
	Reason                     string
	ReasonError                i18n.Key
	Lines                      []ReturnsFormLine
	LinesError                 i18n.Key
	Refusal                    *Refusal
}

// NewMemoRequests is the form (ADR-0085).
func NewMemoRequests(s Shell, f MemoRequestsForm) templ.Component {
	return Screen(s, memoRequestsFormPage(f))
}

// memoRequestsFormPage fills the page: by returns order, the order and an
// optional reason; by amount, the reason and the amount of each item.
func memoRequestsFormPage(f MemoRequestsForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MemoRequestsNav), Href: MemoRequestsPath}, {Label: ds.M(i18n.MemoRequestsNewTitle)}},
		Title:      ds.M(i18n.MemoRequestsNewTitle), Sub: ds.M(i18n.MemoRequestsNewLead),
	}
	if page, ok := noDocumentPage(header, f.Barred, f.NoBilling, f.Invalid, i18n.MemoRequestsBarredTitle, i18n.MemoRequestsBarred, i18n.MemoRequestsNoBilling); ok {
		return page
	}
	reason := ds.Field{Kind: ds.TextAreaField, ID: "credits-reason", Name: FieldMemoRequestsReason, Label: ds.M(i18n.MemoRequestsReason), Value: f.Reason,
		Wide: true, Required: true, Help: ds.M(i18n.MemoRequestsReasonHint)}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: MemoRequestsBilling, Value: f.BillingID}}
	var body templ.Component
	if f.ReturnsID != "" {
		reason.Required, reason.Optional, reason.Help = false, true, ds.M(i18n.MemoRequestsReasonReturnsHint)
		hidden = append(hidden, ds.Hidden{Name: MemoRequestsReturns, Value: f.ReturnsID})
		body = ds.Card{Title: ds.M(i18n.MemoRequestsByReturns), Body: ds.Group(ds.Note{Body: ds.M(i18n.MemoRequestsByReturnsHint)},
			ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MemoRequestsReturnsOrder), Value: codeLink(f.ReturnsNumber, f.ReturnsPath)}}})}
	} else {
		more, lines := billedLines("credits-lines", f.Lines, f.LinesError, true)
		hidden, body = append(hidden, more...), lines
	}
	return ds.FormPage{Header: header, Notice: refusalsOf(f.Refusal, f.BillingRefusal), Form: ds.Form{
		ID: "credits-form", Action: NewMemoRequestsPath, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.MemoRequestsNewSection), Fields: []ds.Field{msgError(reason, f.ReasonError)}}},
		Body:     ds.Group(billingViewCard(f.Billing), body),
		Actions:  formActions(i18n.MemoRequestsNewButton, "credits-submit", i18n.MemoRequestsBack, MemoRequestsPath),
	}}
}
