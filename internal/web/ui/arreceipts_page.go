package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ArReceipt is one incoming payment on the document template (ADR-0085):
// its facts, the receipt it applied with the statement line that posted
// it, the clearing entry, the items it paid, its reset, and the person's
// actions: apply what it left on account, or undo it.
func ArReceipt(s Shell, rp ArReceiptPage) templ.Component {
	return Screen(s, arReceiptDocument(rp))
}

// arReceiptDocument fills the document. The amounts are the API's, with
// their signs; names of customers and references are data.
func arReceiptDocument(rp ArReceiptPage) ds.DocumentPage {
	var notices []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "arreceipt-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	if rp.ResetAt != nil {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "arreceipt-reset", Title: ds.M(i18n.ArReceiptStatusReset), Body: ds.M(i18n.ArReceiptResetNote)})
	}
	var body []templ.Component
	if forms := arReceiptDecisions(rp); len(forms) > 0 { // the decisions first, as one row (polish 2)
		body = append(body, ds.Decisions{Label: ds.M(i18n.ArReceiptResetTitle), Forms: forms})
	}
	if rp.Undo != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.ArDocUndoTitle), Forms: []ds.ActionForm{arActionForm(*rp.Undo)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.ArReceiptFactsTitle), Body: ds.Facts{Rows: true, Items: arReceiptFacts(rp)}})
	body = append(body, journalLinks(journalLink{rp.Receipt, i18n.ArReceiptReceiptLink}, journalLink{rp.Clearing, i18n.ArReceiptClearingLink},
		journalLink{rp.Statement, i18n.ArReceiptStatementLink}, journalLink{rp.ResetEntry, i18n.ArReceiptResetLink})...)
	body = append(body, ds.Card{Title: ds.M(i18n.ArReceiptItemsTitle), Body: arReceiptItems(rp.Items)})
	if len(rp.Applications) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.ArDocApplicationsTitle), Body: arReceiptApplications(rp.Applications)})
	}
	if rp.Apply != "" {
		body = append(body, ds.Card{Title: ds.M(i18n.ArReceiptApplyTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.ArReceiptApplyLead)},
			ds.Button{Label: ds.M(i18n.ArReceiptApplyTitle), Href: rp.Apply})})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.Raw(rp.Number)}},
			Title:      ds.M(i18n.ArReceiptDocTitle), Code: rp.Number, Status: labelTag(rp.Status, arReceiptTone(rp)), Sub: ds.Raw(rp.Customer),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ArReceiptDate), Value: ds.Date(rp.Date)}, {Label: ds.M(i18n.ArReceiptAmount), Value: money(rp.Amount)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(body...),
	}
}

// arReceiptDecisions are the person's decisions on the payment: a dispute
// case on what it paid short and a refund of its credit on account
// (batch 142's screens), then its reset.
func arReceiptDecisions(rp ArReceiptPage) []ds.ActionForm {
	var forms []ds.ActionForm
	if d := rp.Dispute; d != nil {
		field := commentField("arreceipt-dispute-text", i18n.ShortDisputeReason, i18n.ShortDisputeReasonHint, d.Reason, d.ReasonError)
		field.Required = true
		forms = append(forms, ds.ActionForm{ID: "arreceipt-dispute", Action: d.Action, CSRF: d.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: d.Key}},
			Help: ds.M(i18n.ShortDisputeHelp), Fields: []ds.Field{field},
			Submit: ds.Button{Label: ds.M(i18n.ShortDisputeButton), Icon: "scales", Attrs: templ.Attributes{"id": "arreceipt-dispute-button"}}})
	}
	if rp.Refund != nil {
		forms = append(forms, refundOfferForm("arreceipt-refund", *rp.Refund, i18n.RefundOnAccountHelp))
	}
	if rp.Reset != nil {
		forms = append(forms, arReceiptResetForm(*rp.Reset))
	}
	return forms
}

// arReceiptTone is the tone of a payment's status; the word says it.
func arReceiptTone(rp ArReceiptPage) string {
	if rp.ResetAt != nil {
		return ds.Warning
	}
	return ds.Success
}

