package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// contractJSON is a contract of the kind in the status, of company with
// supplier, valid through 2026, with a target of EUR 50,000.00 of which
// 1,200.00 is released, and one item on account (extra: further fields, a
// leading comma each).
func contractJSON(id, company, supplier, account uuid.UUID, kind, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"5100000123","kind":%q,"legal_entity_id":%q,"supplier_id":%q,"currency":"EUR","valid_from":"2026-01-01","valid_to":"2026-12-31",
		"target_value":%s,"consumed_value":%s,"status":%q,"items":[{"item_no":1,"material_key":"CHAIR-01","description":"Office chairs",
		"unit_price":%s,"price_unit":1,"uom_code":"EA","account_id":%q}]%s}`,
		id, uuid.New(), kind, company, supplier, moneyJSON("50000.00"), moneyJSON("1200.00"), status, moneyJSON("412.50"), account, extra)
}

// scheduleLineJSON is a schedule line of the contract: 40 EA of its item
// due on 15 December, worth EUR 16,500.00, at version 2 (extra: further
// fields, a leading comma each).
func scheduleLineJSON(contract uuid.UUID, no int, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-11-20T09:00:00Z","created_by":%q,"updated_at":"2026-11-20T09:00:00Z","contract_id":%q,
		"contract_document_number":"5100000123","line_no":%d,"contract_item_no":1,"material_key":"CHAIR-01","description":"Office chairs",
		"delivery_date":"2026-12-15","quantity":{"value":"40","unit":"EA"},"unit_price":%s,"price_unit":1,"amount":%s,"status":%q%s}`,
		uuid.New(), uuid.New(), contract, no, moneyJSON("412.50"), moneyJSON("16500.00"), status, extra)
}

// sentCall is a write the stub received: its headers and its body.
type sentCall struct {
	ifMatch, key, body string
}

// receive answers status and body and keeps what was sent in got.
func receive(got *sentCall, status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body) // a test's own stub: a body that cannot be read is an empty one
		*got = sentCall{ifMatch: r.Header.Get("If-Match"), key: r.Header.Get("Idempotency-Key"), body: string(sent)}
		answer(status, body)(w, r)
	}
}

// contractStub is the API of a tenant with one company, a supplier, an
// account and three contracts: an active scheduling agreement that renews
// one and is renewed, awarded by an RFQ, with a schedule of a line called
// off and two to call off and a next page; a draft contract; and an
// expired one whose supplier cannot be named.
type contractStub struct {
	st                                   *stubbed
	company, supplier, account           uuid.UUID
	agreement, draft, expired, order     uuid.UUID
	agreementPath, draftPath, linesRoute string
}

func newContractStub(permissions ...string) *contractStub {
	u := uuid.New
	c := &contractStub{company: u(), supplier: u(), account: u(), agreement: u(), draft: u(), expired: u(), order: u()}
	c.agreementPath, c.draftPath = contractPath(c.agreement), contractPath(c.draft)
	c.linesRoute = "GET /v1/contracts/" + c.agreement.String() + "/schedule-lines"
	links := fmt.Sprintf(`,"renewal_of_id":%q,"renewed_by_id":%q,"rfq_id":%q,"rfq_document_number":"6000000001","expiry_alerted_on":"2026-12-01"`, u(), u(), u())
	agreement := contractJSON(c.agreement, c.company, c.supplier, c.account, kindScheduling, "active", links)
	draft := contractJSON(c.draft, c.company, c.supplier, c.account, kindContract, "draft", "")
	expired := contractJSON(c.expired, u(), u(), u(), "framework", "expired", `,"rfq_document_number":"6000000002"`)
	lines := scheduleLineJSON(c.agreement, 1, "called_off", fmt.Sprintf(`,"purchase_order_id":%q,"purchase_order_document_number":"4500000001"`, c.order)) + "," +
		scheduleLineJSON(c.agreement, 2, lineScheduled, "") + "," + scheduleLineJSON(c.agreement, 3, lineScheduled, "")
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities":                    answer(200, `{"items":[`+companyJSON(c.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/business-partners":                 answer(200, `{"items":[`+partnerJSON(c.supplier, "BP1", "Acme Supplies")+`]}`),
		"GET /v1/accounts":                          answer(200, `{"items":[`+reconciliationJSON(c.account, "520000", "none")+`]}`),
		"GET /v1/contracts":                         answer(200, `{"items":[`+agreement+`,`+draft+`,`+expired+`],"next_page_token":"c2"}`),
		"GET /v1/contracts/" + c.agreement.String(): answer(200, agreement),
		"GET /v1/contracts/" + c.draft.String():     answer(200, draft),
		"GET /v1/contracts/" + c.expired.String():   answer(200, expired),
		c.linesRoute:                                answer(200, `{"items":[`+lines+`],"next_page_token":"l2"}`),
	}}
	return c
}

