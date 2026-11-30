package controlling_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Original budgets, and supplements and returns of a fiscal year's budget
// (T60o, ADR-0064 As built T60o).

// yearChangeBody is a supplement or return of the fiscal year's budget in
// EUR.
func yearChangeBody(kind string, year int, amount string) string {
	return fmt.Sprintf(`{"kind": %q, "fiscal_year": %d, "amount": {"amount": %q, "currency": "EUR"}}`, kind, year, amount)
}

// figuresLine is a budget's read as "original + supplements - returns =
// budget", and each fiscal year's likewise, "year: ...".
func figuresLine(t *testing.T, m map[string]any) []string {
	t.Helper()
	line := func(b map[string]any) string {
		amount := func(k string) any {
			a, ok := b[k].(map[string]any)
			if !ok {
				return "-"
			}
			return a["amount"]
		}
		return fmt.Sprintf("%v + %v - %v = %v", amount("original"), amount("supplements"), amount("returns"), amount("budget"))
	}
	out := []string{line(m)}
	if _, ok := m["annual_budgets"]; !ok {
		return out
	}
	for _, it := range apitest.List(t, m, "annual_budgets") {
		y := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v: %s", y["fiscal_year"], line(y)))
	}
	return out
}

// TestInternalOrderBudgetFigures: the budget's read shows the original,
// the supplements and the returns overall; a PATCH that changes the
// overall amount enters the original anew, one that leaves it does not.
func TestInternalOrderBudgetFigures(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	changes := "/v1/internal-orders/" + id + "/budget-changes"
	got, tag := p.Must(200, "GET", path, "", "")
	wantList(t, "a budget never set has no figures", figuresLine(t, got), []string{"- + - - - = -"})
	got, tag = p.Must(200, "PATCH", path, budgetBody("1000.00", "EUR"), tag)
	wantList(t, "the original entered", figuresLine(t, got), []string{"1000.00 + 0.00 - 0.00 = 1000.00"})
	_, tag = p.Must(201, "POST", changes, changeBody("supplement", "200.00", "EUR", ""), tag)
	_, tag = p.Must(201, "POST", changes, changeBody("return", "50.00", "EUR", ""), tag)
	got, tag = p.Must(200, "PATCH", path, `{"availability_control": {"refuse_percent": 100}}`, tag)
	wantList(t, "a patch of the control alone keeps the figures", figuresLine(t, got), []string{"1000.00 + 200.00 - 50.00 = 1150.00"})
	got, tag = p.Must(200, "PATCH", path, budgetBody("1150.00", "EUR"), tag)
	wantList(t, "a patch of the same amount keeps them", figuresLine(t, got), []string{"1000.00 + 200.00 - 50.00 = 1150.00"})
	got, tag = p.Must(200, "PATCH", path, budgetBody("1500.00", "EUR"), tag)
	wantList(t, "a patch of another amount enters the original anew", figuresLine(t, got), []string{"1500.00 + 0.00 - 0.00 = 1500.00"})
	_, tag = p.Must(201, "POST", changes, changeBody("supplement", "10.00", "EUR", ""), tag)
	got, _ = p.Must(200, "GET", path, "", "")
	wantList(t, "supplements count from it", figuresLine(t, got), []string{"1500.00 + 10.00 - 0.00 = 1510.00"})
	want(t, "the version read", tag, `"7"`)
}

