package web

import (
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The receivables documents' pages (lane scrcoll): each document's facts
// as the API gives them, its journal entries linked for a person who may
// read entries and its invoices for one who may read receivables.

// textCell is a text, the dash when there is none.
func textCell(v gen.OptString) ui.ArCell { return ui.ArCell{Text: v.Or("")} }

// entryCell is a journal entry's number, linked for a person who may read
// entries.
func entryCell(m me, id gen.OptUUID, number gen.OptString) ui.ArCell {
	c := ui.ArCell{Code: number.Or("")}
	if e, ok := id.Get(); ok {
		c.Href = entryIf(m, e)
	}
	return c
}

// invoiceCell is a customer invoice's number, linked for a person who may
// read receivables.
func invoiceCell(m me, id uuid.UUID, number string) ui.ArCell {
	c := ui.ArCell{Code: number}
	if m.may(permReadReceivables) {
		c.Href = ui.ArInvoicePath(id.String())
	}
	return c
}

// optionalMoneyCell is an amount, the dash when there is none.
func optionalMoneyCell(v gen.OptMoney) ui.ArCell { return ui.ArCell{Money: optionalAmount(v)} }

// arPageOf is a document's page's header: its number, status, company,
// customer (its id, made a path by showArDoc) and amount.
func arPageOf(kind, number, status, code, company string, customer uuid.UUID, customerNumber, customerName string, amount gen.Money) *ui.ArDocPage {
	dp := &ui.ArDocPage{Kind: kind, Number: number, Company: code, CompanyName: company, CustomerTo: customer.String(),
		Customer: ui.PartyName{Number: customerNumber, Name: customerName}, Amount: moneyOf(amount)}
	if status != "" {
		dp.Status = statusCell(kind, status).Status
	}
	return dp
}

// downPaymentPage is a down payment's page: its tax, due date and
// reference, what posted it and what is left, and its clearings.
func downPaymentPage(d gen.CustomerDownPayment, m me) *ui.ArDocPage {
	dp := arPageOf(ui.ArDownPayments, d.DocumentNumber, d.Status, d.CompanyCode, d.CompanyName, d.CustomerID, d.CustomerNumber, d.CustomerName,
		d.Amount)
	dp.Facts = []ui.ArFact{{Label: i18n.ArDocTax, Cell: moneyCell(d.TaxAmount)}, {Label: i18n.ArDocTaxCode, Cell: textCell(d.TaxCode)},
		{Label: i18n.ArDocJurisdiction, Cell: textCell(d.TaxJurisdiction)}, {Label: i18n.ArDocDueDate, Cell: dayCell(d.DueDate)},
		{Label: i18n.ArDocReference, Cell: textCell(d.Reference)},
		{Label: i18n.ArDocReceipt, Cell: entryCell(m, d.ReceiptJournalEntryID, d.ReceiptJournalEntryNumber)},
		{Label: i18n.ArDocEntry, Cell: entryCell(m, d.JournalEntryID, d.JournalEntryNumber)},
		{Label: i18n.ArDocPostingDate, Cell: ui.ArCell{Date: optionalDay(d.PostingDate)}},
		{Label: i18n.ArDocLeft, Cell: optionalMoneyCell(d.LeftAmount)}, {Label: i18n.ArDocLeftTax, Cell: optionalMoneyCell(d.LeftTaxAmount)},
		{Label: i18n.ArDocCancelReason, Cell: textCell(d.CancelReason)},
		{Label: i18n.ArDocReversal, Cell: entryCell(m, d.ReversalJournalEntryID, d.ReversalJournalEntryNumber)},
		{Label: i18n.ArDocReversalReason, Cell: textCell(d.ReversalReason)}}
	if len(d.Clearings) > 0 {
		lines := &ui.ArLines{Caption: i18n.ArDocClearings, Columns: []i18n.Key{i18n.ArDocInvoice, i18n.ArDocEntry, i18n.ArDocPostingDate,
			i18n.CollectionStatus, i18n.ArDocReversal, i18n.ArDocAmount, i18n.ArDocTax}}
		for _, c := range d.Clearings {
			l := labelOf(arClearingStatuses, c.Status)
			lines.Rows = append(lines.Rows, []ui.ArCell{invoiceCell(m, c.CustomerInvoiceID, c.CustomerInvoiceNumber),
				entryCell(m, gen.NewOptUUID(c.JournalEntryID), gen.NewOptString(c.JournalEntryNumber)), dayCell(c.PostingDate), {Status: &l},
				entryCell(m, c.ReversalJournalEntryID, c.ReversalJournalEntryNumber), moneyCell(c.Amount), moneyCell(c.TaxAmount)})
		}
		dp.Lines = lines
	}
	return dp
}

// arClearingStatuses are a down payment's clearing's statuses.
var arClearingStatuses = map[string]i18n.Key{"active": i18n.ArDocInForce, "reset": i18n.ArDocReversed}

// refundPage is a refund's page: how and when it is paid, the credit memo
// it pays out, and its items.
func refundPage(d gen.CustomerRefund, m me) *ui.ArDocPage {
	dp := arPageOf(ui.ArRefunds, d.DocumentNumber, d.Status, d.CompanyCode, d.CompanyName, d.CustomerID, d.CustomerNumber, d.CustomerName,
		d.Amount)
	memo := ui.ArCell{}
	if id, ok := d.CustomerInvoiceID.Get(); ok {
		memo = invoiceCell(m, id, d.CustomerInvoiceNumber.Or(""))
	}
	dp.Facts = []ui.ArFact{{Label: i18n.ArDocRequestedOn, Cell: dayCell(d.RequestedOn)}, {Label: i18n.ArDocPaymentMethod, Cell: textCell(d.PaymentMethod)},
		{Label: i18n.ArDocReference, Cell: textCell(d.Reference)}, {Label: i18n.ArDocMemoRefunded, Cell: memo},
		{Label: i18n.ArDocPaymentRun, Cell: textCell(d.PaymentRunNumber)}, {Label: i18n.ArDocEntry, Cell: entryCell(m, d.JournalEntryID, d.JournalEntryNumber)},
		{Label: i18n.ArDocPaidOn, Cell: ui.ArCell{Date: optionalDay(d.PaidOn)}}, {Label: i18n.ArDocCancelReason, Cell: textCell(d.CancelReason)}}
	lines := &ui.ArLines{Caption: i18n.ArDocRefundItems, Columns: []i18n.Key{i18n.ArDocEntry, i18n.ArDocPostingDate, i18n.ArDocAmount}}
	for _, it := range d.Items {
		lines.Rows = append(lines.Rows, []ui.ArCell{entryCell(m, gen.NewOptUUID(it.JournalEntryID), gen.NewOptString(it.JournalEntryNumber)),
			dayCell(it.PostingDate), moneyCell(it.Amount)})
	}
	dp.Lines = lines
	return dp
}

// reliefPage is a bad debt relief's page: the invoice and the write-off
// it relieves, the tax it recovered, in the invoice's currency and the
// company's, and its entry.
func reliefPage(d gen.BadDebtRelief, m me) *ui.ArDocPage {
	dp := arPageOf(ui.ArReliefs, d.JournalEntryNumber, "", d.CompanyCode, d.CompanyName, d.CustomerID, d.CustomerNumber, d.CustomerName,
		d.WrittenOffAmount)
	dispute := ui.ArCell{Code: d.DisputeCaseID.String()}
	if m.may(permReadDisputes) {
		dispute.Href = disputePath(d.DisputeCaseID)
	}
	dp.Facts = []ui.ArFact{{Label: i18n.ArDocInvoice, Cell: invoiceCell(m, d.CustomerInvoiceID, d.CustomerInvoiceNumber)},
		{Label: i18n.ArDocDisputeCase, Cell: dispute},
		{Label: i18n.ArDocWriteOff, Cell: entryCell(m, gen.NewOptUUID(d.WriteOffJournalEntryID), gen.NewOptString(d.WriteOffJournalEntryNumber))},
		{Label: i18n.ArDocWrittenOff, Cell: moneyCell(d.WrittenOffAmount)}, {Label: i18n.ArDocTaxRecovered, Cell: moneyCell(d.TaxAmount)},
		{Label: i18n.ArDocLocalWrittenOff, Cell: moneyCell(d.LocalWrittenOffAmount)}, {Label: i18n.ArDocLocalTax, Cell: moneyCell(d.LocalTaxAmount)},
		{Label: i18n.ArDocTaxCode, Cell: ui.ArCell{Text: d.TaxCode}}, {Label: i18n.ArDocNotifiedOn, Cell: ui.ArCell{Date: optionalDay(d.CustomerNotifiedOn)}},
		{Label: i18n.ArDocPostingDate, Cell: dayCell(d.PostingDate)},
		{Label: i18n.ArDocEntry, Cell: entryCell(m, gen.NewOptUUID(d.JournalEntryID), gen.NewOptString(d.JournalEntryNumber))}}
	return dp
}
