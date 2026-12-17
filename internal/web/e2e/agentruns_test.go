package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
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
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	perms := append(catalog["bid-compare"].Requires(), "tenancy.org.read", "agents.session.read", "agents.run.request")
	// The fixture's own permissions are given once.
	perms = slices.DeleteFunc(perms, func(p string) bool { return slices.Contains(fixture.ApprovalPermissions, p) })
	slices.Sort(perms)
	f := fixture.NewWith(t, nil, nil, slices.Compact(perms)...)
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
