package ui

import (
	"maps"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// arInvoiceComponents are the lane arinvoices's screens and their parts, with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func arInvoiceComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"ArInvoices":            ArInvoices(signedIn(), arInvoiceList(true)),
		"arinvoices plain":      arInvoicesPage(arInvoiceList(false)),
		"arinvoices invalid":    arInvoicesPage(ArInvoiceList{Invalid: true}),
		"arinvoices refused":    arInvoicesPage(ArInvoiceList{Refusal: &r}),
		"arinvoice unknown":     arInvoiceStatus(Label{Raw: "frozen"}),
		"ArInvoice":             ArInvoice(signedIn(), arInvoicePage(true)),
		"arinvoice plain":       arInvoiceDocument(arInvoicePage(false)),
		"arinvoice centers":     ds.Card{Body: ds.Group(arInvoiceCenters(ArInvoiceItem{CostCenter: "CC1"}), arInvoiceCenters(ArInvoiceItem{ProfitCenter: "PC1"}))},
		"einvoice refused":      ds.Group(arEInvoicePanel(ArEInvoicePanel{Refusal: &r})...),
		"einvoice none":         ds.Group(arEInvoicePanel(arEInvoiceNone())...),
		"einvoice statuses":     ds.Group(arEInvoiceStatus(Label{Key: i18n.ArInvoiceEInvoiceInvalid}), arEInvoiceStatus(Label{Raw: "odd"})),
		"send tones":            ds.Group(labelTag(Label{Key: i18n.ArInvoiceSendStatusFailed}, arSendTone(Label{Key: i18n.ArInvoiceSendStatusFailed}))),
		"send tone queued":      labelTag(Label{Raw: "queued"}, arSendTone(Label{Raw: "queued"})),
		"send unstarted":        arEInvoiceTransmission(ArEInvoiceTransmission{Status: Label{Raw: "queued"}}),
		"NewArInvoice":          NewArInvoice(signedIn(), arInvoiceForm(true)),
		"arinvoice form plain":  arInvoiceFormPage(arInvoiceForm(false)),
		"arinvoice form barred": arInvoiceFormPage(ArInvoiceForm{Barred: true}),
		"arinvoice no company":  arInvoiceFormPage(ArInvoiceForm{Refusal: &r}),
	}
	maps.Copy(out, arInvoicePickComponents()) // with their pick lists
	return out
}

// arInvoiceList is the list: everything, or a page of one draft.
func arInvoiceList(full bool) ArInvoiceList {
	draft := ArInvoiceRow{Path: "/customer-invoices/1", Number: "CI100001", Kind: Label{Key: i18n.ArInvoiceKindInvoice}, Status: Label{Key: i18n.ArInvoiceStatusDraft},
		Customer: PartyName{Number: "BP1", Name: "Northwind"}, Company: "Acme", Date: day, Gross: Money{Amount: "1050.00", Currency: "EUR"}}
	if !full {
		return ArInvoiceList{Rows: []ArInvoiceRow{draft}}
	}
	posted := draft
	posted.Status, posted.Kind, posted.Due = Label{Key: i18n.ArInvoiceStatusPosted}, Label{Raw: "odd_memo"}, &day
	return ArInvoiceList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: ArInvoicesPath, Current: true}}, New: NewArInvoicePath,
		Kinds:   []EnumValue{{Value: "invoice", Label: i18n.ArInvoiceKindInvoice}},
		Filters: ArInvoiceFilters{Kind: "invoice", Number: "CI1", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}},
		Rows:    []ArInvoiceRow{draft, posted}, More: "/customer-invoices?page=t"}
}

