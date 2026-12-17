package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// exploreStub is a stub API of a person who runs the analytics, reads
// the process maps and lists company 3000: its answers by route, which
// a test changes, and the bodies and keys of the POSTs used as reads.
type exploreStub struct {
	st      *stubbed
	mu      sync.Mutex
	answers map[string]http.HandlerFunc
	bodies  []string
	keys    []string
	company uuid.UUID
}

// exploreModelJSON is a model of three metrics and three dimensions.
const exploreModelJSON = `{"config_version":3,"model":{"metrics":[{"name":"spend","label":"Spend"},{"name":"stock_quantity","label":"Stock"},
	{"name":"invoice_count","label":"Invoices"}],"dimensions":[{"name":"vendor","label":"Vendor"},{"name":"currency","label":"Currency"},
	{"name":"unit","label":"Unit"}]}}`

// exploreQueryJSON is an answer of spend by vendor and currency: two
// currencies, a figure the API could not compute and a blank vendor;
// derived names the measure's definition derived.
func exploreQueryJSON(derived bool, truncated bool) string {
	def := `{"name":"spend","description":"Net amount of posted supplier invoices."}`
	if derived {
		def = `{"name":"spend","description":"Spend less under contract.","derived":{"op":"subtract","left":"a","right":"b"}}`
	}
	return fmt.Sprintf(`{"config_version":3,"query_id":"q1","columns":[{"name":"vendor","label":"Vendor","kind":"dimension"},
		{"name":"currency","label":"Currency","kind":"dimension"},{"name":"spend","label":"Spend","kind":"measure","type":"money"}],
		"rows":[[{"value":"BP1"},{"value":"EUR"},{"value":"1200.00","currency":"EUR"}],[{"value":""},{"value":"CAD"},{"value":"-50.00","currency":"CAD"}],
		[{"value":"BP2"},{"value":"EUR"},{"value":null}]],"source":"store","as_of":"2026-12-10T08:30:00Z","data_through":"2026-12-09",
		"definitions":[%s],"truncated":%t}`, def, truncated)
}

// exploreMapJSON is a process map of company 3000 in March 2026.
func exploreMapJSON(company uuid.UUID) string {
	return fmt.Sprintf(`{"process":"purchase_to_pay","legal_entity_id":%q,"company_code":"3000","from":"2026-03-01","to":"2026-03-31",
		"case_count":2,"open_case_count":1,"variant_count":2,"activities":[{"activity":"Enter invoice","event_count":2,"case_count":2},
		{"activity":"Audit invoice","event_count":1,"case_count":1}],"pairs":[{"from":"Enter invoice","to":"Post invoice","count":2,"median_seconds":90000}],
		"variants":[{"activities":["Enter invoice","Post invoice"],"case_count":1,"open_case_count":0,"share_percent":"50.00"},
		{"activities":[],"case_count":1,"open_case_count":1,"share_percent":"50.00"}]}`, company)
}

// exploreForecastJSON is a forecast of revenue in euros by month.
const exploreForecastJSON = `{"metric":"revenue","metric_label":"Revenue","type":"money","currency":"EUR","grain":"month","method":"moving_average",
	"window":2,"periods_ahead":1,"history":[{"fiscal_year":2026,"period":8,"label":"2026-08","value":"100.00","currency":"EUR","has_data":true},
	{"fiscal_year":2026,"period":9,"label":"2026-09","value":"0.00","currency":"EUR","has_data":false}],
	"forecast":[{"fiscal_year":2026,"period":10,"label":"2026-10","value":"50.00","currency":"EUR"}],"used":["2026-08","2026-09"],
	"history_total":"100.00","forecast_total":"50.00","basis":"An arithmetic projection, not a statistical forecast.","source":"database",
	"as_of":"2026-12-10T08:30:00Z","data_through":"2026-12-09","config_version":3}`

