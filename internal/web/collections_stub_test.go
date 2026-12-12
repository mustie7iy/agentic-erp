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
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// The collections pages on the API's rarer answers, from a stub behind
// the real sign-in: filters, next pages, statuses the workspace does not
// know, each refusal in its place and the API down.

// collectionPerms are every permission the lane's pages hide by.
var collectionPerms = []string{permReadWorklist, permReadDunning, permRunDunning, permReadDisputes, permResolveDisputes, permWriteDisputes,
	permReadReceivables, permReadCompanies}

// dayAt is a year-month-day as the API's dates are.
func dayAt(s string) time.Time {
	d, _ := time.Parse(time.DateOnly, s) // the tests' own constants, each a date: a typo shows as a wrong date in the assertions
	return d
}

// collectionCompany is the stub's one company.
var collectionCompany = uuid.New()

// bodies records the bodies of the calls a stub answers by handler.
type bodies struct {
	mu  sync.Mutex
	got []string
}

// answering is a handler that records the call's body and answers with h.
func (b *bodies) answering(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) // a test's own stub: an unread body fails the comparison below
		b.mu.Lock()
		b.got = append(b.got, string(raw))
		b.mu.Unlock()
		h(w, r)
	}
}

// last is the last body recorded.
func (b *bodies) last() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.got) == 0 {
		return ""
	}
	return b.got[len(b.got)-1]
}

// taggedOf answers 200 with the JSON and the ETag.
func taggedOf(t *testing.T, tag string, v json.Marshaler) http.HandlerFunc {
	t.Helper()
	h := answerOf(t, v)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", tag)
		h(w, r)
	}
}

// worklistOf is a worklist with a next page: a customer dunned, disputed,
// promised, contacted and assigned to a collector no longer active, and
// one with nothing but what it owes.
func worklistOf() *gen.CollectionWorklist {
	return &gen.CollectionWorklist{LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH", KeyDate: dayAt("2026-06-30"),
		Currency: "EUR", CustomerCount: 2, OpenAmount: eur("300.00"), OverdueAmount: eur("250.00"), DisputedAmount: eur("50.00"), OpenDisputeCases: 1,
		PromisedAmount: eur("20.00"), ResubmissionCount: 1, ResubmissionOverdueAmount: eur("10.00"), NextPageToken: gen.NewOptString("w2"),
		Items: []gen.CollectionWorklistCustomer{
			{CustomerID: uuid.New(), CustomerNumber: "BP2", CustomerName: "Southwind", OpenAmount: eur("250.00"), OverdueAmount: eur("200.00"),
				OldestDueDate: dayAt("2026-03-31"), DunningLevel: 2, LastDunningDate: gen.NewOptDate(dayAt("2026-05-31")), DisputedAmount: eur("50.00"),
				OpenDisputeCases: 1, PromisedAmount: eur("20.00"), OpenPromises: 1, BrokenPromises: 1,
				LastContactedAt: gen.NewOptDateTime(dayAt("2026-06-20")), LastContactOutcomeName: gen.NewOptString("Promised to pay"),
				CollectorID: gen.NewOptUUID(uuid.New()), CollectorName: gen.NewOptString("Avery Lee"), CollectorActive: gen.NewOptBool(false)},
			{CustomerID: uuid.New(), CustomerNumber: "BP1", CustomerName: "Northwind", OpenAmount: eur("50.00"), OverdueAmount: eur("50.00"),
				OldestDueDate: dayAt("2026-05-31"), DisputedAmount: eur("0.00"), PromisedAmount: eur("0.00")},
		}}
}

// collectionStub is the API of one company, Acme GmbH, whose date today
// is 30 June 2026.
func collectionStub(perms ...string) *stubbed {
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(perms...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(collectionCompany, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/" + collectionCompany.String() + "/today": answer(200,
			fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-06-30","time_zone":"Europe/Berlin"}`, collectionCompany)),
	}}
}

