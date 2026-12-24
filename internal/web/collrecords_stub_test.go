package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The collector's records (lane scrcoll) on the API's answers, from a stub
// behind the real sign-in: each kind's list, page, decision and form, a
// refusal in its place and what was sent; and the dispute case's form and
// its assignee and note.

// collRecPerms are every permission the records' screens hide by.
var collRecPerms = append([]string{permAssignCollectors, permWriteWorklist, permBlockDunning, permReadSuppliers, permReadAccess, permReadEntries},
	collectionPerms...)

// collRecIDs are the stub's records and customer.
var collRecIDs = struct{ assignment, contact, promise, block, customer, entry uuid.UUID }{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(),
	uuid.New()}

// collRecAt is the stub's records' time.
var collRecAt = time.Date(2026, 6, 30, 9, 15, 0, 0, time.UTC)

// collRecs are the stub's one record of each kind.
type collRecs struct {
	assignment gen.CollectorAssignment
	contact    gen.CustomerContact
	promise    gen.PromiseToPay
	block      gen.DunningBlock
}

// collRecsOf are the stub's records, as the API answers them.
func collRecsOf() collRecs {
	at, ids := collRecAt, collRecIDs
	assignment := gen.CollectorAssignment{ID: ids.assignment, LegalEntityID: collectionCompany, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: ids.customer, CustomerNumber: "BP1", CustomerName: "Southwind", CollectorName: "Avery Lee", CollectorActive: true, Status: "active",
		CreatedAt: at, Version: 2}
	contact := gen.CustomerContact{ID: ids.contact, Version: 1, CreatedAt: at, UpdatedAt: at, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: ids.customer, CustomerNumber: "BP1", CustomerName: "Southwind", ContactedAt: at, Outcome: "reached", OutcomeName: "Reached",
		ContactedByName: "Robin", Note: gen.NewOptString("Will pay on Friday")}
	promise := gen.PromiseToPay{ID: ids.promise, Version: 1, CreatedAt: at, UpdatedAt: at, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: ids.customer, CustomerNumber: "BP1", CustomerName: "Southwind", PromisedAmount: eur("100.00"), PromisedDate: dayAt("2026-07-10"),
		Status: "open", StatusDate: dayAt("2026-06-30"), PaidAmount: eur("0.00"), CreatedByName: "Robin", Items: []gen.PromiseToPayItem{{FiscalYear: 2026, JournalEntryID: ids.entry, LineNo: 1, DocumentNumber: "100000001", NetDueDate: dayAt("2026-03-31"),
			Amount: eur("100.00"), LocalAmount: eur("100.00"), Open: true}}}
	block := gen.DunningBlock{ID: ids.block, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: ids.customer, CustomerNumber: "BP1",
		CustomerName: "Southwind", Reason: "Agreed by phone", ValidTo: dayAt("2026-07-31"), Status: "active", Version: 3}
	return collRecs{assignment, contact, promise, block}
}

