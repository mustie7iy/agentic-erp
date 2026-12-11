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
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestCustomerBudgets holds the customers' pages to ADR-0052 §10's
// budgets at their largest (TestReportBudgets' bounds): HTML of 100 KB at
// most and the workspace's own time at most 30 ms p95 besides the API's,
// against a stub answering at once with full pages: a list of 25
// customers named at length, a customer in five companies with 25 limits
// and 25 sales data, and a limit's page with its page of changes.
func TestCustomerBudgets(t *testing.T) {
	nfr.Measure(t)
	id := uuid.New()
	companies := make([]uuid.UUID, 5)
	for i := range companies {
		companies[i] = uuid.New()
	}
	named := make([]string, customerListSize)
	for i := range named {
		named[i] = strings.Replace(partnerJSON(uuid.New(), fmt.Sprintf("C%08d", i), "A customer named at the length of a long one, Ltd."),
			`"roles":["supplier"]`, `"roles":["customer"]`, 1)
	}
	limits := gen.CustomerCreditLimitPage{NextPageToken: gen.NewOptString("l2")}
	sales := gen.CustomerSalesDataPage{NextPageToken: gen.NewOptString("s2")}
	for range customerListSize {
		limits.Items = append(limits.Items, stubLimit(id, companies[0], gen.NewOptUUID(uuid.New())))
		sales.Items = append(sales.Items, gen.CustomerSalesData{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay,
			LegalEntityID: companies[0], CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: id, CustomerNumber: "C0001", CustomerName: "Northwind",
			PriceGroup: gen.NewOptString("RETAIL"), PriceGroupName: gen.NewOptString("A price group named at length")})
	}
	changes := gen.CreditLimitChangePage{NextPageToken: gen.NewOptString("c2")}
	for range limitChangeSize {
		changes.Items = append(changes.Items, gen.CreditLimitChange{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay,
			LegalEntityID: companies[0], CustomerID: id, Kind: "change", Status: "pending", Limit: eur("6000000.00"),
			LimitBefore: gen.NewOptMoney(eur("5000000.00")), WorkflowRequestID: gen.NewOptUUID(uuid.New()), RequestedBy: uuid.New()})
	}
	exposure := stubExposure(id, companies[0], true)
	one := gen.CustomerCreditLimitPage{Items: limits.Items[:1]}
	entities := make([]string, len(companies))
	for i, c := range companies {
		entities[i] = fmt.Sprintf(`{"id":%q,"code":"3000","name":"A company named at length, GmbH & Co. KG","country_code":"DE","local_currency":"EUR","status":"active"}`, c)
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                               answer(200, meJSON(customerPerms...)),
		"GET /v1/legal-entities":                   answer(200, `{"items":[`+strings.Join(entities, ",")+`]}`),
		"GET /v1/principal-names":                  answer(200, `{"items":[]}`),
		"GET /v1/business-partners":                answer(200, `{"items":[`+strings.Join(named, ",")+`],"next_page_token":"p2"}`),
		"GET /v1/business-partners/" + id.String(): answer(200, customerJSON(id, companies...)),
		"GET /v1/credit-limits":                    answerOf(t, &limits),
		"GET /v1/customer-sales-data":              answerOf(t, &sales),
		"GET /v1/credit-exposure":                  answerOf(t, &exposure),
		"GET /v1/credit-limit-changes":             answerOf(t, &changes),
	}}
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/customers", "/customers/new", customerPath(id), "limit"} {
		if path == "limit" {
			st.routes["GET /v1/credit-limits"] = answerOf(t, &one)
			path = ui.CustomerCreditLimitIn(id.String(), companies[0].String())
		}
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
}
