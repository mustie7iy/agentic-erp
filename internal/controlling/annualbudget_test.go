package controlling_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Annual budgets of an internal order (T60m, ADR-0064 As built T60m).

// annualBody is a patch giving the order these annual budgets in EUR,
// each "year=amount".
func annualBody(years ...string) string {
	items := make([]string, len(years))
	for i, y := range years {
		year, amount, _ := strings.Cut(y, "=")
		items[i] = fmt.Sprintf(`{"fiscal_year": %s, "budget": {"amount": %q, "currency": "EUR"}}`, year, amount)
	}
	return `{"annual_budgets": [` + strings.Join(items, ", ") + `]}`
}

// annualLines are a budget read's annual budgets as "year budget actual
// remaining consumed% availability exceeded", "-" for what is absent.
func annualLines(t *testing.T, m map[string]any) []string {
	t.Helper()
	var out []string
	for _, it := range apitest.List(t, m, "annual_budgets") {
		y := it.(map[string]any)
		amount := func(k string) any { return y[k].(map[string]any)["amount"] }
		consumed, ok := y["consumed_percent"]
		if !ok {
			consumed = "-"
		}
		state, ok := y["availability"]
		if !ok {
			state = "-"
		}
		out = append(out, fmt.Sprintf("%v %v %v %v %v%% %v %v", y["fiscal_year"], amount("budget"), amount("actual"), amount("remaining"), consumed, state, y["exceeded"]))
	}
	return out
}

// annualValues are a change's or an event's annual budgets as
// "year=amount".
func annualValues(m map[string]any) []string {
	var out []string
	list, _ := m["annual_budgets"].([]any)
	for _, it := range list {
		y := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v=%v", y["fiscal_year"], y["budget"].(map[string]any)["amount"]))
	}
	return out
}

