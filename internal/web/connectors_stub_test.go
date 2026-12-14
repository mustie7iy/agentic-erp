package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

// connStub is a stub API holding an active warehouse system connector
// with a vault reference, a disabled SAP OData connector, an email
// connector whose settings the form has no fields for, and a WMS
// connector whose settings the fields cannot hold exactly; a page of
// each kind's messages. perms are the person's permissions, down names
// the one call that answers 503 ("" for none), answers the writes by
// operation, and bodies keeps what each write was sent.
type connStub struct {
	st                     *stubbed
	perms, down            atomic.Value
	mu                     sync.Mutex
	answers                map[string]http.HandlerFunc
	bodies                 map[string]string
	writes                 atomic.Int32
	wms, sap, mail, odd    uuid.UUID
	delivery, order, moved uuid.UUID
}

// connPerms are every permission the connector screens hide by.
var connPerms = []string{permReadConnectors, permConnManage, permReadShipping, permReadOrders, permReadStock}

// connJSON is a connector of the kind, status and settings.
func connStubJSON(id uuid.UUID, kind, name, status, settings, ref string) string {
	if ref != "" {
		ref = fmt.Sprintf(`,"secret_ref":%q`, ref)
	}
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-11-20T09:00:00Z","created_by":%q,"updated_at":"2026-11-21T09:00:00Z",
		"kind":%q,"name":%q,"settings":%s,"status":%q%s}`, id, id, kind, name, settings, status, ref)
}

// newConnStub is the stub behind a signed-in browser, and its CSRF token;
// every write answers 200 or 201 until a test says otherwise.
func newConnStub(t *testing.T) (*connStub, *browser, string) {
	t.Helper()
	cs := &connStub{wms: uuid.New(), sap: uuid.New(), mail: uuid.New(), odd: uuid.New(), delivery: uuid.New(), order: uuid.New(), moved: uuid.New(),
		bodies: map[string]string{}}
	cs.perms.Store(connPerms)
	cs.down.Store("")
	conns := map[string]string{
		cs.wms.String(): connStubJSON(cs.wms, "wms", "Warehouse", "active", `{"adapter":"standin","base_url":"https://wms.example.com",
			"plants":{"1000":["P100","P200"]}}`, "vault:secret/tenants/t/wms#value"),
		cs.sap.String():  connStubJSON(cs.sap, "sap_odata", "S4", "disabled", `{"base_url":"https://s4.example.com","client":"100","page_size":500}`, ""),
		cs.mail.String(): connStubJSON(cs.mail, "email", "Mail", "active", `{"from":"erp@example.com"}`, ""),
		cs.odd.String():  connStubJSON(cs.odd, "wms", "Odd", "archived", `{"adapter":"standin","extra":true}`, ""),
	}
	updated := answer(200, conns[cs.wms.String()])
	cs.answers = map[string]http.HandlerFunc{"createConnector": answer(201, conns[cs.wms.String()]), "updateConnector": updated,
		"enable": answer(200, conns[cs.sap.String()]), "disable": updated}
	msg := `{"id":%q,"connector_id":%q,"connector_name":"Warehouse","direction":%q,"message_id":"m1","kind":%q,"company_code":"1000",
		"plant_code":"P100","body":{},"status":%q,"attempts":2,"created_at":"2026-11-21T09:00:00Z","updated_at":"2026-11-21T09:00:00Z"%s}`
	wms := fmt.Sprintf(`{"items":[`+msg+`,`+msg+`],"next_page_token":"w2"}`, uuid.New(), cs.wms, "outbound", "outbound_delivery", "pending",
		fmt.Sprintf(`,"outbound_delivery_id":%q,"outbound_delivery_number":"OD-1","next_attempt_at":"2026-11-21T10:00:00Z","last_error_code":"platform.unavailable"`,
			cs.delivery), uuid.New(), cs.wms, "inbound", "goods_receipt", "posted",
		fmt.Sprintf(`,"purchase_order_id":%q,"purchase_order_number":"PO-1","material_document_id":%q,"material_document_number":"MD-1"`, cs.order, cs.moved))
	tms := fmt.Sprintf(`{"items":[`+msg+`]}`, uuid.New(), cs.wms, "inbound", "shipment", "refused",
		`,"problem_code":"integration.unknown_delivery","problem_detail":"No such delivery"`)
	gts := fmt.Sprintf(`{"items":[`+msg+`]}`, uuid.New(), cs.wms, "outbound", "screening_request", "odd", `,"problem_code":"x.y"`)
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(cs.perms.Load().([]string)...))(w, r) },
		"GET /v1/connectors": answer(200, `{"items":[`+conns[cs.wms.String()]+`,`+conns[cs.sap.String()]+`,`+conns[cs.odd.String()]+`],
			"next_page_token":"n2"}`),
		"GET /v1/connectors/": func(w http.ResponseWriter, r *http.Request) {
			c, ok := conns[strings.TrimPrefix(r.URL.Path, "/v1/connectors/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			w.Header().Set("ETag", `"2"`)
			answer(200, c)(w, r)
		},
		"POST /v1/connectors":   cs.write("createConnector"),
		"PATCH /v1/connectors/": cs.write("updateConnector"),
		"POST /v1/connectors/": func(w http.ResponseWriter, r *http.Request) {
			_, verb, _ := strings.Cut(r.URL.Path, ":")
			cs.write(verb)(w, r)
		},
		"GET /v1/wms-messages": answer(200, wms),
		"GET /v1/tms-messages": answer(200, tms),
		"GET /v1/gts-messages": answer(200, gts),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	cs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		cs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if cs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, cs.st)
	return cs, b, token
}

// write answers a write of op as the test set it, keeping its body.
func (cs *connStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cs.writes.Add(1)
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		cs.mu.Lock()
		cs.bodies[op] = string(body)
		h := cs.answers[op]
		cs.mu.Unlock()
		h(w, r)
	}
}

// answerWith sets the answer of a write.
func (cs *connStub) answerWith(op string, h http.HandlerFunc) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.answers[op] = h
}

// body is what the write was last sent.
func (cs *connStub) body(op string) string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.bodies[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (cs *connStub) queried(key, value string) bool {
	cs.st.mu.Lock()
	defer cs.st.mu.Unlock()
	for _, q := range cs.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// connCheck is one page of the stub: its address, the status and what it
// holds.
type connCheck struct {
	path  string
	code  int
	wants []string
}

// checkConnPages gets each page and checks it, each named in its
// messages.
func checkConnPages(t *testing.T, b *browser, cases map[string]connCheck) {
	t.Helper()
	for name, tc := range cases {
		r := b.get(tc.path)
		status(t, name, r, tc.code)
		p := r.page(t)
		for _, want := range tc.wants {
			if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
				t.Errorf("%s: got no %q in %s", name, want, p.mainText())
			}
		}
	}
}

// lacks fails the test when got holds any of the texts.
func connLacks(t *testing.T, what, got string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(got, s) {
			t.Errorf("%s: got %q, want none", what, s)
		}
	}
}

// TestConnectorsStubbed: the list shows each connector by name with its
// kind and status (one the workspace does not know as the API writes
// it), linked to its page, with the next page by the API's token, the
// kinds to filter by and the way to a new one; a kind is asked for as
// the address names it; a reader is offered no new one; the API's
// refusal is explained and the API down fails the page.
func TestConnectorsStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newConnStub(t)
	checkConnPages(t, b, map[string]connCheck{
		"the list": {"/connectors?page=n1", http.StatusOK, []string{"Warehouse", "Warehouse system", "SAP (OData)", "Active", "Disabled", "archived",
			`href="/connectors?page=n2"`, `href="/connectors/` + cs.wms.String() + `"`, `href="/connectors/new"`, "Trade compliance service"}},
		"a kind": {"/connectors?kind=wms", http.StatusOK, []string{`href="/connectors"`}},
		"odd":    {"/connectors?kind=fax", http.StatusOK, []string{`value="fax"`}},
	})
	if !cs.queried("page_token", "n1") || !cs.queried("kind", "wms") || !cs.queried("order_by", "name") {
		t.Error("the list: got no call by name, for the kind and for the next page")
	}
	cs.perms.Store([]string{permReadConnectors})
	connLacks(t, "a reader", b.get("/connectors").page(t).raw, `href="/connectors/new"`)
	cs.st.routes["GET /v1/connectors"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/connectors")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The connectors could not be listed", "identity.permission_missing")
	cs.st.routes["GET /v1/connectors"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/connectors"), http.StatusServiceUnavailable)
	cs.down.Store("GET /v1/me")
	for _, page := range []string{"/connectors", "/connectors/new", "/connectors/" + cs.wms.String(), "/connectors/" + cs.wms.String() + "/edit",
		"/integration-messages"} {
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
}

// TestConnectorsWeigh: a full page of 25 connectors and one of 25
// messages stay well under the page budget.
func TestConnectorsWeigh(t *testing.T) {
	t.Parallel()
	cs, b, _ := newConnStub(t)
	conns, msgs := make([]string, 0, connPageSize), make([]string, 0, connPageSize)
	for i := range connPageSize {
		conns = append(conns, connStubJSON(uuid.New(), "wms", fmt.Sprintf("Warehouse system number %d of the tenant", i), "active", `{}`, ""))
		msgs = append(msgs, fmt.Sprintf(`{"id":%q,"connector_id":%q,"connector_name":"Warehouse system of the tenant","direction":"outbound",
			"message_id":"m","kind":"outbound_delivery","company_code":"1000","plant_code":"P100","status":"failed","attempts":5,
			"outbound_delivery_id":%q,"outbound_delivery_number":"OD-000001","last_error_code":"platform.unavailable",
			"problem_detail":%q,"body":{},"created_at":"2026-11-21T09:00:00Z","updated_at":"2026-11-21T09:00:00Z"}`, uuid.New(), cs.wms, cs.delivery, strings.Repeat("The warehouse refused it. ", 4)))
	}
	cs.st.routes["GET /v1/connectors"] = answer(200, `{"items":[`+strings.Join(conns, ",")+`],"next_page_token":"n"}`)
	cs.st.routes["GET /v1/wms-messages"] = answer(200, `{"items":[`+strings.Join(msgs, ",")+`],"next_page_token":"n"}`)
	for _, path := range []string{"/connectors", "/integration-messages"} {
		if got := len(b.get(path).page(t).raw); got > 100_000 {
			t.Errorf("%s of 25: got %d bytes, want under 100 KB", path, got)
		}
	}
}

// TestConnectorStubbed: an active connector's page shows its kind, its
// vault reference, its settings as the form names them, its form, its
// messages and its disable; a disabled one its enable and no reference;
// one whose settings the form has no fields for, or cannot hold exactly,
// shows them as JSON; what was just done is said; a reader sees no
// action; one not found or not an id is not found, one refused is
// explained on a page of its own, and the API down fails the page.
func TestConnectorStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newConnStub(t)
	wms, sap := "/connectors/"+cs.wms.String(), "/connectors/"+cs.sap.String()
	checkConnPages(t, b, map[string]connCheck{
		"active": {wms + "?done=created", http.StatusOK, []string{"The connector is created and active.", "Warehouse system", "Active",
			"vault:secret/tenants/t/wms#value", "https://wms.example.com", "1000 = P100, P200", "standin", `href="` + wms + `/edit"`,
			`href="/integration-messages?connector=` + cs.wms.String() + `&amp;kind=wms"`, `action="` + wms + `/disable"`, "Why it is disabled"}},
		"disabled": {sap + "?done=disabled", http.StatusOK, []string{"The connector is disabled.", "SAP (OData)", "None", "500", `action="` + sap + `/enable"`}},
		"JSON":     {"/connectors/" + cs.mail.String(), http.StatusOK, []string{"erp@example.com", "Email", `action="/connectors/` + cs.mail.String() + `/disable"`}},
		"odd":      {"/connectors/" + cs.odd.String(), http.StatusOK, []string{`&#34;extra&#34;:true`, "archived"}},
		"no id":    {"/connectors/x", http.StatusNotFound, nil},
		"missing":  {"/connectors/" + uuid.NewString(), http.StatusNotFound, nil},
	})
	connLacks(t, "disabled", b.get(sap).page(t).raw, "Messages", "/disable")
	cs.perms.Store([]string{permReadConnectors})
	connLacks(t, "a reader", b.get(wms).page(t).raw, wms+"/edit", wms+"/disable")
	cs.perms.Store(connPerms)
	cs.down.Store("GET /v1/connectors/")
	status(t, "down", b.get(wms), http.StatusServiceUnavailable)
	cs.down.Store("")
	cs.st.routes["GET /v1/connectors/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(wms)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The connector could not be read", "Back to the connectors")
}

