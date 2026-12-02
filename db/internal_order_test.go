package db

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Internal orders (T60a, migration 000267): what the database keeps of the
// order master (ADR-0064 §1).

const internalOrderSQL = `INSERT INTO controlling.internal_order (tenant_id, id, legal_entity_id, code, name, responsible_cost_center_id, status,
	created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`

// typedOrderSQL inserts an order of a type (T60q).
const typedOrderSQL = `INSERT INTO controlling.internal_order (tenant_id, id, legal_entity_id, code, name, responsible_cost_center_id, status,
	created_by, updated_by, order_type) VALUES ($1, $2, $3, $4, $5, $6, 'created', $7, $7, $8)`

// orderFixture is a tenant with a created order FAIR, a released one LIVE
// and a created order TYPED of type FAIR of its legal entity.
type orderFixture struct {
	fixture
	created, released, typed, cc uuid.UUID
}

func newOrders(t *testing.T) orderFixture {
	t.Helper()
	f := orderFixture{fixture: newFixture(t), created: id(), released: id(), typed: id(), cc: id()}
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{internalOrderSQL, []any{f.tenant, f.created, f.entity, "FAIR", "Trade fair", f.cc, "created", f.actor}},
			{internalOrderSQL, []any{f.tenant, f.released, f.entity, "LIVE", "Released", f.cc, "created", f.actor}},
			{`UPDATE controlling.internal_order SET status = 'released', version = version + 1 WHERE id = $1`, []any{f.released}},
			{typedOrderSQL, []any{f.tenant, f.typed, f.entity, "TYPED", "Typed", f.cc, f.actor, "FAIR"}},
		} {
			if err := exec(tx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
	return f
}

func TestInternalOrderRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a code the form cannot hold":   {internalOrderSQL, []any{f.tenant, id(), f.entity, "fair", "F", f.cc, "created", f.actor}, "internal_order_code_check"},
		"a code of thirteen characters": {internalOrderSQL, []any{f.tenant, id(), f.entity, "ABCDEFGHIJKLM", "F", f.cc, "created", f.actor}, "internal_order_code_check"},
		"an order without a name":       {internalOrderSQL, []any{f.tenant, id(), f.entity, "NEW", " ", f.cc, "created", f.actor}, "internal_order_name_check"},
		"a code twice in a company":     {internalOrderSQL, []any{f.tenant, id(), f.entity, "FAIR", "Again", f.cc, "created", f.actor}, "internal_order_code_once"},
		"an unknown status": {`UPDATE controlling.internal_order SET status = 'archived', version = version + 1 WHERE id = $1`, []any{f.created},
			"internal_order_status_check"},
		"an order closed that was never released": {`UPDATE controlling.internal_order SET status = 'closed', version = version + 1 WHERE id = $1`,
			[]any{f.created}, "is closed from released"},
		"an order born released":         {internalOrderSQL, []any{f.tenant, id(), f.entity, "NEW", "N", f.cc, "released", f.actor}, "starts as created"},
		"an order without a cost center": {internalOrderSQL, []any{f.tenant, id(), f.entity, "NEW", "N", nil, "created", f.actor}, "responsible_cost_center_id"},
		"an order moved to another company": {`UPDATE controlling.internal_order SET legal_entity_id = $2, version = version + 1 WHERE id = $1`,
			[]any{f.created, id()}, "keeps its company, code and type"},
		"an order's code changed": {`UPDATE controlling.internal_order SET code = 'OTHER', version = version + 1 WHERE id = $1`, []any{f.created},
			"keeps its company, code and type"},
		"a release taken back": {`UPDATE controlling.internal_order SET status = 'created', version = version + 1 WHERE id = $1`, []any{f.released},
			"stays released"},
		"an order deleted": {`DELETE FROM controlling.internal_order WHERE id = $1`, []any{f.created}, "permission denied"},
		// An order's type (T60q, migrations 000535 and 000536).
		"a type the form cannot hold": {typedOrderSQL, []any{f.tenant, id(), f.entity, "NEW", "N", f.cc, f.actor, "capex"}, "internal_order_type_check"},
		"a type of eleven characters": {typedOrderSQL, []any{f.tenant, id(), f.entity, "NEW", "N", f.cc, f.actor, "ABCDEFGHIJK"}, "internal_order_type_check"},
		"an order's type changed": {`UPDATE controlling.internal_order SET order_type = 'CAPEX', version = version + 1 WHERE id = $1`, []any{f.created},
			"keeps its company, code and type"},
		"a typed order's type taken off": {`UPDATE controlling.internal_order SET order_type = NULL, version = version + 1 WHERE id = $1`, []any{f.typed},
			"keeps its company, code and type"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("the same code in another company", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, internalOrderSQL, f.tenant, id(), id(), "FAIR", "Another company's", f.cc, "created", f.actor)
		})
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.internal_order`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("orders another tenant sees: got %d, want 0", n)
		}
	})
}

func (f orderFixture) try(t *testing.T, sql string, args ...any) error {
	t.Helper()
	return asApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, sql, args...) })
}

// An order's budget (T60c, migration 000274; ADR-0064 §3): one amount per
// order, zero or more, changed version by version and never deleted.

const orderBudgetSQL = `INSERT INTO controlling.order_budget (tenant_id, internal_order_id, amount, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`

func TestOrderBudgetRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, orderBudgetSQL, f.tenant, f.released, 100_000, f.actor) })
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a negative budget":           {orderBudgetSQL, []any{f.tenant, f.created, -1, f.actor}, "order_budget_not_negative"},
		"a budget of no order":        {orderBudgetSQL, []any{f.tenant, id(), 100, f.actor}, "order_budget_order"},
		"a second budget of an order": {orderBudgetSQL, []any{f.tenant, f.released, 100, f.actor}, "order_budget_pkey"},
		"a budget changed to a negative": {`UPDATE controlling.order_budget SET amount = -1, version = version + 1 WHERE internal_order_id = $1`, []any{f.released},
			"order_budget_not_negative"},
		"a budget changed without its version": {`UPDATE controlling.order_budget SET amount = 5 WHERE internal_order_id = $1`, []any{f.released}, "optimistic lock"},
		"a budget deleted":                     {`DELETE FROM controlling.order_budget WHERE internal_order_id = $1`, []any{f.released}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("a budget of zero, and one replaced at its version", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			if err := exec(tx, orderBudgetSQL, f.tenant, f.created, 0, f.actor); err != nil {
				return err
			}
			return exec(tx, `UPDATE controlling.order_budget SET amount = 5, version = version + 1 WHERE internal_order_id = $1`, f.released)
		})
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.order_budget`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("budgets another tenant sees: got %d, want 0", n)
		}
	})
}

