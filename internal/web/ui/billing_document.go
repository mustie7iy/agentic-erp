package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// BillingDocument is one billing document on the document template
// (ADR-0085): its number, status and key facts in the header, what was
// done or refused, where it stands with the invoice it posted as, its
// cancellation, its actions, the pages it leads to, and its items with
// the API's net amount under them.
func BillingDocument(s Shell, bp BillingPage) templ.Component {
	return Screen(s, billingDocumentPage(bp))
}

// billingDocumentPage fills the document.
func billingDocumentPage(bp BillingPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(bp.Customer)},
		{Label: ds.M(i18n.SalesOrderBillTo), Value: party(bp.BillTo)},
		{Label: ds.M(i18n.SalesOrderPayer), Value: party(bp.Payer)},
		{Label: ds.M(i18n.BillingOrder), Value: code(bp.Order)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(bp.Company)},
		{Label: ds.M(i18n.BillingDate), Value: ds.Date(bp.Date)},
		{Label: ds.M(i18n.BillingPaymentTerm), Value: code(bp.PaymentTerm)},
		{Label: ds.M(i18n.BillingAmount), Value: ds.Amount{Value: bp.Amount.Amount, Currency: bp.Amount.Currency, Large: true}},
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.BillingNav), Href: BillingPath}, {Label: ds.Raw(bp.Number)}},
			Title:      ds.M(i18n.BillingDocTitle), Code: bp.Number, Status: labelTag(bp.Status, billingTone(bp.Status)),
			Facts: ds.Facts{Items: facts},
		},
		Notice: doneOrRefused("billing-done", bp.Done, bp.Refusal),
		Body:   ds.Group(billingCards(bp)...),
		Lines:  billingLines(bp),
	}
	if bp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: bp.Links.Audit, Icon: "history"}
	}
	return p
}

// billingCards are the document's sections: its decisions or why there
// are none as the row first (polish 2), where it stands, its
// cancellation and its links.
func billingCards(bp BillingPage) []templ.Component {
	cards := []templ.Component{billingActions(bp), ds.Card{Title: ds.M(i18n.BillingNextTitle), Body: ds.Group(billingStanding(bp)...)}}
	if c := bp.Cancellation; c != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.BillingCancellationTitle), Body: billingCancellationFacts(*c)})
	}
	var cancelled BillingCancellationView
	if bp.Cancellation != nil {
		cancelled = *bp.Cancellation
	}
	l := bp.Links
	return append(cards, journalLinks(journalLink{l.Order, i18n.BillingOrderLink}, journalLink{l.Customer, i18n.BillingCustomerLink},
		journalLink{l.Invoice, i18n.BillingInvoiceLink}, journalLink{l.Entry, i18n.BillingEntryLink},
		journalLink{cancelled.CreditMemo, i18n.BillingMemoLink}, journalLink{cancelled.CreditEntry, i18n.BillingMemoEntryLink},
		journalLink{l.NewReturns, i18n.ReturnsFromBilling}, journalLink{l.Returns, i18n.ReturnsOfBilling},
		journalLink{l.NewCredit, i18n.MemoRequestsFromBilling}, journalLink{l.Credits, i18n.MemoRequestsOfBilling})...)
}

// billingStanding is where the document stands, in its status' sentence
// (none for a status the workspace does not know), and what it posted: the
// posting date, the customer invoice and its journal entry.
func billingStanding(bp BillingPage) []templ.Component {
	var out []templ.Component
	if bp.Next != "" {
		out = append(out, ds.Note{Body: ds.M(bp.Next)})
	}
	var facts []ds.Fact
	if bp.Posting != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingPostingDate), Value: ds.Date(*bp.Posting)})
	}
	if bp.Invoice != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingInvoice), Value: ds.Code(bp.Invoice)})
	}
	if bp.EntryNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BillingEntry), Value: ds.Code(bp.EntryNumber)},
			ds.Fact{Label: ds.M(i18n.BillingEntryYear), Value: number(bp.EntryYear)})
	}
	return append(out, ds.Facts{Rows: true, Items: facts})
}