// connSend posts the form at path with v, a fresh key unless v has one.
func connSend(b *browser, token, path string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, path, v)
}

// TestConnectorNewStubbed: the new connector's form asks for the kind
// first, then has the kind's fields (a kind it has none for: JSON); a
// person who may not manage connectors gets no form and sends nothing.
// Sent without a name, with a page size not a number, a plant line not
// one or JSON not an object, the form says so with what was typed and
// its key kept, nothing sent; sent right, the connector is created with
// the settings typed and the person lands on its page; refused, the
// form explains the API's code beside the field it names under a new
// key, and a vault reference refused is not drawn again. A key not one
// is refused before anything is read.
func TestConnectorNewStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newConnStub(t)
	checkConnPages(t, b, map[string]connCheck{
		"the kind":   {"/connectors/new", http.StatusOK, []string{"Choose a kind", `method="get"`, "E-invoicing provider"}},
		"a bad kind": {"/connectors/new?kind=No!", http.StatusOK, []string{"Choose a kind"}},
		"wms":        {"/connectors/new?kind=wms", http.StatusOK, []string{"Warehouse system", `name="set_plants"`, `name="vault_ref"`, "Create the connector"}},
		"email":      {"/connectors/new?kind=email", http.StatusOK, []string{`name="settings"`, `name="mode" type="hidden" value="json"`}},
	})
	sap := url.Values{"kind": {"sap_odata"}, "name": {"S4"}, "vault_ref": {"vault:secret/tenants/t/sap#value"}, "set_base_url": {"https://s4.example.com"},
		"set_client": {"100"}, "set_page_size": {"500"}, "set_system": {""}}
	for name, tc := range map[string]struct {
		change url.Values
		want   string
	}{
		"no name":      {url.Values{"name": {" "}}, "Give the connector a name."},
		"a page size":  {url.Values{"set_page_size": {"many"}}, "Type a whole number."},
		"no kind":      {url.Values{"kind": {"No!"}}, "Choose a kind"},
		"plants":       {url.Values{"kind": {"wms"}, "set_plants": {"1000"}}, "Type one company code a line"},
		"JSON":         {url.Values{"kind": {"email"}, "mode": {"json"}, "settings": {"[1]"}}, "Type a JSON object"},
		"participants": {url.Values{"kind": {"einvoice_provider"}, "set_participants": {"1000 = a\n1000 = b"}}, "Type one company code a line"},
	} {
		v := url.Values{}
		for k, vs := range sap {
			v[k] = vs
		}
		for k, vs := range tc.change {
			v[k] = vs
		}
		kept := uuid.NewString()
		v.Set("idempotency_key", kept)
		r := connSend(b, token, "/connectors/new", v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).raw, tc.want)
		if tc.change.Get("kind") != "No!" {
			holds(t, name+": the key kept", r.page(t).raw, kept)
		}
	}
	if n := cs.writes.Load(); n != 0 {
		t.Errorf("forms the screen refused: got %d writes, want none", n)
	}
	r := connSend(b, token, "/connectors/new", sap)
	status(t, "created", r, http.StatusSeeOther)
	if want := "/connectors/" + cs.wms.String() + "?done=created"; r.location() != want {
		t.Errorf("created: got %q, want %q", r.location(), want)
	}
	holds(t, "created", cs.body("createConnector"), `"kind":"sap_odata"`, `"page_size":500`, `"client":"100"`, `"secret_ref":"vault:secret/tenants/t/sap#value"`)
	connLacks(t, "created", cs.body("createConnector"), `"system"`)
	email := url.Values{"kind": {"email"}, "name": {"Mail"}, "mode": {"json"}, "settings": {""}}
	einvoice := url.Values{"kind": {"einvoice_provider"}, "name": {"Evatra"}, "set_participants": {"1000 = 0235:1\n\n2000 = 0235:2"}}
	status(t, "participants", connSend(b, token, "/connectors/new", einvoice), http.StatusSeeOther)
	holds(t, "participants", cs.body("createConnector"), `"participants":{"1000":"0235:1","2000":"0235:2"}`)
	status(t, "JSON", connSend(b, token, "/connectors/new", email), http.StatusSeeOther)
	holds(t, "JSON", cs.body("createConnector"), `"settings":{}`)
	connLacks(t, "JSON", cs.body("createConnector"), "secret_ref")

	cs.answerWith("createConnector", answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"integration.invalid_secret_ref",
		"errors":[{"field":"secret_ref","code":"invalid","message":"Not the tenant's"},{"field":"settings.base_url","code":"invalid","message":"https only"},
		{"field":"other","code":"invalid","message":"unseen"},{"field":"name","code":"invalid","message":"Too odd"}]}`))
	sap.Set("vault_ref", "env:DATABASE_URL")
	sent := uuid.NewString()
	sap.Set("idempotency_key", sent)
	r = connSend(b, token, "/connectors/new", sap)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The connector was not created", "Type the reference again", "Refused by the ERP: Not the tenant's",
		"Refused by the ERP: https only", "Refused by the ERP: Too odd")
	connLacks(t, "refused", p.raw, "env:DATABASE_URL", sent, "unseen")
	cs.answerWith("createConnector", answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"integration.invalid_settings",
		"errors":[{"field":"settings","code":"invalid","message":"Not an object"}]}`))
	r = connSend(b, token, "/connectors/new", email)
	holds(t, "JSON refused", r.page(t).mainText(), "Refused by the ERP: Not an object")
	cs.down.Store("POST /v1/connectors")
	status(t, "down", connSend(b, token, "/connectors/new", email), http.StatusServiceUnavailable)
	cs.down.Store("")

	status(t, "no key", b.do(http.MethodPost, "/connectors/new", url.Values{"csrf_token": {token}, "idempotency_key": {"x"}}), http.StatusBadRequest)
	cs.perms.Store([]string{permReadConnectors})
	writes := cs.writes.Load()
	for _, path := range []string{"/connectors/new", "/connectors/new?kind=wms", "/connectors/" + cs.wms.String() + "/edit"} {
		r := b.get(path)
		status(t, "barred "+path, r, http.StatusForbidden)
		holds(t, "barred "+path, r.page(t).mainText(), "You cannot manage connectors")
	}
	status(t, "barred POST", connSend(b, token, "/connectors/new", email), http.StatusForbidden)
	status(t, "barred edit", connSend(b, token, "/connectors/"+cs.wms.String()+"/edit", url.Values{"if_match": {`"2"`}}), http.StatusForbidden)
	if n := cs.writes.Load(); n != writes {
		t.Errorf("barred: got %d writes, want none", n-writes)
	}
}

