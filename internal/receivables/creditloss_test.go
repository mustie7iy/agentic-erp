package receivables_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// The allowance for expected credit losses (V020; ADR-0063 As built
// V020): the provision matrix, the rates proposed from write-offs and the
// runs.

// matrix is the JSON of company 2000's matrix with the default rates and
// the groups' JSON.
func (e env) matrix(rates string, groups ...string) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "aging_days": [30, 60, 90], "rates": [%s], "groups": [%s]}`, e.DE, rates, strings.Join(groups, ", "))
}

// lossGroup is the JSON of a group of the customers.
func lossGroup(code, rates string, customers ...uuid.UUID) string {
	ids := make([]string, len(customers))
	for i, c := range customers {
		ids[i] = `"` + c.String() + `"`
	}
	return fmt.Sprintf(`{"code": %q, "name": "Group %s", "rates": [%s], "customer_ids": [%s]}`, code, code, rates, strings.Join(ids, ", "))
}

const (
	defaultRates = `"0.5", "1", "5", "20", "50"`
	riskRates    = `"1", "2", "10", "40", "100"`
)

// rateList shows a matrix's or a group's rates as "bucket[from-to] rate; …".
func rateList(t *testing.T, of map[string]any) string {
	t.Helper()
	raw, _ := of["rates"].([]any)
	var b strings.Builder
	for _, r := range raw {
		m, _ := r.(map[string]any)
		fmt.Fprintf(&b, "%v[%v-%v] %v; ", m["bucket"], m["days_from"], m["days_to"], m["rate_percent"])
	}
	return b.String()
}

// TestCreditLossMatrix: a company's matrix is set up once with its rates
// in three places, read back with its buckets named and its groups'
// customers by number and name, and changed at the version read, one
// version up; the audit record and CreditLossMatrixChanged go with each.
func TestCreditLossMatrix(t *testing.T) {
	e := setup(t)
	risky := e.partner(t, "BP70000009", "Shaky Ventures", "active", "customer")
	shakier := e.partner(t, "BP70000008", "Shakier Holdings", "active", "customer")
	got, tag := e.Must(201, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates, lossGroup("RISK", riskRates, risky, shakier)), "")
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	want := "not_due[<nil>-<nil>] 0.500; overdue[1-30] 1.000; overdue[31-60] 5.000; overdue[61-90] 20.000; overdue[91-<nil>] 50.000; "
	if r := rateList(t, got); r != want {
		t.Errorf("rates: got %s, want %s", r, want)
	}
	groups, _ := got["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups: got %d, want 1", len(groups))
	}
	g, _ := groups[0].(map[string]any)
	var members []string
	for _, raw := range g["customers"].([]any) {
		c, _ := raw.(map[string]any)
		members = append(members, fmt.Sprintf("%v %v", c["customer_number"], c["customer_name"]))
	}
	if got := strings.Join(members, ", "); got != "BP70000008 Shakier Holdings, BP70000009 Shaky Ventures" {
		t.Errorf("group's customers: got %s, want both by number and name in number order", got)
	}
	fields(t, "matrix", got, map[string]any{"company_code": "2000", "version": float64(1)})
	e.Must(409, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates), "")
	read, tag := e.Must(200, "GET", "/v1/credit-loss-matrices/"+e.DE.String(), "", "")
	same(t, "rates read back", rateList(t, read), want)
	same(t, "ETag read back", tag, `"1"`)
	e.Must(412, "PATCH", "/v1/credit-loss-matrices/"+e.DE.String(), `{"rates": ["0", "0", "0", "0", "0"]}`, `"2"`)
	changed, tag := e.Must(200, "PATCH", "/v1/credit-loss-matrices/"+e.DE.String(), `{"aging_days": [30], "rates": ["0.25", "2.5", "75"], "groups": []}`, `"1"`)
	same(t, "changed rates", rateList(t, changed), "not_due[<nil>-<nil>] 0.250; overdue[1-30] 2.500; overdue[31-<nil>] 75.000; ")
	same(t, "changed ETag", tag, `"2"`)
	if groups, _ := changed["groups"].([]any); len(groups) != 0 {
		t.Errorf("groups after the change: got %d, want none", len(groups))
	}
	payload := e.outboxEvents(t, e.DE.String(), "credit_loss_matrix_changed")
	if len(payload) != 2 {
		t.Fatalf("CreditLossMatrixChanged events: got %d, want 2", len(payload))
	}
	same(t, "the first event's groups", fmt.Sprint(payload[0]["groups"]), "[map[code:RISK customer_count:2 rates:[1.000 2.000 10.000 40.000 100.000]]]")
	same(t, "the second event's rates", fmt.Sprint(payload[1]["rates"]), "[0.250 2.500 75.000]")
	var audits int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action LIKE 'receivables.credit_loss_matrix.%'`,
		[]any{e.Tenant.ID, e.DE}, &audits)
	if audits != 2 {
		t.Errorf("audit records: got %d, want 2", audits)
	}
	e.Must(404, "GET", "/v1/credit-loss-matrices/"+uuid.NewString(), "", "")
	t.Run("a company the caller may not act in", func(t *testing.T) {
		e.As(e.Reader(t, "A person of company 1000", e.US)).In(t).Problem(404, "request.not_found", "GET", "/v1/credit-loss-matrices/"+e.DE.String(), "", "")
	})
}

