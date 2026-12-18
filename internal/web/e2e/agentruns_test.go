package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// agentRuns is the stack of a configured tenant whose approver reads the
// runs people ask agents for and asks the bid comparison for one, which
// every permission its tools read with allows; run is the page of the
// run of it queued when the stack was made, when one was.
type agentRuns struct {
	stack
	person pgtest.Actor
	run    string
}

func newAgentRuns(t *testing.T, queued bool) agentRuns {
	t.Helper()
	f := agentRunsFixture(t)
	c := agentRuns{person: f.Approver}
	if queued {
		// Queued before the people move to the stack's provider, whose
		// fixture client then no longer signs in.
		v, _ := f.As(f.Approver).Must(202, "POST", "/v1/agent-runs", fmt.Sprintf(`{"agent": "bid-compare", "parameters": {"rfq": %q}}`,
			uuid.NewString()), "")
		c.run = strings.TrimPrefix(fmt.Sprint(v["resource"]), "/v1")
	}
	c.stack = stackFor(t, f.Tenant, f.Approver)
	return c
}

// agentRunsFixture is a configured tenant whose people read the runs and
// ask the bid comparison for them, and whose agent may record sessions
// and recommendations, as a runner of the bid comparison does.
func agentRunsFixture(t *testing.T) fixture.Env {
	t.Helper()
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	perms := append(catalog["bid-compare"].Requires(), "tenancy.org.read", "agents.session.read", "agents.run.request", "agents.session.record")
	// The fixture's own permissions are given once.
	perms = slices.DeleteFunc(perms, func(p string) bool { return slices.Contains(fixture.ApprovalPermissions, p) })
	slices.Sort(perms)
	return fixture.NewWith(t, nil, nil, slices.Compact(perms)...)
}

// pickedUpRuns are the pages of three runs of the bid comparison a runner
// picked up (ADR-0086 S2, S3): one completed with a recommendation, one
// lost with its runner, and one claimed and held.
type pickedUpRuns struct {
	stack
	completed, lost, claimed string
}

// newPickedUpRuns asks for each run as the approver and moves it on as
// the tenant's agent, of the bid comparison's type, through the API as the
// agent's runner would. A lost runner's hold is let pass
// in the database, as the agents' own tests do.
func newPickedUpRuns(t *testing.T) pickedUpRuns {
	t.Helper()
	f := agentRunsFixture(t)
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	pgtest.Exec(t, `UPDATE identity.agent_profile SET agent_type = $2, version = version + 1 WHERE tenant_id = $1 AND principal_id = $3`,
		f.Tenant.ID, catalog["bid-compare"].Type, f.Tenant.Agent.ID)
	person, agent := f.As(f.Approver), f.As(f.Tenant.Agent)
	claimed := func() (string, string) {
		op, _ := person.Must(202, "POST", "/v1/agent-runs", fmt.Sprintf(`{"agent": "bid-compare", "parameters": {"rfq": %q}}`, uuid.NewString()), "")
		path := fmt.Sprint(op["resource"])
		run, _ := agent.Must(200, "POST", path+":claim", "", `"1"`)
		return path, apitest.String(t, run, "id")
	}
	completed, id := claimed()
	s, _ := agent.Must(201, "POST", "/v1/agent-sessions", fmt.Sprintf(`{"purpose": "Compare the bids", "model": "erp-default", "run_id": %q}`, id), "")
	session := apitest.String(t, s, "id")
	agent.Must(201, "POST", "/v1/recommendations", fmt.Sprintf(`{"session_id": %q, "object_type": "supplier_invoice", "object_id": %q,
		"kind": "release_hold", "content": "Award the lowest compliant bid."}`, session, uuid.NewString()), "")
	agent.Must(200, "POST", "/v1/agent-sessions/"+session+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, "*")
	lost, _ := claimed()
	pgtest.Exec(t, `UPDATE agents.run SET lease_until = now() - interval '1 second', version = version + 1 WHERE tenant_id = $1 AND lease_until IS NOT NULL`,
		f.Tenant.ID)
	agent.Must(200, "POST", lost+":fail", `{"reason": "Its runner stopped before it renewed the lease."}`, "*")
	held, _ := claimed()
	return pickedUpRuns{stack: stackFor(t, f.Tenant, f.Approver), completed: strings.TrimPrefix(completed, "/v1"), lost: strings.TrimPrefix(lost, "/v1"),
		claimed: strings.TrimPrefix(held, "/v1")}
}

