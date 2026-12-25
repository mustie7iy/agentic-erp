package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// creditLossStub is a stub API holding company 2000's provision matrix
// (buckets to 30 days and past it, a group PUBLIC of one customer), its
// write-offs' proposal, and three runs: computed, posted and reversed,
// with their report and customers. sent keeps the writes by route.
type creditLossStub struct {
	st                         *stubbed
	company, customer          uuid.UUID
	computed, posted, reversed uuid.UUID
	entry                      uuid.UUID
	mu                         sync.Mutex
	sent                       map[string]string
}

// creditLossPerms are every permission the screens hide by.
var creditLossPerms = []string{permReadReceivables, permECLWrite, permReadCompanies, permReadEntries}

// lossRates are a matrix row's rates in the buckets to 30 days.
func lossRates(rates ...string) []gen.CreditLossRate {
	return []gen.CreditLossRate{{Bucket: "not_due", RatePercent: rates[0]},
		{Bucket: "overdue", DaysFrom: gen.NewOptInt32(1), DaysTo: gen.NewOptInt32(30), RatePercent: rates[1]},
		{Bucket: "overdue", DaysFrom: gen.NewOptInt32(31), RatePercent: rates[2]}}
}

// stubbedCreditLoss is a run of company 2000 in the status.
func stubbedCreditLoss(id, company uuid.UUID, status string) gen.CreditLossRun {
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	return gen.CreditLossRun{ID: id, Version: 2, CreatedAt: at, CreatedBy: id, UpdatedAt: at, LegalEntityID: company, CompanyCode: "2000",
		CompanyName: "Acme GmbH", KeyDate: at, Status: status, MatrixVersion: 2, AgingDays: []int32{30}, Currency: "EUR", CustomerCount: 1, ItemCount: 2,
		OpenAmount: eur("90.00"), CreditApplied: eur("0.00"), BaseAmount: eur("90.00"), Allowance: eur("5.40"), Buckets: []gen.CreditLossRunBucket{}}
}