// TestInternalOrderYearSupplementsAndReturns: a supplement or return of a
// fiscal year's budget moves the year's budget and the overall budget
// together; a return never takes the year below its actual costs nor the
// overall budget below the order's; a year's change needs annual budgets.
func TestInternalOrderYearSupplementsAndReturns(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	changes := "/v1/internal-orders/" + id + "/budget-changes"
	_, tag := p.Must(200, "PATCH", path, `{"budget": {"amount": "1000.00", "currency": "EUR"}, "availability_control": {"refuse_percent": 100}}`, `"0"`)
	p.Problem(409, "controlling.order_budget_annual_missing", "POST", changes, yearChangeBody("supplement", 2026, "1.00"), tag)
	_, tag = p.Must(200, "PATCH", path, annualBody("2026=400.00", "2027=600.00"), tag)
	p.charge(t, id, "2026-05-10", p.office, "400.00")
	refused := p.Problem(422, "ledger.internal_order_invalid", "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-11",
		"posting_date": "2026-05-11", "currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "50.00", "currency": "EUR"}, "internal_order_id": %q},
		{"account_id": %q, "amount": {"amount": "-50.00", "currency": "EUR"}}]}`, p.DE, p.office, id, p.bank), "")
	want(t, "a posting above the year's original", reason(t, refused), "lines[0].internal_order_id budget_exceeded")

	supplemented, tag := p.Must(201, "POST", changes, yearChangeBody("supplement", 2026, "50.00"), tag)
	want(t, "the year's supplement", changeLine(supplemented), "v3 supplement 1000.00 -> 1050.00 (50.00) <nil>/100 ")
	want(t, "its year", supplemented["fiscal_year"], any(float64(2026)))
	wantList(t, "the years after it", annualValues(supplemented), []string{"2026=450.00", "2027=600.00"})
	p.charge(t, id, "2026-05-11", p.office, "50.00")

	t.Run("refused returns", func(t *testing.T) {
		p := p.in(t)
		for name, c := range map[string]struct {
			year   int
			amount string
			detail string
		}{
			"below the year's actual": {2026, "0.01", "At most 0.00 EUR of fiscal year 2026's budget may be returned: the year's budget less the order's actual costs in that fiscal year."},
			"from a year without one": {2028, "0.01", "At most 0.00 EUR of fiscal year 2028's budget may be returned: the year's budget less the order's actual costs in that fiscal year."},
			"above the year's budget": {2027, "600.01", "At most 600.00 EUR of fiscal year 2027's budget may be returned: the year's budget less the order's actual costs in that fiscal year."},
		} {
			t.Run(name, func(t *testing.T) {
				m := p.in(t).Problem(409, "controlling.order_budget_return_too_large", "POST", changes, yearChangeBody("return", c.year, c.amount), tag)
				want(t, "what may be returned", m["detail"], any(c.detail))
			})
		}
		p.Problem(400, "request.invalid_body", "POST", changes, yearChangeBody("supplement", 1899, "1.00"), tag)
		p.Problem(400, "request.invalid_body", "POST", changes, yearChangeBody("supplement", 3000, "1.00"), tag)
	})

	returned, tag := p.Must(201, "POST", changes, yearChangeBody("return", 2027, "100.00"), tag)
	want(t, "the year's return", changeLine(returned), "v4 return 1050.00 -> 950.00 (-100.00) <nil>/100 ")
	_, tag = p.Must(201, "POST", changes, yearChangeBody("supplement", 2028, "25.00"), tag)
	_, tag = p.Must(201, "POST", changes, changeBody("supplement", "5.00", "EUR", ""), tag)
	got, tag := p.Must(200, "GET", path, "", "")
	wantList(t, "the figures overall and per year", figuresLine(t, got), []string{"1000.00 + 80.00 - 100.00 = 980.00",
		"2026: 400.00 + 50.00 - 0.00 = 450.00", "2027: 600.00 + 0.00 - 100.00 = 500.00", "2028: 0.00 + 25.00 - 0.00 = 25.00"})
	wantList(t, "the years against their actual", annualLines(t, got), []string{"2026 450.00 450.00 0.00 100.00% within false",
		"2027 500.00 0.00 500.00 0.00% within false", "2028 25.00 0.00 25.00 0.00% within false"})

	got, tag = p.Must(200, "PATCH", path, annualBody("2026=455.00", "2027=500.00", "2028=25.00"), tag)
	wantList(t, "a patch enters the original of a year it changes, the others keep theirs", figuresLine(t, got), []string{"1000.00 + 80.00 - 100.00 = 980.00",
		"2026: 455.00 + 0.00 - 0.00 = 455.00", "2027: 600.00 + 0.00 - 100.00 = 500.00", "2028: 0.00 + 25.00 - 0.00 = 25.00"})

	page, _ := p.Must(200, "GET", changes+"?page_size=4", "", "")
	var history []string
	for _, it := range apitest.List(t, page, "items") {
		c := it.(map[string]any)
		year, ok := c["fiscal_year"]
		if !ok {
			year = "-"
		}
		history = append(history, fmt.Sprintf("v%v %v %v", c["version"], c["kind"], year))
	}
	wantList(t, "the history names each change's kind and year", history, []string{"v7 original -", "v6 supplement -", "v5 supplement 2028", "v4 return 2027"})
	var years []string
	for _, ev := range p.events(t, "internal_order_budget_changed") {
		if y, ok := ev["fiscal_year"]; ok {
			years = append(years, fmt.Sprintf("v%v %v %v", ev["version"], ev["kind"], y))
		}
	}
	wantList(t, "the events name the year", years, []string{"v3 supplement 2026", "v4 return 2027", "v5 supplement 2028"})
	var audited string
	pgtest.Scan(t, `SELECT string_agg((detail->>'kind') || ' ' || coalesce(detail->>'fiscal_year', '-'), '; ' ORDER BY seq) FROM audit.audit_event
		WHERE tenant_id = $1 AND action LIKE 'controlling.internal_order.%_budget' AND object_id = $2`, []any{p.Tenant.ID, id}, &audited)
	want(t, "the audit names the kind and year", audited, "original -; original -; supplement 2026; return 2027; supplement 2028; supplement -; original -")
	want(t, "the version read", tag, `"7"`)
}

// TestInternalOrderYearReturnHeldOverall: a year's return that the year
// could give is refused when it would take the overall budget below the
// order's actual costs over every year.
func TestInternalOrderYearReturnHeldOverall(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	_, tag := p.Must(200, "PATCH", path, `{"budget": {"amount": "1000.00", "currency": "EUR"}, "annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "500.00", "currency": "EUR"}}]}`, `"0"`)
	entry, _ := p.charge(t, id, "2026-05-10", p.office, "1.00")
	p.copyTo2025(t, entry["id"], 90_000) // 900.00 in fiscal year 2025, which has no budget
	m := p.Problem(409, "controlling.order_budget_return_too_large", "POST", "/v1/internal-orders/"+id+"/budget-changes", yearChangeBody("return", 2026, "200.00"), tag)
	want(t, "the overall holds it", m["detail"], any("At most 99.00 EUR of the budget may be returned: the budget less the order's actual costs."))
}

