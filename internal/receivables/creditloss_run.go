package receivables

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A run of the allowance for expected credit losses (V020; ADR-0063 As
// built V020): a company's customer items open on a key date, as the
// aging as at a key date reads them (ledger.OpenItems.ReceivableOn, T75l),
// provided for by its matrix. Per customer, each debit item falls in the
// bucket of its days past its net due date; the customer's credit items
// (credit memos, payments on account, a dispute's write-off, which leaves
// a credit beside the item it wrote off, ADR-0065 T86d) are set against
// its debits from the oldest bucket to the newest, so what the customer
// owes net is what is provided for; a customer down payment (special G/L
// item A) is an advance, no receivable, and is left out. A bucket's base
// times its rate, the customer's group's or the matrix's, rounded half
// away from zero to the minor unit, is its allowance. A run is computed
// anew at every call and keeps what it used: a later change of the matrix
// changes none of it.

// RunComputed is a run's status once computed: nothing is posted.
const RunComputed = "computed"

// LossRun is a row of receivables.credit_loss_run: Exponent is its
// currency's minor-unit digits, Buckets its lines' sums per bucket.
type LossRun struct {
	ID            uuid.UUID
	LegalEntityID uuid.UUID
	KeyDate       time.Time
	Status        string
	MatrixVersion int32
	Days          []int32
	Currency      string
	Exponent      int
	Customers     int32
	Items         int32
	Open          money.Minor
	Credit        money.Minor
	Base          money.Minor
	Allowance     money.Minor
	Buckets       []LossSum
	// Posting is how the run was posted, nil while it is computed;
	// Reversal how it was reversed, nil unless it is (V020 slice 2).
	Posting   *LossPosting
	Reversal  *LossReversal
	Version   int32
	CreatedAt time.Time
	CreatedBy uuid.UUID
	UpdatedAt time.Time
	UpdatedBy uuid.UUID
}

// LossSum is what a line, a bucket or a customer adds up to: its debit
// items, what they were booked at, the credits set against them, what is
// left and its allowance.
type LossSum struct {
	Items     int32       `json:"items"`
	Open      money.Minor `json:"open"`
	Credit    money.Minor `json:"credit"`
	Base      money.Minor `json:"base"`
	Allowance money.Minor `json:"allowance"`
}

// add adds another sum to this one; a sum out of range is
// money.ErrOverflow.
func (s *LossSum) add(o LossSum) error {
	var sums [4]money.Minor
	for i, pair := range [][2]money.Minor{{s.Open, o.Open}, {s.Credit, o.Credit}, {s.Base, o.Base}, {s.Allowance, o.Allowance}} {
		v, err := money.Sum(pair[0], pair[1])
		if err != nil {
			return err
		}
		sums[i] = v
	}
	s.Items += o.Items
	s.Open, s.Credit, s.Base, s.Allowance = sums[0], sums[1], sums[2], sums[3]
	return nil
}

// LossLine is a line of a run: a customer's debit items in a bucket (0 not
// due, k overdue past the (k-1)-th of the run's days), the group whose
// rate applied ("" for none) and the rate.
type LossLine struct {
	Customer uuid.UUID
	Bucket   int
	Group    string
	Rate     string
	LossSum
}

// tooLarge is the refusal of amounts that add up out of range.
func tooLarge() error {
	return problem.Unprocessable("receivables.amount_too_large", "The open items' amounts add up out of range.")
}

// CreateLossRun computes a company's allowance on the key date by its
// matrix and keeps it as a run with its lines, publishing
// CreditLossRunChanged with its audit record.
func (e *Endpoints) CreateLossRun(ctx context.Context, legalEntity uuid.UUID, keyDate time.Time) (LossRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return LossRun{}, err
	}
	le, err := e.lossCompany(ctx, legalEntity)
	if err != nil {
		return LossRun{}, err
	}
	if y := keyDate.Year(); y < minKeyYear || y > maxKeyYear {
		return LossRun{}, problem.Invalid("receivables.key_date_out_of_range", "key_date",
			fmt.Sprintf("The key date is in the years %d to %d.", minKeyYear, maxKeyYear))
	}
	m, ok, err := readLossMatrix(ctx, tx, le.ID, false)
	if err != nil {
		return LossRun{}, err
	}
	if !ok {
		return LossRun{}, problem.Invalid("receivables.no_credit_loss_matrix", "legal_entity_id", "Company "+le.Code+
			" has no provision matrix for expected credit losses: set one up (POST /v1/credit-loss-matrices).")
	}
	items, err := e.OpenItems.ReceivableOn(ctx, le.ID, nil, keyDate)
	if err != nil {
		return LossRun{}, fmt.Errorf("receivables: customer items of company %s open on %s: %w", le.Code, keyDate.Format(time.DateOnly), err)
	}
	lines, err := provide(items, keyDate, m)
	if err != nil {
		return LossRun{}, err
	}
	run := LossRun{ID: uuid.Must(uuid.NewV7()), LegalEntityID: le.ID, KeyDate: keyDate, Status: RunComputed, MatrixVersion: m.Version, Days: m.Days,
		Currency: le.LocalCurrency}
	if err := insertLossRun(ctx, tx, p, run, lines); err != nil {
		return LossRun{}, fmt.Errorf("receivables: credit loss run of company %s on %s: %w", le.Code, keyDate.Format(time.DateOnly), err)
	}
	written, err := loadLossRun(ctx, tx, run.ID)
	if err != nil {
		return LossRun{}, err
	}
	return written, recordLossRun(ctx, "receivables.credit_loss_run.create", written, le.Code, nil)
}

