package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// writeDownStub is a stub API holding a valuation of material M1 in plant
// P100 of company 2000, a net realisable value entered for it, a computed
// run and a posted one with their lines. Each route can be set to answer
// otherwise (routes), and sent keeps the writes' bodies by route.
type writeDownStub struct {
	st                         *stubbed
	valuation, computed, final uuid.UUID
	company, entry             uuid.UUID
	mu                         sync.Mutex
	sent                       map[string]string
}

// writeDownPerms are every permission the screens hide by.
var writeDownPerms = []string{permValuationRead, permValuationWrite, permReadCompanies, permReadEntries}

// stubbedWriteDown is a run of company 2000 in the status.
func stubbedWriteDown(id uuid.UUID, status string) gen.NetRealizableValueRun {
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	return gen.NetRealizableValueRun{ID: id, Version: 2, LegalEntityID: id, CompanyCode: "2000", KeyDate: at, Status: status,
		CarryingValue: eur("500.00"), WriteDown: eur("72.00"), LineCount: 2, WithoutValue: 1, WrittenDown: 1, CreatedAt: at, CreatedBy: id,
		CreatedByName: "Carla Controller"}
}

// newWriteDownStub is the stub behind a signed-in browser with the
// permissions, and its CSRF token.
func newWriteDownStub(t *testing.T, perms ...string) (*writeDownStub, *browser, string) {
	t.Helper()
	ws := &writeDownStub{valuation: uuid.New(), computed: uuid.New(), final: uuid.New(), company: uuid.New(), entry: uuid.New(), sent: map[string]string{}}
	v := stubbedValuation(ws.valuation, uuid.New(), uuid.New(), "moving_average")
	v.LegalEntityID = ws.company
	computed, final := stubbedWriteDown(ws.computed, "computed"), stubbedWriteDown(ws.final, "posted")
	at := time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC)
	final.PostedAt, final.PostedBy, final.PostedByName = gen.NewOptDateTime(at), gen.NewOptUUID(ws.final), gen.NewOptString("Paul Poster")
	final.JournalEntryID, final.JournalEntryYear, final.JournalEntryNumber = gen.NewOptUUID(ws.entry), gen.NewOptInt32(2026), gen.NewOptString("100000042")
	final.ReversalEntryNumber, final.ReversalEntryYear = gen.NewOptString("100000077"), gen.NewOptInt32(2027)
	final.ReplacedRunID, final.ReversedByRunID = gen.NewOptUUID(ws.computed), gen.NewOptUUID(ws.computed)
	value := gen.NetRealizableValue{ID: uuid.New(), Version: 1, ValuationID: ws.valuation, MaterialNumber: "M1", MaterialDescription: "Bracket", PlantCode: "P100",
		CompanyCode: "2000", KeyDate: at, Price: eur("9.20"), PriceUnit: 1}
	lines := &gen.NetRealizableValueRunLinePage{Items: []gen.NetRealizableValueRunLine{
		{LineNo: 1, ValuationID: ws.valuation, MaterialNumber: "M1", MaterialDescription: "Bracket", PlantCode: "P100", ValuationClass: "3000",
			Quantity: gen.Quantity{Value: "40", Unit: "EA"}, CarryingValue: eur("500.00"), Price: gen.NewOptMoney(eur("10.70")), PriceUnit: 1,
			NetRealizableValue: gen.NewOptMoney(eur("428.00")), WriteDown: eur("72.00")},
		{LineNo: 2, ValuationID: ws.valuation, MaterialNumber: "M2", MaterialDescription: "Hinge", PlantCode: "P100", ValuationClass: "3000",
			Quantity: gen.Quantity{Value: "3", Unit: "EA"}, CarryingValue: eur("0.00"), PriceUnit: 1, WriteDown: eur("0.00")},
	}, NextPageToken: gen.NewOptString("l2")}
	runs := map[string]*gen.NetRealizableValueRun{ws.computed.String(): &computed, ws.final.String(): &final}
	write := func(route string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			ws.mu.Lock()
			ws.sent[route] = r.URL.Path + " " + r.Header.Get("If-Match") + " " + string(body)
			ws.mu.Unlock()
			h(w, r)
		}
	}
	ws.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                     answer(200, meJSON(perms...)),
		"GET /v1/material-revaluations":  answer(200, `{"items":[]}`),
		"GET /v1/principal-names":        answer(200, `{"items":[]}`),
		"GET /v1/legal-entities":         answer(200, `{"items":[`+companyJSON(ws.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/material-valuations/":   answerOf(t, &v),
		"GET /v1/net-realizable-values":  answerOf(t, &gen.NetRealizableValuePage{Items: []gen.NetRealizableValue{value}, NextPageToken: gen.NewOptString("v2")}),
		"POST /v1/net-realizable-values": write("load", answerOf(t, &gen.NetRealizableValueList{Items: []gen.NetRealizableValue{value}})),
		"GET /v1/net-realizable-value-runs": answerOf(t, &gen.NetRealizableValueRunPage{Items: []gen.NetRealizableValueRun{computed, final},
			NextPageToken: gen.NewOptString("r2")}),
		"POST /v1/net-realizable-value-runs": write("compute", answer(201, mustJSON(t, &computed))),
		"GET /v1/net-realizable-value-runs/": func(w http.ResponseWriter, r *http.Request) {
			rest := strings.TrimPrefix(r.URL.Path, "/v1/net-realizable-value-runs/")
			if strings.HasSuffix(rest, "/lines") {
				answerOf(t, lines)(w, r)
				return
			}
			run, ok := runs[rest]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, run)(w, r)
		},
		"POST /v1/net-realizable-value-runs/": write("post", answerOf(t, &final)),
	}}
	_, b, token := stubStack(t, ws.st)
	return ws, b, token
}

