package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// agentAdminComponents are the lane agents's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func agentAdminComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"AgentSessions":               AgentSessions(signedIn(), agentAdminSessionsOf(true)),
		"agentadmin sessions plain":   agentAdminSessionsPage(agentAdminSessionsOf(false)),
		"agentadmin sessions refused": agentAdminSessionsPage(AgentAdminSessionList{Refusal: &r}),
		"agentadmin sessions invalid": agentAdminSessionsPage(AgentAdminSessionList{Invalid: true, Agent: "x"}),
		"AgentSessionDocument":        AgentSessionDocument(signedIn(), agentAdminSessionOf(true)),
		"agentadmin session refused":  agentAdminSessionPage(AgentAdminSessionPage{Status: "x", CallsRefusal: &r, RecsRefusal: &r}),
		"Recommendations":             Recommendations(signedIn(), agentAdminRecsOf(true)),
		"agentadmin recs refused":     agentAdminRecsPage(AgentAdminRecList{Refusal: &r}),
		"agentadmin recs invalid":     agentAdminRecsPage(AgentAdminRecList{Invalid: true}),
		"RecommendationDocument":      RecommendationDocument(signedIn(), agentAdminRecOf(true)),
		"agentadmin rec plain":        agentAdminRecPage(agentAdminRecOf(false)),
		"AIPolicy":                    AIPolicy(signedIn(), agentAdminPolicyOf(true)),
		"agentadmin policy defaults":  agentAdminPolicyPage(agentAdminPolicyOf(false)),
		"agentadmin policy off":       agentAdminPolicyPage(AgentAdminPolicyPage{Enabled: false, MonthInvalid: true, Month: "x"}),
		"agentadmin policy refused":   agentAdminPolicyPage(AgentAdminPolicyPage{Active: true, Enabled: true, UsageRefusal: &r}),
		"AIPolicyFormPage":            AIPolicyFormPage(signedIn(), agentAdminFormOf(true)),
		"agentadmin form plain":       agentAdminPolicyFormPage(agentAdminFormOf(false)),
		"agentadmin form barred":      agentAdminPolicyFormPage(AgentAdminPolicyForm{Barred: true}),
		"agentadmin form refused":     agentAdminPolicyFormPage(AgentAdminPolicyForm{Refusal: &r}),
		"agentadmin form unchanged":   agentAdminPolicyFormPage(AgentAdminPolicyForm{Unchanged: true}),
	}
}

// agentAdminSessionsOf is the sessions' list filtered to an agent: one of
// each status, ended with its cost or running, and a next page; or one
// row of an agent the API does not name.
func agentAdminSessionsOf(full bool) AgentAdminSessionList {
	cost := Money{Amount: "1.25", Currency: AgentAdminUSD}
	row := AgentAdminSessionRow{Path: "/agent-sessions/1", Purpose: "ap_exceptions", Model: "claude-opus-5-5", Status: "running", InputTokens: 1200,
		OutputTokens: 300, Started: day}
	if !full {
		return AgentAdminSessionList{Rows: []AgentAdminSessionRow{row}}
	}
	rows := []AgentAdminSessionRow{row}
	for _, st := range []string{"completed", "failed", "refused", "paused"} {
		r := row
		r.Status, r.Agent, r.Cost, r.Ended = st, Name{Text: "AP agent", Agent: true}, &cost, &day
		rows = append(rows, r)
	}
	return AgentAdminSessionList{Tabs: []StatusTab{{Label: i18n.AgentAdminTabAll, Path: "/agent-sessions", Current: true}}, Agent: "a1",
		AgentName: Name{Text: "AP agent", Agent: true}, Rows: rows, More: "/agent-sessions?page=t"}
}

// agentAdminSessionOf is a session: ended, with its tool calls (one
// failed, one without a result) and a next page, its recommendations and
// its audit history; or running with none.
func agentAdminSessionOf(full bool) AgentAdminSessionPage {
	p := AgentAdminSessionPage{ID: "1", Purpose: "ap_exceptions", Model: "claude-opus-5-5", Status: "running", Started: day, Updated: day,
		RecsAll: "/recommendations?session_id=1"}
	if !full {
		return p
	}
	cost := Money{Amount: "0.42", Currency: AgentAdminUSD}
	p.Status, p.Agent, p.Cost, p.Ended, p.InputTokens, p.OutputTokens = "completed", Name{Text: "AP agent", Agent: true}, &cost, &day, 5000, 900
	p.AgentSessions, p.Audit, p.CallsMore = "/agent-sessions?agent_id=a1", "/audit?object_id=1", "/agent-sessions/1?calls=t"
	p.Calls = []AgentAdminToolCall{{Seq: 1, Tool: "getSupplierInvoice", Input: `{"id":"i1"}`, Result: "200", At: day},
		{Seq: 2, Tool: "createRecommendation", Input: `{}`, Failed: true, At: day}}
	p.Recs = agentAdminRecsOf(true).Rows
	return p
}

