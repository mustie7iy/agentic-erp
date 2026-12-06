package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Cycles with several senders and segments (T60t, migrations 000567-000569;
// ADR-0064 As built T60t).

const (
	segmentReceiverSQL = `INSERT INTO controlling.allocation_receiver (tenant_id, cycle_id, position, segment, cost_center_id, share_bp, amount)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	segmentSenderSQL = `INSERT INTO controlling.allocation_sender (tenant_id, cycle_id, segment, position, cost_center_id) VALUES ($1, $2, $3, $4, $5)`
	segmentSQL       = `INSERT INTO controlling.allocation_segment (tenant_id, cycle_id, legal_entity_id, segment, share_basis, statistical_key_figure_id,
		basis_account_ids) VALUES ($1, $2, $3, $4, $5, $6, $7)`
)

// segmentRow is a segment after the first as cycleOfSegments writes it:
// its key figure (nil for none) and its company (nil for the cycle's).
type segmentRow struct {
	number   int
	basis    string
	accounts []*uuid.UUID
	figure   *uuid.UUID
	entity   *uuid.UUID
}

// placed is a sender or a receiver of a segment: its segment, its center
// and, for a receiver, its share and amount (nil for none).
type placed struct {
	segment int
	center  uuid.UUID
	bp      any
	amount  any
}

// cycleOfSegments writes a cycle of the kind (an assessment with an
// account) from the sender, with further senders, segments and receivers,
// in one transaction, as the application does.
func (f fixture) cycleOfSegments(t *testing.T, kind string, sender uuid.UUID, senders []placed, segments []segmentRow, receivers ...placed) error {
	t.Helper()
	return f.cycleNamed(t, id(), kind, sender, senders, segments, receivers...)
}

// cycleNamed is cycleOfSegments of the cycle with the id.
func (f fixture) cycleNamed(t *testing.T, cycle uuid.UUID, kind string, sender uuid.UUID, senders []placed, segments []segmentRow, receivers ...placed) error {
	t.Helper()
	return asApp(t, f.tenant, func(tx pgx.Tx) error {
		var account *uuid.UUID
		if kind == "assessment" {
			a := id()
			account = &a
		}
		if err := exec(tx, `INSERT INTO controlling.allocation_cycle (tenant_id, id, legal_entity_id, code, name, kind, sender_cost_center_id,
			assessment_account_id, created_by, updated_by) VALUES ($1, $2, $3, $4, 'Cycle', $5, $6, $7, $8, $8)`,
			f.tenant, cycle, f.entity, strings.ToUpper("S"+cycle.String()[30:]), kind, sender, account, f.actor); err != nil {
			return err
		}
		positions := map[int]int{1: 1}
		for _, s := range senders {
			positions[s.segment]++
			if err := exec(tx, segmentSenderSQL, f.tenant, cycle, s.segment, positions[s.segment], s.center); err != nil {
				return err
			}
		}
		for _, g := range segments {
			entity := f.entity
			if g.entity != nil {
				entity = *g.entity
			}
			if err := exec(tx, segmentSQL, f.tenant, cycle, entity, g.number, g.basis, g.figure, g.accounts); err != nil {
				return err
			}
		}
		for i, r := range receivers {
			if err := exec(tx, segmentReceiverSQL, f.tenant, cycle, i+1, r.segment, r.center, r.bp, r.amount); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestAllocationSegmentRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	a, b, c, d, other := id(), id(), id(), id(), id()
	second := []segmentRow{{2, "fixed_percentages", nil, nil, nil}}
	// A sender of the first segment receives in the second, and a receiver of
	// the first receives again in the second.
	if err := f.cycleOfSegments(t, "distribution", a, []placed{{1, b, nil, nil}, {2, c, nil, nil}}, second,
		placed{1, c, 10000, nil}, placed{2, a, 5000, nil}, placed{2, d, 5000, nil}); err != nil {
		t.Fatalf("a cycle of two segments: %v", err)
	}
	if err := f.cycleOfSegments(t, "assessment", a, []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_amounts", nil, nil, nil}},
		placed{1, c, 10000, nil}, placed{2, d, nil, 100}); err != nil {
		t.Fatalf("an assessment with a segment by fixed amounts: %v", err)
	}
	for name, tc := range map[string]struct {
		kind      string
		senders   []placed
		segments  []segmentRow
		receivers []placed
		want      string
	}{
		"a segment without a sender": {"distribution", nil, second, []placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "has a sender"},
		"a segment without receivers": {"distribution", []placed{{2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}},
			"the shares of segment 2 of allocation cycle"},
		"a segment's shares short": {"distribution", []placed{{2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 9999, nil}},
			"add up to 9999 basis points"},
		"a segment by actual values with a share": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "actual_values", []*uuid.UUID{&a}, nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "takes its shares from actual_values"},
		"a sender of no segment": {"distribution", []placed{{3, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 10000, nil}},
			"numbered 2 on without a gap"},
		"a receiver of no segment": {"distribution", []placed{{2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 10000, nil}, {3, c, 10000, nil}},
			"numbered 2 on without a gap"},
		"a gap between segments": {"distribution", []placed{{3, b, nil, nil}}, []segmentRow{{3, "fixed_percentages", nil, nil, nil}},
			[]placed{{1, c, 10000, nil}, {3, d, 10000, nil}}, "numbered 2 on without a gap"},
		"a receiver that sends in its segment": {"distribution", []placed{{2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, b, 10000, nil}},
			"names its sender as a receiver of its segment"},
		"the cycle's sender as a further sender": {"distribution", []placed{{2, a, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 10000, nil}},
			"names its own sender as a sender again"},
		"a sender in two segments": {"distribution", []placed{{1, b, nil, nil}, {2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 10000, nil}},
			"allocation_sender_once"},
		"a receiver twice in a segment": {"distribution", []placed{{2, b, nil, nil}}, second, []placed{{1, c, 10000, nil}, {2, d, 5000, nil}, {2, d, 5000, nil}},
			"allocation_receiver_segment_once"},
		"fixed amounts from two senders": {"assessment", []placed{{2, b, nil, nil}, {2, c, nil, nil}}, []segmentRow{{2, "fixed_amounts", nil, nil, nil}},
			[]placed{{1, d, 10000, nil}, {2, a, nil, 100}}, "one alone by fixed amounts"},
		"a distribution's segment by fixed amounts": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_amounts", nil, nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, 100}}, "which an assessment alone charges"},
		"a segment numbered 1": {"distribution", nil, []segmentRow{{1, "fixed_percentages", nil, nil, nil}}, []placed{{1, c, 10000, nil}}, "allocation_segment_number"},
		"a segment by a basis that is none": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "iterative", nil, nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "allocation_segment_share_basis"},
		"a segment by actual values without accounts": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "actual_values", nil, nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, nil}}, "allocation_segment_basis_accounts"},
		"a segment by key figure without one": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "statistical_key_figure", nil, nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, nil}}, "allocation_segment_key_figure"},
		"a receiver of segment 21": {"distribution", nil, nil, []placed{{1, c, 10000, nil}, {21, d, 10000, nil}}, "allocation_receiver_segment"},
		"a segment of another company": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_percentages", nil, nil, &other}},
			[]placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "allocation_segment_cycle"},
		"a segment's key figure of none in its company": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "statistical_key_figure", nil, &other, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, nil}}, "allocation_segment_key_figure_company"},
		"a key figure on a segment by fixed percentages": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_percentages", nil, &other, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "allocation_segment_key_figure"},
		"a segment by actual values with 21 accounts": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "actual_values", accounts(21), nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, nil}}, "allocation_segment_basis_accounts"},
		"a segment's account that is none": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "actual_values", append(accounts(1), nil), nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, nil, nil}}, "allocation_segment_basis_accounts"},
		"accounts on a segment by fixed percentages": {"distribution", []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_percentages", accounts(1), nil, nil}},
			[]placed{{1, c, 10000, nil}, {2, d, 10000, nil}}, "allocation_segment_basis_accounts"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.cycleOfSegments(t, tc.kind, a, tc.senders, tc.segments, tc.receivers...), tc.want)
		})
	}
	t.Run("a cycle checked after another in its transaction", func(t *testing.T) {
		// The check runs once per cycle and transaction: a whole cycle
		// checked first does not stand in for a short one written with it.
		short := id()
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			for _, cycle := range []struct {
				id    uuid.UUID
				share int
			}{{id(), 10000}, {short, 9999}} {
				if err := exec(tx, `INSERT INTO controlling.allocation_cycle (tenant_id, id, legal_entity_id, code, name, kind, sender_cost_center_id,
					created_by, updated_by) VALUES ($1, $2, $3, $4, 'Cycle', 'distribution', $5, $6, $6)`,
					f.tenant, cycle.id, f.entity, strings.ToUpper("T"+cycle.id.String()[30:]), a, f.actor); err != nil {
					return err
				}
				if err := exec(tx, segmentReceiverSQL, f.tenant, cycle.id, 1, 1, c, cycle.share, nil); err != nil {
					return err
				}
			}
			return nil
		}), "add up to 9999 basis points")
	})
	t.Run("a cycle checked early and written to after", func(t *testing.T) {
		// A check fired by SET CONSTRAINTS IMMEDIATE marks the cycle for its
		// statement alone: a receiver written after it is checked at commit.
		cycle := id()
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			for _, step := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO controlling.allocation_cycle (tenant_id, id, legal_entity_id, code, name, kind, sender_cost_center_id, created_by, updated_by)
					VALUES ($1, $2, $3, $4, 'Cycle', 'distribution', $5, $6, $6)`, []any{f.tenant, cycle, f.entity, strings.ToUpper("E" + cycle.String()[30:]), a, f.actor}},
				{segmentReceiverSQL, []any{f.tenant, cycle, 1, 1, c, 10000, nil}},
				{"SET CONSTRAINTS ALL IMMEDIATE", nil},
				{"SET CONSTRAINTS ALL DEFERRED", nil},
				{segmentReceiverSQL, []any{f.tenant, cycle, 2, 1, d, 1, nil}},
			} {
				if err := exec(tx, step.sql, step.args...); err != nil {
					return err
				}
			}
			return nil
		}), "add up to 10001 basis points")
	})
	t.Run("a further sender at the first segment's first place", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, segmentSenderSQL, f.tenant, id(), 1, 1, b)
		}), "allocation_sender_position")
	})
	for name, segment := range map[string]int{"a sender of segment 0": 0, "a sender of segment 21": 21} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
				return exec(tx, segmentSenderSQL, f.tenant, id(), segment, 1, b)
			}), "allocation_sender_segment")
		})
	}
	t.Run("a sender of no cycle", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, segmentSenderSQL, f.tenant, id(), 2, 1, b)
		}), "allocation_sender_cycle")
	})
	t.Run("a receiver at place 2001", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, segmentReceiverSQL, f.tenant, id(), 2001, 1, b, 10000, nil)
		}), "allocation_receiver_position")
	})
	for name, sql := range map[string]string{
		"a segment changed": `UPDATE controlling.allocation_segment SET share_basis = 'fixed_percentages'`,
		"a segment deleted": `DELETE FROM controlling.allocation_segment`,
		"a sender changed":  `UPDATE controlling.allocation_sender SET cost_center_id = cost_center_id`,
		"a sender deleted":  `DELETE FROM controlling.allocation_sender`,
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, sql) }), "permission denied")
		})
	}
}