// outboxEvents are the events of the aggregate in the order written.
func (e env) outboxEvents(t *testing.T, id, event string) []map[string]any {
	t.Helper()
	var out []map[string]any
	pgtest.Scan(t, `SELECT coalesce(json_agg(payload ORDER BY occurred_at, id), '[]') FROM receivables.outbox WHERE tenant_id = $1 AND aggregate_id = $2
		AND event_type = $3`, []any{e.Tenant.ID, id, "com.example.erp.receivables." + event + ".v1"}, &out)
	return out
}

// TestCreditLossMatrixRefusals: what a matrix may not be, each refusal
// naming its field.
func TestCreditLossMatrixRefusals(t *testing.T) {
	e := setup(t)
	risky := e.partner(t, "BP70000009", "Shaky Ventures", "active", "customer")
	for _, c := range []struct {
		name, body, code, field string
	}{
		{"days that do not ascend", strings.Replace(e.matrix(defaultRates), "[30, 60, 90]", "[30, 30, 90]", 1), "receivables.invalid_aging_days", "aging_days"},
		{"a rate too few", e.matrix(`"1", "2", "3", "4"`), "receivables.invalid_loss_rate", "rates"},
		{"a rate above 100", e.matrix(`"1", "2", "3", "4", "100.001"`), "receivables.invalid_loss_rate", "rates[4]"},
		{"a group's rate too few", e.matrix(defaultRates, lossGroup("RISK", `"1", "2"`, risky)), "receivables.invalid_loss_rate", "groups[0].rates"},
		{"a group twice", e.matrix(defaultRates, lossGroup("RISK", riskRates, risky), lossGroup("RISK", riskRates, e.customer)),
			"receivables.duplicate_loss_group", "groups[1].code"},
		{"a customer in two groups", e.matrix(defaultRates, lossGroup("RISK", riskRates, risky), lossGroup("GOV", riskRates, e.customer, risky)),
			"receivables.duplicate_loss_group", "groups[1].customer_ids[1]"},
		{"an unknown customer", e.matrix(defaultRates, lossGroup("RISK", riskRates, uuid.New())), "request.reference_not_found", "groups[0].customer_ids[0]"},
		{"a company the caller may not act in", strings.Replace(e.matrix(defaultRates), e.DE.String(), uuid.NewString(), 1), "request.reference_not_found",
			"legal_entity_id"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := e.Must(422, "POST", "/v1/credit-loss-matrices", c.body, "")
			same(t, "code", got["code"], any(c.code))
			same(t, "field", field(got), any(c.field))
		})
	}
	t.Run("the default buckets", func(t *testing.T) {
		got, _ := e.Must(201, "POST", "/v1/credit-loss-matrices", fmt.Sprintf(`{"legal_entity_id": %q, "rates": [%s]}`, e.DE, defaultRates), "")
		if fmt.Sprint(got["aging_days"]) != "[30 60 90]" {
			t.Errorf("aging_days: got %v, want [30 60 90]", got["aging_days"])
		}
	})
	t.Run("a change leaving the rates to other buckets", func(t *testing.T) {
		got, _ := e.Must(422, "PATCH", "/v1/credit-loss-matrices/"+e.DE.String(), `{"aging_days": [30]}`, `"1"`)
		same(t, "code", got["code"], any("receivables.invalid_loss_rate"))
		same(t, "field", field(got), any("rates"))
	})
}

