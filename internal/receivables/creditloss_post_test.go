package receivables_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Posting, reversing and reporting credit loss runs (V020 slice 2;
// ADR-0063 As built V020).

// postScene is runScene's company with its credit loss accounts, 129000
// the allowance and 655000 the impairment loss: Northwind owes 33.33 not
// due and 100.00 less a 30.00 memo 90 days overdue, Shaky Ventures
// (group RISK) 200.00 past the last bucket; a run on 30 June provides
// 214.17. shaky is Shaky Ventures' invoice.
func postScene(t *testing.T) (e env, risky uuid.UUID, shaky string) {
	t.Helper()
	e = setupWith(t, func(doc *config.Config) {
		outputCodes("")(doc)
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "129000", Name: "Allowance for expected credit losses", Type: config.Asset},
			config.Account{Number: "655000", Name: "Impairment losses on receivables", Type: config.Expense})
		de.AccountDetermination.CreditLossAllowance, de.AccountDetermination.CreditLossExpense = "129000", "655000"
	})
	risky = e.partner(t, "BP70000009", "Shaky Ventures", "active", "customer")
	e.companyData(t, risky, "NT30")
	old := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", ""))), "2026-03-10")
	e.post(t, e.entered(t, e.invoice(e.customer, "2026-06-20", e.item("33.33", ""))), "2026-06-20")
	e.post(t, e.entered(t, e.memo(e.customer, old["id"].(string), "2026-06-25", e.item("30.00", ""))), "2026-06-25")
	shaky = e.post(t, e.entered(t, e.invoice(risky, "2026-01-02", e.item("200.00", ""))), "2026-01-02")["id"].(string)
	e.Must(201, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates, lossGroup("RISK", riskRates, risky)), "")
	return e, risky, shaky
}

// lossRun computes a run of company 2000 on the day and returns its id.
func (e env) lossRun(t *testing.T, day string) string {
	t.Helper()
	got, _ := e.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": %q}`, e.DE, day), "")
	return got["id"].(string)
}

// lossRunAt reads a run and its ETag.
func (e env) lossRunAt(t *testing.T, id string) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "GET", "/v1/credit-loss-runs/"+id, "", "")
}

// absent checks that m has none of the fields.
func absent(t *testing.T, what string, m map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if v, ok := m[k]; ok {
			t.Errorf("%s, %s: got %v, want it absent", what, k, v)
		}
	}
}

const reverseLoss = `{"reason": "A customer paid after the key date."}`

