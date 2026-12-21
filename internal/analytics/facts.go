package analytics

import (
	"fmt"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Fact is one row of a fact table. Amount is in minor units of Currency,
// or, for a fact of quantities, in millionths (QuantityScale) of Unit.
// A journal line names its Ledger and whether it is the Leading one; a
// fact of a table without ledgers names none. A group the store
// aggregated carries its document Count in place of an ID.
type Fact struct {
	ID       string
	Dims     map[string]string
	Amount   money.Minor
	Currency string
	Unit     string // a quantity's unit of measure, in place of a currency
	Ledger   string
	Leading  bool
	Count    int64
}

// The sources an answer comes from, named in its lineage (ADR-0044).
const (
	SourceStore    = "store"
	SourceDatabase = "database"
)

// Facts is the analytical store: denormalized fact tables built from what
// the API returns (Source), so queries never touch transactional
// structures. A columnar engine over read models replaces this in-memory
// store at scale.
type Facts struct {
	Tables    map[string][]Fact
	Companies map[string]string // company code -> currency
	// Exponents holds each fact currency's minor-unit digits, from
	// ref.currency (ADR-0005): Source reads them off the API's amounts,
	// which carry exactly their currency's digits. A money measure is
	// rendered with them; a currency missing here refuses the query rather
	// than being guessed.
	Exponents map[string]int
	// Aggregated holds, per base metric, groups the analytical store
	// already filtered and aggregated for one query; a base metric found
	// here is not computed from Tables.
	Aggregated map[string][]Fact
	Source     string // SourceStore or SourceDatabase
	AsOf       time.Time
	// DataThrough is the latest posting or document date in the data.
	DataThrough string
	// Centers: the journal's facts carry the CenterDimensions, read from
	// the centers (Source.Centers) or answered by the store; a query
	// naming one over facts without them is refused, never answered as
	// though every line had none.
	Centers bool
	// Groups: the spend lines carry their material groups, read from the
	// materials (Source.Groups) or answered by the store (V219); a query
	// naming material_group over spend lines without them is refused.
	Groups bool
}

// AdvancesThrough reports whether a fact table's date says how far the
// data reaches (DataThrough): a posting's or a document's does, a plan's
// period and an open order's due date do not, since next December's plan
// or an order due next month says nothing of how far the actuals reach.
// The store's answer keeps to it here; the database path by building
// those facts with fiscalDims, never calendar, which advances it
// (addPlanLine, addOpenOrder).
func AdvancesThrough(dataset string) bool {
	return dataset != PlanLines && dataset != openOrders
}

// fiscal maps an ISO date to fiscal year and period. With a start month
// other than January, the fiscal year is named after the calendar year in
// which it ends.
func fiscal(date string, startMonth int) (year, month int, err error) {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid date %q", date)
	}
	year, month = fiscalOf(t, startMonth)
	return year, month, nil
}

// fiscalOf is fiscal of a day already read.
func fiscalOf(t time.Time, startMonth int) (year, month int) {
	m := int(t.Month())
	year = t.Year()
	month = (m-startMonth+12)%12 + 1
	if startMonth > 1 && m >= startMonth {
		year++
	}
	return year, month
}