// runScene is company 2000 with Northwind's invoices of 100.00 dated 10
// March (NT30: 82 days overdue on 30 June, the bucket of 61 to 90 days)
// and 33.33 dated 20 June (not due), and a credit memo of 30.00; Shaky
// Ventures, in group RISK, with an invoice of 200.00 dated 2 January (149
// days overdue, past the last bucket); and the matrix of defaultRates
// with RISK on riskRates. It returns Shaky Ventures.
func runScene(t *testing.T) (env, uuid.UUID) {
	t.Helper()
	e := setup(t)
	risky := e.partner(t, "BP70000009", "Shaky Ventures", "active", "customer")
	e.companyData(t, risky, "NT30")
	old := e.post(t, e.entered(t, e.invoice(e.customer, "2026-03-10", e.item("100.00", ""))), "2026-03-10")
	e.post(t, e.entered(t, e.invoice(e.customer, "2026-06-20", e.item("33.33", ""))), "2026-06-20")
	e.post(t, e.entered(t, e.memo(e.customer, old["id"].(string), "2026-06-25", e.item("30.00", ""))), "2026-06-25")
	e.post(t, e.entered(t, e.invoice(risky, "2026-01-02", e.item("200.00", ""))), "2026-01-02")
	e.Must(201, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates, lossGroup("RISK", riskRates, risky)), "")
	return e, risky
}

// moneyOf is an amount's "amount currency".
func moneyOf(v any) string {
	m, _ := v.(map[string]any)
	return fmt.Sprintf("%v %v", m["amount"], m["currency"])
}

