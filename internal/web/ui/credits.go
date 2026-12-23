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

// CreditsPath is the requests' list, NewCreditsPath the form, which takes
// the billing document in CreditsBilling and a returns order in
// CreditsReturns.
const (
	CreditsPath    = "/credit-memo-requests"
	NewCreditsPath = CreditsPath + "/new"
	CreditsBilling = "billing"
	CreditsReturns = "returns"
)

// The verbs of a request's actions, each the last segment of the path its
// form posts to, and the refund's fields.
const (
	CreditsRelease     = "release"
	CreditsDecline     = "decline"
	CreditsPost        = "post"
	CreditsRefund      = "refund"
	FieldRefundMethod  = "payment_method"
	FieldRefundRef     = "reference"
	FieldCreditsReason = "reason"
)

// CreditRequestPath is a request's page.
func CreditRequestPath(id string) string { return CreditsPath + "/" + id }

// CreditsFor is the requests' list with the query, "" values left out.
func CreditsFor(q url.Values) string { return listPath(CreditsPath, q) }

// NewCreditsFor is the form for the billing document, crediting what the
// returns order received where one is named ("" for a request by
// amount).
func NewCreditsFor(billing, returns string) string {
	q := url.Values{CreditsBilling: {billing}}
	if returns != "" {
		q.Set(CreditsReturns, returns)
	}
	return NewCreditsPath + "?" + q.Encode()
}

// CreditsList is a page of credit memo requests.
type CreditsList struct {
	Status    string
	Tabs      []StatusTab
	Companies []Option
	Rows      []CreditsRow
	More      string
	Billing   string
	New       string // the new form, for a person who may create one
	Invalid   bool
	Refusal   *Refusal
}

// CreditsRow is a request in the list.
type CreditsRow struct {
	Path, Number, Company, BillingDoc, Returns, Memo string
	Customer                                         PartyName
	Date                                             time.Time
	Amount                                           Money
	Status                                           Label
}

// Credits is the requests' list (ADR-0085), the latest first.
func Credits(s Shell, l CreditsList) templ.Component {
	return Screen(s, creditsListPage(l))
}

// creditsListPage fills the list; a request starts from a posted billing
// document or a returns order, which the header leads to.
func creditsListPage(l CreditsList) ds.ListPage {
	p := statusList{Title: i18n.CreditsTitle, Lead: i18n.CreditsLead, TabsLabel: i18n.CreditsStatusNav, RefusedTitle: i18n.CreditsRefused,
		Path: CreditsPath, FilterID: "credits-company", Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return creditsTable(l) })
	p.Header.Actions = listActions(l.Billing, l.New, i18n.CreditsNewTitle)
	return p
}

// creditsTable is a page of requests.
func creditsTable(l CreditsList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CreditsTitle),
		Columns: columns([]i18n.Key{i18n.CreditsNumber, i18n.CreditsDate, i18n.BillingCustomer, i18n.ReturnsBillingDoc, i18n.CreditsReturnsOrder,
			i18n.InvoiceCompany, i18n.BillingAmount, i18n.PeriodStatus, i18n.CreditsMemo}, i18n.BillingAmount),
		Empty:      ds.Empty{Icon: "receipt-money", Title: ds.M(i18n.CreditsEmpty), Body: ds.M(i18n.CreditsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer),
			code(r.BillingDoc), code(r.Returns), ds.Data(r.Company), money(r.Amount), creditsStatus(r.Status), code(r.Memo)}})
	}
	return t
}

// creditsStatus is a request's status in words.
func creditsStatus(l Label) ds.Tag {
	return labelTag(l, creditsTones[l.Key])
}

// creditsTones are the tones of the statuses that are not neutral.
var creditsTones = map[i18n.Key]string{i18n.CreditsStatusOpen: ds.Warning, i18n.CreditsStatusApproved: ds.Info,
	i18n.CreditsStatusPosted: ds.Success, i18n.CreditsStatusRejected: ds.Danger}

// CreditsForm is the form that creates a request: the billing document
// and, crediting what it received, the returns order; by amount, a line
// for each billed item; the reason; and what is wrong.
type CreditsForm struct {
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

// NewCredits is the form (ADR-0085).
func NewCredits(s Shell, f CreditsForm) templ.Component {
	return Screen(s, creditsFormPage(f))
}

// creditsFormPage fills the page: by returns order, the order and an
// optional reason; by amount, the reason and the amount of each item.
func creditsFormPage(f CreditsForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CreditsNav), Href: CreditsPath}, {Label: ds.M(i18n.CreditsNewTitle)}},
		Title:      ds.M(i18n.CreditsNewTitle), Sub: ds.M(i18n.CreditsNewLead),
	}
	if page, ok := noDocumentPage(header, f.Barred, f.NoBilling, f.Invalid, i18n.CreditsBarredTitle, i18n.CreditsBarred, i18n.CreditsNoBilling); ok {
		return page
	}
	reason := ds.Field{Kind: ds.TextAreaField, ID: "credits-reason", Name: FieldCreditsReason, Label: ds.M(i18n.CreditsReason), Value: f.Reason,
		Wide: true, Required: true, Help: ds.M(i18n.CreditsReasonHint)}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: CreditsBilling, Value: f.BillingID}}
	var body templ.Component
	if f.ReturnsID != "" {
		reason.Required, reason.Optional, reason.Help = false, true, ds.M(i18n.CreditsReasonReturnsHint)
		hidden = append(hidden, ds.Hidden{Name: CreditsReturns, Value: f.ReturnsID})
		body = ds.Card{Title: ds.M(i18n.CreditsByReturns), Body: ds.Group(ds.Note{Body: ds.M(i18n.CreditsByReturnsHint)},
			ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CreditsReturnsOrder), Value: codeLink(f.ReturnsNumber, f.ReturnsPath)}}})}
	} else {
		more, lines := billedLines("credits-lines", f.Lines, f.LinesError, true)
		hidden, body = append(hidden, more...), lines
	}
	return ds.FormPage{Header: header, Notice: refusalsOf(f.Refusal, f.BillingRefusal), Form: ds.Form{
		ID: "credits-form", Action: NewCreditsPath, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.CreditsNewSection), Fields: []ds.Field{msgError(reason, f.ReasonError)}}},
		Body:     ds.Group(billingViewCard(f.Billing), body),
		Actions:  formActions(i18n.CreditsNewButton, "credits-submit", i18n.CreditsBack, CreditsPath),
	}}
}