// exploreDocsJSON is a page of the documents behind a figure: one of each
// kind and one the workspace does not know, with a next page.
func exploreDocsJSON() string {
	var docs []string
	for i, kind := range []string{"journal_entry", "purchase_order", "supplier_invoice", "sales_order", "billing_document", "cash_flow"} {
		docs = append(docs, fmt.Sprintf(`{"kind":%q,"id":%q,"number":"D%d","company":"3000","amount":{"amount":"200.00","currency":"EUR"},"path":"/v1/x"}`,
			kind, uuid.New(), i))
	}
	return `{"measure":"spend","total":{"value":"1200.00","currency":"EUR"},"documents":[` + strings.Join(docs, ",") +
		`],"next_page_token":"n2","source":"database","as_of":"2026-12-10T08:30:00Z","config_version":3}`
}

// newExploreStub is the stub behind a signed-in browser, every answer
// the default until a test changes it.
func newExploreStub(t *testing.T, perms ...string) (*exploreStub, *stack, *browser) {
	t.Helper()
	es := &exploreStub{company: uuid.New()}
	es.answers = map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(append([]string{permSpendAnalytics, permExploreProcess, permReadCompanies}, perms...)...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(es.company, "3000", "Acme Canada", "CA", "CAD")+`]}`),
		"GET /v1/legal-entities/" + es.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"UTC"}`,
			es.company)),
		"GET /v1/analytics-model":      answer(200, exploreModelJSON),
		"POST /v1/analytics-queries":   answer(200, exploreQueryJSON(false, false)),
		"POST /v1/analytics-documents": answer(200, exploreDocsJSON()),
		"POST /v1/analytics-forecasts": answer(200, exploreForecastJSON),
		"GET /v1/process-maps":         answer(200, exploreMapJSON(es.company)),
		"GET /v1/process-event-logs":   exploreLogPages(2),
	}
	es.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key := range es.answers {
		es.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
				es.mu.Lock()
				es.bodies, es.keys = append(es.bodies, string(body)), append(es.keys, r.Header.Get("Idempotency-Key"))
				es.mu.Unlock()
			}
			es.mu.Lock()
			h := es.answers[key]
			es.mu.Unlock()
			h(w, r)
		}
	}
	s, b, _ := stubStack(t, es.st)
	return es, s, b
}

// last is the query of the last call the stub answered.
func (es *exploreStub) last() url.Values {
	es.st.mu.Lock()
	defer es.st.mu.Unlock()
	return es.st.queries[len(es.st.queries)-1]
}

// set changes a route's answer, and forgets what was sent.
func (es *exploreStub) set(key string, h http.HandlerFunc) {
	es.mu.Lock()
	defer es.mu.Unlock()
	es.answers[key], es.bodies, es.keys = h, nil, nil
}

// sent is the last POST's body, decoded, and every key sent so far.
func (es *exploreStub) sent(t *testing.T) (map[string]any, []string) {
	t.Helper()
	es.mu.Lock()
	defer es.mu.Unlock()
	if len(es.bodies) == 0 {
		return nil, nil
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(es.bodies[len(es.bodies)-1]), &v); err != nil {
		t.Fatal(err)
	}
	return v, append([]string(nil), es.keys...)
}

// exploreLogPages are the event log's CSV pages, each with its header,
// the last of pages without a next page.
func exploreLogPages(pages int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if tok := r.URL.Query().Get("page_token"); tok != "" {
			// The stub's own token, written below: it always scans.
			_, _ = fmt.Sscanf(tok, "p%d", &page)
		}
		if page < pages {
			w.Header().Set("Next-Page-Token", fmt.Sprintf("p%d", page+1))
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = fmt.Fprintf(w, "case_id,activity\nc%d,Enter invoice\n", page) // a test's stub: a failed write fails the test's read
	}
}

// busyAnswer is the analytics' 503 when too many queries run at once.
func busyAnswer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "2")
	answer(503, problemJSON(503, "analytics.busy"))(w, r)
}

// TestExploreStubbed: the explorer offers the model's metrics and
// dimensions and the companies by code, and asks nothing more until a
// metric is chosen; then it asks the metric by the dimensions chosen (a
// blank, a repeat and a fourth left out), narrowed to the company's code
// and the year, the largest first, with a new key each time; it shows
// each currency's chart apart, a figure not computed as the dash, every
// row linked to its documents, the cut, the definitions, and the ways to
// a saved report and the forecast; a derived metric's rows have no link.
func TestExploreStubbed(t *testing.T) {
	t.Parallel()
	es, _, b := newExploreStub(t, permWriteReports)
	r := b.get("/analytics")
	status(t, "the explorer", r, http.StatusOK)
	holds(t, "the explorer", r.page(t).mainText(), "Choose a metric to see its figures.", "Spend (spend)", "Vendor (vendor)", "3000 Acme Canada",
		"Forecast a metric")
	if !links(r.page(t))["/analytics/forecast"] {
		t.Error("the explorer without a metric: got no way to the forecast, want its own page offered")
	}
	if body, _ := es.sent(t); body != nil {
		t.Errorf("the explorer without a metric: got a query %v, want none", body)
	}
	path := "/analytics?metric=spend&dimension=vendor&dimension=&dimension=currency&dimension=vendor&dimension=unit&dimension=x&company=3000" +
		"&fiscal_year=2026&desc=true"
	r = b.get(path)
	status(t, "the answer", r, http.StatusOK)
	holds(t, "the answer", r.page(t).mainText(), "Spend in EUR", "Spend in CAD", "BP1 EUR (blank) 1,200.00 EUR", "(blank) CAD (blank) (50.00) CAD", "BP2 EUR (blank) –", "BP1 · EUR · – 1,200.00 EUR",
		"Answered from Analytical store", "Net amount of posted supplier invoices.", "never added together", "Open a row to list")
	for _, want := range []string{`href="/saved-reports/new?desc=true&amp;dimension=vendor&amp;dimension=currency&amp;dimension=unit&amp;metric=spend&amp;order_by=spend"`,
		`href="/analytics/forecast?company=3000&amp;metric=spend"`, `href="/analytics/documents?company=3000&amp;desc=true&amp;dimension=vendor&amp;` +
			`dimension=currency&amp;dimension=unit&amp;fiscal_year=2026&amp;metric=spend&amp;row.currency=EUR&amp;row.vendor=BP1"`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("the answer: got no %s", want)
		}
	}
	body, _ := es.sent(t)
	if got, want := fmt.Sprint(body), "map[by:[vendor currency unit] companies:[3000] desc:true limit:50 measures:[spend] order_by:spend "+
		"where:[map[dim:fiscal_year op:in values:[2026]]]]"; got != want {
		t.Errorf("the query: got %s, want %s", got, want)
	}
	b.get(path)
	if _, keys := es.sent(t); len(keys) != 2 || keys[0] == keys[1] || keys[0] == "" {
		t.Errorf("the keys of two reads: got %q, want two new ones", keys)
	}
	es.set("POST /v1/analytics-queries", answer(200, exploreQueryJSON(true, true)))
	r = b.get("/analytics?metric=spend&dimension=vendor")
	holds(t, "a derived metric", r.page(t).mainText(), "The first 50 rows are shown")
	if strings.Contains(r.body, "/analytics/documents") || strings.Contains(r.body, "Open a row") {
		t.Error("a derived metric: got its rows linked to documents, want none")
	}
}

