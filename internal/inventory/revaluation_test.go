package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

const revaluations = "/v1/material-revaluations"

// revalued is a page of revaluations as "kind material plant company date
// amount currency invoice?" each, in the list's order.
func (e orderEnv) revalued(t *testing.T, query string) string {
	t.Helper()
	page, _ := e.Must(200, "GET", revaluations+query, "", "")
	var out []string
	for _, r := range rows(t, page, "items") {
		a := r["amount"].(map[string]any)
		out = append(out, fmt.Sprintf("%v %v %v %v %v %v %v %v", r["kind"], r["material_number"], r["plant_code"], r["company_code"], r["posting_date"],
			a["amount"], a["currency"], r["supplier_invoice_id"] != nil))
	}
	return strings.Join(out, "; ")
}

// changePrice changes the material's price in P1 to price in EUR and
// returns the change.
func (e orderEnv) changePrice(t *testing.T, material, price string) map[string]any {
	t.Helper()
	page, _ := e.Must(200, "GET", valuations+"?material_id="+material+"&plant_id="+e.p1.String(), "", "")
	id := rows(t, page, "items")[0]["id"].(string)
	_, tag := e.Must(200, "GET", valuations+"/"+id, "", "")
	changed, _ := e.Must(200, "POST", valuations+"/"+id+":changePrice", mustJSON(t, map[string]any{"price": amount(price)}), tag)
	return changed
}

// TestMaterialRevaluations (V549; ADR-0044 As built V549): the price
// change that revalued the bolt's stock and the part of an invoice's
// price difference the bracket's stock took are listed, each on the day
// its entry was posted, the invoice's posting date and the company's
// today; a price change of no stock revalued nothing and is not listed. A
// valuation's value is what its documents' lines moved and its
// revaluations added. Filtered by material and plant, and paged.
func TestMaterialRevaluations(t *testing.T) {
	e := setupOrders(t)
	nut := e.value(t, e.nut, e.p1, "standard", "0.10")
	po := e.stockOrder(t, "PO-1", "EUR")
	e.receive(t, po, 1, "100", 2, "10")
	if code, inv := e.invoice(t, "", nil, po, "266.50", invoiced{1, "100", "254.00"}, invoiced{2, "10", "12.50"}); code != 200 {
		t.Fatalf("invoice: got %d %v, want 200", code, inv)
	}
	today := e.changePrice(t, e.bolt, "1.50")["last_price_change"].(map[string]any)["posting_date"]
	e.changePrice(t, nut["material_id"].(string), "0.20")
	bracket, bolt := e.materialNumber(t, e.bracket), e.materialNumber(t, e.bolt)
	want := fmt.Sprintf("invoice_difference %s P1 2000 2026-11-02 4.00 EUR true; price_change %s P1 2000 %v 5.00 EUR false", bracket, bolt, today)
	if got := e.revalued(t, ""); got != want {
		t.Errorf("revaluations: got %s, want %s", got, want)
	}
	t.Run("filters", func(t *testing.T) {
		for _, c := range []struct{ name, query, want string }{
			{"the bolt", "?material_id=" + e.bolt, fmt.Sprintf("price_change %s P1 2000 %v 5.00 EUR false", bolt, today)},
			{"plant P1", "?plant_id=" + e.p1.String(), want},
			{"plant P2", "?plant_id=" + e.p2.String(), ""},
		} {
			t.Run(c.name, func(t *testing.T) {
				if got := e.revalued(t, c.query); got != c.want {
					t.Errorf("got %s, want %s", got, c.want)
				}
			})
		}
	})
	t.Run("the valuation's value", func(t *testing.T) { e.valueIsMoved(t, e.bracket, "254.00") })
	t.Run("pages", func(t *testing.T) {
		page, _ := e.Must(200, "GET", revaluations+"?page_size=1", "", "")
		next, _ := e.Must(200, "GET", revaluations+"?page_size=1&page_token="+page["next_page_token"].(string), "", "")
		if got := fmt.Sprint(rows(t, page, "items")[0]["kind"], " ", rows(t, next, "items")[0]["kind"]); got != "invoice_difference price_change" {
			t.Errorf("pages: got %s, want invoice_difference price_change", got)
		}
		e.Problem(400, "request.invalid_order_by", "GET", revaluations+"?order_by=posting_date", "", "")
	})
	t.Run("database failures", func(t *testing.T) { e.revaluationFailures(t) })
}

// valueIsMoved checks the material's valuation in P1 is worth what its
// documents' lines moved and its revaluations added, as the stock as at
// a day adds them up (V549).
func (e orderEnv) valueIsMoved(t *testing.T, material, want string) {
	t.Helper()
	var terms []money.Minor
	exp := 0
	page, _ := e.Must(200, "GET", docs+"?material_id="+material+"&plant_id="+e.p1.String(), "", "")
	for _, d := range rows(t, page, "items") {
		for _, l := range rows(t, d, "lines") {
			// A document names the material when one of its lines does.
			if l["material_id"] == material && l["plant_id"] == e.p1.String() {
				terms = append(terms, minorOf(t, l["amount"], &exp))
			}
		}
	}
	revalued, _ := e.Must(200, "GET", revaluations+"?material_id="+material+"&plant_id="+e.p1.String(), "", "")
	for _, r := range rows(t, revalued, "items") {
		terms = append(terms, minorOf(t, r["amount"], &exp))
	}
	sum, err := money.Sum(terms...)
	if err != nil {
		t.Fatal(err)
	}
	if got := sum.Plain(exp); got != want {
		t.Errorf("what was moved and revalued: got %s, want %s", got, want)
	}
	if got := e.valuation(t, material, e.p1); !strings.Contains(got, " "+want+" ") {
		t.Errorf("the valuation: got %s, want it worth %s", got, want)
	}
}

// minorOf is an amount in its currency's minor units. The contract gives
// an amount with as many digits after the point as its currency has, so
// those digits are the exponent, which minorOf stores in exp.
func minorOf(t *testing.T, a any, exp *int) money.Minor {
	t.Helper()
	s := a.(map[string]any)["amount"].(string)
	if _, digits, ok := strings.Cut(s, "."); ok {
		*exp = len(digits)
	}
	m, err := money.ParseDecimal(s, *exp)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// revaluationFailures calls the list outside a unit of work, with each of
// its statements failing in turn and with a page size it refuses.
func (e orderEnv) revaluationFailures(t *testing.T) {
	t.Helper()
	h := endpoints(t)
	list := func(ctx context.Context) error {
		_, err := h.ListMaterialRevaluations(ctx, gen.ListMaterialRevaluationsParams{MaterialID: gen.NewOptUUID(uuid.MustParse(e.bolt))})
		return err
	}
	if err := list(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "list revaluations", list)
	if p := problem.From(e.inRequest(t, func(ctx context.Context) error {
		_, err := h.ListMaterialRevaluations(ctx, gen.ListMaterialRevaluationsParams{PageSize: gen.NewOptInt32(0)})
		return err
	})); p.Code != "request.invalid_page_size" {
		t.Errorf("page size 0: got %v, want request.invalid_page_size", p)
	}
}
