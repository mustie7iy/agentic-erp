package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
)

// resends is how often a resend test sends the same form again. Go walks
// a map from a random place, so eight sends of a free-form object reach
// the API in more than one member order all but surely: a comparison of
// the raw bytes refused them (each resend test failed so before the API
// compared a JSON body canonically, review:batch123).
const resends = 8

// TestConnectors: against the real API, an administrator who may manage
// connectors creates an SAP OData connector naming its credentials by a
// vault reference under the tenant's namespace, lands on its page, and
// the same form sent again with its key, its settings in whatever order,
// is answered as the first was and creates no second one; a second
// of the same name is refused in the form's words; they rename it,
// disable it for a reason and enable it again; the warehouse messages
// list, empty, opens. Each route calls only what its inventory lists.
func TestConnectors(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: []string{permReadConnectors, permConnManage}, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	status(t, "the list", b.get("/connectors"), http.StatusOK)
	inventoried(t, "GET /connectors", rec.take())

	create := func(name string) response {
		f := formTo(b.get("/connectors/new?kind=sap_odata").page(t), "/connectors/new")
		inventoried(t, "GET /connectors/new", rec.take())
		v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "kind": {"sap_odata"},
			"name": {name}, "vault_ref": {vaulttest.TenantRef(s.ten.ID, "sap")}, "set_base_url": {"https://s4.example.com"},
			"set_client": {"100"}, "set_page_size": {"500"}, "set_system": {"S4_PRD"}}
		r := b.do(http.MethodPost, "/connectors/new", v)
		inventoried(t, "POST /connectors/new", rec.take())
		// The settings' map reaches the API in no fixed order, which
		// compares a JSON body's members in any order: each time the
		// same form is sent again, its first answer is replayed.
		for i := 0; r.status == http.StatusSeeOther && i < resends; i++ {
			again := b.do(http.MethodPost, "/connectors/new", v)
			rec.take()
			if again.status != http.StatusSeeOther || again.location() != r.location() {
				t.Errorf("sent again (%d): got %d %q, want the first connector's %q", i+1, again.status, again.location(), r.location())
			}
		}
		return r
	}
	created := create("S4")
	status(t, "created", created, http.StatusSeeOther)
	page, _, _ := strings.Cut(created.location(), "?")
	holds(t, "created", b.get(created.location()).page(t).mainText(), "The connector is created and active.", "SAP (OData)", "S4_PRD", "500",
		vaulttest.TenantRef(s.ten.ID, "sap"))
	inventoried(t, "GET /connectors/{id}", rec.take())
	if n := len(b.get("/connectors").page(t).rows()); n != 1 {
		t.Errorf("sent again: got %d connectors, want one", n)
	}
	rec.take()
	twice := create("S4")
	status(t, "the same name", twice, http.StatusConflict)
	holds(t, "the same name", twice.page(t).mainText(), "The connector was not created", "Another connector has this name")

	send := func(path, verb string, v url.Values) response {
		f := formTo(b.get(path).page(t), page+"/"+verb)
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
			v.Set(name, field(f, name))
		}
		rec.take()
		r := b.do(http.MethodPost, page+"/"+verb, v)
		inventoried(t, "POST /connectors/{id}/"+verb, rec.take())
		return r
	}
	edit := url.Values{"name": {"S4 PRD"}, "vault_ref": {vaulttest.TenantRef(s.ten.ID, "sap")}, "set_base_url": {"https://s4.example.com"}}
	f := formTo(b.get(page+"/edit").page(t), page+"/edit")
	inventoried(t, "GET /connectors/{id}/edit", rec.take())
	holds(t, "the form", field(f, "set_client"), "100")
	renamed := send(page+"/edit", "edit", edit)
	status(t, "renamed", renamed, http.StatusSeeOther)
	holds(t, "renamed", b.get(renamed.location()).page(t).mainText(), "The connector is changed.", "S4 PRD")
	disabled := send(page, "disable", url.Values{"comment": {"Vendor change"}})
	status(t, "disabled", disabled, http.StatusSeeOther)
	holds(t, "disabled", b.get(disabled.location()).page(t).mainText(), "The connector is disabled.", "Disabled")
	enabled := send(page, "enable", url.Values{})
	status(t, "enabled", enabled, http.StatusSeeOther)
	holds(t, "enabled", b.get(enabled.location()).page(t).mainText(), "The connector is enabled.", "Active")
	rec.take()

	messages := b.get("/integration-messages?connector=" + strings.TrimPrefix(page, "/connectors/"))
	status(t, "the messages", messages, http.StatusOK)
	inventoried(t, "GET /integration-messages", rec.take())
	holds(t, "the messages", messages.page(t).mainText(), "No message")
}