// An order's settlement rule (T60d, migration 000275; ADR-0064 §3): one
// receiver per order, replaced in place and never deleted.

const settlementRuleSQL = `INSERT INTO controlling.settlement_rule (tenant_id, internal_order_id, receiver_cost_center_id, created_by, updated_by)
	VALUES ($1, $2, $3, $4, $4)`

func TestSettlementRuleRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, settlementRuleSQL, f.tenant, f.released, f.cc, f.actor) })
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a rule of no order":        {settlementRuleSQL, []any{f.tenant, id(), f.cc, f.actor}, "settlement_rule_order"},
		"a second rule of an order": {settlementRuleSQL, []any{f.tenant, f.released, id(), f.actor}, "settlement_rule_pkey"},
		"a rule without a receiver": {settlementRuleSQL, []any{f.tenant, f.created, nil, f.actor}, "receiver_cost_center_id"},
		"a rule's receiver taken away": {`UPDATE controlling.settlement_rule SET receiver_cost_center_id = NULL, version = version + 1 WHERE internal_order_id = $1`,
			[]any{f.released}, "receiver_cost_center_id"},
		"a rule replaced without its version": {`UPDATE controlling.settlement_rule SET receiver_cost_center_id = $2 WHERE internal_order_id = $1`,
			[]any{f.released, id()}, "optimistic lock"},
		"a rule deleted": {`DELETE FROM controlling.settlement_rule WHERE internal_order_id = $1`, []any{f.released}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("a receiver replaced", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE controlling.settlement_rule SET receiver_cost_center_id = $2, version = version + 1 WHERE internal_order_id = $1`, f.released, id())
		})
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.settlement_rule`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("rules another tenant sees: got %d, want 0", n)
		}
	})
}

// An order settled and closed (T60e, migration 000282; ADR-0064 §3): a
// settlement is kept once and never changed, and a closed order stays
// closed.

const orderSettlementSQL = `INSERT INTO controlling.order_settlement (tenant_id, id, internal_order_id, legal_entity_id, fiscal_year, fiscal_period,
	posting_date, receiver_cost_center_id, journal_entry_id, document_number, amount, account_count, created_by)
	VALUES ($1, $2, $3, $4, 2026, $5, '2026-05-31', $6, $7, $8, $9, $10, $11)`

func TestOrderSettlementRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	kept, entry := id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, orderSettlementSQL, f.tenant, kept, f.released, f.entity, 5, f.cc, entry, "100000001", -500, 1, f.actor)
	})
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a settlement of no order": {orderSettlementSQL, []any{f.tenant, id(), id(), f.entity, 5, f.cc, id(), "1", 100, 1, f.actor}, "order_settlement_order"},
		"an entry settled twice":   {orderSettlementSQL, []any{f.tenant, id(), f.released, f.entity, 6, f.cc, entry, "1", 100, 1, f.actor}, "order_settlement_entry_once"},
		"a period that is none":    {orderSettlementSQL, []any{f.tenant, id(), f.released, f.entity, 17, f.cc, id(), "1", 100, 1, f.actor}, "order_settlement_fiscal_period_check"},
		"a settlement of no account": {orderSettlementSQL, []any{f.tenant, id(), f.released, f.entity, 5, f.cc, id(), "1", 100, 0, f.actor},
			"order_settlement_account_count_check"},
		"a settlement without its entry's number": {orderSettlementSQL, []any{f.tenant, id(), f.released, f.entity, 5, f.cc, id(), "", 100, 1, f.actor},
			"order_settlement_document_number_check"},
		"a settlement without a receiver": {orderSettlementSQL, []any{f.tenant, id(), f.released, f.entity, 5, nil, id(), "1", 100, 1, f.actor},
			"receiver_cost_center_id"},
		"a settlement changed": {`UPDATE controlling.order_settlement SET amount = 1 WHERE id = $1`, []any{kept}, "permission denied"},
		"a settlement deleted": {`DELETE FROM controlling.order_settlement WHERE id = $1`, []any{kept}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.order_settlement`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("settlements another tenant sees: got %d, want 0", n)
		}
	})
	t.Run("a released order is closed, and stays closed", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE controlling.internal_order SET status = 'closed', version = version + 1 WHERE id = $1`, f.released)
		})
		for name, status := range map[string]string{"released again": "released", "created again": "created"} {
			t.Run(name, func(t *testing.T) {
				failsWith(t, f.try(t, `UPDATE controlling.internal_order SET status = $2, version = version + 1 WHERE id = $1`, f.released, status), "stays closed")
			})
		}
	})
}

