package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// A dunning run's letters, e-mails and addresses (lane scrdun) on the
// API's rarer answers, from a stub behind the real sign-in.

// recipientOfStub is a customer's dunning address in the stub's company.
func recipientOfStub(id, customer uuid.UUID, number, email string) gen.DunningRecipient {
	return gen.DunningRecipient{ID: id, Version: 2, CreatedAt: dayAt("2026-06-30"), CreatedBy: uuid.New(), UpdatedAt: dayAt("2026-06-30"),
		LegalEntityID: collectionCompany, CustomerID: customer, CustomerNumber: number, Email: email}
}

// fieldProblemJSON is a refusal that names a field.
func fieldProblemJSON(status int, code, field string) string {
	return fmt.Sprintf(`{"type":"about:blank","title":"Stubbed","status":%d,"code":%q,"errors":[{"field":%q,"code":%q,"message":"stubbed"}]}`,
		status, code, field, code)
}

// TestDunningSendStubbed: a confirmed run offers its send, one primary
// button at the run's ETag beside its cancellation; the send refused for
// a tenant without a mail server says so on the run's page, and done
// gives what the API counts of it; a proposed run and a reader are
// offered none; a send on no id, and one without its fields.
func TestDunningSendStubbed(t *testing.T) {
	t.Parallel()
	run := uuid.New()
	path, api := "/dunning/"+run.String(), "/v1/dunning-runs/"+run.String()
	st := collectionStub(collectionPerms...)
	sent := &bodies{}
	st.routes["GET "+api] = taggedOf(t, `"4"`, dunningRunOf(run, "confirmed"))
	st.routes["GET "+api+"/notices"] = answerOf(t, noticesOf(run))
	st.routes["POST "+api+":send"] = sent.answering(answer(422, problemJSON(422, "collections.no_mail_server")))
	_, b, token := stubStack(t, st)
	p := b.get(path).page(t)
	f := p.form(path + "/send")
	if field(f, "if_match") != `"4"` || field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
		t.Errorf("the send: If-Match %q, want the run's ETag, a key and the CSRF token", field(f, "if_match"))
	}
	holds(t, "the confirmed run", p.mainText(), "E-mail the run's notices to their customers", "Send the e-mails", "The run's e-mails",
		"Dunning e-mail addresses", "Letter")
	if got := hrefs(p.all("a", "")); !containsPrefix(got, path+"/notices/") || !containsPrefix(got, path+"/emails") ||
		!containsPrefix(got, "/dunning-recipients?legal_entity_id="+collectionCompany.String()) {
		t.Errorf("the run's links: got %v, want its letter, its e-mails and the company's addresses", got)
	}
	send := func() response {
		return b.do(http.MethodPost, path+"/send", url.Values{"csrf_token": {token}, "if_match": {`"4"`}, "idempotency_key": {uuid.NewString()}})
	}
	refused := send()
	status(t, "no mail server", refused, http.StatusUnprocessableEntity)
	holds(t, "no mail server", refused.page(t).mainText(), "The e-mails were not sent", "no active e-mail connector", "Send the e-mails")
	st.routes["POST "+api+":send"] = sent.answering(answerOf(t, &gen.DunningRunSent{DunningRunID: run, Queued: 41, Requeued: 2, Pending: 43, Sent: 155,
		NoAddress: 3}))
	done := send()
	status(t, "sent", done, http.StatusOK)
	holds(t, "sent", done.page(t).mainText(), "The run's notices are queued for e-mail", "Queued by this send 41", "Failed e-mails queued again 2",
		"Waiting to go 43", "Sent 155", "No address 3")
	status(t, "a send on no id", b.do(http.MethodPost, "/dunning/x/send", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "a send without its fields", b.do(http.MethodPost, path+"/send", url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	st.routes["GET "+api] = taggedOf(t, `"3"`, dunningRunOf(run, "proposed"))
	if proposed := b.get(path).page(t); strings.Contains(proposed.mainText(), "Send the e-mails") {
		t.Error("a proposed run: offered its send")
	}
	// Last: the API's 401 ends the person's session.
	st.routes["POST "+api+":send"] = answer(401, problemJSON(401, "auth.unauthenticated"))
	if out := send(); out.status != http.StatusSeeOther {
		t.Errorf("a send the API no longer knows the person for: got %d, want the sign-in", out.status)
	}
	reading := collectionStub(permReadDunning)
	reading.routes["GET "+api] = taggedOf(t, `"4"`, dunningRunOf(run, "confirmed"))
	reading.routes["GET "+api+"/notices"] = answerOf(t, noticesOf(run))
	_, reader, _ := stubStack(t, reading)
	if r := reader.get(path).page(t); strings.Contains(r.mainText(), "Send the e-mails") || !strings.Contains(r.mainText(), "The run's e-mails") {
		t.Error("a reader: offered the send, or not the run's e-mails")
	}
}

// containsPrefix reports whether one of the addresses begins so.
func containsPrefix(all []string, prefix string) bool {
	for _, a := range all {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

// TestDunningLetterStubbed: a notice written out as its letter, its text
// with its line breaks and where it came from in words (a source the
// workspace does not know as the API names it); a letter not found,
// refused, of ids that are none.
func TestDunningLetterStubbed(t *testing.T) {
	t.Parallel()
	run, notice := uuid.New(), uuid.New()
	path := "/dunning/" + run.String() + "/notices/" + notice.String() + "/letter"
	api := "/v1/dunning-runs/" + run.String() + "/notices/" + notice.String() + "/letter"
	letter := &gen.DunningLetter{DunningNoticeID: notice, DunningRunID: run, CustomerID: uuid.New(), CustomerNumber: "BP2", Level: 2, Language: "en",
		Source: "shipped", Subject: "Payment reminder from Acme GmbH (level 2)", Body: "Dear Southwind,\n\n1800000001  INV-1  125.00 EUR"}
	st := collectionStub(collectionPerms...)
	st.routes["GET "+api] = answerOf(t, letter)
	_, b, _ := stubStack(t, st)
	got := b.get(path)
	status(t, "the letter", got, http.StatusOK)
	holds(t, "the letter", got.page(t).mainText(), "Dunning letter", "BP2", "The product's English letter", "Payment reminder from Acme GmbH (level 2)",
		"Dear Southwind, 1800000001 INV-1 125.00 EUR")
	if !strings.Contains(got.body, "Dear Southwind,\n\n1800000001") {
		t.Error("the letter's text: its line breaks lost")
	}
	letter.Source = "archived"
	st.routes["GET "+api] = answerOf(t, letter)
	holds(t, "a source not known", b.get(path).page(t).mainText(), "archived")
	st.routes["GET "+api] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a letter not found", b.get(path), http.StatusNotFound)
	st.routes["GET "+api] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "a letter refused", b.get(path), http.StatusForbidden)
	status(t, "a run that is no id", b.get("/dunning/x/notices/"+notice.String()+"/letter"), http.StatusNotFound)
	status(t, "a notice that is no id", b.get("/dunning/"+run.String()+"/notices/x/letter"), http.StatusNotFound)
}

// TestDunningEmailsStubbed: a run's notices as e-mails with the status
// asked of the API and a next page that keeps it, each status in words
// and one the workspace does not know, a notice without an address with
// the way to add one for a person who may and none for a reader; the
// e-mails refused in their place; a run not found and one that is no id.
func TestDunningEmailsStubbed(t *testing.T) {
	t.Parallel()
	run := uuid.New()
	path, api := "/dunning/"+run.String()+"/emails", "/v1/dunning-runs/"+run.String()
	mail := func(number, st string) gen.DunningEmail {
		return gen.DunningEmail{DunningNoticeID: uuid.New(), CustomerID: uuid.New(), CustomerNumber: number, Level: 2, Status: st, Attempts: 1}
	}
	failed := mail("BP1", "failed")
	failed.Recipient, failed.Language, failed.LastError = gen.NewOptString("ap@northwind.example"), gen.NewOptString("en"),
		gen.NewOptString("collections.mail_refused")
	failed.NextAttemptAt = gen.NewOptDateTime(dayAt("2026-07-01"))
	sentMail := mail("BP2", "sent")
	sentMail.SentAt = gen.NewOptDateTime(dayAt("2026-06-30"))
	emails := &gen.DunningEmailPage{NextPageToken: gen.NewOptString("e2"), Items: []gen.DunningEmail{failed, sentMail, mail("BP3", "no_address"),
		mail("BP4", "bounced")}}
	routes := func(perms ...string) *stubbed {
		st := collectionStub(perms...)
		st.routes["GET "+api] = taggedOf(t, `"4"`, dunningRunOf(run, "confirmed"))
		st.routes["GET "+api+"/emails"] = answerOf(t, emails)
		return st
	}
	st := routes(collectionPerms...)
	_, b, _ := stubStack(t, st)
	p := b.get(path + "?status=failed&page=e1").page(t)
	holds(t, "the e-mails", p.mainText(), "Dunning e-mails", "2000 Acme GmbH", "BP1 2 Failed ap@northwind.example en 1", "collections.mail_refused",
		"BP2 2 Sent", "BP3 2 No address", "Add an address", "bounced")
	for k, v := range map[string]string{"status": "failed", "page_token": "e1"} {
		if !asked(st, k, v) {
			t.Errorf("the e-mails' filter %s=%s: not asked of the API", k, v)
		}
	}
	if more := nextPageOf(p, 0); !strings.Contains(more, "page=e2") || !strings.Contains(more, "status=failed") {
		t.Errorf("next page: got %q", more)
	}
	if got := hrefs(p.all("a", "")); !containsPrefix(got, "/dunning-recipients/new?customer=BP3&legal_entity_id="+collectionCompany.String()) {
		t.Errorf("a notice without an address: got %v, want the way to add one", got)
	}
	st.routes["GET "+api+"/emails"] = answer(403, problemJSON(403, "auth.forbidden"))
	refused := b.get(path)
	status(t, "the e-mails refused", refused, http.StatusForbidden)
	holds(t, "the e-mails refused", refused.page(t).mainText(), "The e-mails could not be listed")
	st.routes["GET "+api] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a run not found", b.get(path), http.StatusNotFound)
	status(t, "a run that is no id", b.get("/dunning/x/emails"), http.StatusNotFound)
	// Last: the API's 401 ends the person's session.
	st.routes["GET "+api] = taggedOf(t, `"4"`, dunningRunOf(run, "confirmed"))
	st.routes["GET "+api+"/emails"] = answer(401, problemJSON(401, "auth.unauthenticated"))
	status(t, "the e-mails of a person the API no longer knows", b.get(path), http.StatusSeeOther)

	_, reader, _ := stubStack(t, routes(permReadDunning))
	if r := reader.get(path).page(t); strings.Contains(r.mainText(), "Add an address") {
		t.Error("a reader: offered the way to add an address")
	}
}

// TestDunningRecipientsStubbed: the addresses' list with its company and
// next page, the way to add one and to change each for a person who may
// and none for a reader, a company whose name cannot be read by its id;
// what was just done; a filter not valid; the list refused.
func TestDunningRecipientsStubbed(t *testing.T) {
	t.Parallel()
	id, customer, other := uuid.New(), uuid.New(), uuid.New()
	elsewhere := recipientOfStub(uuid.New(), other, "BP2", "pay@southwind.example")
	elsewhere.LegalEntityID = uuid.New()
	list := &gen.DunningRecipientPage{NextPageToken: gen.NewOptString("a2"), Items: []gen.DunningRecipient{
		recipientOfStub(id, customer, "BP1", "ap@northwind.example"), elsewhere}}
	st := collectionStub(collectionPerms...)
	st.routes["GET /v1/dunning-recipients"] = answerOf(t, list)
	_, b, _ := stubStack(t, st)
	p := b.get("/dunning-recipients?legal_entity_id=" + collectionCompany.String() + "&page=a1&done=added").page(t)
	holds(t, "the addresses", p.mainText(), "Dunning e-mail addresses", "The address is added.", "Add an address", "BP1 Acme GmbH ap@northwind.example",
		"BP2 "+elsewhere.LegalEntityID.String()+" pay@southwind.example", "Change")
	for k, v := range map[string]string{"legal_entity_id": collectionCompany.String(), "page_token": "a1"} {
		if !asked(st, k, v) {
			t.Errorf("the list's filter %s=%s: not asked of the API", k, v)
		}
	}
	if more := nextPageOf(p, 0); !strings.Contains(more, "page=a2") || strings.Contains(more, "done=") {
		t.Errorf("next page: got %q, want the next page without what was done", more)
	}
	links := hrefs(p.all("a", ""))
	if !containsPrefix(links, "/dunning-recipients/"+id.String()+"/change?customer_id="+customer.String()+"&legal_entity_id="+collectionCompany.String()) ||
		!containsPrefix(links, "/dunning-recipients/new?legal_entity_id="+collectionCompany.String()) {
		t.Errorf("the addresses' links: got %v, want an address's change and the new one's form", links)
	}
	status(t, "a company that is no id", b.get("/dunning-recipients?legal_entity_id=x"), http.StatusBadRequest)
	st.routes["GET /v1/dunning-recipients"] = answer(403, problemJSON(403, "auth.forbidden"))
	refused := b.get("/dunning-recipients")
	status(t, "the list refused", refused, http.StatusForbidden)
	holds(t, "the list refused", refused.page(t).mainText(), "The addresses could not be listed")

	reading := collectionStub(permReadDunning)
	reading.routes["GET /v1/dunning-recipients"] = answerOf(t, list)
	_, reader, readerToken := stubStack(t, reading)
	r := reader.get("/dunning-recipients").page(t)
	if strings.Contains(r.mainText(), "Add an address") || strings.Contains(strings.Join(hrefs(r.all("a", "")), " "), "/change") {
		t.Error("a reader: offered to add or change an address")
	}
	// Last: the API's 401 ends the person's session.
	st.routes["GET /v1/dunning-recipients"] = answer(401, problemJSON(401, "auth.unauthenticated"))
	status(t, "the list of a person the API no longer knows", b.get("/dunning-recipients"), http.StatusSeeOther)
	for what, got := range map[string]response{
		"a reader's new form": reader.get("/dunning-recipients/new"),
		"a reader's change":   reader.get("/dunning-recipients/" + id.String() + "/change?legal_entity_id=" + collectionCompany.String() + "&customer_id=" + customer.String()),
		"a reader's add": reader.do(http.MethodPost, "/dunning-recipients/new", url.Values{"csrf_token": {readerToken},
			"idempotency_key": {uuid.NewString()}}),
		"a reader's save": reader.do(http.MethodPost, "/dunning-recipients/"+uuid.NewString()+"/change", url.Values{"csrf_token": {readerToken},
			"idempotency_key": {uuid.NewString()}, "if_match": {`"2"`}}),
	} {
		status(t, what, got, http.StatusForbidden)
		holds(t, what, got.page(t).mainText(), "You may not add or change dunning e-mail addresses")
	}
}

// TestDunningRecipientNewStubbed: the new address's form filled with what
// its address names; an add checked before the API (nothing typed, an
// address too short, a customer not known), refused by the API on the
// field it names with what was typed kept, and done to the company's
// list; an add without its key.
func TestDunningRecipientNewStubbed(t *testing.T) {
	t.Parallel()
	customer := uuid.New()
	st := collectionStub(collectionPerms...)
	created := &bodies{}
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(customer, "BP1", "Northwind")+`]}`)
	st.routes["POST /v1/dunning-recipients"] = created.answering(answer(422, fieldProblemJSON(422, "collections.invalid_email", "email")))
	_, b, token := stubStack(t, st)
	f := b.get("/dunning-recipients/new?customer=BP1&legal_entity_id=" + collectionCompany.String()).page(t).form("/dunning-recipients/new")
	if field(f, "customer") != "BP1" || field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
		t.Errorf("the new address's form: customer %q, want the one its address names, a key and the CSRF token", field(f, "customer"))
	}
	add := func(company, typed, email string) response {
		return b.do(http.MethodPost, "/dunning-recipients/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
			"legal_entity_id": {company}, "customer": {typed}, "email": {email}})
	}
	blank := add("", "", "")
	status(t, "nothing typed", blank, http.StatusUnprocessableEntity)
	holds(t, "nothing typed", blank.page(t).mainText(), "Check the fields marked", "Choose the company", "Enter the e-mail address.")
	short := add(collectionCompany.String(), "BP1", "a@")
	status(t, "an address too short", short, http.StatusUnprocessableEntity)
	holds(t, "an address too short", short.page(t).mainText(), "An address has 3 to 254 characters.")
	if created.last() != "" {
		t.Error("an add that is not valid: sent to the API")
	}
	refused := add(collectionCompany.String(), "BP1", "Accounts <ap@northwind.example>")
	status(t, "an address that is none", refused, http.StatusUnprocessableEntity)
	rp := refused.page(t)
	holds(t, "an address that is none", rp.mainText(), "The address was not saved", "This is not an e-mail address alone.")
	if rf := rp.form("/dunning-recipients/new"); field(rf, "email") != "Accounts <ap@northwind.example>" || field(rf, "customer") != "BP1" {
		t.Errorf("what was typed: got %q for %q, want it kept", field(rf, "email"), field(rf, "customer"))
	}
	if got := created.last(); !strings.Contains(got, customer.String()) || !strings.Contains(got, collectionCompany.String()) {
		t.Errorf("the add: sent %s, want the company and the customer looked up", got)
	}
	st.routes["POST /v1/dunning-recipients"] = answer(http.StatusCreated, mustJSON(t, ptr(recipientOfStub(uuid.New(), customer, "BP1", "ap@northwind.example"))))
	done := add(collectionCompany.String(), "BP1", "ap@northwind.example")
	if want := "/dunning-recipients?done=added&legal_entity_id=" + collectionCompany.String(); done.status != http.StatusSeeOther || done.location() != want {
		t.Errorf("added: got %d to %q, want %q", done.status, done.location(), want)
	}
	status(t, "an add without its key", b.do(http.MethodPost, "/dunning-recipients/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	unknown := add(collectionCompany.String(), "BP9", "ap@northwind.example")
	status(t, "a customer not known", unknown, http.StatusUnprocessableEntity)
	holds(t, "a customer not known", unknown.page(t).mainText(), "No customer has this number or a name that begins so.")
	// Last: the API's 401 ends the person's session.
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(customer, "BP1", "Northwind")+`]}`)
	st.routes["POST /v1/dunning-recipients"] = answer(401, problemJSON(401, "auth.unauthenticated"))
	status(t, "an add of a person the API no longer knows", add(collectionCompany.String(), "BP1", "ap@northwind.example"), http.StatusSeeOther)
}

// TestDunningRecipientChangeStubbed: an address's change read by its
// company and customer, at the version the list gave; a save checked
// before the API, refused at a version that moved with what was typed
// kept, and done to the company's list; an address that is not the one
// posted to, a customer without one, ids that are none, the read refused.
func TestDunningRecipientChangeStubbed(t *testing.T) {
	t.Parallel()
	id, customer := uuid.New(), uuid.New()
	st := collectionStub(collectionPerms...)
	saved := &bodies{}
	st.routes["GET /v1/dunning-recipients"] = answerOf(t, &gen.DunningRecipientPage{Items: []gen.DunningRecipient{
		recipientOfStub(id, customer, "BP1", "ap@northwind.example")}})
	st.routes["PATCH /v1/dunning-recipients/"+id.String()] = saved.answering(answer(412, problemJSON(412, "request.version_mismatch")))
	_, b, token := stubStack(t, st)
	save := "/dunning-recipients/" + id.String() + "/change"
	named := "?legal_entity_id=" + collectionCompany.String() + "&customer_id=" + customer.String()
	open := save + named
	p := b.get(open).page(t)
	holds(t, "the change", p.mainText(), "Change a dunning e-mail address", "BP1", "Acme GmbH", "Save the address")
	f := p.form(save)
	if field(f, "if_match") != `"2"` || field(f, "email") != "ap@northwind.example" || field(f, "legal_entity_id") != collectionCompany.String() ||
		field(f, "customer_id") != customer.String() || field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
		t.Errorf("the change's form: If-Match %q, address %q, want the list's version, the address, its company, customer, key and CSRF token",
			field(f, "if_match"), field(f, "email"))
	}
	if !asked(st, "customer_id", customer.String()) || !asked(st, "legal_entity_id", collectionCompany.String()) {
		t.Error("the address: not read by its company and customer")
	}
	post := func(to, email string) response {
		return b.do(http.MethodPost, to, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"2"`},
			"legal_entity_id": {collectionCompany.String()}, "customer_id": {customer.String()}, "email": {email}})
	}
	blank := post(save, " ")
	status(t, "no address", blank, http.StatusUnprocessableEntity)
	holds(t, "no address", blank.page(t).mainText(), "Enter the e-mail address.")
	if saved.last() != "" {
		t.Error("a save without an address: sent to the API")
	}
	stale := post(save, "billing@northwind.example")
	status(t, "a version that moved", stale, http.StatusPreconditionFailed)
	sp := stale.page(t)
	holds(t, "a version that moved", sp.mainText(), "The address was not saved", "The address changed since this form was opened.")
	if got := field(sp.form(save), "email"); got != "billing@northwind.example" {
		t.Errorf("the address typed: got %q, want it kept", got)
	}
	if !strings.Contains(saved.last(), `"email":"billing@northwind.example"`) {
		t.Errorf("the save: sent %s", saved.last())
	}
	st.routes["PATCH /v1/dunning-recipients/"+id.String()] = taggedOf(t, `"3"`, ptr(recipientOfStub(id, customer, "BP1", "billing@northwind.example")))
	done := post(save, "billing@northwind.example")
	if want := "/dunning-recipients?done=changed&legal_entity_id=" + collectionCompany.String(); done.status != http.StatusSeeOther || done.location() != want {
		t.Errorf("changed: got %d to %q, want %q", done.status, done.location(), want)
	}
	status(t, "another address's path", post("/dunning-recipients/"+uuid.NewString()+"/change", "billing@northwind.example"), http.StatusNotFound)
	status(t, "a save on no id", post("/dunning-recipients/x/change", "billing@northwind.example"), http.StatusNotFound)
	status(t, "a save without its fields", b.do(http.MethodPost, save, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "a save that names no address", b.do(http.MethodPost, save, url.Values{"csrf_token": {token}, "if_match": {`"2"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusNotFound)
	status(t, "a change of no customer", b.get(save+"?legal_entity_id="+collectionCompany.String()), http.StatusNotFound)
	status(t, "a change of ids that are none", b.get(save+"?legal_entity_id=x&customer_id=y"), http.StatusNotFound)
	status(t, "another address's change", b.get("/dunning-recipients/"+uuid.NewString()+"/change"+named), http.StatusNotFound)
	status(t, "a change of no id", b.get("/dunning-recipients/x/change"+named), http.StatusNotFound)
	// The API's 401 ends the person's session: a browser of its own.
	_, gone, goneToken := stubStack(t, st)
	st.routes["PATCH /v1/dunning-recipients/"+id.String()] = answer(401, problemJSON(401, "auth.unauthenticated"))
	status(t, "a save of a person the API no longer knows", gone.do(http.MethodPost, save, url.Values{"csrf_token": {goneToken},
		"idempotency_key": {uuid.NewString()}, "if_match": {`"2"`}, "legal_entity_id": {collectionCompany.String()},
		"customer_id": {customer.String()}, "email": {"billing@northwind.example"}}), http.StatusSeeOther)
	st.routes["GET /v1/dunning-recipients"] = answerOf(t, &gen.DunningRecipientPage{Items: []gen.DunningRecipient{}})
	status(t, "a customer without an address", b.get(open), http.StatusNotFound)
	st.routes["GET /v1/dunning-recipients"] = answer(403, problemJSON(403, "auth.forbidden"))
	status(t, "the address's read refused", b.get(open), http.StatusForbidden)
}

// TestDunningMailWithoutThePerson: the person cannot be read on any of
// the letters', e-mails' and addresses' pages and forms, which say so and
// read nothing more.
func TestDunningMailWithoutThePerson(t *testing.T) {
	t.Parallel()
	id := uuid.New().String()
	st := collectionStub(collectionPerms...)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	_, b, token := stubStack(t, st)
	for _, page := range []string{"/dunning/" + id + "/notices/" + id + "/letter", "/dunning/" + id + "/emails", "/dunning-recipients",
		"/dunning-recipients/new", "/dunning-recipients/" + id + "/change?legal_entity_id=" + id + "&customer_id=" + id} {
		status(t, page, b.get(page), http.StatusServiceUnavailable)
	}
	for _, form := range []string{"/dunning/" + id + "/send", "/dunning-recipients/new", "/dunning-recipients/" + id + "/change"} {
		got := b.do(http.MethodPost, form, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()}})
		status(t, form, got, http.StatusServiceUnavailable)
	}
}
