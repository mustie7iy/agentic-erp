package procurement_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Supplier quotations in another currency (T82k, ADR-0069 As built T82k).
// Company 2000 keeps its books in EUR; the RFQ asks for 40 chairs and
// 12.5 desks in EUR. The tests' clock is 15 June 2026, the comparison's
// day, on which the average rates are USD→EUR 0.9 (a later 0.95 from 16
// June is not yet valid) and EUR→CHF 1.25, so CHF→EUR at its exact
// reciprocal, 0.8; JPY has none.

// rate records an average rate of the tenant valid from the day.
func (e env) rate(t *testing.T, from, to, day, rate string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', $2, $3, $4, $5::numeric, 'ECB', $6)`, e.Tenant.ID, from, to, day, rate, e.Tenant.Human.ID)
}

// rates records the tests' rates.
func (e env) rates(t *testing.T) {
	t.Helper()
	e.rate(t, "USD", "EUR", "2026-01-01", "0.9")
	e.rate(t, "USD", "EUR", "2026-06-16", "0.95")
	e.rate(t, "EUR", "CHF", "2026-01-01", "1.25")
}

// quotationIn is a supplier's quotation in the currency at the prices.
func quotationIn(supplier uuid.UUID, reference, currency string, prices ...string) string {
	return fmt.Sprintf(`{"supplier_id": %q, "supplier_reference": %q, "valid_until": "2026-12-31", "currency": %q, "items": %s}`,
		supplier, reference, currency, items(prices...))
}

// TestQuotationInAnotherCurrency: a quotation is recorded in the currency
// the supplier quoted in, its amounts in that currency's own minor units
// (none for the yen); one sent without a currency is in the RFQ's, as
// before, and so is one recorded before quotations had their own.
func TestQuotationInAnotherCurrency(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	y, old := e.NewSupplier(t, "BP90000003"), e.NewSupplier(t, "BP90000004")
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", e.chairsAndDesks(), e.Supplier, e.Vendor, y, old), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	t.Run("refused", func(t *testing.T) {
		for name, c := range map[string]struct {
			status            int
			body, code, field string
		}{
			"an unknown currency":     {422, quotationIn(y, "Q", "XXX", price(1, "1.00", "XXX", "")), "procurement.unknown_currency", "currency"},
			"a price in another":      {422, quotationIn(y, "Q", "USD", price(1, "1.00", "EUR", "")), "procurement.currency_mismatch", "items[0].unit_price.currency"},
			"a price sent as the RFQ": {422, quotationBody(y, "Q", price(1, "1.00", "USD", "")), "procurement.currency_mismatch", "items[0].unit_price.currency"},
			"a yen with decimals":     {400, quotationIn(y, "Q", "JPY", price(1, "10.50", "JPY", "")), "request.invalid_amount", "items[0].unit_price.amount"},
		} {
			t.Run(name, func(t *testing.T) {
				p := e.in(t).Problem(c.status, c.code, "POST", path+"/quotations", c.body, "")
				if got := errorFields(p); got != c.field {
					t.Errorf("field errors: got %s, want %s", got, c.field)
				}
			})
		}
	})
	usd, _ := e.Must(201, "POST", path+"/quotations", quotationIn(e.Supplier, "Q-USD", "USD", price(1, "100.00", "USD", ""), price(2, "80.00", "USD", "")), "")
	yen, _ := e.Must(201, "POST", path+"/quotations", quotationIn(y, "Q-JPY", "JPY", price(1, "10000", "JPY", ""), price(2, "8000", "JPY", "")), "")
	eur, _ := e.Must(201, "POST", path+"/quotations", quotationBody(e.Vendor, "Q-EUR", price(1, "95.00", "EUR", ""), price(2, "90.00", "EUR", "")), "")
	for _, c := range []struct {
		q                     map[string]any
		currency, total, item string
	}{{usd, "USD", "5000.00 USD", "4000.00 USD"}, {yen, "JPY", "500000 JPY", "400000 JPY"}, {eur, "EUR", "4925.00 EUR", "3800.00 EUR"}} {
		t.Run("recorded in "+c.currency, func(t *testing.T) {
			if c.q["currency"] != c.currency {
				t.Errorf("currency: got %v, want %s", c.q["currency"], c.currency)
			}
			if got := amountOf(t, c.q, "total"); got != c.total {
				t.Errorf("total: got %s, want %s", got, c.total)
			}
			if got := amountOf(t, apitest.List(t, c.q, "items")[0].(map[string]any), "amount"); got != c.item {
				t.Errorf("item 1's amount: got %s, want %s", got, c.item)
			}
		})
	}
	t.Run("the event in the quotation's currency", func(t *testing.T) {
		recorded := events(t, e, "supplier_quotation_recorded")
		if got := fmt.Sprint(recorded[0]["total"]); got != "map[amount:5000.00 currency:USD]" {
			t.Errorf("the first quotation's event total: got %s, want 5000.00 USD", got)
		}
	})
	t.Run("one recorded before quotations had their own currency is in the RFQ's", func(t *testing.T) {
		// As the release before this column writes it: no currency.
		pgtest.Exec(t, `INSERT INTO procurement.supplier_quotation (tenant_id, id, rfq_id, supplier_id, supplier_reference, valid_until, status,
			created_by, updated_by) VALUES ($1, gen_random_uuid(), $2, $3, 'Q-OLD', '2026-12-31', 'recorded', $4, $4)`, e.Tenant.ID, id(r), old, e.Tenant.Human.ID)
		page, _ := e.in(t).Must(200, "GET", path+"/quotations?supplier_id="+old.String(), "", "")
		if got := apitest.List(t, page, "items")[0].(map[string]any); got["currency"] != "EUR" {
			t.Errorf("the quotation's currency: got %v, want EUR", got["currency"])
		}
	})
}

