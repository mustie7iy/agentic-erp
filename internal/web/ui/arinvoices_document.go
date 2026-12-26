package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ArInvoice is one customer invoice, credit memo or debit memo on the
// document template (ADR-0063, ADR-0085): its facts and totals as the API
// gives them, its items with the tax the API calculated, the documents it
// links to, its posting and reversal, and its e-invoice. The workspace
// adds and compares no amounts.
func ArInvoice(s Shell, ip ArInvoicePage) templ.Component {
	return Screen(s, arInvoiceDocument(ip))
}

// arInvoiceDocument fills the document.
func arInvoiceDocument(ip ArInvoicePage) ds.DocumentPage {
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArInvoiceNav), Href: ArInvoicesPath}, {Label: labelMsg(ip.Kind)}},
			Title:      labelMsg(ip.Kind), Code: ip.Number, Status: arInvoiceStatus(ip.Status), Sub: ds.Raw(ip.Customer),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.InvoiceCompany), Value: party(ip.Company)},
				{Label: ds.M(i18n.ArInvoiceDate), Value: ds.Date(ip.Date)},
				{Label: ds.M(i18n.ArInvoiceDue), Value: optionalDate(ip.Due)},
				{Label: ds.M(i18n.ArInvoiceGross), Value: ds.Amount{Value: ip.Gross.Amount, Currency: ip.Gross.Currency, Large: true}},
			}},
		},
		Notice: doneOrRefused("arinvoice-done", ip.Done, ip.Refusal),
		Body:   ds.Group(arInvoiceCards(ip)...),
	}
}

// arInvoiceCards are the document's sections, its decisions first as one
// row (polish 2).
func arInvoiceCards(ip ArInvoicePage) []templ.Component {
	cards := []templ.Component{
		arInvoiceDecisions(ip),
		ds.Card{Title: ds.M(i18n.ArInvoiceFactsTitle), Body: arInvoiceFacts(ip)},
		ds.Card{Title: ds.M(i18n.LinesTitle), Body: arInvoiceItems(ip)},
	}
	if ip.Reversal != "" {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ArInvoiceReversalTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.ArInvoiceReversalEntry), Value: ds.Code(ip.Reversal)},
			{Label: ds.M(i18n.ArInvoicePostingDate), Value: optionalDate(ip.ReversalDate)},
			{Label: ds.M(i18n.ArInvoiceReverseReason), Value: ds.Data(ip.ReversalReason)},
		}}})
	}
	if ip.CancellationReason != "" {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ArInvoiceCancelledTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.ArInvoiceReverseReason), Value: ds.Data(ip.CancellationReason)},
		}}})
	}
	if ip.EInvoice != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ArInvoiceEInvoiceTitle), Body: ds.Region{ID: "arinvoice-einvoice", Body: ds.Group(arEInvoicePanel(*ip.EInvoice)...)}})
	}
	return append(cards, journalLinks(journalLink{ip.EntryPath, i18n.ArInvoiceEntryLink}, journalLink{ip.ReversalPath, i18n.ArInvoiceReversalLink},
		journalLink{ip.ReferencePath, i18n.ArInvoiceReferenceLink}, journalLink{ip.Memos, i18n.ArInvoiceMemosLink},
		journalLink{ip.NewMemo, i18n.ArInvoiceNewMemoLink}, journalLink{ip.CustomerPath, i18n.ArInvoiceCustomerLink},
		journalLink{ip.Statement, i18n.ArInvoiceStatementLink}, journalLink{ip.Edit, i18n.ArDocEditLink},
		journalLink{ip.Reliefs, i18n.ArDocReliefsLink}, journalLink{ip.Audit, i18n.AuditLink})...)
}

// arInvoiceFacts are the rest of the document's facts: its customer (the
// payer, whose open item it is), the party sold to when another (V251), its
// dates and term, its entry, the invoice a credit memo names and the
// document it was entered from, and its totals as the API summed them.
func arInvoiceFacts(ip ArInvoicePage) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.ArInvoiceCustomer), Value: party(ip.Customer)}}
	if ip.SoldTo != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceSoldTo), Value: party(ip.SoldTo)})
	}
	return ds.Facts{Rows: true, Items: append(facts, []ds.Fact{
		{Label: ds.M(i18n.ArInvoicePostingDate), Value: optionalDate(ip.Posting)},
		{Label: ds.M(i18n.ArInvoiceTerm), Value: code(ip.Term)},
		{Label: ds.M(i18n.ArInvoiceEntry), Value: code(ip.Entry)},
		{Label: ds.M(i18n.ArInvoiceReference), Value: code(ip.Reference)},
		{Label: ds.M(i18n.ArInvoiceSource), Value: code(ip.Source)},
		{Label: ds.M(i18n.ArInvoiceNet), Value: money(ip.Net)},
		{Label: ds.M(i18n.ArInvoiceTax), Value: money(ip.Tax)},
		{Label: ds.M(i18n.ArInvoiceGross), Value: money(ip.Gross)},
	}...)}
}

