package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/countagent"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The fifth agent journey (po:2026-12-25; docs/demo-script.md, Journey 5),
// played whole: an inventory controller asks the count planning agent what
// to count at a plant, reads its proposal, decides it, and counts and
// posts what they followed.

// countReasons is what the test's model writes under the lines: the
// journey shows it as the agent wrote it and no page depends on its words.
const countReasons = "Both were never counted. Start with the bolt."

// newCountJourney is newInvCounts' tenant, whose controller may ask agents
// for runs, and whose agent plans counts.
func newCountJourney(t *testing.T) invCounts {
	t.Helper()
	s := newInvCounts(t, "agents.run.request", "agents.session.read", "agents.session.record", "agents.recommendation.decide",
		"audit.event.read")
	s.ten.AllCompanies(t, s.ten.Agent)
	pgtest.Exec(t, `UPDATE identity.agent_profile SET agent_type = $2, version = version + 1 WHERE tenant_id = $1 AND principal_id = $3`,
		s.ten.ID, countagent.Type, s.ten.Agent.ID)
	return s
}

// countAPI is the stack's API as the agent calls it, with its own pass.
func (s invCounts) countAPI(t *testing.T) *apitools.Client {
	t.Helper()
	srv := httptest.NewServer(s.api.Handler)
	t.Cleanup(srv.Close)
	return &apitools.Client{BaseURL: srv.URL, Token: s.is.TokenFor(t, authntest.User{Tenant: s.ten.ID, Subject: s.ten.Agent.Subject}, uuid.NewString())}
}

// planCounts has the agent plan the plant's counts in ctx, its model
// proposing every line the run gave it, then its reasons.
func planCounts(t *testing.T, ctx context.Context, api *apitools.Client, plant string) {
	t.Helper()
	session, line := regexp.MustCompile(`session id is ([0-9a-f-]{36})`), regexp.MustCompile(`Count \S+ at \S+ \(material [^)]+\): [^"\\]+`)
	model := llmtest.New(t, llmtest.ToolFn("createRecommendation", func(body string) any {
		content := strings.Join(append(line.FindAllString(body, -1), countReasons), "\n")
		return map[string]any{"body": map[string]any{"session_id": session.FindStringSubmatch(body)[1], "object_type": countagent.PlantObject,
			"object_id": plant, "kind": countagent.Proposal, "content": content}}
	}), llmtest.Final("A person decides."))
	res, err := (&countagent.Agent{LLM: model.Runner(), API: api}).Plan(ctx, "2000", "P100")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Recommendations) != 1 {
		t.Fatalf("the agent's plan: got %+v, want one recommendation", res)
	}
}

