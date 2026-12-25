package sales_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
)

// freeItem is the JSON of an item of a request without a billing
// document: what it is for, the amount in EUR, its account and, when not
// empty, its tax code.
func freeItem(description, amount string, account uuid.UUID, code string) string {
	tax := ""
	if code != "" {
		tax = fmt.Sprintf(`, "tax_code": %q`, code)
	}
	return fmt.Sprintf(`{"description": %q, "account_id": %q, "net_amount": {"amount": %q, "currency": "EUR"}%s}`, description, account, amount, tax)
}

// withoutDocument is the JSON of a request without a billing document for
// the customer of company 2000 in EUR with the reason and the items.
func (e env) withoutDocument(reason string, items ...string) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "reason": %q, "items": [%s]}`, e.DE, e.customer, reason,
		strings.Join(items, ", "))
}

// eventsAt are the payloads of the sales event at the version naming id
// under key.
func (e env) eventsAt(t *testing.T, name string, version int, key, id string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: name, Version: version}) {
		if p[key] == id {
			out = append(out, p)
		}
	}
	return out
}

// TestCreditMemoRequestWithoutBillingDocument (V303 acceptance): a goodwill
// request names its company, customer and currency and, per item, what it
// is for, its account and its tax code; it reads back with no billing
// document, sales order or billed amounts; approved and posted, its
// credit memo names no invoice and bears the tax of its codes at their
// rates, the customer's open items fall by its gross and net revenue by
// segment counts it in the customer's segment without a key; it is
// published at .v2 alone, .v1 naming a billing document, and cancelled
// as a request against one is, with no sales order to lock.
func TestCreditMemoRequestWithoutBillingDocument(t *testing.T) {
	e := setup(t)
	before := e.openItems(t)
	created, _ := e.Must(201, "POST", creditRequests, e.withoutDocument("Late delivery", freeItem("Goodwill", "40.00", e.revenue, "A1"),
		freeItem("Freight refunded", "10.00", e.other, "")), "")
	id := created["id"].(string)
	fields(t, created, map[string]any{"status": "open", "currency": "EUR", "legal_entity_id": e.DE.String(), "customer_id": e.customer.String(),
		"reason": "Late delivery"})
	for _, f := range []string{"billing_document_id", "billing_document_number", "sales_order_id", "sales_order_number", "returns_order_id"} {
		if v, ok := created[f]; ok {
			t.Errorf("%s: got %v, want none", f, v)
		}
	}
	if got := freeItems(t, created); got != "Goodwill 40.00 EUR A1; Freight refunded 10.00 EUR -" {
		t.Errorf("items: got %s", got)
	}
	if a := amount(t, created, "net_amount"); a != "50.00 EUR" {
		t.Errorf("net amount: got %s, want 50.00 EUR", a)
	}
	approved, _ := e.Must(200, "POST", creditRequests+"/"+id+":release", "", `"1"`)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	t.Run("its credit memo", func(t *testing.T) {
		memo := e.creditMemoOf(t, posted)
		fields(t, memo, map[string]any{"kind": "credit_memo", "status": "posted", "source_document_id": id})
		if v, ok := memo["reference_invoice_id"]; ok {
			t.Errorf("reference invoice: got %v, want none", v)
		}
		if got := mustJSON(t, []any{memo["tax_amount"], memo["gross_amount"]}); got != `[{"amount":"7.60","currency":"EUR"},{"amount":"57.60","currency":"EUR"}]` {
			t.Errorf("tax and gross: got %s, want 19 percent of 40.00 and the gross", got)
		}
		after := e.openItems(t)
		if want := append(slices.Clone(before), "-57.60 EUR"); !slices.Equal(after, sorted(want)) {
			t.Errorf("open items: got %v, want %v", after, sorted(want))
		}
	})
	t.Run("net revenue by segment", func(t *testing.T) {
		if got := e.creditsBySegment(t, "2026-03-01", "2026-03-31"); got != 5000 {
			t.Errorf("credits: got %d, want 5000", got)
		}
	})
	t.Run("read back", func(t *testing.T) {
		read, _ := e.In(t).Must(200, "GET", creditRequests+"/"+id, "", "")
		if a, b := mustJSON(t, read), mustJSON(t, posted); a != b {
			t.Errorf("read back: got %s, want %s", a, b)
		}
		list, _ := e.In(t).Must(200, "GET", creditRequests+"?customer_id="+e.customer.String(), "", "")
		if its := items(t, list); len(its) != 1 || its[0]["id"] != id {
			t.Errorf("the customer's requests: got %v, want the one", its)
		}
	})
	t.Run("audited and published at v2 alone", func(t *testing.T) {
		e.publishedV2Alone(t, id, approved, posted)
	})
	t.Run("cancelled", func(t *testing.T) {
		cancelled, _ := e.In(t).Must(200, "POST", creditCancelling(id), `{"reason": "Given twice"}`, `"3"`)
		fields(t, cancelled, map[string]any{"status": "cancelled", "cancellation_date": "2026-03-12"})
		if got := e.openItems(t); !slices.Equal(got, before) {
			t.Errorf("open items: got %v, want %v, as before the credit", got, before)
		}
		ev := e.events(t, "credit_memo_request_cancelled", "credit_memo_request_id", id)
		if len(ev) != 1 || ev[0]["billing_document_id"] != nil || ev[0]["sales_order_id"] != nil {
			t.Errorf("CreditMemoRequestCancelled: got %v, want one naming no billing document", ev)
		}
	})
}

// publishedV2Alone checks that the request without a billing document was
// audited at each change and published at .v2, never at .v1.
func (e env) publishedV2Alone(t *testing.T, id string, approved, posted map[string]any) {
	t.Helper()
	for _, action := range []string{"create", "approve", "post"} {
		if n := e.audits(t, "sales.credit_memo_request."+action, id); n != 1 {
			t.Errorf("audit records of %s: got %d, want 1", action, n)
		}
	}
	for _, name := range []string{"credit_memo_request_changed", "credit_memo_request_posted"} {
		if v1 := e.eventsAt(t, name, 1, "credit_memo_request_id", id); len(v1) != 0 {
			t.Errorf("%s.v1: got %d, want none", name, len(v1))
		}
	}
	if changed := e.eventsAt(t, "credit_memo_request_changed", 2, "credit_memo_request_id", id); len(changed) != 2 || changed[1]["status"] != approved["status"] {
		t.Errorf("credit_memo_request_changed.v2: got %v, want created and approved", changed)
	}
	ev := e.eventsAt(t, "credit_memo_request_posted", 2, "credit_memo_request_id", id)
	if len(ev) != 1 {
		t.Fatalf("credit_memo_request_posted.v2: got %d, want 1", len(ev))
	}
	fields(t, ev[0], map[string]any{"billing_document_id": nil, "sales_order_id": nil, "reference_invoice_id": nil,
		"customer_invoice_id": posted["customer_invoice_id"], "journal_entry_number": posted["journal_entry_number"]})
	apitest.NeverPublished(t, e.Tenant, "sales", "Northwind Traders")
}

// freeItems are a request's items, "description amount tax code" each.
func freeItems(t *testing.T, r map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range items(t, r) {
		code, _ := it["tax_code"].(string)
		if code == "" {
			code = "-"
		}
		for _, f := range []string{"billing_item_no", "order_item_no", "billed_quantity", "billed_amount", "quantity"} {
			if _, ok := it[f]; ok {
				t.Errorf("item %v: %s given, want none", it["item_no"], f)
			}
		}
		out = append(out, fmt.Sprintf("%s %s %s", it["description"], amount(t, it, "net_amount"), code))
	}
	return strings.Join(out, "; ")
}

// sorted is the strings sorted.
func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// TestCreditMemoRequestKinds: a request names what its kind names, with a
// billing document or without one, and nothing of the other's; without
// one its company, customer and currency are checked, and each item's
// account, tax code and jurisdiction as a sales order item's are. Each
// refusal names the field and creates nothing.
func TestCreditMemoRequestKinds(t *testing.T) {
	e := setup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	stranger := e.partner(t, "BP70000009", "Not a customer", "active", "supplier")
	goodwill := freeItem("Goodwill", "4.00", e.revenue, "A1")
	free := func(change func(m map[string]any)) string {
		var m map[string]any
		if err := json.Unmarshal([]byte(e.withoutDocument("Goodwill", goodwill)), &m); err != nil {
			t.Fatal(err)
		}
		change(m)
		return mustJSON(t, m)
	}
	item := func(k string, v any) func(map[string]any) {
		return func(m map[string]any) { m["items"].([]any)[0].(map[string]any)[k] = v }
	}
	without := func(k string) func(map[string]any) { return func(m map[string]any) { delete(m, k) } }
	set := func(k string, v any) func(map[string]any) { return func(m map[string]any) { m[k] = v } }
	cases := []struct {
		name, body, code, field string
	}{
		{"a company with a billing document", strings.Replace(byAmount(doc, "Goodwill", "1 1.00"), "{", fmt.Sprintf(`{"legal_entity_id": %q, `, e.DE), 1),
			"sales.credit_memo_request_basis", "legal_entity_id"},
		{"an item's description with a billing document", strings.Replace(byAmount(doc, "Goodwill", "1 1.00"), `"billing_item_no"`, `"description": "x", "billing_item_no"`, 1),
			"sales.credit_memo_request_basis", "items[0].description"},
		{"an item without its billing item", strings.Replace(byAmount(doc, "Goodwill", "1 1.00"), `"billing_item_no": 1, `, "", 1),
			"request.validation_failed", "items[0].billing_item_no"},
		{"a returns order without a billing document", free(set("returns_order_id", uuid.Must(uuid.NewV7()).String())), "sales.credit_memo_request_basis", "returns_order_id"},
		{"a billing item without a billing document", free(item("billing_item_no", 1)), "sales.credit_memo_request_basis", "items[0].billing_item_no"},
		{"no customer", free(without("customer_id")), "request.validation_failed", "customer_id"},
		{"no description", free(func(m map[string]any) { delete(m["items"].([]any)[0].(map[string]any), "description") }), "request.validation_failed", "items[0].description"},
		{"no account", free(func(m map[string]any) { delete(m["items"].([]any)[0].(map[string]any), "account_id") }), "request.validation_failed", "items[0].account_id"},
		{"no reason", free(without("reason")), "request.validation_failed", "reason"},
		{"a company the caller cannot act in", free(set("legal_entity_id", uuid.Must(uuid.NewV7()).String())), "request.reference_not_found", "legal_entity_id"},
		{"an unknown customer", free(set("customer_id", uuid.Must(uuid.NewV7()).String())), "request.reference_not_found", "customer_id"},
		{"a partner that is not a customer", free(set("customer_id", stranger.String())), "sales.customer_not_usable", "customer_id"},
		{"an unknown currency", free(set("currency", "XXZ")), "sales.unknown_currency", "currency"},
		{"an amount in another currency", free(item("net_amount", map[string]any{"amount": "4.00", "currency": "USD"})), "sales.currency_mismatch", "items[0].net_amount.currency"},
		{"an amount of zero", free(item("net_amount", map[string]any{"amount": "0.00", "currency": "EUR"})), "sales.amount_not_positive", "items[0].net_amount.amount"},
		{"a description of white space", free(item("description", "  ")), "request.validation_failed", "items[0].description"},
		{"an account that cannot be posted", free(item("account_id", uuid.Must(uuid.NewV7()).String())), "sales.account_not_postable", "items[0].account_id"},
		{"an unknown tax code", free(item("tax_code", "ZZ")), "sales.unknown_tax_code", "items[0].tax_code"},
		{"a code levying the subdivision without one", free(item("tax_code", "AJ")), "sales.tax_jurisdiction_required", "items[0].tax_jurisdiction"},
		{"a subdivision the code does not levy", free(item("tax_jurisdiction", "DE-BY")), "sales.tax_jurisdiction_not_levied", "items[0].tax_jurisdiction"},
	}
	for _, c := range cases {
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
	t.Run("an amount of three decimals", func(t *testing.T) {
		got := e.In(t).Problem(400, "request.invalid_amount", "POST", creditRequests, free(item("net_amount", map[string]any{"amount": "4.001", "currency": "EUR"})), "")
		if f := field(got); f != "items[0].net_amount.amount" {
			t.Errorf("field: got %v, want items[0].net_amount.amount", f)
		}
	})
	t.Run("a subdivision the code levies, kept", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", creditRequests, free(func(m map[string]any) {
			it := m["items"].([]any)[0].(map[string]any)
			it["tax_code"], it["tax_jurisdiction"] = "AL", "DE-BE"
		}), "")
		if j := items(t, got)[0]["tax_jurisdiction"]; j != "DE-BE" {
			t.Errorf("jurisdiction: got %v, want DE-BE", j)
		}
	})
}

// TestCreditMemoRequestWithoutBillingDocumentFailures: every database
// failure on the way of a request without a billing document, created and
// posted, is an error, never a half-written request.
func TestCreditMemoRequestWithoutBillingDocumentFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t, time.Now())
	account, code := e.revenue, "A1"
	create := func(ctx context.Context) error {
		_, err := h.CreateCreditMemoRequest(ctx, &gen.CreditMemoRequestCreate{LegalEntityID: gen.NewOptUUID(e.DE), CustomerID: gen.NewOptUUID(e.customer),
			Currency: gen.NewOptString("EUR"), Reason: gen.NewOptString("Goodwill"), Items: []gen.CreditMemoRequestItemCreate{{Description: gen.NewOptString("Goodwill"),
				AccountID: gen.NewOptUUID(account), TaxCode: gen.NewOptString(code), NetAmount: gen.Money{Amount: "4.00", Currency: "EUR"}}}},
			gen.CreateCreditMemoRequestParams{})
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "create", create)
	id := e.approvedRequest(t, e.withoutDocument("Goodwill", freeItem("Goodwill", "4.00", account, code)))["id"].(string)
	post := func(ctx context.Context) error {
		_, err := h.PostCreditMemoRequest(ctx, gen.OptCreditMemoRequestPost{}, gen.PostCreditMemoRequestParams{ID: uuid.MustParse(id), IfMatch: `"2"`})
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post", post)
}
