package db

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Profitability segments on journal lines (V158, migrations
// 000599_profitability_segment and 000600_validate_profitability_segment;
// ADR-0075 As built V158): a segment names a characteristic, its item key
// as a sales item's, once per combination and kept; a line names one of
// its tenant's, held on the table and every partition; the item key of a
// customer invoice item (000601_customer_invoice_item_key); balances by
// segment (000604_profitability_segment_balance, V157); the further
// characteristics (000605_profitability_characteristics to
// 000608_profitability_segment_values_drop, V159).

const profitabilitySegmentSQL = `INSERT INTO ledger.profitability_segment (tenant_id, id, customer_id, item_key) VALUES ($1, $2, $3, $4)`

func TestProfitabilitySegmentRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	customer, key := id(), "BRACKET-M8"
	var none *string
	var nobody *uuid.UUID
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(profitabilitySegmentSQL, f.tenant, id(), customer, key), step(profitabilitySegmentSQL, f.tenant, id(), customer, none),
			step(profitabilitySegmentSQL, f.tenant, id(), nobody, key))
	})
	for name, c := range map[string]struct {
		customer *uuid.UUID
		key      *string
		want     string
	}{
		"no characteristic":           {nobody, none, "profitability_segment_characteristics"},
		"a blank item key":            {&customer, ptr("  "), "profitability_segment_item_key_check"},
		"an item key of 41":           {&customer, ptr(strings.Repeat("k", 41)), "profitability_segment_item_key_check"},
		"a combination again":         {&customer, &key, "profitability_segment_combination"},
		"a customer alone again":      {&customer, none, "profitability_segment_combination"},
		"an item key alone again":     {nobody, &key, "profitability_segment_combination"},
		"another customer's same key": {ptr(id()), &key, ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := asApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, profitabilitySegmentSQL, f.tenant, id(), c.customer, c.key) })
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want accepted", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("another tenant holds the same combination", func(t *testing.T) {
		other := newFixture(t)
		mustApp(t, other.tenant, func(tx pgx.Tx) error { return exec(tx, profitabilitySegmentSQL, other.tenant, id(), customer, key) })
	})
	for name, sql := range map[string]string{
		"changed": `UPDATE ledger.profitability_segment SET item_key = 'OTHER' WHERE customer_id = $1`,
		"deleted": `DELETE FROM ledger.profitability_segment WHERE customer_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			do := func(tx pgx.Tx) error { return exec(tx, sql, customer) }
			failsWith(t, asApp(t, f.tenant, do), "permission denied")
			failsWith(t, asApp(t, f.tenant, asOwner(do)), "is insert-only")
		})
	}
}

func ptr[T any](v T) *T { return &v }

// segmentLine inserts an entry of the fixture's company in March 2026 whose
// expense line carries the profitability segment given.
func (f fixture) segmentLine(tx pgx.Tx, segment *uuid.UUID) error {
	_, err := f.segmentEntry(tx, segment)
	return err
}

// segmentEntry is segmentLine, giving the entry's id.
func (f fixture) segmentEntry(tx pgx.Tx, segment *uuid.UUID) (uuid.UUID, error) {
	je := id()
	if err := exec(tx, `INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type,
		document_number, document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, source_context, posted_by)
		VALUES ($1,2026,$2,$3,$4,3,'SA',$5,'2026-03-10','2026-03-10','USD','USD','EUR',1,0.9,'ledger',$6)`,
		f.tenant, je, f.entity, f.ledger, je.String()[24:], f.actor); err != nil {
		return je, err
	}
	const line = `INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period,
		posting_date, account_id, amount_tc, amount_lc, amount_gc, profitability_segment_id) VALUES ($1,2026,$2,$3,$4,$5,3,'2026-03-10',$6,$7,$7,$8,$9)`
	if err := exec(tx, line, f.tenant, je, 1, f.entity, f.ledger, f.expense, 100, 90, segment); err != nil {
		return je, err
	}
	return je, exec(tx, line, f.tenant, je, 2, f.entity, f.ledger, f.bank, -100, -90, nil)
}

func TestJournalLineProfitabilitySegment(t *testing.T) {
	need(t)
	f := newFixture(t)
	segment := id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, profitabilitySegmentSQL, f.tenant, segment, id(), "BRACKET-M8") })
	t.Run("a segment of the tenant", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error { return f.segmentLine(tx, &segment) })
	})
	t.Run("an unknown segment", func(t *testing.T) {
		unknown := id()
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return f.segmentLine(tx, &unknown) }), "journal_line_profitability_segment_fkey")
	})
	t.Run("another tenant's segment", func(t *testing.T) {
		other := newFixture(t)
		failsWith(t, asApp(t, other.tenant, func(tx pgx.Tx) error { return other.segmentLine(tx, &segment) }), "journal_line_profitability_segment_fkey")
	})
	t.Run("the key is validated on the table and every partition", func(t *testing.T) {
		var tables, checked int
		if err := testDB.QueryRow(t.Context(), `SELECT (SELECT count(*) + 1 FROM pg_inherits WHERE inhparent = 'ledger.journal_line'::regclass),
				(SELECT count(*) FROM pg_constraint WHERE conname = 'journal_line_profitability_segment_fkey' AND convalidated)`).Scan(&tables, &checked); err != nil {
			t.Fatal(err)
		}
		if checked != tables {
			t.Errorf("validated keys: got %d, want %d (the table and its partitions)", checked, tables)
		}
	})
	t.Run("an account carries no segment until the configuration says so", func(t *testing.T) {
		var carries bool
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT profitability_segment FROM ledger.gl_account WHERE id = $1`, f.expense).Scan(&carries)
		})
		if carries {
			t.Error("a new account's profitability_segment: got true, want false")
		}
	})
}

