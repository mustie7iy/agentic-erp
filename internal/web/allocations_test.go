package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// allocationsStack is the workspace in front of company 2000 with its
// cost centers (fixture.CostCenters: 1000 and 2000, 2026's periods open)
// and 900.00 EUR of office costs on center 1000 in November 2026.
func allocationsStack(t *testing.T) (*stack, string) {
	t.Helper()
	var company string
	// CostCenters gives the tenant's person ledger.cost_center.read itself,
	// and every stack holds tenancy.org.read.
	perms := slices.DeleteFunc(slices.Clone(allocPerms), func(p string) bool { return p == permReadCenters || p == permReadCompanies })
	s := newStack(t, stackOptions{permissions: append(perms, "ledger.entry.post"), seed: func(f fixture.Env) {
		c := f.CostCenters(t, nil)
		company = f.DE.String()
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-11-10", "posting_date": "2026-11-10",
			"currency": "EUR", "header_text": "Office costs", "lines": [
			{"account_id": %q, "amount": {"amount": "900.00", "currency": "EUR"}, "cost_center_id": %q},
			{"account_id": %q, "amount": {"amount": "-900.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "520000"), c.Admin,
			f.Account(t, "2000", "100000")), "")
	}})
	return s, company
}

// allocSender sends the page's form to action with the fields typed, its
// token, key and If-Match the form's own; the calls the page's read made
// are dropped.
func allocSender(t *testing.T, b *browser, rec *recorded) func(page, action string, typed url.Values) (response, url.Values) {
	t.Helper()
	return func(page, action string, typed url.Values) (response, url.Values) {
		t.Helper()
		f := formTo(b.get(page).page(t), action)
		if f == nil {
			t.Fatalf("%s: got no form to %s", page, action)
		}
		rec.take()
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match", "legal_entity_id"} {
			if v := field(f, name); v != "" && typed.Get(name) == "" {
				typed.Set(name, v)
			}
		}
		return b.do(http.MethodPost, action, typed), typed
	}
}

// TestAllocations: against the real API, a key figure is created and its
// values posted for November; a cycle is created that distributes center
// 1000's costs to 2000, run for November, which posts the 900.00 EUR and
// leads to the run; the same form sent again replays the first answer and
// posts nothing more, while a second run of the period is refused in the
// form's words; October had no costs, so nothing is posted; the run is
// reversed, and that form sent again replays too. Each route calls only
// what its inventory lists.
func TestAllocations(t *testing.T) {
	t.Parallel()
	s, company := allocationsStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	send := allocSender(t, b, rec)
	get := func(route, path string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		inventoried(t, route, rec.take())
		return r.page(t)
	}
	get("GET /key-figures/new", "/key-figures/new")
	r, _ := send("/key-figures/new", "/key-figures/new", url.Values{"legal_entity_id": {company}, "code": {"empl"}, "name": {"Employees"},
		"unit": {"EA"}})
	if status(t, "a key figure", r, http.StatusSeeOther); r.location() == "" {
		// The steps below follow the key figure; without it they cannot.
		t.Fatalf("a key figure: got %s", r.page(t).mainText())
	}
	inventoried(t, "POST /key-figures/new", rec.take())
	key := strings.SplitN(r.location(), "?", 2)[0]
	holds(t, "a key figure", get("GET /key-figures/{id}", r.location()).mainText(), "The key figure was created.", "EMPL", "Employees")
	get("GET /key-figures/{id}/post", key+"/post")
	r, _ = send(key+"/post", key+"/post", url.Values{"fiscal_year": {"2026"}, "period": {"11"}, "cost_center": {"2000", "1000"}, "value": {"3", "1.5"}})
	status(t, "values", r, http.StatusSeeOther)
	inventoried(t, "POST /key-figures/{id}/post", rec.take())
	holds(t, "values", get("GET /key-figures/{id}", r.location()).mainText(), "The values were posted.", "2000", "3", "4.5")
	holds(t, "the key figures", get("GET /key-figures", "/key-figures").mainText(), "EMPL")

	form := "/allocation-cycles/new?legal_entity_id=" + company
	get("GET /allocation-cycles/new", form)
	r, _ = send(form, "/allocation-cycles/new", url.Values{"code": {"shared"}, "name": {"Shared services"},
		"kind": {"distribution"}, "share_basis": {"fixed_percentages"}, "sender": {"1000"}, "receiver": {"2000"}, "percentage": {"100"}})
	status(t, "a cycle", r, http.StatusSeeOther)
	inventoried(t, "POST /allocation-cycles/new", rec.take())
	cycle := strings.SplitN(r.location(), "?", 2)[0]
	holds(t, "a cycle", get("GET /allocation-cycles/{id}", r.location()).mainText(), "The cycle was created.", "SHARED", "2000", "100")
	holds(t, "the cycles", get("GET /allocation-cycles", "/allocation-cycles").mainText(), "SHARED", "Shared services")

	get("GET /allocation-cycles/{id}/run", cycle+"/run")
	run, typed := send(cycle+"/run", cycle+"/run", url.Values{"fiscal_year": {"2026"}, "period": {"11"}})
	status(t, "run", run, http.StatusSeeOther)
	inventoried(t, "POST /allocation-cycles/{id}/run", rec.take())
	again := b.do(http.MethodPost, cycle+"/run", typed)
	status(t, "run sent again", again, http.StatusSeeOther)
	if again.location() != run.location() {
		t.Errorf("run sent again: got %q, want the first answer's %q", again.location(), run.location())
	}
	rec.take()
	r, _ = send(cycle+"/run", cycle+"/run", url.Values{"fiscal_year": {"2026"}, "period": {"11"}})
	status(t, "a second run", r, http.StatusConflict)
	holds(t, "a second run", r.page(t).mainText(), "already run for this period")
	inventoried(t, "POST /allocation-cycles/{id}/run", rec.take())
	r, _ = send(cycle+"/run", cycle+"/run", url.Values{"fiscal_year": {"2026"}, "period": {"10"}})
	holds(t, "nothing to post", b.get(r.location()).page(t).mainText(), "Nothing was posted", "2026/10")
	rec.take()

	runPath := strings.SplitN(run.location(), "?", 2)[0]
	holds(t, "the run", get("GET /allocation-runs/{id}", run.location()).mainText(), "The cycle was run and its entry posted.", "900.00", "1000", "2000")
	if p := get("GET /allocation-runs", "/allocation-runs"); strings.Count(p.raw, `href="`+runPath+`"`) != 1 {
		t.Errorf("the runs: got %d links to the run, want 1: the form sent again posted nothing", strings.Count(p.raw, `href="`+runPath+`"`))
	}
	reversed, typed := send(runPath, runPath+"/reverse", url.Values{})
	status(t, "reversed", reversed, http.StatusSeeOther)
	inventoried(t, "POST /allocation-runs/{id}/reverse", rec.take())
	again = b.do(http.MethodPost, runPath+"/reverse", typed)
	status(t, "reversed sent again", again, http.StatusSeeOther)
	inventoried(t, "POST /allocation-runs/{id}/reverse", rec.take())
	holds(t, "reversed", get("GET /allocation-runs/{id}", reversed.location()).mainText(), "The run was reversed.", "Its reversal")
}