// The controlling context posts journal entries (T60e, migrations 000280
// and 000281; ADR-0064 §3): the journal takes its source context, and
// the widened check is validated on every partition.
func TestJournalSourceControlling(t *testing.T) {
	need(t)
	f := newOrders(t)
	t.Run("an entry of the controlling context", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error { return f.entryFrom(tx, "controlling", nil, &f.released) })
	})
	t.Run("an entry of no context", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return f.entryFrom(tx, "elsewhere", nil, &f.released) }),
			"journal_entry_source_context_check")
	})
	t.Run("the check is validated on the table and every partition", func(t *testing.T) {
		var tables, checked int
		if err := testDB.QueryRow(t.Context(), `SELECT (SELECT count(*) + 1 FROM pg_inherits WHERE inhparent = 'ledger.journal_entry'::regclass),
				(SELECT count(*) FROM pg_constraint WHERE conname = 'journal_entry_source_context_check' AND convalidated)`).Scan(&tables, &checked); err != nil {
			t.Fatal(err)
		}
		if checked != tables {
			t.Errorf("validated checks: got %d, want %d (the table and its partitions)", checked, tables)
		}
	})
}

// The internal order on journal lines (T60b, migrations 000268-000270;
// ADR-0064 §2): a line carries a cost center or an order, never both; the
// check holds on every partition, and the order's lines are indexed.

// orderLine inserts an entry of the fixture's company in March 2026 whose
// expense line carries the cost center and the internal order given.
func (f orderFixture) orderLine(tx pgx.Tx, costCenter, order *uuid.UUID) error {
	return f.entryFrom(tx, "ledger", costCenter, order)
}

// entryFrom is orderLine's entry posted by the source context.
func (f orderFixture) entryFrom(tx pgx.Tx, source string, costCenter, order *uuid.UUID) error {
	je := id()
	if err := exec(tx, `INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type,
		document_number, document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, source_context, posted_by)
		VALUES ($1,2026,$2,$3,$4,3,'SA',$5,'2026-03-10','2026-03-10','USD','USD','EUR',1,0.9,$7,$6)`,
		f.tenant, je, f.entity, f.ledger, je.String()[24:], f.actor, source); err != nil {
		return err
	}
	const line = `INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period,
		posting_date, account_id, amount_tc, amount_lc, amount_gc, cost_center_id, internal_order_id) VALUES ($1,2026,$2,$3,$4,$5,3,'2026-03-10',$6,$7,$7,$8,$9,$10)`
	if err := exec(tx, line, f.tenant, je, 1, f.entity, f.ledger, f.expense, 100, 90, costCenter, order); err != nil {
		return err
	}
	return exec(tx, line, f.tenant, je, 2, f.entity, f.ledger, f.bank, -100, -90, nil, nil)
}

func TestJournalLineInternalOrder(t *testing.T) {
	need(t)
	f := newOrders(t)
	center := id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, `INSERT INTO ledger.cost_center (tenant_id, id, legal_entity_id, code, name, responsible, status, created_by, updated_by)
			VALUES ($1, $2, $3, 'CC1', 'Center', 'J', 'pending', $4, $4)`, f.tenant, center, f.entity, f.actor)
	})
	t.Run("an order without a cost center", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error { return f.orderLine(tx, nil, &f.released) })
	})
	t.Run("a cost center without an order", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error { return f.orderLine(tx, &center, nil) })
	})
	t.Run("never both", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return f.orderLine(tx, &center, &f.released) }), "journal_line_one_cost_object")
	})
	t.Run("the check is validated on the table and every partition", func(t *testing.T) {
		var tables, checked int
		if err := testDB.QueryRow(t.Context(), `SELECT (SELECT count(*) + 1 FROM pg_inherits WHERE inhparent = 'ledger.journal_line'::regclass),
				(SELECT count(*) FROM pg_constraint WHERE conname = 'journal_line_one_cost_object' AND convalidated)`).Scan(&tables, &checked); err != nil {
			t.Fatal(err)
		}
		if checked != tables {
			t.Errorf("validated checks: got %d, want %d (the table and its partitions)", checked, tables)
		}
	})
	t.Run("the lines are indexed by order", func(t *testing.T) {
		var valid bool
		if err := testDB.QueryRow(t.Context(), `SELECT i.indisvalid FROM pg_index i
				WHERE i.indexrelid = 'ledger.journal_line_by_internal_order'::regclass`).Scan(&valid); err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Error("journal_line_by_internal_order: got invalid, want valid")
		}
	})
}