const (
	invoiceHeaderSQL = `INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
		currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'CI1', gen_random_uuid(), gen_random_uuid(), 'invoice', '2026-03-10', 'EUR', 100, 0, 100, 'draft', $3, $3)`
	invoiceItemKeySQL = `INSERT INTO receivables.customer_invoice_item (tenant_id, customer_invoice_id, item_no, account_id, net_amount, tax_amount, item_key)
		VALUES ($1, $2, $3, gen_random_uuid(), 100, 0, $4)`
)

func TestCustomerInvoiceItemKey(t *testing.T) {
	need(t)
	tenant, actor, doc := id(), id(), id()
	header, item := invoiceHeaderSQL, invoiceItemKeySQL
	mustApp(t, tenant, func(tx pgx.Tx) error {
		return all(tx, step(header, tenant, doc, actor), step(item, tenant, doc, 1, "BRACKET-M8"), step(item, tenant, doc, 2, nil))
	})
	for name, key := range map[string]string{"blank": " ", "41 characters": strings.Repeat("k", 41)} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, tenant, func(tx pgx.Tx) error { return exec(tx, item, tenant, doc, 3, key) }), "customer_invoice_item_item_key_check")
		})
	}
}

// TestProfitabilitySegmentDownRefused: 000599's down refuses to drop the
// segments posted lines carry, and 000601's an item's key (06 §6.4),
// whichever tenant holds them.
func TestProfitabilitySegmentDownRefused(t *testing.T) {
	need(t)
	tenant, doc := id(), id()
	downRefused(t, migrationNamed(t, "000599_profitability_segment").Down, tenant,
		[]stmt{step(profitabilitySegmentSQL, tenant, id(), id(), "K")}, "profitability segments exist")
	downRefused(t, migrationNamed(t, "000601_customer_invoice_item_key").Down, tenant,
		[]stmt{step(invoiceHeaderSQL, tenant, doc, id()), step(invoiceItemKeySQL, tenant, doc, 1, "K")}, "customer invoice items with an item key exist")
}

const furtherSegmentSQL = `INSERT INTO ledger.profitability_segment (tenant_id, id, customer_id, item_key, region, sales_organization_id, product_group)
	VALUES ($1, $2, $3, $4, $5, $6, $7)`