// senderRunSQL is attemptRunSQL with the senders the run took.
const senderRunSQL = `INSERT INTO controlling.allocation_run (tenant_id, id, cycle_id, legal_entity_id, fiscal_year, fiscal_period, posting_date,
	journal_entry_id, document_number, amount, account_count, created_by, attempt, sender_count)
	VALUES ($1, $2, $3, $4, 2026, 5, '2026-05-31', $5, '1', 100, 0, $6, 1, $7)`

// TestAllocationRunSendersKnown: a run that does not name how many senders
// it took is the previous version's, refused for a cycle a further sender
// or segment touches, which that version would run as its first sender
// alone (000567; ADR-0064 As built T60t).
func TestAllocationRunSendersKnown(t *testing.T) {
	need(t)
	f := newFixture(t)
	a, b, c, d := id(), id(), id(), id()
	multi, segmented, plain, further := id(), id(), id(), id()
	for name, err := range map[string]error{
		"a cycle of two senders": f.cycleNamed(t, multi, "distribution", a, []placed{{1, b, nil, nil}}, nil, placed{1, c, 10000, nil}),
		"a cycle of two segments": f.cycleNamed(t, segmented, "distribution", id(), []placed{{2, id(), nil, nil}},
			[]segmentRow{{2, "fixed_percentages", nil, nil, nil}}, placed{1, c, 10000, nil}, placed{2, d, 10000, nil}),
		"a cycle of one sender":                    f.cycleNamed(t, plain, "distribution", c, nil, nil, placed{1, d, 10000, nil}),
		"a cycle of a center that sends elsewhere": f.cycleNamed(t, further, "distribution", b, nil, nil, placed{1, d, 10000, nil}),
	} {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for name, cycle := range map[string]uuid.UUID{"of two senders": multi, "of two segments": segmented, "of a further sender of another cycle": further} {
		t.Run("the previous version's run of a cycle "+name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
				return exec(tx, attemptRunSQL, f.tenant, id(), cycle, f.entity, 5, id(), f.actor, 1)
			}), "names how many senders it took")
		})
	}
	t.Run("a run that names no sender", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, senderRunSQL, f.tenant, id(), plain, f.entity, id(), f.actor, 0)
		}), "allocation_run_sender_count")
	})
	for name, run := range map[string]struct {
		cycle uuid.UUID
		sql   string
		args  []any
	}{
		"the previous version's run of a cycle of one sender": {plain, attemptRunSQL, []any{f.tenant, id(), plain, f.entity, 5, id(), f.actor, 1}},
		"a run of a cycle of two senders naming them":         {multi, senderRunSQL, []any{f.tenant, id(), multi, f.entity, id(), f.actor, 2}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := asApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, run.sql, run.args...) }); err != nil {
				t.Errorf("got %v, want the run of cycle %s kept", err, run.cycle)
			}
		})
	}
}