// TestCollectionWorklistStubbed: the worklist of the only company on its
// date today, the person's customers, with the API's totals, its rows and
// a next page that keeps the key date; a filter that is not valid; a
// company to choose among several; the API's refusal and the API down.
func TestCollectionWorklistStubbed(t *testing.T) {
	t.Parallel()
	st := collectionStub(collectionPerms...)
	st.routes["GET /v1/collection-worklist"] = answerOf(t, worklistOf())
	_, b, _ := stubStack(t, st)
	p := b.get("/collections?collector=me&page=w1").page(t)
	holds(t, "the worklist", p.mainText(), "Collection worklist", "Company 2000 Acme GmbH", "Key date 2026-06-30", "Customers 2",
		"Overdue 250.00 EUR", "Open 300.00 EUR", "Disputed 50.00 EUR 1 cases", "Promised 20.00 EUR", "Waiting for resubmission 1",
		"Overdue, waiting for resubmission 10.00 EUR",
		"Southwind BP2 200.00 EUR 250.00 EUR 2026-03-31 2 2026-05-31 50.00 EUR 1 cases 20.00 EUR 1 broken Promised to pay 2026-06-20 Avery Lee No longer active",
		"Northwind BP1 50.00 EUR 50.00 EUR 2026-05-31 0 – – – – –")
	for k, v := range map[string]string{"legal_entity_id": collectionCompany.String(), "key_date": "2026-06-30", "collector": "me", "page_token": "w1"} {
		if !asked(st, k, v) {
			t.Errorf("the worklist's %s=%s: not asked of the API", k, v)
		}
	}
	more := nextPageOf(p, 0)
	if !strings.Contains(more, "key_date=2026-06-30") || !strings.Contains(more, "page=w2") || !strings.Contains(more, "collector=me") {
		t.Errorf("next page: got %q, want the key date, the collector and the token", more)
	}
	if links := p.all("a", ""); !strings.Contains(fmt.Sprint(hrefs(links)), "/receivables/statement?customer=") {
		t.Error("a customer: not linked to its account statement")
	}
	for q, want := range map[string]int{"legal_entity_id=x": http.StatusBadRequest, "collector=you": http.StatusBadRequest,
		"key_date=30.06.2026": http.StatusUnprocessableEntity} {
		status(t, q, b.get("/collections?"+q), want)
	}

	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(collectionCompany, "2000", "Acme GmbH", "DE", "EUR")+`,`+
		companyJSON(uuid.New(), "1000", "Acme Corp", "US", "USD")+`]}`)
	holds(t, "two companies", b.get("/collections").page(t).mainText(), "Choose a company and a key date")
	st.routes["GET /v1/collection-worklist"] = answer(422, problemJSON(422, "collections.invalid_key_date"))
	refused := b.get("/collections?key_date=2101-01-01&legal_entity_id=" + collectionCompany.String())
	status(t, "a key date too late", refused, http.StatusUnprocessableEntity)
	holds(t, "the refusal", refused.page(t).mainText(), "The collection worklist could not be shown", "The key date is after 31 December 2100.")
	st.routes["GET /v1/collection-worklist"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/collections?legal_entity_id="+collectionCompany.String()), http.StatusServiceUnavailable)
}

// hrefs are the links' addresses.
func hrefs(links []*html.Node) []string {
	out := make([]string, 0, len(links))
	for _, a := range links {
		out = append(out, attrOf(a, "href"))
	}
	return out
}