// TestInternalOrderYearSupplementMostYears: a year's supplement gives a
// year its first budget only while the budget holds fewer than the most
// years a version may.
func TestInternalOrderYearSupplementMostYears(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	years := make([]string, 20)
	for i := range years {
		years[i] = fmt.Sprintf("%d=1.00", 2000+i)
	}
	_, tag := p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", budgetBody("100.00", "EUR"), `"0"`)
	_, tag = p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", annualBody(years...), tag)
	m := p.Problem(422, "controlling.order_budget_invalid", "POST", "/v1/internal-orders/"+id+"/budget-changes", yearChangeBody("supplement", 2030, "1.00"), tag)
	want(t, "field error", reason(t, m), "fiscal_year invalid")
	p.Must(201, "POST", "/v1/internal-orders/"+id+"/budget-changes", yearChangeBody("supplement", 2019, "1.00"), tag)
}

// TestInternalOrderBudgetFiguresFromHistory: a PATCH's change kept before
// T60o (kind set) counts as an original one, and a budget whose history
// starts after its first version has the budget it held then as its
// original.
func TestInternalOrderBudgetFiguresFromHistory(t *testing.T) {
	p := setup(t)
	for name, c := range map[string]struct {
		code, rows string
		want       string
	}{
		"set changes": {"OLD-1", `(1, 'set', NULL, 100000), (2, 'supplement', 100000, 120000), (3, 'set', 120000, 120000), (4, 'return', 120000, 110000)`,
			"1000.00 + 200.00 - 100.00 = 1100.00"},
		"a set change that enters the original anew": {"OLD-2", `(1, 'set', NULL, 100000), (2, 'supplement', 100000, 120000), (3, 'set', 120000, 110000)`,
			"1100.00 + 0.00 - 0.00 = 1100.00"},
		"a history that starts later": {"OLD-3", `(3, 'supplement', 90000, 110000)`, "900.00 + 200.00 - 0.00 = 1100.00"},
	} {
		t.Run(name, func(t *testing.T) {
			id := p.releasedOrder(t, c.code)
			pgtest.Exec(t, `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after, created_by)
				SELECT $1, gen_random_uuid(), $2, v, k, b, a, $3 FROM (VALUES `+c.rows+`) AS r(v, k, b, a)`, p.Tenant.ID, id, p.Tenant.Human.ID)
			pgtest.Exec(t, `INSERT INTO controlling.order_budget (tenant_id, internal_order_id, amount, version, created_by, updated_by)
				SELECT $1, $2, budget_after, budget_version, $3, $3 FROM controlling.order_budget_change WHERE internal_order_id = $2
				ORDER BY budget_version DESC LIMIT 1`, p.Tenant.ID, id, p.Tenant.Human.ID)
			got, _ := p.Must(200, "GET", "/v1/internal-orders/"+id+"/budget", "", "")
			wantList(t, "the figures", figuresLine(t, got), []string{c.want})
		})
	}
}

