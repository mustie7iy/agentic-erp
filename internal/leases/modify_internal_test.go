package leases

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// TestRemeasureByHand (V093, V105; ADR-0073 §12): three yearly payments of
// 100.00 in arrears at 10 percent (TestScheduleByHand: closing liabilities
// 173.55, 90.91, 0; the right-of-use asset 248.69 depreciated 82.90,
// 82.90, 82.89), changed from line 2, worked by hand.
//
//   - The rent raised to 120.00 (a reassessment of the payments at the
//     unchanged rate): 120/1.1 + 120/1.1² = 208.264…, rounded 208.26, less
//     the 173.55 before is 34.71, added to the asset's carrying amount
//     165.79: 200.50, depreciated 100.25 a year over the two years left.
//   - The term cut to two years (a modification at 10 percent): one of the
//     two intervals left is taken away, half: the liability less 86.78
//     (173.55/2 rounded half away), the asset less 82.90 (165.79/2), a gain
//     of 3.88; the liability is then 100/1.1 = 90.91, 4.14 above the 86.77
//     left, which the asset takes: 87.03.
//   - The rent cut to 0.01 from line 3 (a reassessment): the liability
//     falls from 90.91 to 0.01, by 90.90, more than the asset's 82.89,
//     which goes to zero; the 8.01 over is a gain (IFRS 16.39).
func TestRemeasureByHand(t *testing.T) {
	tm, payments := lease(12, 3, Arrears, 10000)
	c := Contract{TermMonths: 36, PaymentAmount: 10000, AnnualRate: "10", Payments: payments, Timing: Arrears, Frequency: "yearly", PaymentPosting: PostedByInvoice,
		CommencementDate: tm.Commencement, ScheduleVersion: 1}
	s := tm.Schedule(payments, big.NewRat(10, 1))
	two := int32(24)
	cases := []struct {
		name, kind string
		from       int
		term       *int32
		amount     int64
		want       string // before/after liability, asset, profit or loss
		lines      string
	}{
		{"rent raised", KindReassessment, 1, nil, 12000, "17355/20826 16579/20050 0", "20826/12000/2083/10909 10025 10025, 10909/12000/1091/0 10025 0"},
		{"term cut", KindModification, 1, &two, 10000, "17355/9091 16579/8703 388", "9091/10000/909/0 8703 0"},
		{"rent cut below the asset", KindReassessment, 2, nil, 1, "9091/1 8289/0 801", "1/1/0/0 0 0"},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			ch := Change{Kind: k.kind, Effective: s.Lines[k.from].Start, From: s.Lines[k.from].Start, TermMonths: k.term}
			if k.kind == KindModification {
				rate := "10"
				ch.Rate = &rate
			}
			revised, rate, err := revisedTerms(c, ch, k.from)
			if err != nil {
				t.Fatal(err)
			}
			r := remeasure(c, s, ch, revised, rate, money.Minor(k.amount), k.from)
			m := r.m
			if got := fmt.Sprintf("%d/%d %d/%d %d", m.LiabilityBefore, m.LiabilityAfter, m.RightOfUseBefore, m.RightOfUseAfter, m.ProfitOrLoss); got != k.want {
				t.Errorf("figures: got %s, want %s", got, k.want)
			}
			if got := lines(Schedule{Lines: r.lines[k.from:]}); got != k.lines {
				t.Errorf("remeasured lines: got %s, want %s", got, k.lines)
			}
			if got, want := lines(Schedule{Lines: r.lines[:k.from]}), lines(Schedule{Lines: s.Lines[:k.from]}); got != want {
				t.Errorf("earlier lines: got %s, want them as they were, %s", got, want)
			}
			if got, want := m.FirstLine, int32(k.from+1); got != want {
				t.Errorf("first line: got %d, want %d", got, want)
			}
		})
	}
}

// TestNextStart (V093): the first day the next change can apply from is
// the interval after the last posted, or none when every line is posted.
func TestNextStart(t *testing.T) {
	tm, payments := lease(12, 3, Arrears, 10000)
	s := tm.Schedule(payments, big.NewRat(10, 1))
	for posted, want := range map[int32]string{1: "2027-01-01", 3: "none: every line is posted"} {
		if got := nextStart(s, posted); got != want {
			t.Errorf("after line %d: got %s, want %s", posted, got, want)
		}
	}
	if got := s.Lines[1].Start; !got.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("line 2 starts: got %s, want 2027-01-01", got)
	}
}

// fakeLedger answers every account determination key with an account and
// keeps what is posted.
type fakeLedger struct{ posted []ledger.Posting }

func (*fakeLedger) Determination(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return uuid.New(), true, nil
}

func (*fakeLedger) LedgerBalance(context.Context, uuid.UUID, *uuid.UUID, uuid.UUID, time.Time) (ledger.LedgerBalance, bool, error) {
	return ledger.LedgerBalance{}, false, nil
}

func (f *fakeLedger) Post(_ context.Context, in ledger.Posting) (ledger.Entry, error) {
	f.posted = append(f.posted, in)
	return ledger.Entry{ID: uuid.New(), FiscalYear: 2026, DocumentNumber: "1"}, nil
}

func (*fakeLedger) Postable(context.Context, uuid.UUID, time.Time) error { return nil }

// TestPostRemeasurementLines (V105; ADR-0073 §12): a loss is debited on the
// contract's cost center and a gain credited on none; a remeasurement
// that moves neither the asset nor the liability posts nothing. The model
// gives a loss only when the asset's carrying amount exceeds the
// liability, which no contract built so far reaches, so its lines are
// checked here on the ledger's ports alone.
func TestPostRemeasurementLines(t *testing.T) {
	center := uuid.New()
	c := Contract{DocumentNumber: "LC1", CostCenterID: center, Currency: "EUR"}
	cases := []struct {
		name string
		m    Modification
		want string // account index, amount, cost center per line
	}{
		{"a loss", Modification{LiabilityBefore: 100, LiabilityAfter: 50, RightOfUseBefore: 120, RightOfUseAfter: 60, ProfitOrLoss: -10},
			"-60 false, 50 false, 10 true"},
		{"a gain", Modification{LiabilityBefore: 100, LiabilityAfter: 50, RightOfUseBefore: 40, RightOfUseAfter: 0, ProfitOrLoss: 10},
			"-40 false, 50 false, -10 false"},
		{"the liability alone", Modification{LiabilityBefore: 100, LiabilityAfter: 90, RightOfUseBefore: 0, RightOfUseAfter: 0, ProfitOrLoss: 10},
			"10 false, -10 false"},
		{"nothing moved", Modification{LiabilityBefore: 100, LiabilityAfter: 100, RightOfUseBefore: 80, RightOfUseAfter: 80}, ""},
	}
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) {
			f := &fakeLedger{}
			e := &Endpoints{Accounts: f, Postings: f}
			m := k.m
			if err := e.postRemeasurement(t.Context(), c, tenancy.Entity{Code: "2000"}, &m); err != nil {
				t.Fatal(err)
			}
			var lines []string
			for _, p := range f.posted {
				for _, l := range p.Lines {
					lines = append(lines, fmt.Sprintf("%d %t", l.Amount, l.CostCenterID != nil && *l.CostCenterID == center))
				}
			}
			if got := strings.Join(lines, ", "); got != k.want {
				t.Errorf("lines: got %s, want %s", got, k.want)
			}
			if got, want := m.EntryID != nil, k.want != ""; got != want {
				t.Errorf("entry named: got %t, want %t", got, want)
			}
		})
	}
}