// TestConnectorEditStubbed: a connector's form holds its name, vault
// reference and settings in the kind's fields, or as JSON when they do
// not fit them; saved, the settings are sent as a whole at the version
// the form was opened at, a vault reference cleared as null, and the
// person lands on its page; refused (another version), the form says so
// under a new key; a connector not found is not found; a form without
// its version is refused.
func TestConnectorEditStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newConnStub(t)
	wms, odd := "/connectors/"+cs.wms.String(), "/connectors/"+cs.odd.String()
	checkConnPages(t, b, map[string]connCheck{
		"wms":     {wms + "/edit", http.StatusOK, []string{`value="Warehouse"`, `value="vault:secret/tenants/t/wms#value"`, "1000 = P100, P200", `value="&#34;2&#34;"`}},
		"odd":     {odd + "/edit", http.StatusOK, []string{`name="mode" type="hidden" value="json"`, "&#34;extra&#34;: true"}},
		"no id":   {"/connectors/x/edit", http.StatusNotFound, nil},
		"missing": {"/connectors/" + uuid.NewString() + "/edit", http.StatusNotFound, nil},
	})
	v := url.Values{"if_match": {`"2"`}, "kind": {"tms"}, "name": {"Warehouse 2"}, "vault_ref": {""}, "set_adapter": {"standin"},
		"set_base_url": {"https://wms.example.com"}, "set_plants": {"1000 = P100"}}
	r := connSend(b, token, wms+"/edit", v)
	status(t, "saved", r, http.StatusSeeOther)
	if want := wms + "?done=changed"; r.location() != want {
		t.Errorf("saved: got %q, want %q", r.location(), want)
	}
	holds(t, "saved", cs.body("updateConnector"), `"name":"Warehouse 2"`, `"secret_ref":null`, `"plants":{"1000":["P100"]}`)
	v.Set("name", "")
	status(t, "no name", connSend(b, token, wms+"/edit", v), http.StatusUnprocessableEntity)
	v.Set("name", "Warehouse 2")
	v.Set("vault_ref", "vault:secret/tenants/t/wms2#value")
	cs.answerWith("updateConnector", answer(412, problemJSON(412, "request.version_mismatch")))
	r = connSend(b, token, wms+"/edit", v)
	status(t, "another version", r, http.StatusPreconditionFailed)
	holds(t, "another version", r.page(t).mainText(), "The connector was not changed", "Someone changed the connector meanwhile")
	holds(t, "another version", cs.body("updateConnector"), `"secret_ref":"vault:secret/tenants/t/wms2#value"`)
	status(t, "no version", connSend(b, token, wms+"/edit", url.Values{"name": {"x"}}), http.StatusBadRequest)
	status(t, "not an id", connSend(b, token, "/connectors/x/edit", url.Values{}), http.StatusNotFound)
	status(t, "missing", connSend(b, token, "/connectors/"+uuid.NewString()+"/edit", url.Values{"if_match": {`"1"`}}), http.StatusNotFound)
	cs.down.Store("PATCH /v1/connectors/")
	status(t, "down", connSend(b, token, wms+"/edit", v), http.StatusServiceUnavailable)
}