// TestCreditLossRunPosting (V020 acceptance, slice 2): the company's
// first run posts its whole allowance, the impairment loss against the
// allowance account, on its key date; a second run on the same day posts
// its change of zero, no entry, and supersedes the first; reversing it
// puts the first back in force without an entry; a run after a memo
// posts the decrease the other way round, and its reversal reverses its
// entry; each move publishes CreditLossRunChanged.
func TestCreditLossRunPosting(t *testing.T) {
	e, risky, shaky := postScene(t)
	first, second := e.lossRun(t, "2026-06-30"), e.lossRun(t, "2026-06-30")
	report, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+first+"/report", "", "")
	fields(t, "the first run's report before posting", report, map[string]any{"status": "computed", "posted": false, "allowance": eur("214.17"),
		"change": eur("214.17")})
	absent(t, "the first run's report before posting", report, "previous_run_id", "previous_allowance")
	got, tag := e.Must(200, "POST", "/v1/credit-loss-runs/"+first+":post", "", `"1"`)
	is(t, "ETag of the run posted", tag, `"2"`)
	fields(t, "the first run posted", got, map[string]any{"status": "posted", "allowance": eur("214.17")})
	posting, _ := got["posting"].(map[string]any)
	fields(t, "its posting", posting, map[string]any{"change": eur("214.17"), "previous_allowance": eur("0.00")})
	absent(t, "its posting", posting, "previous_run_id", "previous_key_date")
	is(t, "its entry", show(e.entryLines(t, posting["journal_entry_id"])), "655000 21417 - false; 129000 -21417 - false; ")
	e.Problem(409, "receivables.credit_loss_run_not_computed", "POST", "/v1/credit-loss-runs/"+first+":post", "", `"2"`)

	got, _ = e.Must(200, "POST", "/v1/credit-loss-runs/"+second+":post", "", `"1"`)
	posting, _ = got["posting"].(map[string]any)
	fields(t, "the second run's posting", posting, map[string]any{"change": eur("0.00"), "previous_allowance": eur("214.17"), "previous_run_id": first,
		"previous_key_date": "2026-06-30"})
	absent(t, "the second run's posting", posting, "journal_entry_id", "journal_entry_number")
	run, tag := e.lossRunAt(t, first)
	fields(t, "the first run", run, map[string]any{"status": "superseded"})
	is(t, "the first run's ETag", tag, `"3"`)
	e.Problem(409, "receivables.credit_loss_run_not_in_force", "POST", "/v1/credit-loss-runs/"+first+":reverse", reverseLoss, `"3"`)
	got, _ = e.Must(200, "POST", "/v1/credit-loss-runs/"+second+":reverse", reverseLoss, `"2"`)
	reversal, _ := got["reversal"].(map[string]any)
	fields(t, "the second run reversed", got, map[string]any{"status": "reversed"})
	fields(t, "its reversal", reversal, map[string]any{"reason": "A customer paid after the key date."})
	absent(t, "its reversal", reversal, "journal_entry_id", "journal_entry_number")
	run, _ = e.lossRunAt(t, first)
	fields(t, "the first run back in force", run, map[string]any{"status": "posted"})

	e.post(t, e.entered(t, e.memo(risky, shaky, "2026-06-28", e.item("50.00", ""))), "2026-06-28")
	third := e.lossRun(t, "2026-06-30")
	got, _ = e.Must(200, "POST", "/v1/credit-loss-runs/"+third+":post", "", `"1"`)
	posting, _ = got["posting"].(map[string]any)
	fields(t, "the run after the memo", got, map[string]any{"allowance": eur("164.17")})
	fields(t, "its posting", posting, map[string]any{"change": eur("-50.00"), "previous_run_id": first})
	is(t, "its entry", show(e.entryLines(t, posting["journal_entry_id"])), "655000 -5000 - false; 129000 5000 - false; ")
	got, _ = e.Must(200, "POST", "/v1/credit-loss-runs/"+third+":reverse", reverseLoss, `"2"`)
	reversal, _ = got["reversal"].(map[string]any)
	is(t, "its reversal's entry", show(e.entryLines(t, reversal["journal_entry_id"])), "655000 5000 - false; 129000 -5000 - false; ")
	run, _ = e.lossRunAt(t, first)
	fields(t, "the first run in force again", run, map[string]any{"status": "posted"})

	var moves []string
	for _, ev := range e.outboxEvents(t, first, "credit_loss_run_changed") {
		moves = append(moves, fmt.Sprintf("%v>%v", ev["status_before"], ev["status"]))
	}
	is(t, "the first run's events", fmt.Sprint(moves), "[<nil>>computed computed>posted posted>superseded superseded>posted posted>superseded superseded>posted]")
}