// arInvoicePage is a document: a posted credit memo with everything and
// its e-invoice sent and failed, or a draft with its posting.
func arInvoicePage(full bool) ArInvoicePage {
	ip := ArInvoicePage{Number: "CI100001", Kind: Label{Key: i18n.ArInvoiceKindInvoice}, Status: Label{Key: i18n.ArInvoiceStatusDraft}, Company: "Acme",
		Customer: "BP1 Northwind", Date: day, Net: Money{"1000.00", "EUR"}, Tax: Money{"50.00", "EUR"}, Gross: Money{"1050.00", "EUR"},
		Items: []ArInvoiceItem{{No: 1, Description: "Consulting", Account: "400000 Revenue", Net: Money{"1000.00", "EUR"}, Tax: Money{"50.00", "EUR"},
			Gross: Money{"1050.00", "EUR"}}},
		Post: &ArInvoicePostForm{Action: "/customer-invoices/1/post", CSRF: "c", ETag: `"1"`, Key: "k", Date: "x", DateError: i18n.ActionDateInvalid}}
	if !full {
		return ip
	}
	r := refusal()
	ip.Kind, ip.Status, ip.Post = Label{Key: i18n.ArInvoiceKindCredit}, Label{Key: i18n.ArInvoiceStatusReversed}, nil
	ip.Posting, ip.Due, ip.Term, ip.Reference, ip.ReferencePath, ip.Source = &day, &day, "NT30", "CI1", "/customer-invoices/2", "BD1"
	ip.Entry, ip.EntryPath, ip.Reversal, ip.ReversalPath, ip.ReversalDate, ip.ReversalReason = "1", "/journal/entries/1", "2", "/journal/entries/2", &day, "Twice"
	ip.Items[0].TaxCode, ip.Items[0].Region, ip.Items[0].CostCenter, ip.Items[0].ProfitCenter = "S5", "AE-DU", "CC1", "PC1"
	ip.Memos, ip.NewMemo, ip.CustomerPath, ip.Statement, ip.Audit = "/customer-invoices?x=1", "/customer-invoices/new?x=1", "/customers/1", "/receivables/statement", "/audit"
	ip.Done, ip.Refusal = i18n.ArInvoiceDoneSent, &r
	ip.Refund = &RefundOffer{Action: "/customer-invoices/1/refund", CSRF: "c", ETag: `"1"`, Key: "k"}
	ip.Reverse = &ArInvoiceReverseForm{Action: "/customer-invoices/1/reverse", CSRF: "c", ETag: `"1"`, Key: "k", Reason: "x", ReasonError: i18n.ActionReasonNeeded,
		DateError: i18n.ActionDateInvalid}
	ip.EInvoice = &ArEInvoicePanel{Doc: arEInvoice(), Download: "/customer-invoices/1/e-invoice/content", Why: i18n.ArInvoiceSendNoConnector,
		Send: &ArEInvoiceSendForm{Action: "/customer-invoices/1/e-invoice/send", CSRF: "c", ETag: `"1"`, Key: "k", EInvoice: "e",
			Connectors: []Option{{Value: "c1", Text: "Evatra", Selected: true}}, BusinessTypes: []EnumValue{{Value: "B2B", Label: i18n.ArInvoiceBusinessB2B}},
			BusinessType: "B2B", ConnectorError: i18n.ArInvoiceConnectorNeeded, TypeError: i18n.ArInvoiceBusinessTypeNeeded, Again: true}}
	return ip
}

// arEInvoice is a credit note's e-invoice with a problem and a failed
// submission.
func arEInvoice() *ArEInvoice {
	return &ArEInvoice{Status: Label{Key: i18n.ArInvoiceEInvoiceValid}, Kind: Label{Key: i18n.ArInvoiceEInvoiceKindNote}, TypeCode: "381",
		Spec: "urn:peppol:pint:billing-1@ae-1", Issue: day, Rendered: day, Net: Money{"1000.00", "AED"}, Tax: Money{"50.00", "AED"},
		Gross: Money{"1050.00", "AED"}, Reference: "CI1", ReasonCode: "VD", ReasonText: "Volume", Problems: []ArEInvoiceProblem{{Rule: "r", Term: "IBT-031", Message: "m"}},
		Transmission: &ArEInvoiceTransmission{Status: Label{Key: i18n.ArInvoiceSendStatusCompleted}, Outcome: &Label{Key: i18n.ArInvoiceOutcomeRejected},
			Connector: "Evatra", BusinessType: "B2B", ProviderStatus: "COMPLETED", Tracking: "t1", ProblemCode: "einvoicing.provider_failed", ProblemDetail: "d",
			DeliveryStatus: "REJECTION", TaxDataStatus: "TDD_FAILED", Attempts: 2, Submitted: &day, Completed: &day}}
}

