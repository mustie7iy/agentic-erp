package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// arReceiptComponents are the lane receipts's screens and their parts, with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func arReceiptComponents() map[string]templ.Component {
	r := refusal()
	unapplied := arUnappliedRow(true)
	return map[string]templ.Component{
		"ArReceipts":                 ArReceipts(signedIn(), arReceiptList()),
		"ar receipts invalid":        arReceiptsPage(ArReceiptList{Invalid: true}),
		"ar receipts refused":        arReceiptsPage(ArReceiptList{Refusal: &r}),
		"ArUnapplied":                ArUnapplied(signedIn(), ArUnappliedList{Rows: []ArUnappliedRow{unapplied, arUnappliedRow(false)}, More: "/receipts/unapplied?page=t2"}),
		"ar unapplied invalid":       arUnappliedPage(ArUnappliedList{Invalid: true}),
		"ar unapplied refused":       arUnappliedPage(ArUnappliedList{Refusal: &r}),
		"ar unapplied empty":         arUnappliedPage(ArUnappliedList{}),
		"NewArReceipt":               NewArReceipt(signedIn(), arReceiptFormOf(true)),
		"new ar receipt plain":       arReceiptFormPage(arReceiptFormOf(false)),
		"new ar receipt barred":      arReceiptFormPage(ArReceiptForm{Barred: true}),
		"new ar receipt invalid":     arReceiptFormPage(ArReceiptForm{Invalid: true}),
		"new ar receipt gone":        arReceiptFormPage(ArReceiptForm{Gone: true}),
		"new ar receipt unread":      arReceiptFormPage(ArReceiptForm{Refusal: &r}),
		"new ar receipt no customer": arReceiptFormPage(ArReceiptForm{Receipt: &unapplied}),
		"new ar receipt unknown":     arReceiptFormPage(ArReceiptForm{Receipt: &unapplied, Customer: "C9", CustomerError: i18n.ClearingPartnerUnknown}),
		"new ar receipt items refused": arReceiptFormPage(ArReceiptForm{Receipt: &unapplied, Customer: "C1",
			ItemsRefusal: &Refusal{ID: "arreceipt-items-refusal", Title: i18n.ArReceiptItemsRefused, Code: "x.y"}}),
		"ar credit":          arReceiptFormPage(arCreditForm(true)),
		"ar credit no items": arReceiptFormPage(arCreditForm(false)),
		"ArReceipt":          ArReceipt(signedIn(), arReceiptPageOf(true)),
		"ar receipt reset":   arReceiptDocument(arReceiptPageOf(false)),
	}
}

// arReceiptList is the list: a payment that holds and one reset, and a
// next page.
func arReceiptList() ArReceiptList {
	return ArReceiptList{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: "/receipts?page=t2", Unapplied: UnappliedArReceiptsPath,
		Rows: []ArReceiptRow{{Path: "/receipts/1", Number: "IP100000", Date: day, Company: "2000 Acme GmbH", Customer: PartyName{Number: "C4711", Name: "Northwind"}, Amount: Money{"40.00", "EUR"}},
			{Path: "/receipts/2", Number: "IP100001", Date: day, Amount: Money{"5.00", "EUR"}, Reset: true}}}
}

// arUnappliedRow is a receipt not yet applied, with its statement line
// and the way to apply it, or without either.
func arUnappliedRow(full bool) ArUnappliedRow {
	u := ArUnappliedRow{Entry: "/journal/entries/7", Number: "100000007", Date: day, Text: "Customer 4711", Account: "103000 Incoming", Bank: "MAIN",
		Amount: Money{"40.00", "EUR"}}
	if full {
		u.Statement, u.StatementRef, u.Line, u.Apply = "/bank/statements/1", "R1", 1, "/receipts/new?receipt=7"
	}
	return u
}

// arReceiptFormOf is the new payment's form with two items: refused, with
// what is wrong with it and a next page, or fresh without items.
func arReceiptFormOf(refused bool) ArReceiptForm {
	u := arUnappliedRow(true)
	f := ArReceiptForm{Action: NewArReceiptPath, Receipt: &u, Company: "c1", ReceiptID: "7", ReceiptDay: "2026-04-17", Customer: "C4711",
		CustomerName: "C4711 Northwind", CSRF: "c", Key: "k"}
	if refused {
		r := refusal()
		f.Refusal, f.DateError, f.ChooseError, f.Date, f.OnAccount, f.Page, f.More = &r, i18n.ArReceiptDateInvalid, i18n.ArReceiptChooseNeeded, "17 April", true, "t1",
			"/receipts/new?page=t2"
		f.Items = []ClearingChoice{{Value: "2026:e1:1", Item: OpenItemRow{Number: "100000001", Partner: "C4711 Northwind", Reference: "AR-1", Posting: day, Due: &day,
			Amount: Money{"40.00", "EUR"}, AmountLC: Money{"40.00", "EUR"}}, Chosen: true}, {Value: "2026:e2:1", Item: OpenItemRow{Number: "100000002"}}}
	}
	return f
}

