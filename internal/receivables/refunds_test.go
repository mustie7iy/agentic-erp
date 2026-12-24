package receivables_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Customer refunds (V011; ADR-0063 As built V011): a customer's open
// credit items requested back, held for the refund, cancelled; their
// payment by a run is the payments context's test (internal/payments).

// refundSetup is setup with the customer_refund number range (RF) and the
// permission to request refunds.
func refundSetup(t *testing.T) env {
	t.Helper()
	e := setupWith(t, func(doc *config.Config) {
		outputCodes("")(doc)
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: receivables.RefundNumberRange, FiscalYear: y,
				Prefix: "RF", First: first, Last: first + 99999})
		}
	})
	e.Tenant.Grant(t, "receivables.refund.request", e.Tenant.Human)
	return e
}

// credit posts a credit memo of the amount, without tax, to the customer
// and returns its open item as a refund names it, with its entry.
func (e env) credit(t *testing.T, customer uuid.UUID, amount string) (string, string) {
	t.Helper()
	memo := e.post(t, e.entered(t, e.memo(customer, "", "2026-03-10", e.item(amount, ""))), "2026-03-12")
	entry := memo["journal_entry_id"].(string)
	var year, line int
	pgtest.Scan(t, `SELECT fiscal_year, line_no FROM ledger.journal_line WHERE tenant_id = $1 AND journal_entry_id = $2 AND partner_id = $3`,
		[]any{e.Tenant.ID, entry, customer}, &year, &line)
	return fmt.Sprintf(`{"fiscal_year": %d, "journal_entry_id": %q, "line_no": %d}`, year, entry, line), entry
}