// Budget supplements and returns, and availability control (T60h,
// migration 000357; ADR-0064 §3): a budget's limits, and every change of
// it kept once per version, insert-only.

const budgetChangeSQL = `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after,
	warn_percent, refuse_percent, text, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`

func TestOrderBudgetChangeRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	kept := id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		if err := exec(tx, orderBudgetSQL, f.tenant, f.released, 100_000, f.actor); err != nil {
			return err
		}
		return exec(tx, budgetChangeSQL, f.tenant, kept, f.released, 1, "set", nil, 100_000, 50, 100, nil, f.actor)
	})
	change := func(version int, kind string, before any, after int64, text any) []any {
		return []any{f.tenant, id(), f.released, version, kind, before, after, nil, nil, text, f.actor}
	}
	long := strings.Repeat("x", 201)
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a warning limit of zero": {`UPDATE controlling.order_budget SET warn_percent = 0, version = version + 1 WHERE internal_order_id = $1`, []any{f.released},
			"order_budget_warn_percent"},
		"a refusal limit of a thousand": {`UPDATE controlling.order_budget SET refuse_percent = 1000, version = version + 1 WHERE internal_order_id = $1`,
			[]any{f.released}, "order_budget_refuse_percent"},
		"a warning limit at the refusal limit": {`UPDATE controlling.order_budget SET warn_percent = 90, refuse_percent = 90, version = version + 1
			WHERE internal_order_id = $1`, []any{f.released}, "order_budget_warn_below_refuse"},
		"a change of no order":            {budgetChangeSQL, []any{f.tenant, id(), id(), 2, "set", nil, 1, nil, nil, nil, f.actor}, "order_budget_change_order"},
		"a version kept twice":            {budgetChangeSQL, change(1, "set", nil, 5, nil), "order_budget_change_version_once"},
		"a version of zero":               {budgetChangeSQL, change(0, "set", nil, 5, nil), "order_budget_change_budget_version_check"},
		"a kind that is none":             {budgetChangeSQL, change(2, "transfer", 1, 5, nil), "order_budget_change_kind"},
		"a negative budget":               {budgetChangeSQL, change(2, "set", 1, -1, nil), "order_budget_change_not_negative"},
		"a supplement of no budget":       {budgetChangeSQL, change(2, "supplement", nil, 5, nil), "order_budget_change_direction"},
		"a supplement that lowers":        {budgetChangeSQL, change(2, "supplement", 10, 5, nil), "order_budget_change_direction"},
		"a return that raises":            {budgetChangeSQL, change(2, "return", 5, 10, nil), "order_budget_change_direction"},
		"a return that keeps the budget":  {budgetChangeSQL, change(2, "return", 5, 5, nil), "order_budget_change_direction"},
		"a return of no budget":           {budgetChangeSQL, change(2, "return", nil, 0, nil), "order_budget_change_direction"},
		"an empty text":                   {budgetChangeSQL, change(2, "set", 1, 5, ""), "order_budget_change_text"},
		"a text longer than the contract": {budgetChangeSQL, change(2, "set", 1, 5, long), "order_budget_change_text"},
		"a change's warning limit of zero": {budgetChangeSQL, []any{f.tenant, id(), f.released, 2, "set", 1, 5, 0, nil, nil, f.actor},
			"order_budget_change_warn_percent_check"},
		"a change's refusal limit of a thousand": {budgetChangeSQL, []any{f.tenant, id(), f.released, 2, "set", 1, 5, nil, 1000, nil, f.actor},
			"order_budget_change_refuse_percent_check"},
		"a change changed": {`UPDATE controlling.order_budget_change SET budget_after = 1 WHERE id = $1`, []any{kept}, "permission denied"},
		"a change deleted": {`DELETE FROM controlling.order_budget_change WHERE id = $1`, []any{kept}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("a supplement, a return to zero and a text of 200 characters", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			for _, args := range [][]any{change(2, "supplement", 100_000, 150_000, strings.Repeat("x", 200)), change(3, "return", 150_000, 0, nil)} {
				if err := exec(tx, budgetChangeSQL, args...); err != nil {
					return err
				}
			}
			return exec(tx, `UPDATE controlling.order_budget SET warn_percent = 1, refuse_percent = 999, version = version + 1 WHERE internal_order_id = $1`,
				f.released)
		})
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.order_budget_change`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("budget changes another tenant sees: got %d, want 0", n)
		}
	})
}

// A settlement reversed (T60i, migration 000358; ADR-0064 §3): once per
// settlement, with its own entry, insert-only.

const settlementReversalSQL = `INSERT INTO controlling.order_settlement_reversal (tenant_id, settlement_id, journal_entry_id, document_number, created_by)
	VALUES ($1, $2, $3, $4, $5)`

func TestOrderSettlementReversalRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	settled, other, entry := id(), id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		for _, args := range [][]any{{f.tenant, settled, f.released, f.entity, 5, f.cc, id(), "100000001", 500, 1, f.actor},
			{f.tenant, other, f.released, f.entity, 6, f.cc, id(), "100000002", 500, 1, f.actor}} {
			if err := exec(tx, orderSettlementSQL, args...); err != nil {
				return err
			}
		}
		return exec(tx, settlementReversalSQL, f.tenant, settled, entry, "100000003", f.actor)
	})
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a settlement reversed twice":     {settlementReversalSQL, []any{f.tenant, settled, id(), "1", f.actor}, "order_settlement_reversal_pkey"},
		"a reversal of no settlement":     {settlementReversalSQL, []any{f.tenant, id(), id(), "1", f.actor}, "order_settlement_reversal_settlement"},
		"an entry reversing two":          {settlementReversalSQL, []any{f.tenant, other, entry, "1", f.actor}, "order_settlement_reversal_entry_once"},
		"a reversal without its number":   {settlementReversalSQL, []any{f.tenant, other, id(), "", f.actor}, "order_settlement_reversal_number"},
		"a reversal without its entry":    {settlementReversalSQL, []any{f.tenant, other, nil, "1", f.actor}, "journal_entry_id"},
		"a reversal changed":              {`UPDATE controlling.order_settlement_reversal SET document_number = '9' WHERE settlement_id = $1`, []any{settled}, "permission denied"},
		"a reversal deleted (taken back)": {`DELETE FROM controlling.order_settlement_reversal WHERE settlement_id = $1`, []any{settled}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.order_settlement_reversal`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("reversals another tenant sees: got %d, want 0", n)
		}
	})
}