// newCreditLossStub is the stub behind a signed-in browser with the
// permissions, and its CSRF token.
func newCreditLossStub(t *testing.T, perms ...string) (*creditLossStub, *browser, string) {
	t.Helper()
	cs := &creditLossStub{company: uuid.New(), customer: uuid.New(), computed: uuid.New(), posted: uuid.New(), reversed: uuid.New(), entry: uuid.New(),
		sent: map[string]string{}}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	matrix := gen.CreditLossMatrix{LegalEntityID: cs.company, CompanyCode: "2000", CompanyName: "Acme GmbH", AgingDays: []int32{30},
		Rates: lossRates("0.300", "1.500", "6.000"), Groups: []gen.CreditLossGroup{{Code: "PUBLIC", Name: "Public bodies",
			Rates: lossRates("0.100", "0.500", "1.000"), Customers: []gen.CreditLossGroupCustomer{{CustomerID: cs.customer, CustomerNumber: "C1",
				CustomerName: "City of Toronto"}}}}, Version: 2, CreatedAt: at, CreatedBy: cs.company, UpdatedAt: at, UpdatedBy: cs.company}
	computed, posted, reversed := stubbedCreditLoss(cs.computed, cs.company, "computed"), stubbedCreditLoss(cs.posted, cs.company, "posted"),
		stubbedCreditLoss(cs.reversed, cs.company, "reversed")
	posted.Posting = gen.NewOptCreditLossRunPosting(gen.CreditLossRunPosting{PreviousAllowance: eur("0.00"), Change: eur("5.40"),
		JournalEntryID: gen.NewOptUUID(cs.entry), JournalEntryNumber: gen.NewOptString("100000042"), PostedAt: at, PostedBy: cs.entry})
	reversed.Posting = posted.Posting
	reversed.Reversal = gen.NewOptCreditLossRunReversal(gen.CreditLossRunReversal{JournalEntryNumber: gen.NewOptString("100000077"),
		Reason: "Paid after the key date", ReversedAt: at, ReversedBy: cs.entry})
	runs := map[string]*gen.CreditLossRun{cs.computed.String(): &computed, cs.posted.String(): &posted, cs.reversed.String(): &reversed}
	report := gen.CreditLossRunReport{CreditLossRunID: cs.computed, LegalEntityID: cs.company, CompanyCode: "2000", CompanyName: "Acme GmbH",
		KeyDate: at, Status: "computed", MatrixVersion: 2, AgingDays: []int32{30}, Currency: "EUR", OpenAmount: eur("90.00"), CreditApplied: eur("0.00"),
		BaseAmount: eur("90.00"), Allowance: eur("5.40"), Change: eur("5.40"), PreviousRunID: gen.NewOptUUID(cs.reversed),
		PreviousKeyDate: gen.NewOptDate(at), PreviousAllowance: gen.NewOptMoney(eur("0.00")),
		Rows: []gen.CreditLossRunReportRow{{Bucket: "overdue", DaysFrom: gen.NewOptInt32(31), GroupCode: gen.NewOptString("PUBLIC"), CustomerCount: 1,
			ItemCount: 2, OpenAmount: eur("90.00"), CreditApplied: eur("0.00"), BaseAmount: eur("90.00"), RatePercent: "6.000", Allowance: eur("5.40")}}}
	customers := gen.CreditLossRunCustomerPage{Items: []gen.CreditLossRunCustomer{{CustomerID: cs.customer, CustomerNumber: "C1",
		CustomerName: "City of Toronto", GroupCode: gen.NewOptString("PUBLIC"), ItemCount: 2, OpenAmount: eur("90.00"), CreditApplied: eur("0.00"),
		BaseAmount: eur("90.00"), Allowance: eur("5.40"), Lines: []gen.CreditLossRunLine{}}}, NextPageToken: gen.NewOptString("c2")}
	proposal := gen.CreditLossRateProposal{LegalEntityID: cs.company, CompanyCode: "2000", CompanyName: "Acme GmbH", Currency: "EUR", CohortDate: at,
		ObservedUntil: at, AgingDays: []int32{30}, MatrixVersion: gen.NewOptInt32(2), Rows: []gen.CreditLossProposalRow{
			{CustomerCount: 4, Buckets: []gen.CreditLossProposalBucket{{Bucket: "not_due", ItemCount: 3, OpenAmount: eur("100.00"),
				WrittenOffAmount: eur("0.00"), ProposedRatePercent: gen.NewOptString("0.000"), CurrentRatePercent: gen.NewOptString("0.300")},
				{Bucket: "overdue", DaysFrom: gen.NewOptInt32(1), DaysTo: gen.NewOptInt32(30), OpenAmount: eur("0.00"), WrittenOffAmount: eur("0.00"),
					CurrentRatePercent: gen.NewOptString("1.500")},
				{Bucket: "overdue", DaysFrom: gen.NewOptInt32(31), OpenAmount: eur("10.00"), WrittenOffAmount: eur("2.50"),
					ProposedRatePercent: gen.NewOptString("25.000"), CurrentRatePercent: gen.NewOptString("6.000")}}},
			{GroupCode: gen.NewOptString("PUBLIC"), GroupName: gen.NewOptString("Public bodies"), CustomerCount: 1,
				Buckets: []gen.CreditLossProposalBucket{{Bucket: "not_due", OpenAmount: eur("0.00"), WrittenOffAmount: eur("0.00")}}}}}
	write := func(route string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			cs.mu.Lock()
			cs.sent[route] = r.URL.Path + " " + r.Header.Get("If-Match") + " " + string(body)
			cs.mu.Unlock()
			h(w, r)
		}
	}
	cs.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                        answer(200, meJSON(perms...)),
		"GET /v1/legal-entities":            answer(200, `{"items":[`+companyJSON(cs.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names":           answer(200, `{"items":[]}`),
		"GET /v1/credit-loss-matrices/":     answerOf(t, &matrix),
		"POST /v1/credit-loss-matrices":     write("create matrix", answer(201, mustJSON(t, &matrix))),
		"PATCH /v1/credit-loss-matrices/":   write("update matrix", answerOf(t, &matrix)),
		"GET /v1/credit-loss-rate-proposal": answerOf(t, &proposal),
		"GET /v1/credit-loss-runs": answerOf(t, &gen.CreditLossRunPage{Items: []gen.CreditLossRun{computed, posted, reversed},
			NextPageToken: gen.NewOptString("r2")}),
		"POST /v1/credit-loss-runs": write("compute", answer(201, mustJSON(t, &computed))),
		"GET /v1/credit-loss-runs/": func(w http.ResponseWriter, r *http.Request) {
			rest := strings.TrimPrefix(r.URL.Path, "/v1/credit-loss-runs/")
			switch {
			case strings.HasSuffix(rest, "/report"):
				answerOf(t, &report)(w, r)
			case strings.HasSuffix(rest, "/customers"):
				answerOf(t, &customers)(w, r)
			case runs[rest] != nil:
				answerOf(t, runs[rest])(w, r)
			default:
				answer(404, problemJSON(404, "request.not_found"))(w, r)
			}
		},
		"POST /v1/credit-loss-runs/": write("decide", answerOf(t, &posted)),
	}}
	_, b, token := stubStack(t, cs.st)
	return cs, b, token
}

// sentTo is what the stub's route was last sent: the path, the If-Match
// and the body.
func (cs *creditLossStub) sentTo(route string) string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.sent[route]
}