// agentAdminRecsOf is the recommendations' list: open, accepted and of an
// outcome the API adds later, of known and unknown kinds of object; or
// none.
func agentAdminRecsOf(full bool) AgentAdminRecList {
	if !full {
		return AgentAdminRecList{Outcome: "open"}
	}
	row := AgentAdminRecRow{Path: "/recommendations/r1", ObjectType: Label{Key: i18n.AgentAdminObjectInvoice, Raw: "supplier_invoice"},
		Kind: Label{Key: i18n.RecKindVariance, Raw: "approve_with_variance"}, Outcome: Label{Key: i18n.RecOpen}, Content: "Approve the variance.",
		Agent: Name{Text: "AP agent", Agent: true}, Created: day}
	accepted, later := row, row
	accepted.Outcome, accepted.ObjectType = Label{Key: i18n.RecAccepted, Raw: "accepted"}, Label{Raw: "asset"}
	later.Outcome, later.Agent = Label{Raw: "deferred"}, Name{}
	return AgentAdminRecList{Tabs: []StatusTab{{Label: i18n.RecOpen, Path: "/recommendations", Current: true}}, Outcome: "open",
		ObjectType: "supplier_invoice", Rows: []AgentAdminRecRow{row, accepted, later}, More: "/recommendations?page=t"}
}

// agentAdminRecOf is a recommendation: open, its object's page and the
// way to decide it; or decided on an object the workspace has no page
// for.
func agentAdminRecOf(open bool) AgentAdminRecPage {
	p := AgentAdminRecPage{ID: "r1", ObjectID: "o1", Session: "/agent-sessions/1", Content: "Approve the variance.\nThe new price list says so.",
		ObjectType: Label{Raw: "asset"}, Kind: Label{Raw: "other"}, Outcome: Label{Key: i18n.RecIgnored, Raw: "ignored"},
		Agent: Name{Text: "AP agent", Agent: true}, DecidedBy: Name{Text: "Ada Approver"}, Decided: true, Created: day, Updated: day}
	if open {
		p.ObjectType, p.Outcome, p.Decided = Label{Key: i18n.AgentAdminObjectInvoice, Raw: "supplier_invoice"}, Label{Key: i18n.RecOpen}, false
		p.Object, p.Decide, p.Audit = "/invoices/o1", "/invoices/o1", "/audit?object_id=r1"
	}
	return p
}

// agentAdminPolicyOf is the policy: on, capped, with a route of the
// tenant's, two models, changed once, with a month's usage of more
// principals than shown and the way to change it; or suspended by the
// operators, with the defaults and no usage.
func agentAdminPolicyOf(full bool) AgentAdminPolicyPage {
	p := AgentAdminPolicyPage{Enabled: true, Suspended: true, SuspendedReason: "Billing dispute", Version: 1,
		Routes: []AgentAdminRoute{{Alias: "erp-default", Model: "claude-opus-5-5"}}}
	if !full {
		return p
	}
	cap := Money{Amount: "500.00", Currency: AgentAdminUSD}
	p.Active, p.Suspended, p.Documents, p.Cap, p.Version, p.Updated = true, false, true, &cap, 3, &day
	p.UpdatedBy, p.Edit, p.Done, p.Month = Name{Text: "Ada Approver"}, AIPolicyEditPath, i18n.AgentAdminDoneChanged, "2026-11"
	p.Routes = append(p.Routes, AgentAdminRoute{Alias: "erp-fast", Model: "claude-haiku", Own: true})
	p.Models = []string{"claude-opus-5-5", "claude-haiku"}
	p.Usage = &AgentAdminUsage{Month: "2026-11", Calls: 1234, Cost: Money{Amount: "12.34", Currency: AgentAdminUSD}, Cap: &cap, More: 3,
		Rows: []AgentAdminUsageRow{{Who: Name{Text: "AP agent", Agent: true}, Calls: 1200, Input: 100000, Output: 20000, CacheWrite: 5, CacheRead: 7,
			Redactions: 2, Cost: Money{Amount: "12.00", Currency: AgentAdminUSD}}, {Calls: 34, Cost: Money{Amount: "0.34", Currency: AgentAdminUSD}}}}
	return p
}