// TestExploreFigures: a quantity is shown in its unit, a count alone, a
// ratio without a chart; a person who may not save reports is offered
// none.
func TestExploreFigures(t *testing.T) {
	es, _, b := newExploreStub(t)
	cols := func(typ string) string {
		return fmt.Sprintf(`{"config_version":3,"query_id":"q","columns":[{"name":"m","label":"Figure %s","kind":"measure","type":%q,"unit":"KG"}],
			"rows":[[{"value":"2.500000"}]],"source":"database","as_of":"2026-12-10T08:30:00Z","data_through":"","definitions":[],"truncated":false}`, typ, typ)
	}
	for name, tc := range map[string]struct {
		typ, want string
		chart     bool
	}{
		"a quantity": {"quantity", "2.500000 KG", true},
		"a count":    {"count", "2.500000", true},
		"a ratio":    {"ratio", "2.500000", false},
	} {
		t.Run(name, func(t *testing.T) {
			es.set("POST /v1/analytics-queries", answer(200, cols(tc.typ)))
			r := b.get("/analytics?metric=m")
			status(t, name, r, http.StatusOK)
			holds(t, name, r.page(t).mainText(), tc.want)
			if got := strings.Contains(r.body, "erp-chart"); got != tc.chart {
				t.Errorf("%s: got a chart %t, want %t", name, got, tc.chart)
			}
			if strings.Contains(r.body, "/saved-reports/new") {
				t.Errorf("%s: got the way to a saved report, want none without the permission", name)
			}
		})
	}
	es.set("POST /v1/analytics-queries", answer(200, `{"config_version":3,"query_id":"q","columns":[],"rows":[],"source":"database",
		"as_of":"2026-12-10T08:30:00Z","data_through":"","definitions":[],"truncated":false}`))
	holds(t, "no column", b.get("/analytics?metric=m").page(t).mainText(), "Nothing in this selection")
}

