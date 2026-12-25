package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// moreForm is what a contract's further decisions post: the token, the
// version read, a key, and the fields changed.
func moreForm(token, key string, change url.Values) url.Values {
	f := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}}
	for k, v := range change {
		f[k] = v
	}
	return f
}

// TestContractCancelAndRenewStubbed: a draft's page offers its change
// and its cancellation, sent at the version read; an expired contract
// nothing renews offers its renewal, whose day and target are checked
// before the API is called and kept when refused, and whose draft the
// person is taken to; an agreement already renewed offers none; a person
// who may only read is offered nothing.
func TestContractCancelAndRenewStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	_, b, token := stubStack(t, c.st)
	key := uuid.NewString()
	post := func(id uuid.UUID, verb string) string { return "POST /v1/contracts/" + id.String() + verb }
	draft := b.get(c.draftPath)
	holds(t, "a draft", draft.page(t).mainText(), "Change the draft", "Cancel the draft", "This cannot be undone.")
	if !strings.Contains(draft.body, `href="`+c.draftPath+`/edit"`) || strings.Contains(draft.body, `/renew"`) {
		t.Error("a draft: got no link to its change, or a renewal offered")
	}
	if strings.Contains(b.get(c.agreementPath).body, `/renew"`) {
		t.Error("an agreement renewed already: got its renewal offered")
	}

	var got sentCall
	cancel := c.draftPath + "/cancel"
	c.st.routes[post(c.draft, ":cancel")] = receive(&got, 200, contractJSON(c.draft, c.company, c.supplier, c.account, kindContract, "cancelled", ""))
	r := b.do(http.MethodPost, cancel, moreForm(token, key, nil))
	if r.status != http.StatusSeeOther || r.location() != c.draftPath+"?done=cancelled" || got.ifMatch != `"3"` || got.key != key {
		t.Fatalf("cancel: got %d to %q at %q, want the contract's page at the version read with the form's key", r.status, r.location(), got.ifMatch)
	}
	holds(t, "cancelled", b.follow(r.location()).page(t).mainText(), "The draft is cancelled.")
	c.st.routes[post(c.draft, ":cancel")] = answer(409, problemJSON(409, "procurement.invalid_status"))
	r = b.do(http.MethodPost, cancel, moreForm(token, key, nil))
	status(t, "cancel: no longer a draft", r, http.StatusConflict)
	holds(t, "cancel: no longer a draft", r.page(t).mainText(), "The contract could not be cancelled", "no longer in the status this needs")

	expired := contractPath(c.expired)
	renew := expired + "/renew"
	p := b.get(expired).page(t)
	holds(t, "an expired contract", p.mainText(), "Renew the contract", "Last day of the renewal")
	if v := formValues(p.form(renew)); v.Get("currency") != "EUR" || v.Get("if_match") != `"3"` {
		t.Errorf("the renewal's form: got %v, want the contract's currency and version", v)
	}
	r = b.do(http.MethodPost, renew, moreForm(token, key, url.Values{"valid_to": {"soon"}, "target_value": {"much"}, "currency": {"EUR"}}))
	status(t, "a renewal of wrong shapes", r, http.StatusUnprocessableEntity)
	holds(t, "a renewal of wrong shapes", r.page(t).mainText(), "Enter a date as year-month-day", "Enter the amount as digits")
	if !strings.Contains(r.body, `value="soon"`) || !strings.Contains(r.body, `value="much"`) || !strings.Contains(r.body, `value="`+key+`"`) {
		t.Error("a renewal of wrong shapes: got what was typed or the form's key dropped")
	}
	renewal := uuid.New()
	c.st.routes[post(c.expired, ":renew")] = receive(&got, 201, contractJSON(renewal, c.company, c.supplier, c.account, kindContract, "draft", ""))
	right := url.Values{"valid_to": {"2027-12-31"}, "target_value": {"60000.00"}, "currency": {"EUR"}}
	r = b.do(http.MethodPost, renew, moreForm(token, key, right))
	if r.status != http.StatusSeeOther || r.location() != contractPath(renewal)+"?done=renewed" {
		t.Fatalf("renew: got %d to %q, want the renewal's page saying so", r.status, r.location())
	}
	if got.body != `{"valid_to":"2027-12-31","target_value":{"amount":"60000.00","currency":"EUR"}}` || got.ifMatch != `"3"` || got.key != key {
		t.Errorf("renew: got %s at %q, want the day and the target in the contract's currency at the version read", got.body, got.ifMatch)
	}
	c.st.routes[post(c.expired, ":renew")] = answer(409, problemJSON(409, "procurement.contract_renewed"))
	r = b.do(http.MethodPost, renew, moreForm(token, key, right))
	status(t, "renewed already", r, http.StatusConflict)
	holds(t, "renewed already", r.page(t).mainText(), "The contract could not be renewed", "The contract is renewed already.")
	if !strings.Contains(r.body, `value="2027-12-31"`) || strings.Contains(r.body, `value="`+key+`"`) {
		t.Error("renewed already: got the day typed dropped, or the key of the request sent kept")
	}
	c.st.routes[post(c.expired, ":renew")] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "renew: unavailable", b.do(http.MethodPost, renew, moreForm(token, key, right)), http.StatusServiceUnavailable)

	for name, tc := range map[string]struct {
		path   string
		change url.Values
		status int
	}{
		"cancel: no id":     {"/purchasing/contracts/x/cancel", nil, 404},
		"renew: no id":      {"/purchasing/contracts/x/renew", nil, 404},
		"cancel: no key":    {cancel, url.Values{"idempotency_key": {"x"}}, 400},
		"renew: no version": {renew, url.Values{"if_match": {""}}, 400},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, moreForm(token, key, tc.change)), tc.status)
	}

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadContracts, permReadCompanies))
	for _, path := range []string{c.draftPath, expired, c.agreementPath} {
		if body := b.get(path).body; strings.Contains(body, `/cancel"`) || strings.Contains(body, `/renew"`) || strings.Contains(body, `/new-line"`) ||
			strings.Contains(body, `/edit"`) {
			t.Errorf("a reader at %s: got a decision offered, want none", path)
		}
	}
}

