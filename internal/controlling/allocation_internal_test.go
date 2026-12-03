package controlling

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// TestBasisPoints: a percentage is read exactly, above 0 and at most 100
// with up to two decimals, and shown with two.
func TestBasisPoints(t *testing.T) {
	for in, want := range map[string]int32{"60": 6000, "40.0": 4000, "33.33": 3333, "100": 10000, "100.00": 10000, "0.01": 1,
		"0": 0, "0.00": 0, "100.01": 0, "33.333": 0, "-5": 0, "abc": 0, "": 0} {
		t.Run(in, func(t *testing.T) {
			got, ok := basisPoints(in)
			if got != want || ok != (want != 0) {
				t.Errorf("basis points of %q: got %d %v, want %d %v", in, got, ok, want, want != 0)
			}
		})
	}
	if got := percent(3305); got != "33.05" {
		t.Errorf("percent of 3305 basis points: got %s, want 33.05", got)
	}
}

// lineOf is a posting line as "account amount center", by the names given.
func lineOf(l ledger.PostingLine, names map[uuid.UUID]string) string {
	return fmt.Sprintf("%s %d %s", names[l.AccountID], l.Amount, names[*l.CostCenterID])
}

// TestDistributionLines: per account the sender is credited with its cost
// and the receivers are debited with shares that add up to it to the
// minor unit; a share that rounds to nothing has no line; a credit
// balance moves as one; a total beyond an amount is an error.
func TestDistributionLines(t *testing.T) {
	s, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	x, y := uuid.New(), uuid.New()
	names := map[uuid.UUID]string{s: "S", a: "A", b: "B", c: "C", x: "x", y: "y"}
	thirds := cycle{SenderID: s, Receivers: []cycleReceiver{{CostCenterID: a, ShareBP: 3333}, {CostCenterID: b, ShareBP: 3333}, {CostCenterID: c, ShareBP: 3334}}}
	sixty := cycle{SenderID: s, Receivers: []cycleReceiver{{CostCenterID: a, ShareBP: 6000}, {CostCenterID: b, ShareBP: 4000}}}
	for name, tc := range map[string]struct {
		cycle cycle
		costs []accountCost
		want  string
		total money.Minor
	}{
		"sixty and forty of an odd cent": {sixty, []accountCost{{AccountID: x, Amount: 10001}}, "x -10001 S; x 6001 A; x 4000 B", 10001},
		"thirds of a hundred and one":    {thirds, []accountCost{{AccountID: x, Amount: 10001}}, "x -10001 S; x 3333 A; x 3333 B; x 3335 C", 10001},
		"one cent goes to one receiver":  {sixty, []accountCost{{AccountID: x, Amount: 1}}, "x -1 S; x 1 A", 1},
		"a credit balance moves as one":  {sixty, []accountCost{{AccountID: x, Amount: -10001}}, "x 10001 S; x -6001 A; x -4000 B", -10001},
		"each account on its own": {sixty, []accountCost{{AccountID: x, Amount: 500}, {AccountID: y, Amount: -100}},
			"x -500 S; x 300 A; x 200 B; y 100 S; y -60 A; y -40 B", 400},
	} {
		t.Run(name, func(t *testing.T) {
			lines, total, err := distributionLines(tc.cycle, tc.costs, fixedWeights(tc.cycle))
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(lines))
			perAccount := map[uuid.UUID]money.Minor{}
			for i, l := range lines {
				got[i] = lineOf(l, names)
				perAccount[l.AccountID] += l.Amount
			}
			if s := strings.Join(got, "; "); s != tc.want {
				t.Errorf("lines: got %s, want %s", s, tc.want)
			}
			if total != tc.total {
				t.Errorf("total: got %d, want %d", total, tc.total)
			}
			for account, sum := range perAccount {
				if sum != 0 {
					t.Errorf("account %s: got a balance of %d, want 0", names[account], sum)
				}
			}
		})
	}
	_, _, err := distributionLines(sixty, []accountCost{{AccountID: x, Amount: math.MaxInt64}, {AccountID: y, Amount: 1}}, fixedWeights(sixty))
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a total beyond an amount: got %v, want an overflow", err)
	}
	// The most negative amount has no magnitude an amount can hold.
	_, _, err = distributionLines(sixty, []accountCost{{AccountID: x, Amount: math.MinInt64}}, fixedWeights(sixty))
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("shares of a cost beyond an amount: got %v, want an overflow", err)
	}
}

