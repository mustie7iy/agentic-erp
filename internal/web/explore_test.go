package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// exploreData is what exploreStack's tenant holds.
type exploreData struct {
	f        fixture.Env
	outsider pgtest.Actor
}

// exploreStack is the workspace in front of a configured tenant whose
// approver explores the figures and maps the processes: company 2000 has
// 500.00 EUR of revenue posted on 15 March 2026 and a parked supplier
// invoice of 5 March 2026 on no order. Another person may list companies
// alone.
func exploreStack(t *testing.T) (*stack, *exploreData) {
	t.Helper()
	d := &exploreData{}
	perms := []string{"ledger.entry.post", permReadEntries, permReadAccounts, permSpendAnalytics, permExploreProcess, permWriteReports}
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		d.f = f
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
			"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"),
			f.Account(t, "2000", "400000")), "")
		account := f.Account(t, "2000", "520000")
		f.SupplierDocument(t, f.DE, f.Supplier, "invoice", "parked", "EUR", "2026-03-05", fixture.InvoiceItem{Net: 100, Account: &account})
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies)
	}})
	return s, d
}

// TestExplorePages: against the real API, the explorer answers company
// 2000's revenue of 2026 by month as the analytics answer it, offers it
// as a saved report and leads from its row to the journal entry behind
// it; the forecast projects it a month ahead; the process map shows the
// parked invoice as an open case and its event log downloads as the API's
// CSV; each page calls only what its inventory lists and stays far below
// a page's weight; a person without the permissions is refused by the
// API on each page.
func TestExplorePages(t *testing.T) {
	t.Parallel()
	s, d := exploreStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	get := func(route, path string, wants ...string) response {
		t.Helper()
		r := b.get(path)
		status(t, route, r, http.StatusOK)
		inventoried(t, route, rec.take())
		if len(r.body) > 100_000 {
			t.Errorf("%s: got a page of %d bytes, want at most 100,000", route, len(r.body))
		}
		if len(wants) > 0 {
			holds(t, route, r.page(t).mainText(), wants...)
		}
		return r
	}
	get("GET /analytics", "/analytics", "Choose a metric to see its figures.", "Revenue (revenue)", "2000")
	r := get("GET /analytics", "/analytics?metric=revenue&dimension=company&dimension=fiscal_month&fiscal_year=2026",
		"Revenue in EUR", "2000 3 500.00 EUR", "Net sales recognized in the general ledger", "Save as report")
	at := strings.Index(r.body, `href="/analytics/documents?`)
	if at < 0 {
		t.Fatalf("the explorer: got no row linked to its documents in %s", r.page(t).mainText())
	}
	docs := strings.ReplaceAll(strings.SplitN(r.body[at+len(`href="`):], `"`, 2)[0], "&amp;", "&")
	r = get("GET /analytics/documents", docs, "Journal entry", "2000", "500.00 EUR")
	if !strings.Contains(r.body, `href="/journal/entries/`) {
		t.Error("the documents: got no link to the journal entry, want one")
	}
	get("GET /analytics/forecast", "/analytics/forecast?metric=revenue&company=2000&grain=month&periods_ahead=1&method=moving_average&window=1",
		"Forecast from 2026-04", "History 500.00 EUR", "Forecast 500.00 EUR")
	company := d.f.DE.String()
	get("GET /process-maps", "/process-maps?legal_entity_id="+company+"&from=2026-03-01&to=2026-03-31", "Cases 1", "Open cases 1", "No activity yet")
	r = b.get("/process-maps/event-log.csv?legal_entity_id=" + company + "&from=2026-03-01&to=2026-03-31")
	status(t, "the event log", r, http.StatusOK)
	inventoried(t, "GET /process-maps/event-log.csv", rec.take())
	if !strings.HasPrefix(strings.TrimPrefix(r.body, "\ufeff"), "case_id,case_kind,case_document_number,activity") {
		t.Errorf("the event log: got %q, want the API's CSV", r.body)
	}

	outsider := s.as(d.outsider)
	r = outsider.get("/analytics?metric=revenue")
	status(t, "the outsider's explorer", r, http.StatusForbidden)
	holds(t, "the outsider's explorer", r.page(t).mainText(), "The figures could not be shown")
	r = outsider.get("/process-maps?legal_entity_id=" + company + "&from=2026-03-01&to=2026-03-31")
	status(t, "the outsider's process map", r, http.StatusForbidden)
	holds(t, "the outsider's process map", r.page(t).mainText(), "The process map could not be shown")
}