// TestQuotationCurrencyOfARequisitionsRFQ: an RFQ from a requisition takes
// quotations in its own currency only, the requisition's, which the
// purchase order of its award must be in; naming that currency is
// accepted.
func TestQuotationCurrencyOfARequisitionsRFQ(t *testing.T) {
	e := setupIn2026(t)
	req := e.approvedRequisition(t)
	q, _ := e.Must(201, "POST", "/v1/rfqs", e.sourcingBody(id(req), "", e.Supplier), "")
	path := "/v1/rfqs/" + id(q)
	e.act(t, path, "publish", "")
	p := e.Problem(422, "procurement.rfq_from_requisition", "POST", path+"/quotations", quotationIn(e.Supplier, "Q", "USD", price(1, "1.00", "USD", "")), "")
	if got := errorFields(p); got != "currency" {
		t.Errorf("field errors: got %s, want currency", got)
	}
	got, _ := e.Must(201, "POST", path+"/quotations", quotationIn(e.Supplier, "Q", "EUR", price(1, "1.00", "EUR", "")), "")
	if got["currency"] != "EUR" {
		t.Errorf("currency: got %v, want EUR", got["currency"])
	}
}

// currencyQuoted is an RFQ for chairs and desks inviting Tyrell, Cabot
// and two suppliers more, published and quoted in four currencies:
// Tyrell 5,000.00 USD (4,500.00 EUR: 3,600.00 and 900.00), Cabot 4,925.00
// EUR, the third 5,650.00 CHF (4,520.00 EUR: 3,520.00 and 1,000.00) and
// the fourth 500,000 JPY, which has no rate. It returns the RFQ's path
// and the quotations' ids by currency.
func currencyQuoted(t *testing.T, e env) (string, map[string]string) {
	t.Helper()
	e.rates(t)
	c3, d4 := e.NewSupplier(t, "BP90000003"), e.NewSupplier(t, "BP90000004")
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", e.chairsAndDesks(), e.Supplier, e.Vendor, c3, d4), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	ids := map[string]string{}
	for _, q := range []struct {
		supplier              uuid.UUID
		currency, chair, desk string
	}{{e.Supplier, "USD", "100.00", "80.00"}, {e.Vendor, "EUR", "95.00", "90.00"}, {c3, "CHF", "110.00", "100.00"}, {d4, "JPY", "10000", "8000"}} {
		got, _ := e.Must(201, "POST", path+"/quotations", quotationIn(q.supplier, "Q-"+q.currency, q.currency, price(1, q.chair, q.currency, ""),
			price(2, q.desk, q.currency, "")), "")
		ids[q.currency] = id(got)
	}
	return path, ids
}

