package closing_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/closing"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// settlementPermissions are Carla's, who also creates, releases, charges,
// settles and reverses internal orders in these tests.
var settlementPermissions = append(append([]string{}, closePermissions...), "closing.close.sign_off", "ledger.period.lock", "controlling.order.read",
	"controlling.order.write", "controlling.order.release", "controlling.order.settle", "ledger.entry.post")

// withSettlement is withTemplate (company 2000 keeping 0L and 2L) with a
// check task: no internal order left with costs unsettled up to the
// period (ADR-0064 As built T60p).
func withSettlement(doc *config.Config) {
	withTemplate(doc)
	doc.Close.Tasks = append(doc.Close.Tasks,
		config.CloseTask{Code: "SETTLED", Name: "Internal orders settled", Kind: config.CloseCheck, Check: "internal_orders_settled", DueDay: 2})
}

// settlementLines are a settlement check's result: whether it passed and
// its summary, how many orders it counted, then each order it named.
func settlementLines(t *testing.T, task map[string]any) []string {
	t.Helper()
	r := task["check_result"].(map[string]any)
	out := []string{fmt.Sprintf("%v %v (%v orders)", r["passed"], r["summary"], r["internal_orders_count"])}
	for _, x := range apitest.List(t, r, "internal_orders") {
		o := x.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v %v %v", o["internal_order_id"], o["internal_order_code"], o["internal_order_name"], moneyText(o["unsettled"])))
	}
	return out
}

// TestOrdersSettled: the settlement check passes at once for a company
// without internal orders; it fails naming an order holding costs up to
// the period and what it holds, passes once the order is settled up to
// it, and fails again once the settlement is reversed, which blocks the
// sign-off; an order's costs of a later period do not count.
func TestOrdersSettled(t *testing.T) {
	e := fixture.NewWith(t, nil, withSettlement, settlementPermissions...)
	c := e.CostCenters(t, withSettlement)
	us, tag := open(t, e.Client, e.US, 1, "")
	task, _ := e.Must(200, "POST", "/v1/period-closes/"+apitest.String(t, us, "id")+"/tasks/SETTLED:check", "", tag)
	wantLines(t, "company 1000, no internal order", settlementLines(t, task), []string{"true No internal order holds costs unsettled up to 2026/1. (0 orders)"})
	wantFields(t, "nothing unsettled", task, map[string]any{"status": "done"})

	o, _ := e.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": "FAIR", "name": "Trade fair", "responsible_cost_center_id": %q}`,
		e.DE, c.Admin), "")
	order := "/v1/internal-orders/" + apitest.String(t, o, "id")
	e.Must(200, "POST", order+":release", "", `"1"`)
	e.Must(200, "PATCH", order+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id": %q}`, c.Sales), `"2"`)
	charge := func(day, amount string) {
		e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": %q, "posting_date": %q, "currency": "EUR",
			"lines": [{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}, "internal_order_id": %q},
				{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, e.DE, day, day, e.Account(t, "2000", "520000"), amount, o["id"],
			e.Account(t, "2000", "100000"), amount), "")
	}
	charge("2026-01-15", "120.00")
	charge("2026-02-10", "30.00")

	s := signable(t, e, 1)
	failing := "false 1 internal order holds costs unsettled up to 2026/1; settle it first. (1 orders)"
	named := fmt.Sprint(o["id"], " FAIR Trade fair 120.00 EUR")
	got := s.task(t, 200, "SETTLED:check", "")
	wantLines(t, "before the settlement", settlementLines(t, got), []string{failing, named})
	wantFields(t, "before the settlement", got, map[string]any{"status": "open"})

	settled, _ := e.Must(200, "POST", order+":settle", `{"fiscal_year": 2026, "fiscal_period": 1}`, `"3"`)
	got = s.task(t, 200, "SETTLED:check", "")
	wantLines(t, "settled up to January", settlementLines(t, got), []string{"true No internal order holds costs unsettled up to 2026/1. (0 orders)"})
	wantFields(t, "settled up to January", got, map[string]any{"status": "done"})

	e.Must(200, "POST", fmt.Sprint(order, "/settlements/", apitest.Object(t, settled, "settlement")["id"], ":reverse"), "", `"3"`)
	got = s.task(t, 200, "SETTLED:check", "")
	wantLines(t, "the settlement reversed", settlementLines(t, got), []string{failing, named})
	wantFields(t, "the settlement reversed", got, map[string]any{"status": "open"})
	p := e.Problem(409, "closing.checks_failing", "POST", s.path+":signOff", "", s.tag)
	failed := apitest.List(t, p, "failing_checks")
	if len(failed) != 1 {
		t.Fatalf("failing checks: got %v, want one", failed)
	}
	wantFields(t, "the sign-off's failing check", failed[0].(map[string]any), map[string]any{"task_code": "SETTLED", "check": "internal_orders_settled",
		"summary": "1 internal order holds costs unsettled up to 2026/1; settle it first."})
}

