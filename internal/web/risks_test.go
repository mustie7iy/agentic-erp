package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// riskStack is the workspace in front of a configured tenant whose person
// may write risks, read the control library and read access, with
// control PAY-01 in the library; control is its id.
func riskStack(t *testing.T) (s *stack, control string) {
	t.Helper()
	s = newStack(t, stackOptions{permissions: []string{"grc.risk.read", "grc.risk.write", "grc.control.read", "grc.control.write",
		"identity.access.read"}, seed: func(f fixture.Env) {
		c, _ := f.Must(201, "POST", "/v1/controls", fmt.Sprintf(`{"code": "PAY-01", "objective": "A payment run is released by another person.",
			"process": "Payments", "owner_id": %q, "frequency": "continuous", "nature": "automated"}`, f.Tenant.Human.ID), "")
		control = fmt.Sprint(c["id"])
	}})
	return s, control
}

// TestRisks: against the real API, the register is empty; a risk is
// recorded with control PAY-01 and its form sent again with the same key
// replays it rather than recording a second; it is rated after its
// controls, and a residual rating above the inherent one is refused in
// the page's words; its title is changed and its control removed; it is
// closed with a reason, and then offers no decision and is listed among
// the closed. Each route calls only what its inventory lists.
func TestRisks(t *testing.T) {
	t.Parallel()
	s, control := riskStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get("/risks")
	status(t, "the register", list, http.StatusOK)
	inventoried(t, "GET /risks", rec.take())
	holds(t, "the register", list.page(t).mainText(), "No risk matches")

	form := formTo(b.get("/risks/new").page(t), "/risks/new")
	inventoried(t, "GET /risks/new", rec.take())
	create := url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")}, "title": {"Duplicate payments"},
		"category": {"Payments"}, "owner_id": {s.person.ID.String()}, "likelihood": {"3"}, "impact": {"4"}, "control_" + control: {"true"}}
	created := b.do(http.MethodPost, "/risks/new", create)
	status(t, "recorded", created, http.StatusSeeOther)
	inventoried(t, "POST /risks/new", rec.take())
	again := b.do(http.MethodPost, "/risks/new", create)
	status(t, "sent again", again, http.StatusSeeOther)
	if again.location() != created.location() {
		t.Errorf("sent again: got %q, want the first replayed at %q", again.location(), created.location())
	}
	if n := strings.Count(b.get("/risks").page(t).mainText(), "Duplicate payments"); n != 1 {
		t.Errorf("sent again: got %d risks Duplicate payments, want 1", n)
	}
	rec.take()

	risk := strings.TrimSuffix(created.location(), "?done=created")
	page := b.get(created.location())
	inventoried(t, "GET /risks/{id}", rec.take())
	holds(t, "the risk", page.page(t).mainText(), "The risk is recorded, open.", "12 (3 × 4)", "PAY-01")
	// send posts the form to path that from's page holds.
	send := func(from, path string, v url.Values) response {
		f := formTo(b.get(from).page(t), path)
		rec.take()
		for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
			if got := field(f, name); got != "" {
				v.Set(name, got)
			}
		}
		return b.do(http.MethodPost, path, v)
	}
	rated := send(risk, risk+"/rate", url.Values{"kind": {"residual"}, "likelihood": {"1"}, "impact": {"4"}})
	status(t, "rated", rated, http.StatusSeeOther)
	inventoried(t, "POST /risks/{id}/rate", rec.take())
	holds(t, "rated", b.get(rated.location()).page(t).mainText(), "The rating is recorded.", "4 (1 × 4)")
	rec.take()
	above := send(risk, risk+"/rate", url.Values{"kind": {"residual"}, "likelihood": {"5"}, "impact": {"5"}})
	status(t, "above", above, http.StatusUnprocessableEntity)
	holds(t, "above", above.page(t).mainText(), "The risk was not changed", "never raise it")
	rec.take()

	b.get(risk + "/edit")
	inventoried(t, "GET /risks/{id}/edit", rec.take())
	changed := send(risk+"/edit", risk+"/edit", url.Values{"title": {"Duplicate supplier payments"}, "category": {"Payments"},
		"owner_id": {s.person.ID.String()}})
	status(t, "changed", changed, http.StatusSeeOther)
	inventoried(t, "POST /risks/{id}/edit", rec.take())
	holds(t, "changed", b.get(changed.location()).page(t).mainText(), "The risk is changed.", "Duplicate supplier payments",
		"No control mitigates this risk.")
	rec.take()
	closed := send(risk, risk+"/close", url.Values{"comment": {"Suppliers are checked for duplicates when they are created."}})
	status(t, "closed", closed, http.StatusSeeOther)
	inventoried(t, "POST /risks/{id}/close", rec.take())
	p := b.get(closed.location()).page(t)
	holds(t, "closed", p.mainText(), "The risk is closed.", "Suppliers are checked for duplicates")
	if strings.Contains(p.raw, `action="`+risk+`/`) {
		t.Error("closed: got a decision, want none")
	}
	holds(t, "the closed", b.get("/risks?status=closed").page(t).mainText(), "Duplicate supplier payments", "Closed")
}