// TestAllocationSegmentsRevert: allocation_receiver_once goes in 000569,
// once 000568 has built the key of a receiver once per segment, so a
// receiver is held unique at every step (expand, contract; 06 §6.4).
// 000569's down removes the cycles of several senders or segments, one
// whose center receives in two segments among them, with their runs and
// the runs' reversals, before it puts the key back, and 000567's down
// then reverts the rest.
func TestAllocationSegmentsRevert(t *testing.T) {
	need(t)
	f := newFixture(t)
	a, b, c := id(), id(), id()
	segmented, plain := id(), id()
	if err := f.cycleNamed(t, segmented, "distribution", a, []placed{{2, b, nil, nil}}, []segmentRow{{2, "fixed_percentages", nil, nil, nil}},
		placed{1, c, 10000, nil}, placed{2, c, 10000, nil}); err != nil {
		t.Fatalf("a cycle whose center receives in two segments: %v", err)
	}
	if err := f.cycleNamed(t, plain, "distribution", a, nil, nil, placed{1, c, 10000, nil}); err != nil {
		t.Fatalf("a cycle of one segment: %v", err)
	}
	run := id()
	if err := asApp(t, f.tenant, func(tx pgx.Tx) error {
		if err := exec(tx, senderRunSQL, f.tenant, run, segmented, f.entity, id(), f.actor, 2); err != nil {
			return err
		}
		return exec(tx, `INSERT INTO controlling.allocation_run_reversal (tenant_id, run_id, journal_entry_id, document_number, created_by)
			VALUES ($1, $2, $3, '2', $4)`, f.tenant, run, id(), f.actor)
	}); err != nil {
		t.Fatalf("a run of the segmented cycle and its reversal: %v", err)
	}
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := exec(tx, migrationNamed(t, "000569_allocation_segments_validate").Down); err != nil {
		t.Fatalf("000569's down: got %v, want it to pass", err)
	}
	var cycles []uuid.UUID
	rows, _ := tx.Query(ctx, `SELECT id FROM controlling.allocation_cycle WHERE tenant_id = $1`, f.tenant)
	if cycles, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
		t.Fatal(err)
	}
	if len(cycles) != 1 || cycles[0] != plain {
		t.Errorf("the tenant's cycles after 000569's down: got %v, want the one-segment cycle %s alone", cycles, plain)
	}
	var runs int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM controlling.allocation_run WHERE tenant_id = $1)
		+ (SELECT count(*) FROM controlling.allocation_run_reversal WHERE tenant_id = $1)`, f.tenant).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 0 {
		t.Errorf("the segmented cycle's run and reversal after 000569's down: got %d rows, want none", runs)
	}
	if err := savepoint(tx, segmentReceiverSQL, f.tenant, plain, 2, 2, c, 10000, nil); err == nil {
		t.Error("a center received in a second segment after 000569's down: got it written, want allocation_receiver_once to refuse it")
	} else {
		failsWith(t, err, "allocation_receiver_once")
	}
	if err := exec(tx, migrationNamed(t, "000567_allocation_segments").Down); err != nil {
		t.Errorf("000567's down after 000569's: got %v, want it to pass", err)
	}
}
