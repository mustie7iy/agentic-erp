package controlling_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// orderTypes are company 2000's internal order types (T60q): FAIR,
// numbered internally from range internal_order; CAPX, numbered
// externally within internal_order_capex; and LOST, whose range
// internal_order_lost the tenant has in no fiscal year's numbers.
// Company 1000 has a type ONLY of its own.
func orderTypes(doc *config.Config) {
	doc.Company("2000").InternalOrderTypes = []config.InternalOrderType{{Code: "FAIR", Name: "Trade fairs", NumberRange: "internal_order"},
		{Code: "CAPX", Name: "Investments", NumberRange: "internal_order_capex", ExternalNumbering: true},
		{Code: "LOST", Name: "Lost", NumberRange: "internal_order_lost"}}
	doc.Company("1000").InternalOrderTypes = []config.InternalOrderType{{Code: "ONLY", Name: "Company 1000's", NumberRange: "internal_order"}}
}

// typed is the plan tenant with orderTypes in its active configuration,
// as an approved change would leave it, and company 2000's ranges in
// every fiscal year the fixture sets up: internal_order IO100000 to
// IO100001, so a third order of FAIR finds it exhausted, and
// internal_order_capex CX1 to CX500. The same numbers every year, so an
// order created through the API, numbered in the fiscal year of today,
// takes the same code whatever the year.
func typed(t *testing.T) plan {
	t.Helper()
	p := setup(t)
	var raw []byte
	pgtest.Scan(t, `SELECT v.document FROM config.config_version v JOIN config.active_version a ON a.tenant_id = v.tenant_id AND a.number = v.number
		WHERE v.tenant_id = $1`, []any{p.Tenant.ID}, &raw)
	var doc config.Config
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	orderTypes(&doc)
	b, err := json.Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	p.reconfigure(t, `$2::jsonb`, string(b))
	for _, y := range fixture.Years() {
		pgtest.Exec(t, `INSERT INTO config.number_range (tenant_id, id, legal_entity_id, document_type, fiscal_year, prefix, first_value, last_value,
				next_value, is_gapless, created_by)
			VALUES ($1, gen_random_uuid(), $2, 'internal_order', $3, 'IO', 100000, 100001, 100000, false, $4),
				($1, gen_random_uuid(), $2, 'internal_order_capex', $3, 'CX', 1, 500, 1, false, $4)`, p.Tenant.ID, p.DE, y, p.Tenant.Human.ID)
	}
	return p
}

// typedBody is a new order of company 2000 under cost center 1000 of the
// type, with the code unless it is "".
func (p plan) typedBody(orderType, code string) string {
	b := fmt.Sprintf(`{"legal_entity_id": %q, "order_type": %q, "name": "Order of %s", "responsible_cost_center_id": %q`, p.DE, orderType, orderType, p.c.Admin)
	if code != "" {
		b += fmt.Sprintf(`, "code": %q`, code)
	}
	return b + "}"
}

// typedOrders lists the orders of a query as "code type".
func typedOrders(t *testing.T, p plan, query string) []string {
	t.Helper()
	page, _ := p.Must(200, "GET", "/v1/internal-orders"+query, "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		o := it.(map[string]any)
		out = append(out, fmt.Sprint(o["code"], " ", o["order_type"]))
	}
	return out
}

