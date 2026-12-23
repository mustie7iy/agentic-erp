package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// writingDown is valued with valuation class 3000's write-down accounts
// in company 2000: 549000, an expense, and 159000, the stock's contra
// account (V373 slice 2); allowance false leaves the allowance out.
func writingDown(allowance bool) func(c *config.Config) {
	return func(c *config.Config) {
		valued(c)
		de := c.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "159000", Name: "Inventory write-down allowance", Type: config.Asset},
			config.Account{Number: "549000", Name: "Write-down of inventories", Type: config.Expense})
		class := &de.AccountDetermination.Inventory[0]
		class.WriteDown = "549000"
		if allowance {
			class.WriteDownAllowance = "159000"
		}
	}
}

// computeAt computes company 2000's run as at day once the bracket's
// value in P1 for that day is price, and answers it.
func (e env) computeAt(t *testing.T, day, price string) map[string]any {
	t.Helper()
	e.load(t, day, nrvItem(e.bracket, e.p1, price))
	run, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": day}), "")
	return run
}

// postRun posts the run at its version and answers it.
func (e env) postRun(t *testing.T, run map[string]any) map[string]any {
	t.Helper()
	posted, _ := e.Must(200, "POST", nrvRuns+"/"+run["id"].(string)+":post", "", fmt.Sprintf(`"%v"`, run["version"]))
	return posted
}

// entryLines are a journal entry's lines as "account amount", in order,
// with its posting date first.
func (e env) entryLines(t *testing.T, id any) string {
	t.Helper()
	entry, _ := e.Must(200, "GET", fmt.Sprint("/v1/journal-entries/", id), "", "")
	out := []string{fmt.Sprint(entry["posting_date"])}
	names := map[string]string{e.Account(t, "2000", "549000").String(): "549000", e.Account(t, "2000", "159000").String(): "159000"}
	for _, l := range rows(t, entry, "lines") {
		out = append(out, names[l["account_id"].(string)]+" "+l["amount"].(map[string]any)["amount"].(string))
	}
	return strings.Join(out, ", ")
}

