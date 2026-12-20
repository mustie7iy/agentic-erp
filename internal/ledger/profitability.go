package ledger

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Profitability segments on journal lines (ADR-0075 As built V158). A
// segment is a customer and an item key, the characteristics margin
// analysis reports by (ADR-0075 §6). The configuration names the accounts
// whose lines carry one (controlling.profitability_segments, applied to
// gl_account.profitability_segment); on such a line the ledger derives
// the segment in postAll, the one place every posting but a reversal
// passes, characteristic by characteristic, first hit wins:
//  1. what the line enters (a manual entry's, checked first by
//     checkEnteredSegments), else what the posting context gives (a
//     billing document's item key and customer, PostingLine.Profitability);
//  2. for the customer, else the entry's customer: the business partner
//     of its customer reconciliation lines, when they all name one;
//  3. else none. A line left with neither characteristic carries no
//     segment.
// A context's characteristics on an account that carries none are not
// kept: the configuration decides which lines carry a segment. A reversal
// copies its original's segments (reversalLines); a line once posted is
// never derived again, so a configuration change applies to the postings
// after it and history keeps what it was posted with.

// Characteristics are what a profitability segment is: a customer and an
// item key, either missing but not both.
type Characteristics struct {
	CustomerID *uuid.UUID
	ItemKey    *string
}

// ProfitabilitySegment is a line's segment as read: its id and its
// characteristics.
type ProfitabilitySegment struct {
	ID         uuid.UUID  `json:"id"`
	CustomerID *uuid.UUID `json:"customer_id"`
	ItemKey    *string    `json:"item_key"`
}

// segmentAccount is what deriving a segment reads of a line's account:
// whether its lines carry a segment and whether it is a customer
// reconciliation account.
type segmentAccount struct{ carries, customer bool }

// deriveSegments gives the lines on accounts that carry a segment their
// segment, as the file's comment says, writing a segment the tenant does
// not have yet (segmentIDs).
func deriveSegments(ctx context.Context, tx pgx.Tx, p reqctx.Principal, lines []Line) error {
	accounts, err := segmentAccounts(ctx, tx, lines)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(lines, func(l Line) bool { return accounts[l.AccountID].carries }) {
		return nil
	}
	customer := entryCustomer(lines, accounts)
	want := make([]*Characteristics, len(lines))
	for i, l := range lines {
		if !accounts[l.AccountID].carries {
			continue
		}
		var c Characteristics
		if s := cmp.Or(l.enteredSegment, l.givenSegment); s != nil {
			c = *s
		}
		c.CustomerID = cmp.Or(c.CustomerID, customer)
		if c.CustomerID != nil || c.ItemKey != nil {
			want[i] = &c
		}
	}
	if !slices.ContainsFunc(want, func(c *Characteristics) bool { return c != nil }) {
		return nil
	}
	ids, err := segmentIDs(ctx, tx, p.TenantID, want)
	if err != nil {
		return err
	}
	for i, c := range want {
		if c != nil {
			lines[i].ProfitabilitySegment = &ProfitabilitySegment{ID: ids[key(*c)], CustomerID: c.CustomerID, ItemKey: c.ItemKey}
		}
	}
	return nil
}

// segmentAccounts reads, of the lines' accounts, those whose lines carry a
// segment or that are customer reconciliation accounts; any other is
// absent and its zero value says neither.
func segmentAccounts(ctx context.Context, tx pgx.Tx, lines []Line) (map[uuid.UUID]segmentAccount, error) {
	ids := make([]uuid.UUID, len(lines))
	for i, l := range lines {
		ids[i] = l.AccountID
	}
	rows, _ := tx.Query(ctx, `SELECT id, profitability_segment, reconciliation_kind = 'customer' FROM ledger.gl_account
		WHERE id = ANY($1) AND (profitability_segment OR reconciliation_kind = 'customer')`, ids)
	accounts := map[uuid.UUID]segmentAccount{}
	var id uuid.UUID
	var a segmentAccount
	_, err := pgx.ForEachRow(rows, []any{&id, &a.carries, &a.customer}, func() error { accounts[id] = a; return nil })
	return accounts, errs.Wrapf(err, "ledger: profitability segment accounts of the lines")
}