// contractPermissions are those of a buyer who manages contracts and
// calls schedule lines off.
var contractPermissions = []string{permReadContracts, permManageContracts, permCreateOrders, permReadOrders, permReadRfqs, permReadCompanies,
	permReadSuppliers, permReadAccounts}

// TestContractsStubbed: the contracts' list and a contract's page from a
// stub behind the real sign-in: a page of a company's contracts of a
// status and a kind with a next page, values the workspace does not know
// shown as they are, the new contract offered by its permission; a
// scheduling agreement's page with the API's two figures, its links, its
// schedule a page at a time, the order a line was called off as and the
// forms that call the others off, posting to the page they are on; a
// draft's release; a person who may only read is offered nothing and
// linked nowhere they may not go; every refusal.
func TestContractsStubbed(t *testing.T) {
	t.Parallel()
	c := newContractStub(contractPermissions...)
	_, b, _ := stubStack(t, c.st)
	r := b.get("/purchasing/contracts?legal_entity_id=" + c.company.String() + "&status=active&kind=scheduling_agreement&page=c1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Contracts", "5100000123 Scheduling agreement BP1 Acme Supplies Acme GmbH 2026-01-01 2026-12-31 50,000.00 EUR 1,200.00 EUR Active",
		"Contract BP1 Acme Supplies Acme GmbH", "Draft", "framework – –", "Expired", "New contract")
	if want := "/purchasing/contracts?kind=scheduling_agreement&legal_entity_id=" + c.company.String() + "&page=c2&status=active"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := c.st.queries[len(c.st.queries)-2]
	for name, want := range map[string]string{"legal_entity_id": c.company.String(), "page_token": "c1", "page_size": "25", "order_by": "valid_from desc",
		"status": "active", "kind": "scheduling_agreement"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listContracts %s: got %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(r.body, `href="/purchasing/contracts?kind=scheduling_agreement&amp;legal_entity_id=`+c.company.String()+`&amp;status=draft"`) {
		t.Error("the tabs: got no draft tab keeping the company and the kind on the first page, want it")
	}
	if n := len(r.body); n > 100_000 {
		t.Errorf("the list's page: got %d bytes, want well under 100 KB", n)
	}
	status(t, "a company that is no id", b.get("/purchasing/contracts?legal_entity_id=x"), http.StatusBadRequest)
	status(t, "a contract that is no id", b.get("/purchasing/contracts/x"), http.StatusNotFound)

	d := b.get(c.agreementPath + "?lines=l1&done=called_off")
	status(t, "a scheduling agreement", d, http.StatusOK)
	dp := d.page(t)
	holds(t, "a scheduling agreement", dp.mainText(), "Scheduling agreement", "5100000123", "Active", "BP1 Acme Supplies", "Company Acme GmbH",
		"Target value 50,000.00 EUR", "Released to orders 1,200.00 EUR", "The line is called off", "Renews", "Renewed by", "Request for quotation 6000000001",
		"Expiry announced on 2026-12-01", "1 CHAIR-01 Office chairs 412.50 EUR 1 EA 520000 Account", "Delivery schedule",
		"1 1 CHAIR-01 Office chairs 2026-12-15 40 EA 16,500.00 EUR Called off 4500000001", "Scheduled Call off", "Terminate the contract")
	if got := c.st.queries[len(c.st.queries)-1].Get("page_token"); got != "l1" {
		t.Errorf("listScheduleLines page_token: got %q, want the page the address names", got)
	}
	callOff := c.agreementPath + "/call-off?lines=l1"
	for _, want := range []string{`href="` + ui.PurchaseOrderPath(c.order.String()) + `"`, `action="` + callOff + `"`, `href="` + c.agreementPath + `?lines=l2"`,
		`href="/suppliers/` + c.supplier.String() + `"`, `href="/purchasing/rfqs/`} {
		if !strings.Contains(d.body, want) {
			t.Errorf("a scheduling agreement: got no %s in the page, want it", want)
		}
	}
	forms := 0
	for _, f := range dp.all("form", "") {
		if attrOf(f, "action") == callOff {
			forms++
			if field(f, "if_match") != `"2"` || field(f, "line_no") == "" || field(f, "idempotency_key") == "" {
				t.Errorf("a call-off's form: got version %q, line %q, want the line's version and number", field(f, "if_match"), field(f, "line_no"))
			}
		}
	}
	if forms != 2 {
		t.Errorf("call-off forms: got %d, want one for each scheduled line", forms)
	}
	if formTo(dp, c.agreementPath+"/release") != nil || field(formTo(dp, c.agreementPath+"/terminate"), "if_match") != `"3"` {
		t.Error("an active agreement: want its termination at the contract's version and no release")
	}

	draft := b.get(c.draftPath + "?done=created").page(t)
	holds(t, "a draft contract", draft.mainText(), "Contract", "Draft", "The contract is created as a draft.", "Release the contract")
	if formTo(draft, c.draftPath+"/release") == nil || formTo(draft, c.draftPath+"/terminate") != nil || strings.Contains(draft.mainText(), "Delivery schedule") {
		t.Error("a draft contract: want its release, no termination and no schedule")
	}
	expired := b.get(contractPath(c.expired))
	status(t, "an expired contract", expired, http.StatusOK)
	holds(t, "an expired contract", expired.page(t).mainText(), "framework", "Expired", "Supplier –", "Request for quotation 6000000002")
	if strings.Contains(expired.body, `method="post"`) && formTo(expired.page(t), contractPath(c.expired)+"/release") != nil {
		t.Error("an expired contract: got a decision offered, want none")
	}

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadContracts))
	viewer := b.get(c.agreementPath)
	status(t, "a person who may only read", viewer, http.StatusOK)
	holds(t, "a person who may only read", viewer.page(t).mainText(), "4500000001", "6000000001", "Scheduled")
	for _, not := range []string{`action="` + c.agreementPath, `href="` + ui.PurchaseOrderPath(c.order.String()), `href="/purchasing/rfqs/`, `href="/suppliers/`} {
		if strings.Contains(viewer.body, not) {
			t.Errorf("a person who may only read: got %s in the page, want it not offered", not)
		}
	}
	if strings.Contains(b.get("/purchasing/contracts").body, `href="/purchasing/contracts/new"`) {
		t.Error("a person who may only read: got the way to a new contract, want none")
	}
}