// TestCreditLossRunReport: a posted run's report has a row per bucket and
// rate group, customers in no group first, adding up to the run, and the
// movement from the run it was posted against.
func TestCreditLossRunReport(t *testing.T) {
	e, _, _ := postScene(t)
	first := e.lossRun(t, "2026-06-30")
	e.Must(200, "POST", "/v1/credit-loss-runs/"+first+":post", "", `"1"`)
	second := e.lossRun(t, "2026-07-31")
	report, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+second+"/report", "", "")
	fields(t, "a computed run's report", report, map[string]any{"posted": false, "previous_run_id": first, "previous_key_date": "2026-06-30",
		"previous_allowance": eur("214.17")})
	e.Must(200, "POST", "/v1/credit-loss-runs/"+second+":post", "", `"1"`)
	report, _ = e.Must(200, "GET", "/v1/credit-loss-runs/"+second+"/report", "", "")
	run, _ := e.lossRunAt(t, second)
	fields(t, "the posted run's report", report, map[string]any{"status": "posted", "posted": true, "previous_run_id": first,
		"previous_allowance": eur("214.17"), "change": run["posting"].(map[string]any)["change"], "allowance": run["allowance"], "currency": "EUR"})
	var rows string
	for _, r := range items(t, map[string]any{"items": report["rows"]}) {
		rows += fmt.Sprintf("%v/%v %v %v %v %s; ", r["bucket"], r["days_from"], r["group_code"], r["customer_count"], r["rate_percent"], moneyOf(r["allowance"]))
	}
	// 31 July: Northwind's 33.33 is 11 days overdue at 1%, its 70.00
	// left 113 days at 50%; Shaky Ventures' 200.00 is 210 days at 100%.
	is(t, "rows", rows, "overdue/1 <nil> 1 1.000 0.33 EUR; overdue/91 <nil> 1 50.000 35.00 EUR; overdue/91 RISK 1 100.000 200.00 EUR; ")
}