// TestAssessmentLines: the sender is credited with the total of its costs
// and the receivers are debited with shares that add up to it to the
// minor unit, all on the assessment account; a share that rounds to
// nothing has no line; a credit total is charged as one; costs that add
// up to nothing have no lines; a total beyond an amount is an error.
func TestAssessmentLines(t *testing.T) {
	s, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	x, y, z := uuid.New(), uuid.New(), uuid.New()
	names := map[uuid.UUID]string{s: "S", a: "A", b: "B", c: "C", z: "z"}
	thirds := cycle{Kind: CycleAssessment, SenderID: s, AssessmentID: &z,
		Receivers: []cycleReceiver{{CostCenterID: a, ShareBP: 3333}, {CostCenterID: b, ShareBP: 3333}, {CostCenterID: c, ShareBP: 3334}}}
	sixty := cycle{Kind: CycleAssessment, SenderID: s, AssessmentID: &z, Receivers: []cycleReceiver{{CostCenterID: a, ShareBP: 6000}, {CostCenterID: b, ShareBP: 4000}}}
	for name, tc := range map[string]struct {
		cycle cycle
		costs []accountCost
		want  string
		total money.Minor
	}{
		"sixty and forty of two accounts' odd cent": {sixty, []accountCost{{AccountID: x, Amount: 10001}, {AccountID: y, Amount: 5000}}, "z -15001 S; z 9001 A; z 6000 B", 15001},
		"thirds of a hundred and one":               {thirds, []accountCost{{AccountID: x, Amount: 10001}}, "z -10001 S; z 3333 A; z 3333 B; z 3335 C", 10001},
		"one cent goes to one receiver":             {sixty, []accountCost{{AccountID: x, Amount: 1}}, "z -1 S; z 1 A", 1},
		"a credit total is charged as one":          {sixty, []accountCost{{AccountID: x, Amount: 500}, {AccountID: y, Amount: -10501}}, "z 10001 S; z -6001 A; z -4000 B", -10001},
		"costs that add up to nothing":              {sixty, []accountCost{{AccountID: x, Amount: 500}, {AccountID: y, Amount: -500}}, "", 0},
		"no costs":                                  {sixty, nil, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			lines, total, err := runLines(tc.cycle, tc.costs, fixedWeights(tc.cycle))
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(lines))
			var balance money.Minor
			for i, l := range lines {
				got[i] = lineOf(l, names)
				balance += l.Amount
			}
			if s := strings.Join(got, "; "); s != tc.want {
				t.Errorf("lines: got %s, want %s", s, tc.want)
			}
			if total != tc.total {
				t.Errorf("total: got %d, want %d", total, tc.total)
			}
			if balance != 0 {
				t.Errorf("the assessment account: got a balance of %d, want 0", balance)
			}
		})
	}
	_, _, err := runLines(sixty, []accountCost{{AccountID: x, Amount: math.MaxInt64}, {AccountID: y, Amount: 1}}, fixedWeights(sixty))
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a total beyond an amount: got %v, want an overflow", err)
	}
	// The most negative amount has no magnitude an amount can hold.
	_, _, err = runLines(sixty, []accountCost{{AccountID: x, Amount: math.MinInt64}}, fixedWeights(sixty))
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a total beyond an amount: got %v, want an overflow", err)
	}
	// Shares the database never holds, twice the whole: what no amount can
	// hold is an error, not a wrapped amount.
	twice := cycle{Kind: CycleAssessment, SenderID: s, AssessmentID: &z, Receivers: []cycleReceiver{{CostCenterID: a, ShareBP: wholeBP}, {CostCenterID: b, ShareBP: wholeBP}}}
	_, _, err = runLines(twice, []accountCost{{AccountID: x, Amount: math.MaxInt64}}, fixedWeights(twice))
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("shares beyond an amount: got %v, want an overflow", err)
	}
}

// TestRunLinesOfADistribution: a cycle that is no assessment is charged
// account by account, and a total that does not fit in an amount ends the
// run before anything is posted.
func TestRunLinesOfADistribution(t *testing.T) {
	c := cycle{ID: uuid.New(), Kind: CycleDistribution, SenderID: uuid.New(), Receivers: []cycleReceiver{{CostCenterID: uuid.New(), ShareBP: wholeBP}}}
	x := uuid.New()
	lines, total, err := runLines(c, []accountCost{{AccountID: x, Amount: 700}}, fixedWeights(c))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].AccountID != x || lines[1].AccountID != x || total != 700 {
		t.Errorf("a distribution's lines: got %v and a total of %d, want two lines on the cost's account and 700", lines, total)
	}
	l := &pagedLedger{rows: []ledger.AssignmentActual{{CenterAccount: ledger.CenterAccount{CenterID: c.SenderID, AccountID: uuid.New()}, Amount: math.MaxInt64},
		{CenterAccount: ledger.CenterAccount{CenterID: c.SenderID, AccountID: uuid.New()}, Amount: 1}}}
	e := &Endpoints{Ledger: l}
	_, posted, err := e.charge(context.Background(), nil, reqctx.Principal{}, c, tenancy.Entity{}, ledger.FiscalPeriod{}, 1)
	if !errors.Is(err, money.ErrOverflow) || posted {
		t.Errorf("a run beyond an amount: got %v and posted %v, want an overflow and nothing posted", err, posted)
	}
}

