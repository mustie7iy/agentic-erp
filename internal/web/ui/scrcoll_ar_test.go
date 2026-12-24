package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// scrcollArComponents are lane scrcoll's receivables screens in the
// states their branches need: the documents' lists and pages, their
// request forms, and the decisions it added to the customer document's
// and the incoming payment's pages.
func scrcollArComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{}
	for _, kind := range []string{ArDownPayments, ArReliefs} {
		out["ArDocs "+kind] = ArDocs(signedIn(), arDocListOf(kind))
		out["ArDocs refused "+kind] = ArDocs(signedIn(), ArDocList{Kind: kind, Refusal: &r})
		out["ArDocs invalid "+kind] = ArDocs(signedIn(), ArDocList{Kind: kind, Invalid: true})
		out["ArDoc "+kind] = ArDoc(signedIn(), arDocPageOf(kind, true))
		out["ArDoc bare "+kind] = ArDoc(signedIn(), arDocPageOf(kind, false))
	}
	for _, raw := range []string{"received", "cleared", "cancelled"} {
		dp := arDocPageOf(ArDownPayments, true)
		dp.Status = &Label{Raw: raw}
		out["ArDoc "+raw] = ArDoc(signedIn(), dp)
	}
	for _, kind := range []string{CollDownPayments, CollRefunds, CollRequestRefund} {
		for name, f := range collFormsOf(kind) {
			out["NewCollRecord "+kind+" "+name] = NewCollRecord(signedIn(), f)
		}
	}
	ip := arInvoicePage(true)
	ip.Edit, ip.Reliefs = "/customer-invoices/1/edit", "/bad-debt-reliefs?customer_invoice_id=1"
	ip.More = []ArAction{arActionOf("ar-bad-debt-relief", false)}
	out["ArInvoice more"] = ArInvoice(signedIn(), ip)
	f := arInvoiceForm(true)
	f.Edit = &ArInvoiceDraft{Number: "D-1", ETag: `"3"`, Company: "c1", CompanyName: "Acme GmbH", Kind: Label{Key: i18n.ArInvoiceKindInvoice}}
	f.Companies = []Option{{"c1", "Acme", true}}
	out["NewArInvoice draft"] = NewArInvoice(signedIn(), f)
	rp := arReceiptPageOf(true)
	rp.Applications = []ArReceiptApplication{{No: 1, Date: collDay, Amount: Money{"10.00", "EUR"}, OnAccount: Money{"5.00", "EUR"}, EntryNumber: "1400001",
		Entry: "/journal/1", Reset: true}, {No: 2, Date: collDay, Amount: Money{"5.00", "EUR"}, OnAccount: Money{"0.00", "EUR"}, EntryNumber: "1400002"}}
	undo := arActionOf("arreceipt-undo", true)
	rp.Undo = &undo
	out["ArReceipt undo"] = ArReceipt(signedIn(), rp)
	out["CustomerRefunds forms"] = CustomerRefunds(signedIn(), CustomerRefundList{New: CollNewPath(CollRefunds, nil),
		RequestRefund: CollNewPath(CollRequestRefund, nil)})
	return out
}

// arDocListOf is a page of the kind's documents with a next page, linked
// to the area's other lists.
func arDocListOf(kind string) ArDocList {
	amount := Money{"100.00", "EUR"}
	return ArDocList{Kind: kind, Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/x", Current: true}}, Companies: []Option{{"c1", "Acme", true}},
		Hidden: []ds.Hidden{ArHidden(FieldArInvoiceID, "i1")}, New: CollNewPath(kind, nil),
		Links: []ArLink{{Kind: ArRefunds}, {Kind: ArReliefs}},
		Rows: []ArDocRow{{Path: "/x/1", Cells: []ArCell{{Code: "200001", Href: "/x/1"}, {Party: &PartyName{"BP1", "Southwind"}}, {Date: &collDay},
			{Status: &Label{Key: i18n.CollRecActive, Raw: "requested"}}, {Money: &amount}, {Text: "note"}, {}}}},
		More: "/x?page=2"}
}