// TestCreditLossRun (V020 acceptance, slice 1): a run on 30 June puts
// each customer's debit items in the buckets of their days past due, sets
// Northwind's credit memo against its oldest bucket, takes Shaky
// Ventures' rates from its group, rounds each line half away from zero
// and adds the lines up to the run's totals; it keeps the matrix version
// it used when the matrix changes; nothing is posted.
func TestCreditLossRun(t *testing.T) {
	e, _ := runScene(t)
	run, tag := e.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\"", tag)
	}
	// Northwind: 33.33 not due at 0.5% is 0.16665, 0.17; 100.00 less the
	// memo's 30.00 at 20% is 14.00. Shaky Ventures: 200.00 at 100%.
	fields(t, "run", run, map[string]any{"status": "computed", "matrix_version": float64(1), "customer_count": float64(2), "item_count": float64(3),
		"open_amount": eur("333.33"), "credit_applied": eur("30.00"), "base_amount": eur("303.33"), "allowance": eur("214.17"), "company_code": "2000"})
	var b strings.Builder
	for _, raw := range run["buckets"].([]any) {
		m, _ := raw.(map[string]any)
		fmt.Fprintf(&b, "%v %v %s; ", m["bucket"], m["item_count"], moneyOf(m["allowance"]))
	}
	if want := "not_due 1 0.17 EUR; overdue 0 0.00 EUR; overdue 0 0.00 EUR; overdue 1 14.00 EUR; overdue 1 200.00 EUR; "; b.String() != want {
		t.Errorf("buckets: got %s, want %s", b.String(), want)
	}
	id := run["id"].(string)
	page, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+id+"/customers?page_size=1", "", "")
	rows := items(t, page)
	if len(rows) != 1 {
		t.Fatalf("first page: got %d customers, want 1", len(rows))
	}
	if page["next_page_token"] == nil {
		t.Fatal("first page: got no next page token, want one")
	}
	next, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+id+"/customers?page_size=1&page_token="+page["next_page_token"].(string), "", "")
	all := slices.Concat(rows, items(t, next))
	same(t, "second page's token", next["next_page_token"], nil)
	if len(all) != 2 {
		t.Fatalf("customers over both pages: got %d, want 2", len(all))
	}
	lines := map[string]string{}
	for _, c := range all {
		var l strings.Builder
		for _, raw := range c["lines"].([]any) {
			m, _ := raw.(map[string]any)
			fmt.Fprintf(&l, "%v/%v %s-%s=%s at %v: %s; ", m["bucket"], m["days_from"], moneyOf(m["open_amount"]), moneyOf(m["credit_applied"]),
				moneyOf(m["base_amount"]), m["rate_percent"], moneyOf(m["allowance"]))
		}
		lines[fmt.Sprintf("%v %v %v", c["customer_number"], c["group_code"], moneyOf(c["allowance"]))] = l.String()
	}
	want := map[string]string{
		"BP70000001 <nil> 14.17 EUR": "not_due/<nil> 33.33 EUR-0.00 EUR=33.33 EUR at 0.500: 0.17 EUR; overdue/61 100.00 EUR-30.00 EUR=70.00 EUR at 20.000: 14.00 EUR; ",
		"BP70000009 RISK 200.00 EUR": "overdue/91 200.00 EUR-0.00 EUR=200.00 EUR at 100.000: 200.00 EUR; ",
	}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Errorf("customers: got %v, want %v", lines, want)
	}
	// The matrix changes; the run keeps what it used, a new run uses it.
	e.Must(200, "PATCH", "/v1/credit-loss-matrices/"+e.DE.String(), `{"groups": []}`, `"1"`)
	again, _ := e.Must(200, "GET", "/v1/credit-loss-runs/"+id, "", "")
	fields(t, "the run after the change", again, map[string]any{"matrix_version": float64(1), "allowance": eur("214.17")})
	later, _ := e.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	fields(t, "a run on the changed matrix", later, map[string]any{"matrix_version": float64(2), "allowance": eur("114.17")}) // 200.00 at 50%
	list, _ := e.Must(200, "GET", "/v1/credit-loss-runs?page_size=1&legal_entity_id="+e.DE.String(), "", "")
	rest, _ := e.Must(200, "GET", "/v1/credit-loss-runs?page_size=1&legal_entity_id="+e.DE.String()+"&page_token="+list["next_page_token"].(string), "", "")
	same(t, "runs over two pages", len(items(t, list))+len(items(t, rest)), 2)
	same(t, "the last page's token", rest["next_page_token"], nil)
	onePage, _ := e.Must(200, "GET", "/v1/credit-loss-runs", "", "")
	var codes []string
	for _, r := range items(t, onePage) {
		codes = append(codes, fmt.Sprint(r["company_code"]))
	}
	same(t, "the runs' companies on one page", strings.Join(codes, " "), "2000 2000")
	t.Run("a company the caller may not act in", func(t *testing.T) {
		reader := e.As(e.Reader(t, "A person of company 1000", e.US))
		reader.In(t).Problem(404, "request.not_found", "GET", "/v1/credit-loss-runs/"+id, "", "")
		page, _ := reader.In(t).Must(200, "GET", "/v1/credit-loss-runs", "", "")
		if got := items(t, page); len(got) != 0 {
			t.Errorf("runs listed: got %d, want none", len(got))
		}
	})
	payload := e.outboxPayload(t, id, "credit_loss_run_changed")
	fields(t, "CreditLossRunChanged", payload, map[string]any{"status": "computed", "status_before": nil, "allowance": eur("214.17"),
		"customer_count": float64(2), "key_date": "2026-06-30"})
	var entries int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.journal_entry WHERE tenant_id = $1 AND legal_entity_id = $2 AND posting_date = '2026-06-30'`,
		[]any{e.Tenant.ID, e.DE}, &entries)
	if entries != 0 {
		t.Errorf("entries posted: got %d, want none", entries)
	}
}

// TestCreditLossRunRefusals: a company without a matrix, a key date
// outside the contract's years, and another company's run.
func TestCreditLossRunRefusals(t *testing.T) {
	e := setup(t)
	got, _ := e.Must(422, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	if got["code"] != "receivables.no_credit_loss_matrix" {
		t.Errorf("without a matrix: got %v, want receivables.no_credit_loss_matrix", got["code"])
	}
	e.Must(201, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates), "")
	got, _ = e.Must(422, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "3000-01-01"}`, e.DE), "")
	same(t, "year 3000's code", got["code"], any("receivables.key_date_out_of_range"))
	same(t, "year 3000's field", field(got), any("key_date"))
	empty, _ := e.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	fields(t, "a run of nothing", empty, map[string]any{"customer_count": float64(0), "allowance": eur("0.00")})
	e.Must(404, "GET", "/v1/credit-loss-runs/"+uuid.NewString(), "", "")
	e.Must(404, "GET", "/v1/credit-loss-runs/"+uuid.NewString()+"/customers", "", "")
	page, _ := e.Must(400, "GET", "/v1/credit-loss-runs/"+empty["id"].(string)+"/customers?page_token=nonsense", "", "")
	if page["code"] != "request.invalid_page_token" {
		t.Errorf("a foreign page token: got %v", page["code"])
	}
}

