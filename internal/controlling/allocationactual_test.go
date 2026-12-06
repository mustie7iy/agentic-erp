package controlling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Receiver shares from actual values (T60s, ADR-0064 As built T60s).

// actualCycleBody is a new cycle of the company whose receivers' shares
// are their actual values of the period run on the accounts.
func actualCycleBody(le uuid.UUID, code, kind string, sender uuid.UUID, accounts []uuid.UUID, receivers ...uuid.UUID) string {
	rs, as := make([]string, len(receivers)), make([]string, len(accounts))
	for i, r := range receivers {
		rs[i] = fmt.Sprintf(`{"cost_center_id": %q}`, r)
	}
	for i, a := range accounts {
		as[i] = fmt.Sprintf("%q", a)
	}
	return fmt.Sprintf(`{"legal_entity_id": %q, "code": %q, "name": "Cycle %s", "kind": %q, "share_basis": "actual_values", "basis_account_ids": [%s],
		"sender_cost_center_id": %q, "receivers": [%s]}`, le, code, code, kind, strings.Join(as, ", "), sender, strings.Join(rs, ", "))
}

// basisLine is a cycle's share basis and its basis accounts' numbers.
func basisLine(c map[string]any) string {
	out := fmt.Sprint(c["share_basis"])
	accounts, _ := c["basis_accounts"].([]any)
	for _, a := range accounts {
		out += fmt.Sprint(" ", a.(map[string]any)["account_number"])
	}
	return out
}

// baseValuesLine is a run result's base values as "center amount
// currency", in order, or "none".
func baseValuesLine(m map[string]any) string {
	values, ok := m["base_values"].([]any)
	if !ok {
		return "none"
	}
	var out []string
	for _, v := range values {
		b := v.(map[string]any)
		amount := b["value"].(map[string]any)
		out = append(out, fmt.Sprint(b["cost_center_code"], " ", amount["amount"], " ", amount["currency"]))
	}
	return strings.Join(out, ", ")
}

