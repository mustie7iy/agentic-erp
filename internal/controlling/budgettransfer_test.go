package controlling_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A budget transferred between two internal orders (T60r, ADR-0064 As
// built T60r).

// transferBody is a transfer of the amount in the currency to the
// receiver, of the fiscal year's budgets when year is not zero.
func transferBody(receiver, amount, currency string, year int, text string) string {
	body := fmt.Sprintf(`{"receiving_internal_order_id": %q, "amount": {"amount": %q, "currency": %q}`, receiver, amount, currency)
	if year != 0 {
		body += fmt.Sprintf(`, "fiscal_year": %d`, year)
	}
	if text != "" {
		body += fmt.Sprintf(`, "text": %q`, text)
	}
	return body + "}"
}

// transferLine is a transfer's side as "vN kind before -> after (change)
// counterpart-code text".
func transferLine(m map[string]any) string {
	return fmt.Sprintf("%s %v", changeLine(m), m["counterpart_internal_order_code"])
}

// transferFiguresLine is a budget's read as "original + supplements -
// returns + transfers in - transfers out = budget", and each fiscal
// year's likewise, "year: ...".
func transferFiguresLine(t *testing.T, m map[string]any) []string {
	t.Helper()
	line := func(b map[string]any) string {
		amount := func(k string) any { return b[k].(map[string]any)["amount"] }
		return fmt.Sprintf("%v + %v - %v + %v - %v = %v", amount("original"), amount("supplements"), amount("returns"), amount("transfers_in"),
			amount("transfers_out"), amount("budget"))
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

// budgeted creates an order with the budget in EUR and returns its id.
func (p plan) budgeted(t *testing.T, code, budget string) string {
	t.Helper()
	id := p.releasedOrder(t, code)
	p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", budgetBody(budget, "EUR"), `"0"`)
	return id
}

// otherCompanyOrder is an order of company 1000 (the fixture's US), which
// the API cannot create without a cost center of that company.
func (p plan) otherCompanyOrder(t *testing.T) string {
	t.Helper()
	id := uuid.NewString()
	pgtest.Exec(t, `INSERT INTO controlling.internal_order (tenant_id, id, legal_entity_id, code, name, responsible_cost_center_id, created_by, updated_by)
		VALUES ($1, $2, $3, 'ABROAD', 'Abroad', $4, $5, $5)`, p.Tenant.ID, id, p.US, p.c.Admin, p.Tenant.Human.ID)
	return id
}

func TestInternalOrderBudgetTransfer(t *testing.T) {
	p := setup(t)
	fair, stand := p.budgeted(t, "FAIR-26", "1000.00"), p.budgeted(t, "STAND-26", "200.00")
	p.charge(t, fair, "2026-05-10", p.office, "400.00")
	transfers := "/v1/internal-orders/" + fair + "/budget-transfers"

	t.Run("refusals", func(t *testing.T) {
		p := p.in(t)
		body := transferBody(stand, "1.00", "EUR", 0, "")
		p.Problem(428, "request.precondition_required", "POST", transfers, body, "")
		p.Problem(412, "request.version_mismatch", "POST", transfers, body, `"2"`)
		p.Problem(404, "request.not_found", "POST", "/v1/internal-orders/"+uuid.NewString()+"/budget-transfers", body, `"1"`)
		most := p.budgeted(t, "MOST", "92233720368547758.07")
		for name, c := range map[string]struct{ body, want string }{
			"to itself":                    {transferBody(fair, "1.00", "EUR", 0, ""), "receiving_internal_order_id same_order"},
			"to no order":                  {transferBody(uuid.NewString(), "1.00", "EUR", 0, ""), "receiving_internal_order_id unknown"},
			"to another company's order":   {transferBody(p.otherCompanyOrder(t), "1.00", "EUR", 0, ""), "receiving_internal_order_id other_legal_entity"},
			"in another currency":          {transferBody(stand, "1.00", "USD", 0, ""), "amount.currency invalid"},
			"of nothing":                   {transferBody(stand, "0.00", "EUR", 0, ""), "amount.amount invalid"},
			"beyond what it can hold":      {transferBody(most, "1.00", "EUR", 0, ""), "amount.amount invalid"},
			"an amount without its digits": {transferBody(stand, "1", "EUR", 0, ""), "amount.amount invalid"},
		} {
			t.Run(name, func(t *testing.T) {
				m := p.in(t).Problem(422, "controlling.order_budget_invalid", "POST", transfers, c.body, `"1"`)
				want(t, "field error", reason(t, m), c.want)
			})
		}
		unbudgeted := p.releasedOrder(t, "NONE")
		for name, c := range map[string]struct{ path, body, tag, code, detail string }{
			"to an order without a budget": {transfers, transferBody(unbudgeted, "1.00", "EUR", 0, ""), `"1"`, "controlling.order_budget_missing",
				"The receiving internal order NONE has no budget to receive the transfer into; set its budget first."},
			"from an order without a budget": {"/v1/internal-orders/" + unbudgeted + "/budget-transfers", transferBody(stand, "1.00", "EUR", 0, ""), `"0"`,
				"controlling.order_budget_missing", "The sending internal order NONE has no budget to transfer; set its budget first."},
			"of a year without annual budgets": {transfers, transferBody(stand, "1.00", "EUR", 2026, ""), `"1"`, "controlling.order_budget_annual_missing",
				"The sending internal order FAIR-26 has no annual budgets; give it annual budgets first, or transfer the overall budget."},
			"more than is not used": {transfers, transferBody(stand, "600.01", "EUR", 0, ""), `"1"`, "controlling.order_budget_return_too_large",
				"At most 600.00 EUR of the budget may be transferred: the budget less the order's actual costs."},
		} {
			t.Run(name, func(t *testing.T) {
				m := p.in(t).Problem(409, c.code, "POST", c.path, c.body, c.tag)
				want(t, "why", m["detail"], any(c.detail))
			})
		}
	})

	res, tag := p.Must(201, "POST", transfers, transferBody(stand, "250.00", "EUR", 0, "Stand moved"), `"1"`)
	want(t, "the etag, the sender's version", tag, `"2"`)
	sending, receiving := res["sending"].(map[string]any), res["receiving"].(map[string]any)
	want(t, "the sending side", transferLine(sending), "v2 transfer_out 1000.00 -> 750.00 (-250.00) - Stand moved STAND-26")
	want(t, "the receiving side", transferLine(receiving), "v2 transfer_in 200.00 -> 450.00 (250.00) - Stand moved FAIR-26")
	want(t, "both sides name one transfer", sending["transfer_id"], receiving["transfer_id"])
	want(t, "the sender names the receiver", sending["counterpart_internal_order_id"], any(stand))
	want(t, "the receiver names the sender", receiving["counterpart_internal_order_id"], any(fair))
	p.Problem(412, "request.version_mismatch", "POST", transfers, transferBody(stand, "1.00", "EUR", 0, ""), `"1"`)
	_, tag = p.Must(201, "POST", "/v1/internal-orders/"+stand+"/budget-transfers", transferBody(fair, "50.00", "EUR", 0, ""), `"2"`)
	want(t, "the receiver's own etag", tag, `"3"`)

	got, _ := p.Must(200, "GET", "/v1/internal-orders/"+fair+"/budget", "", "")
	wantList(t, "the sender's figures", transferFiguresLine(t, got), []string{"1000.00 + 0.00 - 0.00 + 50.00 - 250.00 = 800.00"})
	got, _ = p.Must(200, "GET", "/v1/internal-orders/"+stand+"/budget", "", "")
	wantList(t, "the receiver's figures", transferFiguresLine(t, got), []string{"200.00 + 0.00 - 0.00 + 250.00 - 50.00 = 400.00"})
	page, _ := p.Must(200, "GET", "/v1/internal-orders/"+stand+"/budget-changes", "", "")
	var history []string
	for _, it := range apitest.List(t, page, "items") {
		history = append(history, transferLine(it.(map[string]any)))
	}
	wantList(t, "the receiver's history names the other order", history, []string{"v3 transfer_out 450.00 -> 400.00 (-50.00) -  FAIR-26",
		"v2 transfer_in 200.00 -> 450.00 (250.00) - Stand moved FAIR-26", "v1 original - -> 200.00 (200.00) -  <nil>"})

	var events []string
	for _, ev := range p.events(t, "internal_order_budget_changed") {
		if ev["transfer_id"] == sending["transfer_id"] {
			events = append(events, fmt.Sprintf("%v v%v %v %v %v", ev["code"], ev["version"], ev["kind"], ev["counterpart_code"], ev["counterpart_internal_order_id"] != nil))
		}
	}
	wantList(t, "the transfer's events", events, []string{"FAIR-26 v2 transfer_out STAND-26 true", "STAND-26 v2 transfer_in FAIR-26 true"})
	var audited string
	pgtest.Scan(t, `SELECT string_agg(action || ' ' || (detail->>'code') || ' ' || (detail->>'counterpart_code') || ' ' || (detail->>'budget_after'), '; ' ORDER BY seq)
		FROM audit.audit_event WHERE tenant_id = $1 AND detail->>'transfer_id' = $2`, []any{p.Tenant.ID, sending["transfer_id"]}, &audited)
	want(t, "audited on both orders", audited, "controlling.internal_order.send_budget FAIR-26 STAND-26 750.00; controlling.internal_order.receive_budget STAND-26 FAIR-26 450.00")
}

// TestInternalOrderYearBudgetTransfer: a fiscal year's transfer moves the
// sender's year and the receiver's of the same year, each with its overall
// budget; the sender's year is refused below its actual costs in the
// year, the receiver's year without a budget is given its first, and both
// budgets need annual budgets.
func TestInternalOrderYearBudgetTransfer(t *testing.T) {
	p := setup(t)
	fair, stand := p.budgeted(t, "FAIR-26", "1000.00"), p.budgeted(t, "STAND-26", "500.00")
	_, tag := p.Must(200, "PATCH", "/v1/internal-orders/"+fair+"/budget", annualBody("2026=400.00", "2027=600.00"), `"1"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+stand+"/budget", annualBody("2027=100.00"), `"1"`)
	p.charge(t, fair, "2026-05-10", p.office, "300.00")
	transfers := "/v1/internal-orders/" + fair + "/budget-transfers"
	plain := p.budgeted(t, "PLAIN", "100.00")
	for name, c := range map[string]struct{ body, code, detail string }{
		"to an order without annual budgets": {transferBody(plain, "1.00", "EUR", 2027, ""), "controlling.order_budget_annual_missing",
			"The receiving internal order PLAIN has no annual budgets; give it annual budgets first, or transfer the overall budget."},
		"more than the year does not use": {transferBody(stand, "100.01", "EUR", 2026, ""), "controlling.order_budget_return_too_large",
			"At most 100.00 EUR of fiscal year 2026's budget may be transferred: the year's budget less the order's actual costs in that fiscal year."},
		"the overall budget the years hold": {transferBody(stand, "0.01", "EUR", 0, ""), "controlling.order_budget_return_too_large",
			"At most 0.00 EUR of the budget may be transferred: the budget less the order's actual costs or its annual budgets' total, whichever is larger."},
	} {
		t.Run(name, func(t *testing.T) {
			m := p.in(t).Problem(409, c.code, "POST", transfers, c.body, tag)
			want(t, "why", m["detail"], any(c.detail))
		})
	}
	res, tag := p.Must(201, "POST", transfers, transferBody(stand, "200.00", "EUR", 2027, ""), tag)
	want(t, "the year on both sides", fmt.Sprint(res["sending"].(map[string]any)["fiscal_year"], res["receiving"].(map[string]any)["fiscal_year"]), "2027 2027")
	wantList(t, "the sender's years", annualValues(res["sending"].(map[string]any)), []string{"2026=400.00", "2027=400.00"})
	wantList(t, "the receiver's years", annualValues(res["receiving"].(map[string]any)), []string{"2027=300.00"})
	res, _ = p.Must(201, "POST", transfers, transferBody(stand, "100.00", "EUR", 2026, ""), tag)
	wantList(t, "a year the receiver had no budget in", annualValues(res["receiving"].(map[string]any)), []string{"2026=100.00", "2027=300.00"})

	got, _ := p.Must(200, "GET", "/v1/internal-orders/"+fair+"/budget", "", "")
	wantList(t, "the sender's figures", transferFiguresLine(t, got), []string{"1000.00 + 0.00 - 0.00 + 0.00 - 300.00 = 700.00",
		"2026: 400.00 + 0.00 - 0.00 + 0.00 - 100.00 = 300.00", "2027: 600.00 + 0.00 - 0.00 + 0.00 - 200.00 = 400.00"})
	got, _ = p.Must(200, "GET", "/v1/internal-orders/"+stand+"/budget", "", "")
	wantList(t, "the receiver's figures", transferFiguresLine(t, got), []string{"500.00 + 0.00 - 0.00 + 300.00 - 0.00 = 800.00",
		"2026: 0.00 + 0.00 - 0.00 + 100.00 - 0.00 = 100.00", "2027: 100.00 + 0.00 - 0.00 + 200.00 - 0.00 = 300.00"})
}

// TestInternalOrderBudgetTransferAccess: a transfer is made only by a
// person holding controlling.order.budget and the ledger's entry read, in
// the company the person may act in.
func TestInternalOrderBudgetTransferAccess(t *testing.T) {
	p := setup(t)
	fair, stand := p.budgeted(t, "FAIR-26", "100.00"), p.budgeted(t, "STAND-26", "100.00")
	path := "/v1/internal-orders/" + fair + "/budget-transfers"
	body := transferBody(stand, "1.00", "EUR", 0, "")
	p.as(p.Reader(t, "Reader of 1000", p.US)).Problem(404, "request.not_found", "POST", path, body, `"1"`)
	p.Tenant.AllCompanies(t, p.Tenant.Agent)
	p.As(p.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", path, body, `"1"`)
	for _, permission := range []string{"controlling.order.budget", "ledger.entry.read"} {
		t.Run("without "+permission, func(t *testing.T) {
			p := p.in(t)
			pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, p.Tenant.ID, permission)
			p.Problem(403, "identity.permission_missing", "POST", path, body, `"1"`)
		})
	}
}

// transferOf is a transfer of EUR 1.00 between the orders by the
// endpoints, at the sender's budget version, of the fiscal year's budgets
// when year is set.
func transferOf(h *controlling.Endpoints, from, to uuid.UUID, year gen.OptInt32, version string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		_, err := h.CreateInternalOrderBudgetTransfer(ctx, &gen.InternalOrderBudgetTransferCreate{ReceivingInternalOrderID: to, FiscalYear: year,
			Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}, gen.CreateInternalOrderBudgetTransferParams{ID: from, IfMatch: version})
		return err
	}
}

// TestInternalOrderBudgetTransfersOpposite: two transfers between the same
// orders in opposite directions take the orders in one order, so the
// second waits for the first rather than deadlocking, and is then
// refused, since the first moved the budget it read.
func TestInternalOrderBudgetTransfersOpposite(t *testing.T) {
	p := setup(t)
	fair, stand := uuid.MustParse(p.budgeted(t, "FAIR-26", "100.00")), uuid.MustParse(p.budgeted(t, "STAND-26", "100.00"))
	h := endpoints(t)
	first, second := apitest.Serialized(t, p.Tenant, p.Tenant.Human, transferOf(h, fair, stand, gen.OptInt32{}, `"1"`),
		transferOf(h, stand, fair, gen.OptInt32{}, `"1"`))
	if first != nil {
		t.Fatalf("the first transfer: %v", first)
	}
	want(t, "the second transfer", problem.From(second).Code, "request.version_mismatch")
}

// TestInternalOrderBudgetTransferDatabaseFailures calls the transfer
// outside a unit of work and with each of its database statements failing
// in turn, overall and of a fiscal year.
func TestInternalOrderBudgetTransferDatabaseFailures(t *testing.T) {
	p := setup(t)
	fair, stand := uuid.MustParse(p.budgeted(t, "FAIR-26", "100.00")), uuid.MustParse(p.budgeted(t, "STAND-26", "100.00"))
	p.Must(200, "PATCH", "/v1/internal-orders/"+fair.String()+"/budget", annualBody("2026=50.00"), `"1"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+stand.String()+"/budget", annualBody("2026=50.00"), `"1"`)
	p.charge(t, fair.String(), "2026-05-10", p.office, "10.00")
	h := endpoints(t)
	for name, year := range map[string]gen.OptInt32{"overall": {}, "a year's": gen.NewOptInt32(2026)} {
		call := transferOf(h, fair, stand, year, `"2"`)
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, p.Tenant, p.Tenant.Human, name, call)
		})
	}
}