// TestConnectorActionsStubbed: disabling needs a reason: without one the
// page says so with its key kept and nothing is sent; with one the
// connector is disabled at the page's version for it and the person
// lands on its page; enabling likewise; refused, the page is drawn again
// with the refusal and the reason typed under a new key; a form without
// its version or with a connector not an id is refused.
func TestConnectorActionsStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newConnStub(t)
	wms, sap := "/connectors/"+cs.wms.String(), "/connectors/"+cs.sap.String()
	key := uuid.NewString()
	r := connSend(b, token, wms+"/disable", url.Values{"if_match": {`"2"`}, "idempotency_key": {key}, "comment": {" "}})
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	holds(t, "no reason", r.page(t).raw, key)
	if n := cs.writes.Load(); n != 0 {
		t.Errorf("no reason: got %d writes, want none", n)
	}
	r = connSend(b, token, wms+"/disable", url.Values{"if_match": {`"2"`}, "idempotency_key": {key}, "comment": {"Vendor change"}})
	status(t, "disabled", r, http.StatusSeeOther)
	if want := wms + "?done=disabled"; r.location() != want {
		t.Errorf("disabled: got %q, want %q", r.location(), want)
	}
	holds(t, "disabled", cs.body("disable"), `"reason":"Vendor change"`)
	r = connSend(b, token, sap+"/enable", url.Values{"if_match": {`"2"`}})
	status(t, "enabled", r, http.StatusSeeOther)
	if want := sap + "?done=enabled"; r.location() != want {
		t.Errorf("enabled: got %q, want %q", r.location(), want)
	}
	cs.answerWith("disable", answer(409, problemJSON(409, "integration.invalid_status")))
	r = connSend(b, token, wms+"/disable", url.Values{"if_match": {`"2"`}, "idempotency_key": {key}, "comment": {"Vendor change"}})
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The connector's status was not changed", "The connector's status changed meanwhile")
	holds(t, "refused", p.raw, "Vendor change")
	connLacks(t, "refused", p.raw, key)
	status(t, "no version", connSend(b, token, sap+"/enable", url.Values{}), http.StatusBadRequest)
	status(t, "no version to disable", connSend(b, token, wms+"/disable", url.Values{"comment": {"x"}}), http.StatusBadRequest)
	status(t, "not an id", connSend(b, token, "/connectors/x/enable", url.Values{"if_match": {`"2"`}}), http.StatusNotFound)
	cs.down.Store("POST /v1/connectors/")
	status(t, "down", connSend(b, token, sap+"/enable", url.Values{"if_match": {`"2"`}}), http.StatusServiceUnavailable)
}