// serveCounts is the agent's runner (erp agent serve) for the one run
// queued: it claims the run and has the agent plan in the run's session,
// whose end settles it. It returns the run's id.
func serveCounts(t *testing.T, s invCounts) string {
	t.Helper()
	api := s.countAPI(t)
	type queued struct {
		ID         string
		Parameters map[string]string
	}
	runs, err := apitools.List[queued](t.Context(), api, "/v1/agent-runs", url.Values{"agent": {"count-plan"}, "status": {"queued"}})
	if err != nil || len(runs) != 1 {
		t.Fatalf("the runs queued: got %v (%v), want the one the controller asked for", runs, err)
	}
	if p := runs[0].Parameters; p["company"] != "2000" || p["plant"] != "P100" {
		t.Errorf("the run's parameters: got %v, want company 2000 and plant P100 from the counts due", p)
	}
	claimed, err := api.Do(t.Context(), http.MethodPost, "/v1/agent-runs/"+runs[0].ID+":claim", nil, nil, "*")
	if err == nil {
		err = claimed.Err()
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := apitools.ForRun(t.Context(), runs[0].ID)
	planCounts(t, ctx, api, s.plant)
	return runs[0].ID
}

// TestCountJourneyInTheBrowser: from the counts due the controller asks
// the agent, whose form has the company and plant filled in; the run waits
// for a runner, then is completed with its proposal; the proposal names
// both materials with why each is due and creates nothing; followed, it
// leads to the new count document's form with them, which the controller
// creates, counts (the bolt one short) and posts. Every state passes axe.
func TestCountJourneyInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s := newCountJourney(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	ctx, c := tab(t, browserCtx, "", 1280)
	do := func(actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	click := func(sel string) {
		t.Helper()
		do(settled, chromedp.WaitVisible(chromedp.CSS(sel)), chromedp.Click(chromedp.CSS(sel)))
	}
	reached := func(path, text string) {
		t.Helper()
		waitForText(t, ctx, path, text)
		audit(t, ctx, src, "en", "ltr", 1280)
	}
	do(chromedp.Navigate(s.url + "/counts/due"))
	click(`main a[href^="/agent-runs/new?agent=count-plan"]`)
	waitForText(t, ctx, "/agent-runs/new", "Count planning")
	click(`#agentrun-form button[type=submit]`)
	reached("/agent-runs/0", "Waiting for a runner")

	run := serveCounts(t, s)
	click(`main a[href="/agent-runs/` + run + `"]`)
	waitForText(t, ctx, "/agent-runs/"+run, "Completed")
	click(`main a[href^="/recommendations/0"]`)
	reached("/recommendations/0", countReasons)
	waitForText(t, ctx, "/recommendations/0", "Bolt M8")
	shot(t, ctx, "journey-count-proposal")
	if docs := apiItems(t, s.stack, s.ten.Human, "/v1/physical-inventory-documents?plant_id="+s.plant); len(docs) != 1 {
		t.Errorf("count documents after the proposal: got %d, want the one there was: the agent only proposes", len(docs))
	}

	do(settled, chromedp.Focus(chromedp.CSS(`form[action$="/decide"] input[type=radio]`)), chromedp.KeyEvent(" "),
		chromedp.Click(chromedp.CSS(`form[action$="/decide"] button`)))
	reached("?done=decided", "Your decision on the recommendation is recorded.")
	shot(t, ctx, "journey-count-decided")
	click(`main a[href^="/counts/new?"]`)
	waitForText(t, ctx, "/counts/new", "New count")
	click(`form[action="/counts/new"] button[type="submit"]`)
	reached("?done=created", "The count document is created.")
	do(chromedp.SetValue(chromedp.CSS("#invcount-quantity-1"), "9"), chromedp.SetValue(chromedp.CSS("#invcount-quantity-2"), "5"),
		chromedp.Click(chromedp.CSS(`#invcount-enter button[type="submit"]`)))
	waitForText(t, ctx, "?done=counted", "The counts are entered.")
	do(settled, chromedp.Click(chromedp.CSS("details:has(#invcount-post-button) > summary")), chromedp.Click(chromedp.CSS("#invcount-post-button")))
	reached("?done=posted", "The differences are posted.")
	for _, e := range c.errors() {
		t.Errorf("browser: %s", e)
	}
}

// proposal is the page of the agent's one proposal.
func (s invCounts) proposal(t *testing.T) (id, page string) {
	t.Helper()
	planCounts(t, t.Context(), s.countAPI(t), s.plant)
	found := apiItems(t, s.stack, s.ten.Human, "/v1/recommendations?object_type=plant")
	if len(found) != 1 {
		t.Fatalf("recommendations on a plant: got %d, want the agent's one", len(found))
	}
	id, _ = found[0]["id"].(string)
	return id, ui.RecommendationPath(id)
}

// TestCountProposalInTheBrowser: the proposal's page before the decision,
// in French, the right-to-left pseudo-locale and at a phone's width.
func TestCountProposalInTheBrowser(t *testing.T) {
	s := newCountJourney(t)
	_, page := s.proposal(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range []lang{{"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, page)
		}
	}
}

// TestRoundTripsOfACountProposal: a count proposal decided on its own
// page, refused first for too long a comment, the choice kept.
func TestRoundTripsOfACountProposal(t *testing.T) {
	endToEnd(t)
	s := newCountJourney(t)
	v := visiting(t, s.stack)
	id, page := s.proposal(t)
	roundTrip(t, v, trip{route: "POST /recommendations/{id}/decide", page: page, form: page + "/decide",
		wrong: map[string]string{"outcome": "accepted", "comment": strings.Repeat("x", 2001)}, field: "comment",
		right: map[string]string{"comment": "Counted on Friday"},
		read: func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.ten.Human, "/v1/recommendations/"+id, "outcome")
		}, want: "outcome=accepted", done: "Your decision on the recommendation is recorded.",
		detail: auditOf(uuid.MustParse(id)), shown: []string{"accepted", "Counted on Friday"}, list: "/recommendations?outcome=accepted", listed: []string{"Count these materials"}})
}