// collRecStub is collectionStub with every kind's list and record, the
// customer BP1 Southwind, its one open item and the tenant's one person.
func collRecStub(t *testing.T, perms ...string) *stubbed {
	t.Helper()
	st := collectionStub(perms...)
	at, ids, recs := collRecAt, collRecIDs, collRecsOf()
	assignment, contact, promise, block := recs.assignment, recs.contact, recs.promise, recs.block
	for route, h := range map[string]http.HandlerFunc{
		"GET /v1/collector-assignments":  answerOf(t, &gen.CollectorAssignmentPage{Items: []gen.CollectorAssignment{assignment}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/collector-assignments/": taggedOf(t, `"2"`, &assignment),
		"GET /v1/customer-contacts":      answerOf(t, &gen.CustomerContactPage{Items: []gen.CustomerContact{contact}}),
		"GET /v1/customer-contacts/":     answerOf(t, &contact),
		"GET /v1/promises-to-pay":        answerOf(t, &gen.PromiseToPayPage{Items: []gen.PromiseToPay{promise}}),
		"GET /v1/promises-to-pay/":       answerOf(t, &promise),
		"GET /v1/dunning-blocks":         answerOf(t, &gen.DunningBlockPage{Items: []gen.DunningBlock{block}}),
		"GET /v1/dunning-blocks/":        taggedOf(t, `"3"`, &block),
		"GET /v1/business-partners":      answer(200, `{"items":[`+partnerJSON(ids.customer, "BP1", "Southwind")+`]}`),
		"GET /v1/open-items": answerOf(t, &gen.OpenItemPage{Items: []gen.OpenItem{{FiscalYear: 2026, JournalEntryID: ids.entry, LineNo: 1,
			LegalEntityID: collectionCompany, PostingDate: dayAt("2026-03-01"), Amount: eur("100.00"), AmountLc: eur("100.00"), DocumentNumber: "100000001",
			PartnerID: gen.NewOptUUID(ids.customer)}}, NextPageToken: gen.NewOptString("i2")}),
		"GET /v1/principals": answerOf(t, &gen.PrincipalPage{Items: []gen.Principal{{ID: uuid.New(), Version: 1, CreatedAt: at, CreatedBy: uuid.New(),
			UpdatedAt: at, Kind: "human", DisplayName: "Avery Lee", Status: "active"}}}),
		"GET /v1/principal-names": answer(200, `{"items":[]}`),
	} {
		st.routes[route] = h
	}
	return st
}

// TestCollRecordListsStubbed: each kind's list names its records, links
// each to its page and the new record's form, keeps the next page's
// token; a company that is no id, and the API's refusal.
func TestCollRecordListsStubbed(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	_, b, _ := stubStack(t, st)
	for kind, want := range map[string][]string{
		ui.CollCollectors: {"Collector assignments", "Southwind", "Avery Lee", "Active"},
		ui.CollContacts:   {"Contacts with customers", "Reached", "Robin"},
		ui.CollPromises:   {"Promises to pay", "100.00 EUR", "2026-07-10", "Open"},
		ui.CollBlocks:     {"Dunning blocks", "The whole customer", "Agreed by phone", "2026-07-31"},
	} {
		t.Run(kind, func(t *testing.T) {
			r := b.get(ui.CollListPath(kind, url.Values{ui.FieldStatus: {"active"}}))
			status(t, kind, r, http.StatusOK)
			holds(t, kind, r.page(t).mainText(), want...)
			if !strings.Contains(r.body, `href="`+ui.CollNewPath(kind, nil)) {
				t.Errorf("%s: got no link to the new record's form", kind)
			}
			status(t, kind+" company no id", b.get(ui.CollListPath(kind, url.Values{ui.FieldCompany: {"x"}})), http.StatusBadRequest)
		})
	}
	if !strings.Contains(b.get(ui.CollectorsPath).body, "page=n2") {
		t.Error("the assignments' next page: not linked")
	}
	if !asked(st, "status", "active") {
		t.Error("the status tab: not asked of the API")
	}
	st.routes["GET /v1/dunning-blocks"] = answer(403, problemJSON(403, "auth.permission_denied"))
	status(t, "blocks refused", b.get(ui.BlocksPath), http.StatusForbidden)
	st.routes["GET /v1/dunning-blocks"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get(ui.BlocksPath), http.StatusServiceUnavailable)
	_, rb, _ := stubStack(t, collRecStub(t, permReadWorklist, permReadDunning))
	if strings.Contains(rb.get(ui.CollectorsPath).body, ui.CollNewPath(ui.CollCollectors, nil)) {
		t.Error("a person who may only read: got the new record's form offered")
	}
	holds(t, "the worklist's links", rb.get(ui.CollectionsPath).page(t).mainText(), "Collector assignments", "Contacts with customers", "Promises to pay",
		"Dunning blocks")
}

// TestCollRecordPagesStubbed: each record's page; an active assignment and
// block offer their decision, done or refused; a page not found; a
// person who may only read is offered none.
func TestCollRecordPagesStubbed(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	_, b, token := stubStack(t, st)
	ids := collRecIDs
	for kind, c := range map[string]struct {
		id   uuid.UUID
		want []string
	}{
		ui.CollCollectors: {ids.assignment, []string{"Collector assignment", "Avery Lee", "Remove the assignment"}},
		ui.CollContacts:   {ids.contact, []string{"Will pay on Friday", "Reached"}},
		ui.CollPromises:   {ids.promise, []string{"Open now", "100000001", "Still open"}},
		ui.CollBlocks:     {ids.block, []string{"Release the block", "Agreed by phone"}},
	} {
		holds(t, kind, b.get(ui.CollRecordPath(kind, c.id.String())).page(t).mainText(), c.want...)
	}
	status(t, "no id", b.get(ui.CollRecordPath(ui.CollBlocks, "x")), http.StatusNotFound)
	remove := ui.CollRecordPath(ui.CollCollectors, ids.assignment.String()) + "/" + ui.CollRemove
	release := ui.CollRecordPath(ui.CollBlocks, ids.block.String()) + "/" + ui.CollRelease
	recs := collRecsOf()
	st.routes["POST /v1/collector-assignments/"] = answer(200, mustJSON(t, &recs.assignment))
	st.routes["POST /v1/dunning-blocks/"] = answer(200, mustJSON(t, &recs.block))
	r := arPost(b, token, remove, url.Values{})
	status(t, "removed", r, http.StatusSeeOther)
	if !strings.HasSuffix(r.location(), "?done=removed") {
		t.Errorf("removed: sent to %q", r.location())
	}
	status(t, "released", arPost(b, token, release, url.Values{}), http.StatusSeeOther)
	status(t, "no id", arPost(b, token, ui.CollRecordPath(ui.CollBlocks, "x")+"/"+ui.CollRelease, url.Values{}), http.StatusNotFound)
	status(t, "not the page's form", arPost(b, token, release, url.Values{"if_match": {""}}), http.StatusBadRequest)
	st.routes["POST /v1/dunning-blocks/"] = answer(409, problemJSON(409, "collections.block_released"))
	refused := arPost(b, token, release, url.Values{})
	status(t, "released twice", refused, http.StatusConflict)
	holds(t, "released twice", refused.page(t).mainText(), "The block was already released.")
	st.routes["GET /v1/dunning-blocks/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "gone", b.get(ui.CollRecordPath(ui.CollBlocks, ids.block.String())), http.StatusNotFound)

	_, rb, _ := stubStack(t, collRecStub(t, permReadWorklist, permReadDunning))
	if body := rb.get(ui.CollRecordPath(ui.CollCollectors, ids.assignment.String())).body; strings.Contains(body, remove) ||
		strings.Contains(body, `href="/customers/`) {
		t.Error("a person who may only read: got the removal offered or the customer linked")
	}
}

// collForm posts a record's form with the CSRF token and a fresh key.
func collForm(b *browser, token, kind string, fields url.Values) response {
	fields.Set("csrf_token", token)
	fields.Set("idempotency_key", uuid.NewString())
	return b.do(http.MethodPost, ui.CollNewPath(kind, nil), fields)
}

// TestCollRecordFormsStubbed: each form drawn, a promise's and a block's
// after their customer is chosen; what is wrong said at its field; sent,
// the record's page; refused, the API's words at the field; a person who
// may not record one is refused the form.
func TestCollRecordFormsStubbed(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	sent := &bodies{}
	recs := collRecsOf()
	for route, body := range map[string]string{"POST /v1/collector-assignments": mustJSON(t, &recs.assignment),
		"POST /v1/customer-contacts": mustJSON(t, &recs.contact), "POST /v1/promises-to-pay": mustJSON(t, &recs.promise),
		"POST /v1/dunning-blocks": mustJSON(t, &recs.block)} {
		st.routes[route] = sent.answering(answer(201, body))
	}
	_, b, token := stubStack(t, st)
	company := collectionCompany.String()
	holds(t, "assignment form", b.get(ui.CollNewPath(ui.CollCollectors, nil)).page(t).mainText(), "Assign a collector", "Avery Lee")
	contact := b.get(ui.CollNewPath(ui.CollContacts, nil)).body
	if !strings.Contains(contact, `value="2026-06-30"`) || !strings.Contains(contact, "Europe/Berlin") {
		t.Error("the contact's form: not dated the company's today in its zone")
	}
	holds(t, "choose", b.get(ui.CollNewPath(ui.CollPromises, nil)).page(t).mainText(), "Show the open items")
	chosen := b.get(ui.CollNewPath(ui.CollPromises, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}}))
	holds(t, "chosen", chosen.page(t).mainText(), "Southwind", "100000001")
	if !strings.Contains(chosen.body, "page=i2") {
		t.Error("the open items' next page: not linked")
	}
	item := "2026:" + collRecIDs.entry.String() + ":1"
	for name, c := range map[string]struct {
		kind   string
		fields url.Values
		want   int
		says   string
		body   string
	}{
		"assigned": {ui.CollCollectors, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollCollector: {uuid.NewString()}},
			http.StatusSeeOther, "", `"customer_id":"` + collRecIDs.customer.String()},
		"no collector": {ui.CollCollectors, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}}, 422, "Choose the collector.", ""},
		"no company":   {ui.CollCollectors, url.Values{ui.FieldCollCustomer: {"BP1"}}, 422, "Choose the company.", ""},
		"contact": {ui.CollContacts, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollContactDate: {"2026-06-30"},
			ui.FieldCollContactTime: {"09:30"}, ui.FieldOutcome: {"reached"}, ui.FieldCollNote: {"Pays Friday"}, ui.FieldCollResubmission: {"2026-07-03"}},
			http.StatusSeeOther, "", `"contacted_at":"2026-06-30T09:30:00+02:00"`},
		"contact wrong": {ui.CollContacts, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollContactDate: {"30.06.2026"},
			ui.FieldCollContactName: {strings.Repeat("x", 201)}, ui.FieldCollResubmission: {"soon"}}, 422, "Enter the outcome.", ""},
		"contact no time": {ui.CollContacts, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldCollContactDate: {"2026-06-30"},
			ui.FieldCollContactTime: {"9h"}, ui.FieldOutcome: {"reached"}}, 422, "Enter the time as hours and minutes", ""},
		"contact no date": {ui.CollContacts, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}, ui.FieldOutcome: {"reached"}}, 422,
			"Enter the date.", ""},
		"promise": {ui.CollPromises, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()}, ui.FieldCurrency: {"EUR"},
			ui.FieldCollAmount: {"100.00"}, ui.FieldDate: {"2026-07-10"}, ui.FieldClearingItem: {item}}, http.StatusSeeOther, "",
			`"promised_amount":{"amount":"100.00","currency":"EUR"}`},
		"promise wrong": {ui.CollPromises, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldCollAmount: {"lots"}, ui.FieldDate: {"later"}}, 422, "Choose at least one of the customer's open items.", ""},
		"promise empty": {ui.CollPromises, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()}}, 422,
			"Enter the amount promised.", ""},
		"promise no customer": {ui.CollPromises, url.Values{ui.FieldCompany: {company}}, 422, "Show the open items", ""},
		"block": {ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldCollReason: {"Agreed by phone"}, ui.FieldValidTo: {"2026-07-31"}, ui.FieldCollItemChoice: {item}}, http.StatusSeeOther, "",
			`"line_no":1`},
		"block wrong": {ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldValidTo: {"31.07.2026"}, ui.FieldCollItemChoice: {"x"}}, 422, "Enter the reason.", ""},
		"block no end": {ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldCollReason: {"Agreed"}}, 422, "Enter the date.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := collForm(b, token, c.kind, c.fields)
			status(t, name, r, c.want)
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says)
			}
			if c.body != "" && !strings.Contains(sent.last(), c.body) {
				t.Errorf("%s: sent %s, want %s in it", name, sent.last(), c.body)
			}
		})
	}
	st.routes["POST /v1/collector-assignments"] = answer(422, `{"type":"about:blank","title":"No","status":422,"code":"collections.collector_invalid",`+
		`"errors":[{"field":"collector_id","code":"invalid","message":"blocked"}]}`)
	refused := collForm(b, token, ui.CollCollectors, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"},
		ui.FieldCollCollector: {uuid.NewString()}})
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "This person cannot be the collector")
	status(t, "no key", b.do(http.MethodPost, ui.CollNewPath(ui.CollBlocks, nil), url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	st.routes["GET /v1/open-items"] = answer(403, problemJSON(403, "auth.permission_denied"))
	status(t, "items refused", b.get(ui.CollNewPath(ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}})),
		http.StatusForbidden)
	st.routes["GET /v1/open-items"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "items unread", b.get(ui.CollNewPath(ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}})),
		http.StatusServiceUnavailable)
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	status(t, "customer unknown", b.get(ui.CollNewPath(ui.CollBlocks, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP9"}})),
		http.StatusUnprocessableEntity)

	_, rb, rtoken := stubStack(t, collRecStub(t, permReadWorklist, permReadCompanies))
	status(t, "barred", rb.get(ui.CollNewPath(ui.CollContacts, nil)), http.StatusForbidden)
	status(t, "barred write", collForm(rb, rtoken, ui.CollContacts, url.Values{}), http.StatusForbidden)
}

// TestCollRecordReadsDegrade: the people and the company's day that
// cannot be read leave the form usable: the person themselves to choose,
// the contact's time in UTC.
func TestCollRecordReadsDegrade(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	st.routes["GET /v1/principals"] = answer(503, problemJSON(503, "platform.unavailable"))
	st.routes["GET /v1/legal-entities/"+collectionCompany.String()+"/today"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, st)
	status(t, "people unread", b.get(ui.CollNewPath(ui.CollCollectors, nil)), http.StatusOK)
	if body := b.get(ui.CollNewPath(ui.CollContacts, nil)).body; !strings.Contains(body, "Time (UTC)") {
		t.Error("the company's day unread: the contact's time not said to be UTC")
	}
	st.routes["GET /v1/legal-entities/"+collectionCompany.String()+"/today"] = answer(200,
		`{"legal_entity_id":"`+collectionCompany.String()+`","date":"2026-06-30","time_zone":"Nowhere/Atlantis"}`)
	if body := b.get(ui.CollNewPath(ui.CollContacts, nil)).body; !strings.Contains(body, "Time (UTC)") {
		t.Error("a zone the server does not know: the contact's time not said to be UTC")
	}
}

// TestDisputeOpenStubbed: the cases' list offers the form to a person who
// may open one; the form chooses the customer, lists its open items, and
// sends the items with an amount typed in their own currency, in the
// order listed; nothing typed, or an amount that is none, is said and not
// sent; the API's refusal is shown with what was typed kept.
func TestDisputeOpenStubbed(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	st.routes["GET /v1/dispute-cases"] = answer(200, `{"items":[]}`)
	sent := &bodies{}
	st.routes["POST /v1/dispute-cases"] = sent.answering(answer(http.StatusCreated, mustJSON(t, disputeOf(collRecIDs.promise, "open"))))
	_, b, token := stubStack(t, st)
	if !strings.Contains(b.get(ui.DisputesPath).body, `href="/disputes/new`) {
		t.Error("the cases' list: no way to open one")
	}
	company := collectionCompany.String()
	form := b.get(ui.CollNewPath(ui.CollDisputes, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}}))
	holds(t, "the form", form.page(t).mainText(), "Open a dispute case", "Southwind", "Disputed of 100000001", "Avery Lee")
	item := "2026:" + collRecIDs.entry.String() + ":1"
	fields := func(amount string) url.Values {
		return url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomerID: {collRecIDs.customer.String()}, ui.FieldCollReason: {"Priced too high"},
			ui.FieldClearingItem: {"x", item}, ui.FieldCollDisputed + "x": {"9"}, ui.FieldCollDisputed + item: {amount},
			ui.FieldCollCurrencyOf + item: {"EUR"}, ui.FieldCollNote: {"Asked for the quotation"}}
	}
	for name, c := range map[string]struct {
		amount string
		want   int
		says   string
	}{
		"opened":     {"30.00", http.StatusSeeOther, ""},
		"none typed": {"", http.StatusUnprocessableEntity, "Enter the amount disputed of at least one item."},
		"no amount":  {"lots", http.StatusUnprocessableEntity, "Enter an amount, such as 120.50"},
	} {
		t.Run(name, func(t *testing.T) {
			r := collForm(b, token, ui.CollDisputes, fields(c.amount))
			status(t, name, r, c.want)
			// A case opened here is not one on a short payment, whose
			// notice (scr142's "opened") says it is.
			if c.want == http.StatusSeeOther && !strings.HasSuffix(r.location(), "?done=case-opened") {
				t.Errorf("%s: got %q, want the case's page saying it is open", name, r.location())
			}
			if c.says != "" {
				holds(t, name, r.page(t).mainText(), c.says)
			}
		})
	}
	want := `"items":[{"fiscal_year":2026,"journal_entry_id":"` + collRecIDs.entry.String() + `","line_no":1,"disputed_amount":{"amount":"30.00","currency":"EUR"}}]`
	if !strings.Contains(sent.last(), want) || !strings.Contains(sent.last(), `"note":"Asked for the quotation"`) {
		t.Errorf("sent %s, want %s in it", sent.last(), want)
	}
	st.routes["POST /v1/dispute-cases"] = answer(409, problemJSON(409, "collections.dispute_exists"))
	refused := collForm(b, token, ui.CollDisputes, fields("30.00"))
	status(t, "in another case", refused, http.StatusConflict)
	holds(t, "in another case", refused.page(t).mainText(), "An item is already in another open dispute case.")
	if !strings.Contains(refused.body, `value="30.00"`) {
		t.Error("refused: the amount typed not kept")
	}
	_, rb, _ := stubStack(t, collRecStub(t, permReadDisputes))
	if strings.Contains(rb.get(ui.DisputesPath).body, `href="/disputes/new`) {
		t.Error("a person who may only read cases: offered to open one")
	}
}

