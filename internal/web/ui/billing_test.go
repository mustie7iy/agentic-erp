package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// billingComponents are the lane billing's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func billingComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"BillingDocuments":   BillingDocuments(signedIn(), billingList(true)),
		"billing plain":      billingListPage(billingList(false)),
		"billing invalid":    billingListPage(BillingList{Invalid: true}),
		"billing refused":    billingListPage(BillingList{Refusal: &r}),
		"billing unknown":    labelTag(Label{Raw: "reversed"}, billingTone(Label{Raw: "reversed"})),
		"BillingDocument":    BillingDocument(signedIn(), billingPage(true)),
		"billing doc plain":  billingDocumentPage(billingPage(false)),
		"billing not yours":  billingActions(BillingPage{Why: i18n.BillingNotYours}),
		"NewBilling":         NewBilling(signedIn(), billingForm(true)),
		"billing form plain": billingFormPage(billingForm(false)),
		"billing barred":     billingFormPage(BillingForm{Barred: true}),
		"billing no order":   billingFormPage(BillingForm{NoOrder: true}),
		"billing invalid id": billingFormPage(BillingForm{Invalid: true}),
	}
}

// billingList is the list: everything, or a page of one document.
func billingList(full bool) BillingList {
	row := BillingRow{Path: "/billing/1", Number: "BD1", Company: "2000 Acme GmbH", Customer: PartyName{Number: "BP7", Name: "Northwind"}, Order: "SO1", Date: day,
		Amount: Money{Amount: "1500.00", Currency: "EUR"}, Status: Label{Key: i18n.BillingStatusCreated}}
	if !full {
		return BillingList{Rows: []BillingRow{row}}
	}
	posted := row
	posted.Status, posted.Invoice = Label{Key: i18n.BillingStatusPosted}, "CI1"
	return BillingList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: BillingPath, Current: true}}, Order: "/sales-orders/1",
		Filters: BillingFilters{Status: "posted", Order: "1", Number: "BD1", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}},
		Rows:    []BillingRow{row, posted}, More: "/billing?page=t"}
}

// billingPage is a document: posted and cancelled with everything linked
// and both forms holding errors, or created with nothing linked.
func billingPage(full bool) BillingPage {
	item := BillingItem{No: 1, OrderItem: 1, Description: "Bracket", Quantity: "2.5", Unit: "KG", UnitPrice: Money{Amount: "10.01", Currency: "EUR"},
		PriceUnit: 1, Amount: Money{Amount: "25.03", Currency: "EUR"}, Credited: Money{Amount: "0.00", Currency: "EUR"}, Account: "400000 Revenue"}
	bp := BillingPage{ID: "1", Number: "BD1", Company: "2000 Acme GmbH", Customer: "BP7 Northwind", Order: "SO1", PaymentTerm: "NT30", Date: day,
		Amount: Money{Amount: "25.03", Currency: "EUR"}, Status: Label{Key: i18n.BillingStatusCreated}, Items: []BillingItem{item},
		Next: i18n.BillingNextCreated}
	if !full {
		return bp
	}
	taxed := item
	taxed.No, taxed.Key, taxed.TaxCode, taxed.Jurisdiction = 2, "BRACKET-M8", "S5", "DU"
	untaxed := item
	untaxed.No, untaxed.TaxCode = 3, "A1"
	r := refusal()
	bp.Items = append(bp.Items, taxed, untaxed)
	bp.Status, bp.Posting, bp.Invoice, bp.EntryNumber, bp.EntryYear = Label{Key: i18n.BillingStatusPosted}, &day, "CI1", "1800000001", 2026
	bp.Cancellation = &BillingCancellationView{Number: "BD2", Reason: "Wrong price", Date: day, By: Name{Text: "Carla"}, CreditMemo: "/customer-invoices/2",
		CreditEntry: "/journal/entries/2"}
	bp.Links = BillingLinks{Order: "/sales-orders/1", Customer: "/customers/1", Invoice: "/customer-invoices/1", Entry: "/journal/entries/1",
		CreditMemo: "/customer-invoices/2", CreditEntry: "/journal/entries/2", Audit: "/audit?object=1"}
	bp.Done, bp.Refusal = i18n.BillingDonePosted, &r
	bp.Post = &BillingAction{Action: "/billing/1/post", CSRF: "c", ETag: `"3"`, Key: "k", Date: "2026-13-01", DateError: i18n.ActionDateInvalid}
	bp.Cancel = &BillingAction{Action: "/billing/1/cancel", CSRF: "c", ETag: `"3"`, Key: "k", TextError: i18n.ActionReasonNeeded, Posted: true}
	return bp
}