// arEInvoiceNone is a credit memo's panel with no e-invoice yet and its
// render refused for what was typed.
func arEInvoiceNone() ArEInvoicePanel {
	return ArEInvoicePanel{Render: &ArEInvoiceRenderForm{Action: "/customer-invoices/1/e-invoice", CSRF: "c", Key: "k", CreditNote: true, Again: true,
		Code: "?", CodeError: i18n.ArInvoiceReasonCodeInvalid, TextError: i18n.ArInvoiceReasonTextNeeded}}
}

// arInvoiceForm is the form: with errors everywhere, or plain.
func arInvoiceForm(full bool) ArInvoiceForm {
	f := ArInvoiceForm{Action: NewArInvoicePath, CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}},
		Kinds: []EnumValue{{Value: "invoice", Label: i18n.ArInvoiceKindInvoice}}, Kind: "invoice", Lines: []ArInvoiceLine{{No: 1}}}
	if !full {
		return f
	}
	r := refusal()
	f.Customer, f.Reference, f.Date, f.Currency, f.Term, f.CanAdd, f.Refusal = "BP1", "CI1", "2026-10-22", "EUR", "NT30", true, &r
	f.Errors = map[string]i18n.Key{FieldArInvoiceCustomerNumber: i18n.CustomerTypedUnknown, FieldCompany: i18n.ArInvoiceCompanyNeeded}
	f.LinesError, f.Accounts = i18n.ArInvoiceLinesNeeded, []Option{{Value: "400000", Text: "400000 Revenue"}}
	f.Lines = []ArInvoiceLine{{No: 1, Description: "Consulting", Account: "4", Amount: "x", TaxCode: "S5", Jurisdiction: "AE-DU",
		Errors: map[string]i18n.Key{FieldLineAmount: i18n.EntryAmountInvalid}, Refused: []string{"no"}}}
	return f
}

// TestArInvoiceViews: the list links each document and offers a new one
// as the page's primary action; the document shows the API's totals, its
// reversal as a danger action with its required reason, its e-invoice's
// problems, submission and download; the form keeps what was typed with
// each field's error and a line's refusal under it.
func TestArInvoiceViews(t *testing.T) {
	ctx := locale(t)
	text := func(c templ.Component) string {
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	list := text(arInvoicesPage(arInvoiceList(true)))
	for _, want := range []string{`href="/customer-invoices/1"`, `href="/customer-invoices/new"`, "CI100001", "odd_memo", `name="kind"`} {
		if !strings.Contains(list, want) {
			t.Errorf("the list: got no %q", want)
		}
	}
	doc := text(arInvoiceDocument(arInvoicePage(true)))
	for _, want := range []string{`action="/customer-invoices/1/reverse"`, `name="if_match"`, "erp-btn--danger", "IBT-031", "TDD_FAILED", "REJECTION",
		`href="/customer-invoices/1/e-invoice/content"`, `action="/customer-invoices/1/e-invoice/send"`, `name="e_invoice_id"`, "1,050.00"} {
		if !strings.Contains(doc, want) {
			t.Errorf("the document: got no %q", want)
		}
	}
	form := text(arInvoiceFormPage(arInvoiceForm(true)))
	for _, want := range []string{`action="/customer-invoices/new"`, `value="BP1"`, `list="arinvoice-accounts"`, `name="idempotency_key"`, "no"} {
		if !strings.Contains(form, want) {
			t.Errorf("the form: got no %q", want)
		}
	}
	if barred := text(arInvoiceFormPage(ArInvoiceForm{Barred: true})); strings.Contains(barred, "<form") && strings.Contains(barred, `action="/customer-invoices/new"`) {
		t.Error("a person who may not enter: got the form, want a notice alone")
	}
}