// TestContractNewLineStubbed: an active scheduling agreement's page
// offers a new line of its schedule for one of its items; the item, the
// day and the quantity are checked before the API is called; the line is
// sent in the unit of the item as the agreement holds it, with the
// form's key; refusals keep what was typed; an agreement that cannot be
// read is answered as such.
func TestContractNewLineStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	_, b, token := stubStack(t, c.st)
	key := uuid.NewString()
	path := c.agreementPath + "/new-line"
	p := b.get(c.agreementPath).page(t)
	holds(t, "an agreement", p.mainText(), "Enter a schedule line", "1 CHAIR-01 (EA)", "Enter the line")
	if v := formValues(p.form(path)); v.Get("idempotency_key") == "" || v.Has("if_match") {
		t.Errorf("the line's form: got %v, want its key and no version", v)
	}
	if strings.Contains(b.get(c.draftPath).body, `/new-line"`) {
		t.Error("a draft: got a schedule line offered")
	}
	form := func(change url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "contract_item_no": {"1"}, "delivery_date": {"2026-12-20"}, "quantity": {"45"}}
		for k, v := range change {
			f[k] = v
		}
		return f
	}
	var got sentCall
	route := "POST /v1/contracts/" + c.agreement.String() + "/schedule-lines"
	c.st.routes[route] = receive(&got, 201, scheduleLineJSON(c.agreement, 4, lineScheduled, ""))
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no item":            {url.Values{"contract_item_no": {""}}, "Choose one of the agreement's items."},
		"an item it lacks":   {url.Values{"contract_item_no": {"9"}}, "Choose one of the agreement's items."},
		"no day":             {url.Values{"delivery_date": {""}}, "Enter the delivery date."},
		"a day that is none": {url.Values{"delivery_date": {"soon"}}, "Enter a date as year-month-day"},
		"no quantity":        {url.Values{"quantity": {"lots"}}, "Enter the quantity as digits"},
	} {
		t.Run(name, func(t *testing.T) {
			got = sentCall{}
			r := b.do(http.MethodPost, path, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
			if got.key != "" || !strings.Contains(r.body, `value="`+key+`"`) {
				t.Error("got the line sent, or the form's key dropped")
			}
		})
	}
	r := b.do(http.MethodPost, path, form(nil))
	if r.status != http.StatusSeeOther || r.location() != c.agreementPath+"?done=line_entered" {
		t.Fatalf("the line: got %d to %q, want the agreement's page saying so", r.status, r.location())
	}
	if got.body != `{"contract_item_no":1,"delivery_date":"2026-12-20","quantity":{"value":"45","unit":"EA"}}` || got.key != key {
		t.Errorf("the line: got %s with key %q, want the item, the day and the quantity in the item's unit with the form's key", got.body, got.key)
	}
	holds(t, "the line entered", b.follow(r.location()).page(t).mainText(), "The schedule line is entered.")
	c.st.routes[route] = answer(422, problemJSON(422, "procurement.schedule_line_outside_validity"))
	r = b.do(http.MethodPost, path, form(nil))
	status(t, "outside the validity", r, http.StatusUnprocessableEntity)
	holds(t, "outside the validity", r.page(t).mainText(), "The schedule line was not entered", "outside the agreement's validity")
	if !strings.Contains(r.body, `value="2026-12-20"`) || !strings.Contains(r.body, `value="45"`) {
		t.Error("outside the validity: got what was typed dropped")
	}
	c.st.routes[route] = answer(422, problemJSON(422, "procurement.invalid_contract_item"))
	holds(t, "another unit", b.do(http.MethodPost, path, form(nil)).page(t).mainText(), "an item the agreement does not have")
	c.st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)

	status(t, "no id", b.do(http.MethodPost, "/purchasing/contracts/x/new-line", form(nil)), http.StatusNotFound)
	status(t, "no key", b.do(http.MethodPost, path, form(url.Values{"idempotency_key": {""}})), http.StatusBadRequest)
	c.st.routes["GET /v1/contracts/"+c.agreement.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "the agreement gone", b.do(http.MethodPost, path, form(nil)), http.StatusNotFound)
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}

