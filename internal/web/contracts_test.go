package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// contractData is what contractStack's tenant holds.
type contractData struct {
	f         fixture.Env
	supplier  string       // the supplier's number
	agreement uuid.UUID    // an active scheduling agreement with two schedule lines
	viewer    pgtest.Actor // may read contracts alone
}

// contractStack is the workspace in front of a configured tenant whose
// approver manages purchasing contracts in company 2000 and calls
// schedule lines off, all of it made through the API: an active
// scheduling agreement with the supplier, valid from 2026 through 2035,
// for office chairs at EUR 412.50, with two schedule lines of 40 and of
// 10 due in January 2027; and a person who may only read contracts.
func contractStack(t *testing.T) (*stack, *contractData) {
	t.Helper()
	d := &contractData{}
	permissions := []string{permReadContracts, permManageContracts, permCreateOrders, permReadOrders, permReadAccounts}
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		d.f = f
		bp, _ := f.Must(200, "GET", "/v1/business-partners/"+f.Supplier.String(), "", "")
		d.supplier = bp["number"].(string)
		made, tag := f.Must(201, "POST", "/v1/contracts", fmt.Sprintf(`{"kind": "scheduling_agreement", "legal_entity_id": %q, "supplier_id": %q,
			"currency": "EUR", "valid_from": "2026-01-01", "valid_to": "2035-12-31", "target_value": {"amount": "100000.00", "currency": "EUR"},
			"items": [{"material_key": "CHAIR-01", "description": "Office chairs", "unit_price": {"amount": "412.50", "currency": "EUR"}, "uom_code": "EA",
			"account_id": %q}]}`, f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
		d.agreement = uuid.MustParse(made["id"].(string))
		f.Must(200, "POST", "/v1/contracts/"+d.agreement.String()+":release", "", tag)
		for _, quantity := range []string{"40", "10"} {
			f.Must(201, "POST", "/v1/contracts/"+d.agreement.String()+"/schedule-lines", fmt.Sprintf(`{"contract_item_no": 1, "delivery_date": "2027-01-15",
				"quantity": {"value": %q, "unit": "EA"}}`, quantity), "")
		}
		d.viewer = roleHolder(t, f, "viewer", permReadContracts)
	}})
	return s, d
}

// sendContract posts the new contract's form as the browser's person: a
// contract with the supplier for desks at EUR 900.00 per 10 on account
// 520000, valid from 1 January 2026 to the day given; it returns the
// answer.
func sendContract(b *browser, d *contractData, to string) response {
	b.s.t.Helper()
	form := formTo(b.get("/purchasing/contracts/new").page(b.s.t), "/purchasing/contracts/new")
	return b.do(http.MethodPost, "/purchasing/contracts/new", url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")},
		"kind": {kindContract}, "legal_entity_id": {d.f.DE.String()}, "supplier": {d.supplier}, "currency": {"EUR"}, "valid_from": {"2026-01-01"}, "valid_to": {to},
		"target_value": {"50000.00"}, "item_key": {"DESK-01"}, "item_description": {"Desks"}, "item_price": {"900.00"}, "item_price_unit": {"10"},
		"item_unit": {"EA"}, "item_account": {"520000"}})
}

// decide posts the form of the page that posts to action, as it holds
// it, with the fields given besides; it returns the answer.
func decide(b *browser, p page, action string, more url.Values) response {
	b.s.t.Helper()
	var form *html.Node
	for _, f := range p.all("form", "") {
		if attrOf(f, "action") == action && form == nil {
			form = f
		}
	}
	if form == nil {
		b.s.t.Fatalf("no form posts to %s", action)
	}
	sent := url.Values{"csrf_token": {field(form, "csrf_token")}, "if_match": {field(form, "if_match")}, "idempotency_key": {field(form, "idempotency_key")},
		"line_no": {field(form, "line_no")}}
	for k, v := range more {
		sent[k] = v
	}
	return b.do(http.MethodPost, action, sent)
}

