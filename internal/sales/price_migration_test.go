package sales_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// takenOver are three records a migration run takes over (V277): a
// general price, a customer's discount and a surcharge.
func (e env) takenOver() []sales.PriceInput {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2027, 12, 31, 0, 0, 0, 0, time.UTC)
	text := func(s string) *string { return &s }
	ten := int32(10)
	return []sales.PriceInput{
		{LegalEntityID: e.DE, ItemKey: "BRACKET-M8", ConditionType: text("PR00"), Unit: text("EA"), PriceUnit: &ten,
			UnitPrice: &sales.Amount{Value: "99.00", Currency: "EUR"}, ValidFrom: day, ValidTo: &until},
		{LegalEntityID: e.DE, ItemKey: "BRACKET-M8", CustomerID: &e.customer, ConditionType: text("K007"), Percent: text("5"), ValidFrom: day},
		{LegalEntityID: e.DE, ItemKey: "BOLT-M8", ConditionType: text("ZFEE"), Amount: &sales.Amount{Value: "1.50", Currency: "EUR"}, ValidFrom: day},
	}
}

var takenOverRefs = []string{"KONP/1", "KONP/2", "KONP/3"}

// TestPricesTakenOver (V277): a take-over records the records in batches
// of origin sap of at most the bound given, in order, and reads them back
// by id; a record of no id is absent.
func TestPricesTakenOver(t *testing.T) {
	e := setupFixedAmounts(t)
	m := sales.PriceMigration{Endpoints: endpoints(t, time.Now()), Batch: 2}
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		batches, err := m.TakeOver(ctx, e.DE, "Migration run 1", e.takenOver(), takenOverRefs)
		if err != nil {
			return err
		}
		var sizes []int
		var ids []uuid.UUID
		for _, b := range batches {
			sizes, ids = append(sizes, len(b.RecordIDs)), append(ids, b.RecordIDs...)
			if b.Origin != sales.BatchSAP || b.Reason != "Migration run 1" {
				t.Errorf("batch: got origin %s reason %q, want sap, Migration run 1", b.Origin, b.Reason)
			}
		}
		if !slices.Equal(sizes, []int{2, 1}) {
			t.Errorf("batches' records: got %v, want [2 1]", sizes)
		}
		prices, err := m.Prices(ctx, append(slices.Clone(ids), uuid.New()))
		if err != nil {
			return err
		}
		var got []string
		for _, id := range ids {
			p := prices[id]
			got = append(got, fmt.Sprintf("%s %s %v %v %v %v %v", p.ItemKey, *p.ConditionType, p.UnitPrice != nil, p.Percent != nil, p.Amount != nil,
				p.BatchID != nil, p.CustomerID != nil))
		}
		want := []string{"BRACKET-M8 PR00 true false false true false", "BRACKET-M8 K007 false true false true true", "BOLT-M8 ZFEE false false true true false"}
		if !slices.Equal(got, want) || len(prices) != 3 {
			t.Errorf("read back: got %v (%d), want %v", got, len(prices), want)
		}
		tx, _, err := reqctx.Request(ctx)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sales.price_batch WHERE origin = 'sap'`).Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			t.Errorf("batches of origin sap: got %d, want 2", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestPriceTakeOverRefused (V277): one wrong record records nothing and
// names its fields by its reference; a company the caller may not act in
// is refused as a price of it is.
func TestPriceTakeOverRefused(t *testing.T) {
	e := setupFixedAmounts(t)
	m := sales.PriceMigration{Endpoints: endpoints(t, time.Now())}
	ins := e.takenOver()
	ins[1].ConditionType = nil
	ins[2].Amount.Currency = "XXX"
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := m.TakeOver(ctx, e.DE, "r", ins, takenOverRefs)
		return err
	})
	p := problem.From(err)
	if p.Code != "sales.price_takeover_invalid" {
		t.Fatalf("got %v, want sales.price_takeover_invalid", err)
	}
	var fields []string
	for _, f := range p.Errors {
		fields = append(fields, f.Field)
	}
	if !slices.Contains(fields, "KONP/2.percent") || !slices.Contains(fields, "KONP/3.amount.currency") {
		t.Errorf("fields: got %v, want KONP/2.percent and KONP/3.amount.currency among them", fields)
	}
	err = apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := m.TakeOver(ctx, uuid.New(), "r", e.takenOver(), takenOverRefs)
		return err
	})
	if err == nil {
		t.Error("a company of no legal entity: got nil error, want a refusal")
	}
}

// TestPriceTakeOverDatabaseFailures: a take-over and its reading back,
// outside a unit of work and with each database statement failing.
func TestPriceTakeOverDatabaseFailures(t *testing.T) {
	e := setupFixedAmounts(t)
	m := sales.PriceMigration{Endpoints: endpoints(t, time.Now())}
	calls := map[string]func(ctx context.Context) error{
		"take over": func(ctx context.Context) error {
			_, err := m.TakeOver(ctx, e.DE, "r", e.takenOver(), takenOverRefs)
			return err
		},
		"read back": func(ctx context.Context) error {
			_, err := m.Prices(ctx, []uuid.UUID{uuid.New()})
			return err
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