// TestContractEditStubbed: a draft's change is the contract's form
// holding the draft's validity, target and items, without the fields a
// change leaves as they are; an item is added by a submit that sends
// nothing; the change is sent as a merge patch at the version read, an
// item the draft has keeping its number and its material; what is wrong
// stays on the form, as the API's refusal does; a contract that is no
// draft is shown on its own page.
func TestContractEditStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	material := uuid.New()
	held := strings.Replace(contractJSON(c.draft, c.company, c.supplier, c.account, kindContract, "draft", ""), `"item_no":1,`,
		`"item_no":1,"material_id":"`+material.String()+`",`, 1)
	c.st.routes["GET /v1/contracts/"+c.draft.String()] = answer(200, held)
	_, b, token := stubStack(t, c.st)
	path := ui.ContractEditPath(c.draft.String())
	fresh := b.get(path)
	status(t, "the form", fresh, http.StatusOK)
	fp := fresh.page(t)
	holds(t, "the form", fp.mainText(), "Change the draft contract", "5100000123", "Acme GmbH", "BP1 Acme Supplies", "EUR", "Save the draft")
	v := formValues(fp.form(path))
	for name, want := range map[string]string{"valid_from": "2026-01-01", "valid_to": "2026-12-31", "target_value": "50000.00", "item_key": "CHAIR-01",
		"item_description": "Office chairs", "item_price": "412.50", "item_price_unit": "1", "item_unit": "EA", "item_account": "520000", "if_match": `"3"`} {
		if v.Get(name) != want {
			t.Errorf("the form's %s: got %q, want %q", name, v.Get(name), want)
		}
	}
	if v.Has("supplier") || v.Has("kind") || v.Has("legal_entity_id") || v.Get("idempotency_key") == "" {
		t.Errorf("the form: got %v, want its key and none of the fields a change leaves", v)
	}
	key := v.Get("idempotency_key")
	item := func(k, description, price, account string) url.Values {
		return url.Values{"item_key": {k}, "item_description": {description}, "item_price": {price}, "item_price_unit": {"1"}, "item_unit": {"EA"},
			"item_account": {account}}
	}
	form := func(parts ...url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}, "valid_from": {"2026-01-01"}, "valid_to": {"2027-06-30"},
			"target_value": {"60000.00"}}
		for _, p := range parts {
			for k, val := range p {
				if strings.HasPrefix(k, "item_") {
					f[k] = append(f[k], val...)
				} else {
					f[k] = val
				}
			}
		}
		return f
	}
	chairs, desks := item("CHAIR-01", "Office chairs, ergonomic", "420.00", "520000"), item("DESK-01", "Desks", "900.00", "520000")

	added := b.do(http.MethodPost, path, form(chairs, url.Values{"op": {"add"}}))
	status(t, "an item added", added, http.StatusOK)
	if n := contractItemRows(added.page(t)); n != 2 || !strings.Contains(added.body, `value="`+key+`"`) {
		t.Errorf("an item added: got %d items, want the chairs and a new one, with the form's key kept", n)
	}
	status(t, "no item left", b.do(http.MethodPost, path, form(url.Values{"op": {"add"}})), http.StatusOK)
	none := b.do(http.MethodPost, path, form())
	status(t, "no item sent", none, http.StatusUnprocessableEntity)
	if n := contractItemRows(none.page(t)); n != 1 {
		t.Errorf("no item sent: got %d items, want an empty one to fill in", n)
	}
	full := make([]url.Values, 0, maxContractItems+1)
	for range maxContractItems {
		full = append(full, chairs)
	}
	if n := contractItemRows(b.do(http.MethodPost, path, form(append(full, url.Values{"op": {"add"}})...)).page(t)); n != maxContractItems {
		t.Errorf("a full form asked for one more: got %d items, want its %d", n, maxContractItems)
	}

	var got sentCall
	route := "PATCH /v1/contracts/" + c.draft.String()
	c.st.routes[route] = receive(&got, 200, held)
	wrong := b.do(http.MethodPost, path, form(chairs, url.Values{"valid_to": {"later"}}))
	status(t, "a day that is none", wrong, http.StatusUnprocessableEntity)
	holds(t, "a day that is none", wrong.page(t).mainText(), "Enter a date as year-month-day")
	if got.key != "" || !strings.Contains(wrong.body, `value="later"`) || !strings.Contains(wrong.body, `value="`+key+`"`) {
		t.Error("a day that is none: got the change sent, or what was typed or the key dropped")
	}
	r := b.do(http.MethodPost, path, form(chairs, desks))
	if r.status != http.StatusSeeOther || r.location() != c.draftPath+"?done=changed" {
		t.Fatalf("the change: got %d to %q, want the contract's page saying so", r.status, r.location())
	}
	want := `{"valid_from":"2026-01-01","valid_to":"2027-06-30","target_value":{"amount":"60000.00","currency":"EUR"},"items":[` +
		`{"item_no":1,"material_id":"` + material.String() + `","material_key":"CHAIR-01","description":"Office chairs, ergonomic",` +
		`"unit_price":{"amount":"420.00","currency":"EUR"},"price_unit":1,"uom_code":"EA","account_id":"` + c.account.String() + `"},` +
		`{"material_key":"DESK-01","description":"Desks","unit_price":{"amount":"900.00","currency":"EUR"},"price_unit":1,"uom_code":"EA","account_id":"` +
		c.account.String() + `"}]}`
	if got.body != want || got.ifMatch != `"3"` || got.key != key {
		t.Errorf("the change: got %s at %q, want %s at the version read with the form's key", got.body, got.ifMatch, want)
	}
	holds(t, "changed", b.follow(r.location()).page(t).mainText(), "The draft is changed.")

	c.st.routes[route] = answer(422, problemJSON(422, "procurement.invalid_validity"))
	r = b.do(http.MethodPost, path, form(chairs))
	status(t, "a validity refused", r, http.StatusUnprocessableEntity)
	holds(t, "a validity refused", r.page(t).mainText(), "The contract was not changed", "it must end on or after the day it begins")
	if !strings.Contains(r.body, `value="2027-06-30"`) || strings.Contains(r.body, `value="`+key+`"`) {
		t.Error("a validity refused: got the day typed dropped, or the key of the request sent kept")
	}
	c.st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, path, form(chairs)), http.StatusServiceUnavailable)

	// The form shown again keeps the version it was read at, not the
	// draft's now ("3"): another person's change since stays refused.
	older := url.Values{"if_match": {`"2"`}}
	c.st.routes[route] = answer(412, problemJSON(412, "request.precondition_failed"))
	for name, again := range map[string]response{
		"an item added":   b.do(http.MethodPost, path, form(chairs, older, url.Values{"op": {"add"}})),
		"a field wrong":   b.do(http.MethodPost, path, form(chairs, older, url.Values{"valid_to": {"later"}})),
		"a stale version": b.do(http.MethodPost, path, form(chairs, older)),
	} {
		if got := formValues(again.page(t).form(path)).Get("if_match"); got != `"2"` {
			t.Errorf("%s, shown again: got If-Match %q, want the version the form was read at, %q", name, got, `"2"`)
		}
	}
	c.st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))

	for name, tc := range map[string]struct {
		path   string
		status int
	}{
		"an active agreement": {ui.ContractEditPath(c.agreement.String()), http.StatusSeeOther},
		"no id":               {"/purchasing/contracts/x/edit", http.StatusNotFound},
	} {
		status(t, name, b.get(tc.path), tc.status)
		status(t, name+": sent", b.do(http.MethodPost, tc.path, form(chairs)), tc.status)
	}
	status(t, "no version", b.do(http.MethodPost, path, form(chairs, url.Values{"if_match": {""}})), http.StatusBadRequest)

	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadContracts, permManageContracts))
	bare := b.do(http.MethodPost, path, form(chairs))
	status(t, "a person who may look no account up", bare, http.StatusUnprocessableEntity)
	holds(t, "a person who may look no account up", bare.page(t).mainText(), "You may not look this up")
	c.st.routes["GET /v1/contracts/"+c.draft.String()] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the draft refused", b.get(path), http.StatusForbidden)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadContracts, permReadCompanies))
	for name, r := range map[string]response{"the form": b.get(path), "its send": b.do(http.MethodPost, path, form(chairs))} {
		status(t, "a reader: "+name, r, http.StatusForbidden)
		holds(t, "a reader: "+name, r.page(t).mainText(), "You may read contracts but not manage them.")
		if formTo(r.page(t), path) != nil {
			t.Errorf("a reader: %s: got the form, want none", name)
		}
	}
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.get(path), http.StatusServiceUnavailable)
}
