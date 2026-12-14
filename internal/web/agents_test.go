package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// agentAdminStack is the workspace in front of a configured tenant whose
// approver reads the agents' sessions and manages the AI policy: the
// tenant's agent has worked in a session, called one tool and recommended
// releasing a supplier invoice's hold. It answers the session's id.
func agentAdminStack(t *testing.T) (*stack, string) {
	t.Helper()
	// The platform's default routes name claude-opus-5-5, which a policy
	// may keep only while it has a price: platform reference data, as the
	// agents' own tests record it.
	pgtest.Exec(t, `INSERT INTO ref.model_price (model, effective_from, currency, input, output, cache_write, cache_read, recorded_by)
		VALUES ('claude-opus-5-5', '2026-01-01', 'USD', 400000000, 2000000000, 500000000, 20000000, 'test') ON CONFLICT DO NOTHING`)
	var session string
	perms := []string{permReadRecommendations, "agents.session.record", permAgentAdminPolicyRead, permAgentAdminPolicyManage}
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		agent := f.As(f.Tenant.Agent)
		v, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Review the AP exceptions", "model": "erp-default"}`, "")
		session = apitest.String(t, v, "id")
		agent.Must(201, "POST", "/v1/agent-sessions/"+session+"/tool-calls", `{"tool": "getSupplierInvoice", "input": {"id": "i1"},
			"result_summary": "200 OK"}`, "")
		agent.Must(201, "POST", "/v1/recommendations", fmt.Sprintf(`{"session_id": %q, "object_type": "supplier_invoice", "object_id": %q,
			"kind": "release_hold", "content": "Release the hold: the price list says so."}`, session, uuid.NewString()), "")
	}})
	return s, session
}

// TestAgentAdmin: against the real API, the sessions' list shows the
// agent's session, whose page shows its tool call and recommendation; the
// recommendations' list leads to it; the AI policy's page shows the
// defaults; its form, sent to withhold documents from models and set a
// cap, changes it once though sent twice (sent again, it differs from the
// policy no more and nothing is sent), and sent to let documents through again
// asks for the confirmation before it is sent. Each route calls only what
// its inventory lists.
func TestAgentAdmin(t *testing.T) {
	t.Parallel()
	s, session := agentAdminStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, route, r, http.StatusOK)
		inventoried(t, route, rec.take())
		p := r.page(t)
		holds(t, route, p.mainText(), wants...)
		return p
	}
	post := func(v url.Values, want int) response {
		t.Helper()
		r := b.do(http.MethodPost, "/ai-policy/edit", v)
		status(t, "POST /ai-policy/edit", r, want)
		inventoried(t, "POST /ai-policy/edit", rec.take())
		return r
	}
	get("GET /agent-sessions", "/agent-sessions", "Review the AP exceptions", "Running")
	get("GET /agent-sessions/{id}", "/agent-sessions/"+session, "getSupplierInvoice", "200 OK", "Release the hold")
	list := get("GET /recommendations", "/recommendations", "Release the hold", "Supplier invoice")
	at := strings.Index(list.raw, `href="/recommendations/`)
	if at < 0 {
		t.Fatalf("the recommendations: got none linked in %s", list.mainText())
	}
	get("GET /recommendations/{id}", strings.SplitN(list.raw[at+len(`href="`):], `"`, 2)[0], "Release the hold: the price list says so.")
	get("GET /ai-policy", "/ai-policy", "AI on", "Never: the defaults")
	v := agentAdminValues(formTo(get("GET /ai-policy/edit", "/ai-policy/edit"), "/ai-policy/edit"))
	v.Del("documents_to_models")
	v.Set("monthly_cap", "500.00")
	r := post(v, http.StatusSeeOther)
	// Sent again, the form differs from the policy no more: nothing is
	// sent, and the policy stays changed once.
	holds(t, "resubmit", post(v, http.StatusUnprocessableEntity).page(t).mainText(), "Nothing was changed")
	p := get("GET /ai-policy", r.location(), "The AI policy was changed.", "500.00")
	if !strings.Contains(p.raw, ">2<") {
		t.Errorf("resubmit: got %s, want the policy at version 2 (changed once)", p.mainText())
	}
	v = agentAdminValues(formTo(get("GET /ai-policy/edit", "/ai-policy/edit"), "/ai-policy/edit"))
	v.Set("documents_to_models", "true")
	widened := post(v, http.StatusUnprocessableEntity).page(t)
	holds(t, "unconfirmed", widened.mainText(), "Documents (PDFs and images) will go to models.")
	v = agentAdminValues(formTo(widened, "/ai-policy/edit"))
	v.Set("confirm_widening", "true")
	post(v, http.StatusSeeOther)
}