// lossEnv is discountEnv for company 6000 (USD), whose dispute cases are
// written off to 680000.
func lossEnv(t *testing.T) discountEnv {
	t.Helper()
	return newDiscountEnv(t, fixture.Company{Code: "6000", Name: "Lakeside Supplies", Country: "DE", Currency: "USD"}, nil)
}

// TestCreditLossRateProposal (V020 acceptance, slice 1): the items open
// on 31 March fall in the buckets of their days past due that day, and a
// bucket's rate is what write-offs after it, up to the end of the
// observation, wrote off of them; an item written off whole by the cohort
// date was lost before it and is not in it, a write-off after the
// observation does not count, and a bucket that held nothing proposes
// none.
func TestCreditLossRateProposal(t *testing.T) {
	e := lossEnv(t)
	// SK14 is 30 days net: dated 5 January, due 4 February, 55 days past
	// due on 31 March (31 to 60); dated 20 March, not due.
	old := e.invoiced(t, "2026-01-05", e.item("100.00", "", ""))
	earlier := e.invoiced(t, "2026-01-05", e.item("50.00", "", ""))
	recent := e.invoiced(t, "2026-03-20", e.item("200.00", "", ""))
	e.writtenOff(t, earlier, "50.00", "2026-03-15") // before the cohort date: not in it
	e.writtenOff(t, old, "60.00", "2026-04-15")
	e.writtenOff(t, recent, "10.00", "2026-05-10") // after the observation
	got, _ := e.Must(200, "GET", "/v1/credit-loss-rate-proposal?legal_entity_id="+e.le.String()+"&cohort_date=2026-03-31&observed_until=2026-04-30", "", "")
	rows := got["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows: got %d, want 1", len(rows))
	}
	row, _ := rows[0].(map[string]any)
	var b strings.Builder
	for _, raw := range row["buckets"].([]any) {
		m, _ := raw.(map[string]any)
		fmt.Fprintf(&b, "%v/%v %v %s %s %v; ", m["bucket"], m["days_from"], m["item_count"], moneyOf(m["open_amount"]), moneyOf(m["written_off_amount"]),
			m["proposed_rate_percent"])
	}
	want := "not_due/<nil> 1 200.00 USD 0.00 USD 0.000; overdue/1 0 0.00 USD 0.00 USD <nil>; overdue/31 1 100.00 USD 60.00 USD 60.000; " +
		"overdue/61 0 0.00 USD 0.00 USD <nil>; overdue/91 0 0.00 USD 0.00 USD <nil>; "
	if b.String() != want {
		t.Errorf("buckets: got %s, want %s", b.String(), want)
	}
	fields(t, "proposal", got, map[string]any{"cohort_date": "2026-03-31", "observed_until": "2026-04-30", "currency": "USD", "company_code": "6000"})
	same(t, "matrix version without a matrix", got["matrix_version"], nil)
	same(t, "customers without a matrix", row["customer_count"], any(float64(1)))
	// With a matrix grouping the customer: its row is the group's, with the
	// group's rates now beside the proposal.
	e.Must(201, "POST", "/v1/credit-loss-matrices", fmt.Sprintf(`{"legal_entity_id": %q, "aging_days": [60], "rates": ["1", "2", "3"], "groups": [%s]}`,
		e.le, lossGroup("RETAIL", `"0.5", "4", "9"`, e.customer)), "")
	grouped, _ := e.Must(200, "GET", "/v1/credit-loss-rate-proposal?legal_entity_id="+e.le.String()+"&cohort_date=2026-03-31&observed_until=2026-04-30", "", "")
	rows = grouped["rows"].([]any)
	retail, _ := rows[1].(map[string]any)
	first := retail["buckets"].([]any)[1].(map[string]any)
	same(t, "the group's row", retail["group_code"], any("RETAIL"))
	same(t, "the group's proposed rate", first["proposed_rate_percent"], any("60.000"))
	same(t, "the group's current rate", first["current_rate_percent"], any("4.000"))
	for _, c := range []struct{ query, code, field string }{
		{"&cohort_date=3000-01-01", "receivables.key_date_out_of_range", "cohort_date"},
		{"&cohort_date=2026-03-31&observed_until=2026-03-31", "receivables.invalid_observation", "observed_until"},
	} {
		bad, _ := e.Must(422, "GET", "/v1/credit-loss-rate-proposal?legal_entity_id="+e.le.String()+c.query, "", "")
		same(t, c.query+" code", bad["code"], any(c.code))
		same(t, c.query+" field", field(bad), any(c.field))
	}
}

