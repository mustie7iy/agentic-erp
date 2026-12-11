package web

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
)

// fullAgingJSON is a page of the aging at its largest: receivablePageSize
// customers named at length, each in the eight buckets six aging days
// give.
func fullAgingJSON(company uuid.UUID) string {
	m := cashMoney("-1234567.89", "EUR")
	buckets := `{"bucket":"not_due","item_count":1000,"amount":` + m + `}`
	for i := range 6 {
		buckets += fmt.Sprintf(`,{"bucket":"overdue","days_from":%d,"days_to":%d,"item_count":1000,"amount":%s}`, i*30+1, i*30+30, m)
	}
	buckets += `,{"bucket":"no_due_date","item_count":0,"amount":` + m + `}`
	row := func() string {
		return fmt.Sprintf(`{"customer_id":%q,"customer_number":"BP10000042","customer_name":"A customer named at the length of a long one, Ltd.",
			"item_count":1000,"amount":%s,"buckets":[%s]}`, uuid.New(), m, buckets)
	}
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"A company named at length, GmbH & Co. KG","key_date":"2026-12-10",
		"open_on":"now","aging_basis":"net_due_date","group_by":"customer","currency":"EUR","aging_days":[30,60,90,120,150,180],
		"totals":{"customer_count":1000,"item_count":100000,"amount":%s,"buckets":[%s]},"items":[%s],"next_page_token":"t2"}`,
		company, m, buckets, many(receivablePageSize, row))
}

// fullStatementJSON is a page of the statement at its largest:
// receivablePageSize cleared lines with references, in two currencies.
func fullStatementJSON(company, customer uuid.UUID) string {
	m := cashMoney("-1234567.89", "EUR")
	balance := func(c string) string {
		return fmt.Sprintf(`{"currency":%q,"opening":%s,"opening_lc":%s,"debits":%s,"debits_lc":%s,"credits":%s,"credits_lc":%s,"closing":%s,"closing_lc":%s,
			"line_count":1000}`, c, m, m, m, m, m, m, m, m)
	}
	line := func() string {
		return fmt.Sprintf(`{"kind":"item","posting_date":"2026-03-20","document_date":"2026-03-20","document_type":"DZ","fiscal_year":2026,
			"journal_entry_id":%q,"journal_entry_number":"1000004242","line_no":2,"reference":"A reference written at the length of a long one","special_gl":"A",
			"amount":%s,"amount_lc":%s,"open":false,"cleared_on":"2026-03-20","clearing_journal_entry_year":2026,"clearing_journal_entry_id":%q,
			"clearing_journal_entry_number":"1000004243"}`, uuid.New(), m, m, uuid.New())
	}
	return fmt.Sprintf(`{"legal_entity_id":%q,"company_code":"2000","company_name":"A company named at length, GmbH & Co. KG","customer_id":%q,
		"customer_number":"BP10000042","customer_name":"A customer named at the length of a long one, Ltd.","from":"2026-01-01","to":"2026-12-10",
		"currency":"EUR","balances":[%s,%s],"items":[%s],"next_page_token":"s2"}`,
		company, customer, balance("EUR"), balance("USD"), many(receivablePageSize, line))
}

// TestReceivableBudgets holds the aging's and the statement's pages at
// their largest to ADR-0052 §10's budgets: HTML of 100 KB at most, and the
// workspace's own time at most 30 ms p95 besides the API's, measured
// against a stub that answers at once with full pages and five companies.
func TestReceivableBudgets(t *testing.T) {
	nfr.Measure(t)
	company, customer := uuid.New(), uuid.New()
	entities := many(5, func() string {
		return fmt.Sprintf(`{"id":%q,"code":"3000","name":"A company named at length, GmbH & Co. KG","country_code":"DE","local_currency":"EUR","status":"active"}`, uuid.New())
	})
	st := receivablesStub(company, customer)
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+entities+`]}`)
	st.routes["GET /v1/receivables-aging"] = answer(200, fullAgingJSON(company))
	st.routes["GET /v1/customer-account-statement"] = answer(200, fullStatementJSON(company, customer))
	_, b, _ := stubStack(t, st)
	c := "legal_entity_id=" + company.String()
	for _, path := range []string{"/receivables/aging?" + c + "&key_date=2026-12-10&aging_days=30,60,90,120,150,180",
		"/receivables/statement?" + c + "&customer=" + customer.String() + "&from=2026-01-01&to=2026-12-10"} {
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
		t.Logf("%s: %d bytes, median %v, p95 %v", strings.SplitN(path, "?", 2)[0], size, times[len(times)/2], p95)
		if size > 100*1024 {
			t.Errorf("%s: %d bytes of HTML, want at most 100 KB", path, size)
		}
		if budget := nfr.Budget(30 * time.Millisecond); p95 > budget {
			t.Errorf("%s: p95 %v with an API answering at once, want at most %v (30 ms scaled by ERP_BUDGET_SCALE)", path, p95, budget)
		}
	}
}