// dunningRunOf is a run of the stub's company in the status, with
// figures in every field.
func dunningRunOf(id uuid.UUID, status string) *gen.DunningRun {
	return &gen.DunningRun{ID: id, Version: 3, CreatedAt: dayAt("2026-06-30"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-30"),
		LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH", KeyDate: dayAt("2026-06-30"), Status: status, Currency: "EUR",
		NoticeCount: 1, ItemCount: 2, OverdueAmount: eur("250.00"), ChargeAmount: eur("5.00"), InterestAmount: eur("1.23"), TotalAmount: eur("256.23"),
		GraceDays: 3, MinimumAmount: eur("10.00"), InterestRatePercent: gen.NewOptString("8.500"), BelowMinimumNoticeCount: 1, BelowMinimumAmount: eur("4.00"),
		DisputedItemCount: 1, DisputedAmount: eur("50.00"), BlockedAmount: eur("0.00"), PromisedAmount: eur("0.00"),
		DisputedItems: []gen.DunningRunDisputedItem{{DisputeCaseID: uuid.New(), CustomerID: uuid.New(), CustomerNumber: "BP3", FiscalYear: 2026,
			JournalEntryID: uuid.New(), LineNo: 1, DocumentNumber: "1800000009", NetDueDate: dayAt("2026-04-30"), DaysOverdue: 61, Amount: eur("50.00"),
			LocalAmount: eur("50.00")}},
		BlockedItems: []gen.DunningRunBlockedItem{}, PromisedItems: []gen.DunningRunPromisedItem{}}
}

// noticesOf is a page of one notice with a next page: two items, its
// charges posted by a debit memo in a status the workspace does not know.
func noticesOf(run uuid.UUID) *gen.DunningNoticePage {
	item := func(no int32, doc string, ref gen.OptString) gen.DunningNoticeItem {
		return gen.DunningNoticeItem{ItemNo: no, FiscalYear: 2026, JournalEntryID: uuid.New(), LineNo: 1, DocumentNumber: doc, Reference: ref,
			DocumentDate: dayAt("2026-03-01"), NetDueDate: dayAt("2026-03-31"), DaysOverdue: 91, Amount: eur("125.00"), LocalAmount: eur("125.00"),
			PreviousLevel: 1, Level: 2, InterestAmount: eur("0.62")}
	}
	return &gen.DunningNoticePage{NextPageToken: gen.NewOptString("n2"), Items: []gen.DunningNotice{{ID: uuid.New(), DunningRunID: run,
		CustomerID: uuid.New(), CustomerNumber: "BP2", CustomerName: "Southwind", Level: 2, ItemCount: 2, OverdueAmount: eur("250.00"),
		ChargeAmount: eur("5.00"), InterestAmount: eur("1.23"), TotalAmount: eur("256.23"),
		Items: []gen.DunningNoticeItem{item(1, "1800000001", gen.NewOptString("INV-1")), item(2, "1800000002", gen.OptString{})},
		ChargeDocument: gen.NewOptDunningChargeDocument(gen.DunningChargeDocument{CustomerInvoiceID: uuid.New(), CustomerInvoiceNumber: "DM-1",
			JournalEntryID: uuid.New(), JournalEntryYear: 2026, PostingDate: dayAt("2026-06-30"), Status: "parked"})}}}
}

// TestDunningRunsStubbed: the runs' list with its company, status and
// next page, a status the workspace does not know and the new run's form
// on the company's date today; the start checked before the API, refused
// by it and done; a person who may not start runs told so; the list's
// filter not valid and its refusal.
func TestDunningRunsStubbed(t *testing.T) {
	t.Parallel()
	run := uuid.New()
	st := collectionStub(collectionPerms...)
	created := &bodies{}
	st.routes["GET /v1/dunning-runs"] = answerOf(t, &gen.DunningRunPage{Items: []gen.DunningRun{*dunningRunOf(run, "proposed"),
		*dunningRunOf(uuid.New(), "archived")}, NextPageToken: gen.NewOptString("r2")})
	st.routes["POST /v1/dunning-runs"] = created.answering(answer(422, problemJSON(422, "collections.no_dunning_levels")))
	_, b, token := stubStack(t, st)
	l := b.get("/dunning?status=proposed&legal_entity_id=" + collectionCompany.String() + "&page=r1").page(t)
	holds(t, "the list", l.mainText(), "Dunning runs", "Start a dunning run", "2026-06-30 2000 Acme GmbH Proposed 1 250.00 EUR 256.23 EUR 2026-06-30",
		"archived")
	if more := nextPageOf(l, 0); !strings.Contains(more, "page=r2") || !strings.Contains(more, "status=proposed") {
		t.Errorf("next page: got %q", more)
	}
	for k, v := range map[string]string{"legal_entity_id": collectionCompany.String(), "status": "proposed", "page_token": "r1"} {
		if !asked(st, k, v) {
			t.Errorf("the list's filter %s=%s: not asked of the API", k, v)
		}
	}
	f := l.form("/dunning/new")
	if field(f, "key_date") != "2026-06-30" || field(f, "idempotency_key") == "" {
		t.Errorf("the new run's form: key date %q, want the company's today, and a key", field(f, "key_date"))
	}
	status(t, "a company that is no id", b.get("/dunning?legal_entity_id=x"), http.StatusBadRequest)

	start := func(company, keyDate string) response {
		return b.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
			"legal_entity_id": {company}, "key_date": {keyDate}})
	}
	bad := start("", "30.06.2026")
	status(t, "nothing valid", bad, http.StatusUnprocessableEntity)
	holds(t, "nothing valid", bad.page(t).mainText(), "Choose the company")
	if created.last() != "" {
		t.Error("a start that is not valid: sent to the API")
	}
	refused := start(collectionCompany.String(), "2026-06-30")
	status(t, "a company without levels", refused, http.StatusUnprocessableEntity)
	holds(t, "the refusal", refused.page(t).mainText(), "The run was not started", "The company has no dunning levels")
	if got := created.last(); !strings.Contains(got, `"key_date":"2026-06-30"`) || !strings.Contains(got, collectionCompany.String()) {
		t.Errorf("the start: sent %s", got)
	}
	created201, err := json.Marshal(dunningRunOf(run, "proposed"))
	if err != nil {
		t.Fatal(err)
	}
	st.routes["POST /v1/dunning-runs"] = answer(http.StatusCreated, string(created201))
	done := start(collectionCompany.String(), "2026-06-30")
	if done.status != http.StatusSeeOther || done.location() != "/dunning/"+run.String()+"?done=started" {
		t.Errorf("started: got %d to %q, want the run's page", done.status, done.location())
	}

	st.routes["GET /v1/dunning-runs"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get("/dunning"), http.StatusForbidden)

	_, reader, readerToken := stubStack(t, collectionStub(permReadDunning))
	barred := reader.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {readerToken}, "idempotency_key": {uuid.NewString()}})
	status(t, "a reader's start", barred, http.StatusForbidden)
	holds(t, "a reader's start", barred.page(t).mainText(), "You do not have the permission to start dunning runs.")
}