// entryCustomer is the business partner every customer reconciliation line
// of the entry names, nil when it has none or names several (a collective
// entry's).
func entryCustomer(lines []Line, accounts map[uuid.UUID]segmentAccount) *uuid.UUID {
	var customer *uuid.UUID
	for _, l := range lines {
		if !accounts[l.AccountID].customer || l.PartnerID == nil {
			continue
		}
		if customer != nil && *customer != *l.PartnerID {
			return nil
		}
		customer = l.PartnerID
	}
	return customer
}

// segmentKey is a segment's characteristics as a map key and as the
// unique index's expressions compare them: the nil uuid for no customer,
// the empty text for no item key, neither of which a segment can hold.
type segmentKey struct {
	customer uuid.UUID
	itemKey  string
}

func key(c Characteristics) segmentKey {
	k := segmentKey{itemKey: deref(c.ItemKey, "")}
	if c.CustomerID != nil {
		k.customer = *c.CustomerID
	}
	return k
}

// segmentIDs are the ids of the tenant's segments of the characteristics
// wanted (nil entries skipped), each written first if the tenant does not
// have it. The new ones are inserted in key order and ON CONFLICT DO
// NOTHING, so two postings writing the same segment at once take one row,
// the second waiting for the first; they are then read in a statement of
// their own, which sees a row another transaction committed while this
// one waited (a posting runs at READ COMMITTED; were one ever to run at a
// stricter level, the key missing from the map would name the nil uuid,
// which journal_line_profitability_segment_fkey refuses: no line is ever
// written with a wrong segment). The order holds within one posting: a
// transaction posting several entries (a revenue recognition run) writes
// each entry's new segments in turn, so two such runs writing the same new
// segments in opposite orders can deadlock; PostgreSQL ends one, which
// answers 503 and is retried, and nothing is written twice or wrong.
func segmentIDs(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, want []*Characteristics) (map[segmentKey]uuid.UUID, error) {
	var keys []segmentKey
	for _, c := range want {
		if c != nil && !slices.Contains(keys, key(*c)) {
			keys = append(keys, key(*c))
		}
	}
	slices.SortFunc(keys, func(a, b segmentKey) int {
		return cmp.Or(strings.Compare(a.customer.String(), b.customer.String()), strings.Compare(a.itemKey, b.itemKey))
	})
	customers, items, ids := make([]uuid.UUID, len(keys)), make([]string, len(keys)), make([]uuid.UUID, len(keys))
	for i, k := range keys {
		customers[i], items[i], ids[i] = k.customer, k.itemKey, uuid.Must(uuid.NewV7())
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger.profitability_segment (tenant_id, id, customer_id, item_key)
		SELECT $1, i, nullif(c, '00000000-0000-0000-0000-000000000000'::uuid), nullif(k, '')
		FROM unnest($2::uuid[], $3::uuid[], $4::text[]) WITH ORDINALITY AS w(i, c, k, n) ORDER BY n
		ON CONFLICT DO NOTHING`, tenant, ids, customers, items); err != nil {
		return nil, fmt.Errorf("ledger: write profitability segments: %w", err)
	}
	rows, _ := tx.Query(ctx, `SELECT w.c, w.k, s.id FROM unnest($1::uuid[], $2::text[]) AS w(c, k)
		JOIN ledger.profitability_segment s ON coalesce(s.customer_id, '00000000-0000-0000-0000-000000000000') = w.c AND coalesce(s.item_key, '') = w.k`,
		customers, items)
	found := map[segmentKey]uuid.UUID{}
	var k segmentKey
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&k.customer, &k.itemKey, &id}, func() error { found[k] = id; return nil }); err != nil {
		return nil, fmt.Errorf("ledger: read profitability segments: %w", err)
	}
	return found, nil
}

// checkEnteredSegments checks the characteristics a manual entry's lines
// enter (ADR-0075 As built V158) before it is posted: at least one, on an
// account whose lines carry a segment, an item key of 1 to 40 characters
// and a customer that may be posted to in the legal entity, as a customer
// line's partner must be (422 ledger.profitability_segment_invalid, naming
// the line's field and why).
func (e *Endpoints) checkEnteredSegments(ctx context.Context, tx pgx.Tx, le uuid.UUID, lines []Line) error {
	if !slices.ContainsFunc(lines, func(l Line) bool { return l.enteredSegment != nil }) {
		return nil
	}
	accounts, err := segmentAccounts(ctx, tx, lines)
	if err != nil {
		return err
	}
	for i, l := range lines {
		s := l.enteredSegment
		field := fmt.Sprintf("lines[%d].profitability_segment", i)
		switch {
		case s == nil:
			continue
		case s.CustomerID == nil && s.ItemKey == nil:
			return segmentInvalid(field, "empty", fmt.Sprintf("Line %d enters a profitability segment without a customer or an item key.", i+1))
		case !accounts[l.AccountID].carries:
			return segmentInvalid(field, "not_on_account", fmt.Sprintf("Line %d enters a profitability segment on an account whose lines carry none "+
				"(controlling.profitability_segments).", i+1))
		case s.ItemKey != nil && (strings.TrimSpace(*s.ItemKey) == "" || utf8.RuneCountInString(*s.ItemKey) > 40):
			return segmentInvalid(field+".item_key", "invalid", fmt.Sprintf("Line %d's item key is blank or longer than 40 characters.", i+1))
		}
		if s.CustomerID == nil {
			continue
		}
		block, err := e.Partners.PostingBlock(ctx, *s.CustomerID, le, "customer")
		if err != nil {
			return fmt.Errorf("ledger: customer %s of line %d's profitability segment: %w", *s.CustomerID, i+1, err)
		}
		if block != "" {
			return segmentInvalid(field+".customer_id", "customer", fmt.Sprintf("Line %d's profitability segment names a customer that cannot be posted to: %s.", i+1, block))
		}
	}
	return nil
}

// segmentInvalid refuses an entered profitability segment.
func segmentInvalid(field, code, detail string) *problem.Problem {
	return problem.Unprocessable("ledger.profitability_segment_invalid", detail,
		problem.FieldError{Field: field, Code: code, Message: "a customer and an item key, either or both, on an account whose lines carry a segment"})
}

// refuseParkedSegments refuses a parked entry or an entry template whose
// line enters a profitability segment, as an internal order is refused
// (refuseParkedOrders): a kept line has no column for one in this version,
// so the segment would be lost when the entry is posted.
func refuseParkedSegments(lines []Line) error {
	for i, l := range lines {
		if l.enteredSegment != nil {
			return problem.Unprocessable("ledger.profitability_segment_not_parkable", fmt.Sprintf("Line %d enters a profitability segment, which a "+
				"parked entry or an entry template cannot keep yet; post the entry directly.", i+1),
				problem.FieldError{Field: fmt.Sprintf("lines[%d].profitability_segment", i), Code: "not_parkable",
					Message: "no profitability segment on a parked entry or a template"})
		}
	}
	return nil
}

// addSegment adds the line's profitability segment to its event line,
// absent when it has none.
func addSegment(line map[string]any, l Line) {
	if s := l.ProfitabilitySegment; s != nil {
		segment := map[string]any{"id": s.ID}
		if s.CustomerID != nil {
			segment["customer_id"] = *s.CustomerID
		}
		if s.ItemKey != nil {
			segment["item_key"] = *s.ItemKey
		}
		line["profitability_segment"] = segment
	}
}

// nameSegmentCustomers names the customers of the entries' lines'
// profitability segments by number and name as they are now, read once
// for all the lines, for a caller who may read business partners
// (partnerNames); for any other the id alone.
func (e *Endpoints) nameSegmentCustomers(ctx context.Context, reps []*gen.JournalEntry) error {
	var ids []uuid.UUID
	for _, rep := range reps {
		for _, l := range rep.Lines {
			if id, ok := l.ProfitabilitySegment.Value.CustomerID.Get(); ok && l.ProfitabilitySegment.Set && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := e.partnerNames(ctx, ids)
	if err != nil {
		return err
	}
	for _, rep := range reps {
		for i := range rep.Lines {
			s := &rep.Lines[i].ProfitabilitySegment.Value
			if n, ok := names[s.CustomerID.Value]; ok && s.CustomerID.Set {
				s.CustomerNumber, s.CustomerName = gen.NewOptString(n.Number), gen.NewOptString(n.Name)
			}
		}
	}
	return nil
}