// TestCreditLossProposalToday: without observed_until the company's today
// ends the observation.
func TestCreditLossProposalToday(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	h.Now = func() time.Time { return date(t, "2026-07-01") }
	err := e.inRequest(t, func(ctx context.Context) error {
		got, err := h.GetCreditLossRateProposal(ctx, gen.GetCreditLossRateProposalParams{LegalEntityID: e.DE, CohortDate: date(t, "2026-03-31")})
		if p, ok := got.(*gen.CreditLossRateProposal); ok && !p.ObservedUntil.Equal(date(t, "2026-07-01")) {
			t.Errorf("observed until: got %v, want 2026-07-01", p.ObservedUntil)
		}
		return err
	})
	if err != nil {
		t.Errorf("got %v, want the proposal", err)
	}
	h.Now = func() time.Time { return date(t, "2026-03-31") }
	err = e.inRequest(t, func(ctx context.Context) error {
		_, err := h.GetCreditLossRateProposal(ctx, gen.GetCreditLossRateProposalParams{LegalEntityID: e.DE, CohortDate: date(t, "2026-03-31")})
		return err
	})
	if p := problem.From(err); p.Code != "receivables.invalid_observation" {
		t.Errorf("a cohort date of today: got %v, want receivables.invalid_observation", err)
	}
}

// TestCreditLossDatabaseFailures calls every handler of the allowance
// outside a unit of work and with each of its database statements
// failing in turn.
func TestCreditLossDatabaseFailures(t *testing.T) {
	e, risky := runScene(t)
	h := endpoints(t)
	run, _ := e.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	id := uuid.MustParse(run["id"].(string))
	other := setup(t) // a tenant of its own whose matrix is set up anew
	group := []gen.CreditLossGroupInput{{Code: "RISK", Name: "Risky", Rates: []string{"1", "2", "3", "4", "5"}, CustomerIds: []uuid.UUID{risky}}}
	calls := map[string]func(ctx context.Context) error{
		"get the matrix": func(ctx context.Context) error {
			_, err := h.GetCreditLossMatrix(ctx, gen.GetCreditLossMatrixParams{LegalEntityID: e.DE})
			return err
		},
		"change the matrix": func(ctx context.Context) error {
			_, err := h.UpdateCreditLossMatrix(ctx, &gen.CreditLossMatrixUpdate{Rates: []string{"1", "2", "3", "4", "5"}, Groups: group},
				gen.UpdateCreditLossMatrixParams{LegalEntityID: e.DE, IfMatch: `"1"`})
			return err
		},
		"propose": func(ctx context.Context) error {
			_, err := h.GetCreditLossRateProposal(ctx, gen.GetCreditLossRateProposalParams{LegalEntityID: e.DE, CohortDate: date(t, "2026-03-31"),
				ObservedUntil: gen.NewOptDate(date(t, "2026-06-30"))})
			return err
		},
		"compute a run": func(ctx context.Context) error {
			_, err := h.CreateCreditLossRun(ctx, &gen.CreditLossRunCreate{LegalEntityID: e.DE, KeyDate: date(t, "2026-06-30")}, gen.CreateCreditLossRunParams{})
			return err
		},
		"get a run": func(ctx context.Context) error {
			_, err := h.GetCreditLossRun(ctx, gen.GetCreditLossRunParams{ID: id})
			return err
		},
		"list runs": func(ctx context.Context) error {
			_, err := h.ListCreditLossRuns(ctx, gen.ListCreditLossRunsParams{LegalEntityID: gen.NewOptUUID(e.DE)})
			return err
		},
		"list a run's customers": func(ctx context.Context) error {
			_, err := h.ListCreditLossRunCustomers(ctx, gen.ListCreditLossRunCustomersParams{ID: id})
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
	t.Run("set up a matrix", func(t *testing.T) {
		call := func(ctx context.Context) error {
			_, err := h.CreateCreditLossMatrix(ctx, &gen.CreditLossMatrixCreate{LegalEntityID: other.DE, Rates: []string{"1", "2", "3", "4", "5"},
				Groups: []gen.CreditLossGroupInput{{Code: "OWN", Name: "Own", Rates: []string{"1", "2", "3", "4", "5"}, CustomerIds: []uuid.UUID{other.customer}}}},
				gen.CreateCreditLossMatrixParams{})
			return err
		}
		if err := call(context.Background()); err == nil {
			t.Error("outside a unit of work: got nil error, want an error")
		}
		apitest.EveryFailure(t, other.Tenant, other.Tenant.Human, "set up a matrix", call)
	})
	t.Run("list page size", func(t *testing.T) {
		err := e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ListCreditLossRunCustomers(ctx, gen.ListCreditLossRunCustomersParams{ID: id, PageSize: gen.NewOptInt32(0)})
			return err
		})
		if p := problem.From(err); p.Code != "request.invalid_page_size" {
			t.Errorf("got %v, want request.invalid_page_size", p)
		}
		err = e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ListCreditLossRuns(ctx, gen.ListCreditLossRunsParams{PageSize: gen.NewOptInt32(0)})
			return err
		})
		if p := problem.From(err); p.Code != "request.invalid_page_size" {
			t.Errorf("runs: got %v, want request.invalid_page_size", p)
		}
	})
}

