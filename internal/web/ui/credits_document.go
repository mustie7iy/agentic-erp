package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CreditsPage is a credit memo request's page: what the API says of it,
// the pages it leads to (each "" where the person may not open it), the
// person's actions on it, and what was just done or refused.
type CreditsPage struct {
	ID, Number, Company, Customer, BillingDoc, Order, Returns string
	Date                                                      time.Time
	Posting                                                   *time.Time
	Reason, Rejection                                         string
	Amount                                                    Money
	Status                                                    Label
	Memo, EntryNumber                                         string
	Items                                                     []CreditsItem
	Links                                                     CreditsLinks
	Release, Decline, Post, Refund                            *CreditsAction
	Why                                                       i18n.Key
	Done                                                      i18n.Key
	Refusal                                                   *Refusal
}

// CreditsLinks are the pages a request leads to.
type CreditsLinks struct {
	BillingDoc, Order, Returns, Customer, Memo, Entry, Audit string
}

// CreditsItem is an item of a request: the billed item it credits, the
// quantity credited (by returns order), what was billed and what is
// credited, its account and tax code.
type CreditsItem struct {
	No, BillingItem, OrderItem     int32
	Key, Description               string
	Quantity, Unit                 string
	Billed, Amount                 Money
	Account, TaxCode, Jurisdiction string
}

// CreditsAction is one action's form on a request: where it posts, the
// CSRF token, the request's ETag as If-Match and the form's own
// idempotency key, and what was typed in it and what is wrong.
type CreditsAction struct {
	Action, CSRF, ETag, Key string
	Text, Date, Method      string
	TextError, DateError    i18n.Key
	MethodError             i18n.Key
}

// CreditRequest is a request on the document template (ADR-0085).
func CreditRequest(s Shell, cp CreditsPage) templ.Component {
	return Screen(s, creditsDocument(cp))
}

// creditsDocument fills the document.
func creditsDocument(cp CreditsPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(cp.Customer)},
		{Label: ds.M(i18n.ReturnsBillingDoc), Value: codeLink(cp.BillingDoc, cp.Links.BillingDoc)},
		{Label: ds.M(i18n.BillingOrder), Value: codeLink(cp.Order, cp.Links.Order)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(cp.Company)},
		{Label: ds.M(i18n.CreditsDate), Value: ds.Date(cp.Date)},
		{Label: ds.M(i18n.BillingAmount), Value: ds.Amount{Value: cp.Amount.Amount, Currency: cp.Amount.Currency, Large: true}},
	}
	if cp.Returns != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CreditsReturnsOrder), Value: codeLink(cp.Returns, cp.Links.Returns)})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CreditsNav), Href: CreditsPath}, {Label: ds.Raw(cp.Number)}},
			Title: ds.M(i18n.CreditsDocTitle), Code: cp.Number, Status: creditsStatus(cp.Status), Facts: ds.Facts{Items: facts}},
		Notice: doneOrRefused("credits-done", cp.Done, cp.Refusal),
		Body:   ds.Group(creditsCards(cp)...),
		Lines:  creditsLines(cp),
	}
	if cp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Links.Audit, Icon: "history"}
	}
	return p
}

// creditsCards are the request's decisions or why there are none, where
// it stands, and its links.
func creditsCards(cp CreditsPage) []templ.Component {
	d := ds.Decisions{Label: ds.M(i18n.BillingActionsTitle)}
	if cp.Why != "" {
		d.Note = ds.Note{Body: ds.M(cp.Why)}
	}
	if a := cp.Release; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "credits-release", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.CreditsReleaseHint), Submit: ds.Button{Label: ds.M(i18n.CreditsReleaseButton), Kind: ds.Primary,
				Attrs: templ.Attributes{"id": "credits-release-button"}}})
	}
	if a := cp.Decline; a != nil {
		d.Forms = append(d.Forms, dangerFieldForm("credits-decline", a.Action, a.CSRF, sentHidden(a.ETag, a.Key), i18n.CreditsDeclineHint,
			i18n.CreditsDeclineButton, msgError(ds.Field{Kind: ds.TextAreaField, ID: "credits-decline-text", Name: FieldComment,
				Label: ds.M(i18n.CreditsDeclineReason), Value: a.Text, Required: true}, a.TextError)))
	}
	if a := cp.Post; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "credits-post", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.CreditsPostHint), Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "credits-post-date", Name: FieldDate,
				Label: ds.M(i18n.BillingPostingDate), Help: ds.M(i18n.BillingPostDateHint), Value: a.Date, Optional: true}, a.DateError)},
			Submit: ds.Button{Label: ds.M(i18n.CreditsPostButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "credits-post-button"}}})
	}
	if a := cp.Refund; a != nil {
		d.Forms = append(d.Forms, creditsRefundForm(*a))
	}
	cards := []templ.Component{d, ds.Card{Title: ds.M(i18n.BillingNextTitle), Body: creditsStanding(cp)}}
	l := cp.Links
	return append(cards, journalLinks(journalLink{l.BillingDoc, i18n.ReturnsLinkBilling}, journalLink{l.Returns, i18n.CreditsLinkReturns},
		journalLink{l.Order, i18n.BillingOrderLink}, journalLink{l.Customer, i18n.BillingCustomerLink}, journalLink{l.Memo, i18n.BillingMemoLink},
		journalLink{l.Entry, i18n.BillingMemoEntryLink})...)
}