// TestCreditLossRunsStubbed: the runs are listed with the form that
// computes one, which leads to the computed run; a computed run's page
// shows its report's movement and rows and its customers and offers its
// posting at its ETag; a posted one offers its reversal, a reason asked
// for first; a reversed one says who reversed it, why, and its entry.
func TestCreditLossRunsStubbed(t *testing.T) {
	cs, b, token := newCreditLossStub(t, creditLossPerms...)
	company := cs.company.String()
	runs := b.get(ui.ECLRunsPath + "?legal_entity_id=" + company).page(t)
	holds(t, "the runs", runs.mainText(), "Compute a run", "2000 2026-12-31 Computed 90.00 EUR 90.00 EUR 5.40 EUR 1", "Reversed")
	holds(t, "the runs", runs.raw, `href="`+ui.CreditLossPath(cs.computed.String())+`"`, "page=r2", `href="`+ui.ECLMatrixPath+`"`)
	key := field(runs.form(ui.NewECLRunPath), "idempotency_key")
	r := b.do(http.MethodPost, ui.NewECLRunPath, url.Values{"csrf_token": {token}, "idempotency_key": {key}, ui.FieldCompany: {company},
		ui.FieldKeyDate: {"2026-12-31"}})
	if want := ui.CreditLossPath(cs.computed.String()) + "?done=computed"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("computed: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := cs.sentTo("compute"); !strings.Contains(got, `"key_date":"2026-12-31"`) || !strings.Contains(got, company) {
		t.Errorf("computed: got %q sent, want the company and the key date", got)
	}

	run := b.get(ui.CreditLossPath(cs.computed.String()) + "?done=computed").page(t)
	holds(t, "the computed run", run.mainText(), "Credit loss run 2000", "The run was computed.", "Post the change", "Allowance before 0.00 EUR",
		"5.40 EUR Not posted", "Over 30 days PUBLIC 1 2 90.00 EUR 0.00 EUR 90.00 EUR 6.000 5.40 EUR", "City of Toronto")
	holds(t, "the computed run", run.raw, "page=c2", `href="`+ui.CreditLossMatrixFor(url.Values{ui.FieldCompany: {company}})+`"`)
	post := run.form(ui.CreditLossPath(cs.computed.String()) + "/post")
	r = b.do(http.MethodPost, ui.CreditLossPath(cs.computed.String())+"/post", url.Values{"csrf_token": {token},
		"idempotency_key": {field(post, "idempotency_key")}, "if_match": {field(post, "if_match")}})
	if want := ui.CreditLossPath(cs.computed.String()) + "?done=posted"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("posted: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := cs.sentTo("decide"); !strings.HasPrefix(got, "/v1/credit-loss-runs/"+cs.computed.String()+`:post "2"`) {
		t.Errorf("posted: got %q, want the run posted at its version", got)
	}

	path := ui.CreditLossPath(cs.posted.String())
	posted := b.get(path).page(t)
	holds(t, "the posted run", posted.mainText(), "Posted", "100000042", "Reverse the run")
	holds(t, "the posted run", posted.raw, `href="`+entryPath(cs.entry)+`"`)
	reverse := posted.form(path + "/reverse")
	send := url.Values{"csrf_token": {token}, "idempotency_key": {field(reverse, "idempotency_key")}, "if_match": {field(reverse, "if_match")}}
	r = b.do(http.MethodPost, path+"/reverse", send)
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(path+"/reverse"), "idempotency_key"); got != send.Get("idempotency_key") {
		t.Errorf("no reason: got the key %q, want the one sent %q kept", got, send.Get("idempotency_key"))
	}
	send.Set(ui.FieldLossReason, "Paid after the key date")
	r = b.do(http.MethodPost, path+"/reverse", send)
	if want := path + "?done=reversed"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("reversed: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := cs.sentTo("decide"); !strings.Contains(got, ":reverse") || !strings.Contains(got, `"reason":"Paid after the key date"`) {
		t.Errorf("reversed: got %q, want the reason sent", got)
	}
	holds(t, "the reversed run", b.get(ui.CreditLossPath(cs.reversed.String())).page(t).mainText(), "Reversed", "Paid after the key date", "100000077")
}