// TestAgentRunsPickedUpInTheBrowser: the runs a runner picked up, as the
// person who asked sees them: the list names the agent that picked each
// up; the claimed run says who holds it and until when; the completed run
// shows its recommendation, linked to its page, and its session; the
// lost run says in plain words that its runner stopped. Each page at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func TestAgentRunsPickedUpInTheBrowser(t *testing.T) {
	c := newPickedUpRuns(t)
	v := visiting(t, c.stack)
	shows(t, v.get("/agent-runs"), "Picked up by", "Completed", "Failed", "Picked up")
	shows(t, v.get(c.claimed), "Who is running it", "Held until", "The runner keeps renewing its hold")
	shows(t, v.get(c.completed), "What the agent recommended", "Award the lowest compliant bid.", "The agent's session")
	shows(t, v.get(c.lost), "Why the run failed", "stopped before it finished", "agents.runner_lost", "Its runner stopped before it renewed the lease.")
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	for _, width := range []int64{1280, 390} {
		for _, path := range []string{"/agent-runs", c.claimed, c.completed, c.lost} {
			t.Run(fmt.Sprintf("en %d %s", width, path), func(t *testing.T) {
				checkPage(t, browserCtx, c.stack, src, "", "en", "ltr", width, path)
			})
		}
	}
}

// checkAgentRunPages checks the runs' list, the agents to choose from,
// an agent's form with every kind of field, and a queued run's page, in
// the languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkAgentRunPages(t *testing.T, c agentRuns, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	paths := []string{"/agent-runs", "/agent-runs/new", "/agent-runs/new?agent=savings", "/agent-runs/new?agent=access-sod", c.run}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestAgentRunsInTheBrowser: the agent runs' pages in English and French.
func TestAgentRunsInTheBrowser(t *testing.T) {
	checkAgentRunPages(t, newAgentRuns(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAgentRunsInPseudoLocalesInTheBrowser: the agent runs' pages in both
// pseudo-locales.
func TestAgentRunsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAgentRunPages(t, newAgentRuns(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRoundTripsOfAnAgentRun: the bid comparison asked for, refused first
// at the field for a request for quotation's id that is none; then the
// run cancelled by the person who asked (a button: nothing typed).
func TestRoundTripsOfAnAgentRun(t *testing.T) {
	endToEnd(t)
	c := newAgentRuns(t, false)
	v := visiting(t, c.stack)
	rfq := uuid.NewString()
	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, c.stack, c.person, "/v1/agent-runs?agent=bid-compare") {
			params, _ := r["parameters"].(map[string]any) // absent, the run took none: nothing to show
			out = append(out, fmt.Sprintf("%v rfq=%v", r["status"], params["rfq"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /agent-runs/new", page: "/agent-runs/new?agent=bid-compare", form: "agentrun-form",
		wrong: map[string]string{"parameters.rfq": "not-an-id"}, field: "parameters.rfq", right: map[string]string{"parameters.rfq": rfq},
		read: runs, want: "queued rfq=" + rfq, done: "The run is asked for.",
		shown: []string{"Bid comparison", rfq}, list: "/agent-runs", listed: []string{"rfq=" + rfq}})
	items := apiItems(t, c.stack, c.person, "/v1/agent-runs?agent=bid-compare")
	run := "/agent-runs/" + fmt.Sprint(items[0]["id"])
	roundTrip(t, v, trip{route: "POST /agent-runs/{id}/cancel", page: run, form: "agentrun-cancel",
		read: runs, want: "cancelled rfq=" + rfq, done: "The run is cancelled.",
		list: "/agent-runs?status=cancelled", shown: []string{"Cancelled by"}, listed: []string{"Bid comparison"}})
}
