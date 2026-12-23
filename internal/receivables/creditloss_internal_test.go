package receivables

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestLossRunArithmetic: what no ledger holds and the computation still
// answers (V020). A down payment is no receivable and is left out, as is
// an item of nothing; sums out of range are refused as
// receivables.amount_too_large, a bucket's, a customer's line and the
// run's total alike; a rate the calculator cannot read fails the run.
func TestLossRunArithmetic(t *testing.T) {
	key := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	m := LossMatrix{Days: []int32{30}, Rates: []string{"1", "2", "3"}}
	a := "A"
	item := func(customer uuid.UUID, amount money.Minor) ledger.ReceivableItem {
		return ledger.ReceivableItem{PartnerID: customer, DocumentDate: key, AmountLC: amount}
	}
	t.Run("a down payment and an item of nothing", func(t *testing.T) {
		dp := item(uuid.New(), 1000)
		dp.SpecialGL = &a
		lines, err := provide([]ledger.ReceivableItem{dp, item(uuid.New(), 0)}, key, m)
		if err != nil || len(lines) != 0 {
			t.Errorf("got %v and %v, want no line", lines, err)
		}
	})
	tooBig := func(t *testing.T, what string, err error) {
		t.Helper()
		if p := problem.From(err); p.Code != "receivables.amount_too_large" {
			t.Errorf("%s: got %v, want receivables.amount_too_large", what, err)
		}
	}
	t.Run("a bucket out of range", func(t *testing.T) {
		c := uuid.New()
		_, err := provide([]ledger.ReceivableItem{item(c, math.MaxInt64), item(c, 1)}, key, m)
		tooBig(t, "debits", err)
		_, err = provide([]ledger.ReceivableItem{item(c, -math.MaxInt64), item(c, -1), item(c, -1)}, key, m)
		tooBig(t, "credits", err)
	})
	t.Run("the run's total out of range", func(t *testing.T) {
		lines := []LossLine{{Customer: uuid.New(), LossSum: LossSum{Items: 1, Open: math.MaxInt64}},
			{Customer: uuid.New(), LossSum: LossSum{Items: 1, Open: 1}}}
		tooBig(t, "total", insertLossRun(context.Background(), nil, reqctx.Principal{}, LossRun{}, lines))
	})
	t.Run("a rate the calculator cannot read", func(t *testing.T) {
		bad := m
		bad.Rates = []string{"a lot", "2", "3"}
		_, err := provide([]ledger.ReceivableItem{item(uuid.New(), 100)}, key, bad)
		var p *problem.Problem
		if err == nil || errors.As(err, &p) {
			t.Errorf("got %v, want an error that is no refusal", err)
		}
	})
	t.Run("a proposal out of range", func(t *testing.T) {
		c := uuid.New()
		_, err := proposeRows([]ledger.ReceivableItem{item(c, math.MaxInt64), item(c, 1)}, history{}, key, m.Days, nil)
		tooBig(t, "proposal", err)
	})
}

// TestLossRunNetting (V020): a customer's credits are set against its
// debits from the oldest bucket to the newest before the rates, and a
// credit beyond the debits is left aside: the allowance is never
// negative.
func TestLossRunNetting(t *testing.T) {
	key := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	m := LossMatrix{Days: []int32{30, 60}, Rates: []string{"1", "10", "50", "100"}}
	// Due on the document date: 10 days past due is bucket 1, 70 bucket 3.
	item := func(customer uuid.UUID, amount money.Minor, overdue int) ledger.ReceivableItem {
		return ledger.ReceivableItem{PartnerID: customer, DocumentDate: key.AddDate(0, 0, -overdue), AmountLC: amount}
	}
	show := func(lines []LossLine) string {
		var b strings.Builder
		for _, l := range lines {
			fmt.Fprintf(&b, "%d: %d-%d=%d at %s → %d; ", l.Bucket, l.Open, l.Credit, l.Base, l.Rate, l.Allowance)
		}
		return b.String()
	}
	c := uuid.New()
	for _, tc := range []struct {
		name  string
		items []ledger.ReceivableItem
		want  string
	}{
		{"oldest first", []ledger.ReceivableItem{item(c, 100, 10), item(c, 100, 70), item(c, -150, 0)},
			"1: 100-50=50 at 10 → 5; 3: 100-100=0 at 100 → 0; "},
		{"more credit than debit", []ledger.ReceivableItem{item(c, 120, 10), item(c, 80, 70), item(c, -500, 0)},
			"1: 120-120=0 at 10 → 0; 3: 80-80=0 at 100 → 0; "},
		{"no credit", []ledger.ReceivableItem{item(c, 333, 0)}, "0: 333-0=333 at 1 → 3; "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := provide(tc.items, key, m)
			if err != nil {
				t.Fatal(err)
			}
			if got := show(lines); got != tc.want {
				t.Errorf("lines: got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestProposalAfterEarlierWriteOffs (V020): an item partly written off by
// the cohort date counts at what was left of it, and a later write-off
// counts at most that.
func TestProposalAfterEarlierWriteOffs(t *testing.T) {
	key := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	it := ledger.ReceivableItem{ItemRef: ledger.ItemRef{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1}, PartnerID: uuid.New(), DocumentDate: key,
		AmountLC: 100}
	rows, err := proposeRows([]ledger.ReceivableItem{it}, history{before: map[ledger.ItemRef]money.Minor{it.ItemRef: 30},
		after: map[ledger.ItemRef]money.Minor{it.ItemRef: 90}}, key, []int32{30}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := rows[0].Buckets[0]
	if b.Open != 70 {
		t.Errorf("open: got %d, want 70", b.Open)
	}
	if b.WrittenOff != 70 {
		t.Errorf("written off: got %d, want 70", b.WrittenOff)
	}
	if b.Proposed != "100.000" {
		t.Errorf("proposed: got %s, want 100.000", b.Proposed)
	}
}
