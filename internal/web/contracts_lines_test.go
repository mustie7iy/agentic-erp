package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestScheduleLineStubbed: a scheduled line of an active agreement links
// its page for a person who may manage contracts; the page shows the
// line's values and changes them at the line's version, the quantity in
// the line's unit; a date or a quantity that is none is said and nothing
// sent; deleted, the agreement's page says so; refusals are said on the
// line's page with what was typed; a line that no longer changes goes
// back to the agreement; the API down, an address that names no line and
// a form without its version are answered as such.
func TestScheduleLineStubbed(t *testing.T) {
	c := newContractStub(contractPermissions...)
	lines := c.st.routes[c.linesRoute]
	c.st.routes[c.linesRoute] = func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("line_no") {
		case "":
			lines(w, r)
		case "1":
			answer(200, `{"items":[`+scheduleLineJSON(c.agreement, 1, "called_off", "")+`]}`)(w, r)
		case "9":
			answer(200, `{"items":[]}`)(w, r)
		default:
			answer(200, `{"items":[`+scheduleLineJSON(c.agreement, 2, lineScheduled, "")+`]}`)(w, r)
		}
	}
	_, b, token := stubStack(t, c.st)
	path := ui.ScheduleLinePath(c.agreement.String(), 2)
	doc := b.get(c.agreementPath)
	if !strings.Contains(doc.body, `href="`+path+`"`) || strings.Contains(doc.body, `href="`+ui.ScheduleLinePath(c.agreement.String(), 1)+`"`) {
		t.Error("the agreement: got no link to the scheduled line's page, or one to the line called off")
	}
	p := b.get(path)
	status(t, "the line", p, http.StatusOK)
	holds(t, "the line", p.page(t).mainText(), "Schedule line 2", "CHAIR-01", "Office chairs", "Delete the line")
	v := formValues(p.page(t).form(path))
	if v.Get(ui.FieldScheduleDate) != "2026-12-15" || v.Get(ui.FieldScheduleQty) != "40" || v.Get(ui.FieldIfMatch) != `"2"` || v.Get(ui.FieldIdempotency) == "" {
		t.Errorf("the line's form: got %v, want its date, quantity, version and key", v)
	}
	key := v.Get(ui.FieldIdempotency)
	var got sentCall
	route := "PATCH /v1/contracts/" + c.agreement.String() + "/schedule-lines/2"
	c.st.routes[route] = receive(&got, 200, scheduleLineJSON(c.agreement, 2, lineScheduled, ""))
	form := func(change url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"2"`}, ui.FieldIdempotency: {key}, ui.FieldScheduleDate: {"2026-12-20"},
			ui.FieldScheduleQty: {"45"}, ui.FieldScheduleUnit: {"EA"}}
		for k, val := range change {
			f[k] = val
		}
		return f
	}
	r := b.do(http.MethodPost, path, form(nil))
	if r.status != http.StatusSeeOther || r.location() != c.agreementPath+"?done=line_changed" {
		t.Fatalf("the change: got %d to %q, want the agreement's page saying so", r.status, r.location())
	}
	if got.ifMatch != `"2"` || got.key != key || got.body != `{"delivery_date":"2026-12-20","quantity":{"value":"45","unit":"EA"}}` {
		t.Errorf("the change: got %s at %q with key %q, want the date and quantity at the line's version with the form's key", got.body, got.ifMatch, got.key)
	}
	holds(t, "the change done", b.follow(r.location()).page(t).mainText(), "The schedule line is changed.")
	got = sentCall{}
	r = b.do(http.MethodPost, path, form(url.Values{ui.FieldScheduleDate: {"soon"}, ui.FieldScheduleQty: {"lots"}}))
	status(t, "a change of wrong shapes", r, http.StatusUnprocessableEntity)
	holds(t, "a change of wrong shapes", r.page(t).mainText(), "Enter a date as year-month-day", "Enter the quantity as digits")
	if !strings.Contains(r.body, `value="soon"`) || !strings.Contains(r.body, `value="lots"`) || !strings.Contains(r.body, `value="`+key+`"`) || got.body != "" {
		t.Error("a change of wrong shapes: got what was typed dropped, or it sent")
	}
	holds(t, "no date", b.do(http.MethodPost, path, form(url.Values{ui.FieldScheduleDate: {""}})).page(t).mainText(), "Enter the delivery date.")
	c.st.routes[route] = answer(422, problemJSON(422, "procurement.schedule_line_outside_validity"))
	r = b.do(http.MethodPost, path, form(nil))
	status(t, "outside the validity", r, http.StatusUnprocessableEntity)
	holds(t, "outside the validity", r.page(t).mainText(), "The schedule line was not changed", "outside the agreement's validity")
	if !strings.Contains(r.body, `value="2026-12-20"`) {
		t.Error("outside the validity: got the date typed dropped")
	}
	c.st.routes[route] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the change: unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)

	remove := "POST /v1/contracts/" + c.agreement.String() + "/schedule-lines/2:delete"
	c.st.routes[remove] = receive(&got, 200, scheduleLineJSON(c.agreement, 2, "deleted", ""))
	r = b.do(http.MethodPost, path+"/"+ui.ScheduleLineDelete, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"2"`}, ui.FieldIdempotency: {key}})
	if r.status != http.StatusSeeOther || r.location() != c.agreementPath+"?done=line_deleted" || got.ifMatch != `"2"` || got.key != key {
		t.Fatalf("the deletion: got %d to %q at %q, want the agreement's page at the line's version", r.status, r.location(), got.ifMatch)
	}
	c.st.routes[remove] = answer(409, problemJSON(409, "procurement.schedule_line_deleted"))
	r = b.do(http.MethodPost, path+"/"+ui.ScheduleLineDelete, url.Values{"csrf_token": {token}, ui.FieldIfMatch: {`"2"`}, ui.FieldIdempotency: {key}})
	status(t, "deleted already", r, http.StatusConflict)
	holds(t, "deleted already", r.page(t).mainText(), "The line is deleted")

	for name, tc := range map[string]struct {
		path   string
		status int
	}{
		"a line called off": {ui.ScheduleLinePath(c.agreement.String(), 1), http.StatusSeeOther},
		"a line it lacks":   {ui.ScheduleLinePath(c.agreement.String(), 9), http.StatusSeeOther},
		"a draft's line":    {ui.ScheduleLinePath(c.draft.String(), 2), http.StatusSeeOther},
		"no line":           {c.agreementPath + "/lines/x", http.StatusNotFound},
		"no contract":       {"/purchasing/contracts/x/lines/2", http.StatusNotFound},
	} {
		status(t, name, b.get(tc.path), tc.status)
	}
	status(t, "no version", b.do(http.MethodPost, path, form(url.Values{ui.FieldIfMatch: {""}})), http.StatusBadRequest)
	status(t, "no key", b.do(http.MethodPost, path, form(url.Values{ui.FieldIdempotency: {""}})), http.StatusBadRequest)
	status(t, "no line to delete", b.do(http.MethodPost, c.agreementPath+"/lines/x/"+ui.ScheduleLineDelete, form(nil)), http.StatusNotFound)
	c.st.routes[c.linesRoute] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	status(t, "the line asking to sign in again", b.get(path), http.StatusSeeOther)
	c.st.routes[c.linesRoute] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the line unread", b.get(path), http.StatusServiceUnavailable)
	c.st.routes["GET /v1/contracts/"+c.agreement.String()] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the agreement refused", b.get(path), http.StatusForbidden)
	c.st.routes["GET /v1/contracts/"+c.agreement.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such agreement", b.get(path), http.StatusNotFound)
	c.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.get(path), http.StatusServiceUnavailable)
}

// TestScheduleLineBarred: a person who may read contracts but not manage
// them is not linked to a line's page, which tells them so (403) and
// reads nothing more.
func TestScheduleLineBarred(t *testing.T) {
	t.Parallel()
	c := newContractStub(permReadContracts, permCreateOrders, permReadCompanies)
	_, b, _ := stubStack(t, c.st)
	path := ui.ScheduleLinePath(c.agreement.String(), 2)
	if strings.Contains(b.get(c.agreementPath).body, `href="`+path+`"`) {
		t.Error("a reader: got the line's page linked")
	}
	r := b.get(path)
	status(t, "a reader", r, http.StatusForbidden)
	holds(t, "a reader", r.page(t).mainText(), "needs the permission to manage contracts")
}
