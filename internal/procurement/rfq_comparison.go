package procurement

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The comparison of an RFQ's quotations (ADR-0069 §7, T82c): computed on
// each read from the quotations and the RFQ's quantities and stored
// nowhere. It is by price alone and deterministic: amounts are compared
// exactly in minor units of the company's currency, and what compares
// equal stands in the order the suppliers were invited. A quotation in
// another currency (T82k) is converted into the company's at the average
// rate valid on the comparison's day, the rate an order of the award,
// dated that day, is converted at for its release approval and the rate
// its postings find (ADR-0069 As built T82k); without such a rate it is
// not ranked.

// RateType is the rate type quotations are converted at: the ledger's
// average rate, which postings and the conversion of a document into its
// company's currency use (ledger.Rates).
const RateType = "average"

// Rates converts amounts into a company's currency (ledger context).
type Rates interface {
	OfType(ctx context.Context, rateType, from, to string, date time.Time) (ledger.Conversion, bool, error)
}

// fx are the conversions of a comparison's currencies into the company's,
// Currency with Exponent digits, on its day: one per currency, the
// company's own at 1; a currency without a rate that day has none.
type fx struct {
	Currency string
	Exponent int
	rates    map[string]ledger.Conversion
}

// conversion is the conversion of the currency into the company's, ok =
// false without a rate.
func (f fx) conversion(currency string) (ledger.Conversion, bool) {
	c, ok := f.rates[currency]
	return c, ok
}

// fxOn reads the conversions into legal entity le's currency on day asOf
// of the currencies, each once.
func (e *Endpoints) fxOn(ctx context.Context, tx pgx.Tx, le uuid.UUID, currencies []string, asOf time.Time) (fx, error) {
	entities, err := idref.Resolve(ctx, e.entities, []uuid.UUID{le}, companyRef)
	if err != nil {
		return fx{}, fmt.Errorf("procurement: the currency of legal entity %s: %w", le, err)
	}
	out := fx{Currency: entities[le].LocalCurrency, rates: map[string]ledger.Conversion{}}
	// The company's currency is in the reference data by its foreign key:
	// a miss is a fault, not the caller's.
	if out.Exponent, err = currency.Exponent(ctx, tx, out.Currency, nil); err != nil {
		return fx{}, fmt.Errorf("procurement: the exponent of %s: %w", out.Currency, err)
	}
	out.rates[out.Currency] = ledger.Conversion{From: out.Currency, To: out.Currency, Rate: "1", FromExp: out.Exponent, ToExp: out.Exponent}
	if err := e.addRates(ctx, &out, currencies, asOf); err != nil {
		return fx{}, err
	}
	return out, nil
}

// addRates adds to f the conversion of each of the currencies it lacks
// on day asOf, where a rate is valid that day.
func (e *Endpoints) addRates(ctx context.Context, f *fx, currencies []string, asOf time.Time) error {
	for _, c := range currencies {
		if _, done := f.rates[c]; done {
			continue
		}
		conv, found, err := e.Rates.OfType(ctx, RateType, c, f.Currency, asOf)
		if err != nil {
			return fmt.Errorf("procurement: the %s rate from %s to %s on %s: %w", RateType, c, f.Currency, asOf.Format(time.DateOnly), err)
		}
		if found {
			f.rates[c] = conv
		}
	}
	return nil
}

// Compared is one supplier invited to an RFQ in its comparison, with its
// quotation when it has one. Amounts and Total are in the quotation's
// currency; Converted and ConvertedTotal in the company's, at Rate.
type Compared struct {
	Supplier  RFQSupplier
	Quotation *Quotation    // nil: the supplier has not answered
	Priced    []Item        // the RFQ's items at the quoted prices, by item number
	Amounts   []money.Minor // each priced item's value, beside Priced
	Unquoted  []int32       // the RFQ items without a price, by item number
	Total     money.Minor   // the sum of Amounts
	Expired   bool          // valid until a day before the comparison's
	// Rate converts the quotation's currency into the company's, at 1 for
	// the company's own; nil when the supplier has not answered or no rate
	// is valid on the comparison's day (NoRate).
	Rate           *ledger.Conversion
	NoRate         bool
	PerUnit        []*big.Rat    // each priced item's price of one RFQ item unit converted, exact, in major units (T82l)
	Converted      []money.Minor // each of Amounts converted, rounded once
	ConvertedTotal money.Minor   // Total converted, rounded once
	Rank           int32         // 1 the lowest converted total; 0: not ranked
}