// TestConnMessagesStubbed: the messages open on the warehouse systems',
// newest first as the API lists them, each linked to its connector and
// its document and the material document it posted, the failed
// attempt's problem said, the next page by the API's token; the
// transport and trade compliance tabs list theirs; the filters are asked
// for as the address names them; a filter not one is refused before the
// API is asked, a purchase order outside the warehouse tab too; a person
// who may not open a document gets no link to it; connectors that cannot
// be listed are not offered; the API's refusal is explained, and the
// API down fails the page.
func TestConnMessagesStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newConnStub(t)
	conn := cs.wms.String()
	checkConnPages(t, b, map[string]connCheck{
		"wms": {"/integration-messages", http.StatusOK, []string{"OD-1", "PO-1", "MD-1", "platform.unavailable", "Pending", "Posted", "Delivery to pick",
			`href="/outbound-deliveries/` + cs.delivery.String() + `"`, `href="/purchasing/orders/` + cs.order.String() + `"`, `href="/connectors/` + conn + `"`,
			`href="/integration-messages?page=w2"`, `<option value="` + conn + `"`}},
		"tms": {"/integration-messages?kind=tms", http.StatusOK, []string{"Shipment", "Refused", "integration.unknown_delivery", "No such delivery"}},
		"gts": {"/integration-messages?kind=gts&direction=outbound&status=odd", http.StatusOK, []string{"Screening request", "odd", "x.y"}},
		"filtered": {"/integration-messages?connector=" + conn + "&delivery=" + cs.delivery.String() + "&order=" + cs.order.String(), http.StatusOK,
			[]string{`name="delivery" type="hidden"`, `name="order" type="hidden"`}},
		"a connector not an id": {"/integration-messages?connector=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"an order of TMS":       {"/integration-messages?kind=tms&order=" + cs.order.String(), http.StatusBadRequest, nil},
		"a kind of none":        {"/integration-messages?kind=sap_odata", http.StatusBadRequest, nil},
	})
	if !cs.queried("connector_id", conn) || !cs.queried("outbound_delivery_id", cs.delivery.String()) || !cs.queried("purchase_order_id",
		cs.order.String()) || !cs.queried("status", "odd") {
		t.Error("filtered: got no call with the filters")
	}
	if p := b.get("/integration-messages").page(t).mainText(); strings.Index(p, "OD-1") > strings.Index(p, "PO-1") {
		t.Error("the order: got the messages out of the API's order")
	}
	cs.perms.Store([]string{permReadConnectors})
	connLacks(t, "a reader", b.get("/integration-messages").page(t).raw, "/outbound-deliveries/", "/purchasing/orders/", "/stock-movements/")
	cs.down.Store("GET /v1/connectors")
	connLacks(t, "connectors unread", b.get("/integration-messages").page(t).raw, `name="connector"`)
	cs.down.Store("")
	cs.st.routes["GET /v1/tms-messages"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/integration-messages?kind=tms")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The messages could not be listed", "identity.permission_missing")
	cs.down.Store("GET /v1/gts-messages")
	status(t, "down", b.get("/integration-messages?kind=gts"), http.StatusServiceUnavailable)
}