// Settlement runs (T60l, migration 000510; ADR-0064 As built T60l): one
// run queued or running per company, fixed once it ended, and per order
// selected one outcome, insert-only, naming its settlement or its refusal.

const settlementRunSQL = `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id,
	status, selected_order_ids, error, created_by, updated_by) VALUES ($1, $2, $3, 2026, 5, '2026-05-31', $4, $5, $6, $7, $8, $8)`

const runOrderSQL = `INSERT INTO controlling.settlement_run_order (tenant_id, run_id, internal_order_id, outcome, settlement_id, refusal_code, refusal_detail)
	VALUES ($1, $2, $3, $4, $5, $6, $7)`

func TestSettlementRunRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	done, running, settled := id(), id(), id()
	selected := []uuid.UUID{f.released, f.created}
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{settlementRunSQL, []any{f.tenant, done, f.entity, id(), "completed", selected, nil, f.actor}},
			{settlementRunSQL, []any{f.tenant, running, f.entity, id(), "running", selected, nil, f.actor}},
			{orderSettlementSQL, []any{f.tenant, settled, f.released, f.entity, 5, f.cc, id(), "100000001", 500, 1, f.actor}},
			{runOrderSQL, []any{f.tenant, done, f.released, "settled", settled, nil, nil}},
		} {
			if err := exec(tx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
	refused := func(run uuid.UUID, code, detail any) []any {
		return []any{f.tenant, run, f.created, "refused", nil, code, detail}
	}
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a second run of the company in progress": {settlementRunSQL, []any{f.tenant, id(), f.entity, id(), "queued", nil, nil, f.actor}, "settlement_run_one_at_a_time"},
		"a queued run that selected":              {settlementRunSQL, []any{f.tenant, id(), id(), id(), "queued", selected, nil, f.actor}, "settlement_run_outcome"},
		"a running run that selected none":        {settlementRunSQL, []any{f.tenant, id(), id(), id(), "running", nil, nil, f.actor}, "settlement_run_outcome"},
		"a failed run without its problem":        {settlementRunSQL, []any{f.tenant, id(), id(), id(), "failed", nil, nil, f.actor}, "settlement_run_error"},
		"a run's problem while it runs":           {settlementRunSQL, []any{f.tenant, id(), id(), id(), "running", selected, []byte(`{}`), f.actor}, "settlement_run_error"},
		"an unknown status":                       {settlementRunSQL, []any{f.tenant, id(), id(), id(), "paused", selected, nil, f.actor}, "settlement_run_status_check"},
		"no orders named": {`INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id,
			named_order_ids, created_by, updated_by) VALUES ($1, $2, $3, 2026, 5, '2026-05-31', $4, '{}', $5, $5)`, []any{f.tenant, id(), id(), id(), f.actor},
			"settlement_run_named_check"},
		"a run that ended changed": {`UPDATE controlling.settlement_run SET status = 'failed', error = '{}', version = version + 1 WHERE id = $1`, []any{done},
			"it is completed, so it changes no more"},
		"a running run's orders changed": {`UPDATE controlling.settlement_run SET selected_order_ids = '{}', version = version + 1 WHERE id = $1`, []any{running},
			"orders do not change"},
		"a running run's period changed": {`UPDATE controlling.settlement_run SET fiscal_period = 6, version = version + 1 WHERE id = $1`, []any{running},
			"its company, period, operation and orders do not change"},
		"a run deleted":                  {`DELETE FROM controlling.settlement_run WHERE id = $1`, []any{running}, "permission denied"},
		"an order's second outcome":      {runOrderSQL, []any{f.tenant, done, f.released, "nothing_to_settle", nil, nil, nil}, "settlement_run_order_pkey"},
		"an outcome of no run":           {runOrderSQL, []any{f.tenant, id(), f.created, "nothing_to_settle", nil, nil, nil}, "settlement_run_order_run"},
		"an outcome of no order":         {runOrderSQL, []any{f.tenant, running, id(), "nothing_to_settle", nil, nil, nil}, "settlement_run_order_order"},
		"an outcome of no settlement":    {runOrderSQL, []any{f.tenant, running, f.created, "settled", id(), nil, nil}, "settlement_run_order_settlement"},
		"a settlement two runs'":         {runOrderSQL, []any{f.tenant, running, f.released, "settled", settled, nil, nil}, "settlement_run_order_settlement_once"},
		"settled without its settlement": {runOrderSQL, []any{f.tenant, running, f.created, "settled", nil, nil, nil}, "settlement_run_order_shape"},
		"refused without its problem":    {runOrderSQL, refused(running, nil, nil), "settlement_run_order_shape"},
		"refused without its detail":     {runOrderSQL, refused(running, "x.y", nil), "settlement_run_order_shape"},
		"a refusal's empty code":         {runOrderSQL, refused(running, "", "d"), "settlement_run_order_code_check"},
		"a refusal's empty detail":       {runOrderSQL, refused(running, "x.y", ""), "settlement_run_order_detail_check"},
		"nothing to settle, refused":     {runOrderSQL, []any{f.tenant, running, f.created, "nothing_to_settle", nil, "x.y", "d"}, "settlement_run_order_shape"},
		"an unknown outcome":             {runOrderSQL, []any{f.tenant, running, f.created, "pending", nil, nil, nil}, "settlement_run_order_outcome_check"},
		"an outcome changed":             {`UPDATE controlling.settlement_run_order SET outcome = 'refused' WHERE run_id = $1`, []any{done}, "permission denied"},
		"an outcome deleted":             {`DELETE FROM controlling.settlement_run_order WHERE run_id = $1`, []any{done}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("a running run completes", func(t *testing.T) {
		if err := f.try(t, `UPDATE controlling.settlement_run SET status = 'completed', version = version + 1 WHERE id = $1`, running); err != nil {
			t.Errorf("completing a running run: %v", err)
		}
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM controlling.settlement_run) + (SELECT count(*) FROM controlling.settlement_run_order)`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("runs and outcomes another tenant sees: got %d, want 0", n)
		}
	})
}

// TestInternalOrderTypeDownRefused: 000535's down migration refuses to drop
// the type an order was created as (06 §6.4), whichever tenant holds it.
func TestInternalOrderTypeDownRefused(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000535_internal_order_type").Down, tenant,
		[]stmt{step(typedOrderSQL, tenant, id(), id(), "NEW", "N", id(), id(), "CAPEX")}, "typed internal orders exist")
}

// TestSettlementRunDownRefused: 000510's down migration refuses to drop a
// settlement run, the record of what a person started and what became of
// each order (06 §6.4), whichever tenant holds it.
func TestSettlementRunDownRefused(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000510_settlement_run").Down, tenant,
		[]stmt{step(settlementRunSQL, tenant, id(), id(), id(), "queued", nil, nil, id())}, "settlement runs exist")
}

// A settlement run reversed (T60n, migration 000520; ADR-0064 As built
// T60n): a completed run's reversal names its Operation, requester and
// time, moves queued, running, then completed or failed with its problem,
// and changes no more once it ended; per order the run settled one
// outcome, insert-only, naming its refusal.

const reversalOrderSQL = `INSERT INTO controlling.settlement_run_reversal_order (tenant_id, run_id, internal_order_id, outcome, refusal_code, refusal_detail)
	VALUES ($1, $2, $3, $4, $5, $6)`

// reversedRunSQL writes a completed run with its reversal's columns as
// given: status, Operation, requester, time and problem.
const reversedRunSQL = `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, operation_id,
	status, selected_order_ids, reversal_status, reversal_operation_id, reversal_requested_by, reversal_requested_at, reversal_error, created_by, updated_by)
	VALUES ($1, $2, $3, 2026, 5, '2026-05-31', $4, 'completed', '{}', $5, $6, $7, $8, $9, $10, $10)`

// queuedReversal asks for a run's reversal.
func queuedReversal(run, actor uuid.UUID) stmt {
	return step(`UPDATE controlling.settlement_run SET reversal_status = 'queued', reversal_operation_id = $2, reversal_requested_by = $3,
		reversal_requested_at = now(), version = version + 1 WHERE id = $1`, run, id(), actor)
}

// reversalTo moves a run's reversal to a status, with a problem.
func reversalTo(run uuid.UUID, status string, failure any) stmt {
	return step(`UPDATE controlling.settlement_run SET reversal_status = $2, reversal_error = $3, version = version + 1 WHERE id = $1`, run, status, failure)
}

// runReversalScene is newOrders with a running run and four completed ones:
// done, without a reversal, which settled the released order; queued,
// running, ended and failed with a reversal so.
type runReversalScene struct {
	orderFixture
	running, done, queued, runningRev, ended, failed uuid.UUID
}

func newReversals(t *testing.T) runReversalScene {
	t.Helper()
	f := runReversalScene{orderFixture: newOrders(t), running: id(), done: id(), queued: id(), runningRev: id(), ended: id(), failed: id()}
	selected := []uuid.UUID{f.released, f.created}
	settled := id()
	stmts := []stmt{
		step(settlementRunSQL, f.tenant, f.running, f.entity, id(), "running", selected, nil, f.actor),
		step(orderSettlementSQL, f.tenant, settled, f.released, f.entity, 5, f.cc, id(), "100000001", 500, 1, f.actor),
	}
	for _, run := range []uuid.UUID{f.done, f.queued, f.runningRev, f.ended, f.failed} {
		stmts = append(stmts, step(settlementRunSQL, f.tenant, run, f.entity, id(), "completed", selected, nil, f.actor))
	}
	stmts = append(stmts, step(runOrderSQL, f.tenant, f.done, f.released, "settled", settled, nil, nil),
		queuedReversal(f.queued, f.actor), queuedReversal(f.runningRev, f.actor), reversalTo(f.runningRev, "running", nil),
		queuedReversal(f.ended, f.actor), reversalTo(f.ended, "running", nil), reversalTo(f.ended, "completed", nil),
		queuedReversal(f.failed, f.actor), reversalTo(f.failed, "failed", []byte(`{"code": "x.y"}`)),
		queuedReversal(f.done, f.actor), step(reversalOrderSQL, f.tenant, f.done, f.released, "reversed", nil, nil))
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, stmts...) })
	return f
}

func TestSettlementRunReversalRules(t *testing.T) {
	need(t)
	f := newReversals(t)
	set := func(run uuid.UUID, assignments string) stmt {
		return step(`UPDATE controlling.settlement_run SET `+assignments+`, version = version + 1 WHERE id = $1`, run)
	}
	refused := func(code, detail any) stmt {
		return step(reversalOrderSQL, f.tenant, f.done, f.created, "refused", code, detail)
	}
	now := time.Now()
	reversed := func(status, op, by, at, failure any) stmt {
		return step(reversedRunSQL, f.tenant, id(), f.entity, id(), status, op, by, at, failure, f.actor)
	}
	for name, c := range map[string]struct {
		st   stmt
		want string
	}{
		"a reversal of a running run":                   {queuedReversal(f.running, f.actor), "settlement_run_reversal_completed"},
		"a reversal without its Operation":              {reversed("queued", nil, f.actor, now, nil), "settlement_run_reversal_shape"},
		"a reversal without its requester":              {reversed("queued", id(), nil, now, nil), "settlement_run_reversal_shape"},
		"a reversal without its time":                   {reversed("queued", id(), f.actor, nil, nil), "settlement_run_reversal_shape"},
		"an Operation without a reversal":               {reversed(nil, id(), nil, nil, nil), "settlement_run_reversal_shape"},
		"an unknown reversal status":                    {reversed("paused", id(), f.actor, now, nil), "settlement_run_reversal_status_check"},
		"a failed reversal written without its problem": {reversed("failed", id(), f.actor, now, nil), "settlement_run_reversal_error"},
		"a problem without a reversal":                  {reversed(nil, nil, nil, nil, []byte(`{}`)), "settlement_run_reversal_error"},
		"a failed reversal without a problem":           {reversalTo(f.queued, "failed", nil), "settlement_run_reversal_error"},
		"a running reversal's problem":                  {reversalTo(f.queued, "running", []byte(`{}`)), "settlement_run_reversal_error"},
		"a reversal taken back":                         {set(f.queued, "reversal_status = NULL, reversal_operation_id = NULL, reversal_requested_by = NULL, reversal_requested_at = NULL"), "its reversal does not move from queued to none"},
		"a queued reversal completed":                   {reversalTo(f.queued, "completed", nil), "its reversal does not move from queued to completed"},
		"a running reversal queued again":               {reversalTo(f.runningRev, "queued", nil), "its reversal does not move from running to queued"},
		"a completed reversal failed":                   {reversalTo(f.ended, "failed", []byte(`{}`)), "its reversal does not move from completed to failed"},
		"a reversal's Operation changed":                {set(f.runningRev, "reversal_operation_id = gen_random_uuid()"), "operation, requester and problem do not change"},
		"a reversal's requester changed":                {set(f.queued, "reversal_requested_by = gen_random_uuid()"), "operation, requester and problem do not change"},
		"a reversal's time changed":                     {set(f.queued, "reversal_requested_at = now() - interval '1 day'"), "operation, requester and problem do not change"},
		"a failed reversal's problem changed":           {set(f.failed, `reversal_error = '{"code": "z"}'`), "operation, requester and problem do not change"},
		"a reversed run failed":                         {set(f.ended, `status = 'failed', error = '{}'`), "it is completed, so it changes no more"},
		"a reversed run's problem":                      {set(f.ended, `error = '{}'`), "it is completed, so it changes no more"},
		"a reversed run's orders changed":               {set(f.ended, `selected_order_ids = '{}'`), "orders do not change"},
		"a run whose reversal failed, failed":           {set(f.failed, `status = 'failed', error = '{}'`), "it is completed, so it changes no more"},
		"an order's second outcome":                     {step(reversalOrderSQL, f.tenant, f.done, f.released, "refused", "x.y", "d"), "settlement_run_reversal_order_pkey"},
		"an outcome of no order of the run":             {refused("x.y", "d"), "settlement_run_reversal_order_run_order"},
		"an outcome of no run":                          {step(reversalOrderSQL, f.tenant, id(), f.released, "reversed", nil, nil), "settlement_run_reversal_order_run_order"},
		"refused without its problem":                   {step(reversalOrderSQL, f.tenant, f.done, f.released, "refused", nil, nil), "settlement_run_reversal_order_shape"},
		"refused without its detail":                    {step(reversalOrderSQL, f.tenant, f.done, f.released, "refused", "x.y", nil), "settlement_run_reversal_order_shape"},
		"reversed with a problem":                       {step(reversalOrderSQL, f.tenant, f.done, f.released, "reversed", "x.y", "d"), "settlement_run_reversal_order_shape"},
		"a refusal's empty code":                        {step(reversalOrderSQL, f.tenant, f.done, f.released, "refused", "", "d"), "settlement_run_reversal_order_code_check"},
		"a refusal's empty detail":                      {step(reversalOrderSQL, f.tenant, f.done, f.released, "refused", "x.y", ""), "settlement_run_reversal_order_detail_check"},
		"an unknown outcome":                            {step(reversalOrderSQL, f.tenant, f.done, f.released, "pending", nil, nil), "settlement_run_reversal_order_outcome_check"},
		"an outcome changed":                            {step(`UPDATE controlling.settlement_run_reversal_order SET outcome = 'refused' WHERE run_id = $1`, f.done), "permission denied"},
		"an outcome deleted":                            {step(`DELETE FROM controlling.settlement_run_reversal_order WHERE run_id = $1`, f.done), "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.st.sql, c.st.args...), c.want)
		})
	}
	t.Run("a queued reversal runs and completes, or fails", func(t *testing.T) {
		if err := asApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, reversalTo(f.queued, "running", nil), reversalTo(f.queued, "completed", nil), reversalTo(f.runningRev, "failed", []byte(`{}`)))
		}); err != nil {
			t.Errorf("a reversal moving on: %v", err)
		}
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.settlement_run_reversal_order`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("reversal outcomes another tenant sees: got %d, want 0", n)
		}
	})
}