// TestProfitabilityCharacteristicsRules (V159): a region is an ISO 3166
// code, a product group a material group, any one characteristic makes a
// segment, and one combination of the five is one row.
func TestProfitabilityCharacteristicsRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	customer, org, key := id(), id(), "M-100"
	var none *string
	var nobody *uuid.UUID
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(furtherSegmentSQL, f.tenant, id(), customer, key, "DE-BY", org, "BRACKETS"),
			step(furtherSegmentSQL, f.tenant, id(), customer, key, "DE", org, "BRACKETS"))
	})
	for name, c := range map[string]struct {
		region, group *string
		org           *uuid.UUID
		want          string
	}{
		"a region alone":                {ptr("CA-QC"), none, nobody, ""},
		"a sales organization alone":    {none, none, ptr(id()), ""},
		"a product group alone":         {none, ptr("SEALS"), nobody, ""},
		"a region in lower case":        {ptr("de-by"), none, nobody, "profitability_segment_region_check"},
		"a subdivision of four":         {ptr("DE-BAVA"), none, nobody, "profitability_segment_region_check"},
		"a product group of ten":        {none, ptr("ABCDEFGHIJ"), nobody, "profitability_segment_product_group_check"},
		"a product group in lower case": {none, ptr("seals"), nobody, "profitability_segment_product_group_check"},
		"the five again":                {ptr("DE-BY"), ptr("BRACKETS"), &org, "profitability_segment_combination"},
	} {
		t.Run(name, func(t *testing.T) {
			var c1 *uuid.UUID
			var k *string
			if c.want == "profitability_segment_combination" {
				c1, k = &customer, &key
			}
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				return exec(tx, furtherSegmentSQL, f.tenant, id(), c1, k, c.region, c.org, c.group)
			})
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want accepted", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
}

// TestProfitabilityCharacteristicsDownRefused: 000605's down refuses to
// drop a segment's further characteristic, whichever tenant holds it.
func TestProfitabilityCharacteristicsDownRefused(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000605_profitability_characteristics").Down, tenant,
		[]stmt{step(furtherSegmentSQL, tenant, id(), nil, nil, "DE", nil, nil)}, "profitability segments with a region")
}

// segmentMovement is a line of the scene's document of 1 EA naming the
// customer and the item key its cost of goods sold line was posted with.
func (s inventoryScene) segmentMovement(customer *uuid.UUID, key *string) stmt {
	return step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id,
			quantity, entry_quantity, entry_uom_code, customer_id, item_key) VALUES ($1, $2, 1, 1, $3, $4, $5, 1, 1, 'EA', $6, $7)`,
		s.tenant, s.doc, s.material, s.plant, s.location, customer, key)
}

// TestCostOfSalesCharacteristics (migration 000602_cost_of_sales_segments):
// a delivery item's key and a movement's are a sales item's key, and a
// movement may name its customer; the down refuses to drop either.
func TestCostOfSalesCharacteristics(t *testing.T) {
	need(t)
	customer := id()
	for name, c := range map[string]struct {
		key  *string
		want string
	}{
		"a key":       {ptr("BRACKET-M8"), ""},
		"no key":      {nil, ""},
		"a blank key": {ptr(" "), "_item_key_check"},
		"a key of 41": {ptr(strings.Repeat("k", 41)), "_item_key_check"},
	} {
		t.Run("a movement with "+name, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				return all(tx, s.valuation(), s.document(s.doc, "MD1", "561", nil), s.stockRow(), s.segmentMovement(&customer, c.key))
			})
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want accepted", err)
				}
				return
			}
			failsWith(t, err, "movement"+c.want)
		})
		t.Run("a delivery item with "+name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				return all(tx, s.header("OD1", "created"), step(`INSERT INTO shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no,
					order_item_no, material_id, description, quantity, uom_code, item_key) VALUES ($1, $2, 1, 1, gen_random_uuid(), 'Bracket', 5, 'BOX', $3)`,
					s.tenant, s.delivery, c.key))
			})
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want accepted", err)
				}
				return
			}
			failsWith(t, err, "outbound_delivery_item"+c.want)
		})
	}
	t.Run("the item key checks are validated (000603)", func(t *testing.T) {
		var n int
		if err := testDB.QueryRow(t.Context(), `SELECT count(*) FROM pg_constraint WHERE convalidated AND conname IN
				('customer_invoice_item_item_key_check', 'outbound_delivery_item_item_key_check', 'movement_item_key_check')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 3 {
			t.Errorf("validated item key checks: got %d, want 3", n)
		}
	})
	t.Run("the down refuses a movement's characteristics", func(t *testing.T) {
		s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
		downRefused(t, migrationNamed(t, "000602_cost_of_sales_segments").Down, s.tenant,
			[]stmt{s.valuation(), s.document(s.doc, "MD1", "561", nil), s.stockRow(), s.segmentMovement(&customer, nil)},
			"delivery items or movements with profitability characteristics exist")
	})
	t.Run("the down refuses a delivery item's key", func(t *testing.T) {
		s := shippingScene{tenant: id(), company: id(), delivery: id()}
		downRefused(t, migrationNamed(t, "000602_cost_of_sales_segments").Down, s.tenant,
			[]stmt{s.header("OD1", "created"), step(`INSERT INTO shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no,
				order_item_no, material_id, description, quantity, uom_code, item_key) VALUES ($1, $2, 1, 1, gen_random_uuid(), 'Bracket', 5, 'BOX', 'K')`,
				s.tenant, s.delivery)}, "delivery items or movements with profitability characteristics exist")
	})
}