// TestConnSettingsRoundTrip: settings the kind's fields hold exactly are
// typed in them and written back the same; any other (a key the form
// does not know, a value of another shape, a number written otherwise,
// a kind without fields) is typed as JSON.
func TestConnSettingsRoundTrip(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		kind, settings string
		fits           bool
	}{
		"odata":           {"sap_odata", `{"base_url":"https://x","client":"100","page_size":500,"system":"S4"}`, true},
		"treasury":        {"treasury_export", `{"host":"h","port":22,"companies":["1000","2000"],"format":"csv"}`, true},
		"einvoice":        {"einvoice_provider", `{"adapter":"evatra","participants":{"1000":"0235:1"},"environment":"stage"}`, true},
		"unknown key":     {"sap_file", `{"path":"a.csv","extra":1}`, false},
		"another shape":   {"sap_odata", `{"client":100}`, false},
		"a number":        {"sap_odata", `{"page_size":5.5}`, false},
		"codes not codes": {"treasury_export", `{"companies":"1000"}`, false},
		"pairs not pairs": {"einvoice_provider", `{"participants":["1000"]}`, false},
		"lists not lists": {"wms", `{"plants":{"1000":"P1"}}`, false},
		"an empty value":  {"sap_file", `{"path":""}`, false},
		"no fields":       {"email", `{}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			settings, wrong := connJSONFrom(tc.settings)
			if wrong != "" {
				t.Fatalf("got %s, want the test's JSON read", wrong)
			}
			if _, fits := connValuesOf(tc.kind, settings); fits != tc.fits {
				t.Errorf("got fits %v, want %v", fits, tc.fits)
			}
		})
	}
	if _, wrong := connJSONFrom("null"); wrong == "" {
		t.Error("null: got it read, want it refused")
	}
}
