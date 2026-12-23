package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The round trips of sales's invoicing forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16: the form ledger): a delivered order billed, its
// billing document posted and cancelled; a customer invoice entered
// without an order, a draft posted and a credit memo reversed. Each form
// is filled in as its page draws it, sent wrong once and then right, its
// result read on the list, on the detail page and through the API.

// todays is the number of a document dated today: the fixture numbers a
// document from its date's fiscal year's range, 2026's from 100000 and a
// later year's from 1000000 (fixture.yearRanges, withReceivables), so
// before is how many of its kind dated in 2026 precede it then, and later
// how many dated today precede it in a later year.
func todays(prefix string, before, later int) string {
	if time.Now().UTC().Year() == 2026 {
		return fmt.Sprintf("%s%d", prefix, 100000+before)
	}
	return fmt.Sprintf("%s%d", prefix, 1000000+later)
}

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
	// The fixture's document is dated in 2026; the form's and the invoice
	// it posts are dated today.
	doc, invoice := todays("BD", 1, 0), todays("CI", 0, 0)
	roundTrip(t, v, trip{route: "POST /billing/new", page: billOrder(s.delivered), form: "billing-form",
		wrong: map[string]string{"date": "20.03.2026"}, field: "date", right: map[string]string{"date": day},
		read: made, want: doc + " created " + order + " billed " + day + " posted <nil> net 19.99 invoice <nil> cancelled <nil> on <nil>",
		done: "The billing document was created.", shown: []string{doc, order, day, "19.99"},
		list: "/billing?status=created", listed: []string{doc, order}})

	docs := apiItems(t, s.stack, s.ten.Human, "/v1/billing-documents?sales_order_id="+s.delivered.String())
	if len(docs) != 1 {
		t.Fatalf("the billing documents of the delivered order: got %d, want 1", len(docs))
	}
	id := fmt.Sprint(docs[0]["id"])
	page := "/billing/" + id
	held := func(t *testing.T) string { t.Helper(); return billingHeld(t, s, id) }
	roundTrip(t, v, trip{route: "POST /billing/{id}/post", page: page, form: "billing-post",
		wrong: map[string]string{"date": "tomorrow"}, field: "date", right: map[string]string{"date": day},
		read: held, want: doc + " posted " + order + " billed " + day + " posted " + day + " net 19.99 invoice " + invoice + " cancelled <nil> on <nil>",
		done: "The billing document was posted as a customer invoice.", shown: []string{invoice, day},
		list: "/billing?status=posted", listed: []string{doc}})
	roundTrip(t, v, trip{route: "POST /billing/{id}/cancel", page: page, form: "billing-cancel",
		wrong: map[string]string{"comment": " ", "date": day}, field: "comment", right: map[string]string{"comment": "Billed at the wrong price."},
		read: held, want: doc + " cancelled " + order + " billed " + day + " posted " + day + " net 19.99 invoice " + invoice + " cancelled Billed at the wrong price. on " + day,
		done: "The billing document was cancelled.", shown: []string{"Billed at the wrong price."},
		list: "/billing?status=cancelled", listed: []string{doc}})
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
// memo reversed with its reason (refused without one); the invoice
// entered is then cancelled, a draft, with its reason (refused without
// one).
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
		read: made, want: "invoice " + todays("CI", 3, 0) + " draft BP70000001 EUR of " + day + " posted <nil> gross 640.00: Workshop on site on 400000 640.00 reversed for <nil> on <nil>",
		done: "The document is entered as a draft", shown: []string{"BP70000001", "Workshop on site", "640.00", day},
		list: "/customer-invoices?status=draft", listed: []string{todays("CI", 3, 0), "640.00"}})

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

	var entered string
	for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/customer-invoices?page_size=100") {
		if id := fmt.Sprint(d["id"]); !known[id] {
			entered = id
		}
	}
	number := todays("CI", 3, 0)
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/cancel", page: "/customer-invoices/" + entered, form: "arinvoice-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Entered twice"},
		read: func(t *testing.T) string { t.Helper(); return arInvoiceHeld(t, s, entered) },
		want: "invoice " + number + " cancelled BP70000001 EUR of " + day + " posted <nil> gross 640.00: Workshop on site on 400000 640.00 reversed for <nil> on <nil>",
		done: "The draft is cancelled.", shown: []string{"Entered twice", "Cancelled"}, list: "/customer-invoices?status=cancelled", listed: []string{number}})
}

