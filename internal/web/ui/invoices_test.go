package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// invoiceComponents are the supplier invoices' screens (T73e, T73e2,
// T73e3) as the design system builds them, with the variants their
// branches need.
func invoiceComponents() map[string]templ.Component {
	r := refusal()
	supplier := Supplier{ID: "s1", Name: "Northwind", Number: "BP1"}
	issues := []Issue{{Label: Label{Key: i18n.MatchIssueQuantity}, Line: 1, Message: "m"}, {Label: Label{Raw: "new_issue"}, Message: "m"}}
	clean := invoicePage(true)
	clean.Match, clean.Edit, clean.DownPayments = &MatchView{When: day, By: Name{Text: "A"}, Config: 1, Clean: true}, "/invoices/1/edit", "/invoices/1/down-payments"
	clean.Refusal = &Refusal{Title: i18n.InvoiceRefusedTitle, Code: "payables.tax_mismatch", Tax: taxFigures(), Issues: issues}
	clean.Actions = []ActionForm{{Verb: ActReverse, Action: "/x", Text: "t", Date: "d", TextError: i18n.ActionReasonNeeded, DateError: i18n.ActionDateInvalid},
		{Verb: ActPost, Action: "/y"}, {Verb: ActMatch, Action: "/z"}}
	clean.Recs[0].Decide = &RecommendationForm{Action: "/x", ID: "r", Outcome: "accepted", OutcomeError: i18n.RecOutcomeNeeded, CommentError: i18n.DecideTooLong}
	clean.Recs[1].Outcome, clean.RecsWhy = Label{Key: i18n.RecAccepted}, i18n.RecNotYours
	whole := invoiceForm(true)
	whole.Items[0].Refused, whole.Items[0].From = []FieldRefusal{{Reason: "unbalanced"}, {Field: ItemFieldLabel("tax_code"), Reason: "unknown"}}, 0
	return map[string]templ.Component{
		"Invoices":          Invoices(signedIn(), invoiceList()),
		"queue invalid":     invoicesPage(InvoiceList{Invalid: true}),
		"queue refused":     invoicesPage(InvoiceList{Refusal: &Refusal{Title: i18n.InvoicesRefusedTitle, Code: "x.y", Fallback: "No"}}),
		"queue empty":       invoicesPage(InvoiceList{Filters: InvoiceFilters{From: "x", FromError: i18n.FilterDateInvalid}}),
		"queue last page":   invoicesPage(InvoiceList{Rows: []InvoiceRow{invoiceRow(false)}}),
		"queue of supplier": invoicesPage(InvoiceList{Filters: InvoiceFilters{Supplier: supplier, SupplierClear: "/invoices"}, Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}}),
		"queue plain row":   invoicesTable(InvoiceList{Rows: []InvoiceRow{{Path: "/invoices/2", Number: "SI2", Kind: Label{Raw: "invoice"}, Status: Label{Raw: "new"}}}}),
		"invoice statuses": templ.Join(invoiceStatus(Label{Key: i18n.InvoiceStatusPosted}), invoiceStatus(Label{Key: i18n.InvoiceStatusParked}),
			invoiceStatus(Label{Key: i18n.InvoiceStatusCancelled})),
		"Invoice":            Invoice(signedIn(), invoicePage(true)),
		"invoice plain":      invoiceDocument(invoicePage(false)),
		"invoice clean":      invoiceDocument(clean),
		"invoice with tax":   invoiceDocument(InvoicePage{Tax: taxFigures(), Why: i18n.ActionsNone}),
		"match refused":      invoiceDocument(InvoicePage{HasOrder: true, MatchError: &Refusal{ID: "m", Title: i18n.MatchTitle, Code: "x.y"}, Why: i18n.ActionsNone}),
		"match none":         invoiceDocument(InvoicePage{HasOrder: true, RecsShown: true, Why: i18n.ActionsNone}),
		"recs refused":       invoiceDocument(InvoicePage{RecsShown: true, RecsError: &Refusal{ID: "r", Title: i18n.RecsRefusedTitle, Code: "x.y"}, Why: i18n.ActionsNone}),
		"OrderPage":          OrderPage(signedIn(), orderView(false)),
		"order page refused": OrderPage(shell(), orderView(true)),
		"OrderSection":       OrderSection(orderView(false)),
		"order bare": OrderSection(OrderView{Header: OrderHeader{Number: "PO1"},
			Items: []OrderItemView{{No: 2, Ordered: "1", Received: "0", Unit: "EA", Price: Money{Amount: "1.00", Currency: "EUR"}, TaxCode: "V1"}}}),
		"InvoiceRefused":     InvoiceRefused(shell(), i18n.DocumentTitle, "/invoices/1", r),
		"InvoiceEdit":        InvoiceEdit(signedIn(), invoiceForm(true)),
		"invoice edit plain": invoiceEditPage(invoiceForm(false)),
		"invoice edit whole": invoiceEditPage(whole),
		"InvoiceItemsSwap":   InvoiceItemsSwap(invoiceForm(true)),
		"lines full":         invoiceButtons(InvoiceForm{Items: make([]ItemInput, MaxFormLines)}),
	}
}

