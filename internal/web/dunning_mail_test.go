package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestDunningMailJob is the collector's job with a confirmed run's
// letters in the workspace, against the API: Southwind's dunning address
// added from the form the addresses' list leads to, refused first for an
// address that is none with what was typed kept, then changed at the
// version the list gave; the notice read as its letter; the run's send
// refused while the tenant has no mail server, said on the run's page;
// and the run's e-mails, Southwind's notice with nothing queued. Each
// page calls only the operations its inventory lists. A person who may
// only read is offered no send and no form.
func TestDunningMailJob(t *testing.T) {
	t.Parallel()
	s, d := collectionStack(t)
	b := s.as(d.collector)
	company := d.f.DE.String()
	// The run is started and confirmed in the workspace, as TestCollectionsJob
	// does: the fixture no longer signs its people in once the stack is built.
	lf := b.get("/dunning?legal_entity_id=" + company).page(t).form("/dunning/new")
	started := b.do(http.MethodPost, "/dunning/new", url.Values{"csrf_token": {field(lf, "csrf_token")}, "idempotency_key": {field(lf, "idempotency_key")},
		"legal_entity_id": {company}, "key_date": {"2026-06-30"}})
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=started") {
		t.Fatalf("started: got %d to %q, want the run's page: %s", started.status, started.location(), started.body)
	}
	path := strings.TrimSuffix(started.location(), "?done=started")
	kf := b.get(path).page(t).form(path + "/confirm")
	if confirmed := b.do(http.MethodPost, path+"/confirm", url.Values{"csrf_token": {field(kf, "csrf_token")}, "if_match": {field(kf, "if_match")},
		"idempotency_key": {field(kf, "idempotency_key")}}); confirmed.status != http.StatusSeeOther {
		t.Fatalf("confirmed: got %d: %s", confirmed.status, confirmed.body)
	}
	rec := recordCalls(t, s)

	list := b.get("/dunning-recipients?legal_entity_id=" + company)
	status(t, "the addresses", list, http.StatusOK)
	inventoried(t, "GET /dunning-recipients", rec.take())
	holds(t, "the addresses", list.page(t).mainText(), "Dunning e-mail addresses", "No dunning e-mail addresses", "Add an address")
	nf := b.get("/dunning-recipients/new?legal_entity_id=" + company).page(t).form("/dunning-recipients/new")
	inventoried(t, "GET /dunning-recipients/new", rec.take())
	if field(nf, "idempotency_key") == "" {
		t.Error("the new address's form: got no idempotency key")
	}
	add := func(email string) response {
		return b.do(http.MethodPost, "/dunning-recipients/new", url.Values{"csrf_token": {field(nf, "csrf_token")},
			"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company}, "customer": {"BP70000001"}, "email": {email}})
	}
	none := add("Accounts <ap@southwind.example>")
	inventoried(t, "POST /dunning-recipients/new", rec.take())
	status(t, "an address that is none", none, http.StatusUnprocessableEntity)
	np := none.page(t)
	holds(t, "an address that is none", np.mainText(), "The address was not saved", "This is not an e-mail address alone.")
	if got := field(np.form("/dunning-recipients/new"), "email"); got != "Accounts <ap@southwind.example>" {
		t.Errorf("the address typed: got %q, want it kept", got)
	}
	added := add("ap@southwind.example")
	if want := "/dunning-recipients?done=added&legal_entity_id=" + company; added.status != http.StatusSeeOther || added.location() != want {
		t.Fatalf("added: got %d to %q, want %q: %s", added.status, added.location(), want, added.body)
	}
	al := b.get(added.location()).page(t)
	holds(t, "the address added", al.mainText(), "The address is added.", "BP70000001", "ap@southwind.example")
	change := ""
	for _, h := range hrefs(al.all("a", "")) {
		if strings.Contains(h, "/change?") {
			change = h
		}
	}
	if !strings.Contains(change, "customer_id="+d.customer.String()) {
		t.Fatalf("the address added: got %q for its change, want the way to it", change)
	}
	rec.take()
	cp := b.get(change).page(t)
	inventoried(t, "GET /dunning-recipients/{id}/change", rec.take())
	cf := cp.all("form", "")[0]
	for _, f := range cp.all("form", "") {
		if field(f, "if_match") != "" {
			cf = f
		}
	}
	if field(cf, "if_match") != `"1"` || field(cf, "email") != "ap@southwind.example" {
		t.Fatalf("the change's form: If-Match %q and address %q, want the address at its version", field(cf, "if_match"), field(cf, "email"))
	}
	save := attrOf(cf, "action")
	changed := b.do(http.MethodPost, save, url.Values{"csrf_token": {field(cf, "csrf_token")}, "if_match": {field(cf, "if_match")},
		"idempotency_key": {field(cf, "idempotency_key")}, "legal_entity_id": {field(cf, "legal_entity_id")}, "customer_id": {field(cf, "customer_id")},
		"email": {"billing@southwind.example"}})
	inventoried(t, "POST /dunning-recipients/{id}/change", rec.take())
	if want := "/dunning-recipients?done=changed&legal_entity_id=" + company; changed.status != http.StatusSeeOther || changed.location() != want {
		t.Fatalf("changed: got %d to %q, want %q: %s", changed.status, changed.location(), want, changed.body)
	}
	holds(t, "the address changed", b.get(changed.location()).page(t).mainText(), "The address is changed.", "billing@southwind.example")
	again := b.do(http.MethodPost, save, url.Values{"csrf_token": {field(cf, "csrf_token")}, "if_match": {field(cf, "if_match")},
		"idempotency_key": {uuid.NewString()}, "legal_entity_id": {field(cf, "legal_entity_id")}, "customer_id": {field(cf, "customer_id")},
		"email": {"other@southwind.example"}})
	status(t, "a change at the version before", again, http.StatusPreconditionFailed)
	holds(t, "a change at the version before", again.page(t).mainText(), "The address changed since this form was opened.")

	rec.take()
	rp := b.get(path).page(t)
	letter := ""
	for _, h := range hrefs(rp.all("a", "")) {
		if strings.HasSuffix(h, "/letter") {
			letter = h
		}
	}
	if letter == "" {
		t.Fatalf("the confirmed run: got no way to a notice's letter: %s", rp.mainText())
	}
	rec.take()
	lp := b.get(letter)
	status(t, "the letter", lp, http.StatusOK)
	inventoried(t, "GET /dunning/{id}/notices/{notice}/letter", rec.take())
	holds(t, "the letter", lp.page(t).mainText(), "Dunning letter", "BP70000001", "The product's English letter", "Southwind", "100.00")
	sf := rp.form(path + "/send")
	sent := b.do(http.MethodPost, path+"/send", url.Values{"csrf_token": {field(sf, "csrf_token")}, "if_match": {field(sf, "if_match")},
		"idempotency_key": {field(sf, "idempotency_key")}})
	inventoried(t, "POST /dunning/{id}/send", rec.take())
	status(t, "a send without a mail server", sent, http.StatusConflict)
	holds(t, "a send without a mail server", sent.page(t).mainText(), "The e-mails were not sent", "no active e-mail connector", "Send the e-mails")
	rec.take()
	mails := b.get(path + "/emails")
	status(t, "the e-mails", mails, http.StatusOK)
	inventoried(t, "GET /dunning/{id}/emails", rec.take())
	holds(t, "the e-mails", mails.page(t).mainText(), "Dunning e-mails", "2000")
	holds(t, "French", b.get("/dunning-recipients", "Accept-Language", "fr-CA").page(t).mainText(), "Adresses de courriel de relance",
		"billing@southwind.example")

	v := s.as(d.viewer)
	vp := v.get(path).page(t)
	if strings.Contains(vp.mainText(), "Send the e-mails") || !strings.Contains(vp.mainText(), "The run's e-mails") {
		t.Error("a reader's run: offers the send, or not the run's e-mails")
	}
	vl := v.get("/dunning-recipients").page(t)
	holds(t, "a reader's addresses", vl.mainText(), "billing@southwind.example")
	if strings.Contains(vl.mainText(), "Add an address") {
		t.Error("a reader's addresses: offers to add one")
	}
	status(t, "a reader's new form", v.get("/dunning-recipients/new"), http.StatusForbidden)
	status(t, "an outsider's addresses", s.as(d.outsider).get("/dunning-recipients"), http.StatusForbidden)
}