func TestActualValueCycles(t *testing.T) {
	p := setup(t)
	fourth := p.center(t, "4000", "2026-01-01")
	office := []uuid.UUID{p.office}
	created, _ := p.Must(201, "POST", "/v1/allocation-cycles", actualCycleBody(p.DE, "BYCOST", "distribution", p.c.Admin, office, p.c.Sales, fourth), "")
	want(t, "the new cycle", cycleLine(created), "BYCOST distribution 1000 -> 2000 <nil>, 4000 <nil>")
	want(t, "the new cycle's basis", basisLine(created), "actual_values 520000")
	want(t, "the basis account's id", apitest.List(t, created, "basis_accounts")[0].(map[string]any)["account_id"], any(p.office.String()))
	read, _ := p.Must(200, "GET", fmt.Sprint("/v1/allocation-cycles/", created["id"]), "", "")
	want(t, "the cycle read", basisLine(read), "actual_values 520000")
	fixed := p.cycle(t, "FIXED", share{p.c.Sales, "100"})
	read, _ = p.Must(200, "GET", "/v1/allocation-cycles/"+fixed, "", "")
	want(t, "a cycle by fixed percentages names no basis account", basisLine(read), "fixed_percentages")
	page, _ := p.Must(200, "GET", "/v1/allocation-cycles?code=BYCOST", "", "")
	want(t, "the cycle listed", basisLine(apitest.List(t, page, "items")[0].(map[string]any)), "actual_values 520000")

	t.Run("refusals of a create", func(t *testing.T) {
		body := func(kind string, accounts ...uuid.UUID) string {
			return actualCycleBody(p.DE, "X", kind, p.c.Admin, accounts, p.c.Sales)
		}
		withPercentage := strings.Replace(body("distribution", p.office), `}]}`, `, "percentage": "100"}]}`, 1)
		withAmount := strings.Replace(strings.Replace(body("assessment", p.office), `}]}`, `, "amount": {"amount": "1.00", "currency": "EUR"}}]}`, 1),
			`"share_basis"`, fmt.Sprintf(`"assessment_account_id": %q, "share_basis"`, p.assessed), 1)
		for name, c := range map[string]struct {
			body string
			want []string
		}{
			"actual values without accounts": {strings.Replace(body("distribution"), `"basis_account_ids": [],`, "", 1), []string{"basis_account_ids required"}},
			"accounts on fixed percentages": {strings.Replace(withPercentage, "actual_values", "fixed_percentages", 1),
				[]string{"basis_account_ids not_allowed"}},
			"an account that is none":             {body("distribution", uuid.New()), []string{"basis_account_ids[0] unknown"}},
			"an account of another company":       {body("distribution", p.Account(t, "1000", "520000")), []string{"basis_account_ids[0] unknown"}},
			"a balance sheet account":             {body("distribution", p.office, p.bank), []string{"basis_account_ids[1] not_cost_or_revenue"}},
			"a secondary cost element":            {body("distribution", p.assessed), []string{"basis_account_ids[0] not_cost_or_revenue"}},
			"an account twice":                    {body("distribution", p.office, p.office), []string{"basis_account_ids[1] duplicate"}},
			"costs and revenue together":          {body("distribution", p.office, p.revenue), []string{"basis_account_ids mixed"}},
			"a percentage by actual values":       {withPercentage, []string{"receivers[0].percentage not_allowed"}},
			"an amount by actual values":          {withAmount, []string{"receivers[0].amount not_allowed"}},
			"the accounts and a receiver at once": {strings.Replace(body("distribution", uuid.New()), p.c.Sales.String(), p.c.Admin.String(), 1), []string{"basis_account_ids[0] unknown", "receivers[0].cost_center_id is_sender"}},
		} {
			t.Run(name, func(t *testing.T) {
				m := p.in(t).Problem(422, "controlling.allocation_cycle_invalid", "POST", "/v1/allocation-cycles", c.body, "")
				wantList(t, "field errors", fieldErrors(m), c.want)
			})
		}
		many := make([]uuid.UUID, 21)
		for i := range many {
			many[i] = p.office
		}
		p.in(t).Problem(400, "request.invalid_body", "POST", "/v1/allocation-cycles", body("distribution", many...), "")
	})
	// .v2 names the basis accounts; .v1 is for cycles by fixed percentages alone.
	v2 := apitest.Published(t, p.Tenant, outbox.Event{Context: "controlling", Name: "allocation_cycle_changed", Version: 2})
	want(t, "the v2 event's basis", basisLine(v2[0]), "actual_values 520000")
	want(t, "the v2 event's basis account's id", apitest.List(t, v2[0], "basis_accounts")[0].(map[string]any)["account_id"], any(p.office.String()))
	want(t, "v1 events: the cycle by fixed percentages alone", len(p.events(t, "allocation_cycle_changed")), 1)
	var audited string
	pgtest.Scan(t, `SELECT detail->>'share_basis' || ' ' || (detail->'basis_accounts'->0->>'account_number') FROM audit.audit_event WHERE tenant_id = $1
		AND action = 'controlling.allocation_cycle.create' ORDER BY seq LIMIT 1`, []any{p.Tenant.ID}, &audited)
	want(t, "audited", audited, "actual_values 520000")
}

