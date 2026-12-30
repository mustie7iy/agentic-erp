package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/collectionsagent"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The third agent journey (po:2026-12-25; docs/demo-script.md, Journey 3),
// played whole: a collector asks the collections agent about a company's
// overdue customers, follows the run to its recommendation, and from the
// run opens what the agent read.

// reminder is what the test's model writes after the figures: the journey
// shows it as the agent wrote it and no page depends on its words.
const reminder = "One item is disputed, the other is not.\nDraft message: Dear Southwind, please settle what you do not dispute."

// newAskJourney is the collections' tenant (Southwind owes EUR 140.00 overdue on
// 30 June 2026, 40.00 of it disputed), whose collector may ask the
// collections agent, and whose agent is one.
func newAskJourney(t *testing.T) collections {
	t.Helper()
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	more := append(catalog["collections"].Requires(), "agents.run.request", "agents.session.read", "agents.session.record")
	slices.Sort(more)
	more = slices.DeleteFunc(slices.Compact(more), func(p string) bool { // given once
		return slices.Contains(collectionPerms, p) || slices.Contains(fixture.ApprovalPermissions, p)
	})
	s := newCollections(t, more...)
	s.f.Tenant.AllCompanies(t, s.f.Tenant.Agent)
	pgtest.Exec(t, `UPDATE identity.agent_profile SET agent_type = $2, version = version + 1 WHERE tenant_id = $1 AND principal_id = $3`,
		s.f.Tenant.ID, collectionsagent.Type, s.f.Tenant.Agent.ID)
	return s
}

// TestAskJourneyInTheBrowser: the collector asks the collections agent on
// the ask-an-agent screens, sees the run wait for a runner, then completed
// with its recommendation in words, opens the recommendation and from it
// the customer, and from the run what the agent read: the session's calls,
// whose links open the worklist on the day asked about and the customer's
// statement. Every state passes axe.
func TestAskJourneyInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s := newAskJourney(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	ctx, c := tab(t, browserCtx, "", 1280)
	click := func(sel string) {
		t.Helper()
		if err := chromedp.Do(ctx, settled, chromedp.WaitVisible(chromedp.CSS(sel)), chromedp.Click(chromedp.CSS(sel))); err != nil {
			t.Fatalf("click %s: %v", sel, err)
		}
	}
	reached := func(path, text string) {
		t.Helper()
		waitForText(t, ctx, path, text)
		audit(t, ctx, src, "en", "ltr", 1280)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/agent-runs")); err != nil {
		t.Fatal(err)
	}
	click("#agentrun-new")
	waitForText(t, ctx, "/agent-runs/new", "Collections worklist")
	click(`main a[href="/agent-runs/new?agent=collections"]`)
	waitForText(t, ctx, "/agent-runs/new?agent=collections", "Collections worklist")
	if err := chromedp.Do(ctx, chromedp.SendKeys(chromedp.CSS("#agentrun-parameters-company"), "2000"),
		chromedp.SetValue(chromedp.CSS("#agentrun-parameters-key_date"), "2026-06-30")); err != nil {
		t.Fatal(err)
	}
	click(`#agentrun-form button[type=submit]`)
	reached("/agent-runs/0", "Waiting for a runner")

	run := serveCollections(t, s)
	click(fmt.Sprintf(`main a[href="/agent-runs/%s"]`, run))
	reached("/agent-runs/"+run, "Completed")
	shot(t, ctx, "journey-ask-completed")
	click(`main a[href^="/recommendations/0"]`)
	reached("/recommendations/0", "Send a reminder")
	click(fmt.Sprintf(`main a[href="/customers/%s"]`, s.customer))
	waitForText(t, ctx, "/customers/", "Southwind")

	company := "legal_entity_id=" + s.f.DE.String()
	for _, source := range []struct{ link, text string }{
		{"/collections?key_date=2026-06-30&" + company, "140.00"},
		{"/receivables/statement?customer=" + s.customer.String() + "&" + company + fmt.Sprintf("&from=%d-01-01", time.Now().UTC().Year()-1), "100.00"},
	} {
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/agent-runs/"+run)); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/agent-runs/"+run, "See what the agent read")
		click(`main dd a[href^="/agent-sessions/"]`)
		reached("/agent-sessions/", "Collection worklist")
		click(fmt.Sprintf(`main a[href=%q]`, source.link))
		waitForText(t, ctx, source.link, source.text)
	}
	for _, e := range c.errors() {
		t.Errorf("browser: %s", e)
	}
}

// serveCollections is the agent's runner (erp agent serve) for the one run
// queued, through the stack's API with the agent's own pass, on a scripted
// model: it claims the run and has the agent advise with the parameters
// the person gave, in the run's session, whose end settles it. It returns
// the run's id.
func serveCollections(t *testing.T, s collections) string {
	t.Helper()
	srv := httptest.NewServer(s.api.Handler)
	t.Cleanup(srv.Close)
	session := regexp.MustCompile(`session id is ([0-9a-f-]{36})`)
	model := llmtest.New(t,
		llmtest.Tool("getCollectionWorklist", map[string]any{"legal_entity_id": s.f.DE.String(), "key_date": "2026-06-30"}),
		llmtest.Tool("listOpenItems", map[string]any{"legal_entity_id": s.f.DE.String(), "partner_id": s.customer.String()}),
		llmtest.ToolFn("createRecommendation", func(body string) any {
			return map[string]any{"body": map[string]any{"session_id": session.FindStringSubmatch(body)[1], "object_type": collectionsagent.CustomerObject,
				"object_id": s.customer.String(), "kind": collectionsagent.Remind, "content": "Overdue 140.00 EUR. " + reminder}}
		}),
		llmtest.Final("A person decides."))
	api := &apitools.Client{BaseURL: srv.URL, Token: s.is.TokenFor(t, authntest.User{Tenant: s.f.Tenant.ID, Subject: s.f.Tenant.Agent.Subject}, uuid.NewString())}
	type queued struct {
		ID         string
		Parameters map[string]string
	}
	runs, err := apitools.List[queued](t.Context(), api, "/v1/agent-runs", url.Values{"agent": {"collections"}, "status": {"queued"}})
	if err != nil || len(runs) != 1 {
		t.Fatalf("the runs queued: got %v (%v), want the one the collector asked for", runs, err)
	}
	claimed, err := api.Do(t.Context(), http.MethodPost, "/v1/agent-runs/"+runs[0].ID+":claim", nil, nil, "*")
	if err == nil {
		err = claimed.Err()
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := apitools.ForRun(t.Context(), runs[0].ID)
	res, err := (&collectionsagent.Agent{LLM: model.Runner(), API: api}).Advise(ctx, runs[0].Parameters["company"], runs[0].Parameters["key_date"])
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Recommendations) != 1 {
		t.Fatalf("the agent's advice: got %+v, want one recommendation", res)
	}
	return runs[0].ID
}