// billingCancellationFacts are the document's cancellation: its own
// number and date, who cancelled it and why (a person's text: data), and
// the credit memo it posted, if any.
func billingCancellationFacts(c BillingCancellationView) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.BillingCancellationNumber), Value: ds.Code(c.Number)},
		{Label: ds.M(i18n.BillingCancellationDate), Value: ds.Date(c.Date)},
		{Label: ds.M(i18n.BillingCancelledBy), Value: principal(c.By)},
		{Label: ds.M(i18n.BillingCancellationReason), Value: ds.Data(c.Reason)},
	}}
}

// billingActions are the document's decisions in its status, or why there
// are none; nothing drawn for a document that takes no action.
func billingActions(bp BillingPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.BillingActionsTitle)}
	if bp.Why != "" {
		d.Note = ds.Note{Body: ds.M(bp.Why)}
	}
	if bp.Post != nil {
		d.Forms = append(d.Forms, billingPostForm(*bp.Post))
	}
	if bp.Cancel != nil {
		d.Forms = append(d.Forms, billingCancelForm(*bp.Cancel))
	}
	return d
}

// billingPostForm posts the document, on the date typed or the company's
// today: the page's primary action.
func billingPostForm(a BillingAction) ds.ActionForm {
	return ds.ActionForm{ID: "billing-post", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.BillingPostHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "billing-post-date", Name: FieldDate, Label: ds.M(i18n.BillingPostingDate),
			Help: ds.M(i18n.BillingPostDateHint), Value: a.Date, Optional: true}, a.DateError)},
		Submit: ds.Button{Label: ds.M(i18n.BillingPostButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "billing-post-button"}}}
}

// billingCancelForm cancels the document with the reason it needs: its
// help says what the cancellation posts (a posted document's credit memo)
// or that it posts nothing, and its button is the dangerous kind.
func billingCancelForm(a BillingAction) ds.ActionForm {
	hint := i18n.BillingCancelHintCreated
	if a.Posted {
		hint = i18n.BillingCancelHintPosted
	}
	reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "billing-cancel-text", Name: FieldComment, Label: ds.M(i18n.BillingCancelReason),
		Help: ds.M(i18n.BillingCancelReasonHint), Value: a.Text, Required: true}, a.TextError)
	date := msgError(ds.Field{Kind: ds.DateField, ID: "billing-cancel-date", Name: FieldDate, Label: ds.M(i18n.BillingCancellationDate),
		Help: ds.M(i18n.BillingCancelDateHint), Value: a.Date, Optional: true}, a.DateError)
	return ds.ActionForm{ID: "billing-cancel", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint), Fields: []ds.Field{reason, date},
		Submit: ds.Button{Label: ds.M(i18n.BillingCancelButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "billing-cancel-button"}}}
}

// billingLines are the document's items: what each bills of the order's
// item, the quantity at the order's unit price per its price unit, the
// amount, the revenue account and tax code, and what credit memo requests
// credited of it, with the API's net amount under them. Descriptions are
// data.
func billingLines(bp BillingPage) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.BillingOrderItem, i18n.LineDescription, i18n.LineQuantity, i18n.BillingUnitPrice, i18n.BillingPriceUnit,
			i18n.LineAmount, i18n.BillingAccount, i18n.LineTaxCode, i18n.BillingCredited},
			i18n.LineQuantity, i18n.BillingUnitPrice, i18n.BillingPriceUnit, i18n.LineAmount, i18n.BillingCredited),
	}
	for _, it := range bp.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), number(it.OrderItem), billingItemText(it.Key, it.Description),
			ds.Money(it.Quantity, it.Unit), money(it.UnitPrice), number(it.PriceUnit), money(it.Amount), ds.Data(it.Account),
			billingTax(it.TaxCode, it.Jurisdiction), money(it.Credited)}})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.BillingAmount), Value: money(bp.Amount), Grand: true}}}
}

// billingItemText is what an item sells: its key, where it has one, and
// its description (data).
func billingItemText(key, description string) templ.Component {
	if key == "" {
		return ds.Data(description)
	}
	return ds.Group(ds.Code(key), ds.Value(" "), ds.Data(description))
}

// billingTax is an item's tax code, or the word for none, and the
// jurisdiction it is levied in, where the code names one.
func billingTax(taxCode, jurisdiction string) templ.Component {
	if jurisdiction == "" {
		return codeOrNone(taxCode)
	}
	return ds.Group(codeOrNone(taxCode), ds.Value(" "), ds.Code(jurisdiction))
}