// TestExploreRefused: a year that is none is said without a query; the
// API's refusals are the page's, in the explorer's words, too many
// queries at once said with its status; an API that fails is the page
// for that.
func TestExploreRefused(t *testing.T) {
	es, _, b := newExploreStub(t)
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		path   string
		status int
		want   string
	}{
		"a year that is none": {nil, "/analytics?metric=spend&fiscal_year=next", 422, "Enter the fiscal year as four digits"},
		"the query refused": {answer(422, problemJSON(422, "analytics.invalid_query")), "/analytics?metric=spend", 422,
			"The figures could not be shown The analytics refused this query"},
		"a read refused": {answer(403, problemJSON(403, "identity.permission_missing")), "/analytics?metric=spend", 403,
			"The figures are read from the documents behind the metric."},
		"a code of its own": {answer(409, problemJSON(409, "x.other")), "/analytics?metric=spend", 409, "Stubbed"},
		"busy":              {busyAnswer, "/analytics?metric=spend", 503, "The analytics are busy."},
		"the API fails":     {answer(500, problemJSON(500, "platform.internal")), "/analytics?metric=spend", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.answer != nil {
				es.set("POST /v1/analytics-queries", tc.answer)
			}
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if strings.Contains(r.body, "What the figures cover") {
				t.Errorf("%s: got figures, want none", name)
			}
		})
	}
}