// billingForm is the form: with the order read, a date refused and the
// order's own refusal, or with neither.
func billingForm(full bool) BillingForm {
	f := BillingForm{OrderID: "1", CSRF: "c", Key: "k"}
	if !full {
		return f
	}
	r := refusal()
	f.Order = &BillingOrderView{Number: "SO1", Customer: "BP7 Northwind", Company: "2000 Acme GmbH", Path: "/sales-orders/1", Date: day,
		Amount: Money{Amount: "25.03", Currency: "EUR"}, Items: []BillingOrderItem{{No: 1, Description: "Bracket", Unit: "KG", Ordered: "5", Delivered: "2.5", Billed: "0"}}}
	f.Date, f.DateError, f.Refusal, f.OrderRefusal = "2026-13-01", i18n.ActionDateInvalid, &r, &r
	return f
}

// TestBillingForms: each form posts what its operation needs: the CSRF
// token first, the document's ETag as If-Match and the form's own
// idempotency key, the order a new document bills, and the fields the
// person fills.
func TestBillingForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	a := BillingAction{Action: "/billing/1/x", CSRF: "c", ETag: `"3"`, Key: "k"}
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"post":   {billingPostForm(a), decide + " date", "billing-post-button"},
		"cancel": {billingCancelForm(a), decide + " comment date", "billing-cancel-button"},
		"bill":   {billingFormPage(BillingForm{OrderID: "1", CSRF: "c", Key: "k"}), "csrf_token idempotency_key order date", "billing-submit"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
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
			if got, has := values[BillingOrder]; has && got != "1" {
				t.Errorf("order: got %q, want the order billed", got)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestBillingDocumentShows: a document's page has one primary button, the
// posting's, and the cancellation is the dangerous kind saying what it
// posts; it leads to its order, customer, invoice, entries and credit memo;
// a cancellation's reason and an item's description are data.
func TestBillingDocumentShows(t *testing.T) {
	got := markup(t, billingDocumentPage(billingPage(true)))
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want 1", n)
	}
	for _, want := range []string{`id="billing-post-button"`, "erp-btn--danger", `href="/sales-orders/1"`, `href="/customers/1"`, `href="/customer-invoices/1"`,
		`href="/journal/entries/1"`, `href="/customer-invoices/2"`, `href="/journal/entries/2"`,
		`<bdi class="erp-data" translate="no" hx-disable>Wrong price</bdi>`, `<bdi class="erp-data" translate="no" hx-disable>Bracket</bdi>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the document's page: got no %q in %s", want, got)
		}
	}
	plain := markup(t, billingDocumentPage(billingPage(false)))
	if strings.Contains(plain, "<form") || strings.Contains(plain, `href="/sales-orders/`) {
		t.Errorf("a document without forms or links: got %s", plain)
	}
}

// TestBillingTones: a posted document is a success, a created one
// information, a cancelled one or one the workspace does not know
// neutral.
func TestBillingTones(t *testing.T) {
	for k, want := range map[i18n.Key]string{i18n.BillingStatusPosted: ds.Success, i18n.BillingStatusCreated: ds.Info,
		i18n.BillingStatusCancelled: ds.Neutral, "": ds.Neutral} {
		if got := billingTone(Label{Key: k}); got != want {
			t.Errorf("%q: got %q, want %q", k, got, want)
		}
	}
}