// pagedLedger is the ledger's port answering a sender's actuals in pages
// and naming every account a primary cost account but the ones in other.
type pagedLedger struct {
	Ledger
	rows  []ledger.AssignmentActual
	other map[uuid.UUID]bool
	asked []*ledger.CenterAccount
}

func (l *pagedLedger) CostCenterActuals(_ context.Context, q ledger.ActualsQuery) ([]ledger.AssignmentActual, error) {
	l.asked = append(l.asked, q.After)
	rows := l.rows
	if q.After != nil {
		for i, r := range rows {
			if r.CenterAccount == *q.After {
				rows = rows[i+1:]
				break
			}
		}
	}
	return rows[:min(len(rows), q.Limit)], nil
}

func (l *pagedLedger) CostAccounts(_ context.Context, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]ledger.CostAccount, error) {
	out := map[uuid.UUID]ledger.CostAccount{}
	for i, id := range ids {
		out[id] = ledger.CostAccount{Number: fmt.Sprintf("%06d", len(ids)-i), PrimaryCost: !l.other[id]}
	}
	return out, nil
}

// TestSenderCostsReadsEveryPage: a sender with more accounts than one
// read takes has them all read, page after page; the costs come by
// account number, without the accounts that are no primary cost accounts
// and those whose cost is zero.
func TestSenderCostsReadsEveryPage(t *testing.T) {
	sender := uuid.New()
	l := &pagedLedger{other: map[uuid.UUID]bool{}}
	for i := range costsPage + 3 {
		l.rows = append(l.rows, ledger.AssignmentActual{CenterAccount: ledger.CenterAccount{CenterID: sender, AccountID: uuid.New()}, Amount: money.Minor(i + 1)})
	}
	l.rows[0].Amount = 0
	l.other[l.rows[1].AccountID] = true
	e := &Endpoints{Ledger: l}
	book, err := e.sendersCosts(context.Background(), uuid.New(), []uuid.UUID{sender}, ledger.FiscalPeriod{FiscalYear: 2026, Number: 5})
	if err != nil {
		t.Fatal(err)
	}
	costs := book.of(sender)
	if len(costs) != costsPage+1 {
		t.Fatalf("costs: got %d, want %d (every account but the one without a cost and the one that is no cost account)", len(costs), costsPage+1)
	}
	if len(l.asked) != 2 {
		t.Fatalf("reads: got %d, want 2", len(l.asked))
	}
	if l.asked[0] != nil {
		t.Errorf("the first read: got it starting after %v, want it from the first row", *l.asked[0])
	}
	if l.asked[1] == nil {
		t.Fatal("the second read: got it from the first row, want it after the first page's last")
	}
	if got, want := *l.asked[1], l.rows[costsPage-1].CenterAccount; got != want {
		t.Errorf("the second read: got it starting after %v, want %v", got, want)
	}
	for i := 1; i < len(costs); i++ {
		if costs[i-1].Number >= costs[i].Number {
			t.Fatalf("costs %d and %d: got account %s before %s, want them by account number", i-1, i, costs[i-1].Number, costs[i].Number)
		}
	}
	// The numbers fall as the rows rise, so the first by number is the last row read.
	if costs[0].Amount != money.Minor(costsPage+3) {
		t.Errorf("first cost by account number: got %d, want %d", costs[0].Amount, costsPage+3)
	}
}

// TestFixedAmountLines: the sender is credited with the receivers'
// amounts' total and each receiver debited with its own, on the
// assessment account; a total beyond an amount is an error.
func TestFixedAmountLines(t *testing.T) {
	s, a, b, z := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	names := map[uuid.UUID]string{s: "S", a: "A", b: "B", z: "z"}
	c := cycle{Kind: CycleAssessment, ShareBasis: SharesFixedAmounts, SenderID: s, AssessmentID: &z,
		Receivers: []cycleReceiver{{CostCenterID: a, Amount: 25000}, {CostCenterID: b, Amount: 15001}}}
	lines, total, err := fixedAmountLines(c)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(lines))
	for i, l := range lines {
		got[i] = lineOf(l, names)
	}
	if g := strings.Join(got, "; "); g != "z -40001 S; z 25000 A; z 15001 B" || total != 40001 {
		t.Errorf("lines: got %s and a total of %d, want z -40001 S; z 25000 A; z 15001 B and 40001", g, total)
	}
	c.Receivers[1].Amount = math.MaxInt64
	if _, _, err := fixedAmountLines(c); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("amounts beyond an amount: got %v, want an overflow", err)
	}
	e := &Endpoints{}
	if _, posted, err := e.charge(context.Background(), nil, reqctx.Principal{}, c, tenancy.Entity{}, ledger.FiscalPeriod{}, 1); !errors.Is(err, money.ErrOverflow) || posted {
		t.Errorf("a run beyond an amount: got %v and posted %v, want an overflow and nothing posted", err, posted)
	}
}