// unsettledPort is the controlling context answering n orders holding
// costs, the first two named, or failing.
type unsettledPort struct {
	n   int
	err error
}

func (u unsettledPort) Unsettled(context.Context, uuid.UUID, int16, int16, int) (int, []closing.UnsettledOrder, error) {
	return u.n, []closing.UnsettledOrder{{ID: uuid.Nil, Code: "A", Name: "Order A", Amount: 1}, {ID: uuid.Nil, Code: "B", Name: "Order B", Amount: -250}}, u.err
}

// TestOrdersSettledFailures runs the settlement check with an order
// holding costs, each of its database statements failing in turn; fails
// it when the controlling context does not answer; and counts every order
// the context counts beside the ones it names.
func TestOrdersSettledFailures(t *testing.T) {
	e := fixture.NewWith(t, nil, withSettlement, settlementPermissions...)
	c := e.CostCenters(t, withSettlement)
	got, tag := open(t, e.Client, e.DE, 1, "")
	id := uuid.MustParse(apitest.String(t, got, "id"))
	o, _ := e.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": "FAIR", "name": "Trade fair", "responsible_cost_center_id": %q}`,
		e.DE, c.Admin), "")
	e.Must(200, "POST", fmt.Sprint("/v1/internal-orders/", o["id"], ":release"), "", `"1"`)
	e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-01-15", "posting_date": "2026-01-15", "currency": "EUR",
		"lines": [{"account_id": %q, "amount": {"amount": "10.00", "currency": "EUR"}, "internal_order_id": %q},
			{"account_id": %q, "amount": {"amount": "-10.00", "currency": "EUR"}}]}`, e.DE, e.Account(t, "2000", "520000"), o["id"], e.Account(t, "2000", "100000")), "")
	h := endpoints(t)
	call := func(ctx context.Context) error {
		_, err := h.CheckCloseTask(ctx, gen.CheckCloseTaskParams{ID: id, Code: "SETTLED", IfMatch: tag})
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "SETTLED", call)

	h.Settlement = unsettledPort{err: errors.New("the controlling context is down")}
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, call)
	if err == nil || !strings.Contains(err.Error(), "closing: unsettled internal orders of "+e.DE.String()+": the controlling context is down") {
		t.Errorf("the controlling context failing: got %v, want its error", err)
	}
	h.Settlement = unsettledPort{n: 25}
	var res gen.CheckCloseTaskRes
	err = apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		var err error
		res, err = h.CheckCloseTask(ctx, gen.CheckCloseTaskParams{ID: id, Code: "SETTLED", IfMatch: tag})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r := res.(*gen.CloseTaskHeaders).Response.CheckResult.Value
	var lines []string
	for _, x := range r.InternalOrders {
		lines = append(lines, fmt.Sprintf("%s %s %s %s", x.InternalOrderCode, x.InternalOrderName, x.Unsettled.Amount, x.Unsettled.Currency))
	}
	wantLines(t, "25 orders, two named", append([]string{fmt.Sprintf("%v %s (%v)", r.Passed, r.Summary, r.InternalOrdersCount.Value)}, lines...), []string{
		"false 25 internal orders hold costs unsettled up to 2026/1; settle them first. (25)", "A Order A 0.01 EUR", "B Order B -2.50 EUR"})
}