// arReceiptFacts are the payment's facts: its company and customer, what
// it paid besides the items (difference, cash discount), what it left on
// account, the receipt's account and statement line, and its reset.
func arReceiptFacts(rp ArReceiptPage) []ds.Fact {
	facts := []ds.Fact{
		{Label: ds.M(i18n.ArReceiptCompany), Value: party(rp.Company)},
		{Label: ds.M(i18n.ArReceiptCustomer), Value: party(rp.Customer)},
		{Label: ds.M(i18n.ArReceiptDifference), Value: money(rp.Difference)},
		{Label: ds.M(i18n.ArReceiptCashDiscount), Value: money(rp.CashDiscount)},
		{Label: ds.M(i18n.ArReceiptOnAccountAmount), Value: optionalMoney(rp.OnAccount)},
		{Label: ds.M(i18n.ArReceiptOnAccountOpen), Value: optionalMoney(rp.OnAccountOpen)},
		{Label: ds.M(i18n.ArReceiptUnappliedEntry), Value: code(rp.ReceiptNumber)},
		{Label: ds.M(i18n.ArReceiptReceiptAccount), Value: party(rp.ReceiptAccount)},
		{Label: ds.M(i18n.ArReceiptUnappliedStatement), Value: arStatementLine(rp.Statement, rp.StatementRef, rp.StatementLine)},
		{Label: ds.M(i18n.ArReceiptClearingNumber), Value: code(rp.ClearingNumber)},
	}
	if rp.ResetAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArReceiptResetAt), Value: ds.Date(rp.ResetAt.UTC())},
			ds.Fact{Label: ds.M(i18n.ArReceiptResetReasonFact), Value: ds.Data(rp.ResetReason)})
	}
	return facts
}

// arReceiptItems are the items the payment paid, each linked to its
// entry, in a table that scrolls sideways on its own on a phone.
func arReceiptItems(items []ArReceiptItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ArReceiptItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ArReceiptItemEntry, i18n.ArReceiptCustomer, i18n.ArReceiptItemReference, i18n.ArReceiptItemPaid,
			i18n.ArReceiptItemAmount, i18n.ArReceiptItemApplication}, i18n.ArReceiptItemPaid, i18n.ArReceiptItemAmount, i18n.ArReceiptItemApplication),
		Empty: ds.Empty{Icon: "document", Title: ds.M(i18n.ArReceiptItemsEmpty)}}
	for _, it := range items {
		application := templ.Component(none)
		if it.Application > 0 {
			application = number(it.Application)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(it.Number, it.Entry), partyCell(it.Customer), ds.Data(it.Reference),
			money(it.Amount), money(it.ItemAmount), application}})
	}
	return t
}

// arReceiptResetForm undoes the payment: a real form posting the CSRF
// token, the payment's ETag as If-Match and the form's own idempotency
// key, with the reason the API records. The reset reverses the clearing
// entry, so its required reason confirms it and its button is the
// dangerous kind.
func arReceiptResetForm(f ArReceiptResetForm) ds.ActionForm {
	field := commentField("arreceipt-reset-text", i18n.ArReceiptResetReason, i18n.ArReceiptResetReasonHint, f.Reason, f.ReasonError)
	field.Required = true
	return ds.ActionForm{ID: "arreceipt-reset", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.ArReceiptResetHint), Fields: []ds.Field{field},
		Submit: ds.Button{Label: ds.M(i18n.ArReceiptResetButton), Kind: ds.DangerKind, Submit: true, Attrs: templ.Attributes{"id": "arreceipt-reset-button"}}}
}

// arReceiptApplications are the applications of the payment's credit, in
// their order, each linked to its clearing entry and tagged when undone.
func arReceiptApplications(apps []ArReceiptApplication) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ArDocApplicationsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ArReceiptItemApplication, i18n.ArReceiptDate, i18n.ArDocApplied, i18n.ArReceiptOnAccountAmount,
			i18n.ArReceiptClearingNumber, i18n.ArDocApplicationState}, i18n.ArReceiptItemApplication, i18n.ArDocApplied, i18n.ArReceiptOnAccountAmount)}
	for _, a := range apps {
		state := ds.Tag{Tone: ds.Success, Label: ds.M(i18n.ArDocApplicationInForce)}
		if a.Reset {
			state = ds.Tag{Tone: ds.Warning, Label: ds.M(i18n.ArReceiptStatusReset)}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(a.No), ds.Date(a.Date), money(a.Amount), money(a.OnAccount),
			codeLink(a.EntryNumber, a.Entry), state}})
	}
	return t
}