// owed is a customer's debit items per bucket and the credits it holds.
type owed struct {
	buckets []LossSum
	credit  money.Minor
}

// provide computes the lines of the items on the key date by the matrix,
// a line per customer and bucket holding a debit item, ordered by
// customer and bucket. Sums out of range are refused (422
// receivables.amount_too_large).
func provide(items []ledger.ReceivableItem, key time.Time, m LossMatrix) ([]LossLine, error) {
	slots := lossBuckets(m.Days)
	by := map[uuid.UUID]*owed{}
	var customers []uuid.UUID
	for _, it := range items {
		if it.SpecialGL != nil || it.AmountLC == 0 {
			continue
		}
		o, ok := by[it.PartnerID]
		if !ok {
			o = &owed{buckets: make([]LossSum, slots)}
			by[it.PartnerID], customers = o, append(customers, it.PartnerID)
		}
		if err := o.take(it, key, m.Days); err != nil {
			return nil, tooLarge()
		}
	}
	slices.SortFunc(customers, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	groups := m.groupOf()
	var lines []LossLine
	for _, c := range customers {
		rates, group := m.Rates, ""
		if g, ok := groups[c]; ok {
			rates, group = g.Rates, g.Code
		}
		out, err := by[c].lines(c, group, rates)
		if err != nil {
			return nil, err
		}
		lines = append(lines, out...)
	}
	return lines, nil
}

// take adds an item to what the customer owes: a debit to its bucket, a
// credit to the credits it holds.
func (o *owed) take(it ledger.ReceivableItem, key time.Time, days []int32) error {
	if it.AmountLC < 0 {
		c, err := money.Sum(o.credit, -it.AmountLC) // a booked amount is never the most negative int64
		o.credit = c
		return err
	}
	b := &o.buckets[ledger.AgingBucket(it.DaysOverdue(key), true, days)] // a customer item always has a due date
	return b.add(LossSum{Items: 1, Open: it.AmountLC})
}

// lines sets the customer's credits against its debits from the oldest
// bucket to the newest and gives a line per bucket holding a debit item:
// what is left times the bucket's rate, rounded half away from zero.
func (o *owed) lines(customer uuid.UUID, group string, rates []string) ([]LossLine, error) {
	left := o.credit
	for s := len(o.buckets) - 1; s >= 0; s-- {
		b := &o.buckets[s]
		b.Credit = min(left, b.Open)
		left -= b.Credit
		b.Base = b.Open - b.Credit
	}
	var out []LossLine
	for s, b := range o.buckets {
		if b.Items == 0 {
			continue
		}
		allowance, err := money.Scale(b.Base, rates[s], 100)
		if err != nil {
			return nil, fmt.Errorf("receivables: allowance of %s at %s%%: %w", b.Base, rates[s], err)
		}
		b.Allowance = allowance
		out = append(out, LossLine{Customer: customer, Bucket: s, Group: group, Rate: rates[s], LossSum: b})
	}
	return out, nil
}

// insertLossRun writes the run with its totals, the sums of its lines,
// and the lines (the deferred credit_loss_run_totals holds the two to
// each other at commit).
func insertLossRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run LossRun, lines []LossLine) error {
	var total LossSum
	customers := map[uuid.UUID]bool{}
	n := len(lines)
	cols := struct {
		customers                     []uuid.UUID
		buckets, items                []int32
		groups, rates                 []*string
		open, credit, base, allowance []int64
	}{make([]uuid.UUID, n), make([]int32, n), make([]int32, n), make([]*string, n), make([]*string, n), make([]int64, n), make([]int64, n),
		make([]int64, n), make([]int64, n)}
	for i, l := range lines {
		if err := total.add(l.LossSum); err != nil {
			return tooLarge()
		}
		customers[l.Customer] = true
		rate := l.Rate
		cols.customers[i], cols.buckets[i], cols.items[i], cols.rates[i] = l.Customer, int32(l.Bucket), l.Items, &rate // a bucket is 0-7
		if l.Group != "" {
			g := l.Group
			cols.groups[i] = &g
		}
		cols.open[i], cols.credit[i], cols.base[i], cols.allowance[i] = int64(l.Open), int64(l.Credit), int64(l.Base), int64(l.Allowance)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_run (tenant_id, id, legal_entity_id, key_date, status, matrix_version, aging_days, currency,
			customer_count, item_count, open_amount, credit_applied, base_amount, allowance, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15)`, p.TenantID, run.ID, run.LegalEntityID, run.KeyDate, run.Status,
		run.MatrixVersion, run.Days, run.Currency, len(customers), total.Items, total.Open, total.Credit, total.Base, total.Allowance, p.ID); err != nil {
		return fmt.Errorf("insert the run: %w", err)
	}
	if n == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_run_line (tenant_id, run_id, customer_id, bucket, group_code, item_count, open_amount,
			credit_applied, base_amount, rate_percent, allowance)
		SELECT $1, $2, c, b, g, i, o, cr, ba, r::numeric, a FROM unnest($3::uuid[], $4::int[], $5::text[], $6::int[], $7::bigint[], $8::bigint[],
			$9::bigint[], $10::text[], $11::bigint[]) AS t(c, b, g, i, o, cr, ba, r, a)`,
		p.TenantID, run.ID, cols.customers, cols.buckets, cols.groups, cols.items, cols.open, cols.credit, cols.base, cols.rates, cols.allowance)
	if err != nil {
		return fmt.Errorf("insert %d lines: %w", n, err)
	}
	return nil
}

