package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// returnsEnv is the stack of a configured tenant whose approver returns
// what customers send back and credits them (lane scrsales): a customer
// set up in company 2000, a confirmed order of a free-text item delivered
// in full, its billing document posted through the API, and a credit
// memo request of it waiting for approval.
type returnsEnv struct {
	stack
	doc, open uuid.UUID
}

// newReturnsEnv builds it.
func newReturnsEnv(t *testing.T) returnsEnv {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a refund's range may not repeat another year's numbers
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999},
				config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999},
				config.NumberRange{Company: "2000", DocumentType: "customer_refund", FiscalYear: y, Prefix: "RF", First: first, Last: first + 99999})
		}
	}, "tenancy.org.read", "partner.supplier.read", "sales.billing.read", "sales.billing.write", "sales.billing.post", "sales.order.read",
		"receivables.invoice.read", "ledger.entry.read", "sales.return.read", "sales.return.write", "sales.return.confirm", "sales.return.receive",
		"sales.credit_memo_request.read", "sales.credit_memo_request.write", "sales.credit_memo_request.approve", "receivables.refund.request")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	order := f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 2503, Quantity: "2.5"})
	made, tag := f.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q, "billing_date": "2026-03-20"}`, order), "")
	s := returnsEnv{doc: uuid.MustParse(made["id"].(string))}
	f.Must(200, "POST", "/v1/billing-documents/"+s.doc.String()+":post", "", tag)
	open, _ := f.Must(201, "POST", "/v1/credit-memo-requests", fmt.Sprintf(`{"billing_document_id": %q, "reason": "Price agreed lower",
		"items": [{"billing_item_no": 1, "net_amount": {"amount": "5.00", "currency": "EUR"}}]}`, s.doc), "")
	s.open = uuid.MustParse(open["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// returnsHeld is the returns order of the document as the API holds it:
// its status, reason, and each item's quantity returned and received.
func returnsHeld(t *testing.T, s returnsEnv) string {
	t.Helper()
	items := apiItems(t, s.stack, s.ten.Human, "/v1/returns-orders?billing_document_id="+s.doc.String())
	if len(items) == 0 {
		return "none"
	}
	o := items[0]
	lines, _ := o["items"].([]any) // an order without items holds none
	var out []string
	for _, l := range lines {
		m, _ := l.(map[string]any) // an item is an object
		q, _ := m["quantity"].(map[string]any)
		rcv, _ := m["received_quantity"].(map[string]any)
		out = append(out, fmt.Sprintf("%v returned %v received %v", m["billing_item_no"], q["value"], rcv["value"]))
	}
	return fmt.Sprintf("%v %v: %s", o["status"], o["reason"], strings.Join(out, ", "))
}

// creditHeld is a credit memo request as the API holds it: its status,
// reason, rejection, amount and credit memo's number.
func creditHeld(t *testing.T, s returnsEnv, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/credit-memo-requests/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	net, _ := body["net_amount"].(map[string]any)
	return fmt.Sprintf("%v %v rejected %v net %v posted %v memo set %v", body["status"], body["reason"], body["rejection_reason"], net["amount"],
		body["posting_date"], body["customer_invoice_number"] != nil)
}

// TestRoundTripsOfReturns: the posted document's items returned (refused
// first for a quantity that is none), the returns order confirmed, what
// came back received (refused first for a quantity of none) and the
// receipt reversed.
func TestRoundTripsOfReturns(t *testing.T) {
	endToEnd(t)
	s := newReturnsEnv(t)
	v := visiting(t, s.stack)
	day := daysFromNow(0) // read once: a run that crosses midnight keeps one date
	held := func(t *testing.T) string { t.Helper(); return returnsHeld(t, s) }
	roundTrip(t, v, trip{route: "POST /returns-orders/new", page: "/returns-orders/new?billing=" + s.doc.String(), form: "returns-form",
		wrong: map[string]string{"quantity": "lots"}, field: "quantity", right: map[string]string{"quantity": "1", "reason_text": "Cracked on arrival"},
		read: held, want: "draft defective: 1 returned 1 received 0",
		done: "The returns order was created.", shown: []string{"Cracked on arrival", "Defective"},
		list: "/returns-orders?billing=" + s.doc.String(), listed: []string{"Defective", "Draft"}})
	id := fmt.Sprint(apiItems(t, s.stack, s.ten.Human, "/v1/returns-orders?billing_document_id="+s.doc.String())[0]["id"])
	page := "/returns-orders/" + id
	roundTrip(t, v, trip{route: "POST /returns-orders/{id}/confirm", page: page, form: "returns-confirm",
		read: held, want: "confirmed defective: 1 returned 1 received 0", done: "The returns order was confirmed.", shown: []string{"Confirmed"},
		list: "/returns-orders?status=confirmed", listed: []string{"Confirmed"}})
	roundTrip(t, v, trip{route: "POST /returns-orders/{id}/receipts", page: page, form: "returns-receive",
		wrong: map[string]string{"quantity": "0"}, field: "quantity", right: map[string]string{"quantity": "1", "date": day},
		read: held, want: "confirmed defective: 1 returned 1 received 1", done: "The receipt was confirmed.", shown: []string{day},
		list: "/returns-orders?status=confirmed", listed: []string{"Confirmed"}})
	receipts := apiItems(t, s.stack, s.ten.Human, "/v1/returns-orders/"+id+"/receipts")
	roundTrip(t, v, trip{route: "POST /returns-orders/{id}/receipts/{receipt}/reverse", page: page,
		form: page + "/receipts/" + fmt.Sprint(receipts[0]["id"]) + "/reverse",
		read: held, want: "confirmed defective: 1 returned 1 received 0", done: "The receipt was reversed.", shown: []string{"Reversed"},
		list: "/returns-orders?status=confirmed", listed: []string{"Confirmed"}})
}

// TestRoundTripsOfCreditRequests: a credit asked by amount (refused first
// without a reason), approved, posted on a date (refused first for a date
// that is none) and paid out (refused first for a payment method of no
// shape); the request waiting rejected with its reason (refused without
// one).
func TestRoundTripsOfCreditRequests(t *testing.T) {
	endToEnd(t)
	s := newReturnsEnv(t)
	v := visiting(t, s.stack)
	day := daysFromNow(0) // read once: a run that crosses midnight keeps one date
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/credit-memo-requests?billing_document_id="+s.doc.String()) {
			out = append(out, creditHeld(t, s, fmt.Sprint(c["id"])))
		}
		slices.Sort(out) // two requests of one day: their order is the API's
		return strings.Join(out, "; ")
	}
	waiting := creditHeld(t, s, s.open.String())
	roundTrip(t, v, trip{route: "POST /credit-memo-requests/new", page: "/credit-memo-requests/new?billing=" + s.doc.String(), form: "credits-form",
		wrong: map[string]string{"reason": "", "quantity": "10.00"}, field: "reason", right: map[string]string{"reason": "Goodwill"},
		read: made, want: "open Goodwill rejected <nil> net 10.00 posted <nil> memo set false; " + waiting,
		done: "The credit memo request was created.", shown: []string{"Goodwill", "10.00"},
		list: "/credit-memo-requests?status=open", listed: []string{"10.00 EUR"}})
	var id string
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/credit-memo-requests?billing_document_id="+s.doc.String()) {
		if c["id"] != s.open.String() {
			id = fmt.Sprint(c["id"])
		}
	}
	page := "/credit-memo-requests/" + id
	held := func(t *testing.T) string { t.Helper(); return creditHeld(t, s, id) }
	roundTrip(t, v, trip{route: "POST /credit-memo-requests/{id}/release", page: page, form: "credits-release",
		read: held, want: "approved Goodwill rejected <nil> net 10.00 posted <nil> memo set false", done: "The credit memo request was approved.",
		shown: []string{"Approved"}, list: "/credit-memo-requests?status=approved", listed: []string{"Approved"}})
	roundTrip(t, v, trip{route: "POST /credit-memo-requests/{id}/post", page: page, form: "credits-post",
		wrong: map[string]string{"date": "tomorrow"}, field: "date", right: map[string]string{"date": day},
		read: held, want: "posted Goodwill rejected <nil> net 10.00 posted " + day + " memo set true",
		done: "The credit memo request was posted as a customer credit memo.", shown: []string{day},
		list: "/credit-memo-requests?status=posted", listed: []string{"Posted"}})
	refunds := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/customer-refunds") {
			amount, _ := r["amount"].(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v", r["status"], amount["amount"], r["reference"]))
		}
		return strings.Join(out, "; ")
	}
	roundTrip(t, v, trip{route: "POST /credit-memo-requests/{id}/refund", page: page, form: "credits-refund",
		wrong: map[string]string{"payment_method": "tt"}, field: "payment_method", right: map[string]string{"payment_method": "", "reference": "Asked by mail"},
		read: refunds, want: "requested 10.00 Asked by mail", done: "The credit's refund was requested", shown: []string{"Posted"},
		list: "/credit-memo-requests?status=posted", listed: []string{"Posted"}})
	open := "/credit-memo-requests/" + s.open.String()
	roundTrip(t, v, trip{route: "POST /credit-memo-requests/{id}/decline", page: open, form: "credits-decline",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Not agreed with sales."},
		read: func(t *testing.T) string { t.Helper(); return creditHeld(t, s, s.open.String()) },
		want: "rejected Price agreed lower rejected Not agreed with sales. net 5.00 posted <nil> memo set false",
		done: "The credit memo request was rejected.", shown: []string{"Not agreed with sales."},
		list: "/credit-memo-requests?status=rejected", listed: []string{"Rejected"}})
}
