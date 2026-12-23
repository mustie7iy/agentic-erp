package receivables

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Loss rates proposed from the company's own write-off history (V020;
// ADR-0063 As built V020): the customer items open on a cohort date, in
// the matrix's buckets by their days past the net due date that day, and
// per bucket what dispute cases' write-offs (ADR-0065 T86d) wrote off of
// them after it, up to the end of the observation, in percent of what was
// left of them on the cohort date (what they were booked at less what
// write-offs had taken of them by then). A historical loss rate per bucket, the basis IFRS 9's
// provision matrix starts from; adjusting it for conditions now and
// forecasts is the person's, who accepts or changes it in the matrix.
// Nothing is written.

// LossHistory reads what the company's write-offs posted in a period
// wrote off of customer items, per item, in the company's currency as the
// items were booked (collections context, which receivables does not
// import: the composition root wires it).
type LossHistory interface {
	WrittenOffItems(ctx context.Context, legalEntity uuid.UUID, after, until time.Time) (map[ledger.ItemRef]money.Minor, error)
}

// LossProposalQuery asks for a proposal: the company, the cohort date
// and the last day whose write-offs count (nil: the company's today).
type LossProposalQuery struct {
	LegalEntity   uuid.UUID
	CohortDate    time.Time
	ObservedUntil *time.Time
}

// ProposedBucket is a bucket of a proposal row: the debit items open in it
// on the cohort date, what was left of them that day after earlier
// write-offs, what was written off of them after, the rate that gives ("" when the bucket held nothing) and the
// matrix's rate now ("" without one).
type ProposedBucket struct {
	Items      int32
	Open       money.Minor
	WrittenOff money.Minor
	Proposed   string
	Current    string
}

// ProposalRow is the proposal for a group (Group nil: the customers in
// none): its customers with debit items on the cohort date and a bucket
// per bucket of the matrix.
type ProposalRow struct {
	Group     *LossGroup
	Customers int32
	Buckets   []ProposedBucket
}

// LossProposal is the rates proposed for a company: the cohort and the
// observation, the buckets' days, the matrix whose buckets and groups were
// used (nil for none) and the rows, customers in no group first.
type LossProposal struct {
	Company       tenancy.Entity
	Exponent      int
	CohortDate    time.Time
	ObservedUntil time.Time
	Days          []int32
	Matrix        *LossMatrix
	Rows          []ProposalRow
}

// ProposeLossRates proposes loss rates per bucket from the company's
// write-offs.
func (e *Endpoints) ProposeLossRates(ctx context.Context, q LossProposalQuery) (LossProposal, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return LossProposal{}, err
	}
	le, err := e.lossCompany(ctx, q.LegalEntity)
	if err != nil {
		return LossProposal{}, err
	}
	until, err := e.observedUntil(ctx, le, q)
	if err != nil {
		return LossProposal{}, err
	}
	out := LossProposal{Company: le, CohortDate: q.CohortDate, ObservedUntil: until}
	if out.Exponent, err = lossExponent(ctx, tx, le); err != nil {
		return LossProposal{}, err
	}
	m, ok, err := readLossMatrix(ctx, tx, le.ID, false)
	if err != nil {
		return LossProposal{}, err
	}
	out.Days, _ = ledger.AgingDays(nil) // the default always ascends
	if ok {
		out.Matrix, out.Days = &m, m.Days
	}
	items, err := e.OpenItems.ReceivableOn(ctx, le.ID, nil, q.CohortDate)
	if err != nil {
		return LossProposal{}, fmt.Errorf("receivables: customer items of company %s open on %s: %w", le.Code, q.CohortDate.Format(time.DateOnly), err)
	}
	// What was written off by the cohort date was lost before it: an item
	// counts at what was left of it then, and not at all once written off
	// whole.
	before, err := e.LossHistory.WrittenOffItems(ctx, le.ID, time.Time{}, q.CohortDate)
	if err != nil {
		return LossProposal{}, fmt.Errorf("receivables: write-offs of company %s to %s: %w", le.Code, q.CohortDate.Format(time.DateOnly), err)
	}
	written, err := e.LossHistory.WrittenOffItems(ctx, le.ID, q.CohortDate, until)
	if err != nil {
		return LossProposal{}, fmt.Errorf("receivables: write-offs of company %s: %w", le.Code, err)
	}
	if out.Rows, err = proposeRows(items, history{before: before, after: written}, q.CohortDate, out.Days, out.Matrix); err != nil {
		return LossProposal{}, err
	}
	return out, nil
}

