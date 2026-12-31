package receivables_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// soldToParties are what a posted invoice's entry names: the partner of
// its customer line and the customer of its first item's profitability
// segment, "partner / segment customer".
const soldToParties = `SELECT (SELECT l.partner_id::text FROM ledger.journal_line l WHERE l.tenant_id = j.tenant_id AND l.journal_entry_id = j.id AND l.line_no = 1)
	|| ' / ' || (SELECT s.customer_id::text FROM ledger.journal_line l JOIN ledger.profitability_segment s ON s.tenant_id = l.tenant_id
		AND s.id = l.profitability_segment_id WHERE l.tenant_id = j.tenant_id AND l.journal_entry_id = j.id AND l.line_no = 2)
	FROM ledger.journal_entry j WHERE j.id = $1`

// TestInvoiceSoldTo (ADR-0067 As built V251 billing): an invoice another
// context enters from its document to a payer may name the party it sold
// to: the invoice keeps it, its open item is the payer's and its revenue
// is analysed by the party sold to. One naming its own customer as sold
// to names none; only a source document's invoice names one, else it is a
// caller's error.
func TestInvoiceSoldTo(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) {
		outputCodes("")(doc)
		doc.Controlling.ProfitabilitySegments = []config.SegmentChart{{Chart: "2000", SegmentAccounts: []config.AccountRange{{From: "400000"}}}}
	})
	h := endpoints(t)
	payer := e.partner(t, "BP70000009", "Northwind Holdings", "active", "customer")
	e.companyData(t, payer, "NT30")
	in := func(source bool, soldTo *uuid.UUID) receivables.Input {
		v := receivables.Input{LegalEntityID: e.DE, CustomerID: payer, SoldToID: soldTo, InvoiceDate: date(t, "2026-03-10"), Currency: "EUR",
			Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "10.00", Currency: "EUR"}}}}
		if source {
			v.Source = &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100251"}
		}
		return v
	}
	// post enters and posts the invoice and reads its entry's parties, in a request rolled back.
	post := func(in receivables.Input) (v receivables.Invoice, parties string, err error) {
		err = e.inRequest(t, func(ctx context.Context) error {
			var err error
			if v, err = h.CreateInvoice(ctx, in); err != nil {
				return err
			}
			if v, err = h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, nil); err != nil {
				return err
			}
			tx, _, err := reqctx.Request(ctx)
			if err != nil {
				return err
			}
			return tx.QueryRow(ctx, soldToParties, *v.EntryID).Scan(&parties)
		})
		return v, parties, err
	}
	t.Run("sold to the customer, paid by the payer", func(t *testing.T) {
		v, parties, err := post(in(true, &e.customer))
		if err != nil {
			t.Fatal(err)
		}
		if v.SoldToID == nil || *v.SoldToID != e.customer || v.SoldTo() != e.customer {
			t.Errorf("the invoice's sold-to party: got %v, want %s", v.SoldToID, e.customer)
		}
		if want := payer.String() + " / " + e.customer.String(); parties != want {
			t.Errorf("the entry's partner / revenue customer: got %s, want %s", parties, want)
		}
	})
	t.Run("sold to its own customer", func(t *testing.T) {
		v, parties, err := post(in(true, &payer))
		if err != nil {
			t.Fatal(err)
		}
		if v.SoldToID != nil || v.SoldTo() != payer {
			t.Errorf("the invoice's sold-to party: got %v, want none, the customer", v.SoldToID)
		}
		if want := payer.String() + " / " + payer.String(); parties != want {
			t.Errorf("the entry's partner / revenue customer: got %s, want %s", parties, want)
		}
	})
	t.Run("without a source document", func(t *testing.T) {
		_, _, err := post(in(false, &e.customer))
		if err == nil || !strings.Contains(err.Error(), "which only a source document's invoice names") {
			t.Errorf("got %v, want a caller's error", err)
		}
	})
}