// TestInvoiceForms: every form of the invoice's screens posts the CSRF
// token, the invoice's ETag as If-Match and its own idempotency key; the
// change form sends the values it was opened with beside them; and what
// htmx swaps keeps its targets.
func TestInvoiceForms(t *testing.T) {
	sent := []string{`name="csrf_token" type="hidden" value="c"`, `name="if_match" type="hidden" value="&#34;1&#34;"`, `name="idempotency_key" type="hidden" value="k"`}
	form := invoiceForm(true)
	form.CSRF, form.ETag, form.Key, form.Was = "c", `"1"`, "k", map[string]string{FieldGross: "1.00"}
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"an action": {invoiceActionForm(ActionForm{Verb: ActHold, Action: "/invoices/1/hold", CSRF: "c", ETag: `"1"`, Key: "k"}, true),
			append([]string{`action="/invoices/1/hold"`, `name="comment"`, `erp-btn--danger`}, sent...)},
		"the first action that goes on": {invoiceActionForm(ActionForm{Verb: ActPost, Action: "/invoices/1/post", CSRF: "c", ETag: `"1"`, Key: "k"}, true),
			append([]string{`name="date"`, `type="date"`, `erp-btn--primary`}, sent...)},
		"a decision": {invoiceRecForm(RecommendationForm{Action: "/x", ID: "rec-1", CSRF: "c", ETag: `"1"`, Key: "k", Outcome: "ignored"}),
			append([]string{`id="rec-1-0"`, `<input type="radio" checked id="rec-1-2" name="outcome" translate="no" value="ignored">`, `id="rec-1-comment"`, `name="comment"`}, sent...)},
		"the change": {invoiceEditPage(form), append([]string{`action="/invoices/1/edit"`, `name="was_gross_amount" type="hidden" value="1.00"`, `name="was_item_quantity" type="hidden" value="1"`,
			`name="item_from" type="hidden" value="1"`, `name="item_remove" translate="no" type="checkbox" value="1"`, `hx-target="#invoice-items"`, `id="invoice-items"`, `id="invoice-buttons"`,
			`name="op" type="submit" value="send"`, `name="op" type="submit" value="add"`, `list="item-1-item_account-list"`, `<datalist translate="no" id="item-1-item_account-list">`, ` autofocus`,
			`name="gross_amount"`, `aria-invalid="true"`}, sent...)},
		"the lines alone": {InvoiceItemsSwap(form), []string{`id="invoice-items"`, `hx-swap-oob="innerHTML:#invoice-buttons"`, `id="invoice-send-button"`}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("got %s, want it to hold %s", got, want)
				}
			}
		})
	}
	if got := markup(t, invoiceActionForm(ActionForm{Verb: ActPost, Action: "/x"}, false)); strings.Contains(got, "erp-btn--primary") {
		t.Errorf("got %s, want one primary button on the page: the first action's", got)
	}
}

// TestInvoicePrimaryButton: the invoice's page has one primary button,
// the first action that takes the invoice on, whatever stops it before.
func TestInvoicePrimaryButton(t *testing.T) {
	ip := InvoicePage{Actions: []ActionForm{{Verb: ActHold, Action: "/h"}, {Verb: ActMatch, Action: "/m"}, {Verb: ActPost, Action: "/p"}}}
	got := markup(t, invoiceActions(ip))
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want 1 in %s", n, got)
	}
	if !strings.Contains(got, `action="/m"`) || strings.Index(got, "erp-btn--primary") < strings.Index(got, `action="/m"`) ||
		strings.Index(got, "erp-btn--primary") > strings.Index(got, `action="/p"`) {
		t.Errorf("got %s, want the match's button primary", got)
	}
}

// TestInvoiceData: what comes from outside the catalog (a reference, a
// supplier's name, an agent's text) is escaped, never translated and
// inert to htmx; an amount keeps every digit the API gave.
func TestInvoiceData(t *testing.T) {
	row := invoiceRow(true)
	row.Reference, row.Supplier.Name, row.Gross = `<a hx-get="/x">INV</a>`, "<b>N</b>", Money{Amount: "1234567.80", Currency: "EUR"}
	got := markup(t, invoicesTable(InvoiceList{Rows: []InvoiceRow{row}}))
	for _, want := range []string{`<bdi class="erp-data" translate="no" hx-disable>&lt;a hx-get=&#34;/x&#34;&gt;INV&lt;/a&gt;</bdi>`, `<bdi class="erp-data" translate="no" hx-disable>&lt;b&gt;N&lt;/b&gt;</bdi></a><small class="erp-sub"><bdi class="erp-code" translate="no">BP1</bdi></small>`,
		`href="/invoices?supplier_id=s1"`, "1,234,567.80", `<small>EUR</small>`} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, want it to hold %s", got, want)
		}
	}
	for path, want := range map[string]string{"": `<bdi class="erp-data" translate="no" hx-disable>&lt;b&gt;N&lt;/b&gt;</bdi><small class="erp-sub"><bdi class="erp-code" translate="no">BP1</bdi></small></dd>`,
		"/suppliers/s1": `href="/suppliers/s1"`} {
		h := invoicePage(true).Header
		h.Supplier.Name, h.Supplier.Path = "<b>N</b>", path
		if got := markup(t, invoiceFacts(h)); !strings.Contains(got, want) || strings.Contains(got, "<b>N</b>") {
			t.Errorf("the supplier with page %q: got %s, want it to hold %s and the name as inert data", path, got, want)
		}
	}
	rec := recommendation(false)
	rec.Content = `<script>x</script>`
	if got := markup(t, invoiceRec(rec)); !strings.Contains(got, `<bdi class="erp-data" translate="no" hx-disable>&lt;script&gt;x&lt;/script&gt;</bdi>`) {
		t.Errorf("got %s, want the agent's text as inert data", got)
	}
}
