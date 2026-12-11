package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// cashData is what cashStack's tenant holds.
type cashData struct {
	f        fixture.Env
	outsider pgtest.Actor // may read companies alone
}

// cashStack is the workspace in front of a configured tenant whose
// approver reads cash: company 2000 has house bank MAIN (EUR) without a
// statement, and owes its supplier an invoice of EUR 119.00 that was due
// in April, which the forecast expects to be paid; another person may
// read companies and nothing of cash.
func cashStack(t *testing.T) (*stack, *cashData) {
	t.Helper()
	d := &cashData{}
	s := newStack(t, stackOptions{permissions: []string{permReadCashPosition, permReadCashForecast, permReadStatements, permReadEntries,
		"payables.invoice.read", "payables.invoice.capture", "payables.invoice.post"}, seed: func(f fixture.Env) {
		d.f = f
		f.HouseBank(t)
		f.Payable(t, f.Supplier, "INV-1", "100.00", "19.00", "119.00")
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies)
	}})
	return s, d
}

// TestCashPages: against the real API, the cash position shows the
// company's house bank, whose opening balance without a statement is said
// to be out of date; the forecast expects the open invoice's payment in
// its currency and leads to its flow, which names the supplier and the
// entry; each page calls only the operations its inventory lists; a
// person without the cash permissions is refused on each page, by the
// API.
func TestCashPages(t *testing.T) {
	t.Parallel()
	s, d := cashStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	company := "?legal_entity_id=" + d.f.DE.String()

	pos := b.get("/cash" + company)
	status(t, "the position", pos, http.StatusOK)
	holds(t, "the position", pos.page(t).mainText(), "Cash position", "MAIN •••• 3000 EUR", "Statement out of date", "0.00 EUR")
	inventoried(t, "GET /cash", rec.take())

	fc := b.get("/cash/forecast" + company)
	status(t, "the forecast", fc, http.StatusOK)
	forecast := fc.page(t)
	holds(t, "the forecast", forecast.mainText(), "Liquidity forecast", "Balance at period end in EUR", "(119.00) EUR", "Not counted")
	inventoried(t, "GET /cash/forecast", rec.take())

	flows := ""
	for _, a := range forecast.all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, "/cash/forecast/flows?") && strings.Contains(href, "unclassified=true") {
			flows = href
		}
	}
	if flows == "" {
		t.Fatal("the forecast: no link to the flows no rule classifies")
	}
	fl := b.get(flows)
	status(t, "the flows", fl, http.StatusOK)
	holds(t, "the flows", fl.page(t).mainText(), "Forecast flows", "1 flow", "Supplier open items Expected", "Journal entry", "(119.00) EUR (119.00) EUR",
		"Total of the shares counted (119.00) EUR")
	inventoried(t, "GET /cash/forecast/flows", rec.take())

	outsider := s.as(d.outsider)
	for _, path := range []string{"/cash" + company, "/cash/forecast" + company, "/cash/forecast/flows" + company + "&currency=EUR"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), "You do not have the permission this needs.")
	}
}