// convertedRows are a comparison's rows, each as "number rank total
// converted rate missing | prices", a price as "item:amount=converted"
// with a * when it is marked the lowest; what a row lacks reads <nil>.
func convertedRows(t *testing.T, c map[string]any) []string {
	t.Helper()
	var out []string
	for _, s := range apitest.List(t, c, "suppliers") {
		m := s.(map[string]any)
		converted, rate := "<nil>", "<nil>"
		if m["converted_total"] != nil {
			converted = amountOf(t, m, "converted_total")
		}
		if x, ok := m["exchange_rate"].(map[string]any); ok {
			rate = fmt.Sprintf("%v/%v %v %v from %v", x["from_currency"], x["to_currency"], x["rate_type"], x["rate"], x["valid_from"])
		}
		var prices []string
		for _, p := range apitest.List(t, m, "prices") {
			pm := p.(map[string]any)
			mark, conv := "", "<nil>"
			if pm["lowest"] == true {
				mark = "*"
			}
			if pm["converted_amount"] != nil {
				conv = amountOf(t, pm, "converted_amount")
			}
			prices = append(prices, fmt.Sprintf("%v:%s=%s%s", pm["rfq_item_no"], amountOf(t, pm, "amount"), conv, mark))
		}
		out = append(out, fmt.Sprintf("%v rank %v %s %s %s missing %v | %s", m["supplier_number"], m["rank"], amountOf(t, m, "total"), converted, rate,
			m["exchange_rate_missing"], strings.Join(prices, " ")))
	}
	return out
}

// TestRFQComparisonInTheCompanysCurrency: the quotations are ranked by
// their totals converted into EUR at the average rate of the comparison's
// day, the CHF one at the reciprocal of the EUR→CHF rate; the yen
// quotation, without a rate, is neither converted nor ranked and none of
// its prices is the lowest, and the rest are ranked. The lowest amount of
// each item is the lowest converted one.
func TestRFQComparisonInTheCompanysCurrency(t *testing.T) {
	e := setupIn2026(t)
	path, _ := currencyQuoted(t, e)
	got, _ := e.Must(200, "GET", path+"/comparison", "", "")
	for field, want := range map[string]any{"currency": "EUR", "comparison_currency": "EUR", "rate_type": "average", "as_of": "2026-06-15",
		"answered_count": float64(4), "ranked_count": float64(3)} {
		if got[field] != want {
			t.Errorf("%s: got %v, want %v", field, got[field], want)
		}
	}
	want := []string{
		"BP90000001 rank 1 5000.00 USD 4500.00 EUR USD/EUR average 0.900000000000 from 2026-01-01 missing false | 1:4000.00 USD=3600.00 EUR 2:1000.00 USD=900.00 EUR*",
		"BP90000003 rank 2 5650.00 CHF 4520.00 EUR CHF/EUR average 0.800000000000 from 2026-01-01 missing false | 1:4400.00 CHF=3520.00 EUR* 2:1250.00 CHF=1000.00 EUR",
		"BP90000002 rank 3 4925.00 EUR 4925.00 EUR <nil> missing false | 1:3800.00 EUR=3800.00 EUR 2:1125.00 EUR=1125.00 EUR",
		"BP90000004 rank <nil> 500000 JPY <nil> <nil> missing true | 1:400000 JPY=<nil> 2:100000 JPY=<nil>",
	}
	if rows := convertedRows(t, got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows:\n got %s\nwant %s", strings.Join(rows, "\n     "), strings.Join(want, "\n     "))
	}
	var lowest []string
	for _, it := range apitest.List(t, got, "items") {
		lowest = append(lowest, amountOf(t, it.(map[string]any), "lowest_amount"))
	}
	if strings.Join(lowest, ", ") != "3520.00 EUR, 900.00 EUR" {
		t.Errorf("lowest amounts: got %v, want 3520.00 EUR, 900.00 EUR", lowest)
	}
}