// TestExploreDocumentsStubbed: the documents' page asks for the row the
// address names, a page at a time with a new key, and links each
// document to its page by its kind, the next page and the way back; an
// address without a metric is refused without asking; the API's refusal
// of a derived metric is said in the page's words; an API that fails is
// the page for that.
func TestExploreDocumentsStubbed(t *testing.T) {
	es, _, b := newExploreStub(t)
	r := b.get("/analytics/documents?metric=spend&dimension=vendor&dimension=currency&row.vendor=BP1&page=t1")
	status(t, "the documents", r, http.StatusOK)
	holds(t, "the documents", r.page(t).mainText(), "vendor BP1", "currency (blank)", "Figure 1,200.00 EUR", "D0 Journal entry 3000 200.00 EUR",
		"Billing document", "D5 cash_flow")
	for _, want := range []string{`href="/journal/entries/`, `href="/purchasing/orders/`, `href="/invoices/`, `href="/sales-orders/`,
		`href="/billing/`, `page=n2`, `href="/analytics?dimension=vendor&amp;dimension=currency&amp;metric=spend"`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("the documents: got no %s", want)
		}
	}
	body, keys := es.sent(t)
	if got, want := fmt.Sprint(body), "map[measure:spend query:map[by:[vendor currency] desc:<nil> measures:[spend]] row:map[currency: vendor:BP1]]"; !strings.HasPrefix(got,
		"map[measure:spend") || !strings.Contains(got, "row:map[currency: vendor:BP1]") {
		t.Errorf("the drill: got %s, want %s", got, want)
	}
	if len(keys) != 1 || keys[0] == "" {
		t.Errorf("the drill's key: got %q, want one", keys)
	}
	if q := es.last(); q.Get("page_token") != "t1" || q.Get("page_size") != "25" {
		t.Errorf("the drill's page: got %v, want the token and 25", q)
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		path   string
		status int
		want   string
	}{
		"no metric":      {nil, "/analytics/documents", 400, "A filter in the address is not valid."},
		"a year not one": {nil, "/analytics/documents?metric=spend&fiscal_year=x", 400, "A filter in the address is not valid."},
		"a derived one":  {answer(422, problemJSON(422, "analytics.invalid_query")), "/analytics/documents?metric=spend", 422, "cannot be listed"},
		"busy":           {busyAnswer, "/analytics/documents?metric=spend", 503, "The analytics are busy."},
		"the API fails":  {answer(500, problemJSON(500, "platform.internal")), "/analytics/documents?metric=spend", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.answer != nil {
				es.set("POST /v1/analytics-documents", tc.answer)
			}
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// TestExploreForecastStubbed: the forecast's form offers the model's
// metrics with its defaults and asks nothing until a metric is chosen;
// it asks for the metric of the company with the settings typed, the
// window for the moving average alone; it shows the totals, the periods
// used and the API's words; a setting the API does not offer or a number
// out of range is said without asking; the API's refusals are said in the
// page's words.
func TestExploreForecastStubbed(t *testing.T) {
	es, _, b := newExploreStub(t)
	r := b.get("/analytics/forecast")
	status(t, "the form", r, http.StatusOK)
	holds(t, "the form", r.page(t).mainText(), "Choose a metric to forecast.", "Spend (spend)")
	if !strings.Contains(r.body, `name="periods_ahead" type="text" value="3"`) {
		t.Error("the form: got no default of three periods ahead")
	}
	r = b.get("/analytics/forecast?metric=revenue&company=3000&grain=month&periods_ahead=1&method=moving_average&window=2")
	status(t, "the forecast", r, http.StatusOK)
	holds(t, "the forecast", r.page(t).mainText(), "History 100.00 EUR", "Forecast 50.00 EUR", "Periods used 2026-08, 2026-09", "Revenue in EUR",
		"No data, counted as zero", "An arithmetic projection, not a statistical forecast.", "Moving average")
	body, _ := es.sent(t)
	if got, want := fmt.Sprint(body), "map[companies:[3000] grain:month method:moving_average metric:revenue periods_ahead:1 window:2]"; got != want {
		t.Errorf("the request: got %s, want %s", got, want)
	}
	b.get("/analytics/forecast?metric=revenue&grain=year&periods_ahead=2&method=same_period_last_year&window=")
	if body, _ = es.sent(t); fmt.Sprint(body) != "map[grain:year method:same_period_last_year metric:revenue periods_ahead:2]" {
		t.Errorf("the request by last year: got %v, want no window and no company", body)
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		path   string
		status int
		want   string
	}{
		"a grain not offered":  {nil, "/analytics/forecast?metric=revenue&grain=week", 400, "A filter in the address is not valid."},
		"periods out of range": {nil, "/analytics/forecast?metric=revenue&periods_ahead=40&window=x", 422, "Type a whole number from 1 to 36."},
		"a ratio": {answer(422, problemJSON(422, "analytics.forecast_ratio")), "/analytics/forecast?metric=share", 422,
			"The forecast could not be made A ratio cannot be forecast"},
		"busy":          {busyAnswer, "/analytics/forecast?metric=revenue", 503, "The analytics are busy."},
		"the API fails": {answer(500, problemJSON(500, "platform.internal")), "/analytics/forecast?metric=revenue", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.answer != nil {
				es.set("POST /v1/analytics-forecasts", tc.answer)
			}
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// TestExploreProcessStubbed: the process map opens on the first company
// for its year to its date today, or the workspace's when that cannot be
// told; it shows the counts, the activities in the person's words (one
// the workspace does not know as the API names it) and the way to the
// event log; a company that is no id or a date that is none is said
// without asking; the API's refusal of the period is said in the page's
// words.
func TestExploreProcessStubbed(t *testing.T) {
	es, s, b := newExploreStub(t)
	r := b.get("/process-maps")
	status(t, "the map", r, http.StatusOK)
	holds(t, "the map", r.page(t).mainText(), "Cases 2", "Open cases 1", "Variants 2", "Enter invoice 2 2", "Audit invoice 1 1",
		"Enter invoice Post invoice 2 1 d 1 h", "Enter invoice → Post invoice 1 0 50.00%", "No activity yet")
	if q := es.last(); q.Get("from") != "2026-01-01" || q.Get("to") != "2026-11-03" || q.Get("process") != "purchase_to_pay" {
		t.Errorf("the map's period: got %v, want the company's year to its date today", q)
	}
	if want := `href="/process-maps/event-log.csv?from=2026-01-01&amp;legal_entity_id=` + es.company.String() + `&amp;to=2026-11-03"`; !strings.Contains(r.body,
		want) {
		t.Errorf("the map: got no %s", want)
	}
	es.set("GET /v1/legal-entities/"+es.company.String()+"/today", answer(500, problemJSON(500, "platform.internal")))
	b.get("/process-maps")
	if q, year := es.last(), s.clock.Now().Year(); q.Get("from") != fmt.Sprintf("%d-01-01", year) {
		t.Errorf("the map without the company's date: got %v, want the workspace's year %d", q, year)
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		path   string
		status int
		want   string
	}{
		"a company not an id": {nil, "/process-maps?legal_entity_id=x&from=2026-03-01&to=2026-03-31", 400, "A filter in the address is not valid."},
		"a date that is none": {nil, "/process-maps?from=x&to=2026-03-31", 422, "Enter a date"},
		"a period refused": {answer(422, problemJSON(422, "request.validation_failed")), "/process-maps?from=2025-01-01&to=2026-03-31", 422,
			"The process map could not be shown The period must end on or after its first day"},
		"the API fails": {answer(500, problemJSON(500, "platform.internal")), "/process-maps", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.answer != nil {
				es.set("GET /v1/process-maps", tc.answer)
			}
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// TestExploreNoCompany: a person who may not list companies is asked to
// choose one, and nothing is mapped.
func TestExploreNoCompany(t *testing.T) {
	t.Parallel()
	es, _, b := newExploreStub(t)
	es.set("GET /v1/me", answer(200, meJSON(permExploreProcess)))
	r := b.get("/process-maps")
	status(t, "no company", r, http.StatusOK)
	holds(t, "no company", r.page(t).mainText(), "Choose a company to map its purchase to pay.")
	if strings.Contains(r.body, `id="process-company"`) {
		t.Error("no company: got a choice of companies, want none")
	}
}

// TestExploreEventLogStubbed: the event log is every page of the API's
// CSV in one file, its header once; an address that names no company or
// period is refused without asking; the API's refusal is a page of its
// own; a log of more pages than a download holds is said rather than cut
// short.
func TestExploreEventLogStubbed(t *testing.T) {
	es, _, b := newExploreStub(t)
	q := url.Values{"legal_entity_id": {es.company.String()}, "from": {"2026-03-01"}, "to": {"2026-03-31"}}
	r := b.get("/process-maps/event-log.csv?" + q.Encode())
	status(t, "the log", r, http.StatusOK)
	if want := "case_id,activity\nc1,Enter invoice\nc2,Enter invoice\n"; r.body != want {
		t.Errorf("the log: got %q, want %q", r.body, want)
	}
	if got := r.header.Get("Content-Disposition"); got != `attachment; filename="event-log-2026-03-01-2026-03-31.csv"` {
		t.Errorf("the log's name: got %q", got)
	}
	last := es.last()
	if last.Get("format") != "csv" || last.Get("page_size") != "500" || last.Get("page_token") != "p2" {
		t.Errorf("the log's last page: got %v, want csv, 500 cases and the token", last)
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		query  string
		status int
		want   string
	}{
		"no company":    {nil, "from=2026-03-01&to=2026-03-31", 400, "A filter in the address is not valid."},
		"no period":     {nil, "legal_entity_id=" + es.company.String(), 400, "A filter in the address is not valid."},
		"refused":       {answer(422, problemJSON(422, "request.validation_failed")), q.Encode(), 422, "The event log could not be downloaded"},
		"too many":      {exploreLogPages(1000), q.Encode(), 422, "more cases than one download holds"},
		"the API fails": {answer(500, problemJSON(500, "platform.internal")), q.Encode(), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.answer != nil {
				es.set("GET /v1/process-event-logs", tc.answer)
			}
			r := b.get("/process-maps/event-log.csv?" + tc.query)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// TestExploreWhoAmIDown: every page of the lane is the page for an API
// that fails when the person cannot be read.
func TestExploreWhoAmIDown(t *testing.T) {
	es, _, b := newExploreStub(t)
	es.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	for _, path := range []string{"/analytics", "/analytics/documents?metric=spend", "/analytics/forecast", "/process-maps", "/process-maps/event-log.csv"} {
		t.Run(path, func(t *testing.T) {
			status(t, path, b.get(path), http.StatusServiceUnavailable)
		})
	}
}
