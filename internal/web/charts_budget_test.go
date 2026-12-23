package web

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/nfr"
)

// chartLongName is a name at the length of a long one, so that every
// chart's labels and tooltips are at their largest.
const chartLongName = "A supplier named at the length of a long one, Trading LLC"

// pageBudget requests the page twenty times and holds it to ADR-0052
// §10's budgets: HTML of 100 KB at most and the workspace's own time at
// most 30 ms p95 against a stub that answers at once.
func pageBudget(t *testing.T, b *browser, path string) {
	t.Helper()
	var times []time.Duration
	size := 0
	for range 20 {
		start := time.Now()
		r := b.get(path)
		times = append(times, time.Since(start))
		if r.status != http.StatusOK {
			t.Fatalf("%s: got %d", path, r.status)
		}
		size = len(r.body)
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("%s: %d bytes, median %v, p95 %v", path, size, times[len(times)/2], p95)
	if size > 100*1024 {
		t.Errorf("%s: %d bytes of HTML, want at most 100 KB", path, size)
	}
	if budget := nfr.Budget(30 * time.Millisecond); p95 > budget {
		t.Errorf("%s: p95 %v with an API answering at once, want at most %v (30 ms scaled by ERP_BUDGET_SCALE)", path, p95, budget)
	}
}

// chartForecastJSON is a forecast of three currencies over thirteen
// weeks, each with twelve top liquidity items (a generous top level of a
// liquidity item hierarchy), more than a Sankey draws one by one
// (ui.sankeyItems): the chart's part of the page stays the same however
// many items there are, while the items' own table grows with them.
func chartForecastJSON(company uuid.UUID) string {
	var buckets, currencies []string
	start := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for i := range 13 {
		from := start.AddDate(0, 0, 7*i)
		buckets = append(buckets, fmt.Sprintf(`{"grain":"week","start":%q,"end":%q}`, from.Format(time.DateOnly), from.AddDate(0, 0, 6).Format(time.DateOnly)))
	}
	for _, cur := range []string{"AED", "EUR", "USD"} {
		m := func(amount string) string { return cashMoney(amount, cur) }
		var periods, items []string
		for i := range 13 {
			periods = append(periods, fmt.Sprintf(`{"start":%q,"flows":[],"total":%s,"closing":%s}`, start.AddDate(0, 0, 7*i).Format(time.DateOnly),
				m("-123456789.12"), m("-987654321.98")))
		}
		for i := range 12 {
			amount := fmt.Sprintf("%d123456.78", i+1)
			if i%2 == 1 {
				amount = "-" + amount
			}
			items = append(items, fmt.Sprintf(`{"liquidity_item":"ITEM%02d","name":"A liquidity item named at length %d","level":0,"buckets":[],"total":%s,
				"beyond":%s,"flows":[]}`, i, i, m(amount), m("0.00")))
		}
		currencies = append(currencies, fmt.Sprintf(`{"currency":%q,"opening":{"amount":%s,"banks":3,"stale":false,"gap":false},"buckets":[%s],
			"total":%s,"beyond":{"amount":%s,"count":4},"blocked":{"amount":%s,"count":3},"blocked_receipts":{"amount":%s,"count":0},"items":[%s]}`,
			cur, m("12345678.90"), strings.Join(periods, ","), m("-350.50"), m("12.00"), m("-75.00"), m("0.00"), strings.Join(items, ",")))
	}
	return fmt.Sprintf(`{"legal_entity_id":%q,"read_date":"2026-12-10","time_zone":"Asia/Dubai","min_certainty":"expected","include_blocked":true,
		"buckets":[%s],"currencies":[%s],"term_exceptions":{"count":0,"sales_orders":[]}}`, company, strings.Join(buckets, ","), strings.Join(currencies, ","))
}

// chartSpendStub is the spend dashboard at its largest: the 25 suppliers
// and 60 months it asks for at most, in euros.
func chartSpendStub(company uuid.UUID) *stubbed {
	parts := []string{"spend", "spend_under_contract", "spend_off_contract"}
	var vendors, months [][]string
	for i := range spendVendorRows {
		vendors = append(vendors, []string{fmt.Sprintf("BP%06d", 100000+i), chartLongName, "EUR", fmt.Sprintf("%d999999.99", 25-i), "1.00", "2.00"})
	}
	for i := range spendMonthRows {
		months = append(months, []string{"EUR", fmt.Sprint(2022 + i/12), fmt.Sprint(i%12 + 1), "1999999.99", "999999.99"})
	}
	q := &spendQueriesStub{
		totals:  answer(200, spendResultJSON("database", append([]string{"currency"}, parts...), []string{"EUR", "1999999.99", "999999.99", "1000000.00"})),
		vendors: answer(200, spendResultJSON("store", append([]string{"vendor", "vendor_name", "currency"}, parts...), vendors...)),
		months:  answer(200, spendResultJSON("store", []string{"currency", "fiscal_year", "fiscal_month", "spend", "spend_under_contract"}, months...)),
	}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permSpendAnalytics, permReadCompanies, permReadSuppliers)),
		"GET /v1/legal-entities":     answer(200, `{"items":[`+companyJSON(company, "3000", "Acme FZE", "AE", "AED")+`]}`),
		"POST /v1/analytics-queries": q.ServeHTTP,
	}}
}