func TestActualValueRun(t *testing.T) {
	p := setup(t)
	fourth, fifth := p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01")
	c, _ := p.Must(201, "POST", "/v1/allocation-cycles", actualCycleBody(p.DE, "BYCOST", "distribution", p.c.Admin, []uuid.UUID{p.office}, p.c.Sales,
		fourth, fifth), "")
	path := fmt.Sprint("/v1/allocation-cycles/", c["id"])
	p.post(t, "2026-05-10", on(p.office, 10001, &p.c.Admin), on(p.bank, -10001, nil))
	// A sender without costs posts nothing, whatever the receivers' values.
	got, _ := p.Must(200, "POST", path+":run", settleBody(2026, 4), `"1"`)
	want(t, "a run without costs", ranLine(got), "nothing")
	want(t, "no base values without a run", baseValuesLine(got), "none")
	t.Run("refused without values to share by", func(t *testing.T) {
		m := p.Problem(409, "controlling.allocation_actual_base_zero", "POST", path+":run", settleBody(2026, 5), `"1"`)
		want(t, "what it says", m["detail"], any("The receivers have no actual values on the cycle's accounts in 2026/5, so the costs have nothing to be shared by."))
		// The sender's own costs, another account and another period are none of the receivers' values.
		p.post(t, "2026-05-11", on(p.office, 500, &p.c.Admin), on(p.revenue, -500, &p.c.Sales))
		p.post(t, "2026-06-11", on(p.office, 700, &p.c.Sales), on(p.bank, -700, nil))
		p.Problem(409, "controlling.allocation_actual_base_zero", "POST", path+":run", settleBody(2026, 5), `"1"`)
		p.post(t, "2026-05-12", on(p.office, 30000, &p.c.Sales), on(p.office, -100, &fifth), on(p.bank, -29900, nil))
		m = p.Problem(409, "controlling.allocation_actual_base_negative", "POST", path+":run", settleBody(2026, 5), `"1"`)
		want(t, "which receiver", m["detail"], any("Receiver 5000's actual value on the cycle's accounts in 2026/5 is negative: no share is taken from a negative value."))
		wantList(t, "runs kept", runs(t, p.Client, ""), nil)
	})
	// May: 2000 300.00, 4000 100.00, 5000 nothing (its credit corrected).
	p.post(t, "2026-05-13", on(p.office, 10000, &fourth), on(p.office, 100, &fifth), on(p.bank, -10100, nil))
	may, _ := p.Must(200, "POST", path+":run", settleBody(2026, 5), `"1"`)
	want(t, "run for May", ranLine(may), "BYCOST distribution 2026/5 on 2026-05-31 from 1000: 105.01 EUR on 1 account(s)")
	want(t, "the values the shares came from", baseValuesLine(may), "2000 300.00 EUR, 4000 100.00 EUR, 5000 0.00 EUR")
	// 3/4 of 105.01 is 78.7575 and 1/4 is 26.2525: 78.76 and 26.25.
	wantList(t, "the entry's lines", p.entryLines(t, apitest.Object(t, may, "run")["journal_entry_id"]), []string{"520000 -105.01 on center 1000",
		"520000 78.76 on center 2000", "520000 26.25 on center 4000"})
	var values string
	pgtest.Scan(t, `SELECT string_agg((v->>'cost_center_code') || ' ' || (v->>'value'), ', ' ORDER BY n) FROM audit.audit_event,
		jsonb_array_elements(detail->'base_values') WITH ORDINALITY AS x(v, n) WHERE tenant_id = $1 AND action = 'controlling.allocation_cycle.run'`,
		[]any{p.Tenant.ID}, &values)
	want(t, "the values the run used, in its audit record", values, "2000 300.00, 4000 100.00, 5000 0.00")

	t.Run("an assessment by revenue", func(t *testing.T) {
		shop, _ := p.Must(201, "POST", "/v1/cost-centers", fmt.Sprintf(`{"legal_entity_id": %q, "code": "6000", "name": "Shop", "responsible": "J",
			"category": "SALES", "valid_from": "2026-01-01", "reason": "r"}`, p.DE), "")
		p.Approve(t, shop["pending_change_id"].(string))
		second := uuid.MustParse(shop["id"].(string))
		a, _ := p.Must(201, "POST", "/v1/allocation-cycles", strings.Replace(actualCycleBody(p.DE, "BYREV", "assessment", p.c.Admin, []uuid.UUID{p.revenue},
			p.c.Sales, second), `"share_basis"`, fmt.Sprintf(`"assessment_account_id": %q, "share_basis"`, p.assessed), 1), "")
		want(t, "the assessment's basis", basisLine(a), "actual_values 400000")
		p.post(t, "2026-06-10", on(p.office, 9000, &p.c.Admin), on(p.revenue, -10000, &second), on(p.bank, 1000, nil))
		june, _ := p.Must(200, "POST", fmt.Sprint("/v1/allocation-cycles/", a["id"], ":run"), settleBody(2026, 6), `"1"`)
		// Revenue is a credit, counted positive: 2000 has 5.00 (May's is another period's), 6000 has 100.00.
		want(t, "the revenue the shares came from", baseValuesLine(june), "2000 0.00 EUR, 6000 100.00 EUR")
		wantList(t, "the entry's lines", p.entryLines(t, apitest.Object(t, june, "run")["journal_entry_id"]), []string{"695000 -90.00 on center 1000",
			"695000 90.00 on center 6000"})
	})
}
