package receivables_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// linked enters and posts a memo of 5.00 from a fresh source document,
// naming the reference when one is given.
func (e env) linked(t *testing.T, kind string, reference *uuid.UUID) receivables.Invoice {
	t.Helper()
	h := endpoints(t)
	var v receivables.Invoice
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		day := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
		in := receivables.Input{LegalEntityID: e.DE, CustomerID: e.customer, Kind: kind, ReferenceInvoiceID: reference, InvoiceDate: day, Currency: "EUR",
			Items:  []receivables.ItemInput{{AccountID: e.revenue, Net: receivables.Amount{Value: "5.00", Currency: "EUR"}}},
			Source: &receivables.Source{ID: uuid.Must(uuid.NewV7()), Number: "CR100001"}}
		var err error
		if v, err = h.CreateInvoice(ctx, in); err != nil {
			return err
		}
		v, err = h.PostInvoice(ctx, v.ID, etag.IfMatch(`"1"`), &day)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestClearLinked (V307b): a posted debit memo entered from a source
// document and naming a credit memo clears against it, both open items
// at once; a debit memo naming none, one naming an invoice, and a
// document that does not exist are errors; outside a unit of work it
// fails.
func TestClearLinked(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	clear := func(id uuid.UUID) error {
		return apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error { return h.ClearLinked(ctx, id) })
	}
	credit := e.linked(t, receivables.KindCreditMemo, nil)
	debit := e.linked(t, receivables.KindDebitMemo, &credit.ID)
	invoice := e.linked(t, receivables.KindInvoice, nil)
	for _, c := range []struct {
		name string
		id   uuid.UUID
		want string
	}{
		{"a debit memo naming none", e.linked(t, receivables.KindDebitMemo, nil).ID, "is not a posted debit memo naming"},
		{"a debit memo naming an invoice", e.linked(t, receivables.KindDebitMemo, &invoice.ID).ID, "which is not a posted credit memo"},
		{"no such document", uuid.Must(uuid.NewV7()), "No customer invoice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := clear(c.id); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
	if err := h.ClearLinked(context.Background(), debit.ID); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	if err := clear(debit.ID); err != nil {
		t.Fatalf("the credit memo's tax invoice: got %v, want it cleared", err)
	}
	for _, v := range []receivables.Invoice{credit, debit} {
		var cleared bool
		if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
			cleared, err = ledger.Postings{}.IsCleared(ctx, *v.EntryYear, *v.EntryID)
			return err
		}); err != nil || !cleared {
			t.Errorf("%s %s cleared: got %v, %v, want true", v.Kind, v.DocumentNumber, cleared, err)
		}
	}
	if err := clear(debit.ID); err == nil {
		t.Error("cleared again: got nil error, want the items no longer open refused")
	}
}

// TestInvoiceLocks (V307b): LockedInvoice holds the invoice's row for
// update and SharedInvoice for share to the end of the transaction, so a
// rendering and a cancellation of one memo run one after the other: while
// either is held, another transaction cannot take the row for update.
func TestInvoiceLocks(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	v := e.linked(t, receivables.KindCreditMemo, nil)
	for name, read := range map[string]func(ctx context.Context) (receivables.Invoice, error){
		"for update": func(ctx context.Context) (receivables.Invoice, error) { return h.LockedInvoice(ctx, v.ID) },
		"for share":  func(ctx context.Context) (receivables.Invoice, error) { return receivables.SharedInvoice(ctx, v.ID) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				got, err := read(ctx)
				if err != nil {
					return err
				}
				if got.ID != v.ID {
					t.Errorf("read: got %s, want %s", got.ID, v.ID)
				}
				var n int
				err = pgtest.Admin(t).QueryRow(context.Background(), `SELECT 1 FROM receivables.customer_invoice WHERE id = $1 FOR UPDATE NOWAIT`, v.ID).Scan(&n)
				var pg *pgconn.PgError
				if !errors.As(err, &pg) || pg.Code != "55P03" {
					t.Errorf("another transaction's lock: got %v, want lock_not_available", err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
	for name, read := range map[string]func(ctx context.Context) (receivables.Invoice, error){
		"for update": func(ctx context.Context) (receivables.Invoice, error) { return h.LockedInvoice(ctx, v.ID) },
		"for share":  func(ctx context.Context) (receivables.Invoice, error) { return receivables.SharedInvoice(ctx, v.ID) },
	} {
		if _, err := read(context.Background()); err == nil {
			t.Errorf("%s outside a unit of work: got nil error, want an error", name)
		}
	}
}