// TestReverseChargeToTheSoldToParty (ADR-0067 As built V251 billing): a
// supply under the reverse charge is posted when the party sold to is
// registered, whoever pays; and refused, naming the party sold to, when
// it is not, a registered payer notwithstanding: the registration that
// counts stays the one it was before the payer was split off.
func TestReverseChargeToTheSoldToParty(t *testing.T) {
	e := uaeEnvOn(t, "2026.13", nil)
	h := endpoints(t)
	payer := e.partner(t, "BP70000009", "Gulf Holdings", "active", "customer")
	companyIn(t, e, payer)
	gt, gtin := "DL8.48.8.2", "4006381333931"
	code := "DRS"
	posting := func(soldTo uuid.UUID) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			v, err := h.CreateInvoice(ctx, receivables.Input{LegalEntityID: e.le, CustomerID: payer, SoldToID: &soldTo, InvoiceDate: date(t, "2026-03-10"),
				Currency: e.currency, Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100252"},
				Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "4000.00", Currency: e.currency}, TaxCode: &code,
					GoodsType: &gt, GTIN: &gtin}}})
			if err != nil {
				return err
			}
			_, err = h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, nil)
			return err
		}
	}
	post := func(soldTo uuid.UUID) error { return e.inRequest(t, posting(soldTo)) }
	unregistered := e.partner(t, "BP70000010", "Oasis Traders", "active", "customer")
	apitest.TaxIdentifier(t, e.Tenant.ID, payer, e.Tenant.Human.ID, "AE_VAT_TRN", "100000000000204")
	t.Run("an unregistered party sold to, a registered payer", func(t *testing.T) {
		err := post(unregistered)
		p := problem.From(err)
		if p.Code != "receivables.reverse_charge_recipient_unregistered" || !strings.Contains(p.Detail, "customer BP70000010 holds no UAE tax registration number") {
			t.Errorf("got %v, want 422 receivables.reverse_charge_recipient_unregistered naming BP70000010", err)
		}
	})
	apitest.TaxIdentifier(t, e.Tenant.ID, e.customer, e.Tenant.Human.ID, "AE_VAT_TRN", "100000000000103")
	t.Run("a registered party sold to", func(t *testing.T) {
		if err := post(e.customer); err != nil {
			t.Errorf("got %v, want it posted", err)
		}
	})
	t.Run("the database failing", func(t *testing.T) {
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post", posting(e.customer))
	})
}

// companyIn sets the partner up in the UAE company on its receivables
// account with the customer's term.
func companyIn(t *testing.T, e discountEnv, partner uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'SK14', $5, $5)`, e.Tenant.ID, partner, e.le, e.receivable, e.Tenant.Human.ID)
}

// TestDifferenceMemoKeepsTheSoldToParty (ADR-0067 As built V251 billing):
// a payer's short payment of an invoice sold to another party, a price
// reduced after it, credits the invoice by a memo to the payer that keeps
// the party sold to, as the invoice it corrects does.
func TestDifferenceMemoKeepsTheSoldToParty(t *testing.T) {
	e := setupCredits(t)
	payer := e.partner(t, "BP70000009", "Northwind Holdings", "active", "customer")
	e.companyData(t, payer, "NT30")
	h := endpoints(t)
	code, posted := "A1", date(t, "2026-03-10")
	var invoice receivables.Invoice
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		v, err := h.CreateInvoice(ctx, receivables.Input{LegalEntityID: e.DE, CustomerID: payer, SoldToID: &e.customer, InvoiceDate: date(t, "2026-03-10"),
			Currency: "EUR", PostingDate: &posted, Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "BD100253"},
			Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "100.00", Currency: "EUR"}, TaxCode: &code}}})
		if err != nil {
			return err
		}
		invoice, err = h.PostInvoice(ctx, v.ID, func(int32) error { return nil }, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.Must(201, "POST", "/v1/incoming-payments", e.payment(payer, e.receipt(t, 10900, "2026-03-20").ID, "2026-03-21",
		withResidual(itemRef(invoice.EntryID.String(), 1), "10.00", "price_cut", "Agreed by phone")), "")
	memo, _ := items(t, got)[0]["credit_memo"].(map[string]any)
	if memo == nil {
		t.Fatalf("item 1: got %v, want its credit memo", items(t, got)[0])
	}
	var customer, soldTo uuid.UUID
	pgtest.Scan(t, `SELECT customer_id, sold_to_id FROM receivables.customer_invoice WHERE id = $1`, []any{memo["customer_invoice_id"]}, &customer, &soldTo)
	if customer != payer || soldTo != e.customer {
		t.Errorf("the memo's customer and sold-to party: got %s and %s, want the payer %s and the customer %s", customer, soldTo, payer, e.customer)
	}
}
