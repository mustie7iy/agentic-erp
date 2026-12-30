package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// agentRunsPast are the stub's runs past the queue (ADR-0086 S2, S3):
// one picked up and held, one running whose hold passed, one completed
// with a recommendation, one lost whose recommendations the person may
// not read, one refused for a reason the workspace has no words for by
// an agent no longer known, one whose session failed with nothing
// said, and one in a status the workspace has no words for. Their pages by name, and the runner's id and name.
type agentRunsPast struct {
	pages  map[string]string
	runner uuid.UUID
	lost   uuid.UUID
}

func addAgentRunProgress(t *testing.T, as *agentRunStub) agentRunsPast {
	t.Helper()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	pr := agentRunsPast{pages: map[string]string{}, runner: uuid.New(), lost: uuid.New()}
	run := func(name, status string, set func(*gen.AgentRun)) {
		v := gen.AgentRun{ID: uuid.New(), Version: 3, Agent: "risk", Parameters: gen.AgentRunParameters{}, Status: status, OperationID: uuid.New(),
			RequestedBy: as.me, RequestedByName: "Ada Asker", RequestedAt: at, UpdatedAt: at.Add(time.Minute),
			ClaimedBy: gen.NewOptUUID(pr.runner), ClaimedByName: gen.NewOptString("Risk Runner"), ClaimedAt: gen.NewOptDateTime(at.Add(time.Minute))}
		set(&v)
		as.more = append(as.more, v)
		pr.pages[name] = "/agent-runs/" + v.ID.String()
	}
	run("claimed", "claimed", func(v *gen.AgentRun) {
		v.LeaseUntil, v.LeasePassed = gen.NewOptDateTime(at.Add(6*time.Minute)), gen.NewOptBool(false)
	})
	run("running", "running", func(v *gen.AgentRun) {
		v.LeaseUntil, v.LeasePassed, v.SessionID = gen.NewOptDateTime(at.Add(6*time.Minute)), gen.NewOptBool(true), gen.NewOptUUID(uuid.New())
	})
	run("completed", "completed", func(v *gen.AgentRun) {
		v.SessionID, v.EndedAt = gen.NewOptUUID(uuid.New()), gen.NewOptDateTime(at.Add(3*time.Minute))
	})
	run("lost", "failed", func(v *gen.AgentRun) {
		v.SessionID, v.EndedAt = gen.NewOptUUID(pr.lost), gen.NewOptDateTime(at.Add(9*time.Minute))
		v.ReasonCode, v.Reason = gen.NewOptString("agents.runner_lost"), gen.NewOptString("Its runner stopped before it renewed the lease.")
	})
	run("refused", "refused", func(v *gen.AgentRun) {
		v.ClaimedByName, v.EndedAt = gen.OptString{}, gen.NewOptDateTime(at.Add(time.Minute))
		v.ReasonCode, v.Reason = gen.NewOptString("agents.something_new"), gen.NewOptString("A reason only the API knows.")
	})
	run("session failed", "failed", func(v *gen.AgentRun) {
		v.SessionID, v.EndedAt, v.ReasonCode = gen.NewOptUUID(uuid.New()), gen.NewOptDateTime(at.Add(2*time.Minute)), gen.NewOptString("agents.session_failed")
	})
	run("no words", "refused", func(v *gen.AgentRun) {
		v.ClaimedBy, v.ClaimedByName, v.ClaimedAt = gen.OptUUID{}, gen.OptString{}, gen.OptDateTime{}
		v.EndedAt, v.ReasonCode = gen.NewOptDateTime(at), gen.NewOptString("agents.another_code")
	})
	run("unknown status", "paused", func(v *gen.AgentRun) {})
	as.st.routes = as.routes(t)
	page := answerOf(t, &gen.RecommendationPage{Items: []gen.Recommendation{{ID: uuid.New(), Version: 1, SessionID: uuid.New(), AgentID: pr.runner,
		ObjectType: "supplier_invoice", ObjectID: uuid.New(), Kind: "release_hold", Content: "Release the hold: the price list says so.",
		CreatedAt: at, UpdatedAt: at}}})
	as.st.routes["GET /v1/recommendations"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("session_id") == pr.lost.String() {
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			return
		}
		page(w, r)
	}
	return pr
}

// TestAgentRunProgressStubbed: the list names the agent that picked each
// run up, and says a queued run waits for a runner; a run's page shows
// the agent that picked it up and when, its hold held or passed in plain
// words, its session linked, the recommendations its session made linked
// to their pages, and why a run failed or was refused in the workspace's
// words with the API's beneath, or in the API's words for a code the
// workspace does not know. Recommendations the person may not read are
// said in their place on a page that still shows; the API down fails it.
func TestAgentRunProgressStubbed(t *testing.T) {
	as, b := newAgentRunStub(t)
	pr := addAgentRunProgress(t, as)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list": {"/agent-runs", http.StatusOK, []string{"Picked up by", "Risk Runner", "Waiting for a runner", "Picked up", "Running", "Completed",
			"Failed", "Refused"}},
		"a tab": {"/agent-runs?status=completed", http.StatusOK, nil},
		"claimed": {pr.pages["claimed"], http.StatusOK, []string{"Who is running it", "Risk Runner", "Held until",
			"The runner keeps renewing its hold", "Show where it stands now"}},
		"running": {pr.pages["running"], http.StatusOK, []string{"Hold passed", "The runner stopped renewing its hold", "The agent's session",
			`href="/agent-sessions/`}},
		"completed": {pr.pages["completed"], http.StatusOK, []string{"What the agent recommended", "Release the hold: the price list says so.",
			`href="/recommendations/`, "Risk Runner", `href="/recommendations?outcome=all&amp;session_id=`, "Ended",
			"See what the agent read"}},
		"lost": {pr.pages["lost"], http.StatusOK, []string{"Why the run failed", "stopped before it finished", "agents.runner_lost",
			"Its runner stopped before it renewed the lease.", "The run's recommendations cannot be shown"}},
		"refused": {pr.pages["refused"], http.StatusOK, []string{"Why the run was refused", "A reason only the API knows.", "agents.something_new",
			"Unknown"}},
		"session failed": {pr.pages["session failed"], http.StatusOK, []string{"The agent's session failed", "agents.session_failed"}},
		"no words":       {pr.pages["no words"], http.StatusOK, []string{"agents.another_code"}},
		"unknown status": {pr.pages["unknown status"], http.StatusOK, []string{"paused"}},
	})
	if p := b.get(pr.pages["refused"]).page(t); strings.Contains(p.raw, "What was reported") {
		t.Error("refused: got the API's words twice, want them once, in the workspace's place")
	}
	if p := b.get(pr.pages["no words"]).page(t); strings.Contains(p.raw, "Who is running it") {
		t.Error("no words: got who runs a run nobody picked up, want none")
	}
	if p := b.get(pr.pages["completed"]).page(t); strings.Contains(p.raw, "Show where it stands now") {
		t.Error("completed: got the way to see where it stands now, want none: the run has ended")
	}
	if !as.queried("session_id", pr.lost.String()) {
		t.Error("lost: got no recommendations asked for the run's session, want them")
	}
	as.st.routes["GET /v1/recommendations"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(pr.pages["completed"]), http.StatusServiceUnavailable)
}