// lossRunSelect reads runs with their currency's digits and their lines'
// sums per bucket.
const lossRunSelect = `SELECT r.id, r.legal_entity_id, r.key_date, r.status, r.matrix_version, r.aging_days, r.currency, c.exponent, r.customer_count,
		r.item_count, r.open_amount, r.credit_applied, r.base_amount, r.allowance,
		coalesce((SELECT json_agg(json_build_object('bucket', b.bucket, 'items', b.items, 'open', b.open, 'credit', b.credit, 'base', b.base,
				'allowance', b.allowance) ORDER BY b.bucket)
			FROM (SELECT l.bucket, sum(l.item_count) AS items, sum(l.open_amount) AS open, sum(l.credit_applied) AS credit, sum(l.base_amount) AS base,
				sum(l.allowance) AS allowance FROM receivables.credit_loss_run_line l WHERE l.tenant_id = r.tenant_id AND l.run_id = r.id GROUP BY l.bucket) b), '[]'),
		(SELECT json_build_object('previous_run_id', p.previous_run_id, 'previous_key_date', to_char(pr.key_date, 'YYYY-MM-DD"T00:00:00Z"'), 'previous_allowance', p.previous_allowance,
			'change', p.change, 'entry_id', p.journal_entry_id, 'entry_year', p.journal_entry_year, 'document_number', p.document_number,
			'posted_at', p.posted_at, 'posted_by', p.posted_by)
			FROM receivables.credit_loss_posting p LEFT JOIN receivables.credit_loss_run pr ON pr.tenant_id = p.tenant_id AND pr.id = p.previous_run_id
			WHERE p.tenant_id = r.tenant_id AND p.run_id = r.id),
		(SELECT json_build_object('entry_id', v.journal_entry_id, 'entry_year', v.journal_entry_year, 'document_number', v.document_number,
			'reason', v.reason, 'reversed_at', v.reversed_at, 'reversed_by', v.reversed_by)
			FROM receivables.credit_loss_reversal v WHERE v.tenant_id = r.tenant_id AND v.run_id = r.id),
		r.version, r.created_at, r.created_by, r.updated_at, r.updated_by
	FROM receivables.credit_loss_run r JOIN ref.currency c ON c.code = r.currency`