// rangeItems is a ledger whose customer items add up out of range: what no
// ledger holds, which the run and the proposal still refuse.
type rangeItems struct {
	receivables.OpenItems
	customer uuid.UUID
}

func (h rangeItems) ReceivableOn(context.Context, uuid.UUID, []uuid.UUID, time.Time) ([]ledger.ReceivableItem, error) {
	return []ledger.ReceivableItem{{PartnerID: h.customer, AmountLC: math.MaxInt64}, {PartnerID: h.customer, AmountLC: 1}}, nil
}

// TestCreditLossThroughThePort: what only a port could answer: items out
// of range refuse the run and the proposal (422
// receivables.amount_too_large); a configuration that cannot be read
// gives no today to end the observation; a run's customers are read only in a unit
// of work.
func TestCreditLossThroughThePort(t *testing.T) {
	e := setup(t)
	e.Must(201, "POST", "/v1/credit-loss-matrices", e.matrix(defaultRates), "")
	h := endpoints(t)
	h.OpenItems = rangeItems{customer: e.customer}
	for name, call := range map[string]func(ctx context.Context) error{
		"a run": func(ctx context.Context) error {
			_, err := h.CreateCreditLossRun(ctx, &gen.CreditLossRunCreate{LegalEntityID: e.DE, KeyDate: date(t, "2026-06-30")}, gen.CreateCreditLossRunParams{})
			return err
		},
		"a proposal": func(ctx context.Context) error {
			_, err := h.GetCreditLossRateProposal(ctx, gen.GetCreditLossRateProposalParams{LegalEntityID: e.DE, CohortDate: date(t, "2026-03-31"),
				ObservedUntil: gen.NewOptDate(date(t, "2026-06-30"))})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if p := problem.From(e.inRequest(t, call)); p.Code != "receivables.amount_too_large" {
				t.Errorf("got %v, want receivables.amount_too_large", p)
			}
		})
	}
	t.Run("a configuration that cannot be read", func(t *testing.T) {
		h := endpoints(t)
		h.Settings = unreadable{}
		err := e.inRequest(t, func(ctx context.Context) error {
			_, err := h.GetCreditLossRateProposal(ctx, gen.GetCreditLossRateProposalParams{LegalEntityID: e.DE, CohortDate: date(t, "2026-03-31")})
			return err
		})
		var p *problem.Problem
		if err == nil || errors.As(err, &p) {
			t.Errorf("got %v, want an error that is no refusal", err)
		}
	})
	t.Run("a run's customers outside a unit of work", func(t *testing.T) {
		if _, err := endpoints(t).LossRunCustomers(context.Background(), receivables.LossRun{}, 0, false, nil); err == nil {
			t.Error("got nil error, want an error")
		}
	})
}

// unreadable is a configuration that fails to read.
type unreadable struct{}

func (unreadable) Document(context.Context) (*config.Config, int32, error) {
	return nil, 0, errors.New("configuration unreadable")
}

// same reports a value that is not the one wanted.
func same[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}
