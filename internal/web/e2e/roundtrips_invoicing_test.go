package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of sales's invoicing forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16: the form ledger): a delivered order billed, its
// billing document posted and cancelled; a customer invoice entered
// without an order, a draft posted and a credit memo reversed. Each form
// is filled in as its page draws it, sent wrong once and then right, its
// result read on the list, on the detail page and through the API.

// billingHeld is the billing document as the API holds it: its number,
// status and order, its dates, its customer invoice's number and its
// cancellation's reason and date.
func billingHeld(t *testing.T, s billing, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/billing-documents/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	net, _ := body["net_amount"].(map[string]any)
	c, _ := body["cancellation"].(map[string]any) // a document not cancelled holds none
	return fmt.Sprintf("%v %v %v billed %v posted %v net %v invoice %v cancelled %v on %v", body["document_number"], body["status"], body["sales_order_number"],
		body["billing_date"], body["posting_date"], net["amount"], body["customer_invoice_number"], c["reason"], c["cancellation_date"])
}

// TestRoundTripsOfBilling: the delivered order billed (refused first for
// a billing date that is none), the new document posted on a date
// (refused the same way) and then cancelled with its reason (refused
// without one).
func TestRoundTripsOfBilling(t *testing.T) {
	endToEnd(t)
	s := newBilling(t)
	v := visiting(t, s.stack)
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/billing-documents?sales_order_id="+s.delivered.String()) {
			out = append(out, billingHeld(t, s, fmt.Sprint(d["id"])))
		}
		return strings.Join(out, ",")
	}
	order := soNumber(s.delivered)
	day := daysFromNow(0) // read once: a run that crosses midnight keeps one date
	roundTrip(t, v, trip{route: "POST /billing/new", page: billOrder(s.delivered), form: "billing-form",
		wrong: map[string]string{"date": "20.03.2026"}, field: "date", right: map[string]string{"date": day},
		read: made, want: "BD100001 created " + order + " billed " + day + " posted <nil> net 19.99 invoice <nil> cancelled <nil> on <nil>",
		done: "The billing document was created.", shown: []string{"BD100001", order, day, "19.99"},
		list: "/billing?status=created", listed: []string{"BD100001", order}})

	docs := apiItems(t, s.stack, s.ten.Human, "/v1/billing-documents?sales_order_id="+s.delivered.String())
	if len(docs) != 1 {
		t.Fatalf("the billing documents of the delivered order: got %d, want 1", len(docs))
	}
	id := fmt.Sprint(docs[0]["id"])
	page := "/billing/" + id
	held := func(t *testing.T) string { t.Helper(); return billingHeld(t, s, id) }
	roundTrip(t, v, trip{route: "POST /billing/{id}/post", page: page, form: "billing-post",
		wrong: map[string]string{"date": "tomorrow"}, field: "date", right: map[string]string{"date": day},
		read: held, want: "BD100001 posted " + order + " billed " + day + " posted " + day + " net 19.99 invoice CI100000 cancelled <nil> on <nil>",
		done: "The billing document was posted as a customer invoice.", shown: []string{"CI100000", day},
		list: "/billing?status=posted", listed: []string{"BD100001"}})
	roundTrip(t, v, trip{route: "POST /billing/{id}/cancel", page: page, form: "billing-cancel",
		wrong: map[string]string{"comment": " ", "date": day}, field: "comment", right: map[string]string{"comment": "Billed at the wrong price."},
		read: held, want: "BD100001 cancelled " + order + " billed " + day + " posted " + day + " net 19.99 invoice CI100000 cancelled Billed at the wrong price. on " + day,
		done: "The billing document was cancelled.", shown: []string{"Billed at the wrong price."},
		list: "/billing?status=cancelled", listed: []string{"BD100001"}})
}

// arInvoiceHeld is the customer document as the API holds it: its kind,
// number and status, its customer, dates and currency, its gross amount,
// its items "description on account net", and its reversal's reason and
// posting date.
func arInvoiceHeld(t *testing.T, s arInvoices, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/customer-invoices/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a document without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		n, _ := m["net_amount"].(map[string]any)
		items = append(items, fmt.Sprintf("%v on %v %v", m["description"], m["account_number"], n["amount"]))
	}
	gross, _ := body["gross_amount"].(map[string]any)
	return fmt.Sprintf("%v %v %v %v %v of %v posted %v gross %v: %s reversed for %v on %v", body["kind"], body["document_number"], body["status"],
		body["customer_number"], body["currency"], body["invoice_date"], body["posting_date"], gross["amount"], strings.Join(items, ", "),
		body["reversal_reason"], body["reversal_posting_date"])
}

// TestRoundTripsOfCustomerInvoices: an invoice entered without an order
// (refused first for a net amount that is no number), the draft posted on
// a date (refused first for a date that is none) and the posted credit
// memo reversed with its reason (refused without one).
func TestRoundTripsOfCustomerInvoices(t *testing.T) {
	endToEnd(t)
	s := newArInvoices(t)
	v := visiting(t, s.stack)
	known := map[string]bool{s.draft: true, s.posted: true, s.memo: true}
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/customer-invoices?page_size=100") {
			if id := fmt.Sprint(d["id"]); !known[id] {
				out = append(out, arInvoiceHeld(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	day := daysFromNow(0)
	roundTrip(t, v, trip{route: "POST /customer-invoices/new", page: "/customer-invoices/new?legal_entity_id=" + s.f.DE.String(), form: "arinvoice-form",
		press: "arinvoice-send-form",
		wrong: map[string]string{"kind": "invoice", "customer": "BP70000001", "invoice_date": day, "currency": "EUR", "line_text": "Workshop on site",
			"line_account": "400000", "line_amount": "ten"},
		field: "line_amount", right: map[string]string{"line_amount": "640.00"},
		read: made, want: "invoice CI100003 draft BP70000001 EUR of " + day + " posted <nil> gross 640.00: Workshop on site on 400000 640.00 reversed for <nil> on <nil>",
		done: "The document is entered as a draft", shown: []string{"BP70000001", "Workshop on site", "640.00", day},
		list: "/customer-invoices?status=draft", listed: []string{"CI100003", "640.00"}})

	draft := "/customer-invoices/" + s.draft
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/post", page: draft, form: "arinvoice-post",
		wrong: map[string]string{"posting_date": "20.03.2026"}, field: "posting_date", right: map[string]string{"posting_date": day},
		read: func(t *testing.T) string { t.Helper(); return arInvoiceHeld(t, s, s.draft) },
		want: "invoice CI100000 posted BP70000001 EUR of 2026-03-20 posted " + day + " gross 1000.00: Consulting on 400000 1000.00 reversed for <nil> on <nil>",
		done: "The document is posted.", shown: []string{"CI100000", day}, list: "/customer-invoices?status=posted", listed: []string{"CI100000"}})

	memo := "/customer-invoices/" + s.memo
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/reverse", page: memo, form: "arinvoice-reverse",
		wrong: map[string]string{"comment": "", "posting_date": day}, field: "comment", right: map[string]string{"comment": "Credited the wrong invoice"},
		read: func(t *testing.T) string { t.Helper(); return arInvoiceHeld(t, s, s.memo) },
		want: "credit_memo CI100002 reversed BP70000001 EUR of 2026-03-20 posted " + day + " gross 1000.00: Consulting on 400000 1000.00 reversed for Credited the wrong invoice on " + day,
		done: "The memo is reversed.", shown: []string{"Credited the wrong invoice", day}, list: "/customer-invoices?status=reversed", listed: []string{"CI100002"}})
}