// TestContracts: against the real API, the list shows the scheduling
// agreement; a contract whose validity ends before it begins is refused
// by the API, said in the form's words with what was typed kept; sent
// right, it is created as a draft, released and then terminated with its
// reason, each on its page; a schedule line of the agreement is called
// off, the page names the purchase order, and a second call-off of the
// line from the page as it was is refused by the API. Each route calls
// only what its inventory lists.
func TestContracts(t *testing.T) {
	t.Parallel()
	s, d := contractStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/purchasing/contracts?kind=scheduling_agreement")
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), "Scheduling agreement", d.supplier, "100,000.00 EUR", "0.00 EUR", "Active", "New contract")
	inventoried(t, "GET /purchasing/contracts", rec.take())

	status(t, "the form", b.get("/purchasing/contracts/new"), http.StatusOK)
	inventoried(t, "GET /purchasing/contracts/new", rec.take())
	refused := sendContract(b, d, "2025-12-31")
	status(t, "a validity that ends before it begins", refused, http.StatusUnprocessableEntity)
	holds(t, "a validity that ends before it begins", refused.page(t).mainText(), "The contract could not be created", "The validity is refused",
		"procurement.invalid_validity")
	if !strings.Contains(refused.body, `value="DESK-01"`) || !strings.Contains(refused.body, `value="2025-12-31"`) {
		t.Error("a contract refused: got what was typed dropped, want it kept")
	}
	rec.take()
	created := sendContract(b, d, "2035-12-31")
	if created.status != http.StatusSeeOther || !strings.HasPrefix(created.location(), "/purchasing/contracts/") || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want the contract's page", created.status, created.location())
	}
	inventoried(t, "POST /purchasing/contracts/new", rec.take())
	path := strings.TrimSuffix(created.location(), "?done=created")

	draft := b.get(created.location())
	status(t, "the draft", draft, http.StatusOK)
	inventoried(t, "GET /purchasing/contracts/{id}", rec.take())
	holds(t, "the draft", draft.page(t).mainText(), "Contract", "Draft", "The contract is created as a draft.", d.supplier, "Target value 50,000.00 EUR",
		"Released to orders 0.00 EUR", "DESK-01 Desks 900.00 EUR 10 EA 520000")
	released := decide(b, draft.page(t), path+"/release", nil)
	if released.status != http.StatusSeeOther || released.location() != path+"?done=released" {
		t.Fatalf("released: got %d to %q, want the contract's page", released.status, released.location())
	}
	inventoried(t, "POST /purchasing/contracts/{id}/release", rec.take())
	active := b.get(released.location()).page(t)
	holds(t, "the contract released", active.mainText(), "Active", "The contract is released and active.", "Terminate the contract")
	rec.take()
	terminated := decide(b, active, path+"/terminate", url.Values{"comment": {"The supplier closed its plant."}})
	if terminated.status != http.StatusSeeOther || terminated.location() != path+"?done=terminated" {
		t.Fatalf("terminated: got %d to %q, want the contract's page", terminated.status, terminated.location())
	}
	inventoried(t, "POST /purchasing/contracts/{id}/terminate", rec.take())
	ended := b.get(terminated.location()).page(t)
	holds(t, "the contract terminated", ended.mainText(), "Terminated", "The contract is terminated.")
	if formTo(ended, path+"/release") != nil || formTo(ended, path+"/terminate") != nil {
		t.Error("a terminated contract: got a decision offered, want none")
	}

	agreement := contractPath(d.agreement)
	before := b.get(agreement).page(t)
	holds(t, "the agreement", before.mainText(), "Scheduling agreement", "Delivery schedule", "2027-01-15 40 EA 16,500.00 EUR Scheduled", "2027-01-15 10 EA 4,125.00 EUR Scheduled")
	rec.take()
	called := decide(b, before, agreement+"/call-off", nil)
	if called.status != http.StatusSeeOther || called.location() != agreement+"?done=called_off" {
		t.Fatalf("called off: got %d to %q (%s), want the agreement's page", called.status, called.location(), called.body)
	}
	inventoried(t, "POST /purchasing/contracts/{id}/call-off", rec.take())
	after := b.get(called.location())
	holds(t, "the line called off", after.page(t).mainText(), "The line is called off", "16,500.00 EUR Called off", "4,125.00 EUR Scheduled")
	if !strings.Contains(after.body, `href="/purchasing/orders/`) {
		t.Error("the line called off: got no link to its purchase order, want it")
	}
	replayed := decide(b, before, agreement+"/call-off", nil)
	status(t, "the same form sent twice", replayed, http.StatusSeeOther)
	again := decide(b, before, agreement+"/call-off", url.Values{"idempotency_key": {uuid.NewString()}})
	status(t, "the line called off again", again, http.StatusConflict)
	holds(t, "the line called off again", again.page(t).mainText(), "The line could not be called off", "The line is called off already.", "procurement.schedule_line_called_off")
}

// TestContractsAsOthers: a person who may only read contracts sees the
// agreement and its schedule but is offered no decision and no form of a
// new contract, whose address answers 403 with a notice.
func TestContractsAsOthers(t *testing.T) {
	t.Parallel()
	s, d := contractStack(t)
	viewer := s.as(d.viewer)
	list := viewer.get("/purchasing/contracts")
	status(t, "the viewer's contracts", list, http.StatusOK)
	if strings.Contains(list.body, `href="/purchasing/contracts/new"`) {
		t.Error("the viewer is offered a new contract")
	}
	page := viewer.get(contractPath(d.agreement))
	status(t, "the viewer's agreement", page, http.StatusOK)
	holds(t, "the viewer's agreement", page.page(t).mainText(), "Delivery schedule", "Scheduled")
	if strings.Contains(page.body, `method="post" action="`+contractPath(d.agreement)) || strings.Contains(page.body, `action="`+contractPath(d.agreement)) {
		t.Error("the viewer is offered a decision on the agreement")
	}
	form := viewer.get("/purchasing/contracts/new")
	status(t, "the viewer's form", form, http.StatusForbidden)
	holds(t, "the viewer's form", form.page(t).mainText(), "You cannot create contracts")
}