// TestActualWeightsBeyondAnAmount: actual values beyond what an amount
// holds, a receiver's or the receivers' together, are an error, not a
// share (T60s).
func TestActualWeightsBeyondAnAmount(t *testing.T) {
	first, second, account := uuid.New(), uuid.New(), uuid.New()
	c := cycle{ID: uuid.New(), BasisAccounts: []basisAccount{{ID: account}},
		Receivers: []cycleReceiver{{CostCenterID: first, Code: "A"}, {CostCenterID: second, Code: "B"}}}
	period := ledger.FiscalPeriod{FiscalYear: 2026, Number: 5}
	row := func(center uuid.UUID) ledger.AssignmentActual {
		return ledger.AssignmentActual{CenterAccount: ledger.CenterAccount{CenterID: center, AccountID: account}, Amount: math.MaxInt64}
	}
	for name, rows := range map[string][]ledger.AssignmentActual{
		"a receiver's value": {row(first), row(first)},
		"the values' total":  {row(first), row(second)},
	} {
		t.Run(name, func(t *testing.T) {
			e := &Endpoints{Ledger: &pagedLedger{rows: rows}}
			if _, _, err := e.actualWeights(context.Background(), c, period); !errors.Is(err, money.ErrOverflow) {
				t.Errorf("got %v, want an overflow", err)
			}
		})
	}
}

// TestCostBookBeyondAnAmount: a segment's distribution that would move a
// center's cost beyond what an amount holds is an error, not a wrapped
// cost (T60t).
func TestCostBookBeyondAnAmount(t *testing.T) {
	center, account := uuid.New(), uuid.New()
	book := costBook{byCenter: map[uuid.UUID]map[uuid.UUID]money.Minor{center: {account: math.MaxInt64}}, numbers: map[uuid.UUID]string{account: "520000"}}
	err := book.move([]ledger.PostingLine{{AccountID: account, Amount: 1, CostCenterID: &center}})
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a cost beyond an amount: got %v, want an overflow", err)
	}
}

// TestChargeBeyondAnAmount: a run of several senders whose totals
// together, or a later sender's cost after an earlier segment's shares,
// go beyond what an amount holds ends before anything is posted (T60t).
func TestChargeBeyondAnAmount(t *testing.T) {
	a, b, r, x, z := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	row := func(center uuid.UUID, amount money.Minor) ledger.AssignmentActual {
		return ledger.AssignmentActual{CenterAccount: ledger.CenterAccount{CenterID: center, AccountID: x}, Amount: amount}
	}
	whole := []cycleReceiver{{CostCenterID: r, ShareBP: wholeBP}}
	for name, tc := range map[string]struct {
		cycle cycle
		rows  []ledger.AssignmentActual
	}{
		"two senders' totals": {cycle{ID: uuid.New(), Kind: CycleAssessment, AssessmentID: &z, ShareBasis: SharesFixedPercentages, SenderID: a,
			MoreSenders: []cycleSender{{CostCenterID: b}}, Receivers: whole}, []ledger.AssignmentActual{row(a, math.MaxInt64), row(b, 1)}},
		"a later sender's cost with its share": {cycle{ID: uuid.New(), Kind: CycleDistribution, ShareBasis: SharesFixedPercentages, SenderID: a,
			Receivers: whole, Segments: []segment{{Number: 2, ShareBasis: SharesFixedPercentages, Senders: []cycleSender{{CostCenterID: r}},
				Receivers: []cycleReceiver{{CostCenterID: b, ShareBP: wholeBP}}}}}, []ledger.AssignmentActual{row(a, 1), row(r, math.MaxInt64)}},
	} {
		t.Run(name, func(t *testing.T) {
			e := &Endpoints{Ledger: &pagedLedger{rows: tc.rows}}
			_, posted, err := e.charge(context.Background(), nil, reqctx.Principal{}, tc.cycle, tenancy.Entity{}, ledger.FiscalPeriod{}, 1)
			if !errors.Is(err, money.ErrOverflow) || posted {
				t.Errorf("got %v and posted %v, want an overflow and nothing posted", err, posted)
			}
		})
	}
}
