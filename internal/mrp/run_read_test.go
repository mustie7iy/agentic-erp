package mrp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
)

// committing is a read's transaction that runs commit once, before the
// first statement naming table: another connection committing between
// two statements of the read.
type committing struct {
	pgx.Tx
	table  string
	commit func()
	done   bool
}

func (c *committing) before(sql string) {
	if !c.done && strings.Contains(sql, c.table) {
		c.done = true
		c.commit()
	}
}

func (c *committing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.before(sql)
	return c.Tx.Query(ctx, sql, args...)
}

func (c *committing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.before(sql)
	return c.Tx.QueryRow(ctx, sql, args...)
}

// TestRunReadOneState: a planning run with period lots carried out while
// it is read, committed just before the read reads the lots. Read at
// REPEATABLE READ, as getMrpRun's x-snapshot reads it, the run is as the
// read's first statement saw it, queued with no lines; read again, it is
// completed with its two weekly lots. Read at READ COMMITTED, the run's
// header is the queued one while its lines are the completed run's, but
// each line still holds its own lots: they are read in the line's
// statement. When the lots were read in a statement of their own, a lot
// came for a line the read did not hold and the read failed (index out
// of range, a 500 in the replenishment suite's weekly lots case).
func TestRunReadOneState(t *testing.T) {
	for _, c := range []struct {
		name, want string
		isolation  pgx.TxIsoLevel
	}{
		{"repeatable read: one database state", "queued: none", pgx.RepeatableRead},
		{"read committed: each line with its own lots", "queued: 30@{week} 30@{fortnight}", pgx.ReadCommitted},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			today, err := time.Parse(time.DateOnly, e.confirmedOn(t, "150", "")["order_date"].(string))
			if err != nil {
				t.Fatal(err)
			}
			week, fortnight := today.AddDate(0, 0, 7).Format(time.DateOnly), today.AddDate(0, 0, 14).Format(time.DateOnly)
			e.confirmedOn(t, "30", week)
			e.confirmedOn(t, "25", fortnight)
			e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
				"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10"}), "")
			in := e.start(t)
			ctx := context.Background()
			tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: e.Tenant.ID, ReadOnly: true, Isolation: c.isolation})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }() // a read: nothing to keep
			read := &committing{Tx: tx, table: "mrp.run_line_lot", commit: func() {
				if err := planner(t).Plan(ctx, in); err != nil {
					t.Errorf("plan: %v", err)
				}
			}}
			var got string
			p := reqctx.Principal{ID: e.Tenant.Human.ID, Kind: e.Tenant.Human.Kind, TenantID: e.Tenant.ID}
			if err := uow.Act(ctx, read, p, nil, func(ctx context.Context) error {
				res, err := endpoints(t).GetMrpRun(ctx, gen.GetMrpRunParams{ID: in.RunID})
				if err == nil {
					got = runState(res.(*gen.MrpRunHeaders).Response)
				}
				return err
			}); err != nil {
				t.Fatalf("the read: %v", err)
			}
			if want := strings.NewReplacer("{week}", week, "{fortnight}", fortnight).Replace(c.want); got != want {
				t.Errorf("the run as read: got %s, want %s", got, want)
			}
			if !read.done {
				t.Error("the run was not carried out during the read")
			}
			r, _ := e.Must(200, "GET", runs+"/"+in.RunID.String(), "", "")
			if got, want := fmt.Sprint(r["status"], ": ", schedule(t, r, e.bracket)), "completed: 30@"+week+" 30@"+fortnight; got != want {
				t.Errorf("the run read again: got %s, want %s", got, want)
			}
		})
	}
}

// runState is the run's status and its lines' lots, "quantity@needed_by"
// each, "none" for no lines.
func runState(r gen.MrpRun) string {
	var lots []string
	for _, l := range r.Lines {
		for _, x := range l.LotSchedule {
			lots = append(lots, fmt.Sprint(x.Quantity.Value, "@", x.NeededBy.Format(time.DateOnly)))
		}
	}
	if len(r.Lines) == 0 {
		lots = []string{"none"}
	}
	return r.Status + ": " + strings.Join(lots, " ")
}