// chartDeliveryJSON is the performance of a hundred suppliers of one
// material at a plant, each with a planned lead time.
func chartDeliveryJSON(plant, material uuid.UUID) string {
	rows := make([]string, 100)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"supplier_id":%q,"supplier_number":"BP%06d","supplier_name":%q,"receipts":40,"dated_receipts":40,"on_time_receipts":30,
			"on_time_percent":75,"planned_lead_days":%d,"observed_lead_days":%d,"last_receipt_date":"2026-11-20","history":"measured"}`,
			uuid.New(), 100000+i, chartLongName, 5+i%20, 3+i%30)
	}
	return fmt.Sprintf(`{"plant_id":%q,"plant_code":"P100","plant_name":"Toronto plant","legal_entity_id":%q,"material_id":%q,"from":"2025-12-11",
		"to":"2026-12-10","min_receipts":3,"suppliers":[%s],"totals":{"receipts":4000,"dated_receipts":4000,"on_time_receipts":3000,"on_time_percent":75,
		"planned_lead_days":5,"observed_lead_days":7}}`, plant, uuid.New(), material, strings.Join(rows, ","))
}

// chartProcessMapJSON is a process map of thirty activities, every pair
// of them, and the ten variants the API gives at most, the first through
// every activity.
func chartProcessMapJSON(company uuid.UUID) string {
	var activities, pairs, names []string
	for i := range 30 {
		name := fmt.Sprintf("An activity named at length %02d", i)
		names = append(names, fmt.Sprintf("%q", name))
		activities = append(activities, fmt.Sprintf(`{"activity":%q,"event_count":%d,"case_count":%d}`, name, 9000-i, 9000-100*i))
		if i > 0 {
			pairs = append(pairs, fmt.Sprintf(`{"from":%s,"to":%q,"count":%d,"median_seconds":90000}`, names[i-1], name, 9000-100*i))
		}
	}
	variants := make([]string, 10)
	for i := range variants {
		variants[i] = fmt.Sprintf(`{"activities":[%s],"case_count":900,"open_case_count":10,"share_percent":"10.00"}`, strings.Join(names[:30-i], ","))
	}
	return fmt.Sprintf(`{"process":"purchase_to_pay","legal_entity_id":%q,"company_code":"3000","from":"2026-03-01","to":"2026-03-31","case_count":9000,
		"open_case_count":100,"variant_count":120,"activities":[%s],"pairs":[%s],"variants":[%s]}`, company, strings.Join(activities, ","),
		strings.Join(pairs, ","), strings.Join(variants, ","))
}

// chartProfitability is the profitability report's page at its largest:
// the 25 segments it asks for at most.
func chartProfitability(x coReportStub) *gen.ProfitabilityReport {
	r := x.profitability()
	r.NextPageToken = gen.NewOptString("t2")
	r.Items = nil
	for i := range coReportPageSize {
		r.Items = append(r.Items, gen.ProfitabilityRow{CustomerID: uuid.New(), CustomerNumber: fmt.Sprintf("BP%06d", 100000+i), CustomerName: chartLongName,
			ItemKey: gen.NewOptString(fmt.Sprintf("K-%d", i)), GrossValue: eur("1234567.89"), Discounts: eur("50.00"), CreditMemos: eur("20.00"),
			NetRevenue: eur(fmt.Sprintf("%d34567.89", i+1)), CostOfSales: eur("400.00"), Margin: eur(fmt.Sprintf("-%d4567.89", i+1))})
	}
	return r
}

// chartLeases are the lease contracts' first page at its largest: the 25
// contracts it asks for at most, each of 120 payments.
func chartLeases(t *testing.T, x leaseStub) string {
	t.Helper()
	items := make([]string, leasePageSize)
	for i := range items {
		items[i] = leaseContractJSON(t, x, []string{"draft", "active", "ended"}[i%3], 120)
	}
	return `{"items":[` + strings.Join(items, ",") + `],"next_page_token":"c2"}`
}

// TestChartBudgets holds each page that draws one of the design system's
// complex charts (ADR-0085) to ADR-0052 §10's budgets at its largest:
// HTML of 100 KB at most and 30 ms p95 of the workspace's own time.
func TestChartBudgets(t *testing.T) {
	nfr.Measure(t)
	company := uuid.New()
	t.Run("cash forecast", func(t *testing.T) {
		st := cashStub(company, uuid.New())
		st.routes["GET /v1/liquidity-forecast"] = answer(200, chartForecastJSON(company))
		_, b, _ := stubStack(t, st)
		pageBudget(t, b, "/cash/forecast?legal_entity_id="+company.String()+"&grain=week&to=2027-03-31")
	})
	t.Run("spend", func(t *testing.T) {
		_, b, _ := stubStack(t, chartSpendStub(company))
		pageBudget(t, b, "/purchasing/spend?fiscal_year=2026&legal_entity_id="+company.String())
	})
	t.Run("delivery performance", func(t *testing.T) {
		d := newDeliveryStub(permReadOrders, permReadCompanies, permReadMaterials, permReadSuppliers)
		d.routes["GET /v1/supplier-delivery-performance"] = answer(200, chartDeliveryJSON(d.plant, d.m100))
		_, b, _ := stubStack(t, d.stubbed)
		pageBudget(t, b, "/purchasing/delivery-performance?material=M-100&from=2025-12-11&to=2026-12-10&plant_id="+d.plant.String())
	})
	t.Run("process map", func(t *testing.T) {
		es, _, b := newExploreStub(t)
		es.set("GET /v1/process-maps", answer(200, chartProcessMapJSON(es.company)))
		pageBudget(t, b, "/process-maps")
	})
	t.Run("profitability", func(t *testing.T) {
		x := newCoReportStub()
		st := x.stub(t)
		st.routes["GET /v1/profitability-report"] = answerOf(t, chartProfitability(x))
		_, b, _ := stubStack(t, st)
		pageBudget(t, b, "/profitability")
	})
	t.Run("leases", func(t *testing.T) {
		x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
		routes := leaseRoutes(t, x, leaseAll, map[string]http.HandlerFunc{"GET /v1/lease-contracts": answer(200, chartLeases(t, x))})
		_, b, _ := stubStack(t, &stubbed{routes: routes})
		pageBudget(t, b, "/leases")
	})
}