// CanWin reports whether the supplier's quotation is one an RFQ can be
// awarded to, which are the quotations the comparison ranks: it prices
// every item, is valid on the comparison's day and converts into the
// company's currency that day.
func (c Compared) CanWin() bool {
	return c.Quotation != nil && len(c.Unquoted) == 0 && !c.Expired && !c.NoRate
}

// comparable reports whether the row's amounts take part in the lowest
// amount per item: its quotation's prices hold on the comparison's day
// and convert into the company's currency.
func (c Compared) comparable() bool { return !c.Expired && !c.NoRate }

// Comparison is an RFQ's quotations compared on AsOf, its company's date
// that day, in Currency, the company's, with Exponent digits: Rows has
// every supplier invited once, the ranked first.
type Comparison struct {
	RFQ      RFQ // named
	AsOf     time.Time
	Currency string
	Exponent int
	Lowest   map[int32]money.Minor // by RFQ item number: the lowest converted amount a quotation not expired and with a rate prices it at
	Rows     []Compared
	fx       fx // the conversions of the quotations' currencies, to which the references add theirs
	// Refs are the items' reference prices (T82i), read beside the
	// quotations; they change nothing above.
	Refs References
}

// compared is supplier s's row in the comparison of RFQ r on day asOf:
// its quotation q's prices beside the RFQ's items, their amounts and
// total, and these converted by f. A quotation is expired when it was
// valid until a day before asOf. An amount out of range fails the
// comparison rather than ranking the quotation at a wrong total;
// recording refuses such a quotation, and a conversion out of range,
// which a rate far from 1 can make of one, is refused the same way.
func compared(r RFQ, s RFQSupplier, q *Quotation, asOf time.Time, f fx) (Compared, error) {
	c := Compared{Supplier: s, Quotation: q}
	if q == nil {
		c.Unquoted = make([]int32, len(r.Items))
		for i, it := range r.Items {
			c.Unquoted[i] = it.No
		}
		return c, nil
	}
	c.Priced, c.Unquoted = q.priced(r)
	c.Expired = q.ValidUntil.Before(asOf)
	var err error
	if c.Amounts, err = itemAmounts(c.Priced); err != nil {
		return Compared{}, fmt.Errorf("procurement: amounts of supplier quotation %s: %w", q.ID, err)
	}
	if c.Total, err = money.Sum(c.Amounts...); err != nil {
		return Compared{}, fmt.Errorf("procurement: total of supplier quotation %s: %w", q.ID, err)
	}
	rate, ok := f.conversion(q.Currency)
	if !ok {
		c.NoRate = true
		return c, nil
	}
	if err := c.convert(rate); err != nil {
		return Compared{}, fmt.Errorf("procurement: supplier quotation %s: %w", q.ID, err)
	}
	return c, nil
}

// convert converts row c's prices, per one unit and exactly, and its
// amounts and total, each rounded once, by rate.
func (c *Compared) convert(rate ledger.Conversion) error {
	c.Rate, c.PerUnit, c.Converted = &rate, make([]*big.Rat, len(c.Priced)), make([]money.Minor, len(c.Amounts))
	for i, it := range c.Priced {
		v, err := rate.Exact(it.UnitPrice)
		if err != nil {
			return err
		}
		c.PerUnit[i] = v.Quo(v, big.NewRat(int64(it.PriceUnit), 1))
	}
	var err error
	for i, a := range c.Amounts {
		if c.Converted[i], err = rate.Convert(a); err != nil {
			return err
		}
	}
	c.ConvertedTotal, err = rate.Convert(c.Total)
	return err
}

