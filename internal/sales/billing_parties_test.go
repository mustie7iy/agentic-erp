package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// payerScene is an order customer whose sales data in company 2000 name
// another bill-to party and payer (V230): Northwind Accounts, without
// company data, the party invoices are addressed to, and Northwind
// Holdings, set up in the company, which pays them.
type payerScene struct {
	env
	billTo, payer uuid.UUID
}

func newPayerScene(t *testing.T) payerScene {
	t.Helper()
	e := setupGroups(t)
	s := payerScene{env: e, billTo: e.partner(t, "BP70000012", "Northwind Accounts", "active", "customer"),
		payer: e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")}
	e.companyData(t, s.payer, e.DE, "NT30")
	e.Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(e.customer, party("bill_to", s.billTo, false), party("payer", s.payer, false)), "")
	return s
}

// billToPayer is a billing document's or a request's bill-to party and
// payer, "number name / number name".
func billToPayer(t *testing.T, doc map[string]any) string {
	t.Helper()
	var out []string
	for _, f := range []string{"bill_to", "payer"} {
		p, ok := doc[f].(map[string]any)
		if !ok {
			t.Fatalf("%s: got %v, want a party", f, doc[f])
		}
		out = append(out, fmt.Sprintf("%v %v", p["partner_number"], p["partner_name"]))
	}
	return strings.Join(out, " / ")
}

const accountsAndHoldings = "BP70000012 Northwind Accounts / BP70000013 Northwind Holdings"

// openItemsOf are the partner's open items in company 2000, "amount
// currency" each.
func (e env) openItemsOf(t *testing.T, partner uuid.UUID) string {
	t.Helper()
	got, _ := e.Must(200, "GET", fmt.Sprintf("/v1/open-items?legal_entity_id=%s&partner_id=%s", e.DE, partner), "", "")
	var out []string
	for _, it := range items(t, got) {
		out = append(out, amount(t, it, "amount"))
	}
	return strings.Join(out, ", ")
}

// TestBillingToBillToAndPayer (V251 billing acceptance 1, 2, 4 and 7): a
// billing document of an order naming another bill-to party and payer is
// addressed to the one and posted to the other: the document and its
// events name both; its customer invoice is the payer's, so the open item
// is the payer's and none is the customer's; the invoice keeps the
// customer as the party sold to (receivables' TestInvoiceSoldTo shows
// its revenue analysed by it). Its
// cancellation's credit memo, and a credit memo request against it, go to
// the payer too.
func TestBillingToBillToAndPayer(t *testing.T) {
	s := newPayerScene(t)
	_, doc, _ := s.billedOrder(t, []string{s.item(line{price: "100.00"})}, "1 1 EA")
	created, _ := s.Must(200, "GET", billings+"/"+doc, "", "")
	if got := billToPayer(t, created); got != accountsAndHoldings {
		t.Errorf("the document's parties: got %s, want %s", got, accountsAndHoldings)
	}
	changed := s.events(t, "billing_document_changed", "billing_document_id", doc)
	if len(changed) != 1 {
		t.Fatalf("BillingDocumentChanged: got %d, want 1", len(changed))
	}
	partiesPublished(t, changed[0], s)
	if d := s.auditDetail(t, "sales.billing_document.create", doc, "payer_id"); d != `"`+s.payer.String()+`"` {
		t.Errorf("audit record's payer: got %s, want %s", d, s.payer)
	}
	posted, _ := s.Must(200, "POST", posting(doc), "{}", `"1"`)
	invoice, _ := s.Must(200, "GET", "/v1/customer-invoices/"+posted["customer_invoice_id"].(string), "", "")
	fields(t, invoice, map[string]any{"customer_id": s.payer.String(), "customer_number": "BP70000013", "sold_to_id": s.customer.String(),
		"sold_to_number": "BP70000001", "sold_to_name": "Northwind Traders"})
	if got := s.openItemsOf(t, s.payer); got != "100.00 EUR" {
		t.Errorf("the payer's open items: got %q, want the invoice's 100.00 EUR", got)
	}
	if got := s.openItemsOf(t, s.customer); got != "" {
		t.Errorf("the customer's open items: got %q, want none", got)
	}
	var soldTo uuid.UUID
	pgtest.Scan(t, `SELECT sold_to_id FROM receivables.customer_invoice WHERE id = $1`, []any{posted["customer_invoice_id"]}, &soldTo)
	if soldTo != s.customer {
		t.Errorf("the invoice's sold-to party: got %s, want the customer %s", soldTo, s.customer)
	}
	partiesPublished(t, s.events(t, "billing_document_posted", "billing_document_id", doc)[0], s)
	t.Run("a credit memo request against it", func(t *testing.T) {
		r := s.approvedRequest(t, byAmount(doc, "Price agreed lower", "1 10.00"))
		if got := billToPayer(t, r); got != accountsAndHoldings {
			t.Errorf("the request's parties: got %s, want %s", got, accountsAndHoldings)
		}
		memoPosted, _ := s.Must(200, "POST", creditPosting(r["id"].(string)), "{}", `"2"`)
		fields(t, s.creditMemoOf(t, memoPosted), map[string]any{"customer_id": s.payer.String()})
		if got := s.openItemsOf(t, s.payer); !strings.Contains(got, "-10.00 EUR") {
			t.Errorf("the payer's open items: got %q, want the credit of -10.00 EUR among them", got)
		}
		s.Must(200, "POST", creditCancelling(r["id"].(string)), `{"reason": "Entered against the wrong invoice"}`, `"3"`)
	})
	t.Run("its cancellation", func(t *testing.T) {
		read, _ := s.Must(200, "GET", billings+"/"+doc, "", "")
		cancelled, _ := s.Must(200, "POST", cancelBilling(doc), `{"reason": "Billed twice"}`, fmt.Sprintf(`"%v"`, read["version"]))
		c := cancelled["cancellation"].(map[string]any)
		memo, _ := s.Must(200, "GET", "/v1/customer-invoices/"+c["customer_invoice_id"].(string), "", "")
		fields(t, memo, map[string]any{"customer_id": s.payer.String(), "kind": "credit_memo"})
		partiesPublished(t, s.events(t, "billing_document_cancelled", "billing_document_id", doc)[0], s)
	})
}