// TestNetRealizableValueRunPosted: a run posts its write-down on its key
// date, the write-down account debited and the allowance credited, the
// valuation untouched; the next run posted reverses it on its own key
// date (reverse and re-post); a run writing nothing down posts no entry,
// and its reversal none either; a run of no stock releases the allowance;
// a run names the run it replaced; a run is posted once, and never as at
// a day before the run in force; each posting and reversal is audited.
func TestNetRealizableValueRunPosted(t *testing.T) {
	e := setupConfigured(t, writingDown(true), perms...)
	backdate(t, e.post(t, "561", e.item("10", "EA", nil)))
	before := e.valuation(t, e.bracket, e.p1)
	yesterday, today := daysAgo(1), daysAgo(0)
	first := e.postRun(t, e.computeAt(t, yesterday, "1.50"))
	if got, want := fmt.Sprint(first["status"], " v", first["version"], " ", first["posted_by_name"] != nil), "posted v2 true"; got != want {
		t.Errorf("first run: got %s, want %s", got, want)
	}
	if got, want := e.entryLines(t, first["journal_entry_id"]), yesterday+", 549000 5.00, 159000 -5.00"; got != want {
		t.Errorf("first run's entry: got %s, want %s", got, want)
	}
	if got := e.valuation(t, e.bracket, e.p1); got != before {
		t.Errorf("the valuation: got %s, want %s, untouched", got, before)
	}
	e.Problem(409, "inventory.nrv_run_not_computed", "POST", nrvRuns+"/"+first["id"].(string)+":post", "", `"2"`)
	second := e.postRun(t, e.computeAt(t, today, "1.00"))
	if got, want := e.entryLines(t, second["journal_entry_id"]), today+", 549000 10.00, 159000 -10.00"; got != want {
		t.Errorf("second run's entry: got %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(first["replaced_run_id"], " ", second["replaced_run_id"] == first["id"]), "<nil> true"; got != want {
		t.Errorf("the run each replaced: got %s, want %s (none, then the first)", got, want)
	}
	reversed, tag := e.Must(200, "GET", nrvRuns+"/"+first["id"].(string), "", "")
	if got, want := fmt.Sprint(reversed["status"], " ", tag, " ", reversed["reversed_by_run_id"] == second["id"]), `reversed "3" true`; got != want {
		t.Errorf("first run after the second: got %s, want %s", got, want)
	}
	if got, want := e.entryLines(t, reversed["reversal_entry_id"]), today+", 549000 -5.00, 159000 5.00"; got != want {
		t.Errorf("first run's reversal: got %s, want %s", got, want)
	}
	stale := e.computeAt(t, yesterday, "1.50")
	e.Problem(409, "inventory.nrv_run_out_of_order", "POST", nrvRuns+"/"+stale["id"].(string)+":post", "", `"1"`)
	nothing := e.postRun(t, e.computeAt(t, today, "5.00"))
	if got, want := fmt.Sprint(nothing["status"], " ", nothing["journal_entry_id"]), "posted <nil>"; got != want {
		t.Errorf("a run writing nothing down: got %s, want %s (no entry)", got, want)
	}
	again := e.postRun(t, e.computeAt(t, today, "1.00"))
	gone, _ := e.Must(200, "GET", nrvRuns+"/"+nothing["id"].(string), "", "")
	if got, want := fmt.Sprint(gone["status"], " ", gone["reversed_by_run_id"] == again["id"], " ", gone["reversal_entry_id"]), "reversed true <nil>"; got != want {
		t.Errorf("the run that wrote nothing down, replaced: got %s, want %s (no entry to reverse)", got, want)
	}
	// All the stock issued: the next run has no lines and writes nothing
	// down, and posting it releases the allowance of the run in force.
	e.post(t, "201", e.item("10", "EA", map[string]any{"cost_center_id": e.c1}))
	empty, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": today}), "")
	released := e.postRun(t, empty)
	if got, want := fmt.Sprint(released["line_count"], " ", released["journal_entry_id"], " ", released["replaced_run_id"] == again["id"]), "0 <nil> true"; got != want {
		t.Errorf("a run of no stock, posted: got %s, want %s", got, want)
	}
	gone, _ = e.Must(200, "GET", nrvRuns+"/"+again["id"].(string), "", "")
	if got, want := e.entryLines(t, gone["reversal_entry_id"]), today+", 549000 -10.00, 159000 10.00"; got != want {
		t.Errorf("the allowance released: got %s, want %s", got, want)
	}
	var posts, reversals int
	pgtest.Scan(t, `SELECT count(*) FILTER (WHERE action = 'inventory.nrv_run.post'), count(*) FILTER (WHERE action = 'inventory.nrv_run.reverse')
		FROM audit.audit_event WHERE tenant_id = $1`, []any{e.Tenant.ID}, &posts, &reversals)
	if posts != 5 || reversals != 4 {
		t.Errorf("audit records: got %d posted and %d reversed, want 5 and 4", posts, reversals)
	}
}

// TestNetRealizableValueRunPostRefused: a class without its write-down
// account or its allowance account posts nothing; a stale version, an
// unknown run and another company's run are refused.
func TestNetRealizableValueRunPostRefused(t *testing.T) {
	for _, c := range []struct {
		name      string
		configure func(c *config.Config)
	}{{"no write-down account", valued}, {"no allowance account", writingDown(false)}} {
		t.Run(c.name, func(t *testing.T) {
			e := setupConfigured(t, c.configure, perms...)
			e.post(t, "561", e.item("10", "EA", nil))
			run := e.computeAt(t, daysAgo(0), "1.00")
			e.Problem(422, "inventory.no_inventory_account", "POST", nrvRuns+"/"+run["id"].(string)+":post", "", `"1"`)
			if got, _ := e.Must(200, "GET", nrvRuns+"/"+run["id"].(string), "", ""); got["status"] != "computed" {
				t.Errorf("the run: got %v, want computed", got["status"])
			}
		})
	}
	e := setupConfigured(t, writingDown(true), perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	run := e.computeAt(t, daysAgo(0), "1.00")
	e.Problem(412, "request.version_mismatch", "POST", nrvRuns+"/"+run["id"].(string)+":post", "", `"7"`)
	e.Problem(404, "request.not_found", "POST", nrvRuns+"/"+uuid.NewString()+":post", "", `"1"`)
	e.As(e.Reader(t, "Outsider", e.US)).Problem(404, "request.not_found", "POST", nrvRuns+"/"+run["id"].(string)+":post", "", `"1"`)
}

// TestNetRealizableValuePostDatabaseFailures: every database error of a
// post that reverses the run in force is answered as an error, none
// outside a unit of work.
func TestNetRealizableValuePostDatabaseFailures(t *testing.T) {
	e := setupConfigured(t, writingDown(true), perms...)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.postRun(t, e.computeAt(t, daysAgo(0), "1.00"))
	run := e.computeAt(t, daysAgo(0), "1.50")
	post := func(ctx context.Context) error {
		_, err := h.PostNetRealizableValueRun(ctx, gen.PostNetRealizableValueRunParams{ID: uuid.MustParse(run["id"].(string)), IfMatch: `"1"`})
		return err
	}
	if err := post(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post", post)
}