// sentTo is what the stub's route was last sent: the path, the If-Match
// and the body.
func (ws *writeDownStub) sentTo(route string) string {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.sent[route]
}

// TestWriteDownsStubbed: the values are listed by key date and company,
// each leading to its valuation; a valuation's page leads to the form,
// which names the valuation and sends the value in its currency, then
// the person sees the values of that day; the runs are listed with the
// form that computes one, which leads to the computed run; a computed
// run's page offers its posting at its ETag and lists its lines under
// their tabs; a posted one names who posted it, its entries and the runs
// around it, and offers nothing.
func TestWriteDownsStubbed(t *testing.T) {
	ws, b, token := newWriteDownStub(t, writeDownPerms...)
	company := ws.company.String()

	l := b.get(ui.NRVPath + "?key_date=2026-12-31&legal_entity_id=" + company + "&page=v1").page(t)
	holds(t, "the values", l.mainText(), "Net realisable values", "M1 Bracket P100 2000 2027-01-02 9.20 EUR 1")
	holds(t, "the values", l.raw, `href="`+ui.ValuationPath(ws.valuation.String())+`"`, "page=v2")
	if asked := ws.st.queriesWith("page_token", "v1"); len(asked) != 1 || asked[0].Get("key_date") != "2026-12-31" || asked[0].Get("legal_entity_id") != company {
		t.Errorf("the values' filters: got %v, want the key date and company asked of the API", asked)
	}
	holds(t, "the valuation", b.get(ui.ValuationPath(ws.valuation.String())).page(t).raw, `href="`+ui.NewNRVFor(ws.valuation.String())+`"`)

	form := b.get(ui.NewNRVFor(ws.valuation.String())).page(t)
	holds(t, "the form", form.mainText(), "Enter a net realisable value", "M1", "Bracket", "P100", "2000", "12.50 EUR")
	key := field(form.form(ui.NewNRVPath), "idempotency_key")
	send := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("idempotency_key", key)
		fields.Set(ui.FieldValuation, ws.valuation.String())
		return b.do(http.MethodPost, ui.NewNRVPath, fields)
	}
	for name, tc := range map[string]struct {
		keyDate, price, says string
	}{"no key date": {"", "9.20", "Enter the key date"}, "no value": {"2026-12-31", "", "Enter the net realisable value"},
		"a value that is no amount": {"2026-12-31", "cheap", "Enter an amount of zero or more"}} {
		t.Run(name, func(t *testing.T) {
			r := send(url.Values{ui.FieldKeyDate: {tc.keyDate}, ui.FieldNRVPrice: {tc.price}})
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			if got := field(p.form(ui.NewNRVPath), "idempotency_key"); got != key {
				t.Errorf("%s: got the key %q, want the one sent %q kept", name, got, key)
			}
		})
	}
	if got := ws.sentTo("load"); got != "" {
		t.Errorf("values that are not valid: got %q sent, want nothing", got)
	}
	r := send(url.Values{ui.FieldKeyDate: {"2026-12-31"}, ui.FieldNRVPrice: {"9.2"}})
	want := ui.NRVsFor(url.Values{ui.FieldKeyDate: {"2026-12-31"}, ui.FieldCompany: {company}, "done": {"entered"}})
	if r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("entered: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := ws.sentTo("load"); !strings.Contains(got, `"key_date":"2026-12-31"`) || !strings.Contains(got, `"amount":"9.20","currency":"EUR"`) {
		t.Errorf("entered: got %q sent, want the key date and the value in the valuation's currency and digits", got)
	}
	holds(t, "entered", b.get(want).page(t).mainText(), "The net realisable value was entered.")

	runs := b.get(ui.WriteDownsPath + "?legal_entity_id=" + company).page(t)
	holds(t, "the runs", runs.mainText(), "Compute a run", "2000 2026-12-31 Computed 500.00 EUR 72.00 EUR 2 1", "Posted")
	holds(t, "the runs", runs.raw, `href="`+ui.WriteDownPath(ws.computed.String())+`"`, "page=r2")
	compute := field(runs.form(ui.NewWriteDownPath), "idempotency_key")
	r = b.do(http.MethodPost, ui.NewWriteDownPath, url.Values{"csrf_token": {token}, "idempotency_key": {compute}, ui.FieldCompany: {company},
		ui.FieldKeyDate: {"2026-12-31"}})
	if want := ui.WriteDownPath(ws.computed.String()) + "?done=computed"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("computed: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := ws.sentTo("compute"); !strings.Contains(got, `"legal_entity_id":"`+company+`"`) || !strings.Contains(got, `"key_date":"2026-12-31"`) {
		t.Errorf("computed: got %q sent, want the company and the key date", got)
	}

	run := b.get(ui.WriteDownPath(ws.computed.String()) + "?done=computed&written_down=true&page=l1").page(t)
	holds(t, "the computed run", run.mainText(), "Write-down run 2000", "The run was computed.", "Carla Controller", "Post the write-down",
		"1 M1 Bracket P100 3000 40 EA 500.00 EUR 10.70 EUR 1 428.00 EUR 72.00 EUR", "2 M2 Hinge P100 3000 3")
	holds(t, "the computed run", run.raw, "written_down=false", "page=l2", `href="`+ui.ValuationPath(ws.valuation.String())+`"`)
	if asked := ws.st.queriesWith("page_token", "l1"); len(asked) != 1 || asked[0].Get("written_down") != "true" {
		t.Errorf("the lines' tab: got %v, want the lines written down asked of the API", asked)
	}
	post := run.form(ui.WriteDownPath(ws.computed.String()) + "/post")
	r = b.do(http.MethodPost, ui.WriteDownPath(ws.computed.String())+"/post", url.Values{"csrf_token": {token}, "idempotency_key": {field(post, "idempotency_key")},
		"if_match": {field(post, "if_match")}})
	if want := ui.WriteDownPath(ws.computed.String()) + "?done=posted"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("posted: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := ws.sentTo("post"); !strings.HasSuffix(strings.Fields(got)[0], ws.computed.String()+":post") || strings.Fields(got)[1] != `"2"` {
		t.Errorf("posted: got %q, want the run posted at its version", got)
	}

	final := b.get(ui.WriteDownPath(ws.final.String())).page(t)
	holds(t, "the posted run", final.mainText(), "Posted", "Paul Poster", "100000042", "100000077", "The run it reversed", "The run that reversed it")
	holds(t, "the posted run", final.raw, `href="`+entryPath(ws.entry)+`"`)
	if strings.Contains(final.raw, "Post the write-down") {
		t.Error("a posted run: got its posting offered, want none")
	}
}