// TestAwardInAnotherCurrency: a quotation without a rate is not awarded,
// naming the pair and the day; the USD quotation ranked first is awarded
// to a purchase order in USD at its prices, as any order in a foreign
// currency, and the event's total is in USD; a CHF quotation of a second
// RFQ is awarded to a contract in CHF.
func TestAwardInAnotherCurrency(t *testing.T) {
	e := setupIn2026(t)
	path, ids := currencyQuoted(t, e)
	p := e.Problem(422, "procurement.quotation_no_exchange_rate", "POST", path+":award", orderAward(ids["JPY"], `, "reason": "R"`), "*")
	if got := fmt.Sprint(p["detail"]); !strings.Contains(got, "from JPY to EUR") || !strings.Contains(got, "2026-06-15") {
		t.Errorf("detail: got %s, want the pair JPY to EUR and the day", got)
	}
	r, _ := e.Must(200, "POST", path+":award", orderAward(ids["USD"], ""), "*")
	o, _ := e.Must(200, "GET", "/v1/purchase-orders/"+fmt.Sprint(r["purchase_order_id"]), "", "")
	if o["currency"] != "USD" || amountOf(t, o, "total_amount") != "5000.00 USD" {
		t.Errorf("the order: got %v %s, want USD 5000.00 USD", o["currency"], amountOf(t, o, "total_amount"))
	}
	if got := amountOf(t, apitest.List(t, o, "items")[0].(map[string]any), "unit_price"); got != "100.00 USD" {
		t.Errorf("the order's first price: got %s, want 100.00 USD", got)
	}
	awarded := events(t, e, "rfq_awarded_to_order")
	if got := fmt.Sprint(awarded[0]["total"]); got != "map[amount:5000.00 currency:USD]" {
		t.Errorf("the award's event total: got %s, want 5000.00 USD", got)
	}
	second := "/v1/rfqs/" + e.publishedRFQ(t, "2026-07-31")
	chf, _ := e.Must(201, "POST", second+"/quotations", quotationIn(e.Vendor, "Q-CHF", "CHF", price(1, "110.00", "CHF", ""), price(2, "100.00", "CHF", "")), "")
	r, _ = e.Must(200, "POST", second+":award", awardBody(id(chf)), "*")
	c, _ := e.Must(200, "GET", "/v1/contracts/"+fmt.Sprint(r["contract_id"]), "", "")
	if c["currency"] != "CHF" || amountOf(t, c, "target_value") != "5650.00 CHF" {
		t.Errorf("the contract: got %v %s, want CHF 5650.00 CHF", c["currency"], amountOf(t, c, "target_value"))
	}
}

// TestRFQComparisonInCurrenciesDatabaseFailures calls the comparison of
// quotations in two currencies with each of its database statements
// failing in turn, the rate's read among them.
func TestRFQComparisonInCurrenciesDatabaseFailures(t *testing.T) {
	e := setupIn2026(t)
	e.rates(t)
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	rfq := uuid.MustParse(e.publishedRFQ(t, "2026-07-31"))
	e.Must(201, "POST", "/v1/rfqs/"+rfq.String()+"/quotations", quotationIn(e.Vendor, "Q-USD", "USD", price(1, "400.00", "USD", "")), "")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "compare quotations in two currencies", func(ctx context.Context) error {
		_, err := h.GetRfqComparison(ctx, gen.GetRfqComparisonParams{ID: rfq})
		return err
	})
}