// TestInternalOrderBudgetFiguresBeyondAnAmount: a supplement or return
// after which the supplements or returns would add up beyond an amount is
// refused, overall and a year's, so the read can always replay the
// history; one the previous version wrote during a rolling release is an
// error of the read, never a wrong figure.
func TestInternalOrderBudgetFiguresBeyondAnAmount(t *testing.T) {
	p := setup(t)
	most := "92233720368547758.07"
	for name, c := range map[string]struct {
		code, patch string
		year        int
	}{
		"overall":  {"MOST-1", budgetBody(most, "EUR"), 0},
		"a year's": {"MOST-2", fmt.Sprintf(`{"budget": {"amount": %q, "currency": "EUR"}, "annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": %q, "currency": "EUR"}}]}`, most, most), 2026},
	} {
		t.Run(name, func(t *testing.T) {
			id := p.releasedOrder(t, c.code)
			changes := "/v1/internal-orders/" + id + "/budget-changes"
			body := func(kind string) string {
				if c.year == 0 {
					return changeBody(kind, most, "EUR", "")
				}
				return yearChangeBody(kind, c.year, most)
			}
			_, tag := p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", c.patch, `"0"`)
			_, tag = p.Must(201, "POST", changes, body("return"), tag)
			_, tag = p.Must(201, "POST", changes, body("supplement"), tag)
			m := p.Problem(422, "controlling.order_budget_invalid", "POST", changes, body("return"), tag)
			want(t, "field error", reason(t, m), "amount.amount invalid")
			got, _ := p.Must(200, "GET", "/v1/internal-orders/"+id+"/budget", "", "")
			want(t, "the figures still read", figuresLine(t, got)[0], "92233720368547758.07 + 92233720368547758.07 - 92233720368547758.07 = 92233720368547758.07")
		})
	}

	t.Run("a history the previous version wrote", func(t *testing.T) {
		id := p.releasedOrder(t, "MOST-3")
		pgtest.Exec(t, `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after, created_by)
			SELECT $1, gen_random_uuid(), $2, v, k, b, a, $3 FROM (VALUES (1, 'set', NULL, 9223372036854775807), (2, 'return', 9223372036854775807, 0),
				(3, 'supplement', 0, 9223372036854775807), (4, 'return', 9223372036854775807, 0)) AS r(v, k, b, a)`, p.Tenant.ID, id, p.Tenant.Human.ID)
		pgtest.Exec(t, `INSERT INTO controlling.order_budget (tenant_id, internal_order_id, amount, version, created_by, updated_by) VALUES ($1, $2, 0, 4, $3, $3)`,
			p.Tenant.ID, id, p.Tenant.Human.ID)
		p.Problem(500, "platform.internal", "GET", "/v1/internal-orders/"+id+"/budget", "", "")
	})
}