// arDocPageOf is a document's page, with its status, lines and decisions,
// or bare.
func arDocPageOf(kind string, full bool) ArDocPage {
	dp := ArDocPage{Kind: kind, Number: "200001", Company: "2000", CompanyName: "Acme GmbH", Customer: PartyName{"BP1", "Southwind"},
		Amount: Money{"100.00", "EUR"}, Facts: []ArFact{{Label: i18n.ArDocDueDate, Cell: ArCell{Date: &collDay}}}}
	if !full {
		r := refusal()
		dp.Refusal = &r
		return dp
	}
	dp.Status = &Label{Raw: "requested"}
	dp.CustomerTo, dp.Done = "/customers/1", i18n.CollRecDoneRecorded
	dp.Lines = &ArLines{Caption: i18n.LinesTitle, Columns: []i18n.Key{i18n.ArDocNumber, i18n.ArDocAmount},
		Rows: [][]ArCell{{{Code: "1"}, {Money: &dp.Amount}}}}
	dp.Actions = []ArAction{arActionOf("ar-receive", false), arActionOf("ar-cancel", true)}
	dp.Actions[0].Primary = true
	return dp
}

// arActionOf is a decision with a choice, a text and an amount.
func arActionOf(id string, danger bool) ArAction {
	return ArAction{ID: id, Action: "/x/1/" + id, CSRF: "c", ETag: `"2"`, Key: "k", Title: i18n.ArDocUndoTitle, Help: i18n.ArDocUndoHint,
		Button: i18n.ArDocUndoButton, Danger: danger, Currency: "EUR", Fields: []ArField{
			{Kind: ds.SelectField, Name: "receipt", Label: i18n.ArDocWriteOff, Options: []Option{{"o1", "Receipt 1", false}}, Value: "o1"},
			{Kind: ds.TextField, Name: "reason", Label: i18n.ArDocReference, Help: i18n.ArDocPaymentMethodHint, Error: i18n.CollRecTooLong},
			{Kind: ds.TextField, Name: "amount", Label: i18n.ArDocAmount, Unit: "EUR", Optional: true}}}
}

// TestScrcollArViews: the receivables screens say what they hold and post
// where they should.
func TestScrcollArViews(t *testing.T) {
	ctx := locale(t)
	c := scrcollArComponents()
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"down payments": {c["ArDocs down-payments"], []string{"Customer down payments", `href="/customer-down-payments/new"`, `name="customer_invoice_id"`,
			`href="/customer-refunds"`, `href="/bad-debt-reliefs"`, "100.00", "200001"}},
		"reliefs":  {c["ArDocs reliefs"], []string{"Bad debt reliefs"}},
		"document": {c["ArDoc down-payments"], []string{`action="/x/1/ar-receive"`, `name="if_match"`, `name="currency" type="hidden" value="EUR"`, "This is too long."}},
		"refusal":  {c["ArDoc bare reliefs"], []string{"200001"}},
		"invoice":  {c["ArInvoice more"], []string{`href="/customer-invoices/1/edit"`, `href="/bad-debt-reliefs?customer_invoice_id=1"`, `action="/x/1/ar-bad-debt-relief"`}},
		"draft": {c["NewArInvoice draft"], []string{"Change the draft", "D-1", `name="if_match" type="hidden" value="&#34;3&#34;"`, `name="legal_entity_id" type="hidden" value="c1"`,
			"Acme GmbH"}},
		"receipt":        {c["ArReceipt undo"], []string{"Applications of the credit on account", "In force", "1400002", `action="/x/1/arreceipt-undo"`}},
		"request form":   {c["NewCollRecord request-refund fresh"], []string{`href="/customer-refunds"`}},
		"refunds' forms": {c["CustomerRefunds forms"], []string{`href="/customer-refunds/new"`, `href="/credit-memo-refunds/new"`}},
	} {
		var b strings.Builder
		if err := tc.c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}