// arInvoiceItems are the document's items, each with its tax code, the
// region its tax is levied in and its tax as the API calculated it, and
// the document's totals as the API gives them. Descriptions are data.
func arInvoiceItems(ip ArInvoicePage) ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.LinesTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.ArInvoiceLineDescription, i18n.ArInvoiceLineAccount, i18n.ArInvoiceLineTaxCode,
			i18n.ArInvoiceLineRegion, i18n.ArInvoiceLineCenters, i18n.ArInvoiceNet, i18n.ArInvoiceTax, i18n.ArInvoiceGross},
			i18n.ArInvoiceNet, i18n.ArInvoiceTax, i18n.ArInvoiceGross),
	}
	for _, it := range ip.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Data(it.Description), ds.Data(it.Account), codeOrNone(it.TaxCode),
			code(it.Region), arInvoiceCenters(it), money(it.Net), money(it.Tax), money(it.Gross)}})
	}
	return ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.ArInvoiceNet), Value: money(ip.Net)},
		{Label: ds.M(i18n.ArInvoiceTax), Value: money(ip.Tax)}, {Label: ds.M(i18n.ArInvoiceGross), Value: money(ip.Gross), Grand: true}}}
}

// arInvoiceCenters are an item's cost and profit centers' codes, or the
// dash.
func arInvoiceCenters(it ArInvoiceItem) templ.Component {
	switch {
	case it.CostCenter != "" && it.ProfitCenter != "":
		return ds.Group(ds.Code(it.CostCenter), ds.Value(" "), ds.Code(it.ProfitCenter))
	case it.CostCenter != "":
		return ds.Code(it.CostCenter)
	default:
		return code(it.ProfitCenter)
	}
}

// arInvoiceDecisions are the person's decisions on the document in its
// status: post or cancel the draft, reverse the posted memo.
func arInvoiceDecisions(ip ArInvoicePage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.ActionsTitle)}
	if ip.Post != nil {
		d.Forms = append(d.Forms, arInvoicePostForm(*ip.Post))
	}
	if ip.Refund != nil {
		d.Forms = append(d.Forms, refundOfferForm("arinvoice-refund", *ip.Refund, i18n.RefundMemoHelp))
	}
	if ip.Reverse != nil {
		d.Forms = append(d.Forms, arInvoiceReverseForm(*ip.Reverse))
	}
	for _, a := range ip.More {
		d.Forms = append(d.Forms, arActionForm(a))
	}
	if f := ip.Cancel; f != nil {
		reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "arinvoice-cancel-reason", Name: FieldComment, Label: ds.M(i18n.ArInvoiceReverseReason),
			Help: ds.M(i18n.ArInvoiceCancelReasonHint), Value: f.Reason, Required: true}, f.ReasonError)
		form := dangerFieldForm("arinvoice-cancel", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.ArInvoiceCancelHint, i18n.ArInvoiceCancelButton, reason)
		form.Title = ds.M(i18n.ArInvoiceCancelTitle)
		d.Forms = append(d.Forms, form)
	}
	return d
}

// arInvoicePostForm posts the draft (the page's primary action): a real
// form posting the CSRF token, the document's ETag as If-Match and the
// form's own idempotency key, with an optional posting date.
func arInvoicePostForm(f ArInvoicePostForm) ds.ActionForm {
	return ds.ActionForm{ID: "arinvoice-post", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.ArInvoicePostTitle), Help: ds.M(i18n.ArInvoicePostHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "arinvoice-post-date", Name: FieldPostingDate, Label: ds.M(i18n.ArInvoicePostingDate),
			Help: ds.M(i18n.ArInvoicePostDateHint), Value: f.Date, Optional: true}, f.DateError)},
		Submit: ds.Button{Label: ds.M(i18n.ArInvoicePostButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "arinvoice-post-button"}}}
}

// arInvoiceReverseForm reverses a posted memo, which nothing undoes: the
// danger kind, its help saying what it posts, the reason the API keeps
// required.
func arInvoiceReverseForm(f ArInvoiceReverseForm) ds.ActionForm {
	return ds.ActionForm{ID: "arinvoice-reverse", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.ArInvoiceReverseTitle), Help: ds.M(i18n.ArInvoiceReverseHint),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.TextAreaField, ID: "arinvoice-reverse-reason", Name: FieldComment, Label: ds.M(i18n.ArInvoiceReverseReason),
				Help: ds.M(i18n.ArInvoiceReverseReasonHint), Value: f.Reason, Required: true}, f.ReasonError),
			msgError(ds.Field{Kind: ds.DateField, ID: "arinvoice-reverse-date", Name: FieldPostingDate, Label: ds.M(i18n.ArInvoicePostingDate),
				Help: ds.M(i18n.ArInvoiceReverseDateHint), Value: f.Date, Optional: true}, f.DateError),
		},
		Submit: ds.Button{Label: ds.M(i18n.ArInvoiceReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "arinvoice-reverse-button"}}}
}