// refund is the JSON of a refund of company 2000 to the customer of the
// items, with more fields (`, "reference": …`).
func (e env) refund(customer uuid.UUID, more string, items ...string) string {
	body := fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "items": [`, e.DE, customer)
	for i, it := range items {
		if i > 0 {
			body += ", "
		}
		body += it
	}
	return body + "]" + more + "}"
}

// TestRequestRefund (V011 acceptance, receivables side): two credit memos
// of the customer are requested back as one refund, numbered from the RF
// range, its amount their credits; it reads back, lists and is audited
// and published naming the customer by number; its items are reserved for
// it, so a second refund of one is refused; a blank reason is refused;
// cancelled with a reason, the
// items are free again and the cancellation is published; a cancelled
// refund cannot be cancelled again.
func TestRequestRefund(t *testing.T) {
	e := refundSetup(t)
	first, firstEntry := e.credit(t, e.customer, "40.00")
	second, _ := e.credit(t, e.customer, "10.50")
	got, tag := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, `, "reference": "Overpaid"`, first, second), "")
	id := got["id"].(string)
	fields(t, "the refund", got, map[string]any{"status": "requested", "company_code": "2000", "customer_name": "Northwind Traders",
		"customer_number": "BP70000001", "reference": "Overpaid", "amount": eur("50.50"), "version": 1})
	if n, _ := got["document_number"].(string); len(n) < 3 || n[:2] != "RF" {
		t.Errorf("document_number: got %v, want an RF number", got["document_number"])
	}
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	lines := items(t, got)
	if len(lines) != 2 || lines[0]["journal_entry_id"] != firstEntry || amount(t, lines[0], "amount") != "40.00 EUR" || lines[0]["journal_entry_number"] == "" {
		t.Errorf("items: got %v, want the two credits, the first of 40.00 EUR on %s", lines, firstEntry)
	}
	read, _ := e.Must(200, "GET", "/v1/customer-refunds/"+id, "", "")
	fields(t, "read back", read, map[string]any{"document_number": got["document_number"], "status": "requested"})
	page, _ := e.Must(200, "GET", "/v1/customer-refunds?status=requested&customer_id="+e.customer.String(), "", "")
	if listed := items(t, page); len(listed) != 1 || listed[0]["id"] != id {
		t.Errorf("listed: got %v, want the refund", listed)
	}
	fields(t, "the event", e.outboxPayload(t, id, "customer_refund_changed"), map[string]any{"change": "request", "status": "requested",
		"customer_number": "BP70000001", "legal_entity_code": "2000", "item_count": 2})
	var held int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.item_reservation WHERE tenant_id = $1 AND owner_id = $2 AND released_at IS NULL`, []any{e.Tenant.ID, id}, &held)
	if held != 2 {
		t.Errorf("items reserved for the refund: got %d, want 2", held)
	}
	refused, _ := e.Must(409, "POST", "/v1/customer-refunds", e.refund(e.customer, "", first), "")
	if refused["code"] != "ledger.item_reserved" {
		t.Errorf("a second refund of an item: got %v, want ledger.item_reserved", refused["code"])
	}
	e.Problem(422, "receivables.refund_reason_required", "POST", "/v1/customer-refunds/"+id+":cancel", `{"reason": "  "}`, `"1"`)
	e.Problem(412, "request.version_mismatch", "POST", "/v1/customer-refunds/"+id+":cancel", `{"reason": "Stale"}`, `"7"`)
	cancelled, _ := e.Must(200, "POST", "/v1/customer-refunds/"+id+":cancel", `{"reason": "The customer buys again"}`, `"1"`)
	fields(t, "cancelled", cancelled, map[string]any{"status": "cancelled", "cancel_reason": "The customer buys again", "version": 2})
	pgtest.Scan(t, `SELECT count(*) FROM ledger.item_reservation WHERE tenant_id = $1 AND owner_id = $2 AND released_at IS NULL`, []any{e.Tenant.ID, id}, &held)
	if held != 0 {
		t.Errorf("items still reserved after the cancellation: got %d, want 0", held)
	}
	again, _ := e.Must(409, "POST", "/v1/customer-refunds/"+id+":cancel", `{"reason": "Twice"}`, `"2"`)
	if again["code"] != "receivables.invalid_status" {
		t.Errorf("cancelled twice: got %v, want receivables.invalid_status", again["code"])
	}
	// The items are free: a new refund takes one. The list pages by the
	// day requested, the company named once for the page.
	e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", first), "")
	all, _ := e.Must(200, "GET", "/v1/customer-refunds?customer_id="+e.customer.String(), "", "")
	if listed := items(t, all); len(listed) != 2 {
		t.Errorf("listed: got %v, want the cancelled refund and the new one", listed)
	}
	first1, _ := e.Must(200, "GET", "/v1/customer-refunds?page_size=1&customer_id="+e.customer.String(), "", "")
	token, _ := first1["next_page_token"].(string)
	if len(items(t, first1)) != 1 || token == "" {
		t.Fatalf("a page of one: got %v, want one refund and a next page", first1)
	}
	if next, _ := e.Must(200, "GET", "/v1/customer-refunds?page_size=1&customer_id="+e.customer.String()+"&page_token="+token, "", ""); len(items(t, next)) != 1 {
		t.Errorf("the next page: got %v, want the other refund", next)
	}
}

