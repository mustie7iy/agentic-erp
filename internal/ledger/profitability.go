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
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Profitability segments on journal lines (ADR-0075 As built V158). A
// segment is a customer and an item key, the characteristics margin
// analysis reports by (ADR-0075 §6), refined by a region, a sales
// organization and a product group (V159, characteristics.go). The configuration names the accounts
// whose lines carry one (controlling.profitability_segments, applied to
// gl_account.profitability_segment); on such a line the ledger derives
// the segment in postAll, the one place every posting but a reversal
// passes, characteristic by characteristic, first hit wins:
//  1. what the line enters (a manual entry's, checked first by
//     checkEnteredSegments), else what the posting context gives (a
//     billing document's item key and customer, PostingLine.Profitability);
//  2. for the customer, else the entry's customer: the business partner
//     of its customer reconciliation lines, when they all name one;
//  3. else none. A line left with neither characteristic, and entering
//     none, carries no segment; one that carries a segment then gets its
//     further characteristics (furtherSources).
// A context's characteristics on an account that carries none are not
// kept: the configuration decides which lines carry a segment. A reversal
// copies its original's segments (reversalLines); a line once posted is
// never derived again, so a configuration change applies to the postings
// after it and history keeps what it was posted with.

// Characteristics are what a profitability segment is: a customer, an
// item key, a region, a sales organization and a product group, at least
// one of them.
type Characteristics struct {
	CustomerID          *uuid.UUID `json:"customer_id"`
	ItemKey             *string    `json:"item_key"`
	Region              *string    `json:"region"`
	SalesOrganizationID *uuid.UUID `json:"sales_organization_id"`
	ProductGroup        *string    `json:"product_group"`
}

// ProfitabilitySegment is a line's segment as read: its id and its
// characteristics.
type ProfitabilitySegment struct {
	ID uuid.UUID `json:"id"`
	Characteristics
}