// TestContractPagesRefused: every read the lane's pages make refused or
// unavailable: the list and a contract on a page that says why, a
// contract not found, the schedule refused in its place under the
// contract, and an API that cannot answer.
func TestContractPagesRefused(t *testing.T) {
	t.Parallel()
	refused, missing, down := answer(403, problemJSON(403, "identity.permission_missing")), answer(404, problemJSON(404, "request.not_found")),
		answer(503, problemJSON(503, "platform.unavailable"))
	const list, form, me = "/purchasing/contracts", "/purchasing/contracts/new", "GET /v1/me"
	for name, tc := range map[string]struct {
		path   string // "": the agreement's page
		route  string // "": the agreement's read; "lines": its schedule's
		answer http.HandlerFunc
		status int
		says   string
	}{
		"the list refused":         {list, "GET /v1/contracts", refused, 403, "The contracts could not be shown"},
		"a contract refused":       {"", "", refused, 403, "The contract could not be shown"},
		"a contract not found":     {"", "", missing, 404, ""},
		"the schedule refused":     {"", "lines", refused, 403, "The delivery schedule could not be shown"},
		"the list unavailable":     {list, "GET /v1/contracts", down, 503, ""},
		"a contract unavailable":   {"", "", down, 503, ""},
		"the schedule unavailable": {"", "lines", down, 503, ""},
		"who am I, unavailable":    {list, me, down, 503, ""},
		"a contract: who am I":     {"", me, down, 503, ""},
		"the form: who am I":       {form, me, down, 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newContractStub(contractPermissions...)
			path, route := tc.path, tc.route
			if path == "" {
				path = c.agreementPath
			}
			switch route {
			case "":
				route = "GET /v1/contracts/" + c.agreement.String()
			case "lines":
				route = c.linesRoute
			}
			c.st.routes[route] = tc.answer
			_, b, _ := stubStack(t, c.st)
			r := b.get(path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "You do not have the permission this needs.")
			}
		})
	}
}