// compare compares the quotations of RFQ r on day asOf in the company's
// currency, f's. The quotations that can win are ranked by converted
// total, the lowest first; equal totals share a rank (1, 1, 3) and keep
// the order their suppliers were invited in, as do the rows after them:
// the quotations not ranked, then the suppliers without one.
func compare(r RFQ, quotations []Quotation, asOf time.Time, f fx) (Comparison, error) {
	out := Comparison{RFQ: r, AsOf: asOf, Currency: f.Currency, Exponent: f.Exponent, Lowest: map[int32]money.Minor{}, fx: f}
	var ranked, unranked, silent []Compared
	for _, s := range r.Suppliers {
		var q *Quotation
		if i := slices.IndexFunc(quotations, func(q Quotation) bool { return q.SupplierID == s.ID }); i >= 0 {
			q = &quotations[i]
		}
		c, err := compared(r, s, q, asOf, f)
		if err != nil {
			return Comparison{}, err
		}
		out.lower(c)
		switch {
		case c.CanWin():
			ranked = append(ranked, c)
		case q != nil:
			unranked = append(unranked, c)
		default:
			silent = append(silent, c)
		}
	}
	slices.SortStableFunc(ranked, func(a, b Compared) int { return cmp.Compare(a.ConvertedTotal, b.ConvertedTotal) })
	for i := range ranked {
		ranked[i].Rank = int32(i + 1)
		if i > 0 && ranked[i].ConvertedTotal == ranked[i-1].ConvertedTotal {
			ranked[i].Rank = ranked[i-1].Rank
		}
	}
	out.Rows = slices.Concat(ranked, unranked, silent)
	return out, nil
}

// lower takes row c's converted amounts into the lowest amount per RFQ
// item, unless its quotation is expired, a price that no longer holds, or
// has no rate, a price that cannot be set beside the others.
func (c *Comparison) lower(row Compared) {
	if !row.comparable() {
		return
	}
	for i, it := range row.Priced {
		if low, ok := c.Lowest[it.No]; !ok || row.Converted[i] < low {
			c.Lowest[it.No] = row.Converted[i]
		}
	}
}

// lowest reports whether row's i-th priced item is at the lowest
// converted amount of its RFQ item; several rows at that amount all are.
func (c Comparison) lowest(row Compared, i int) bool {
	low, ok := c.Lowest[row.Priced[i].No]
	return ok && row.comparable() && row.Converted[i] == low
}

// counts are the number of suppliers that have a quotation and the number
// whose quotation is ranked.
func (c Comparison) counts() (answered, ranked int32) {
	for _, row := range c.Rows {
		if row.Quotation != nil {
			answered++
		}
		if row.Rank > 0 {
			ranked++
		}
	}
	return answered, ranked
}

// quotationsOf reads every quotation of an RFQ, in the order recorded.
func quotationsOf(ctx context.Context, tx pgx.Tx, rfq uuid.UUID) ([]Quotation, error) {
	rows, _ := tx.Query(ctx, quotationSelect+` WHERE q.rfq_id = $1 ORDER BY q.created_at, q.id`, rfq)
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Quotation, error) { return scanQuotation(row) })
	if err != nil {
		return nil, fmt.Errorf("procurement: read the supplier quotations of RFQ %s: %w", rfq, err)
	}
	return list, nil
}

// compareOn compares the quotations of RFQ r on day asOf, each converted
// into the company's currency at the rate valid that day.
func (e *Endpoints) compareOn(ctx context.Context, tx pgx.Tx, r RFQ, asOf time.Time) (Comparison, error) {
	quotations, err := quotationsOf(ctx, tx, r.ID)
	if err != nil {
		return Comparison{}, err
	}
	currencies := make([]string, len(quotations))
	for i, q := range quotations {
		currencies[i] = q.Currency
	}
	f, err := e.fxOn(ctx, tx, r.LegalEntityID, currencies, asOf)
	if err != nil {
		return Comparison{}, err
	}
	return compare(r, quotations, asOf, f)
}

// comparison compares the quotations of an RFQ the caller may read on its
// legal entity's date today in its company's time zone, with its items'
// reference prices that day.
func (e *Endpoints) comparison(ctx context.Context, id uuid.UUID) (Comparison, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Comparison{}, err
	}
	r, err := getRFQ(ctx, tx, id, false)
	if err != nil {
		return Comparison{}, err
	}
	named, err := e.named(ctx, r)
	if err != nil {
		return Comparison{}, err
	}
	today, _, err := e.todayOf(ctx, r.LegalEntityID)
	if err != nil {
		return Comparison{}, err
	}
	c, err := e.compareOn(ctx, tx, named[0], today)
	if err != nil {
		return Comparison{}, err
	}
	if c.Refs, err = e.references(ctx, tx, named[0], today, &c.fx); err != nil {
		return Comparison{}, err
	}
	return c, nil
}