// TestSettlementRunReversalOrderAsOwner (T60n, migration 000520): past the
// grants, as the owner, a reversal's outcome is neither changed nor
// deleted.
func TestSettlementRunReversalOrderAsOwner(t *testing.T) {
	need(t)
	f := newReversals(t)
	ctx := context.Background()
	for name, sql := range map[string]string{
		"changed": `UPDATE controlling.settlement_run_reversal_order SET outcome = 'refused', refusal_code = 'x', refusal_detail = 'd' WHERE run_id = $1`,
		"deleted": `DELETE FROM controlling.settlement_run_reversal_order WHERE run_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", f.tenant.String()); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, sql, f.done), "is insert-only")
		})
	}
}

// TestSettlementRunReversalDownRefused: 000520's down migration refuses
// to drop a run's reversal, the record of what a person asked for and
// what became of each order (06 §6.4), whichever tenant holds it.
func TestSettlementRunReversalDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000520_settlement_run_reversal").Down
	t.Run("a run's reversal", func(t *testing.T) {
		tenant, run, actor := id(), id(), id()
		downRefused(t, down, tenant,
			[]stmt{step(settlementRunSQL, tenant, run, id(), id(), "completed", []uuid.UUID{}, nil, actor), queuedReversal(run, actor)},
			"settlement run reversals exist")
	})
	t.Run("an order's outcome", func(t *testing.T) {
		// An outcome whose run's reversal is taken away, past the run's
		// trigger (replica role): the guard reads the outcomes too.
		f := newReversals(t)
		downRefused(t, down, f.tenant, []stmt{step(`SET LOCAL session_replication_role = replica`),
			step(`UPDATE controlling.settlement_run SET reversal_status = NULL, reversal_operation_id = NULL, reversal_requested_by = NULL,
				reversal_requested_at = NULL, reversal_error = NULL WHERE reversal_status IS NOT NULL`),
			step(`SET LOCAL session_replication_role = origin`)}, "settlement run reversals exist")
	})
}
