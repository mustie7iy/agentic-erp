package receivables

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// openItems gives refundItems the customer's open items, or fails.
type openItems struct {
	OpenItems
	items []ledger.ReceivableItem
	err   error
}

func (o openItems) Receivable(context.Context, uuid.UUID, []uuid.UUID) ([]ledger.ReceivableItem, error) {
	return o.items, o.err
}

// TestRefundItemsRefused: a refund's items are refused, naming the item,
// when none is named, one is a special G/L item, they are in more than one
// currency or their credits add up to more than an amount holds; a
// failing read of the open items is an error, not a refusal.
func TestRefundItemsRefused(t *testing.T) {
	refs := []ledger.ItemRef{{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}, {FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}}
	dp := "A"
	credit := func(ref ledger.ItemRef, currency string, amount money.Minor) ledger.ReceivableItem {
		return ledger.ReceivableItem{ItemRef: ref, Currency: currency, Exponent: 2, Amount: amount}
	}
	special := credit(refs[0], "EUR", -100)
	special.SpecialGL = &dp
	for name, c := range map[string]struct {
		items []ledger.ReceivableItem
		refs  []ledger.ItemRef
		code  string
	}{
		"no item":            {refs: nil, code: "receivables.refund_items_required"},
		"a down payment":     {items: []ledger.ReceivableItem{special}, refs: refs[:1], code: "receivables.refund_item_special"},
		"two currencies":     {items: []ledger.ReceivableItem{credit(refs[0], "EUR", -100), credit(refs[1], "USD", -100)}, refs: refs, code: "receivables.refund_currency_mismatch"},
		"more than it holds": {items: []ledger.ReceivableItem{credit(refs[0], "EUR", -math.MaxInt64), credit(refs[1], "EUR", -10)}, refs: refs, code: "receivables.amount_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			e := &Endpoints{OpenItems: openItems{items: c.items}}
			_, err := e.refundItems(context.Background(), uuid.New(), RefundInput{Items: c.refs})
			if code := codeOf(err); code != c.code {
				t.Errorf("got %v, want %s", err, c.code)
			}
		})
	}
	down := errors.New("ledger down")
	e := &Endpoints{OpenItems: openItems{err: down}}
	if _, err := e.refundItems(context.Background(), uuid.New(), RefundInput{Items: refs}); !errors.Is(err, down) {
		t.Errorf("open items failing: got %v, want %v", err, down)
	}
}

// methods answers whether a code is a payment method, or fails.
type methods struct {
	ok  bool
	err error
}

func (m methods) IsPaymentMethod(context.Context, uuid.UUID, string) (bool, error) {
	return m.ok, m.err
}

// runs answers which run pays a refund, or fails.
type runs struct {
	run  string
	held bool
	err  error
}

func (r runs) RefundRunOf(context.Context, uuid.UUID, uuid.UUID) (string, bool, error) {
	return r.run, r.held, r.err
}

// TestRefundPorts: a failing payment method check is an error, an active
// method passes; a refund
// a live run pays is refused naming the run; a failing run check is an
// error.
func TestRefundPorts(t *testing.T) {
	down := errors.New("payments down")
	code := "T"
	if err := (&Endpoints{Methods: methods{err: down}}).refundMethod(context.Background(), uuid.New(), &code); !errors.Is(err, down) {
		t.Errorf("method check failing: got %v, want %v", err, down)
	}
	if err := (&Endpoints{Methods: methods{ok: true}}).refundMethod(context.Background(), uuid.New(), &code); err != nil {
		t.Errorf("an active method: got %v, want nil", err)
	}
	r := Refund{ID: uuid.New(), DocumentNumber: "RF1"}
	err := (&Endpoints{Runs: runs{run: "PR7", held: true}}).notInRun(context.Background(), r)
	if code := codeOf(err); code != "receivables.refund_in_payment_run" {
		t.Errorf("held by a run: got %v, want receivables.refund_in_payment_run", err)
	}
	if err := (&Endpoints{Runs: runs{err: down}}).notInRun(context.Background(), r); !errors.Is(err, down) {
		t.Errorf("run check failing: got %v, want %v", err, down)
	}
}

// codeOf is the problem's code, or "" for another error.
func codeOf(err error) string {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}