// TestInternalOrderTypes: an order of an internally numbered type takes
// the next number of the type's range; one of an externally numbered
// type takes the code given, within its range; an order without a type
// keeps the code given, though the company has types (ADR-0064 As built
// T60q). The read and the list show the type, the list filters by it,
// and the event and the audit record name it.
func TestInternalOrderTypes(t *testing.T) {
	p := typed(t)
	first, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	want(t, "first FAIR order's code", first["code"], any("IO100000"))
	want(t, "first FAIR order's type", first["order_type"], any("FAIR"))
	second, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	want(t, "second FAIR order's code", second["code"], any("IO100001"))
	capx, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("CAPX", "CX42"), "")
	want(t, "CAPX order's code", capx["code"], any("CX42"))
	want(t, "CAPX order's type", capx["order_type"], any("CAPX"))
	untyped, _ := p.Must(201, "POST", "/v1/internal-orders", orderBody(p.DE, "FREE-26", p.c.Admin), "")
	if _, ok := untyped["order_type"]; ok {
		t.Errorf("an order without a type: got order_type %v, want none", untyped["order_type"])
	}
	read, _ := p.Must(200, "GET", "/v1/internal-orders/"+first["id"].(string), "", "")
	want(t, "read order's type", read["order_type"], any("FAIR"))

	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"every order":         {"?legal_entity_id=" + p.DE.String(), []string{"CX42 CAPX", "FREE-26 <nil>", "IO100000 FAIR", "IO100001 FAIR"}},
		"of a type":           {"?order_type=FAIR", []string{"IO100000 FAIR", "IO100001 FAIR"}},
		"of the other type":   {"?order_type=CAPX&legal_entity_id=" + p.DE.String(), []string{"CX42 CAPX"}},
		"of a type with none": {"?order_type=LOST", nil},
		"a first page":        {"?order_type=FAIR&page_size=1", []string{"IO100000 FAIR"}},
	} {
		t.Run(name, func(t *testing.T) { wantList(t, "orders", typedOrders(t, p, c.query), c.want) })
	}
	page, _ := p.Must(200, "GET", "/v1/internal-orders?order_type=FAIR&page_size=1", "", "")
	rest, _ := p.Must(200, "GET", "/v1/internal-orders?order_type=FAIR&page_size=1&page_token="+page["next_page_token"].(string), "", "")
	if items, _ := rest["items"].([]any); len(items) != 1 {
		t.Errorf("the next page of FAIR: got %v, want one order", rest["items"])
	} else {
		want(t, "the next page of FAIR", items[0].(map[string]any)["code"], any("IO100001"))
	}
	p.Problem(400, "request.invalid_page_token", "GET", "/v1/internal-orders?order_type=CAPX&page_size=1&page_token="+page["next_page_token"].(string), "", "")

	var events []string
	for _, ev := range p.events(t, "internal_order_changed") {
		events = append(events, fmt.Sprint(ev["code"], " ", ev["order_type"]))
	}
	wantList(t, "events", events, []string{"IO100000 FAIR", "IO100001 FAIR", "CX42 CAPX", "FREE-26 <nil>"})
	var detail []string
	pgtest.Scan(t, `SELECT array_agg(coalesce(detail->>'order_type', '-') ORDER BY seq) FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'controlling.internal_order.create'`, []any{p.Tenant.ID}, &detail)
	wantList(t, "audit records' types", detail, []string{"FAIR", "FAIR", "CAPX", "-"})
}

// TestTypedOrderBudgetedAndSettled (batch 105F's integration): a type
// decides nothing about posting, budget or settlement (ADR-0064 As built
// T60q), so an order of a type takes costs as a cost object, is budgeted
// and is selected and settled by the period's run beside an untyped one,
// as an untyped order is.
func TestTypedOrderBudgetedAndSettled(t *testing.T) {
	p := typed(t)
	o, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("CAPX", "CX7"), "")
	id := o["id"].(string)
	p.Must(200, "POST", "/v1/internal-orders/"+id+":release", "", `"1"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/settlement-rule", ruleBody(p.c.Sales), `"2"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+id+"/budget", budgetBody("100.00", "EUR"), `"0"`)
	untyped, _ := p.ruledOrder(t, "U", p.c.Sales)
	p.charge(t, id, "2026-05-10", p.office, "40.00")
	p.charge(t, untyped, "2026-05-11", p.office, "10.00")
	budget, _ := p.Must(200, "GET", "/v1/internal-orders/"+id+"/budget", "", "")
	want(t, "the typed order's budget", budgetLine(budget), "v1 budget 100.00 EUR actual 40.00 EUR remaining 60.00 EUR exceeded false")
	in := p.startRun(t, runBody(p.DE, 2026, 5))
	p.carryOut(t, in)
	want(t, "the run's orders", strings.Join(p.runOrders(t, in.RunID, ""), "; "),
		"CX7 settled 2026/5 on 2026-05-31 to 2000: 40.00 EUR on 1 account(s); U settled 2026/5 on 2026-05-31 to 2000: 10.00 EUR on 1 account(s)")
}