// dunningHeld is the run as the API holds it: its status and key date,
// its notices and items, what it dunns and why it was cancelled.
func dunningHeld(t *testing.T, s collections, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/dunning-runs/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	overdue, _ := body["overdue_amount"].(map[string]any)
	return fmt.Sprintf("%v at %v: %v notices of %v items, %v overdue, cancelled for %v", body["status"], body["key_date"], body["notice_count"],
		body["item_count"], overdue["amount"], body["cancellation_reason"])
}

// TestRoundTripsOfDunning: the proposed run confirmed (a button) and then
// cancelled with its reason (refused without one), and a new run started
// at today's key date (refused first for a key date that is none).
func TestRoundTripsOfDunning(t *testing.T) {
	endToEnd(t)
	s := newCollections(t)
	v := visiting(t, s.stack)
	run := "/dunning/" + s.run.String()
	held := func(t *testing.T) string { t.Helper(); return dunningHeld(t, s, s.run.String()) }
	roundTrip(t, v, trip{route: "POST /dunning/{id}/confirm", page: run, form: "run-confirm",
		read: held, want: "confirmed at 2026-06-30: 1 notices of 1 items, 100.00 overdue, cancelled for <nil>", done: "The run is confirmed.",
		shown: []string{"Confirmed"}, list: "/dunning?status=confirmed", listed: []string{"2026-06-30"}})
	roundTrip(t, v, trip{route: "POST /dunning/{id}/cancel", page: run, form: "run-cancel",
		wrong: map[string]string{"comment": "  "}, field: "comment", right: map[string]string{"comment": "Run at the wrong key date"},
		read: held, want: "cancelled at 2026-06-30: 1 notices of 1 items, 100.00 overdue, cancelled for Run at the wrong key date", done: "The run is cancelled.",
		shown: []string{"Run at the wrong key date"}, list: "/dunning?status=cancelled", listed: []string{"2026-06-30"}})

	started := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/dunning-runs?page_size=100") {
			if id := fmt.Sprint(r["id"]); id != s.run.String() {
				out = append(out, dunningHeld(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	day := daysFromNow(0)
	roundTrip(t, v, trip{route: "POST /dunning/new", page: "/dunning", form: "/dunning/new",
		wrong: map[string]string{"legal_entity_id": s.f.DE.String(), "key_date": "17 December"}, field: "key_date", right: map[string]string{"key_date": day},
		read: started, want: "proposed at " + day + ": 1 notices of 1 items, 100.00 overdue, cancelled for <nil>", done: "The run is started.",
		shown: []string{day, "BP70000001"}, list: "/dunning?status=proposed", listed: []string{day}})
}

// disputeHeld is the case as the API holds it: its status, resolution and
// amounts, its posting date, why it was closed and its items' credit
// memos.
func disputeHeld(t *testing.T, s collections, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/dispute-cases/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a case without items holds none
	var memos []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		memos = append(memos, fmt.Sprint(m["credit_memo_number"]))
	}
	disputed, _ := body["disputed_amount"].(map[string]any)
	accepted, _ := body["accepted_amount"].(map[string]any)
	return fmt.Sprintf("%v %v of %v accepted %v on %v for %v, memos %s", body["status"], body["resolution"], disputed["amount"], accepted["amount"],
		body["posting_date"], body["close_reason"], strings.Join(memos, " "))
}

// TestRoundTripsOfDisputes: the open case closed as rejected with its
// reason (refused first without an outcome), and a second case, on the
// March invoice, resolved by a credit memo for part of it (refused first
// for an accepted amount that is no amount).
func TestRoundTripsOfDisputes(t *testing.T) {
	endToEnd(t)
	s := newCollections(t)
	v := visiting(t, s.stack)
	page := "/disputes/" + s.dispute.String()
	roundTrip(t, v, trip{route: "POST /disputes/{id}/close", page: page, form: "case-close",
		wrong: map[string]string{"outcome": "", "comment": "Delivered on the agreed date"}, field: "outcome", right: map[string]string{"outcome": "rejected"},
		read: func(t *testing.T) string { t.Helper(); return disputeHeld(t, s, s.dispute.String()) },
		want: "rejected <nil> of 40.00 accepted <nil> on <nil> for Delivered on the agreed date, memos <nil>", done: "The case is closed.",
		shown: []string{"Delivered on the agreed date"}, list: "/disputes?status=rejected", listed: []string{"40.00"}})

	invoices := apiItems(t, s.stack, s.ten.Human, "/v1/customer-invoices?invoice_date_to=2026-03-31")
	if len(invoices) != 1 {
		t.Fatalf("the March invoices: got %d, want 1", len(invoices))
	}
	march := fmt.Sprint(invoices[0]["journal_entry_id"])
	made := apiSend(t, s.stack, s.ten.Human, 201, "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026,
		"journal_entry_id": %q, "line_no": 1, "disputed_amount": {"amount": "100.00", "currency": "EUR"}, "reason": "Half the goods arrived broken"}`,
		s.f.DE, march), "")
	id := fmt.Sprint(made["id"])
	day := daysFromNow(0)
	memo := todays("CI", 2, 0) // the credit memo is posted today, after the fixture's two invoices of 2026
	roundTrip(t, v, trip{route: "POST /disputes/{id}/resolve", page: "/disputes/" + id, form: "case-resolve",
		wrong: map[string]string{"resolution": "credit_memo", "comment": "Half the goods arrived broken", "posting_date": day, "accepted_1": "half"},
		field: "accepted_1", right: map[string]string{"accepted_1": "50.00"},
		read: func(t *testing.T) string { t.Helper(); return disputeHeld(t, s, id) },
		want: "accepted credit_memo of 100.00 accepted 50.00 on " + day + " for Half the goods arrived broken, memos " + memo, done: "The case is resolved",
		shown: []string{memo, "50.00"}, list: "/disputes?status=accepted", listed: []string{"100.00"}})
}

// paymentHeld is the incoming payment as the API holds it: its number,
// status and posting date, its amount, the items it applied by their
// reference and amount, what it left on account still open and its
// reset's reason.
func paymentHeld(t *testing.T, s arReceipts, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/incoming-payments/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a payment wholly on account applies none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		a, _ := m["amount"].(map[string]any)
		items = append(items, fmt.Sprint(m["reference"], " ", a["amount"]))
	}
	amount, _ := body["amount"].(map[string]any)
	oa, _ := body["on_account"].(map[string]any) // a payment that left nothing on account holds none
	reset, _ := body["reset"].(map[string]any)   // a payment not reset holds none
	open, _ := oa["open_amount"].(map[string]any)
	return fmt.Sprintf("%v %v on %v of %v: %s, on account %v, reset for %v", body["document_number"], body["status"], body["posting_date"], amount["amount"],
		strings.Join(items, ", "), open["amount"], reset["reason"])
}

// TestRoundTripsOfIncomingPayments: the waiting receipt applied to the
// customer's second invoice (refused first for a posting date that is
// none) and the first payment reset with its reason (refused without
// one).
func TestRoundTripsOfIncomingPayments(t *testing.T) {
	endToEnd(t)
	s := newArReceipts(t)
	v := visiting(t, s.stack)
	known := map[string]bool{s.payment.String(): true}
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/incoming-payments?customer_id="+s.customer.String()) {
			if id := fmt.Sprint(p["id"]); !known[id] {
				out = append(out, paymentHeld(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	day := daysFromNow(0)
	roundTrip(t, v, trip{route: "POST /receipts/new", page: s.formPath(true), form: "/receipts/new",
		wrong: map[string]string{"item": s.invoice, "date": "17.04.2026"}, field: "date", right: map[string]string{"date": day},
		read: made, want: todays("IP", 1, 1) + " applied on " + day + " of 40.00: AR-2026-119 40.00, on account <nil>, reset for <nil>", done: "The receipt is applied.",
		shown: []string{todays("IP", 1, 1), day, "40.00"}, list: "/receipts", listed: []string{todays("IP", 1, 1), day}})

	first := "/receipts/" + s.payment.String()
	roundTrip(t, v, trip{route: "POST /receipts/{id}/reset", page: first, form: "arreceipt-reset",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Applied to the wrong invoice."},
		read: func(t *testing.T) string { t.Helper(); return paymentHeld(t, s, s.payment.String()) },
		want: todays("IP", 0, 0) + " reset on " + day + " of 40.00: AR-2026-118 40.00, on account <nil>, reset for Applied to the wrong invoice.",
		done: "The payment is reset", shown: []string{"Applied to the wrong invoice."}, list: "/receipts", listed: []string{todays("IP", 0, 0)}})
}

// TestRoundTripsOfAnIncomingPaymentOnAccount: a receipt left wholly on
// account by its payment, applied from there to the customer's first
// invoice (refused first for a posting date that is none).
func TestRoundTripsOfAnIncomingPaymentOnAccount(t *testing.T) {
	endToEnd(t)
	s := newArReceipts(t)
	path := "/v1/incoming-payments/" + s.payment.String()
	code, first := apiRead(t, s.stack, s.ten.Human, path)
	if code != 200 {
		t.Fatalf("GET %s: got %d, want 200", path, code)
	}
	items, _ := first["items"].([]any) // the first payment applied the first invoice
	if len(items) != 1 {
		t.Fatalf("the first payment's items: got %d, want 1", len(items))
	}
	invoice, _ := items[0].(map[string]any)
	apiSend(t, s.stack, s.ten.Human, 200, path+":reset", `{"reason": "Applied to the wrong invoice."}`, versionOf(t, s.stack, s.ten.Human, path))
	made := apiSend(t, s.stack, s.ten.Human, 201, "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"receipt_journal_entry_id": %q, "on_account": true, "items": []}`, s.f.DE, s.customer, first["receipt_journal_entry_id"]), "")
	id := fmt.Sprint(made["id"])
	v := visiting(t, s.stack)
	page := "/receipts/" + id + "/apply"
	day := daysFromNow(0)
	roundTrip(t, v, trip{route: "POST /receipts/{id}/apply", page: page, form: page,
		wrong: map[string]string{"item": fmt.Sprintf("2026:%v:1", invoice["journal_entry_id"]), "date": "tomorrow"}, field: "date",
		right: map[string]string{"date": day},
		read:  func(t *testing.T) string { t.Helper(); return paymentHeld(t, s, id) },
		want:  todays("IP", 1, 1) + " applied on " + day + " of 40.00: AR-2026-118 40.00, on account 0.00, reset for <nil>", done: "The receipt is applied.",
		detail: "/receipts/" + id, shown: []string{"AR-2026-118"}, list: "/receipts", listed: []string{todays("IP", 1, 1)}})
}

