package sales_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// debitByAmount is the JSON of a debit memo request against the billing
// document by amount with the reason; each item is "the billing item's
// number, the amount in EUR".
func debitByAmount(doc, reason string, items ...string) string {
	return strings.Replace(byAmount(doc, reason, items...), "{", `{"kind": "debit_memo", `, 1)
}

// TestDebitMemoRequest (V302 acceptance): a debit memo request charges
// more of a posted billing document's item than it billed, which nothing
// billed limits; approved and posted, it is a customer debit memo naming
// no invoice, its tax calculated from the billing item's code, posting
// Dr the customer and Cr revenue and output tax, the customer owing its
// gross more; the billing item's credited amount, what its credit memo
// requests may still ask for and the order item's credits do not count
// it, and net revenue by segment counts it as a negative credit; it is
// published at .v2 alone with its kind; it is never paid out, its debit
// memo is reversed by cancelling it alone, and cancelled the customer
// owes as before.
func TestDebitMemoRequest(t *testing.T) {
	e := refundSetup(t)
	order, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	before := e.openItems(t)
	created, _ := e.Must(201, "POST", creditRequests, debitByAmount(doc, "Price increase agreed after delivery", "1 40.00"), "")
	id := created["id"].(string)
	fields(t, created, map[string]any{"kind": "debit_memo", "status": "open", "billing_document_id": doc})
	e.Must(200, "POST", creditRequests+"/"+id+":release", "", `"1"`)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	memo := e.creditMemoOf(t, posted)
	t.Run("its debit memo", func(t *testing.T) {
		fields(t, memo, map[string]any{"kind": "debit_memo", "status": "posted", "source_document_id": id})
		if v, ok := memo["reference_invoice_id"]; ok {
			t.Errorf("reference invoice: got %v, want none", v)
		}
		if got := mustJSON(t, []any{memo["tax_amount"], memo["gross_amount"]}); got != `[{"amount":"7.60","currency":"EUR"},{"amount":"47.60","currency":"EUR"}]` {
			t.Errorf("tax and gross: got %s, want 19 percent of 40.00 and the gross", got)
		}
		if lines := e.entryLines(t, posted["journal_entry_id"]); lines != "120000 4760 - t; 400000 -4000 A1 f; 230000 -760 A1 f" {
			t.Errorf("the entry's lines: got %s, want the customer debited and revenue and tax credited", lines)
		}
		if after, want := e.openItems(t), sorted(append(slices.Clone(before), "47.60 EUR")); !slices.Equal(after, want) {
			t.Errorf("open items: got %v, want %v", after, want)
		}
	})
	t.Run("no credit", func(t *testing.T) {
		read, _ := e.In(t).Must(200, "GET", billings+"/"+doc, "", "")
		if c := amount(t, items(t, read)[0], "credited_amount"); c != "0.00 EUR" {
			t.Errorf("the billing item's credited amount: got %s, want 0.00 EUR", c)
		}
		if got := e.creditsBySegment(t, "2026-03-01", "2026-03-31"); got != -4000 {
			t.Errorf("credits by segment: got %d, want -4000, net revenue up", got)
		}
		credit := e.approvedRequest(t, byAmount(doc, "Goodwill", "1 30.00"))["id"].(string)
		posted, _ := e.In(t).Must(200, "POST", creditPosting(credit), "", `"2"`)
		if tax := amount(t, e.creditMemoOf(t, posted), "tax_amount"); tax != "5.70 EUR" {
			t.Errorf("the whole billed amount's credit gives back: got %s, want 5.70 EUR, the tax the invoice's item bore", tax)
		}
		var credits []string
		if err := e.inRequest(t, func(ctx context.Context) error {
			o, _, err := sales.Orders{}.Order(ctx, uuid.MustParse(order))
			for _, c := range o.Items[0].Credits {
				credits = append(credits, c.RequestID.String())
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(credits, []string{credit}) {
			t.Errorf("the order item's credits: got %v, want the credit memo request's alone, %s", credits, credit)
		}
		for kind, want := range map[string]string{"debit_memo": id, "credit_memo": credit} {
			list, _ := e.In(t).Must(200, "GET", creditRequests+"?kind="+kind+"&billing_document_id="+doc, "", "")
			if its := items(t, list); len(its) != 1 || its[0]["id"] != want {
				t.Errorf("the document's requests of the kind %s: got %v, want %s alone", kind, its, want)
			}
		}
	})
	t.Run("published at v2 alone", func(t *testing.T) {
		for _, name := range []string{"credit_memo_request_changed", "credit_memo_request_posted"} {
			if v1 := e.eventsAt(t, name, 1, "credit_memo_request_id", id); len(v1) != 0 {
				t.Errorf("%s.v1: got %d, want none", name, len(v1))
			}
		}
		ev := e.eventsAt(t, "credit_memo_request_posted", 2, "credit_memo_request_id", id)
		if len(ev) != 1 {
			t.Fatalf("credit_memo_request_posted.v2: got %d, want 1", len(ev))
		}
		fields(t, ev[0], map[string]any{"kind": "debit_memo", "reference_invoice_id": nil, "billing_document_id": doc})
	})
	t.Run("never paid out nor reversed in receivables", func(t *testing.T) {
		e.Tenant.Grant(t, "receivables.invoice.post", e.Tenant.Human)
		e.In(t).Problem(409, "sales.not_a_credit", "POST", creditRequests+"/"+id+":refund", `{}`, `"3"`)
		_, tag := e.In(t).Must(200, "GET", "/v1/customer-invoices/"+memo["id"].(string), "", "")
		got := e.In(t).Problem(409, "receivables.entered_from_source", "POST", "/v1/customer-invoices/"+memo["id"].(string)+":reverse", `{"reason": "x"}`, tag)
		if detail, _ := got["detail"].(string); !strings.Contains(detail, "sales document "+posted["document_number"].(string)) {
			t.Errorf("detail: got %q, want it to name the request", detail)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		charged := e.openItems(t)
		cancelled, _ := e.In(t).Must(200, "POST", creditCancelling(id), `{"reason": "Price increase withdrawn"}`, `"3"`)
		fields(t, cancelled, map[string]any{"status": "cancelled", "kind": "debit_memo", "cancellation_date": "2026-03-12"})
		if after, want := e.openItems(t), slices.DeleteFunc(charged, func(a string) bool { return a == "47.60 EUR" }); !slices.Equal(after, want) {
			t.Errorf("open items: got %v, want %v, the charge taken back", after, want)
		}
		if got := e.creditsBySegment(t, "2026-03-01", "2026-03-31"); got != 0 {
			t.Errorf("credits by segment in March: got %d, want 0, the charge taken back", got)
		}
		ev := e.events(t, "credit_memo_request_cancelled", "credit_memo_request_id", id)
		if len(ev) != 1 || ev[0]["kind"] != "debit_memo" {
			t.Errorf("CreditMemoRequestCancelled: got %v, want one of the kind debit_memo", ev)
		}
	})
}

// TestDebitMemoRequestKinds: a debit memo request is for no returns order
// and a request of no known kind is refused, each naming the field and
// creating nothing; a debit memo request without a billing document is
// one of its own items, as a credit memo request's (V303).
func TestDebitMemoRequestKinds(t *testing.T) {
	e := setup(t)
	_, doc, today := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	returns := e.returnedOrder(t, doc, "1 1 EA")
	e.receive(t, returns, today, "1 1 EA")
	for _, c := range []struct {
		name, body, code, field string
	}{
		{"for a returns order", `{"kind": "debit_memo", "billing_document_id": "` + doc + `", "returns_order_id": "` + returns + `"}`,
			"sales.credit_memo_request_basis", "returns_order_id"},
		{"of no known kind", strings.Replace(byAmount(doc, "x", "1 1.00"), "{", `{"kind": "rebate", `, 1), "sales.unknown_kind", "kind"},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := e.requestsCount(t)
			got := e.In(t).Problem(422, c.code, "POST", creditRequests, c.body, "")
			if f := field(got); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
			if after := e.requestsCount(t); after != n {
				t.Errorf("requests: got %d, want %d", after, n)
			}
		})
	}
	t.Run("without a billing document", func(t *testing.T) {
		body := strings.Replace(e.withoutDocument("Late fee agreed", freeItem("Handling", "5.00", e.revenue, "A1")), "{", `{"kind": "debit_memo", `, 1)
		got := e.approvedRequest(t, body)
		fields(t, got, map[string]any{"kind": "debit_memo", "status": "approved"})
		posted, _ := e.In(t).Must(200, "POST", creditPosting(got["id"].(string)), "", `"2"`)
		memo := e.creditMemoOf(t, posted)
		if a := mustJSON(t, []any{memo["kind"], memo["tax_amount"], memo["gross_amount"]}); a != `["debit_memo",{"amount":"0.95","currency":"EUR"},{"amount":"5.95","currency":"EUR"}]` {
			t.Errorf("its debit memo: got %s, want a debit memo of 19 percent of 5.00", a)
		}
	})
}