// TestCreditLossRunPostingRefusals: a run before the one in force, a
// run of a company without credit loss accounts, a version not read, a
// reason of white space, a run of another company and a closed period
// are refused; a computed or reversed run is not reversed.
func TestCreditLossRunPostingRefusals(t *testing.T) {
	e, _, _ := postScene(t)
	first, earlier, closed := e.lossRun(t, "2026-06-30"), e.lossRun(t, "2026-05-31"), e.lossRun(t, "2026-06-30")
	path := func(id, op string) string { return "/v1/credit-loss-runs/" + id + ":" + op }
	e.Problem(412, "request.version_mismatch", "POST", path(first, "post"), "", `"2"`)
	e.Must(200, "POST", path(first, "post"), "", `"1"`)
	reader := e.As(e.Reader(t, "A person of company 1000", e.US))
	for _, c := range []struct {
		name, method, path, body, tag string
		status                        int
		code                          string
	}{
		{"a run before the one in force", "POST", path(earlier, "post"), "", `"1"`, 409, "receivables.credit_loss_run_out_of_order"},
		{"a computed run reversed", "POST", path(earlier, "reverse"), reverseLoss, `"1"`, 409, "receivables.credit_loss_run_not_in_force"},
		{"a version not read", "POST", path(first, "reverse"), reverseLoss, `"1"`, 412, "request.version_mismatch"},
		{"a reason of white space", "POST", path(first, "reverse"), `{"reason": "  "}`, `"2"`, 422, "request.validation_failed"},
	} {
		t.Run(c.name, func(t *testing.T) { e.Problem(c.status, c.code, c.method, c.path, c.body, c.tag) })
	}
	for _, c := range []struct{ name, method, path, body, tag string }{
		{"another company's report", "GET", "/v1/credit-loss-runs/" + first + "/report", "", ""},
		{"another company's run posted", "POST", path(earlier, "post"), "", `"1"`},
		{"another company's run reversed", "POST", path(first, "reverse"), reverseLoss, `"2"`},
	} {
		t.Run(c.name, func(t *testing.T) { reader.In(t).Problem(404, "request.not_found", c.method, c.path, c.body, c.tag) })
	}
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026 AND period = 6`,
		e.Tenant.ID)
	t.Run("posted into a closed period", func(t *testing.T) {
		e.Problem(409, "ledger.period_not_open", "POST", path(closed, "post"), "", `"1"`)
	})
	t.Run("reversed in a closed period", func(t *testing.T) {
		e.Problem(409, "ledger.period_not_open", "POST", path(first, "reverse"), reverseLoss, `"2"`)
	})
	run, _ := e.lossRunAt(t, closed)
	is(t, "the run refused", run["status"], "computed")
	t.Run("a company without credit loss accounts", func(t *testing.T) {
		bare, _ := runScene(t)
		id, _ := bare.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, bare.DE), "")
		bare.Problem(409, "receivables.no_credit_loss_accounts", "POST", path(id["id"].(string), "post"), "", `"1"`)
	})
}

// TestCreditLossPostingDatabaseFailures: posting a run with an entry
// against the run in force, reversing one with an entry and putting the
// run before it back in force, and the reports of a computed and a
// posted run, each refused outside a unit of work and failing cleanly on
// every database statement.
func TestCreditLossPostingDatabaseFailures(t *testing.T) {
	e, _, _ := postScene(t)
	h := endpoints(t)
	first, second, third := e.lossRun(t, "2026-06-30"), e.lossRun(t, "2026-07-31"), e.lossRun(t, "2026-08-31")
	e.Must(200, "POST", "/v1/credit-loss-runs/"+first+":post", "", `"1"`)
	e.Must(200, "POST", "/v1/credit-loss-runs/"+second+":post", "", `"1"`)
	calls := map[string]func(ctx context.Context) error{
		"post a run": func(ctx context.Context) error {
			_, err := h.PostCreditLossRun(ctx, gen.PostCreditLossRunParams{ID: uuid.MustParse(third), IfMatch: `"1"`})
			return err
		},
		"reverse a run": func(ctx context.Context) error {
			_, err := h.ReverseCreditLossRun(ctx, &gen.CreditLossRunReverse{Reason: "Again"},
				gen.ReverseCreditLossRunParams{ID: uuid.MustParse(second), IfMatch: `"2"`})
			return err
		},
		"a computed run's report": func(ctx context.Context) error {
			_, err := h.GetCreditLossRunReport(ctx, gen.GetCreditLossRunReportParams{ID: uuid.MustParse(third)})
			return err
		},
		"a posted run's report": func(ctx context.Context) error {
			_, err := h.GetCreditLossRunReport(ctx, gen.GetCreditLossRunReportParams{ID: uuid.MustParse(second)})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}

// TestCreditLossFirstRunReversed: reversing a company's first run
// reverses its whole allowance and leaves no run in force, so the next
// run is posted against none, its whole allowance again.
func TestCreditLossFirstRunReversed(t *testing.T) {
	e, _, _ := postScene(t)
	first, second := e.lossRun(t, "2026-06-30"), e.lossRun(t, "2026-06-30")
	e.Must(200, "POST", "/v1/credit-loss-runs/"+first+":post", "", `"1"`)
	got, _ := e.Must(200, "POST", "/v1/credit-loss-runs/"+first+":reverse", reverseLoss, `"2"`)
	reversal, _ := got["reversal"].(map[string]any)
	is(t, "the first run's reversal entry", show(e.entryLines(t, reversal["journal_entry_id"])), "655000 -21417 - false; 129000 21417 - false; ")
	var inForce int
	pgtest.Scan(t, `SELECT count(*) FROM receivables.credit_loss_run WHERE tenant_id = $1 AND status = 'posted'`, []any{e.Tenant.ID}, &inForce)
	is(t, "runs in force", inForce, 0)
	report, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+second+"/report", "", "")
	fields(t, "the next run's report", report, map[string]any{"posted": false, "change": eur("214.17"), "company_code": "2000",
		"customer_count": float64(2), "base_amount": eur("303.33")})
	absent(t, "the next run's report", report, "previous_run_id", "previous_allowance")
	got, _ = e.Must(200, "POST", "/v1/credit-loss-runs/"+second+":post", "", `"1"`)
	posting, _ := got["posting"].(map[string]any)
	fields(t, "the next run's posting", posting, map[string]any{"change": eur("214.17"), "previous_allowance": eur("0.00")})
	absent(t, "the next run's posting", posting, "previous_run_id")
}