// TestInternalOrderTypeRefusals: a type the company does not have, a code
// an internally numbered type would draw, a missing code, a code outside
// an externally numbered type's range, a range the year lacks and an
// exhausted range are refused, each with its problem and field.
func TestInternalOrderTypeRefusals(t *testing.T) {
	p := typed(t)
	untyped := fmt.Sprintf(`{"legal_entity_id": %q, "name": "No code", "responsible_cost_center_id": %q}`, p.DE, p.c.Admin)
	for name, c := range map[string]struct {
		body, code, field string
	}{
		"no type and no code":          {untyped, "controlling.internal_order_code_invalid", "code required"},
		"a type of another company":    {p.typedBody("ONLY", ""), "controlling.internal_order_type_unknown", "order_type unknown"},
		"a type of none":               {p.typedBody("NONE", ""), "controlling.internal_order_type_unknown", "order_type unknown"},
		"a code for an internal type":  {p.typedBody("FAIR", "IO100005"), "controlling.internal_order_code_invalid", "code internally_numbered"},
		"no code for an external type": {p.typedBody("CAPX", ""), "controlling.internal_order_code_invalid", "code required"},
		"a code above the range":       {p.typedBody("CAPX", "CX501"), "controlling.internal_order_code_invalid", "code outside_range"},
		"a code with a leading zero":   {p.typedBody("CAPX", "CX042"), "controlling.internal_order_code_invalid", "code outside_range"},
		"a code of another range":      {p.typedBody("CAPX", "IO100000"), "controlling.internal_order_code_invalid", "code outside_range"},
		"a code of no number":          {p.typedBody("CAPX", "CAPEX-1"), "controlling.internal_order_code_invalid", "code outside_range"},
	} {
		t.Run(name, func(t *testing.T) {
			m := p.in(t).Problem(422, c.code, "POST", "/v1/internal-orders", c.body, "")
			want(t, "field error", reason(t, m), c.field)
		})
	}
	// A code a drawn range can issue, in any year, is never entered
	// (review:T60q): FAIR's range of 1999 issues CX400 to CX500, inside
	// CAPX's range of today.
	pgtest.Exec(t, `INSERT INTO config.number_range (tenant_id, id, legal_entity_id, document_type, fiscal_year, prefix, first_value, last_value,
			next_value, is_gapless, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'internal_order', 1999, 'CX', 400, 500, 400, false, $3)`, p.Tenant.ID, p.DE, p.Tenant.Human.ID)
	for name, body := range map[string]string{
		"an order without a type": orderBody(p.DE, "IO100001", p.c.Admin),
		"an external type's code": p.typedBody("CAPX", "CX450"),
	} {
		t.Run("a drawn code entered: "+name, func(t *testing.T) {
			m := p.in(t).Problem(422, "controlling.internal_order_code_invalid", "POST", "/v1/internal-orders", body, "")
			want(t, "field error", reason(t, m), "code internally_numbered_range")
		})
	}
	p.Must(201, "POST", "/v1/internal-orders", orderBody(p.DE, "CX399", p.c.Admin), "")
	p.Problem(422, "config.no_number_range", "POST", "/v1/internal-orders", p.typedBody("LOST", ""), "")
	p.Must(201, "POST", "/v1/internal-orders", p.typedBody("CAPX", "CX7"), "")
	p.Problem(409, "controlling.internal_order_exists", "POST", "/v1/internal-orders", p.typedBody("CAPX", "CX7"), "")
	p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	p.Problem(409, "config.number_range_exhausted", "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	wantList(t, "orders", typedOrders(t, p, "?legal_entity_id="+p.DE.String()), []string{"CX399 <nil>", "CX7 CAPX", "IO100000 FAIR", "IO100001 FAIR"})
}

// TestInternalOrderTypeNumbersInTheCompanysYear: an order is numbered
// from its type's range of the fiscal year of the company's date today,
// by the clock the context is given, not the host's: on 15 June 2026 the
// 2026 range moves, and no other year's.
func TestInternalOrderTypeNumbersInTheCompanysYear(t *testing.T) {
	p := typed(t)
	h := endpoints(t)
	h.Numbers, h.Now = configuration.Numbers{}, func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	var got gen.CreateInternalOrderRes
	if err := apitest.Committed(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
		var err error
		got, err = h.CreateInternalOrder(ctx, &gen.InternalOrderCreate{LegalEntityID: p.DE, OrderType: gen.NewOptString("FAIR"), Name: "In June",
			ResponsibleCostCenterID: p.c.Admin}, gen.CreateInternalOrderParams{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want(t, "the order's code", got.(*gen.InternalOrderHeaders).Response.Code, "IO100000")
	var moved []string
	pgtest.Scan(t, `SELECT array_agg(fiscal_year::text ORDER BY fiscal_year) FROM config.number_range WHERE tenant_id = $1 AND document_type = 'internal_order'
		AND next_value > first_value`, []any{p.Tenant.ID}, &moved)
	wantList(t, "the ranges that moved", moved, []string{"2026"})
}

// noDocument is a configuration that cannot be read.
type noDocument struct{}

func (noDocument) Document(context.Context) (*config.Config, int32, error) {
	return nil, 0, errors.New("no document")
}

// zonedTypes is the configuration with orderTypes and company 2000 in a
// time zone of its own.
type zonedTypes string

func (z zonedTypes) Document(context.Context) (*config.Config, int32, error) {
	doc := &config.Config{Companies: []config.Company{{Code: "1000"}, {Code: "2000", TimeZone: string(z)}}}
	orderTypes(doc)
	return doc, 1, nil
}

// noYear is the ledger's calendar without fiscal years.
type noYear struct{ ledger.Calendar }

func (noYear) FiscalYear(context.Context, uuid.UUID, time.Time) (int16, error) {
	return 0, errors.New("no fiscal year")
}

// failingNumbers is a number range port whose reads fail.
type failingNumbers struct{}

func (failingNumbers) Next(context.Context, uuid.UUID, string, int16) (string, error) {
	return "", errors.New("no next number")
}

func (failingNumbers) Within(context.Context, uuid.UUID, string, int16, string) (bool, error) {
	return false, errors.New("no range read")
}

func (failingNumbers) Issues(context.Context, uuid.UUID, []string, string) (string, bool, error) {
	return "", false, errors.New("no drawn ranges read")
}

// TestInternalOrderTypeFailures: a configuration, a time zone, a fiscal
// year or a number range that cannot be read fails the create with the
// cause, never as a refusal of the request.
func TestInternalOrderTypeFailures(t *testing.T) {
	p := typed(t)
	numbers, calendar := configuration.Numbers{}, ledger.Calendar{LegalEntities: tenancy.Directory{}}
	for name, c := range map[string]struct {
		settings        controlling.Settings
		calendar        controlling.Calendar
		numbers         controlling.Numbers
		orderType, code string
		want            string
	}{
		"no configuration":     {noDocument{}, calendar, numbers, "FAIR", "", "no document"},
		"a time zone of none":  {zonedTypes("Nowhere/Zone"), calendar, numbers, "FAIR", "", "today in company 2000"},
		"no fiscal year":       {zonedTypes("UTC"), noYear{calendar}, numbers, "FAIR", "", "no fiscal year"},
		"no next number":       {zonedTypes("UTC"), calendar, failingNumbers{}, "FAIR", "", "no next number"},
		"no range read":        {zonedTypes("UTC"), calendar, failingNumbers{}, "CAPX", "CX1", "no range read"},
		"no drawn ranges read": {zonedTypes("UTC"), calendar, failingNumbers{}, "", "FREE", "no drawn ranges read"},
	} {
		t.Run(name, func(t *testing.T) {
			h := endpoints(t)
			h.Settings, h.Calendar, h.Numbers = c.settings, c.calendar, c.numbers
			req := &gen.InternalOrderCreate{LegalEntityID: p.DE, Name: "Failing", ResponsibleCostCenterID: p.c.Admin}
			if c.orderType != "" {
				req.OrderType = gen.NewOptString(c.orderType)
			}
			if c.code != "" {
				req.Code = gen.NewOptString(c.code)
			}
			err := apitest.InRequest(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
				_, err := h.CreateInternalOrder(ctx, req, gen.CreateInternalOrderParams{})
				return err
			})
			if pr := (*problem.Problem)(nil); err == nil || errors.As(err, &pr) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("create: got %v, want a failure naming %q", err, c.want)
			}
		})
	}
	t.Run("database failures", func(t *testing.T) {
		h := endpoints(t)
		h.Numbers = numbers
		apitest.EveryFailure(t, p.Tenant, p.Tenant.Human, "create an internal order of a type", func(ctx context.Context) error {
			_, err := h.CreateInternalOrder(ctx, &gen.InternalOrderCreate{LegalEntityID: p.DE, OrderType: gen.NewOptString("CAPX"), Code: gen.NewOptString("CX9"),
				Name: "Failing", ResponsibleCostCenterID: p.c.Admin}, gen.CreateInternalOrderParams{})
			return err
		})
	})
	t.Run("database failures of a draw", func(t *testing.T) {
		h := endpoints(t)
		h.Numbers = numbers
		apitest.EveryFailure(t, p.Tenant, p.Tenant.Human, "create an internal order of a drawn type", func(ctx context.Context) error {
			_, err := h.CreateInternalOrder(ctx, &gen.InternalOrderCreate{LegalEntityID: p.DE, OrderType: gen.NewOptString("FAIR"), Name: "Failing",
				ResponsibleCostCenterID: p.c.Admin}, gen.CreateInternalOrderParams{})
			return err
		})
	})
}

// TestInternalOrderTypeDrawPassesTakenCodes: a code an order took before
// its range was drawn from (an order created before the type existed, or
// while it was numbered externally) is passed over by the draw, which
// takes the next free number, so the range never stops on it
// (review:T60q).
func TestInternalOrderTypeDrawPassesTakenCodes(t *testing.T) {
	p := typed(t)
	pgtest.Exec(t, `INSERT INTO controlling.internal_order (tenant_id, id, legal_entity_id, code, name, responsible_cost_center_id, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, 'IO100000', 'Before the type', $3, $4, $4)`, p.Tenant.ID, p.DE, p.c.Admin, p.Tenant.Human.ID)
	drawn, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	want(t, "the drawn code", drawn["code"], any("IO100001"))
	p.Problem(409, "config.number_range_exhausted", "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
}