// writeDownCase is a request to the screens with a stub answering
// otherwise on the routes named, and what the person gets.
type writeDownCase struct {
	perms        []string
	routes       map[string]http.HandlerFunc
	method, path string
	form         url.Values // with the token and a key added; nil for a GET
	status       int
	says         string // a part of the page's main text, "" for none checked
}

// TestWriteDownsRefused: every read the screens make and every write they
// send, refused, unavailable or sent wrong, gives the person the page
// saying so, never a half page.
func TestWriteDownsRefused(t *testing.T) {
	t.Parallel()
	down := answer(503, problemJSON(503, "platform.unavailable"))
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	notFound := answer(404, problemJSON(404, "request.not_found"))
	id := uuid.NewString()
	sent := func(more ...string) url.Values {
		v := url.Values{ui.FieldKeyDate: {"2026-12-31"}, ui.FieldNRVPrice: {"9.20"}, "if_match": {`"2"`}}
		for i := 0; i+1 < len(more); i += 2 {
			v.Set(more[i], more[i+1])
		}
		return v
	}
	for name, c := range map[string]writeDownCase{
		"values: me down":         {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.NRVPath, status: 503},
		"values: no company id":   {method: "GET", path: ui.NRVPath + "?legal_entity_id=x", status: 400, says: "A filter in the address is not valid"},
		"values: no key date":     {method: "GET", path: ui.NRVPath + "?key_date=31.12.2026", status: 400, says: "Key date"},
		"values: refused":         {routes: map[string]http.HandlerFunc{"GET /v1/net-realizable-values": forbidden}, method: "GET", path: ui.NRVPath, status: 403, says: "The net realisable values could not be shown"},
		"values: down":            {routes: map[string]http.HandlerFunc{"GET /v1/net-realizable-values": down}, method: "GET", path: ui.NRVPath, status: 503},
		"values: no valuation":    {perms: []string{permValuationWrite}, method: "GET", path: ui.NRVPath, status: 200, says: "M1 Bracket"},
		"form: me down":           {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.NewNRVFor(id), status: 503},
		"form: barred":            {perms: []string{permValuationRead}, method: "GET", path: ui.NewNRVFor(id), status: 403, says: "You cannot enter net realisable values"},
		"form: no valuation id":   {method: "GET", path: ui.NewNRVFor("x"), status: 404},
		"form: valuation unknown": {routes: map[string]http.HandlerFunc{"GET /v1/material-valuations/": notFound}, method: "GET", path: ui.NewNRVFor(id), status: 404},
		"enter: no key":           {method: "POST", path: ui.NewNRVPath, form: url.Values{"idempotency_key": {"x"}}, status: 400},
		"enter: me down":          {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "POST", path: ui.NewNRVPath, form: sent(ui.FieldValuation, id), status: 503},
		"enter: no valuation id":  {method: "POST", path: ui.NewNRVPath, form: sent(ui.FieldValuation, "x"), status: 404},
		"enter: valuation unknown": {routes: map[string]http.HandlerFunc{"GET /v1/material-valuations/": notFound}, method: "POST", path: ui.NewNRVPath,
			form: sent(ui.FieldValuation, id), status: 404},
		"enter: refused": {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-values": answer(422, problemJSON(422, "inventory.nrv_load_invalid"))},
			method: "POST", path: ui.NewNRVPath, form: sent(ui.FieldValuation, id), status: 422, says: "The value is not valid for this valuation"},
		"enter: barred": {perms: []string{permValuationRead}, routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-values": forbidden},
			method: "POST", path: ui.NewNRVPath, form: sent(ui.FieldValuation, id), status: 403, says: "You cannot enter net realisable values"},
		"enter: down": {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-values": down}, method: "POST", path: ui.NewNRVPath,
			form: sent(ui.FieldValuation, id), status: 503},
		"runs: me down":       {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.WriteDownsPath, status: 503},
		"runs: no company id": {method: "GET", path: ui.WriteDownsPath + "?legal_entity_id=x", status: 400, says: "A filter in the address is not valid"},
		"runs: no key date":   {method: "GET", path: ui.WriteDownsPath + "?key_date=x", status: 400, says: "Compute a run"},
		"runs: refused": {perms: []string{permValuationRead}, routes: map[string]http.HandlerFunc{"GET /v1/net-realizable-value-runs": forbidden},
			method: "GET", path: ui.WriteDownsPath, status: 403, says: "The write-down runs could not be shown"},
		"runs: down":             {routes: map[string]http.HandlerFunc{"GET /v1/net-realizable-value-runs": down}, method: "GET", path: ui.WriteDownsPath, status: 503},
		"compute: no key":        {method: "POST", path: ui.NewWriteDownPath, form: url.Values{"idempotency_key": {"x"}}, status: 400},
		"compute: me down":       {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "POST", path: ui.NewWriteDownPath, form: sent(), status: 503},
		"compute: nothing typed": {method: "POST", path: ui.NewWriteDownPath, form: url.Values{}, status: 422, says: "Choose the company."},
		"compute: a day after today": {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-value-runs": answer(422, problemJSON(422,
			"inventory.nrv_key_date_invalid"))}, method: "POST", path: ui.NewWriteDownPath, form: sent(ui.FieldCompany, id), status: 422,
			says: "The key date is after the company's day today"},
		"compute: refused": {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-value-runs": forbidden}, method: "POST",
			path: ui.NewWriteDownPath, form: sent(ui.FieldCompany, id), status: 403, says: "The run was not computed"},
		"compute: down": {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-value-runs": down}, method: "POST", path: ui.NewWriteDownPath,
			form: sent(ui.FieldCompany, id), status: 503},
		"run: no id":    {method: "GET", path: ui.WriteDownPath("x"), status: 404},
		"run: me down":  {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.WriteDownPath(id), status: 503},
		"run: unknown":  {method: "GET", path: ui.WriteDownPath(id), status: 404},
		"post: no id":   {method: "POST", path: ui.WriteDownPath("x") + "/post", form: sent(), status: 404},
		"post: no key":  {method: "POST", path: ui.WriteDownPath(id) + "/post", form: url.Values{"idempotency_key": {"x"}}, status: 400},
		"post: no ETag": {method: "POST", path: ui.WriteDownPath(id) + "/post", form: url.Values{"if_match": {""}}, status: 400},
		"post: me down": {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "POST", path: ui.WriteDownPath(id) + "/post", form: sent(), status: 503},
		"post: down":    {routes: map[string]http.HandlerFunc{"POST /v1/net-realizable-value-runs/": down}, method: "POST", path: ui.WriteDownPath(id) + "/post", form: sent(), status: 503},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkWriteDownCase(t, c)
		})
	}
}