// creditsRefundForm pays the posted credit out to the customer by the
// next payment run, by the payment method named or the run's choice.
func creditsRefundForm(a CreditsAction) ds.ActionForm {
	return ds.ActionForm{ID: "credits-refund", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.CreditsRefundHint),
		Fields: []ds.Field{
			msgError(ds.Field{ID: "credits-refund-method", Name: FieldRefundMethod, Label: ds.M(i18n.CreditsRefundMethod),
				Help: ds.M(i18n.CreditsRefundMethodHint), Value: a.Method, Code: true, Optional: true}, a.MethodError),
			msgError(ds.Field{ID: "credits-refund-reference", Name: FieldRefundRef, Label: ds.M(i18n.CreditsRefundReference),
				Help: ds.M(i18n.CreditsRefundReferenceHint), Value: a.Text, Optional: true}, a.TextError),
		},
		Submit: ds.Button{Label: ds.M(i18n.CreditsRefundButton), Attrs: templ.Attributes{"id": "credits-refund-button"}}}
}

// creditsStanding is where the request stands: its reason, why it was
// rejected, and what its posting entered.
func creditsStanding(cp CreditsPage) templ.Component {
	var facts []ds.Fact
	if cp.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CreditsReason), Value: ds.Data(cp.Reason)})
	}
	if cp.Rejection != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CreditsDeclineReason), Value: ds.Data(cp.Rejection)})
	}
	if cp.Posting != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingPostingDate), Value: ds.Date(*cp.Posting)})
	}
	if cp.Memo != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CreditsMemo), Value: codeLink(cp.Memo, cp.Links.Memo)})
	}
	if cp.EntryNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingEntry), Value: codeLink(cp.EntryNumber, cp.Links.Entry)})
	}
	return ds.Group(ds.Note{Body: ds.M(creditsNext[cp.Status.Key])}, ds.Facts{Rows: true, Items: facts})
}

// creditsNext says where a request in each status stands.
var creditsNext = map[i18n.Key]i18n.Key{"": i18n.CreditsNextOther, i18n.CreditsStatusOpen: i18n.CreditsNextOpen,
	i18n.CreditsStatusApproved: i18n.CreditsNextApproved, i18n.CreditsStatusRejected: i18n.CreditsNextRejected,
	i18n.CreditsStatusPosted: i18n.CreditsNextPosted}

// creditsLines are the request's items with the API's net amount under
// them.
func creditsLines(cp CreditsPage) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.ReturnsBillingItem, i18n.LineDescription, i18n.LineQuantity, i18n.CreditsBilled, i18n.LineAmount,
			i18n.BillingAccount, i18n.LineTaxCode}, i18n.LineQuantity, i18n.CreditsBilled, i18n.LineAmount),
	}
	for _, it := range cp.Items {
		qty := templ.Component(none)
		if it.Quantity != "" {
			qty = ds.Money(it.Quantity, it.Unit)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), number(it.BillingItem), billingItemText(it.Key, it.Description), qty,
			money(it.Billed), money(it.Amount), ds.Data(it.Account), billingTax(it.TaxCode, it.Jurisdiction)}})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.BillingAmount), Value: money(cp.Amount), Grand: true}}}
}
