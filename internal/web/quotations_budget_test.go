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

// TestQuotationBudgets holds the quotation screens to ADR-0052 §10's
// budgets of a page at its largest: HTML of 100 KB at most and the
// workspace's own time at most 30 ms p95 besides the API's, against a
// stub that answers at once with full pages: 25 quotations, a quotation
// of 50 items (the form's most) with a page of revisions, each of two
// items, and a page of orders, a hundred
// customers and a chart of 500 accounts suggested on the forms.
func TestQuotationBudgets(t *testing.T) {
	nfr.Measure(t)
	qs, b, _ := newQuotationStub(t)
	long := stubbedQuotation(qs.open, "open")
	long.CustomerName, long.CompanyName = "A customer named at the length of a long one, Ltd.", "A company named at length, GmbH & Co. KG"
	for len(long.Items) < 50 {
		it := long.Items[len(long.Items)%2]
		it.ItemNo, it.Description = int32(len(long.Items)+1), "An item described at the length of a long description of what is sold"
		long.Items = append(long.Items, it)
	}
	page := &gen.QuotationPage{NextPageToken: gen.NewOptString("n2")}
	revisions := &gen.QuotationRevisionPage{NextPageToken: gen.NewOptString("n2")}
	orders := &gen.SalesOrderPage{NextPageToken: gen.NewOptString("n2")}
	for range quotationPageSize {
		page.Items = append(page.Items, long)
	}
	for range quotationCardSize {
		rev := gen.QuotationRevision{ID: uuid.New(), Revision: 2, QuotationID: qs.open, Version: 2, Reason: gen.NewOptString(strings.Repeat("A reason ", 20)),
			NetAmountBefore: eur("1234567.89"), NetAmountAfter: eur("1234567.89"), ValidUntilBefore: long.ValidUntil, ValidUntilAfter: long.ValidUntil,
			CreatedAt: long.QuotationDate, CreatedBy: uuid.New(), CreatedByName: "A person named at length"}
		for i := range 2 {
			rev.Items = append(rev.Items, gen.QuotationRevisionItem{ItemNo: int32(i + 1), Description: long.Items[i].Description, Change: "changed",
				QuantityBefore: gen.Quantity{Value: "120", Unit: "EA"}, QuantityAfter: gen.Quantity{Value: "150", Unit: "EA"}, UnitPriceBefore: eur("12.50"),
				UnitPriceAfter: eur("12.50"), PriceUnitBefore: 1, PriceUnitAfter: 1, NetAmountBefore: eur("1500.00"), NetAmountAfter: eur("1875.00")})
		}
		revisions.Items = append(revisions.Items, rev)
		orders.Items = append(orders.Items, gen.SalesOrder{ID: uuid.New(), Version: 1, DocumentNumber: "SO100001", OrderDate: long.QuotationDate, Currency: "EUR",
			NetAmount: eur("1234567.89"), Status: "confirmed", CreditBlock: "none", PaymentTermCode: "NT30", Items: []gen.SalesOrderItem{}})
	}
	accounts := make([]string, 500)
	for i := range accounts {
		accounts[i] = accountJSON(i, false)
	}
	customers := make([]string, maxPartnerIDs)
	for i := range customers {
		customers[i] = partnerJSON(uuid.New(), fmt.Sprintf("BP%08d", i), "A customer named at the length of a long one, Ltd.")
	}
	accepted := long
	accepted.ID, accepted.Status = qs.accepted, "accepted"
	qs.st.routes["GET /v1/quotations"] = answerOf(t, page)
	qs.st.routes["GET /v1/quotations/"+qs.open.String()] = answerOf(t, &long)
	qs.st.routes["GET /v1/quotations/"+qs.accepted.String()] = answerOf(t, &accepted)
	qs.st.routes["GET /v1/quotations/"+qs.open.String()+"/revisions"] = answerOf(t, revisions)
	qs.st.routes["GET /v1/quotations/"+qs.accepted.String()+"/revisions"] = answerOf(t, revisions)
	qs.st.routes["GET /v1/sales-orders"] = answerOf(t, orders)
	qs.st.routes["GET /v1/accounts"] = answer(200, `{"items":[`+strings.Join(accounts, ",")+`]}`)
	qs.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+strings.Join(customers, ",")+`]}`)
	for _, path := range []string{"/quotations", quotationPath(qs.open), quotationPath(qs.accepted), "/quotations/new", quotationPath(qs.open) + "/revise"} {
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