// agentAdminFormOf is the form: widening and confirmed, with what is wrong
// and the platform's aliases; or as the policy is, without aliases.
func agentAdminFormOf(widening bool) AgentAdminPolicyForm {
	f := AgentAdminPolicyForm{CSRF: "c", Key: "k", ETag: `"3"`, Values: map[string]string{FieldAgentAdminEnabled: "true", FieldAgentAdminCap: "500.00",
		FieldAgentAdminRoutes: "erp-fast = claude-haiku", FieldAgentAdminModels: "claude-haiku"}}
	if !widening {
		return f
	}
	f.Aliases = []string{"erp-default", "erp-fast"}
	f.Values[FieldAgentAdminDocuments], f.Values[FieldAgentAdminConfirm] = "true", "true"
	f.Widens = []i18n.Key{i18n.AgentAdminWidensDocuments, i18n.AgentAdminWidensRoutes}
	f.Errors = map[string]FormSaid{FieldAgentAdminCap: {Key: i18n.AgentAdminCapInvalid}, FieldAgentAdminRoutes: {Code: "agents.invalid_policy"},
		FieldAgentAdminConfirm: {Key: i18n.AgentAdminConfirmNeeded}}
	return f
}

// TestAgentAdminForm: the policy's form posts what updateAiPolicy needs:
// the CSRF token first, the policy's ETag as If-Match, the form's own
// idempotency key and the fields; the confirmation only when the change
// widens, its button then the dangerous kind.
func TestAgentAdminForm(t *testing.T) {
	for name, tc := range map[string]struct {
		f      AgentAdminPolicyForm
		fields string
		danger bool
	}{
		"as it is": {agentAdminFormOf(false), "csrf_token if_match idempotency_key enabled documents_to_models monthly_cap routes allowed_models", false},
		"widening": {agentAdminFormOf(true), "csrf_token if_match idempotency_key enabled documents_to_models monthly_cap routes allowed_models " +
			"confirm_widening", true},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), agentAdminPolicyFormPage(tc.f)), "form")
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" || values[FieldIfMatch] != `"3"` {
				t.Errorf("hidden fields: got %v, want the token, the key and the ETag", values)
			}
			if got := strings.Contains(markup(t, agentAdminPolicyFormPage(tc.f)), "erp-btn--danger"); got != tc.danger {
				t.Errorf("danger button: got %v, want %v", got, tc.danger)
			}
		})
	}
}

// TestAgentAdminShows: each page shows the API's figures as it wrote them
// and leads where it should.
func TestAgentAdminShows(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"sessions": {agentAdminSessionsPage(agentAdminSessionsOf(true)), []string{"AP agent", "1,200", "1.25", "Refused", "paused",
			`href="/agent-sessions?page=t"`}},
		"session": {agentAdminSessionPage(agentAdminSessionOf(true)), []string{"getSupplierInvoice", `{&#34;id&#34;:&#34;i1&#34;}`, "Failed",
			`href="/agent-sessions?agent_id=a1"`, `href="/agent-sessions/1?calls=t"`, `href="/recommendations?session_id=1"`}},
		"recs": {agentAdminRecsPage(agentAdminRecsOf(true)), []string{"Supplier invoice", "asset", "deferred", "Unknown", "Approve the variance."}},
		"rec":  {agentAdminRecPage(agentAdminRecOf(true)), []string{`href="/invoices/o1"`, "Decide on the object", "Open"}},
		"done": {agentAdminRecPage(agentAdminRecOf(false)), []string{"Ada Approver", "Ignored", "o1"}},
		"on":   {agentAdminPolicyPage(agentAdminPolicyOf(true)), []string{"AI on", "500.00", "erp-fast", "Tenant", "12.34", "3 more principals", "The AI policy was changed."}},
		"susp": {agentAdminPolicyPage(agentAdminPolicyOf(false)), []string{"AI suspended", "Billing dispute", "Never: the defaults", "Any model with a recorded price"}},
		"form": {agentAdminPolicyFormPage(agentAdminFormOf(true)), []string{"erp-default, erp-fast", "Documents (PDFs and images) will go to models.", "agents.invalid_policy"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q in %s", want, got)
				}
			}
		})
	}
}

// TestAgentAdminPaths: the lane's addresses, empty filters left out.
func TestAgentAdminPaths(t *testing.T) {
	for got, want := range map[string]string{
		AIPolicyEditPath: "/ai-policy/edit",
		AgentSessionsFor(url.Values{FieldStatus: {"failed"}, FieldAgentAdminAgent: {""}}): "/agent-sessions?status=failed",
		RecommendationsFor(url.Values{FieldAgentAdminOutcome: {"all"}}):                   "/recommendations?outcome=all",
		AIPolicyFor(url.Values{FieldAgentAdminMonth: {"2026-10"}}):                        "/ai-policy?month=2026-10",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