// arCreditForm is the form applying a payment's credit on account, with
// an item or none to apply it to.
func arCreditForm(items bool) ArReceiptForm {
	f := ArReceiptForm{Action: "/receipts/1/apply", CSRF: "c", Key: "k", Credit: &ArReceiptCredit{Payment: "IP100000", Path: "/receipts/1", Customer: "C4711 Northwind",
		Amount: Money{"10.00", "EUR"}, Open: Money{"10.00", "EUR"}}}
	if items {
		f.Items = []ClearingChoice{{Value: "2026:e1:1", Item: OpenItemRow{Number: "100000001"}}}
	}
	return f
}

// arReceiptPageOf is a payment: one that holds with a credit on account
// open and its two actions, or one reset.
func arReceiptPageOf(held bool) ArReceiptPage {
	open := Money{"10.00", "EUR"}
	rp := ArReceiptPage{Number: "IP100000", Status: Label{Key: i18n.ArReceiptStatusApplied, Raw: "applied"}, Company: "2000 Acme GmbH", Customer: "C4711 Northwind",
		Date: day, Amount: Money{"50.00", "EUR"}, Difference: Money{"0.00", "EUR"}, CashDiscount: Money{"0.00", "EUR"}, OnAccount: &open,
		Receipt: "/journal/entries/7", ReceiptNumber: "100000007", ReceiptAccount: "103000 Incoming", Statement: "/bank/statements/1", StatementRef: "R1",
		StatementLine: 1, Clearing: "/journal/entries/9", ClearingNumber: "100000009",
		Items: []ArReceiptItem{{Number: "100000001", Entry: "/journal/entries/1", Customer: PartyName{Number: "C4711", Name: "Northwind"}, Reference: "AR-1", Amount: Money{"40.00", "EUR"},
			ItemAmount: Money{"40.00", "EUR"}}, {Number: "100000002", Entry: "/journal/entries/2", Amount: Money{"5.00", "EUR"}, ItemAmount: Money{"5.00", "EUR"},
			Application: 1}}}
	if held {
		r := refusal()
		rp.OnAccountOpen, rp.Apply, rp.Done, rp.Refusal = &open, "/receipts/1/apply", i18n.ArReceiptDoneApplied, &r
		rp.Reset = &ArReceiptResetForm{Action: "/receipts/1/reset", CSRF: "c", ETag: `"3"`, Key: "k", Reason: " ", ReasonError: i18n.ActionReasonNeeded}
		rp.Refund = &RefundOffer{Action: "/receipts/1/refund", CSRF: "c", ETag: `"3"`, Key: "k"}
		rp.Dispute = &ArReceiptDisputeForm{Action: "/receipts/1/dispute", CSRF: "c", Key: "k", Reason: " ", ReasonError: i18n.ActionReasonNeeded}
		return rp
	}
	rp.Status = Label{Key: i18n.ArReceiptStatusReset, Raw: "reset"}
	rp.ResetAt, rp.ResetReason, rp.ResetEntry = &day, "Wrong invoice", "/journal/entries/10"
	return rp
}

// TestArReceiptForms: the lane's three writes are real forms that post
// the CSRF token and an idempotency key and, on the reset, the payment's
// ETag as If-Match; the new payment's form keeps the receipt, the
// customer and the page and ticks the items chosen; the credit's form
// has neither the receipt nor the on-account box.
func TestArReceiptForms(t *testing.T) {
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"apply": {arReceiptForm(arReceiptFormOf(true)), NewArReceiptPath,
			"csrf_token idempotency_key page legal_entity_id receipt receipt_date customer date on_account item item"},
		"credit": {arReceiptForm(arCreditForm(true)), "/receipts/1/apply", "csrf_token idempotency_key page date item"},
		"reset":  {arReceiptResetForm(*arReceiptPageOf(true).Reset), "/receipts/1/reset", "csrf_token if_match idempotency_key comment"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
	got := plain(t, arReceiptDocument(arReceiptPageOf(true)))
	for _, want := range []string{"R1, line 1", "Still open on account 10.00 EUR", "Reset the payment"} {
		if !strings.Contains(got, want) {
			t.Errorf("the payment's page: got %q, want it to hold %q", got, want)
		}
	}
}