// TestContractDecisionsStubbed: a contract's three decisions are sent at
// the version read with the form's key: a release; a termination with
// its reason, which is required before the API is called and kept when
// refused; a line's call-off at the line's version, answered on the page
// of the schedule it was on. A form that is not the page's is refused,
// and every refusal is said in the lane's words on the page read again.
func TestContractDecisionsStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	_, b, token := stubStack(t, c.st)
	var got sentCall
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}}
		for k, v := range change {
			f[k] = v
		}
		return f
	}
	post := func(id uuid.UUID, verb string) string { return "POST /v1/contracts/" + id.String() + verb }
	release, terminate, callOff := c.draftPath+"/release", c.agreementPath+"/terminate", c.agreementPath+"/call-off"
	contract := contractJSON(c.draft, c.company, c.supplier, c.account, kindContract, "active", "")

	c.st.routes[post(c.draft, ":release")] = receive(&got, 200, contract)
	r := b.do(http.MethodPost, release, form(nil))
	status(t, "release", r, http.StatusSeeOther)
	if r.location() != c.draftPath+"?done=released" || got.ifMatch != `"3"` || got.key != key {
		t.Errorf("release: got to %q with If-Match %q and key %q, want the contract's page, the version read and the form's key", r.location(), got.ifMatch, got.key)
	}

	wrong := b.do(http.MethodPost, terminate, form(url.Values{"comment": {"  "}}))
	status(t, "terminate without a reason", wrong, http.StatusUnprocessableEntity)
	holds(t, "terminate without a reason", wrong.page(t).mainText(), "Enter the reason.")
	c.st.routes[post(c.agreement, ":terminate")] = receive(&got, 200, contract)
	r = b.do(http.MethodPost, terminate, form(url.Values{"comment": {" The supplier closed. "}}))
	status(t, "terminate", r, http.StatusSeeOther)
	if r.location() != c.agreementPath+"?done=terminated" || got.body != `{"reason":"The supplier closed."}` || got.ifMatch != `"3"` {
		t.Errorf("terminate: got to %q with %s at %q, want the contract's page and the reason trimmed at the version read", r.location(), got.body, got.ifMatch)
	}

	lineRoute := "POST /v1/contracts/" + c.agreement.String() + "/schedule-lines/2:callOff"
	c.st.routes[lineRoute] = receive(&got, 200, scheduleLineJSON(c.agreement, 2, "called_off", ""))
	r = b.do(http.MethodPost, callOff+"?lines=l1", form(url.Values{"if_match": {`"2"`}, "line_no": {"2"}}))
	status(t, "call off", r, http.StatusSeeOther)
	if r.location() != c.agreementPath+"?done=called_off&lines=l1" || got.ifMatch != `"2"` || got.key != key {
		t.Errorf("call off: got to %q with If-Match %q, want the page of the schedule it was on and the line's version", r.location(), got.ifMatch)
	}

	for name, tc := range map[string]struct {
		path   string
		change url.Values
		status int
	}{
		"release: no id":         {"/purchasing/contracts/x/release", nil, 404},
		"terminate: no id":       {"/purchasing/contracts/x/terminate", nil, 404},
		"call off: no id":        {"/purchasing/contracts/x/call-off", nil, 404},
		"release: no key":        {release, url.Values{"idempotency_key": {"x"}}, 400},
		"terminate: no version":  {terminate, url.Values{"if_match": {""}}, 400},
		"call off: no line":      {callOff, nil, 400},
		"call off: line nothing": {callOff, url.Values{"line_no": {"0"}}, 400},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, form(tc.change)), tc.status)
	}

	for name, tc := range map[string]struct {
		path, route string
		status      int
		code, says  string
	}{
		"release: no longer a draft":  {release, post(c.draft, ":release"), 409, "procurement.invalid_status", "The contract is no longer in the status this needs."},
		"release: a version passed":   {release, post(c.draft, ":release"), 412, "request.version_mismatch", "The contract or the line was changed meanwhile."},
		"terminate: renewed":          {terminate, post(c.agreement, ":terminate"), 409, "procurement.contract_renewed", "The contract is renewed already."},
		"call off: called off":        {callOff, lineRoute, 409, "procurement.schedule_line_called_off", "The line is called off already."},
		"call off: not valid today":   {callOff, lineRoute, 409, "procurement.agreement_not_valid", "The agreement is not valid today"},
		"call off: a code not named":  {callOff, lineRoute, 422, "request.rule_refused", "The line could not be called off"},
		"call off: not an agreement":  {callOff, lineRoute, 409, "procurement.not_a_scheduling_agreement", "Only a scheduling agreement has a delivery schedule."},
		"call off: supplier unusable": {callOff, lineRoute, 422, "procurement.supplier_not_usable", "No contract or order can be placed with this supplier"},
	} {
		t.Run(name, func(t *testing.T) {
			c.st.routes[tc.route] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, tc.path, form(url.Values{"comment": {"Kept as typed"}, "line_no": {"2"}}))
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.says, tc.code)
			if tc.path == terminate && !strings.Contains(r.body, "Kept as typed") {
				t.Error("a termination refused: got the reason dropped, want it kept")
			}
		})
	}
	for _, route := range []string{post(c.draft, ":release"), post(c.agreement, ":terminate"), lineRoute} {
		c.st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))
	}
	status(t, "release: unavailable", b.do(http.MethodPost, release, form(nil)), http.StatusServiceUnavailable)
	status(t, "terminate: unavailable", b.do(http.MethodPost, terminate, form(url.Values{"comment": {"x"}})), http.StatusServiceUnavailable)
	status(t, "call off: unavailable", b.do(http.MethodPost, callOff, form(url.Values{"line_no": {"2"}})), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "release: who am I", b.do(http.MethodPost, release, form(nil)), http.StatusServiceUnavailable)
}

