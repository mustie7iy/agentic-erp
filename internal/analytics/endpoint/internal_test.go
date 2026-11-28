package endpoint

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/httpapi"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func TestSlots(t *testing.T) {
	e := (&Endpoints{Fallbacks: 1}).Init()
	release, err := e.slot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.slot(); problem.From(err).Code != "analytics.busy" {
		t.Errorf("second query: got %v, want analytics.busy", err)
	}
	release()
	if _, err := e.slot(); err != nil {
		t.Errorf("after the release: got %v, want a slot", err)
	}
	if got := cap((&Endpoints{}).Init().slots); got != 2 {
		t.Errorf("default slots: got %d, want 2", got)
	}
}

// codes answers company codes, or fails.
type codes struct{ err error }

func (c codes) CompanyCode(context.Context, uuid.UUID) (string, bool, error) {
	return "2000", true, c.err
}

// seed answers the seed model as version 1, or fails.
type seed struct{ err error }

func (s seed) Document(context.Context) (*config.Config, int32, error) { return nil, 1, s.err }

func (s seed) Version(context.Context, int32) (*config.Config, error) { return nil, s.err }

// inRequest runs fn with a request's transaction and principal: the
// tenant's agent, given access to one company; the transaction fails its
// statements from failAt on (0: none).
func inRequest(t *testing.T, failAt int, fn func(ctx context.Context)) {
	t.Helper()
	inRequestWith(t, []string{"analytics.query.run", "ledger.entry.read"}, failAt, fn)
}

// inRequestWith is inRequest for an agent holding permissions.
func inRequestWith(t *testing.T, permissions []string, failAt int, fn func(ctx context.Context)) {
	t.Helper()
	ten := pgtest.NewTenant(t, permissions...)
	pgtest.Exec(t, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, gen_random_uuid(), current_date - 1, $3)`, ten.ID, ten.Agent.ID, ten.Human.ID)
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: ten.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // read-only work: nothing to keep
	reqTx := tx
	if failAt > 0 {
		reqTx = &pgtest.FailingTx{Tx: tx, FailAt: failAt}
	}
	fn(reqctx.WithPrincipal(reqctx.WithTx(ctx, reqTx), reqctx.Principal{ID: ten.Agent.ID, Kind: reqctx.KindAgent, TenantID: ten.ID}))
}

// TestFailures: each step of a query failing fails the query.
func TestFailures(t *testing.T) {
	req := &gen.AnalyticsQuery{Measures: []string{"revenue"}}
	run := func(e *Endpoints, ctx context.Context) error {
		_, err := e.RunAnalyticsQuery(ctx, req, gen.RunAnalyticsQueryParams{})
		return err
	}
	e := (&Endpoints{Configs: seed{}, Companies: codes{}, Loopback: &httpapi.Loopback{}}).Init()
	pgtest.CheckErr(t, run(e, context.Background()), "no transaction and principal")
	t.Run("company code", func(t *testing.T) {
		inRequest(t, 0, func(ctx context.Context) {
			failing := (&Endpoints{Configs: seed{}, Companies: codes{errors.New("directory down")}}).Init()
			pgtest.CheckErr(t, run(failing, ctx), "directory down")
		})
	})
	t.Run("permissions", func(t *testing.T) {
		inRequest(t, 2, func(ctx context.Context) { pgtest.CheckErr(t, run(e, ctx), pgtest.ErrInjected.Error()) })
	})
	t.Run("busy", func(t *testing.T) {
		busy := (&Endpoints{Configs: seed{}, Companies: codes{}, Fallbacks: 1}).Init()
		busy.slots <- struct{}{}
		inRequest(t, 0, func(ctx context.Context) {
			if err := run(busy, ctx); problem.From(err).Code != "analytics.busy" {
				t.Errorf("got %v, want analytics.busy", err)
			}
		})
	})
	t.Run("database path", func(t *testing.T) {
		// No claims in the context: the loopback serves no one.
		inRequest(t, 0, func(ctx context.Context) { pgtest.CheckErr(t, run(e, ctx), "loopback") })
	})
}

// TestPermissionsOfCenters: a query naming a center's name or node reads
// the centers, so a kept result of it is read only with
// ledger.cost_center.read; one by the centers' codes needs no more than
// the journal's (T56i2).
func TestPermissionsOfCenters(t *testing.T) {
	m, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	e := &Endpoints{}
	for name, c := range map[string]struct {
		q    analytics.Query
		want bool
	}{
		"by a node":    {analytics.Query{Measures: []string{"expenses"}, By: []string{"cost_center_node"}}, true},
		"of a name":    {analytics.Query{Measures: []string{"revenue"}, Where: []analytics.Filter{{Dim: "segment_name", Op: "in", Values: []string{"Canada"}}}}, true},
		"by the codes": {analytics.Query{Measures: []string{"expenses"}, By: []string{"cost_center", "profit_center"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := slices.Contains(e.Permissions(m, c.q), "ledger.cost_center.read"); got != c.want {
				t.Errorf("ledger.cost_center.read among %v: got %v, want %v", e.Permissions(m, c.q), got, c.want)
			}
		})
	}
}

// TestQuantities: a quantity cell names its unit, and the column its one
// unit, as the contract writes them; a change request's simulation breaks a
// quantity metric down by unit as money by currency, each value keyed by
// it (ADR-0044 As built, inventory metrics).
func TestQuantities(t *testing.T) {
	res := &analytics.Result{Columns: []analytics.Column{{Name: "unit", Kind: "dimension"},
		{Name: "stock_quantity", Kind: "measure", Type: analytics.Quantity, Unit: "EA"}},
		Rows: []analytics.Row{{"EA", analytics.Value{Units: 1_500_000, Scale: analytics.QuantityScale, Unit: "EA"}}}}
	out := toAPI(res)
	if got, want := out.Columns[1], (gen.AnalyticsColumn{Name: "stock_quantity", Kind: "measure", Type: gen.NewOptString("quantity"), Unit: gen.NewOptString("EA")}); got != want {
		t.Errorf("column: got %+v, want %+v", got, want)
	}
	if got, want := out.Rows[0][1], (gen.AnalyticsCell{Value: gen.NewNilString("1.500000"), Unit: gen.NewOptString("EA")}); got != want {
		t.Errorf("cell: got %+v, want %+v", got, want)
	}
	m, err := analytics.DefaultModel()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprintf("%+v", recent(m, "stock_quantity", 2026)), fmt.Sprintf("%+v", analytics.Query{Measures: []string{"stock_quantity"}, By: []string{"company", "unit"}}); got != want {
		t.Errorf("simulation query: got %s, want %s: by company and unit, of no fiscal year", got, want)
	}
	res.Columns[0].Name = "unit"
	if got := cells(res); got[cell{Unit: "EA"}] != "1.500000" {
		t.Errorf("simulation cells: got %v, want 1.500000 under EA", got)
	}
	ch := compare([]string{"stock_quantity"}, map[string]map[cell]string{"stock_quantity": {{Company: "2000", Unit: "EA"}: "1"}},
		map[string]map[cell]string{"stock_quantity": {{Company: "2000", Unit: "EA"}: "2", {Company: "2000", Unit: "KG"}: "3"}}, 2026)
	values := ch.Detail["metrics"].([]MetricChange)[0].Values
	want := []Value{{Company: "2000", Unit: "EA", Before: "1", After: "2"}, {Company: "2000", Unit: "KG", After: "3"}}
	if !slices.Equal(values, want) {
		t.Errorf("simulation values: got %+v, want %+v: EA's 1 to 2, then KG's new 3", values, want)
	}
}