// observedUntil checks the cohort date (the years 1900 to 2999, 422
// receivables.key_date_out_of_range naming cohort_date) and gives the last
// day whose write-offs count: the one asked for, or the company's today,
// after the cohort date (422 receivables.invalid_observation naming
// observed_until).
func (e *Endpoints) observedUntil(ctx context.Context, le tenancy.Entity, q LossProposalQuery) (time.Time, error) {
	if y := q.CohortDate.Year(); y < minKeyYear || y > maxKeyYear {
		return time.Time{}, problem.Invalid("receivables.key_date_out_of_range", "cohort_date",
			fmt.Sprintf("The cohort date is in the years %d to %d.", minKeyYear, maxKeyYear))
	}
	until := q.ObservedUntil
	if until == nil {
		day, err := config.DocumentDay(ctx, e.Settings, le.Code, clock.Now(e.Now))
		if err != nil {
			return time.Time{}, fmt.Errorf("receivables: today of company %s: %w", le.Code, err)
		}
		until = &day.Date
	}
	if !until.After(q.CohortDate) {
		return time.Time{}, problem.Invalid("receivables.invalid_observation", "observed_until", fmt.Sprintf(
			"The write-offs counted end after the cohort date %s, not on %s.", q.CohortDate.Format(time.DateOnly), until.Format(time.DateOnly)))
	}
	return *until, nil
}

// history is what write-offs took of each item by the cohort date and
// after it, to the end of the observation.
type history struct {
	before, after map[ledger.ItemRef]money.Minor
}

// proposeRows puts each debit item open on the cohort date (a customer
// down payment, a special G/L item, left out), at what was not written off
// of it by then, in its customer's row and its bucket, with what was
// written off of it after, at most that amount, and
// gives each bucket's rate: written off in percent of open, rounded half
// away from zero to three places. Sums out of range are refused (422
// receivables.amount_too_large).
func proposeRows(items []ledger.ReceivableItem, written history, cohort time.Time, days []int32, m *LossMatrix) ([]ProposalRow, error) {
	rows, rowOf := proposalRows(m, len(days))
	seen := make([]map[uuid.UUID]bool, len(rows))
	for _, it := range items {
		amount := it.AmountLC - min(written.before[it.ItemRef], it.AmountLC) // what earlier write-offs took counts at most the item
		if it.SpecialGL != nil || amount <= 0 {
			continue
		}
		r := rowOf(it.PartnerID)
		b := &rows[r].Buckets[ledger.AgingBucket(it.DaysOverdue(cohort), true, days)]
		off := min(written.after[it.ItemRef], amount)
		open, err1 := money.Sum(b.Open, amount)
		lost, err2 := money.Sum(b.WrittenOff, off)
		if err1 != nil || err2 != nil {
			return nil, problem.Unprocessable("receivables.amount_too_large", "The open items' amounts add up out of range.")
		}
		b.Items, b.Open, b.WrittenOff = b.Items+1, open, lost
		if seen[r] == nil {
			seen[r] = map[uuid.UUID]bool{}
		}
		if !seen[r][it.PartnerID] {
			seen[r][it.PartnerID] = true
			rows[r].Customers++
		}
	}
	for i := range rows {
		for j := range rows[i].Buckets {
			if b := &rows[i].Buckets[j]; b.Open > 0 {
				r := new(big.Rat).SetFrac(big.NewInt(int64(b.WrittenOff)), big.NewInt(int64(b.Open)))
				b.Proposed = r.Mul(r, big.NewRat(100, 1)).FloatString(lossRateDecimals)
			}
		}
	}
	return rows, nil
}

// proposalRows are the rows of a proposal, customers in no group first
// and then the matrix's groups by code, each bucket with the matrix's
// rate now; rowOf gives a customer's row.
func proposalRows(m *LossMatrix, days int) ([]ProposalRow, func(uuid.UUID) int) {
	slots := days + 2
	row := func(g *LossGroup, rates []string) ProposalRow {
		r := ProposalRow{Group: g, Buckets: make([]ProposedBucket, slots)}
		for i := range r.Buckets {
			if rates != nil {
				r.Buckets[i].Current = rates[i]
			}
		}
		return r
	}
	if m == nil {
		return []ProposalRow{row(nil, nil)}, func(uuid.UUID) int { return 0 }
	}
	rows := []ProposalRow{row(nil, m.Rates)}
	at := map[uuid.UUID]int{}
	for i := range m.Groups {
		rows = append(rows, row(&m.Groups[i], m.Groups[i].Rates))
		for _, c := range m.Groups[i].Customers {
			at[c] = i + 1
		}
	}
	return rows, func(c uuid.UUID) int { return at[c] }
}