// TestDunningRunStubbed: a proposed run with its figures, notices, items
// and disputed items and its confirmation at its ETag, refused and done;
// a confirmed one cancelled with a reason, checked before the API,
// refused with the reason kept and done; its notices refused in their
// place; a run not found or refused; a reader offered no decision.
func TestDunningRunStubbed(t *testing.T) {
	t.Parallel()
	run := uuid.New()
	path := "/dunning/" + run.String()
	api := "/v1/dunning-runs/" + run.String()
	st := collectionStub(collectionPerms...)
	cancelled := &bodies{}
	st.routes["GET "+api] = taggedOf(t, `"3"`, dunningRunOf(run, "proposed"))
	st.routes["GET "+api+"/notices"] = answerOf(t, noticesOf(run))
	st.routes["POST "+api+":confirm"] = answer(409, problemJSON(409, "collections.proposal_stale"))
	st.routes["POST "+api+":cancel"] = cancelled.answering(answer(409, problemJSON(409, "collections.run_superseded")))
	_, b, token := stubStack(t, st)
	p := b.get(path + "?done=started&page=n1").page(t)
	holds(t, "the proposed run", p.mainText(), "Dunning run 2000 Proposed", "The run is started.", "Company 2000 Acme GmbH", "Key date 2026-06-30",
		"Notices 1", "Items 2", "Overdue 250.00 EUR", "Charges 5.00 EUR", "Interest 1.23 EUR", "Total 256.23 EUR", "Grace days 3", "Minimum amount 10.00 EUR",
		"Interest rate, percent a year 8.500", "Notices below the minimum 1 items 4.00 EUR", "Disputed items 1 items 50.00 EUR",
		"Southwind BP2 2 2 250.00 EUR 5.00 EUR 1.23 EUR 256.23 EUR DM-1 parked",
		"BP2 1800000001 INV-1 2026-03-31 91 125.00 EUR 125.00 EUR 1 to 2 0.62 EUR", "1800000009 BP3 2026-04-30 61 50.00 EUR 50.00 EUR", "Confirm the run")
	if !asked(st, "page_token", "n1") {
		t.Error("the notices' page: not asked of the API")
	}
	if more := nextPageOf(p, 0); more != path+"?page=n2" {
		t.Errorf("the notices' next page: got %q", more)
	}
	f := p.form(path + "/confirm")
	if field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
		t.Errorf("the confirmation: If-Match %q, want the run's ETag, and a key", field(f, "if_match"))
	}
	decide := func(verb, reason string) response {
		return b.do(http.MethodPost, path+"/"+verb, url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()},
			"comment": {reason}})
	}
	stale := decide("confirm", "")
	status(t, "a stale proposal", stale, http.StatusConflict)
	holds(t, "a stale proposal", stale.page(t).mainText(), "The run was not changed", "Start a new run.", "collections.proposal_stale")
	st.routes["POST "+api+":confirm"] = answerOf(t, dunningRunOf(run, "confirmed"))
	if done := decide("confirm", ""); done.status != http.StatusSeeOther || done.location() != path+"?done=confirmed" {
		t.Errorf("confirmed: got %d to %q, want the run", done.status, done.location())
	}

	st.routes["GET "+api] = taggedOf(t, `"4"`, dunningRunOf(run, "confirmed"))
	confirmed := b.get(path).page(t)
	if f := confirmed.form(path + "/cancel"); field(f, "if_match") != `"4"` {
		t.Errorf("the cancellation: If-Match %q, want the run's ETag", field(f, "if_match"))
	}
	if len(confirmed.all("dialog", "")) != 0 || !strings.Contains(confirmed.mainText(), "each debit memo it posted is reversed") {
		t.Error("the cancellation: not a danger form in the page saying what follows")
	}
	blank := decide("cancel", "  ")
	status(t, "no reason", blank, http.StatusUnprocessableEntity)
	holds(t, "no reason", blank.page(t).mainText(), "Cancel the confirmed run")
	long := decide("cancel", strings.Repeat("x", 201))
	status(t, "a reason too long", long, http.StatusUnprocessableEntity)
	holds(t, "a reason too long", long.page(t).mainText(), "The reason is longer than the API takes")
	if cancelled.last() != "" {
		t.Error("a cancellation without a valid reason: sent to the API")
	}
	superseded := decide("cancel", "Wrong key date")
	status(t, "a superseded run", superseded, http.StatusConflict)
	if got := textarea(superseded.page(t).form(path + "/cancel")); got != "Wrong key date" {
		t.Errorf("the reason typed: got %q, want it kept", got)
	}
	if !strings.Contains(cancelled.last(), `"reason":"Wrong key date"`) {
		t.Errorf("the cancellation: sent %s", cancelled.last())
	}
	st.routes["POST "+api+":cancel"] = answerOf(t, dunningRunOf(run, "cancelled"))
	if done := decide("cancel", "Wrong key date"); done.status != http.StatusSeeOther || done.location() != path+"?done=cancelled" {
		t.Errorf("cancelled: got %d to %q, want the run", done.status, done.location())
	}
	gone := dunningRunOf(run, "cancelled")
	gone.CancellationReason = gen.NewOptString("Wrong key date")
	st.routes["GET "+api] = taggedOf(t, `"5"`, gone)
	st.routes["GET "+api+"/notices"] = answer(403, problemJSON(403, "auth.forbidden"))
	c := b.get(path).page(t)
	holds(t, "the cancelled run", c.mainText(), "Cancelled", "The run is cancelled Wrong key date", "The notices could not be shown")
	if len(c.all("form", "erp-action-form")) != 0 {
		t.Error("a cancelled run: offers a decision")
	}
	st.routes["GET "+api+"/notices"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the notices down", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET "+api] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a run not found", b.get(path), http.StatusNotFound)
	st.routes["GET "+api] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "a run refused", b.get(path), http.StatusForbidden)
	status(t, "a run that is no id", b.get("/dunning/x"), http.StatusNotFound)
	status(t, "a decision on no id", b.do(http.MethodPost, "/dunning/x/confirm", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "a decision without its fields", b.do(http.MethodPost, path+"/confirm", url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	reading := collectionStub(permReadDunning)
	reading.routes["GET "+api] = taggedOf(t, `"3"`, dunningRunOf(run, "proposed"))
	reading.routes["GET "+api+"/notices"] = answerOf(t, &gen.DunningNoticePage{Items: []gen.DunningNotice{}})
	_, reader, _ := stubStack(t, reading)
	r := reader.get(path).page(t)
	holds(t, "the reader's run", r.mainText(), "You do not have the permission to confirm or cancel dunning runs.", "The run proposes no notice")
	if len(r.all("form", "erp-action-form")) != 0 {
		t.Error("a reader: offered a decision")
	}
}

// disputeOf is a case of the stub's company in the status: two items, the
// second resolved by a credit memo.
func disputeOf(id uuid.UUID, status string) *gen.DisputeCase {
	return &gen.DisputeCase{ID: id, Version: 2, CreatedAt: dayAt("2026-06-01"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-01"),
		LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: uuid.New(), CustomerNumber: "BP2",
		CustomerName: "Southwind", FiscalYear: 2026, JournalEntryID: uuid.New(), LineNo: 1, DocumentNumber: "1800000001",
		Reference: gen.NewOptString("INV-1"), DisputedAmount: eur("80.00"), LocalDisputedAmount: eur("80.00"), Reason: "Priced above the quotation",
		AssigneeName: gen.NewOptString("Avery Lee"), Note: gen.NewOptString("Called the buyer"), Status: status,
		Items: []gen.DisputeCaseItem{
			{ItemNo: 1, FiscalYear: 2026, JournalEntryID: uuid.New(), LineNo: 1, DocumentNumber: "1800000001", DisputedAmount: eur("30.00"),
				LocalDisputedAmount: eur("30.00")},
			{ItemNo: 2, FiscalYear: 2026, JournalEntryID: uuid.New(), LineNo: 1, DocumentNumber: "1800000002", Reference: gen.NewOptString("INV-2"),
				DisputedAmount: eur("50.00"), LocalDisputedAmount: eur("50.00"), AcceptedAmount: gen.NewOptMoney(eur("50.00")),
				CreditMemoID: gen.NewOptUUID(uuid.New()), CreditMemoNumber: gen.NewOptString("CM-1")}}}
}

// TestDisputesStubbed: the cases' list with its company, status and next
// page and a status the workspace does not know; the list's filter not
// valid and its refusal.
func TestDisputesStubbed(t *testing.T) {
	t.Parallel()
	st := collectionStub(collectionPerms...)
	st.routes["GET /v1/dispute-cases"] = answerOf(t, &gen.DisputeCasePage{Items: []gen.DisputeCase{*disputeOf(uuid.New(), "open"),
		*disputeOf(uuid.New(), "escalated")}, NextPageToken: gen.NewOptString("d2")})
	_, b, _ := stubStack(t, st)
	l := b.get("/disputes?status=open&page=d1&legal_entity_id=" + collectionCompany.String()).page(t)
	holds(t, "the list", l.mainText(), "Dispute cases", "1800000001 INV-1 Southwind BP2 80.00 EUR Priced above the quotation Avery Lee Open 2026-06-01",
		"escalated")
	if more := nextPageOf(l, 0); !strings.Contains(more, "page=d2") || !strings.Contains(more, "status=open") {
		t.Errorf("next page: got %q", more)
	}
	for k, v := range map[string]string{"legal_entity_id": collectionCompany.String(), "status": "open", "page_token": "d1"} {
		if !asked(st, k, v) {
			t.Errorf("the list's filter %s=%s: not asked of the API", k, v)
		}
	}
	status(t, "a company that is no id", b.get("/disputes?legal_entity_id=x"), http.StatusBadRequest)
	st.routes["GET /v1/dispute-cases"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the list refused", b.get("/disputes"), http.StatusForbidden)
	st.routes["GET /v1/dispute-cases"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/disputes"), http.StatusServiceUnavailable)
}

// TestDisputeStubbed: an open case with both decisions at its ETag; the
// resolution checked before the API, sent with the amounts typed in the
// case's currency, refused with what was typed kept, and done; the
// closing checked, refused with the reason kept and done; a closed case
// with its outcome and no decision; a case not found or refused; a reader
// offered no decision.
func TestDisputeStubbed(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	path := "/disputes/" + id.String()
	api := "/v1/dispute-cases/" + id.String()
	st := collectionStub(collectionPerms...)
	sent := &bodies{}
	st.routes["GET "+api] = taggedOf(t, `"2"`, disputeOf(id, "open"))
	st.routes["POST "+api+":resolve"] = sent.answering(answer(422, problemJSON(422, "collections.no_invoice")))
	st.routes["POST "+api+":close"] = sent.answering(answer(409, problemJSON(409, "collections.dispute_closed")))
	_, b, token := stubStack(t, st)
	p := b.get(path + "?done=resolved").page(t)
	holds(t, "the open case", p.mainText(), "Dispute case 1800000001 Open", "The case is resolved.", "Customer Southwind BP2",
		"Disputed amount 80.00 EUR", "Reason Priced above the quotation", "Assignee Avery Lee", "Note Called the buyer",
		"1 1800000001 30.00 EUR 30.00 EUR – –", "2 1800000002 INV-2 50.00 EUR 50.00 EUR 50.00 EUR CM-1", "Resolve the case", "Close the case")
	for _, verb := range []string{"resolve", "close"} {
		if f := p.form(path + "/" + verb); field(f, "if_match") != `"2"` || field(f, "idempotency_key") == "" {
			t.Errorf("%s: If-Match %q, want the case's ETag, and a key", verb, field(f, "if_match"))
		}
	}
	post := func(verb string, v url.Values) response {
		v.Set("csrf_token", token)
		v.Set("if_match", `"2"`)
		v.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, path+"/"+verb, v)
	}
	bad := post("resolve", url.Values{"resolution": {"waive"}, "comment": {" "}, "posting_date": {"x"}, "accepted_1": {"abc"}})
	status(t, "nothing valid", bad, http.StatusUnprocessableEntity)
	holds(t, "nothing valid", bad.page(t).mainText(), "Choose the resolution", "Enter an amount, such as 120.50")
	if sent.last() != "" {
		t.Error("a resolution that is not valid: sent to the API")
	}
	refused := post("resolve", url.Values{"resolution": {"credit_memo"}, "comment": {"Price error"}, "posting_date": {"2026-06-30"},
		"accepted_2": {"20.50"}, "accepted_1": {"10.00"}, "currency": {"EUR"}})
	status(t, "no invoice to credit", refused, http.StatusUnprocessableEntity)
	holds(t, "no invoice to credit", refused.page(t).mainText(), "The case was not changed", "write it off instead")
	if got := sent.last(); !strings.Contains(got, `"items":[{"item_no":1,"accepted_amount":{"amount":"10.00","currency":"EUR"}},{"item_no":2,"accepted_amount":{"amount":"20.50","currency":"EUR"}}]`) ||
		!strings.Contains(got, `"posting_date":"2026-06-30"`) || !strings.Contains(got, `"resolution":"credit_memo"`) {
		t.Errorf("the resolution: sent %s", got)
	}
	if f := refused.page(t).form(path + "/resolve"); field(f, "accepted_2") != "20.50" {
		t.Errorf("the amount typed: got %q, want it kept", field(f, "accepted_2"))
	}
	st.routes["POST "+api+":resolve"] = sent.answering(answerOf(t, disputeOf(id, "accepted")))
	if done := post("resolve", url.Values{"resolution": {"write_off"}, "comment": {"Price error"}}); done.status != http.StatusSeeOther ||
		done.location() != path+"?done=resolved" {
		t.Errorf("resolved: got %d to %q, want the case", done.status, done.location())
	}
	if got := sent.last(); strings.Contains(got, `"items":[{`) || strings.Contains(got, "posting_date") {
		t.Errorf("a resolution of every item in full: sent %s", got)
	}

	blank := post("close", url.Values{"outcome": {"maybe"}, "comment": {""}})
	status(t, "no outcome", blank, http.StatusUnprocessableEntity)
	holds(t, "no outcome", blank.page(t).mainText(), "Choose the outcome")
	closed := post("close", url.Values{"outcome": {"rejected"}, "comment": {"Priced as quoted"}})
	status(t, "closed already", closed, http.StatusConflict)
	holds(t, "closed already", closed.page(t).mainText(), "The case is closed already.")
	if got := textarea(closed.page(t).form(path + "/close")); got != "Priced as quoted" {
		t.Errorf("the reason typed: got %q, want it kept", got)
	}
	if got := sent.last(); got != `{"outcome":"rejected","reason":"Priced as quoted"}` {
		t.Errorf("the closing: sent %s", got)
	}
	st.routes["POST "+api+":close"] = answerOf(t, disputeOf(id, "rejected"))
	if done := post("close", url.Values{"outcome": {"rejected"}, "comment": {"Priced as quoted"}}); done.location() != path+"?done=closed" {
		t.Errorf("closed: got %d to %q, want the case", done.status, done.location())
	}

	resolved := disputeOf(id, "accepted")
	resolved.CloseReason, resolved.ClosedAt, resolved.ClosedByName = gen.NewOptString("Price error"), gen.NewOptDateTime(dayAt("2026-06-30")),
		gen.NewOptString("Avery Lee")
	resolved.Resolution, resolved.AcceptedAmount, resolved.LocalAcceptedAmount = gen.NewOptString("write_off"), gen.NewOptMoney(eur("80.00")),
		gen.NewOptMoney(eur("80.00"))
	resolved.PostingDate, resolved.WriteOffJournalEntryNumber = gen.NewOptDate(dayAt("2026-06-30")), gen.NewOptString("1900000007")
	st.routes["GET "+api] = taggedOf(t, `"3"`, resolved)
	r := b.get(path).page(t)
	holds(t, "the resolved case", r.mainText(), "Accepted", "Closed by Avery Lee", "Closed on 2026-06-30", "Reason Price error", "Resolution Write-off",
		"Accepted 80.00 EUR", "Posting date 2026-06-30", "Write-off entry 1900000007")
	if len(r.all("form", "erp-action-form")) != 0 {
		t.Error("a closed case: offers a decision")
	}
	st.routes["GET "+api] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a case not found", b.get(path), http.StatusNotFound)
	st.routes["GET "+api] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "a case refused", b.get(path), http.StatusForbidden)
	status(t, "a case that is no id", b.get("/disputes/x"), http.StatusNotFound)
	for _, verb := range []string{"resolve", "close"} {
		status(t, verb+" on no id", b.do(http.MethodPost, "/disputes/x/"+verb, url.Values{"csrf_token": {token}}), http.StatusNotFound)
		status(t, verb+" without its fields", b.do(http.MethodPost, path+"/"+verb, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}

	reading := collectionStub(permReadDisputes)
	reading.routes["GET "+api] = taggedOf(t, `"2"`, disputeOf(id, "open"))
	_, reader, _ := stubStack(t, reading)
	rd := reader.get(path).page(t)
	holds(t, "the reader's case", rd.mainText(), "You do not have the permission to resolve or close dispute cases.")
	if len(rd.all("form", "erp-action-form")) != 0 {
		t.Error("a reader: offered a decision")
	}
}

// TestCollectionsWithoutThePerson: the person cannot be read on any of
// the lane's pages and forms, which say so and read nothing more; a page
// whose read ends the session sends them to sign in again; a start
// without its form's key is refused.
func TestCollectionsWithoutThePerson(t *testing.T) {
	t.Parallel()
	id := uuid.New().String()
	st := collectionStub(collectionPerms...)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, token := stubStack(t, st)
	for _, page := range []string{"/collections", "/dunning", "/dunning/" + id, "/disputes", "/disputes/" + id} {
		status(t, page, b.get(page), http.StatusServiceUnavailable)
	}
	for _, form := range []string{"/dunning/new", "/dunning/" + id + "/confirm", "/disputes/" + id + "/resolve", "/disputes/" + id + "/close"} {
		got := b.do(http.MethodPost, form, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()}})
		status(t, form, got, http.StatusServiceUnavailable)
	}
	status(t, "a start without its key", b.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	ended := collectionStub(collectionPerms...)
	for _, route := range []string{"GET /v1/dunning-runs", "GET /v1/dispute-cases"} {
		ended.routes[route] = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
			answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
		}
	}
	_, e, _ := stubStack(t, ended)
	for _, page := range []string{"/dunning", "/dunning/" + id, "/disputes/" + id} {
		if got := e.get(page); got.status != http.StatusSeeOther {
			t.Errorf("%s with the session over: got %d, want to sign in again", page, got.status)
		}
	}
}