func TestInternalOrderAnnualBudgets(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	p.Problem(422, "controlling.order_budget_invalid", "PATCH", path, annualBody("2026=400.00"), `"0"`)
	_, tag := p.Must(200, "PATCH", path, `{"budget": {"amount": "1000.00", "currency": "EUR"}, "availability_control": {"warn_percent": 50, "refuse_percent": 100}}`, `"0"`)
	got, _ := p.Must(200, "GET", path, "", "")
	want(t, "a budget without annual values lists none", got["annual_budgets"], nil)

	t.Run("refusals of annual budgets", func(t *testing.T) {
		p := p.in(t)
		for name, c := range map[string]struct{ body, want string }{
			"a year twice":            {annualBody("2026=100.00", "2027=100.00", "2026=1.00"), "annual_budgets[2].fiscal_year invalid"},
			"another currency":        {`{"annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "1.00", "currency": "USD"}}]}`, "annual_budgets[0].budget.currency invalid"},
			"a negative budget":       {annualBody("2026=-1.00"), "annual_budgets[0].budget.amount invalid"},
			"years above the overall": {annualBody("2026=600.00", "2027=400.01"), "annual_budgets invalid"},
			"the overall lowered below the years, which are named": {`{"budget": {"amount": "500.00", "currency": "EUR"}, "annual_budgets": [{"fiscal_year": 2026, "budget": {"amount": "600.00", "currency": "EUR"}}]}`,
				"annual_budgets invalid"},
		} {
			t.Run(name, func(t *testing.T) {
				m := p.in(t).Problem(422, "controlling.order_budget_invalid", "PATCH", path, c.body, tag)
				want(t, "field error", reason(t, m), c.want)
			})
		}
		p.Problem(400, "request.invalid_body", "PATCH", path, annualBody("1899=1.00"), tag)
		p.Problem(400, "request.invalid_body", "PATCH", path, annualBody("3000=1.00"), tag)
		years := make([]string, 21)
		for i := range years {
			years[i] = fmt.Sprintf("%d=1.00", 2000+i)
		}
		p.Problem(400, "request.invalid_body", "PATCH", path, annualBody(years...), tag)
	})

	set, tag := p.Must(200, "PATCH", path, annualBody("2027=600.00", "2026=400.00"), tag)
	want(t, "the version", set["version"], any(float64(2)))
	wantList(t, "the years set, in fiscal year order", annualLines(t, set), []string{"2026 400.00 0.00 400.00 0.00% within false", "2027 600.00 0.00 600.00 0.00% within false"})
	changed := p.events(t, "internal_order_budget_changed")
	wantList(t, "the event's annual budgets", annualValues(changed[len(changed)-1]), []string{"2026=400.00", "2027=600.00"})
	m := p.Problem(422, "controlling.order_budget_invalid", "PATCH", path, budgetBody("999.99", "EUR"), tag)
	want(t, "the overall lowered below the years", reason(t, m), "budget.amount invalid")

	t.Run("a posting is held to its fiscal year's budget", func(t *testing.T) {
		p := p.in(t)
		p.charge(t, id, "2026-05-10", p.office, "300.00")
		warned := p.events(t, "internal_order_budget_warned")
		if len(warned) != 1 {
			t.Fatalf("warnings: got %d, want 1", len(warned))
		}
		w := warned[0]
		want(t, "the year's warning", fmt.Sprintf("%v %v %v %v %v", w["fiscal_year"], w["budget"].(map[string]any)["amount"], w["consumption"].(map[string]any)["amount"],
			w["consumed_percent"], w["warn_percent"]), "2026 400.00 300.00 75.00 50")
		refused := p.Problem(422, "ledger.internal_order_invalid", "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-11",
			"posting_date": "2026-05-11", "currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "100.01", "currency": "EUR"}, "internal_order_id": %q},
			{"account_id": %q, "amount": {"amount": "-100.01", "currency": "EUR"}}]}`, p.DE, p.office, id, p.bank), "")
		want(t, "a posting above the year's refusal limit, within the overall", reason(t, refused), "lines[0].internal_order_id budget_exceeded")
		p.charge(t, id, "2026-05-11", p.office, "100.00")
		got, _ := p.Must(200, "GET", path, "", "")
		want(t, "the overall", availabilityLine(got), "budget 1000.00 actual 400.00 consumed 40.00 limits 50/100 within")
		wantList(t, "the years", annualLines(t, got), []string{"2026 400.00 400.00 0.00 100.00% above_warning false", "2027 600.00 0.00 600.00 0.00% within false"})
	})

	changes := "/v1/internal-orders/" + id + "/budget-changes"
	supplement, tag := p.Must(201, "POST", changes, changeBody("supplement", "100.00", "EUR", ""), tag)
	wantList(t, "a supplement keeps the years", annualValues(supplement), []string{"2026=400.00", "2027=600.00"})
	m = p.Problem(409, "controlling.order_budget_return_too_large", "POST", changes, changeBody("return", "100.01", "EUR", ""), tag)
	want(t, "what may be returned", m["detail"], any("At most 100.00 EUR of the budget may be returned: the budget less the order's actual costs or its annual budgets' total, whichever is larger."))
	_, tag = p.Must(201, "POST", changes, changeBody("return", "100.00", "EUR", ""), tag)

	removed, tag := p.Must(200, "PATCH", path, `{"annual_budgets": []}`, tag)
	want(t, "the years removed", removed["annual_budgets"], nil)
	p.charge(t, id, "2026-05-12", p.office, "100.00")
	got, _ = p.Must(200, "GET", path, "", "")
	want(t, "without annual budgets the overall alone holds", availabilityLine(got), "budget 1000.00 actual 500.00 consumed 50.00 limits 50/100 within")

	page, _ := p.Must(200, "GET", changes, "", "")
	var history []string
	for _, it := range apitest.List(t, page, "items") {
		c := it.(map[string]any)
		history = append(history, fmt.Sprintf("v%v %v %s", c["version"], c["kind"], strings.Join(annualValues(c), ",")))
	}
	wantList(t, "each version's annual budgets", history, []string{"v5 original ", "v4 return 2026=400.00,2027=600.00", "v3 supplement 2026=400.00,2027=600.00",
		"v2 original 2026=400.00,2027=600.00", "v1 original "})
	want(t, "the audit's actions", p.audited(t), "controlling.internal_order.create controlling.internal_order.release controlling.internal_order.set_budget "+
		"controlling.internal_order.set_budget controlling.internal_order.supplement_budget "+
		"controlling.internal_order.return_budget controlling.internal_order.set_budget")
	var detail string
	pgtest.Scan(t, `SELECT detail->>'annual_budgets_before' || ' ' || coalesce(detail->>'annual_budgets_after', 'none') FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'controlling.internal_order.set_budget' ORDER BY seq DESC LIMIT 1`, []any{p.Tenant.ID}, &detail)
	want(t, "the removal's audit", detail, `[{"budget": "400.00", "fiscal_year": 2026}, {"budget": "600.00", "fiscal_year": 2027}] none`)
}

// shiftedYears is the fixture's configuration with company 2000's fiscal
// years starting in April, so that fiscal year 2027 runs from 1 April
// 2026, and journal number ranges for 2027 too.
func shiftedYears(doc *config.Config) {
	withAssessmentAccount(doc)
	doc.Company("2000").FiscalYearStartMonth = 4
	for dt := range fixture.DocumentTypes {
		if config.NumberedPerYear(dt) {
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: dt, FiscalYear: 2027, First: 100000, Last: 999999})
		}
	}
}

// TestInternalOrderAnnualBudgetFiscalYear: the year a posting is held to
// is the fiscal year the ledger derives from its date by the company's
// fiscal year variant, not the calendar year; a fiscal year without a
// budget of its own is held to zero and listed with its actual.
func TestInternalOrderAnnualBudgetFiscalYear(t *testing.T) {
	e := fixture.NewWith(t, nil, shiftedYears, perms...)
	p := plan{Env: e, c: e.CostCenters(t, shiftedYears), office: e.Account(t, "2000", "520000"), bank: e.Account(t, "2000", "100000")}
	id := p.releasedOrder(t, "FAIR-26")
	path := "/v1/internal-orders/" + id + "/budget"
	entry, _ := p.charge(t, id, "2026-03-10", p.office, "50.00")
	want(t, "March 2026 is in fiscal year 2026", entry["fiscal_year"], any(float64(2026)))
	_, tag := p.Must(200, "PATCH", path, `{"budget": {"amount": "1000.00", "currency": "EUR"}, "availability_control": {"refuse_percent": 100},
		"annual_budgets": [{"fiscal_year": 2027, "budget": {"amount": "200.00", "currency": "EUR"}}]}`, `"0"`)
	next, _ := p.charge(t, id, "2026-05-10", p.office, "150.00")
	want(t, "May 2026 is in fiscal year 2027", next["fiscal_year"], any(float64(2027)))
	for name, c := range map[string]struct{ day, amount string }{
		"above fiscal year 2027's budget in calendar year 2026": {"2026-05-11", "50.01"},
		"in fiscal year 2026, which has no budget":              {"2026-03-11", "0.01"},
	} {
		t.Run(name, func(t *testing.T) {
			refused := p.in(t).Problem(422, "ledger.internal_order_invalid", "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q,
				"document_date": %q, "posting_date": %q, "currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"},
				"internal_order_id": %q}, {"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, p.DE, c.day, c.day, p.office, c.amount, id, p.bank, c.amount), "")
			want(t, "why", reason(t, refused), "lines[0].internal_order_id budget_exceeded")
		})
	}
	got, _ := p.Must(200, "GET", path, "", "")
	wantList(t, "the years", annualLines(t, got), []string{"2026 0.00 50.00 -50.00 -% above_refusal true", "2027 200.00 150.00 50.00 75.00% within false"})
	want(t, "the version read", tag, `"1"`)
}

// TestInternalOrderAnnualBudgetBeyondAnAmount: annual budgets that no
// amount can add up are refused, and what remains of a year's budget that
// an amount cannot hold is an error, never a wrong figure.
func TestInternalOrderAnnualBudgetBeyondAnAmount(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	order := uuid.MustParse(id)
	h := endpoints(t)
	p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", budgetBody("1.00", "EUR"), `"0"`)
	most := gen.Money{Amount: money.Minor(math.MaxInt64).Plain(2), Currency: "EUR"}
	err := apitest.InRequest(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
		_, err := h.UpdateInternalOrderBudget(ctx, &gen.InternalOrderBudgetUpdate{AnnualBudgets: []gen.InternalOrderAnnualBudgetValue{
			{FiscalYear: 2026, Budget: most}, {FiscalYear: 2027, Budget: most}}}, gen.UpdateInternalOrderBudgetParams{ID: order, IfMatch: `"1"`})
		return err
	})
	if errs := problem.From(err).Errors; len(errs) != 1 || errs[0].Field != "annual_budgets" {
		t.Errorf("annual budgets beyond an amount: got %v, want a refusal on annual_budgets", err)
	}

	// The order's actual is zero over the years, below zero in 2026; its
	// budget and 2026's are the most an amount holds.
	credit, _ := p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "-1.00", "currency": "EUR"}, "internal_order_id": %q},
		{"account_id": %q, "amount": {"amount": "1.00", "currency": "EUR"}}]}`, p.DE, p.office, id, p.bank), "")
	p.copyTo2025(t, credit["id"], 100)
	pgtest.Exec(t, `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after, created_by)
		VALUES ($1, gen_random_uuid(), $2, 2, 'set', 100, 9223372036854775807, $3)`, p.Tenant.ID, order, p.Tenant.Human.ID)
	pgtest.Exec(t, `UPDATE controlling.order_budget SET amount = 9223372036854775807, version = 2 WHERE tenant_id = $1 AND internal_order_id = $2`, p.Tenant.ID, order)
	pgtest.Exec(t, `INSERT INTO controlling.order_budget_year (tenant_id, internal_order_id, budget_version, fiscal_year, amount)
		VALUES ($1, $2, 2, 2026, 9223372036854775807)`, p.Tenant.ID, order)
	p.Problem(500, "platform.internal", "GET", "/v1/internal-orders/"+id+"/budget", "", "")
}

// TestInternalOrderAnnualConsumptionBeyondAnAmount: an order's actual
// that a posting would take beyond what an amount holds is an error of
// the check, never a wrong figure.
func TestInternalOrderAnnualConsumptionBeyondAnAmount(t *testing.T) {
	p := setup(t)
	id := p.releasedOrder(t, "FAIR-26")
	p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", `{"budget": {"amount": "1.00", "currency": "EUR"}, "availability_control": {"refuse_percent": 100}}`, `"0"`)
	entry, _ := p.charge(t, id, "2026-05-10", p.office, "1.00")
	p.copyTo2025(t, entry["id"], math.MaxInt64-100) // the order's actual is now the most an amount holds
	err := apitest.InRequest(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
		_, err := controlling.CostObjects{}.Consume(ctx, p.DE, "EUR", uuid.New(), 2026, map[uuid.UUID]money.Minor{uuid.MustParse(id): 100})
		return err
	})
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a consumption beyond an amount: got %v, want %v", err, money.ErrOverflow)
	}
}