// TestRefundRefusals: a refund is refused for a blank reference, a
// blocked customer, an unknown payment method, an item
// named twice, one that is not the customer's open item, and one that is
// not a credit; a refund of a company the caller may not act in is not
// found.
func TestRefundRefusals(t *testing.T) {
	e := refundSetup(t)
	credit, _ := e.credit(t, e.customer, "40.00")
	invoice := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("10.00", ""))), "2026-03-12")
	debit := fmt.Sprintf(`{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1}`, invoice["journal_entry_id"])
	blocked := e.partner(t, "BP70000002", "Contoso", "blocked", "customer")
	nowhere := fmt.Sprintf(`{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1}`, uuid.New())
	for name, c := range map[string]struct{ body, code string }{
		"blank reference":    {e.refund(e.customer, `, "reference": " "`, credit), "receivables.invalid_reference"},
		"blocked customer":   {e.refund(blocked, "", credit), "receivables.customer_not_usable"},
		"unknown method":     {e.refund(e.customer, `, "payment_method": "Z"`, credit), "receivables.unknown_payment_method"},
		"named twice":        {e.refund(e.customer, "", credit, credit), "receivables.refund_item_twice"},
		"not the customer's": {e.refund(e.customer, "", nowhere), "receivables.refund_item_not_open"},
		"not a credit":       {e.refund(e.customer, "", debit), "receivables.refund_item_not_credit"},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(422, c.code, "POST", "/v1/customer-refunds", c.body, "")
		})
	}
	got, _ := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", credit), "")
	path := "/v1/customer-refunds/" + got["id"].(string)
	elsewhere := e.As(e.Reader(t, "us-only", e.US))
	elsewhere.Problem(404, "request.not_found", "GET", path, "", "")
	if page, _ := elsewhere.Must(200, "GET", "/v1/customer-refunds", "", ""); len(items(t, page)) != 0 {
		t.Errorf("another company's list: got %v, want none", page["items"])
	}
	e.Problem(404, "request.not_found", "GET", "/v1/customer-refunds/"+uuid.NewString(), "", "")
	e.As(e.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", "/v1/customer-refunds", e.refund(e.customer, "", credit), "")
}

// problemCode is the code of the problem err is, or "" for another error.
func problemCode(err error) string {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}

// refundPorts is the payments context's view of the refunds, as the
// composition root wires it.
func refundPorts() receivables.Refunds {
	return receivables.Refunds{LegalEntities: tenancy.Directory{}, Partners: partner.Payees{}}
}

// TestRefundsForPayments: the payments context reads the requested
// refunds due by a date in a currency, one refund and their numbers; it
// records one paid once, again with the same entry harmlessly, and is
// refused another entry or a cancelled refund.
func TestRefundsForPayments(t *testing.T) {
	e := refundSetup(t)
	credit, _ := e.credit(t, e.customer, "40.00")
	got, _ := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", credit), "")
	id := uuid.MustParse(got["id"].(string))
	other, _ := e.credit(t, e.customer, "5.00")
	gone, _ := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", other), "")
	e.Must(200, "POST", "/v1/customer-refunds/"+gone["id"].(string)+":cancel", `{"reason": "No"}`, `"1"`)
	f := refundPorts()
	today := time.Now().UTC()
	var due []receivables.Refund
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		due, err = f.Due(ctx, e.DE, "EUR", today.AddDate(0, 0, 2))
		return err
	}); err != nil || len(due) != 1 || due[0].ID != id {
		t.Fatalf("due: got %v, %v, want the requested refund", due, err)
	}
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		due, err = f.Due(ctx, e.DE, "EUR", today.AddDate(0, 0, -2))
		return err
	}); err != nil || len(due) != 0 {
		t.Errorf("due before it was requested: got %v, %v, want none", due, err)
	}
	var numbers map[uuid.UUID]string
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		numbers, err = f.Numbers(ctx, []uuid.UUID{id, uuid.New()})
		return err
	}); err != nil || numbers[id] != got["document_number"] || len(numbers) != 1 {
		t.Errorf("numbers: got %v, %v, want the refund's alone", numbers, err)
	}
	pay := receivables.RefundPayment{RunID: uuid.New(), RunNumber: "PR1", PaymentID: uuid.New(), EntryYear: 2026, EntryID: uuid.New(), PaidOn: today}
	for _, c := range []struct { // in order: paid first, then the repeats
		name string
		id   uuid.UUID
		pay  receivables.RefundPayment
		code string
	}{
		{"paid", id, pay, ""},
		{"paid again", id, pay, ""},
		{"by another", id, receivables.RefundPayment{RunID: pay.RunID, RunNumber: "PR1", PaymentID: pay.PaymentID, EntryYear: 2026, EntryID: uuid.New(), PaidOn: today}, "receivables.invalid_status"},
		{"cancelled", uuid.MustParse(gone["id"].(string)), pay, "receivables.invalid_status"},
		{"no such refund", uuid.New(), pay, "request.not_found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error { return f.Paid(ctx, c.id, c.pay) })
			if code := problemCode(err); code != c.code {
				t.Errorf("got %v, want %q", err, c.code)
			}
		})
	}
	read, _ := e.Must(200, "GET", "/v1/customer-refunds/"+id.String(), "", "")
	fields(t, "paid", read, map[string]any{"status": "paid", "payment_run_id": pay.RunID.String(), "payment_run_number": "PR1", "journal_entry_id": pay.EntryID.String(), "version": 2})
	var r receivables.Refund
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		r, err = f.Refund(ctx, id)
		return err
	}); err != nil || r.Status != receivables.RefundPaid || len(r.Items) != 1 {
		t.Errorf("refund: got %+v, %v, want it paid with its item", r, err)
	}
}