// deriveSegments gives the draft's lines on accounts that carry a segment
// their segment, as the file's comment says, writing a segment the tenant
// does not have yet (segmentIDs). The accounts are those the entry's
// checks read (draft.accounts); what they lack is read.
func (e *Endpoints) deriveSegments(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d draft) error {
	accounts, err := withAccounts(ctx, tx, d.entity.ID, d.lines, d.accounts)
	if err != nil {
		return err
	}
	customer := entryCustomer(d.lines, accounts)
	want := make([]*Characteristics, len(d.lines))
	wanted := false
	for i, l := range d.lines {
		if !accounts[l.AccountID].segment {
			continue
		}
		var c Characteristics
		if s := cmp.Or(l.enteredSegment, l.givenSegment); s != nil {
			c = *s
		}
		c.CustomerID = cmp.Or(c.CustomerID, customer)
		if c.CustomerID != nil || c.ItemKey != nil || l.enteredSegment != nil {
			want[i], wanted = &c, true
		}
	}
	if !wanted {
		return nil
	}
	sources, err := e.furtherSources(ctx, d.entity.ID, d.postingDate, want)
	if err != nil {
		return err
	}
	for _, c := range want {
		if c != nil {
			sources.fill(c)
		}
	}
	ids, err := segmentIDs(ctx, tx, p.TenantID, want)
	if err != nil {
		return err
	}
	for i, c := range want {
		if c != nil {
			d.lines[i].ProfitabilitySegment = &ProfitabilitySegment{ID: ids[key(*c)], Characteristics: *c}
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
// unique index profitability_segment_combination's expressions compare
// them: the nil uuid for no customer or sales organization, the empty
// text for no item key, region or product group, none of which a segment
// can hold.
type segmentKey struct {
	customer, salesOrg            uuid.UUID
	itemKey, region, productGroup string
}

func key(c Characteristics) segmentKey {
	return segmentKey{customer: deref(c.CustomerID, uuid.Nil), salesOrg: deref(c.SalesOrganizationID, uuid.Nil), itemKey: deref(c.ItemKey, ""),
		region: deref(c.Region, ""), productGroup: deref(c.ProductGroup, "")}
}

// compareKeys orders segment keys as the inserts take them.
func compareKeys(a, b segmentKey) int {
	return cmp.Or(bytes.Compare(a.customer[:], b.customer[:]), strings.Compare(a.itemKey, b.itemKey), strings.Compare(a.region, b.region),
		bytes.Compare(a.salesOrg[:], b.salesOrg[:]), strings.Compare(a.productGroup, b.productGroup))
}

// keyColumns are the keys' characteristics as the statements' arrays.
type keyColumns struct {
	customers, salesOrgs             []uuid.UUID
	itemKeys, regions, productGroups []string
}

func columnsOf(keys []segmentKey) keyColumns {
	n := len(keys)
	c := keyColumns{customers: make([]uuid.UUID, n), salesOrgs: make([]uuid.UUID, n), itemKeys: make([]string, n), regions: make([]string, n),
		productGroups: make([]string, n)}
	for i, k := range keys {
		c.customers[i], c.salesOrgs[i], c.itemKeys[i], c.regions[i], c.productGroups[i] = k.customer, k.salesOrg, k.itemKey, k.region, k.productGroup
	}
	return c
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
	slices.SortFunc(keys, compareKeys)
	found, err := readSegments(ctx, tx, tenant, keys)
	if err != nil || len(found) == len(keys) {
		return found, err
	}
	keys = slices.DeleteFunc(keys, func(k segmentKey) bool { _, ok := found[k]; return ok })
	ids := make([]uuid.UUID, len(keys))
	for i := range keys {
		ids[i] = uuid.Must(uuid.NewV7())
	}
	c := columnsOf(keys)
	if _, err := tx.Exec(ctx, `INSERT INTO ledger.profitability_segment (tenant_id, id, customer_id, item_key, region, sales_organization_id, product_group)
		SELECT $1, i, nullif(c, $8), nullif(k, ''), nullif(r, ''), nullif(o, $8), nullif(g, '')
		FROM unnest($2::uuid[], $3::uuid[], $4::text[], $5::text[], $6::uuid[], $7::text[]) WITH ORDINALITY AS w(i, c, k, r, o, g, n) ORDER BY n
		ON CONFLICT DO NOTHING`, tenant, ids, c.customers, c.itemKeys, c.regions, c.salesOrgs, c.productGroups, uuid.Nil); err != nil {
		return nil, fmt.Errorf("ledger: write profitability segments: %w", err)
	}
	written, err := readSegments(ctx, tx, tenant, keys)
	maps.Copy(found, written)
	return found, err
}

// readSegments reads the tenant's segments of the keys, keyed by them, as
// the unique index profitability_segment_combination compares them; a key
// the tenant has no segment of is absent.
func readSegments(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, keys []segmentKey) (map[segmentKey]uuid.UUID, error) {
	c := columnsOf(keys)
	// The literals, not parameters, so that a generic plan still matches
	// the unique index's expressions.
	rows, _ := tx.Query(ctx, `SELECT w.c, w.k, w.r, w.o, w.g, s.id FROM unnest($2::uuid[], $3::text[], $4::text[], $5::uuid[], $6::text[]) AS w(c, k, r, o, g)
		JOIN ledger.profitability_segment s ON s.tenant_id = $1
			AND coalesce(s.customer_id, '00000000-0000-0000-0000-000000000000'::uuid) = w.c AND coalesce(s.item_key, '') = w.k
			AND coalesce(s.region, '') = w.r AND coalesce(s.sales_organization_id, '00000000-0000-0000-0000-000000000000'::uuid) = w.o
			AND coalesce(s.product_group, '') = w.g`,
		tenant, c.customers, c.itemKeys, c.regions, c.salesOrgs, c.productGroups)
	found := map[segmentKey]uuid.UUID{}
	var k segmentKey
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&k.customer, &k.itemKey, &k.region, &k.salesOrg, &k.productGroup, &id}, func() error {
		found[k] = id
		return nil
	}); err != nil {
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
func (e *Endpoints) checkEnteredSegments(ctx context.Context, tx pgx.Tx, v prepared) error {
	refs, err := e.enteredRefs(ctx, tx, v.lines)
	if err != nil {
		return err
	}
	blocks := map[uuid.UUID]string{}
	for i, l := range v.lines {
		s := l.enteredSegment
		field := fmt.Sprintf("lines[%d].profitability_segment", i)
		switch {
		case s == nil:
			continue
		case *s == (Characteristics{}):
			return segmentInvalid(field, "empty", fmt.Sprintf("Line %d enters a profitability segment without a characteristic.", i+1))
		case !v.accounts[l.AccountID].segment:
			return segmentInvalid(field, "not_on_account", fmt.Sprintf("Line %d enters a profitability segment on an account whose lines carry none "+
				"(controlling.profitability_segments).", i+1))
		case s.ItemKey != nil && (strings.TrimSpace(*s.ItemKey) == "" || utf8.RuneCountInString(*s.ItemKey) > 40):
			return segmentInvalid(field+".item_key", "invalid", fmt.Sprintf("Line %d's item key is blank or longer than 40 characters.", i+1))
		}
		if err := checkEnteredFurther(i, v.le.ID, s, refs); err != nil {
			return err
		}
		if s.CustomerID == nil {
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
		problem.FieldError{Field: field, Code: code, Message: "a customer, an item key, a region, a sales organization or a product group, on an account whose lines carry a segment"})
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
		for name, v := range map[string]*string{"item_key": s.ItemKey, "region": s.Region, "product_group": s.ProductGroup} {
			if v != nil {
				segment[name] = *v
			}
		}
		if s.SalesOrganizationID != nil {
			segment["sales_organization_id"] = *s.SalesOrganizationID
		}
		line["profitability_segment"] = segment
	}
}

// nameSegments names the entries' lines' profitability segments as they
// are now, read once for all the lines: their customers by number and
// name for a caller who may read business partners (partnerNames), for
// any other by id alone; their sales organizations by code.
func (e *Endpoints) nameSegments(ctx context.Context, reps []*gen.JournalEntry) error {
	segments, customers, orgs := segmentsOfEntries(reps)
	names, err := e.segmentCustomerNames(ctx, customers)
	if err != nil {
		return err
	}
	units, err := e.segmentUnits(ctx, orgs)
	if err != nil {
		return err
	}
	for _, s := range segments {
		if n, ok := names[s.CustomerID.Value]; ok && s.CustomerID.Set {
			s.CustomerNumber, s.CustomerName = gen.NewOptString(n.Number), gen.NewOptString(n.Name)
		}
		if u, ok := units[s.SalesOrganizationID.Value]; ok && s.SalesOrganizationID.Set {
			s.SalesOrganizationCode = gen.NewOptString(u.Code)
		}
	}
	return nil
}

// segmentsOfEntries are the entries' lines' segments, with the customers
// and sales organizations they name.
func segmentsOfEntries(reps []*gen.JournalEntry) (segments []*gen.ProfitabilitySegment, customers, orgs []uuid.UUID) {
	for _, rep := range reps {
		for i := range rep.Lines {
			ps := &rep.Lines[i].ProfitabilitySegment
			if !ps.Set {
				continue
			}
			segments = append(segments, &ps.Value)
			if id, ok := ps.Value.CustomerID.Get(); ok {
				customers = append(customers, id)
			}
			if id, ok := ps.Value.SalesOrganizationID.Get(); ok {
				orgs = append(orgs, id)
			}
		}
	}
	return segments, customers, orgs
}

// segmentCustomerNames are partnerNames of the customers, none for none.
func (e *Endpoints) segmentCustomerNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]PartnerName, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return e.partnerNames(ctx, ids)
}

// segmentUnits reads the sales organizations, none for none.
func (e *Endpoints) segmentUnits(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]tenancy.Unit, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if e.Organizations == nil {
		return nil, ErrNoSources
	}
	units, err := e.Organizations.OrgUnits(ctx, distinct(ids))
	if err != nil {
		return nil, fmt.Errorf("ledger: sales organizations of profitability segments: %w", err)
	}
	return units, nil
}