// segmentBalances lists the tenant's segment balances as "account/segment
// debit_lc/credit_lc", sorted, as the query reads them (testDB or a
// transaction of the test's).
func (f fixture) segmentBalances(t *testing.T, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}) []string {
	t.Helper()
	rows, _ := q.Query(t.Context(), `SELECT account_id, profitability_segment_id, debit_lc, credit_lc
		FROM ledger.profitability_segment_balance WHERE tenant_id = $1`, f.tenant)
	var out []string
	var account, segment uuid.UUID
	var debit, credit int64
	if _, err := pgx.ForEachRow(rows, []any{&account, &segment, &debit, &credit}, func() error {
		out = append(out, fmt.Sprintf("%s/%s %d/%d", account, segment, debit, credit))
		return nil
	}); err != nil {
		t.Fatalf("read segment balances: %v", err)
	}
	slices.Sort(out)
	return out
}

// TestProfitabilitySegmentBalance: marking an entry projected adds its
// lines with a segment to ledger.profitability_segment_balance once (V157,
// 000604); only the projection writes balances, of the tenant's segments;
// the migration adds the lines projected before it.
func TestProfitabilitySegmentBalance(t *testing.T) {
	need(t)
	f := newFixture(t)
	c := centerFixture{fixture: f}
	segment := id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, profitabilitySegmentSQL, f.tenant, segment, id(), "BRACKET-M8") })
	post := func(t *testing.T) {
		t.Helper()
		var je uuid.UUID
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			var err error
			je, err = f.segmentEntry(tx, &segment)
			return err
		})
		c.enqueue(t, je)
	}
	check := func(t *testing.T, step string, want ...string) {
		t.Helper()
		if got := f.segmentBalances(t, testDB); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", step, got, want)
		}
	}
	post(t)
	check(t, "queued, not projected")
	c.projectAll(t)
	once := fmt.Sprintf("%s/%s 100/0", f.expense, segment)
	t.Run("the first projection adds the lines with a segment", func(t *testing.T) { check(t, "projected", once) })
	t.Run("a projected entry is not counted again", func(t *testing.T) {
		c.projectAll(t)
		check(t, "projected twice", once)
	})
	t.Run("a later entry adds to the balance of its key", func(t *testing.T) {
		post(t)
		c.projectAll(t)
		check(t, "later", fmt.Sprintf("%s/%s 200/0", f.expense, segment))
	})
	t.Run("the migration adds the lines projected before it", func(t *testing.T) {
		tx, err := testDB.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		m := migrationNamed(t, "000604_profitability_segment_balance")
		for _, sql := range []string{m.Down, m.Up} {
			if err := exec(tx, sql); err != nil {
				t.Fatalf("the migration again: %v", err)
			}
		}
		if got, want := f.segmentBalances(t, tx), []string{fmt.Sprintf("%s/%s 200/0", f.expense, segment)}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("after the up: got %v, want %v", got, want)
		}
	})
	t.Run("only the projection writes balances", func(t *testing.T) {
		err := asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO ledger.profitability_segment_balance (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id,
				fiscal_year, fiscal_period, currency_tc) VALUES ($1, $2, $3, $4, $5, 2026, 4, 'USD')`, f.tenant, f.ledger, f.entity, f.expense, segment)
		})
		failsWith(t, err, "permission denied")
	})
	t.Run("a balance's segment is one of the tenant's", func(t *testing.T) {
		err := inRole(t, "erp_projector", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO ledger.profitability_segment_balance (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id,
				fiscal_year, fiscal_period, currency_tc) VALUES ($1, $2, $3, $4, $5, 2026, 4, 'USD')`, f.tenant, f.ledger, f.entity, f.expense, id())
		})
		failsWith(t, err, "profitability_segment_balance_segment_fkey")
	})
}