// TestRefundDatabaseFailures: every database failure of the refund
// operations is an error, never a partial change.
func TestRefundDatabaseFailures(t *testing.T) {
	e := refundSetup(t)
	h := endpoints(t)
	credit, _ := e.credit(t, e.customer, "40.00")
	listed, _ := e.Must(201, "POST", "/v1/customer-refunds", e.refund(e.customer, "", credit), "")
	id := uuid.MustParse(listed["id"].(string))
	_, entry := e.credit(t, e.customer, "7.00")
	item := gen.ClearingItemRef{JournalEntryID: uuid.MustParse(entry)}
	pgtest.Scan(t, `SELECT fiscal_year, line_no FROM ledger.journal_line WHERE tenant_id = $1 AND journal_entry_id = $2 AND partner_id = $3`,
		[]any{e.Tenant.ID, entry, e.customer}, &item.FiscalYear, &item.LineNo)
	memo := e.post(t, e.entered(t, e.memo(e.customer, "", "2026-03-10", e.item("12.00", ""))), "2026-03-12")
	memoID, memoTag := uuid.MustParse(memo["id"].(string)), version(memo)
	f := refundPorts()
	calls := map[string]func(ctx context.Context) error{
		"memo": func(ctx context.Context) error {
			_, err := h.RefundCustomerCreditMemo(ctx, &gen.CustomerCreditMemoRefund{}, gen.RefundCustomerCreditMemoParams{ID: memoID, IfMatch: memoTag})
			return err
		},
		"request": func(ctx context.Context) error {
			_, err := h.CreateCustomerRefund(ctx, &gen.CustomerRefundCreate{LegalEntityID: e.DE, CustomerID: e.customer, Items: []gen.ClearingItemRef{item}},
				gen.CreateCustomerRefundParams{})
			return err
		},
		"cancel": func(ctx context.Context) error {
			_, err := h.CancelCustomerRefund(ctx, &gen.ReasonInput{Reason: "No"}, gen.CancelCustomerRefundParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetCustomerRefund(ctx, gen.GetCustomerRefundParams{ID: id})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListCustomerRefunds(ctx, gen.ListCustomerRefundsParams{})
			return err
		},
		"due": func(ctx context.Context) error {
			_, err := f.Due(ctx, e.DE, "EUR", time.Now().AddDate(0, 0, 1))
			return err
		},
		"refund": func(ctx context.Context) error {
			_, err := f.Refund(ctx, id)
			return err
		},
		"numbers": func(ctx context.Context) error {
			_, err := f.Numbers(ctx, []uuid.UUID{id})
			return err
		},
		"paid": func(ctx context.Context) error {
			return f.Paid(ctx, id, receivables.RefundPayment{RunID: uuid.New(), RunNumber: "PR1", PaymentID: uuid.New(), EntryYear: 2026, EntryID: uuid.New(), PaidOn: time.Now()})
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