// partiesPublished checks an event's customer, bill-to party and payer,
// each by id and number, and that it names none of them.
func partiesPublished(t *testing.T, ev map[string]any, s payerScene) {
	t.Helper()
	fields(t, ev, map[string]any{"customer_id": s.customer.String(), "customer_number": "BP70000001", "bill_to_id": s.billTo.String(),
		"bill_to_number": "BP70000012", "payer_id": s.payer.String(), "payer_number": "BP70000013"})
	for _, f := range []string{"customer_name", "bill_to_name", "payer_name"} {
		if _, ok := ev[f]; ok {
			t.Errorf("%s: got it published, want no names in events", f)
		}
	}
}

// TestBillingOfAnOrderWithoutOtherParties (V251 billing acceptance 3): an
// order whose parties are its customer bills and posts to the customer,
// as before, the invoice naming no sold-to party.
func TestBillingOfAnOrderWithoutOtherParties(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.billedOrder(t, []string{e.item(line{price: "100.00"})}, "1 1 EA")
	got, _ := e.Must(200, "GET", billings+"/"+doc, "", "")
	if p := billToPayer(t, got); p != "BP70000001 Northwind Traders / BP70000001 Northwind Traders" {
		t.Errorf("the document's parties: got %s, want the customer twice", p)
	}
	posted, _ := e.Must(200, "POST", posting(doc), "{}", `"1"`)
	var soldTo *uuid.UUID
	var customer uuid.UUID
	pgtest.Scan(t, `SELECT customer_id, sold_to_id FROM receivables.customer_invoice WHERE id = $1`, []any{posted["customer_invoice_id"]}, &customer, &soldTo)
	if customer != e.customer || soldTo != nil {
		t.Errorf("the invoice: got customer %s, sold-to %v, want the customer and none", customer, soldTo)
	}
}

