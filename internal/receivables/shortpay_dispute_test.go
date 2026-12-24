package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestDisputeFromShortPayment (V078 acceptance, ADR-0065 As built V078):
// a receipt pays two invoices short, leaving residuals of 40.00 and
// 5.00, and an earlier case accepted 15.00 of the first; a dispute case
// opened from the payment takes both residuals at what is still owed,
// 25.00 and 5.00, and names the payment; a residual an application of a
// credit on account left is taken from that application's entry; a second case from it is refused, its
// residuals being in the first. A payment that paid in full, one naming
// items as well, an unknown payment and another company's are refused;
// every database failure of opening it is an error.
func TestDisputeFromShortPayment(t *testing.T) {
	e := setupTolerance(t)
	e.Tenant.Grant(t, "collections.dispute.write", e.Tenant.Human)
	e.Tenant.Grant(t, "collections.dispute.read", e.Tenant.Human)
	e.Tenant.Grant(t, "collections.dispute.resolve", e.Tenant.Human)
	first, second := e.invoiced(t, e.customer, "100.00", "2026-03-10"), e.invoiced(t, e.customer, "50.00", "2026-03-10")
	short, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 10500, "2026-03-20").ID, "2026-03-21",
		withResidual(first, "40.00", "short_payment", ""), withResidual(second, "5.00", "disputed", "")), "")
	open := func(payment, more string) string {
		return fmt.Sprintf(`{"legal_entity_id": %q, "incoming_payment_id": %q, "reason": "Paid short: the customer disputes the freight"%s}`, e.DE, payment, more)
	}
	t.Run("database failures", func(t *testing.T) {
		pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
		if err != nil {
			t.Fatal(err)
		}
		h := app.Collections(app.Config{Pages: pages})
		req := &gen.DisputeCaseCreate{LegalEntityID: e.DE, IncomingPaymentID: gen.NewOptUUID(uuid.MustParse(short["id"].(string))), Reason: "Short"}
		call := func(ctx context.Context) error {
			_, err := h.CreateDisputeCase(ctx, req, gen.CreateDisputeCaseParams{})
			return err
		}
		if err := call(context.Background()); err == nil {
			t.Error("outside a unit of work: got nil error, want an error")
		}
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "short payment", call)
	})
	// An earlier case on 15.00 of the first residual, accepted and written off, leaves 25.00 of it owed.
	residual := items(t, short)[0]["residual"].(map[string]any)
	earlier, _ := e.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "reason": "Freight", "fiscal_year": 2026,
		"journal_entry_id": %q, "line_no": %v, "disputed_amount": {"amount": "15.00", "currency": "EUR"}}`, e.DE, residual["journal_entry_id"], residual["line_no"]), "")
	e.Must(200, "POST", "/v1/dispute-cases/"+earlier["id"].(string)+":resolve", `{"resolution": "write_off", "reason": "Freight waived",
		"posting_date": "2026-03-31", "items": [{"item_no": 1, "accepted_amount": {"amount": "15.00", "currency": "EUR"}}]}`, `"1"`)
	got, _ := e.Must(201, "POST", "/v1/dispute-cases", open(short["id"].(string), ""), "")
	fields(t, "the case", got, map[string]any{"status": "open", "incoming_payment_id": short["id"], "incoming_payment_number": short["document_number"],
		"disputed_amount": eur("30.00"), "journal_entry_id": short["journal_entry_id"]})
	lines := items(t, got)
	if len(lines) != 2 {
		t.Fatalf("the case's items: got %v, want the two residuals", lines)
	}
	for i, want := range []string{"25.00 EUR", "5.00 EUR"} {
		if a := amount(t, lines[i], "disputed_amount"); a != want {
			t.Errorf("item %d disputed: got %s, want %s, what is still owed of its residual", i+1, a, want)
		}
	}
	var event map[string]any
	pgtest.Scan(t, `SELECT payload FROM collections.outbox WHERE tenant_id = $1 AND aggregate_id = $2 AND event_type = 'com.example.erp.collections.dispute_case_changed.v1'`,
		[]any{e.Tenant.ID, got["id"]}, &event)
	fields(t, "the event", event, map[string]any{"incoming_payment_id": short["id"], "incoming_payment_number": short["document_number"]})
	e.Problem(409, "collections.dispute_exists", "POST", "/v1/dispute-cases", open(short["id"].(string), ""), "")

	// A residual left by an application of a credit on account is a line of that application's entry.
	credit, _ := e.Must(201, "POST", "/v1/incoming-payments", e.onAccount(e.customer, e.receipt(t, 3000, "2026-03-20").ID), "")
	applied, _ := e.Must(201, "POST", "/v1/incoming-payments/"+credit["id"].(string)+"/applications", fmt.Sprintf(`{"posting_date": "2026-03-23", "items": [%s]}`,
		withResidual(e.invoiced(t, e.customer, "40.00", "2026-03-22"), "10.00", "short_payment", "")), "")
	fromApplication, _ := e.Must(201, "POST", "/v1/dispute-cases", open(credit["id"].(string), ""), "")
	application := applied["applications"].([]any)[0].(map[string]any)
	fields(t, "the case from the application", fromApplication, map[string]any{"journal_entry_id": application["journal_entry_id"],
		"disputed_amount": eur("10.00")})

	full, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, e.receipt(t, 2000, "2026-03-20").ID, "2026-03-21",
		e.invoiced(t, e.customer, "20.00", "2026-03-10")), "")
	for name, c := range map[string]struct {
		body, code string
		status     int
	}{
		"paid in full":    {open(full["id"].(string), ""), "collections.no_short_payment", 422},
		"items as well":   {open(short["id"].(string), `, "items": [{"fiscal_year": 2026, "journal_entry_id": "`+uuid.NewString()+`", "line_no": 1, "disputed_amount": {"amount": "1.00", "currency": "EUR"}}]`), "collections.items_or_item", 422},
		"an item as well": {open(short["id"].(string), `, "line_no": 1`), "collections.items_or_item", 422},
		"none such":       {open(uuid.NewString(), ""), "request.reference_not_found", 422},
		"another company": {fmt.Sprintf(`{"legal_entity_id": %q, "incoming_payment_id": %q, "reason": "x"}`, e.US, short["id"]), "request.reference_not_found", 422},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(c.status, c.code, "POST", "/v1/dispute-cases", c.body, "")
		})
	}
}
