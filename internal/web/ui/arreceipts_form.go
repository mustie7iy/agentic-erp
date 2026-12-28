package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewArReceipt is the form that applies a receipt to a customer's open
// items (createIncomingPayment), or what a payment left on the customer's
// account (applyIncomingPaymentOnAccount): the person names the customer,
// ticks the items paid and, if wanted, the posting date and whether the
// rest stays on account. Whether the items and the receipt agree is the
// API's to say: the form adds nothing up. While items are listed it is
// the form template (ADR-0085); otherwise the document template says why
// there is nothing to choose.
func NewArReceipt(s Shell, f ArReceiptForm) templ.Component {
	return Screen(s, arReceiptFormPage(f))
}

// arReceiptFormPage fills the page for the state the form is in.
func arReceiptFormPage(f ArReceiptForm) templ.Component {
	header := arReceiptFormHeader(f)
	switch {
	case f.Barred:
		return barredPage(header, i18n.ArReceiptBarredTitle, i18n.ArReceiptBarred)
	case f.Invalid:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ArReceiptNewRefused), Body: ds.M(i18n.FilterInvalid)}}
	case f.Gone:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.ArReceiptGoneTitle), Body: ds.M(i18n.ArReceiptGone),
			Items: []ds.Link{{Label: ds.M(i18n.ArReceiptUnappliedLink), Href: UnappliedArReceiptsFor(nil)}}}}
	}
	var notices []templ.Component
	if f.Refusal != nil {
		notices = append(notices, RefusalMessage(*f.Refusal))
	}
	if f.Receipt == nil && f.Credit == nil {
		// The receipts could not be read: the refusal is the page's.
		return ds.DocumentPage{Header: header, Notice: ds.Group(notices...)}
	}
	notices = append(notices, arReceiptSource(f))
	notices = append(notices, arReceiptProposalNote(f.Receipt)...)
	if f.Credit == nil {
		notices = append(notices, ds.Card{Title: ds.M(i18n.ArReceiptCustomerTitle), Body: arReceiptCustomerFilter(f)})
	}
	list := ds.Card{Title: ds.M(i18n.ClearingItemsListTitle)}
	switch {
	case f.CustomerError != "":
		// The customer's field says what is wrong: nothing is listed under it.
		return ds.DocumentPage{Header: header, Notice: ds.Group(notices...)}
	case f.Customer == "" && f.Credit == nil:
		list.Body = ds.Note{Body: ds.M(i18n.ArReceiptItemsCustomer)}
	case f.ItemsRefusal != nil:
		list.Body = RefusalMessage(*f.ItemsRefusal)
	case len(f.Items) == 0 && f.Credit != nil:
		// Nothing to apply the credit to; a new payment's form is drawn
		// without items, its receipt left on account.
		list.Body = ds.Note{Body: ds.M(i18n.ArReceiptItemsNone)}
	default:
		return ds.FormPage{Header: header, Notice: ds.Group(notices...), Form: arReceiptForm(f)}
	}
	return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: list}
}

// arReceiptFormHeader is the form's header: a new payment's under the
// payments' list, an application on account's under its payment.
func arReceiptFormHeader(f ArReceiptForm) ds.PageHeader {
	if f.Credit != nil {
		return ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.Raw(f.Credit.Payment), Href: f.Credit.Path},
				{Label: ds.M(i18n.ArReceiptApplyTitle)}},
			Title: ds.M(i18n.ArReceiptApplyTitle), Sub: ds.M(i18n.ArReceiptApplyLead)}
	}
	return ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.M(i18n.ArReceiptUnappliedLink), Href: UnappliedArReceiptsPath},
			{Label: ds.M(i18n.ArReceiptNewTitle)}},
		Title: ds.M(i18n.ArReceiptNewTitle), Sub: ds.M(i18n.ArReceiptNewLead)}
}