// checkWriteDownCase sends the case's request to a stub of its own.
func checkWriteDownCase(t *testing.T, c writeDownCase) {
	t.Helper()
	perms := c.perms
	if perms == nil {
		perms = writeDownPerms
	}
	ws, b, token := newWriteDownStub(t, perms...)
	checkCase(t, ws.st, b, token, c)
}

// checkCase sends the case's request with the stub answering otherwise
// on the routes it names: a form with the token and a fresh key unless it
// names one.
func checkCase(t *testing.T, st *stubbed, b *browser, token string, c writeDownCase) {
	t.Helper()
	for route, h := range c.routes {
		st.routes[route] = h
	}
	var r response
	if c.method == http.MethodGet {
		r = b.get(c.path)
	} else {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}
		for k, v := range c.form {
			form[k] = v
		}
		r = b.do(http.MethodPost, c.path, form)
	}
	status(t, c.path, r, c.status)
	if c.says != "" {
		holds(t, c.path, r.page(t).mainText(), c.says)
	}
}

// TestWriteDownRunAsReader: a computed run's page says why a person who
// may only read it has no posting, and its lines' refusal, or their read
// unavailable, is said in their place or makes the page unavailable; a
// posted run's entries are not linked for a person who may not read the
// journal, and a posting refused is said on the run's page.
func TestWriteDownRunAsReader(t *testing.T) {
	t.Parallel()
	ws, b, token := newWriteDownStub(t, permValuationRead)
	run := b.get(ui.WriteDownPath(ws.computed.String())).page(t)
	holds(t, "the reader's run", run.mainText(), "posting it needs the permission to change valuations")
	if strings.Contains(run.raw, "write-down-post") {
		t.Error("the reader's run: got the posting offered, want none")
	}
	if final := b.get(ui.WriteDownPath(ws.final.String())).page(t); strings.Contains(final.raw, entryPath(ws.entry)) {
		t.Error("the reader's posted run: got its entry linked, want it unlinked without the journal's read")
	}
	ws.st.routes["GET /v1/net-realizable-value-runs/"+ws.computed.String()+"/lines"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "the lines refused", b.get(ui.WriteDownPath(ws.computed.String())).page(t).mainText(), "The run's lines could not be shown")
	ws.st.routes["GET /v1/net-realizable-value-runs/"+ws.computed.String()+"/lines"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the lines unavailable", b.get(ui.WriteDownPath(ws.computed.String())), http.StatusServiceUnavailable)
	ws.st.routes["GET /v1/net-realizable-value-runs/"+ws.computed.String()+"/lines"] = answer(200, `{"items":[]}`)
	ws.st.routes["POST /v1/net-realizable-value-runs/"] = answer(409, problemJSON(409, "inventory.nrv_run_out_of_order"))
	r := b.do(http.MethodPost, ui.WriteDownPath(ws.computed.String())+"/post", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
		"if_match": {`"2"`}})
	status(t, "the posting refused", r, http.StatusConflict)
	holds(t, "the posting refused", r.page(t).mainText(), "The write-down was not posted", "has a later key date")
}