// bucketSum is a bucket's sums as lossRunSelect gives them.
type bucketSum struct {
	Bucket int `json:"bucket"`
	LossSum
}

func scanLossRun(row pgx.Row) (LossRun, error) {
	var r LossRun
	var sums []bucketSum
	err := row.Scan(&r.ID, &r.LegalEntityID, &r.KeyDate, &r.Status, &r.MatrixVersion, &r.Days, &r.Currency, &r.Exponent, &r.Customers, &r.Items,
		&r.Open, &r.Credit, &r.Base, &r.Allowance, &sums, &r.Posting, &r.Reversal, &r.Version, &r.CreatedAt, &r.CreatedBy, &r.UpdatedAt, &r.UpdatedBy)
	if err != nil {
		return LossRun{}, fmt.Errorf("scan credit loss run: %w", err)
	}
	r.Buckets = make([]LossSum, lossBuckets(r.Days))
	for _, s := range sums {
		r.Buckets[s.Bucket] = s.LossSum // a line's bucket is one of its run's
	}
	return r, nil
}

// loadLossRun reads a run whatever its company; GetLossRun applies company
// access.
func loadLossRun(ctx context.Context, tx pgx.Tx, id uuid.UUID) (LossRun, error) {
	r, err := scanLossRun(tx.QueryRow(ctx, lossRunSelect+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return LossRun{}, problem.NotFoundOf("credit loss run")
	}
	if err != nil {
		return LossRun{}, fmt.Errorf("receivables: read credit loss run %s: %w", id, err)
	}
	return r, nil
}

// GetLossRun returns a run of a company the caller may act in; another's
// is not found, so ids cannot be probed (04 §4.9).
func GetLossRun(ctx context.Context, id uuid.UUID) (LossRun, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return LossRun{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return LossRun{}, fmt.Errorf("receivables: company access for credit loss run %s: %w", id, err)
	}
	r, err := loadLossRun(ctx, tx, id)
	if err == nil && !access.Allows(r.LegalEntityID) {
		return LossRun{}, problem.NotFoundOf("credit loss run")
	}
	return r, err
}

// lossExponent is the minor-unit digits of the company's currency.
func lossExponent(ctx context.Context, tx pgx.Tx, le tenancy.Entity) (int, error) {
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil) // a company's currency is a known one
	if err != nil {
		return 0, fmt.Errorf("receivables: currency of company %s: %w", le.Code, err)
	}
	return exp, nil
}

