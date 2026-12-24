package receivables_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// TestInvoiceTaxDate: an invoice another context enters from a source
// document may give a tax date before its invoice date, the date of
// supply its billing document's rule gave (ADR-0067 As built V294): the
// invoice keeps it, its tax is calculated at that date's rates and its
// entry and tax items carry it, so it is reported in that date's return
// period; an invoice that gives none, and one a person enters, has its
// invoice date as its tax date. Only a source document's invoice gives
// one, never after its invoice date: anything else is a caller's error.
func TestInvoiceTaxDate(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	code := "A1"
	in := func(source, invoiced string, taxDate *time.Time) receivables.Input {
		v := receivables.Input{LegalEntityID: e.DE, CustomerID: e.customer, InvoiceDate: date(t, invoiced), Currency: "EUR", TaxDate: taxDate,
			Items: []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "10.00", Currency: "EUR"}, TaxCode: &code}}}
		if source != "" {
			v.Source = &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: source}
		}
		return v
	}
	// post enters and posts the invoice, and reads its entry's tax date and its tax items' dates, in a request rolled back.
	post := func(in receivables.Input) (v receivables.Invoice, dates string, err error) {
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
			return tx.QueryRow(ctx, `SELECT j.tax_date::text || ' ' || (SELECT string_agg(DISTINCT i.tax_date::text, ',') FROM ledger.tax_item i
					WHERE i.tenant_id = j.tenant_id AND i.journal_entry_id = j.id)
				FROM ledger.journal_entry j WHERE j.id = $1`, *v.EntryID).Scan(&dates)
		})
		return v, dates, err
	}
	supplied := date(t, "2026-03-05")
	t.Run("a source document's tax date", func(t *testing.T) {
		v, dates, err := post(in("BD100294", "2026-03-10", &supplied))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.TaxDate.Format(time.DateOnly) + " " + v.InvoiceDate.Format(time.DateOnly); got != "2026-03-05 2026-03-10" {
			t.Errorf("the invoice's tax and invoice date: got %s, want 2026-03-05 2026-03-10", got)
		}
		if dates != "2026-03-05 2026-03-05" {
			t.Errorf("the entry's tax date and its tax items': got %s, want 2026-03-05 2026-03-05", dates)
		}
	})
	t.Run("none given", func(t *testing.T) {
		v, dates, err := post(in("BD100295", "2026-03-10", nil))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.TaxDate.Format(time.DateOnly); got != "2026-03-10" || dates != "2026-03-10 2026-03-10" {
			t.Errorf("the tax date, and the entry's and its items': got %s, %s; want the invoice date, 2026-03-10", got, dates)
		}
	})
	t.Run("a person's invoice", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/customer-invoices", e.invoice(e.customer, "2026-03-10", e.item("10.00", "A1")), "")
		if got["tax_date"] != "2026-03-10" {
			t.Errorf("tax_date: got %v, want 2026-03-10, the invoice date", got["tax_date"])
		}
	})
	t.Run("the tax date's rates", func(t *testing.T) {
		// A1 has a rate from 2026-01-01: an invoice of January with a date of supply in December 2025 is taxed at none.
		before := date(t, "2025-12-20")
		_, _, err := post(in("BD100296", "2026-01-05", &before))
		if p := problem.From(err); p.Code != "receivables.unknown_tax_code" {
			t.Errorf("a tax date without the code's rate: got %v, want 422 receivables.unknown_tax_code", err)
		}
	})
	for name, c := range map[string]receivables.Input{
		"a tax date without a source document": in("", "2026-03-10", &supplied),
		"a tax date after the invoice date":    in("BD100297", "2026-03-01", &supplied),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := post(c)
			if err == nil || !strings.Contains(err.Error(), "only a source document's invoice on or after it gives") {
				t.Errorf("got %v, want a caller's error", err)
			}
		})
	}
}