// contractItemRows are how many items a contract form's page holds.
func contractItemRows(p page) int {
	n := 0
	for _, in := range p.all("input", "") {
		if attrOf(in, "name") == ui.FieldItemKey {
			n++
		}
	}
	return n
}

// TestContractFormStubbed: the new contract's form suggests suppliers
// and the company's accounts and starts with three empty items; an item
// is added by a submit, one ticked or left empty is left out; what is
// wrong with what was typed is said beside its field before the API is
// called; the supplier's and the accounts' numbers become their ids;
// created, the person goes to the contract's page; refused, the form
// says why in the lane's words with everything kept.
func TestContractFormStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	_, b, token := stubStack(t, c.st)
	const path = "/purchasing/contracts/new"
	fresh := b.get(path + "?legal_entity_id=" + c.company.String())
	status(t, "the form", fresh, http.StatusOK)
	fp := fresh.page(t)
	holds(t, "the form", fp.mainText(), "New contract", "Scheduling agreement", "Acme GmbH", "Item 3", "Add a line", "Create the contract")
	for _, want := range []string{`<option value="BP1"`, `<option value="520000"`, `list="contract-suppliers"`, `list="contract-accounts"`} {
		if !strings.Contains(fresh.body, want) {
			t.Errorf("the form: got no %s, want the suggestions", want)
		}
	}
	if contractItemRows(fp) != 3 {
		t.Errorf("a fresh form: got %d items, want three empty ones", contractItemRows(fp))
	}
	item := func(key, description, price, per, unit, account string) url.Values {
		return url.Values{"item_key": {key}, "item_description": {description}, "item_price": {price}, "item_price_unit": {per}, "item_unit": {unit},
			"item_account": {account}}
	}
	form := func(parts ...url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "kind": {kindScheduling}, "legal_entity_id": {c.company.String()},
			"supplier": {" BP1 "}, "currency": {"eur"}, "valid_from": {"2026-01-01"}, "valid_to": {"2026-12-31"}, "target_value": {"50000.00"}}
		for _, p := range parts {
			for k, v := range p {
				if strings.HasPrefix(k, "item_") {
					f[k] = append(f[k], v...)
				} else {
					f[k] = v
				}
			}
		}
		return f
	}
	chairs, empty := item("CHAIR-01", "Office chairs", "412.50", "", "ea", "520000"), item("", "", "", "", "", "")
	desks := item("DESK-01", "Desks", "900.00", "10", "EA", "520000")

	added := b.do(http.MethodPost, path, form(chairs, empty, desks, url.Values{"op": {"add"}, "item_remove": {"3"}}))
	status(t, "an item added", added, http.StatusOK)
	if ap := added.page(t); contractItemRows(ap) != 2 || !strings.Contains(added.body, `value="CHAIR-01"`) || strings.Contains(added.body, "DESK-01") {
		t.Errorf("an item added: got %d items, want the chairs kept, the empty item and the one ticked left out, and a new one", contractItemRows(ap))
	}

	var got sentCall
	created := uuid.New()
	c.st.routes["POST /v1/contracts"] = receive(&got, 201, contractJSON(created, c.company, c.supplier, c.account, kindScheduling, "draft", ""))
	r := b.do(http.MethodPost, path, form(chairs, empty, desks))
	status(t, "created", r, http.StatusSeeOther)
	if r.location() != contractPath(created)+"?done=created" {
		t.Errorf("created: got to %q, want the contract's page saying so", r.location())
	}
	var body struct {
		Kind     string                            `json:"kind"`
		Company  string                            `json:"legal_entity_id"`
		Supplier string                            `json:"supplier_id"`
		Currency string                            `json:"currency"`
		From     string                            `json:"valid_from"`
		To       string                            `json:"valid_to"`
		Target   struct{ Amount, Currency string } `json:"target_value"`
		Items    []struct {
			Key     string                            `json:"material_key"`
			Price   struct{ Amount, Currency string } `json:"unit_price"`
			Per     *int                              `json:"price_unit"`
			Unit    string                            `json:"uom_code"`
			Account string                            `json:"account_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(got.body), &body); err != nil {
		t.Fatalf("the contract sent: %v in %s", err, got.body)
	}
	if body.Kind != kindScheduling || body.Company != c.company.String() || body.Supplier != c.supplier.String() || body.Currency != "EUR" ||
		body.From != "2026-01-01" || body.To != "2026-12-31" || body.Target.Amount != "50000.00" || body.Target.Currency != "EUR" || len(body.Items) != 2 {
		t.Fatalf("the contract sent: got %s, want its header as typed with the supplier's id and two items", got.body)
	}
	first, second := body.Items[0], body.Items[1]
	if first.Key != "CHAIR-01" || first.Price.Amount != "412.50" || first.Price.Currency != "EUR" || first.Per != nil || first.Unit != "EA" || first.Account != c.account.String() {
		t.Errorf("the first item sent: got %+v, want the chairs at 412.50 EUR per the API's 1 EA on the account's id", first)
	}
	if second.Key != "DESK-01" || second.Per == nil || *second.Per != 10 {
		t.Errorf("the second item sent: got %+v, want the desks priced per 10", second)
	}

	for name, tc := range map[string]struct {
		parts []url.Values
		says  []string
	}{
		"nothing typed": {[]url.Values{{"legal_entity_id": {""}, "supplier": {""}, "currency": {"EURO"}, "valid_from": {""}, "valid_to": {"31.12.2026"}, "target_value": {""}}},
			[]string{"Choose the company.", "Enter the supplier's number or the beginning of its name.", "Enter the currency as three letters", "Enter a date as year-month-day", "Enter the amount.",
				"A contract has at least one item."}},
		"an item's shapes": {[]url.Values{{"target_value": {"1,000.00"}}, item("", strings.Repeat("x", 201), "12,5", "0", "by the piece", "")},
			[]string{"Enter the amount as digits", "Enter the material key", "Enter the description", "Enter a whole number of 1 or more", "A unit has 1 to 6 capital letters",
				"Enter the account's number."}},
		"a quantity that is no number": {[]url.Values{item("K", "D", "1.00", "ten", "EA", "520000")}, []string{"Enter a whole number of 1 or more"}},
		"an account not in the chart":  {[]url.Values{chairs, item("K", "D", "1.00", "", "EA", "999999")}, []string{"No account of the company's chart has this number."}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, path, form(tc.parts...))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says...)
		})
	}
	many := make([]url.Values, 0, maxContractItems+1)
	for i := 0; i <= maxContractItems; i++ {
		many = append(many, item(fmt.Sprintf("K%d", i), "D", "1.00", "", "EA", "520000"))
	}
	over := b.do(http.MethodPost, path, form(many...))
	status(t, "too many items", over, http.StatusUnprocessableEntity)
	holds(t, "too many items", over.page(t).mainText(), "This form takes at most 50 items.")
	full := b.do(http.MethodPost, path, form(append(many[:maxContractItems:maxContractItems], url.Values{"op": {"add"}})...))
	if fp := full.page(t); contractItemRows(fp) != maxContractItems || strings.Contains(fp.mainText(), "Add a line") {
		t.Errorf("a full form: got %d items, want fifty and no further one offered", contractItemRows(fp))
	}
	uneven := form(chairs)
	uneven["item_key"] = append(uneven["item_key"], "LOOSE")
	status(t, "an item with a field missing", b.do(http.MethodPost, path, uneven), http.StatusUnprocessableEntity)
	status(t, "not the page's form", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {"x"}}), http.StatusBadRequest)

	for name, tc := range map[string]struct {
		status     int
		code, says string
	}{
		"the validity refused":   {422, "procurement.invalid_validity", "The validity is refused"},
		"an unknown currency":    {422, "procurement.unknown_currency", "The currency is not known."},
		"an unknown unit":        {422, "procurement.unknown_unit", "A unit of measure is not known."},
		"a key twice":            {422, "procurement.duplicate_material_key", "Each material key appears once per contract."},
		"an amount not positive": {422, "procurement.invalid_amount", "The target value and every price must be positive."},
		"an account not usable":  {422, "procurement.account_not_postable", "An item's account must be an active, unblocked account"},
		"a company not active":   {422, "procurement.legal_entity_not_active", "The company is not active."},
		"a code not named":       {422, "procurement.invalid_kind", "The contract could not be created"},
	} {
		t.Run(name, func(t *testing.T) {
			c.st.routes["POST /v1/contracts"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, path, form(chairs))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says, tc.code)
			if contractItemRows(p) != 1 || !strings.Contains(r.body, `value="CHAIR-01"`) || !strings.Contains(r.body, `value="EUR"`) || !strings.Contains(r.body, `value="50000.00"`) {
				t.Error("a contract refused: got what was typed dropped, want the header and the item kept")
			}
		})
	}
	c.st.routes["POST /v1/contracts"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, path, form(chairs)), http.StatusServiceUnavailable)

	c.st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	unknown := b.do(http.MethodPost, path, form(chairs))
	status(t, "a supplier not known", unknown, http.StatusUnprocessableEntity)
	holds(t, "a supplier not known", unknown.page(t).mainText(), "No supplier has this number or a name that begins so.")
	c.st.routes["GET /v1/business-partners"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the suppliers unread", b.get(path), http.StatusOK)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadContracts, permManageContracts))
	bare := b.do(http.MethodPost, path, form(chairs))
	status(t, "a person who may look nothing up", bare, http.StatusUnprocessableEntity)
	if n := strings.Count(bare.page(t).mainText(), "You may not look this up"); n != 2 {
		t.Errorf("a person who may look nothing up: got it said %d times, want on the supplier and on the item's account", n)
	}
	status(t, "no company to choose", b.get(path), http.StatusOK)
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.do(http.MethodPost, path, form(chairs)), http.StatusServiceUnavailable)
}

// TestContractFormBarred: a person who may read contracts but not manage
// them gets 403 with a notice and no form, on the form's address and on
// its send, and nothing but who they are is read for them.
func TestContractFormBarred(t *testing.T) {
	c := newContractStub(permReadContracts, permReadCompanies, permReadSuppliers, permReadAccounts)
	_, b, token := stubStack(t, c.st)
	for name, ask := range map[string]func() response{
		"the form": func() response { return b.get("/purchasing/contracts/new") },
		"its send": func() response {
			return b.do(http.MethodPost, "/purchasing/contracts/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "supplier": {"BP1"}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := len(c.st.queries)
			r := ask()
			status(t, name, r, http.StatusForbidden)
			p := r.page(t)
			holds(t, name, p.mainText(), "You cannot create contracts", "You may read contracts but not manage them.")
			if formTo(p, "/purchasing/contracts/new") != nil {
				t.Error("a person who may not manage contracts: got the form, want none")
			}
			if calls := len(c.st.queries) - before; calls != 1 {
				t.Errorf("a person who may not manage contracts: got %d API calls, want who they are alone", calls)
			}
		})
	}
}