// recordLossRun adds the audit record of a run's change and publishes
// CreditLossRunChanged in the same transaction (ADR-0007, ADR-0011), with
// its totals, never its lines, and, once posted, the change it posted and
// the entries; before is its status before (nil when computed). The
// reason a run was reversed is in neither.
func recordLossRun(ctx context.Context, action string, r LossRun, company string, before *string) error {
	payload := map[string]any{"credit_loss_run_id": r.ID, "legal_entity_id": r.LegalEntityID, "legal_entity_code": company,
		"key_date": r.KeyDate.Format(time.DateOnly), "matrix_version": r.MatrixVersion, "customer_count": r.Customers, "item_count": r.Items,
		"base_amount": money.EventAmount(r.Base, r.Currency, r.Exponent), "allowance": money.EventAmount(r.Allowance, r.Currency, r.Exponent),
		"status": r.Status, "status_before": before, "version": r.Version, "allowance_change": nil, "journal_entry_id": nil,
		"reversal_journal_entry_id": nil}
	if r.Posting != nil {
		payload["allowance_change"] = money.EventAmount(r.Posting.Change, r.Currency, r.Exponent)
		payload["journal_entry_id"] = r.Posting.EntryID
	}
	if r.Reversal != nil {
		payload["reversal_journal_entry_id"] = r.Reversal.EntryID
	}
	if err := audit.Record(ctx, action, "receivables.credit_loss_run", r.ID, payload,
		outbox.Event{Context: "receivables", Name: "credit_loss_run_changed", AggregateType: "receivables.credit_loss_run", AggregateID: r.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of credit loss run %s: %w", action, r.ID, err)
	}
	return nil
}

// RunCustomer is a customer of a run with its number and name, the group
// whose rates applied ("" for none), its lines in bucket order and their
// sums.
type RunCustomer struct {
	ID     uuid.UUID
	Number string
	Name   string
	Group  string
	Lines  []LossLine
	Total  LossSum
}

// RunCustomers is a page of a run's customers and the token of the next
// page ("" for none).
type RunCustomers struct {
	Customers []RunCustomer
	Next      string
}

// runCustomerCursor is where a page of a run's customers ends: its last
// customer.
type runCustomerCursor struct {
	After uuid.UUID `json:"after"`
}

// LossRunCustomers reads a page of the run's customers by id, each with
// its lines: the page's customers are chosen first and then read whole,
// so a customer's lines are never split across pages.
func (e *Endpoints) LossRunCustomers(ctx context.Context, r LossRun, size int32, sizeSet bool, token *string) (RunCustomers, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return RunCustomers{}, err
	}
	n, err := pagination.Size(size, sizeSet)
	if err != nil {
		return RunCustomers{}, fmt.Errorf("receivables: page of credit loss run %s: %w", r.ID, err)
	}
	scope := "listCreditLossRunCustomers|" + r.ID.String()
	var after uuid.UUID
	if token != nil {
		var c runCustomerCursor
		if err := e.Pages.Decode(scope, *token, &c); err != nil {
			return RunCustomers{}, fmt.Errorf("receivables: page of credit loss run %s: %w", r.ID, err)
		}
		after = c.After
	}
	rows, _ := tx.Query(ctx, `SELECT customer_id, bucket, coalesce(group_code, ''), rate_percent::text, item_count, open_amount, credit_applied,
			base_amount, allowance
		FROM receivables.credit_loss_run_line WHERE run_id = $1 AND customer_id IN (SELECT DISTINCT customer_id FROM receivables.credit_loss_run_line
			WHERE run_id = $1 AND customer_id > $2 ORDER BY customer_id LIMIT $3)
		ORDER BY customer_id, bucket`, r.ID, after, n+1)
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LossLine, error) {
		var l LossLine
		return l, row.Scan(&l.Customer, &l.Bucket, &l.Group, &l.Rate, &l.Items, &l.Open, &l.Credit, &l.Base, &l.Allowance)
	})
	if err != nil {
		return RunCustomers{}, fmt.Errorf("receivables: lines of credit loss run %s: %w", r.ID, err)
	}
	customers := runCustomersOf(lines)
	var out RunCustomers
	if len(customers) > n {
		customers = customers[:n]
		out.Next, _ = e.Pages.Encode(scope, runCustomerCursor{After: customers[n-1].ID}) // a uuid always encodes
	}
	return out, e.nameCustomers(ctx, r, customers, &out)
}

// runCustomersOf gathers lines ordered by customer into their customers,
// each with its lines' sums. A sum cannot overflow: every amount of a line
// is at least zero (credit_loss_run_line_amounts) and the run's totals,
// bigint, are the same sums over all its customers
// (credit_loss_run_totals).
func runCustomersOf(lines []LossLine) []RunCustomer {
	var out []RunCustomer
	for _, l := range lines {
		if len(out) == 0 || out[len(out)-1].ID != l.Customer {
			out = append(out, RunCustomer{ID: l.Customer, Group: l.Group})
		}
		c := &out[len(out)-1]
		c.Lines = append(c.Lines, l)
		c.Total.Items += l.Items
		c.Total.Open += l.Open
		c.Total.Credit += l.Credit
		c.Total.Base += l.Base
		c.Total.Allowance += l.Allowance
	}
	return out
}

// nameCustomers puts the page's customers on it with their numbers and
// names.
func (e *Endpoints) nameCustomers(ctx context.Context, r LossRun, customers []RunCustomer, out *RunCustomers) error {
	ids := make([]uuid.UUID, len(customers))
	for i, c := range customers {
		ids[i] = c.ID
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return fmt.Errorf("receivables: customers of credit loss run %s: %w", r.ID, err)
	}
	for i := range customers {
		customers[i].Number, customers[i].Name = names[customers[i].ID].Number, names[customers[i].ID].Name
	}
	out.Customers = customers
	return nil
}