// TestCreditLossMatrixStubbed: the matrix of the first company is shown
// until one is chosen, its rates per bucket and its group's customer; its
// form holds them, sends the days, the rates and the group with its
// customer at the matrix's ETag; a number of rates that no longer fits
// the days typed draws the rates again; the proposal leads to the form,
// which reads the proposal itself and holds its rates, a bucket without
// one keeping the matrix's and named so.
func TestCreditLossMatrixStubbed(t *testing.T) {
	cs, b, token := newCreditLossStub(t, creditLossPerms...)
	company := cs.company.String()
	page := b.get(ui.ECLMatrixPath).page(t)
	holds(t, "the matrix", page.mainText(), "Provision matrix 2000", "Customers in no group 0.300 1.500 6.000", "PUBLIC Public bodies 0.100 0.500 1.000",
		"City of Toronto")
	edit := ui.EditECLMatrix + "?" + url.Values{ui.FieldCompany: {company}}.Encode()
	holds(t, "the matrix", page.raw, `href="`+edit+`"`)
	form := b.get(edit).page(t).form(ui.EditECLMatrix)
	if got := field(form, ui.FieldAgingDays); got != "30" {
		t.Errorf("the form's days: got %q, want 30", got)
	}
	send := url.Values{"csrf_token": {token}, "idempotency_key": {field(form, "idempotency_key")}, "if_match": {field(form, "if_match")},
		ui.FieldCompany: {company}, ui.FieldAgingDays: {"30, 60"}, "rate": {"0.3", "1.5", "6"}, "rate.PUBLIC": {"0.1", "0.5", "1"}}
	r := b.do(http.MethodPost, ui.EditECLMatrix, send)
	status(t, "buckets changed", r, http.StatusUnprocessableEntity)
	holds(t, "buckets changed", r.page(t).mainText(), "The buckets changed")
	send["rate"], send["rate.PUBLIC"] = []string{"0.3", "1.5", "4", "6"}, []string{"0.1", "0.5", "0.8", "1"}
	r = b.do(http.MethodPost, ui.EditECLMatrix, send)
	if want := ui.CreditLossMatrixFor(url.Values{ui.FieldCompany: {company}, "done": {"saved"}}); r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("saved: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if got := cs.sentTo("update matrix"); !strings.Contains(got, `"2" {"aging_days":[30,60],"rates":["0.3","1.5","4","6"]`) ||
		!strings.Contains(got, `"customer_ids":["`+cs.customer.String()+`"]`) {
		t.Errorf("saved: got %q, want the days, the rates and the group with its customer at the matrix's version", got)
	}

	proposal := b.get(ui.ECLProposalPath + "?cohort_date=2025-12-31").page(t)
	holds(t, "the proposal", proposal.mainText(), "Not yet due 3 100.00 EUR 0.00 EUR 0.000 0.300", "Over 30 days 0 10.00 EUR 2.50 EUR 25.000 6.000")
	use := attrOf(proposal.all("a", "")[0], "href")
	for _, a := range proposal.all("a", "") {
		if attrOf(a, "id") == "proposal-use" {
			use = attrOf(a, "href")
		}
	}
	wantUse := ui.EditECLMatrix + "?" + url.Values{ui.FieldCompany: {company}, ui.FieldCohortDate: {"2026-12-01"},
		ui.FieldObservedUntil: {"2026-12-01"}}.Encode()
	if use != wantUse {
		t.Errorf("the proposal's use: got %q, want %q: the proposal's question, no rate", use, wantUse)
	}
	prefilled := b.get(use).page(t)
	holds(t, "the proposal's rates", prefilled.mainText(), "The rates the write-offs propose for the cohort date 2026-12-01 are filled in",
		"which keep the matrix's current rate: Customers in no group: 1 to 30 days; Group PUBLIC, Public bodies: Not yet due;")
	pform := prefilled.form(ui.EditECLMatrix)
	if got := strings.Join(valuesOf(pform, "rate"), " "); got != "0.000 1.500 25.000" {
		t.Errorf("the proposal's rates: got %q, want the proposal's 0.000 and 25.000, the matrix's 1.500 where it has none", got)
	}
	if got := strings.Join(valuesOf(pform, "rate.PUBLIC"), " "); got != "0.100 0.500 1.000" {
		t.Errorf("the group's rates: got %q, want the matrix's, the proposal having none", got)
	}

	newForm := b.get(ui.NewECLMatrix + "?legal_entity_id=" + company).page(t).form(ui.NewECLMatrix)
	r = b.do(http.MethodPost, ui.NewECLMatrix, url.Values{"csrf_token": {token}, "idempotency_key": {field(newForm, "idempotency_key")},
		ui.FieldCompany: {company}, ui.FieldAgingDays: {"30"}, "rate": {"0.3", "", "6"}})
	status(t, "a rate missing", r, http.StatusUnprocessableEntity)
	holds(t, "a rate missing", r.page(t).mainText(), "Enter a rate for every bucket")
	r = b.do(http.MethodPost, ui.NewECLMatrix, url.Values{"csrf_token": {token}, "idempotency_key": {field(newForm, "idempotency_key")},
		ui.FieldCompany: {company}, ui.FieldAgingDays: {"30"}, "rate": {"0.3", "1.5", "6"}})
	status(t, "set up", r, http.StatusSeeOther)
	if got := cs.sentTo("create matrix"); !strings.Contains(got, `"aging_days":[30],"rates":["0.3","1.5","6"]`) {
		t.Errorf("set up: got %q, want the days and the rates", got)
	}
}

// TestCreditLossesRefused: every read the screens make and every write
// they send, refused, unavailable or sent wrong, gives the person the page
// saying so, never a half page.
func TestCreditLossesRefused(t *testing.T) {
	t.Parallel()
	down := answer(503, problemJSON(503, "platform.unavailable"))
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	notFound := answer(404, problemJSON(404, "request.not_found"))
	problem := func(status int, code string) http.HandlerFunc { return answer(status, problemJSON(status, code)) }
	id, company := uuid.NewString(), uuid.NewString()
	reader := []string{permReadReceivables, permReadCompanies}
	matrixForm := func(more ...string) url.Values {
		v := url.Values{ui.FieldCompany: {company}, ui.FieldAgingDays: {"30"}, "rate": {"0.3", "1.5", "6"}, "rate.PUBLIC": {"0.1", "0.5", "1"},
			"if_match": {`"2"`}}
		for i := 0; i+1 < len(more); i += 2 {
			v.Set(more[i], more[i+1])
		}
		return v
	}
	run := func(verb string) string { return ui.CreditLossPath(id) + "/" + verb }
	cases := map[string]writeDownCase{
		"runs: me down":       {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.ECLRunsPath, status: 503},
		"runs: no company id": {method: "GET", path: ui.ECLRunsPath + "?legal_entity_id=x", status: 400, says: "A filter in the address is not valid"},
		"runs: refused": {perms: reader, routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-runs": forbidden}, method: "GET",
			path: ui.ECLRunsPath, status: 403, says: "The credit loss runs could not be shown"},
		"runs: down":             {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-runs": down}, method: "GET", path: ui.ECLRunsPath, status: 503},
		"compute: nothing typed": {method: "POST", path: ui.NewECLRunPath, form: url.Values{}, status: 422, says: "Choose the company."},
		"compute: out of range": {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-runs": problem(422, "receivables.key_date_out_of_range")},
			method: "POST", path: ui.NewECLRunPath, form: url.Values{ui.FieldCompany: {company}, ui.FieldKeyDate: {"2026-12-31"}}, status: 422,
			says: "Choose a key date in the years 1900 to 2999."},
		"compute: down": {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-runs": down}, method: "POST", path: ui.NewECLRunPath,
			form: url.Values{ui.FieldCompany: {company}, ui.FieldKeyDate: {"2026-12-31"}}, status: 503},
		"matrix: me down":       {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.ECLMatrixPath, status: 503},
		"matrix: no company id": {method: "GET", path: ui.ECLMatrixPath + "?legal_entity_id=x", status: 400, says: "A filter in the address is not valid"},
		"matrix: none": {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": notFound}, method: "GET", path: ui.ECLMatrixPath,
			status: 200, says: "Set up the matrix"},
		"matrix: none, for a reader": {perms: reader, routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": notFound}, method: "GET",
			path: ui.ECLMatrixPath, status: 200, says: "This company has no provision matrix"},
		"matrix: refused": {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": forbidden}, method: "GET", path: ui.ECLMatrixPath,
			status: 403, says: "The provision matrix could not be shown"},
		"matrix: down": {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": down}, method: "GET", path: ui.ECLMatrixPath,
			status: 503},
		"matrix: no company to see": {perms: []string{permReadReceivables}, method: "GET", path: ui.ECLMatrixPath, status: 200,
			says: "Choose a company to see its matrix"},
		"new: me down":   {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.NewECLMatrix, status: 503},
		"new: barred":    {perms: reader, method: "GET", path: ui.NewECLMatrix, status: 403, says: "You cannot change the provision matrix"},
		"edit: me down":  {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.EditECLMatrix, status: 503},
		"edit: barred":   {perms: reader, method: "GET", path: ui.EditECLMatrix, status: 403, says: "You cannot change the provision matrix"},
		"edit: no id":    {method: "GET", path: ui.EditECLMatrix + "?legal_entity_id=x", status: 404},
		"edit: none":     {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": notFound}, method: "GET", path: ui.EditECLMatrix + "?legal_entity_id=" + company, status: 404},
		"create: no key": {method: "POST", path: ui.NewECLMatrix, form: url.Values{"idempotency_key": {"x"}}, status: 400},
		"create: me down": {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "POST", path: ui.NewECLMatrix, form: matrixForm(),
			status: 503},
		"create: no company id":    {method: "POST", path: ui.NewECLMatrix, form: matrixForm(ui.FieldCompany, "x"), status: 404},
		"create: days not days":    {method: "POST", path: ui.NewECLMatrix, form: matrixForm(ui.FieldAgingDays, "30, 0"), status: 422, says: "Enter whole numbers of days"},
		"create: no days":          {method: "POST", path: ui.NewECLMatrix, form: matrixForm(ui.FieldAgingDays, ""), status: 422, says: "Enter whole numbers of days"},
		"create: already set up":   {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-matrices": problem(409, "receivables.credit_loss_matrix_exists")}, method: "POST", path: ui.NewECLMatrix, form: matrixForm(), status: 409, says: "already has a provision matrix"},
		"create: days refused":     {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-matrices": problem(422, "receivables.invalid_aging_days")}, method: "POST", path: ui.NewECLMatrix, form: matrixForm(), status: 422, says: "must ascend"},
		"create: down":             {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-matrices": down}, method: "POST", path: ui.NewECLMatrix, form: matrixForm(), status: 503},
		"update: no key":           {method: "POST", path: ui.EditECLMatrix, form: url.Values{"idempotency_key": {"x"}}, status: 400},
		"update: me down":          {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "POST", path: ui.EditECLMatrix, form: matrixForm(), status: 503},
		"update: none":             {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-matrices/": notFound}, method: "POST", path: ui.EditECLMatrix, form: matrixForm(), status: 404},
		"update: nothing typed":    {method: "POST", path: ui.EditECLMatrix, form: matrixForm(ui.FieldAgingDays, "x"), status: 422, says: "Enter whole numbers of days"},
		"update: changed":          {routes: map[string]http.HandlerFunc{"PATCH /v1/credit-loss-matrices/": problem(412, "request.version_mismatch")}, method: "POST", path: ui.EditECLMatrix, form: matrixForm(), status: 412, says: "The matrix was not saved"},
		"update: down":             {routes: map[string]http.HandlerFunc{"PATCH /v1/credit-loss-matrices/": down}, method: "POST", path: ui.EditECLMatrix, form: matrixForm(), status: 503},
		"proposal: me down":        {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.ECLProposalPath, status: 503},
		"proposal: not asked":      {method: "GET", path: ui.ECLProposalPath, status: 200, says: "Choose a company and a cohort date"},
		"proposal: no company id":  {method: "GET", path: ui.ECLProposalPath + "?legal_entity_id=x&cohort_date=2025-12-31", status: 400, says: "A filter in the address is not valid"},
		"proposal: cohort no date": {method: "GET", path: ui.ECLProposalPath + "?cohort_date=x", status: 400, says: "Enter a date"},
		"proposal: until no date":  {method: "GET", path: ui.ECLProposalPath + "?cohort_date=2025-12-31&observed_until=x", status: 400, says: "Enter a date"},
		"proposal: refused":        {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-rate-proposal": problem(422, "receivables.invalid_observation")}, method: "GET", path: ui.ECLProposalPath + "?cohort_date=2025-12-31&observed_until=2025-01-01", status: 422, says: "must be after the cohort date"},
		"proposal: down":           {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-rate-proposal": down}, method: "GET", path: ui.ECLProposalPath + "?cohort_date=2025-12-31", status: 503},
		"proposal: empty":          {routes: map[string]http.HandlerFunc{"GET /v1/credit-loss-rate-proposal": answer(200, `{"legal_entity_id":"`+company+`","company_code":"2000","company_name":"A","currency":"EUR","cohort_date":"2025-12-31","observed_until":"2026-12-31","aging_days":[30],"rows":[]}`)}, method: "GET", path: ui.ECLProposalPath + "?cohort_date=2025-12-31", status: 200, says: "No item was open on the cohort date"},
		"run: no id":               {method: "GET", path: ui.CreditLossPath("x"), status: 404},
		"run: me down":             {routes: map[string]http.HandlerFunc{"GET /v1/me": down}, method: "GET", path: ui.CreditLossPath(id), status: 503},
		"run: unknown":             {method: "GET", path: ui.CreditLossPath(id), status: 404},
		"post: no id":              {method: "POST", path: ui.CreditLossPath("x") + "/post", form: url.Values{"if_match": {`"2"`}}, status: 404},
		"post: down":               {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-runs/": down}, method: "POST", path: run("post"), form: url.Values{"if_match": {`"2"`}}, status: 503},
		"reverse: no id":           {method: "POST", path: ui.CreditLossPath("x") + "/reverse", form: url.Values{"if_match": {`"2"`}}, status: 404},
		"reverse: down":            {routes: map[string]http.HandlerFunc{"POST /v1/credit-loss-runs/": down}, method: "POST", path: run("reverse"), form: url.Values{"if_match": {`"2"`}, ui.FieldLossReason: {"Paid"}}, status: 503},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if c.perms == nil {
				c.perms = creditLossPerms
			}
			cs, b, token := newCreditLossStub(t, c.perms...)
			checkCase(t, cs.st, b, token, c)
		})
	}
}

// TestCreditLossRunAsReader: a person who may only read a run is told why
// it offers nothing, its entry unlinked without the journal's read; a
// superseded run offers nothing; the report's and the customers' reads
// refused are said in their place, unavailable make the page so; a
// posting or a reversal refused is said on the run's page.
func TestCreditLossRunAsReader(t *testing.T) {
	cs, b, _ := newCreditLossStub(t, permReadReceivables)
	computed, posted := ui.CreditLossPath(cs.computed.String()), ui.CreditLossPath(cs.posted.String())
	holds(t, "the reader's run", b.get(computed).page(t).mainText(), "posting or reversing it needs the permission to run credit losses")
	if p := b.get(posted).page(t); strings.Contains(p.raw, entryPath(cs.entry)) || strings.Contains(p.raw, "credit-loss-reverse") {
		t.Error("the reader's posted run: got its entry linked or its reversal offered, want neither")
	}
	if p := b.get(ui.ECLMatrixPath + "?legal_entity_id=" + cs.company.String()).page(t); strings.Contains(p.raw, "matrix-edit") {
		t.Error("the reader's matrix: got its change offered, want none")
	}
	if p := b.get(ui.ECLProposalPath + "?legal_entity_id=" + cs.company.String() + "&cohort_date=2025-12-31").page(t); strings.Contains(p.raw, "proposal-use") {
		t.Error("the reader's proposal: got its use offered, want none")
	}
	report, customers := "GET /v1/credit-loss-runs/"+cs.computed.String()+"/report", "GET /v1/credit-loss-runs/"+cs.computed.String()+"/customers"
	cs.st.routes[report] = answer(403, problemJSON(403, "identity.permission_missing"))
	cs.st.routes[customers] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "refused in place", b.get(computed).page(t).mainText(), "The run's report could not be shown", "The run's customers could not be shown")
	cs.st.routes[customers] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the customers unavailable", b.get(computed), http.StatusServiceUnavailable)
	cs.st.routes[report] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the report unavailable", b.get(computed), http.StatusServiceUnavailable)

	writer, wb, wtoken := newCreditLossStub(t, creditLossPerms...)
	writer.st.routes["POST /v1/credit-loss-runs/"] = answer(409, problemJSON(409, "receivables.credit_loss_run_out_of_order"))
	r := wb.do(http.MethodPost, ui.CreditLossPath(writer.computed.String())+"/post", url.Values{"csrf_token": {wtoken}, "idempotency_key": {uuid.NewString()},
		"if_match": {`"2"`}})
	status(t, "the posting refused", r, http.StatusConflict)
	holds(t, "the posting refused", r.page(t).mainText(), "The change was not posted", "has a later key date")
	writer.st.routes["POST /v1/credit-loss-runs/"] = answer(409, problemJSON(409, "receivables.credit_loss_run_not_in_force"))
	r = wb.do(http.MethodPost, ui.CreditLossPath(writer.posted.String())+"/reverse", url.Values{"csrf_token": {wtoken}, "idempotency_key": {uuid.NewString()},
		"if_match": {`"2"`}, ui.FieldLossReason: {"Paid"}})
	status(t, "the reversal refused", r, http.StatusConflict)
	holds(t, "the reversal refused", r.page(t).mainText(), "The run was not reversed", "Only the company's run in force")
}

// TestCreditLossNothingToDecide: a superseded run offers nothing and says
// nothing of why; a change of zero has no entry.
func TestCreditLossNothingToDecide(t *testing.T) {
	t.Parallel()
	var cp ui.CreditLossPage
	creditLossDecisions(&cp, gen.CreditLossRun{Status: "superseded"}, me{}, nil, "", nil)
	if cp.Post != nil || cp.Reverse != nil || cp.Why != "" {
		t.Errorf("a superseded run: got %+v, want no decision and no reason", cp)
	}
	if e := creditLossEntryOf(gen.OptUUID{}, gen.OptString{}, me{}); e != nil {
		t.Errorf("a change of zero: got the entry %+v, want none", e)
	}
}

// TestCreditLossProposalWithoutMatrix: the proposal of a company without
// a matrix leads to the form that sets one up, which reads the proposal
// and holds its rates and days, a bucket without one left to be typed.
func TestCreditLossProposalWithoutMatrix(t *testing.T) {
	cs, b, _ := newCreditLossStub(t, creditLossPerms...)
	company := cs.company.String()
	cs.st.routes["GET /v1/credit-loss-rate-proposal"] = answer(200, `{"legal_entity_id":"`+company+`","company_code":"2000","company_name":"A",`+
		`"currency":"EUR","cohort_date":"2025-12-31","observed_until":"2026-12-31","aging_days":[45],"rows":[{"customer_count":1,"buckets":[`+
		`{"bucket":"not_due","item_count":1,"open_amount":{"amount":"1.00","currency":"EUR"},"written_off_amount":{"amount":"0.00","currency":"EUR"},"proposed_rate_percent":"0.500"},`+
		`{"bucket":"overdue","days_from":1,"days_to":45,"item_count":0,"open_amount":{"amount":"0.00","currency":"EUR"},"written_off_amount":{"amount":"0.00","currency":"EUR"}},`+
		`{"bucket":"overdue","days_from":46,"item_count":1,"open_amount":{"amount":"4.00","currency":"EUR"},"written_off_amount":{"amount":"1.00","currency":"EUR"},"proposed_rate_percent":"25.000"}]}]}`)
	proposal := b.get(ui.ECLProposalPath + "?legal_entity_id=" + company + "&cohort_date=2025-12-31").page(t)
	use := ""
	for _, a := range proposal.all("a", "") {
		if attrOf(a, "id") == "proposal-use" {
			use = attrOf(a, "href")
		}
	}
	want := ui.NewECLMatrix + "?" + url.Values{ui.FieldCompany: {company}, ui.FieldCohortDate: {"2025-12-31"},
		ui.FieldObservedUntil: {"2026-12-31"}}.Encode()
	if use != want {
		t.Fatalf("the proposal's use: got %q, want %q", use, want)
	}
	page := b.get(use).page(t)
	holds(t, "the set-up form", page.mainText(), "for the cohort date 2025-12-31 are filled in",
		"which are left for you to fill in: Customers in no group: 1 to 45 days.")
	form := page.form(ui.NewECLMatrix)
	if got := field(form, ui.FieldAgingDays); got != "45" {
		t.Errorf("the set-up form's days: got %q, want the proposal's 45", got)
	}
	if got := strings.Join(valuesOf(form, "rate"), " "); got != "0.500  25.000" {
		t.Errorf("the set-up form's rates: got %q, want the proposal's, the bucket without one empty", got)
	}
}

// TestCreditLossMatrixFormIgnoresAddressRates: rates and days in the
// form's address are never shown, as the proposal's or otherwise; the
// form shows the matrix's, or the proposal the API answers.
func TestCreditLossMatrixFormIgnoresAddressRates(t *testing.T) {
	t.Parallel()
	company := uuid.NewString()
	forged := "&aging_days=45&rate=0&rate=0&rate=0&rate.PUBLIC=0&rate.PUBLIC=0&rate.PUBLIC=0"
	cases := map[string]struct{ path, action, rates, notice string }{
		"edit, no proposal asked": {ui.EditECLMatrix + "?legal_entity_id=" + company + forged, ui.EditECLMatrix, "0.300 1.500 6.000", ""},
		"edit, proposal asked": {ui.EditECLMatrix + "?legal_entity_id=" + company + "&cohort_date=2025-12-31" + forged, ui.EditECLMatrix,
			"0.000 1.500 25.000", "are filled in"},
		"new, no proposal asked": {ui.NewECLMatrix + "?legal_entity_id=" + company + forged, ui.NewECLMatrix, "    ", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cs, b, _ := newCreditLossStub(t, creditLossPerms...)
			page := b.get(strings.ReplaceAll(c.path, company, cs.company.String())).page(t)
			form := page.form(c.action)
			if got := strings.Join(valuesOf(form, "rate"), " "); got != c.rates {
				t.Errorf("the rates: got %q, want %q", got, c.rates)
			}
			if got := field(form, ui.FieldAgingDays); got == "45" {
				t.Errorf("the days: got the address's %q, want the matrix's or the proposal's", got)
			}
			if got := strings.Contains(page.raw, `id="matrix-proposed"`); got != (c.notice != "") {
				t.Errorf("the notice shown: got %v, want %v", got, c.notice != "")
			}
		})
	}
}

// TestCreditLossMatrixFormProposalFailsClosed: a proposal the person may
// not read, refused, unavailable, asked wrongly or of another matrix
// leaves the form as it is, without the notice.
func TestCreditLossMatrixFormProposalFailsClosed(t *testing.T) {
	t.Parallel()
	other := func(version int32, days string) string {
		return `{"legal_entity_id":"%s","company_code":"2000","company_name":"A","currency":"EUR","cohort_date":"2025-12-31",` +
			`"observed_until":"2026-12-31","aging_days":[` + days + `],"matrix_version":` + strconv.Itoa(int(version)) +
			`,"rows":[{"customer_count":1,"buckets":[]}]}`
	}
	cases := map[string]struct {
		perms           []string
		proposal        http.HandlerFunc
		query, otherFor string
	}{
		"not permitted":  {perms: []string{permECLWrite}, query: "&cohort_date=2025-12-31"},
		"forbidden":      {proposal: answer(403, problemJSON(403, "identity.permission_missing")), query: "&cohort_date=2025-12-31"},
		"unavailable":    {proposal: answer(503, problemJSON(503, "platform.unavailable")), query: "&cohort_date=2025-12-31"},
		"cohort no date": {query: "&cohort_date=x"},
		"until no date":  {query: "&cohort_date=2025-12-31&observed_until=x"},
		"other version":  {otherFor: other(3, "30"), query: "&cohort_date=2025-12-31"},
		"other days":     {otherFor: other(2, "60"), query: "&cohort_date=2025-12-31"},
		"other company":  {otherFor: other(2, "30"), query: "&cohort_date=2025-12-31"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if c.perms == nil {
				c.perms = creditLossPerms
			}
			cs, b, _ := newCreditLossStub(t, c.perms...)
			company := cs.company.String()
			if c.otherFor != "" {
				id := company
				if name == "other company" {
					id = uuid.NewString()
				}
				c.proposal = answer(200, fmt.Sprintf(c.otherFor, id))
			}
			if c.proposal != nil {
				cs.st.routes["GET /v1/credit-loss-rate-proposal"] = c.proposal
			}
			r := b.get(ui.EditECLMatrix + "?legal_entity_id=" + company + c.query)
			status(t, name, r, http.StatusOK)
			page := r.page(t)
			if got := strings.Join(valuesOf(page.form(ui.EditECLMatrix), "rate"), " "); got != "0.300 1.500 6.000" {
				t.Errorf("the rates: got %q, want the matrix's", got)
			}
			if strings.Contains(page.raw, `id="matrix-proposed"`) {
				t.Error("the notice: got it shown, want none without the proposal")
			}
		})
	}
}