// arReceiptSource is what is applied: the receipt as the receipts' list
// shows it, or the payment's credit left on account.
func arReceiptSource(f ArReceiptForm) ds.Card {
	if c := f.Credit; c != nil {
		return ds.Card{Title: ds.M(i18n.ArReceiptCreditTitle), Body: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.ArReceiptNumber), Value: ds.Link{Label: ds.Raw(c.Payment), Href: c.Path, Code: true}},
			{Label: ds.M(i18n.ArReceiptCustomer), Value: party(c.Customer)},
			{Label: ds.M(i18n.ArReceiptOnAccountAmount), Value: money(c.Amount)},
			{Label: ds.M(i18n.ArReceiptOnAccountOpen), Value: money(c.Open)}}}}
	}
	r := f.Receipt
	return ds.Card{Title: ds.M(i18n.ArReceiptReceiptTitle), Body: ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.ArReceiptUnappliedEntry), Value: codeLink(r.Number, r.Entry)},
		{Label: ds.M(i18n.ArReceiptDate), Value: ds.Date(r.Date)},
		{Label: ds.M(i18n.ArReceiptAmount), Value: money(r.Amount)},
		{Label: ds.M(i18n.ArReceiptUnappliedText), Value: ds.Data(r.Text)},
		{Label: ds.M(i18n.ArReceiptUnappliedBank), Value: code(r.Bank)},
		{Label: ds.M(i18n.ArReceiptReceiptAccount), Value: party(r.Account)},
		{Label: ds.M(i18n.ArReceiptUnappliedStatement), Value: arStatementLine(r.Statement, r.StatementRef, r.Line)}}}}
}

// arReceiptCustomerFilter names the customer whose items are listed, a
// plain GET form keeping the receipt, so a choice is an address to keep.
func arReceiptCustomerFilter(f ArReceiptForm) ds.FilterBar {
	return ds.FilterBar{Action: NewArReceiptPath,
		Hidden: []ds.Hidden{{Name: FieldCompany, Value: f.Company}, {Name: FieldArReceipt, Value: f.ReceiptID}, {Name: FieldArReceiptDay, Value: f.ReceiptDay}},
		Fields: []ds.Field{msgError(ds.Field{ID: "arreceipt-customer", Name: FieldArReceiptCustomer, Label: ds.M(i18n.ArReceiptCustomerField),
			Help: ds.M(i18n.ArReceiptCustomerHint), Value: f.Customer, Code: true, Pick: inBar(f.Customers.Search(""))}, f.CustomerError)}}
}

// arReceiptForm is the application: a real form posting the CSRF token
// and its own idempotency key, what its items were listed by (so a
// refused form lists them again), the posting date, whether the rest is
// left on account (a new payment's alone) and the items, each a box.
func arReceiptForm(f ArReceiptForm) ds.Form {
	fields := []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "arreceipt-date", Name: FieldDate, Label: ds.M(i18n.ArReceiptPostingDate),
		Help: ds.M(i18n.ArReceiptPostingDateHint), Value: f.Date, Optional: true}, f.DateError)}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldPage, Value: f.Page}}
	if f.Credit == nil {
		fields = append(fields, ds.Field{Kind: ds.CheckboxField, ID: "arreceipt-on-account", Name: FieldArReceiptOnAccount, Label: ds.M(i18n.ArReceiptOnAccount),
			Help: ds.M(i18n.ArReceiptOnAccountHint), Checked: f.OnAccount})
		hidden = append(hidden, ds.Hidden{Name: FieldCompany, Value: f.Company}, ds.Hidden{Name: FieldArReceipt, Value: f.ReceiptID},
			ds.Hidden{Name: FieldArReceiptDay, Value: f.ReceiptDay}, ds.Hidden{Name: FieldArReceiptCustomer, Value: f.Customer})
	}
	items := clearingChoices(ClearingForm{Items: f.Items, More: f.More, ChooseError: f.ChooseError})
	items.Empty = ds.Empty{Icon: "document", Title: ds.M(i18n.ArReceiptItemsNone)}
	form := ds.Form{Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.ArReceiptApplication), Fields: fields}},
		Body:     ds.Card{Title: ds.M(i18n.ClearingItemsListTitle), Body: items},
		Actions:  ds.Button{Label: ds.M(i18n.ArReceiptSubmit), Kind: ds.Primary, Submit: true}}
	if f.ChooseError != "" {
		form.Errors = &ds.Message{ID: clearingChooseError, Title: ds.M(f.ChooseError)}
	}
	return form
}
