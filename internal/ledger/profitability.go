package ledger

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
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

// deriveSegments gives the lines on accounts that carry a segment their
// segment, as the file's comment says, writing a segment the tenant does
// not have yet (segmentIDs). accounts are the lines' accounts as the
// entry's checks read them (draft.accounts); what they lack is read.
func deriveSegments(ctx context.Context, tx pgx.Tx, p reqctx.Principal, le uuid.UUID, lines []Line, accounts map[uuid.UUID]account) error {
	accounts, err := withAccounts(ctx, tx, le, lines, accounts)
	if err != nil {
		return err
	}
	customer := entryCustomer(lines, accounts)
	want := make([]*Characteristics, len(lines))
	wanted := false
	for i, l := range lines {
		if !accounts[l.AccountID].segment {
			continue
		}
		var c Characteristics
		if s := cmp.Or(l.enteredSegment, l.givenSegment); s != nil {
			c = *s
		}
		c.CustomerID = cmp.Or(c.CustomerID, customer)
		if c.CustomerID != nil || c.ItemKey != nil {
			want[i], wanted = &c, true
		}
	}
	if !wanted {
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

// withAccounts is known plus the accounts of the lines it lacks, read by
// lineAccounts: a manual entry's posting (prepared.accounts) reads only
// its tax lines' accounts, any other posting all of them.
func withAccounts(ctx context.Context, tx pgx.Tx, le uuid.UUID, lines []Line, known map[uuid.UUID]account) (map[uuid.UUID]account, error) {
	missing := slices.DeleteFunc(slices.Clone(lines), func(l Line) bool { _, ok := known[l.AccountID]; return ok })
	if len(missing) == 0 {
		return known, nil
	}
	read, err := lineAccounts(ctx, tx, le, missing)
	if err != nil {
		return nil, err
	}
	maps.Copy(read, known)
	return read, nil
}

// entryCustomer is the business partner every customer reconciliation line
// of the entry names, nil when it has none or names several (a collective
// entry's).
func entryCustomer(lines []Line, accounts map[uuid.UUID]account) *uuid.UUID {
	var customer *uuid.UUID
	for _, l := range lines {
		if accounts[l.AccountID].kind != "customer" || l.PartnerID == nil {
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
// wanted (nil entries skipped). Those the tenant does not have yet are
// written in key order, ON CONFLICT DO NOTHING, and read again: a
// concurrent posting of the same combination waits for the first and
// then reads its row (READ COMMITTED, TestProfitabilitySegmentWrittenOnce;
// at a stricter level the insert fails with a serialization error instead,
// so every key is found, and journal_line_profitability_segment_fkey
// would refuse a line without one).
// Two transactions each posting several entries (revenue recognition
// runs) that write the same new segments in opposite orders can deadlock;
// PostgreSQL ends one, answered 503 and retried, nothing written twice.
func segmentIDs(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, want []*Characteristics) (map[segmentKey]uuid.UUID, error) {
	var keys []segmentKey
	for _, c := range want {
		if c != nil && !slices.Contains(keys, key(*c)) {
			keys = append(keys, key(*c))
		}
	}
	slices.SortFunc(keys, func(a, b segmentKey) int {
		return cmp.Or(bytes.Compare(a.customer[:], b.customer[:]), strings.Compare(a.itemKey, b.itemKey))
	})
	found, err := readSegments(ctx, tx, tenant, keys)
	if err != nil || len(found) == len(keys) {
		return found, err
	}
	keys = slices.DeleteFunc(keys, func(k segmentKey) bool { _, ok := found[k]; return ok })
	customers, items, ids := make([]uuid.UUID, len(keys)), make([]string, len(keys)), make([]uuid.UUID, len(keys))
	for i, k := range keys {
		customers[i], items[i], ids[i] = k.customer, k.itemKey, uuid.Must(uuid.NewV7())
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger.profitability_segment (tenant_id, id, customer_id, item_key)
		SELECT $1, i, nullif(c, $5), nullif(k, '')
		FROM unnest($2::uuid[], $3::uuid[], $4::text[]) WITH ORDINALITY AS w(i, c, k, n) ORDER BY n
		ON CONFLICT DO NOTHING`, tenant, ids, customers, items, uuid.Nil); err != nil {
		return nil, fmt.Errorf("ledger: write profitability segments: %w", err)
	}
	written, err := readSegments(ctx, tx, tenant, keys)
	maps.Copy(found, written)
	return found, err
}

// readSegments reads the tenant's segments of the keys, keyed by them, as
// the unique index profitability_segment_values compares them; a key the
// tenant has no segment of is absent.
func readSegments(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, keys []segmentKey) (map[segmentKey]uuid.UUID, error) {
	customers, items := make([]uuid.UUID, len(keys)), make([]string, len(keys))
	for i, k := range keys {
		customers[i], items[i] = k.customer, k.itemKey
	}
	// The literal, not a parameter, so that a generic plan still matches
	// the unique index's expression.
	rows, _ := tx.Query(ctx, `SELECT w.c, w.k, s.id FROM unnest($2::uuid[], $3::text[]) AS w(c, k)
		JOIN ledger.profitability_segment s ON s.tenant_id = $1
			AND coalesce(s.customer_id, '00000000-0000-0000-0000-000000000000'::uuid) = w.c AND coalesce(s.item_key, '') = w.k`,
		tenant, customers, items)
	found := map[segmentKey]uuid.UUID{}
	var k segmentKey
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&k.customer, &k.itemKey, &id}, func() error { found[k] = id; return nil }); err != nil {
		return nil, fmt.Errorf("ledger: read profitability segments: %w", err)
	}
	return found, nil
}

// checkEnteredSegments checks the characteristics a manual entry's lines
// enter (ADR-0075 As built V158) before it is posted, against the accounts
// its checks read (prepared.accounts): at least one, on an account whose
// lines carry a segment, an item key of 1 to 40 characters and a customer
// that may be posted to in the legal entity, as a customer line's partner
// must be, asked once per customer (422
// ledger.profitability_segment_invalid, naming the line's field and why).
// The contract refuses a blank or long item key first; the check here
// holds the ledger's other callers of NewLine.Profitability to it.
func (e *Endpoints) checkEnteredSegments(ctx context.Context, v prepared) error {
	blocks := map[uuid.UUID]string{}
	for i, l := range v.lines {
		s := l.enteredSegment
		field := fmt.Sprintf("lines[%d].profitability_segment", i)
		switch {
		case s == nil:
			continue
		case s.CustomerID == nil && s.ItemKey == nil:
			return segmentInvalid(field, "empty", fmt.Sprintf("Line %d enters a profitability segment without a customer or an item key.", i+1))
		case !v.accounts[l.AccountID].segment:
			return segmentInvalid(field, "not_on_account", fmt.Sprintf("Line %d enters a profitability segment on an account whose lines carry none "+
				"(controlling.profitability_segments).", i+1))
		case s.ItemKey != nil && (strings.TrimSpace(*s.ItemKey) == "" || utf8.RuneCountInString(*s.ItemKey) > 40):
			return segmentInvalid(field+".item_key", "invalid", fmt.Sprintf("Line %d's item key is blank or longer than 40 characters.", i+1))
		case s.CustomerID == nil:
			continue
		}
		block, ok := blocks[*s.CustomerID]
		if !ok {
			var err error
			if block, err = e.Partners.PostingBlock(ctx, *s.CustomerID, v.le.ID, "customer"); err != nil {
				return fmt.Errorf("ledger: customer %s of line %d's profitability segment: %w", *s.CustomerID, i+1, err)
			}
			blocks[*s.CustomerID] = block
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
			if s, ok := l.ProfitabilitySegment.Get(); ok && s.CustomerID.Set {
				ids = append(ids, s.CustomerID.Value)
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
			if !rep.Lines[i].ProfitabilitySegment.Set || !s.CustomerID.Set {
				continue
			}
			if n, ok := names[s.CustomerID.Value]; ok {
				s.CustomerNumber, s.CustomerName = gen.NewOptString(n.Number), gen.NewOptString(n.Name)
			}
		}
	}
	return nil
}