// TestRoundTripsOfCustomers: a new customer requested (refused first for
// a reconciliation account the chart does not hold) and Contoso's first
// credit limit asked for (refused first for a limit that is no amount).
func TestRoundTripsOfCustomers(t *testing.T) {
	endToEnd(t)
	c := newCustomers(t)
	v := visiting(t, c.stack)
	fabrikam := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, c.stack, c.ten.Human, "/v1/business-partners?page_size=100") {
			if p["name"] == "Fabrikam" {
				_, full := apiRead(t, c.stack, c.ten.Human, fmt.Sprint("/v1/business-partners/", p["id"]))
				var companies []string
				raw, _ := full["customer_companies"].([]any) // a partner without customer data holds none
				for _, cc := range raw {
					m, _ := cc.(map[string]any) // a company's data is an object
					companies = append(companies, fmt.Sprint(m["reconciliation_account_number"], " ", m["payment_term_code"]))
				}
				out = append(out, fmt.Sprint(full["number"], " ", full["status"], " ", full["roles"], " ", full["country_code"], " ", companies))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /customers/new", page: "/customers/new", form: "customer-form",
		wrong: map[string]string{"name": "Fabrikam", "legal_entity_id": c.f.DE.String(), "reconciliation_account": "999999", "payment_term_code": "NT30",
			"country_code": "DE", "reason": "Buys spare parts"},
		field: "reconciliation_account", right: map[string]string{"reconciliation_account": "120000"},
		read: fabrikam, want: "BP90000003 pending [customer] DE [120000 NT30]", done: "The customer was requested.",
		shown: []string{"Fabrikam"}, list: "/customers?name_prefix=Fabrikam"})

	limits := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, c.stack, c.ten.Human, "/v1/credit-limits?customer_id="+c.contoso.String()) {
			lm, _ := l["limit"].(map[string]any)
			out = append(out, fmt.Sprint(l["company_code"], " ", lm["amount"], " ", lm["currency"], " ", l["status"]))
		}
		return strings.Join(out, ",")
	}
	limit := "/customers/" + c.contoso.String() + "/credit-limit?legal_entity_id=" + c.f.DE.String()
	roundTrip(t, v, trip{route: "POST /customers/{id}/credit-limit", page: limit, form: "limit-form",
		wrong: map[string]string{"limit_amount": "lots"}, field: "limit_amount", right: map[string]string{"limit_amount": "2500"},
		read: limits, want: "2000 2500.00 EUR pending", done: "The limit was asked for.",
		shown: []string{"2,500.00"}, list: "/customers/" + c.contoso.String()})
}