// TestCreditFollowsThePayer (V251 billing acceptance 3): an order naming
// another payer is checked against the payer's limit, whatever the
// customer's, and counts in the payer's exposure, not the customer's; the
// block names the payer, and the worklist shows it. Once billed and
// posted, its open item is the payer's exposure too.
func TestCreditFollowsThePayer(t *testing.T) {
	s := newPayerScene(t)
	s.limited(t, s.payer, "50.00")
	s.limited(t, s.customer, "100000.00")
	blocked := s.placed(t, s.customer, s.item(line{price: "60.00"}))
	if blocked["credit_block"] != "blocked" {
		t.Fatalf("an order of 60.00 over its payer's limit of 50.00: got credit block %v, want blocked", blocked["credit_block"])
	}
	if c := s.creditCheck(t, blocked["id"].(string)); !strings.Contains(c, `"limit": {"amount": "50.00"`) {
		t.Errorf("the check's limit: got %s, want the payer's 50.00", c)
	}
	ev := s.events(t, "sales_order_credit_blocked", "sales_order_id", blocked["id"].(string))
	if len(ev) != 1 {
		t.Fatalf("SalesOrderCreditBlocked: got %d, want 1", len(ev))
	}
	fields(t, ev[0], map[string]any{"customer_id": s.customer.String(), "payer_id": s.payer.String()})
	list, _ := s.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+s.DE.String(), "", "")
	fields(t, items(t, list)[0], map[string]any{"customer_number": "BP70000001", "payer_id": s.payer.String(), "payer_number": "BP70000013",
		"payer_name": "Northwind Holdings"})
	for name, c := range map[string]struct {
		payer uuid.UUID
		want  int
	}{"its payer": {s.payer, 1}, "the customer, paying none of its orders": {s.customer, 0}} {
		t.Run("the worklist filtered by "+name, func(t *testing.T) {
			got, _ := s.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+s.DE.String()+"&payer_id="+c.payer.String(), "", "")
			if n := len(items(t, got)); n != c.want {
				t.Errorf("orders: got %d, want %d", n, c.want)
			}
		})
	}
	s.Must(200, "POST", cancelling(blocked["id"].(string)), `{"reason": "Over the payer's limit"}`, `"2"`)
	within := s.placed(t, s.customer, s.item(line{price: "40.00"}))
	if within["credit_block"] != "none" {
		t.Fatalf("an order of 40.00 within its payer's limit: got credit block %v, want none", within["credit_block"])
	}
	if x := s.exposed(t, s.payer); x != "0.00 EUR + 1 order(s) 40.00 EUR = 40.00 EUR, within true" {
		t.Errorf("the payer's exposure: got %s, want the order's 40.00", x)
	}
	if x := s.exposed(t, s.customer); x != "0.00 EUR + 0 order(s) 0.00 EUR = 0.00 EUR, within true" {
		t.Errorf("the customer's exposure: got %s, want nothing", x)
	}
	id := within["id"].(string)
	s.Must(201, "POST", deliveries(id), delivered(within["order_date"].(string), "1 1 EA"), "")
	doc, _ := s.Must(201, "POST", billings, bill(id, ""), "")
	s.Must(200, "POST", posting(doc["id"].(string)), "{}", `"1"`)
	if x := s.exposed(t, s.payer); x != "40.00 EUR + 0 order(s) 0.00 EUR = 40.00 EUR, within true" {
		t.Errorf("the payer's exposure once billed: got %s, want its open item of 40.00", x)
	}
	if x := s.exposed(t, s.customer); x != "0.00 EUR + 0 order(s) 0.00 EUR = 0.00 EUR, within true" {
		t.Errorf("the customer's exposure once billed: got %s, want nothing", x)
	}
}

// TestPayerPaymentLiftsTheBlock (V251 billing acceptance 3; V064): a
// payment by the payer checks again the blocked orders it pays for, other
// customers' among them, and lifts one now within its limit, published
// with the order's own customer's number.
func TestPayerPaymentLiftsTheBlock(t *testing.T) {
	s := newPayerScene(t)
	s.limited(t, s.payer, "50.00")
	first := s.placed(t, s.customer, s.item(line{price: "45.00"}))["id"].(string)
	order := s.blockedOrderOf(t, s.customer, s.item(line{price: "30.00"}))
	s.Must(200, "POST", cancelling(first), `{"reason": "Collected elsewhere"}`, `"2"`)
	var log pgtest.SyncBuffer
	handled(t, releases(t, &log), s.paid(t, "IP-1", s.payer))
	if got := s.blocks(t, order); got != "none/3" {
		t.Errorf("the order after its payer's payment: got %s, want its block lifted", got)
	}
	ev := s.events(t, "sales_order_changed", "sales_order_id", order)
	fields(t, ev[len(ev)-1], map[string]any{"customer_number": "BP70000001", "payer_id": s.payer.String(), "credit_block": "none"})
}