// TestDisputeUpdateStubbed: an open case's page offers its assignee and
// note at the case's version; nobody and an empty note are sent as null;
// done, the page says so; a note too long is said and not sent; the API's
// refusal is shown with what was typed kept; a closed case offers none.
func TestDisputeUpdateStubbed(t *testing.T) {
	id := uuid.New()
	path, api := "/disputes/"+id.String(), "/v1/dispute-cases/"+id.String()
	st := collRecStub(t, collRecPerms...)
	c := disputeOf(id, "open")
	c.AssigneeID = gen.NewOptUUID(uuid.New())
	st.routes["GET "+api] = taggedOf(t, `"2"`, c)
	sent := &bodies{}
	st.routes["PATCH "+api] = sent.answering(answerOf(t, c))
	_, b, token := stubStack(t, st)
	p := b.get(path)
	if f := p.page(t).form(path + "/" + ui.DisputeUpdate); field(f, "if_match") != `"2"` || field(f, "idempotency_key") == "" {
		t.Errorf("the form: If-Match %q, want the case's ETag", field(f, "if_match"))
	}
	holds(t, "the case's assignee among the people", p.page(t).mainText(), "Avery Lee", "Called the buyer")
	post := func(v url.Values) response {
		v.Set("csrf_token", token)
		v.Set("if_match", `"2"`)
		v.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, path+"/"+ui.DisputeUpdate, v)
	}
	done := post(url.Values{ui.FieldCollAssignee: {""}, ui.FieldCollNote: {" "}})
	status(t, "cleared", done, http.StatusSeeOther)
	if got := sent.last(); got != `{"assignee_id":null,"note":null}` {
		t.Errorf("cleared: sent %s, want both null", got)
	}
	person := uuid.NewString()
	status(t, "set", post(url.Values{ui.FieldCollAssignee: {person}, ui.FieldCollNote: {"Call back"}}), http.StatusSeeOther)
	if got := sent.last(); got != `{"assignee_id":"`+person+`","note":"Call back"}` {
		t.Errorf("set: sent %s", got)
	}
	holds(t, "done", b.get(path+"?done=updated").page(t).mainText(), "The case is changed.")
	long := post(url.Values{ui.FieldCollNote: {strings.Repeat("n", 2001)}})
	status(t, "too long", long, http.StatusUnprocessableEntity)
	holds(t, "too long", long.page(t).mainText(), "This is too long.")
	st.routes["PATCH "+api] = answer(422, problemJSON(422, "collections.nothing_to_change"))
	refused := post(url.Values{ui.FieldCollNote: {"Same"}})
	status(t, "nothing to change", refused, http.StatusUnprocessableEntity)
	holds(t, "nothing to change", refused.page(t).mainText(), "nothing to change", "Same")
	status(t, "not a case", b.do(http.MethodPost, "/disputes/x/"+ui.DisputeUpdate, url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "not the page's form", b.do(http.MethodPost, path+"/"+ui.DisputeUpdate, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	st.routes["GET "+api] = taggedOf(t, `"3"`, disputeOf(id, "rejected"))
	if strings.Contains(b.get(path).body, path+"/"+ui.DisputeUpdate) {
		t.Error("a closed case: offered its assignee and note")
	}
}
