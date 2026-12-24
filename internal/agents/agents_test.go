package agents_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

var perms = []string{"agents.session.read", "agents.session.record", "agents.recommendation.decide"}

func setup(t *testing.T) (apitest.Client, apitest.Client) {
	t.Helper()
	ten := pgtest.NewTenant(t, perms...)
	person := apitest.Client{T: t, API: apitest.New(t), Tenant: ten, As: ten.Human}
	agent := person
	agent.As = ten.Agent
	return person, agent
}

func TestSessionsAndRecommendations(t *testing.T) {
	person, agent := setup(t)
	person.Problem(403, "agents.not_an_agent", "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m"}`, "")
	s, tag := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Investigate held invoices", "model": "claude-opus-5-5"}`, "")
	path := "/v1/agent-sessions/" + s["id"].(string)
	if s["status"] != "running" {
		t.Errorf("started status: got %v, want running", s["status"])
	}
	// The start says the agent's level, for it to offer its model the
	// tools of that level (ADR-0036); a read later does not.
	if s["autonomy_level"] != float64(2) {
		t.Errorf("started autonomy_level: got %v, want the test agent's 2", s["autonomy_level"])
	}
	if got, _ := agent.Must(200, "GET", path, "", ""); got["autonomy_level"] != nil {
		t.Errorf("read autonomy_level: got %v, want none", got["autonomy_level"])
	}
	if want := agent.As.ID.String(); s["agent_id"] != want {
		t.Errorf("started agent_id: got %v, want %s", s["agent_id"], want)
	}
	if s["cost"] != nil {
		t.Errorf("started cost: got %v, want nil", s["cost"])
	}
	if tag != `"1"` {
		t.Errorf("started ETag: got %s, want \"1\"", tag)
	}
	// The calls are numbered in order, so a failed one stops the rest.
	for i, tool := range []string{"getSupplierInvoice", "holdSupplierInvoice"} {
		if !t.Run(tool, func(t *testing.T) {
			agent := agent
			agent.T = t
			c, _ := agent.Must(201, "POST", path+"/tool-calls", `{"tool": "`+tool+`", "input": {"id": "x"}, "result_summary": "200", "is_error": false}`, "")
			if c["seq"] != float64(i+1) {
				t.Errorf("seq: got %v, want %d", c["seq"], i+1)
			}
			if input, _ := c["input"].(map[string]any); input["id"] != "x" {
				t.Errorf("input: got %v, want id x", c["input"])
			}
			if c["result_summary"] != "200" {
				t.Errorf("result_summary: got %v, want 200", c["result_summary"])
			}
		}) {
			t.FailNow()
		}
	}
	agent.Must(201, "POST", path+"/tool-calls", `{"tool": "listOpenItems", "input": {}}`, "")
	person.Problem(403, "agents.not_your_session", "POST", path+"/tool-calls", `{"tool": "x", "input": {}}`, "")
	agent.Problem(404, "request.not_found", "POST", "/v1/agent-sessions/"+uuid.NewString()+"/tool-calls", `{"tool": "x", "input": {}}`, "")
	calls, _ := person.Must(200, "GET", path+"/tool-calls?page_size=2", "", "")
	if got := len(calls["items"].([]any)); got != 2 {
		t.Fatalf("calls page: got %d items, want 2 (%v)", got, calls)
	}
	if calls["next_page_token"] == nil {
		t.Fatalf("calls page: got no next_page_token, want one (%v)", calls)
	}
	rest, _ := person.Must(200, "GET", path+"/tool-calls?page_size=2&page_token="+url.QueryEscape(calls["next_page_token"].(string)), "", "")
	items := rest["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("rest: got %d items, want 1 (%v)", len(items), rest)
	}
	if got := items[0].(map[string]any)["seq"]; got != float64(3) {
		t.Errorf("rest seq: got %v, want 3", got)
	}
	if rest["next_page_token"] != nil {
		t.Errorf("rest next_page_token: got %v, want nil", rest["next_page_token"])
	}
	person.Problem(404, "request.not_found", "GET", "/v1/agent-sessions/"+uuid.NewString()+"/tool-calls", "", "")
	person.Problem(400, "request.invalid_page_token", "GET", path+"/tool-calls?page_token=x", "", "")

	object := uuid.NewString()
	body := `{"session_id": "` + s["id"].(string) + `", "object_type": "supplier_invoice", "object_id": "` + object + `", "kind": "release_hold", "content": "Release it."}`
	rec, rtag := agent.Must(201, "POST", "/v1/recommendations", body, "")
	if rec["outcome"] != nil {
		t.Errorf("recommendation outcome: got %v, want nil", rec["outcome"])
	}
	if want := agent.As.ID.String(); rec["agent_id"] != want {
		t.Errorf("recommendation agent_id: got %v, want %s", rec["agent_id"], want)
	}
	if rtag != `"1"` {
		t.Errorf("recommendation ETag: got %s, want \"1\"", rtag)
	}
	agent.Problem(422, "request.reference_not_found", "POST", "/v1/recommendations", strings.Replace(body, s["id"].(string), uuid.NewString(), 1), "")
	made := apitest.Published(t, person.Tenant, outbox.Event{Context: "agents", Name: "recommendation_made"})
	if len(made) != 1 || made[0]["content"] != "Release it." {
		t.Fatalf("made: %v", made)
	}
	recPath := "/v1/recommendations/" + rec["id"].(string)
	agent.Problem(403, "identity.agent_not_allowed", "POST", recPath+":decide", `{"outcome": "accepted"}`, rtag)
	person.Problem(422, "agents.invalid_outcome", "POST", recPath+":decide", `{"outcome": "maybe"}`, rtag)
	decided, rtag := person.Must(200, "POST", recPath+":decide", `{"outcome": "accepted", "comment": "Done"}`, rtag)
	if decided["outcome"] != "accepted" {
		t.Errorf("decided outcome: got %v, want accepted", decided["outcome"])
	}
	if want := person.As.ID.String(); decided["decided_by"] != want {
		t.Errorf("decided_by: got %v, want %s", decided["decided_by"], want)
	}
	person.Problem(409, "agents.already_decided", "POST", recPath+":decide", `{"outcome": "ignored"}`, rtag)
	if ev := apitest.Published(t, person.Tenant, outbox.Event{Context: "agents", Name: "recommendation_decided"}); len(ev) != 1 || ev[0]["outcome"] != "accepted" {
		t.Fatalf("decided events: %v", ev)
	}
	again, _ := agent.Must(201, "POST", "/v1/recommendations", body, "")
	for query, n := range map[string]int{"?outcome=open": 1, "?outcome=accepted": 1, "?object_type=supplier_invoice&object_id=" + object + "&session_id=" + s["id"].(string): 2} {
		t.Run(query, func(t *testing.T) {
			person := person
			person.T = t
			if page, _ := person.Must(200, "GET", "/v1/recommendations"+query, "", ""); len(page["items"].([]any)) != n {
				t.Errorf("got %d items, want %d (%v)", len(page["items"].([]any)), n, page)
			}
		})
	}
	if got, want := twoPages(t, person, "/v1/recommendations"), fmt.Sprint(sorted(rec["id"], again["id"])); got != want {
		t.Errorf("recommendations over two pages of 1: got %v, want %v", got, want)
	}
	if got, _ := person.Must(200, "GET", recPath, "", ""); got["outcome"] != "accepted" {
		t.Fatalf("get: %v", got)
	}

	agent.Problem(422, "agents.invalid_status", "POST", path+":end", `{"status": "running", "input_tokens": 1, "output_tokens": 1}`, tag)
	// What the client says it used is ignored: the gateway's ledger counts
	// the session's tokens and cost (ADR-0036).
	ended, _ := agent.Must(200, "POST", path+":end", `{"status": "completed", "input_tokens": 18200, "output_tokens": 2100,
		"cost": {"amount": "0.42", "currency": "USD"}}`, tag)
	if ended["status"] != "completed" {
		t.Errorf("ended status: got %v, want completed", ended["status"])
	}
	if cost, _ := ended["cost"].(map[string]any); cost["amount"] != "0.00" || ended["input_tokens"] != float64(0) {
		t.Errorf("ended usage: got %v and %v tokens, want the ledger's: 0.00 and 0", ended["cost"], ended["input_tokens"])
	}
	if ended["ended_at"] == nil {
		t.Errorf("ended_at: got nil, want a time (%v)", ended)
	}
	agent.Problem(409, "agents.session_ended", "POST", path+"/tool-calls", `{"tool": "x", "input": {}}`, "")
	other, otag := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Quick", "model": "m"}`, "")
	quick, _ := agent.Must(200, "POST", "/v1/agent-sessions/"+other["id"].(string)+":end", `{"status": "refused", "input_tokens": 0, "output_tokens": 0}`, otag)
	if quick["cost"].(map[string]any)["amount"] != "0.00" {
		t.Fatalf("no cost: %v", quick)
	}
	list, _ := person.Must(200, "GET", "/v1/agent-sessions?agent_id="+agent.As.ID.String()+"&status=completed", "", "")
	if len(list["items"].([]any)) != 1 {
		t.Fatalf("sessions: %v", list)
	}
	if got, want := twoPages(t, person, "/v1/agent-sessions"), fmt.Sprint(sorted(s["id"], other["id"])); got != want {
		t.Errorf("sessions over two pages of 1: got %v, want %v", got, want)
	}
	if got, _ := person.Must(200, "GET", path, "", ""); got["input_tokens"] != float64(0) {
		t.Fatalf("get: %v", got)
	}
	person.Problem(404, "request.not_found", "GET", "/v1/agent-sessions/"+uuid.NewString(), "", "")
	person.Problem(404, "request.not_found", "GET", "/v1/recommendations/"+uuid.NewString(), "", "")
}

// twoPages reads a list of exactly two items one per page, following page
// 1's next_page_token, and returns the ids it saw, sorted. Both listings
// wrap a join in a subselect, so page 2 proves the keyset condition still
// resolves; the last page must carry no next_page_token.
func twoPages(t *testing.T, c apitest.Client, path string) string {
	t.Helper()
	first, _ := c.Must(200, "GET", path+"?page_size=1", "", "")
	token, ok := first["next_page_token"].(string)
	if !ok {
		t.Fatalf("%s page 1's next_page_token: got %v, want one", path, first["next_page_token"])
	}
	second, _ := c.Must(200, "GET", path+"?page_size=1&page_token="+url.QueryEscape(token), "", "")
	if next, ok := second["next_page_token"]; ok {
		t.Errorf("%s last page's next_page_token: got %v, want none", path, next)
	}
	var ids []any
	for _, p := range []map[string]any{first, second} {
		for _, it := range p["items"].([]any) {
			ids = append(ids, it.(map[string]any)["id"])
		}
	}
	return fmt.Sprint(sorted(ids...))
}

func sorted(ids ...any) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = fmt.Sprint(id)
	}
	slices.Sort(out)
	return out
}

func TestDatabaseFailures(t *testing.T) {
	person, agent := setup(t)
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	h := &agents.Endpoints{Pages: pages, Countries: tenancy.Countries}
	s, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m"}`, "")
	session := uuid.MustParse(s["id"].(string))
	agent.Must(201, "POST", "/v1/agent-sessions/"+s["id"].(string)+"/tool-calls", `{"tool": "x", "input": {"a": 1}}`, "")
	rec, _ := agent.Must(201, "POST", "/v1/recommendations", `{"session_id": "`+s["id"].(string)+`", "object_type": "x", "object_id": "`+uuid.NewString()+
		`", "kind": "y", "content": "z"}`, "")
	recID := uuid.MustParse(rec["id"].(string))
	byAgent := map[string]func(ctx context.Context) error{
		"start": func(ctx context.Context) error {
			_, err := h.StartAgentSession(ctx, &gen.AgentSessionStart{Purpose: "p", Model: "m"}, gen.StartAgentSessionParams{})
			return err
		},
		"end": func(ctx context.Context) error {
			_, err := h.EndAgentSession(ctx, &gen.AgentSessionEnd{Status: "completed", Cost: gen.NewOptMoney(gen.Money{Amount: "1.00", Currency: "EUR"})},
				gen.EndAgentSessionParams{ID: session, IfMatch: "*"})
			return err
		},
		"record": func(ctx context.Context) error {
			_, err := h.RecordAgentToolCall(ctx, &gen.AgentToolCallCreate{Tool: "x", Input: gen.AgentToolCallCreateInput{"a": []byte("1")},
				ResultSummary: gen.NewOptString("ok")}, gen.RecordAgentToolCallParams{ID: session})
			return err
		},
		"running": func(ctx context.Context) error { return agents.Sessions{}.Running(ctx, session) },
		"recommend": func(ctx context.Context) error {
			_, err := h.CreateRecommendation(ctx, &gen.RecommendationCreate{SessionID: session, ObjectType: "x", ObjectID: uuid.New(), Kind: "y", Content: "z"},
				gen.CreateRecommendationParams{})
			return err
		},
	}
	byPerson := map[string]func(ctx context.Context) error{
		"get session": func(ctx context.Context) error {
			_, err := h.GetAgentSession(ctx, gen.GetAgentSessionParams{ID: session})
			return err
		},
		"list sessions": func(ctx context.Context) error {
			_, err := h.ListAgentSessions(ctx, gen.ListAgentSessionsParams{})
			return err
		},
		"list calls": func(ctx context.Context) error {
			_, err := h.ListAgentToolCalls(ctx, gen.ListAgentToolCallsParams{ID: session})
			return err
		},
		"get recommendation": func(ctx context.Context) error {
			_, err := h.GetRecommendation(ctx, gen.GetRecommendationParams{ID: recID})
			return err
		},
		"list recommendations": func(ctx context.Context) error {
			_, err := h.ListRecommendations(ctx, gen.ListRecommendationsParams{})
			return err
		},
		"decide": func(ctx context.Context) error {
			_, err := h.DecideRecommendation(ctx, &gen.RecommendationDecide{Outcome: "ignored"}, gen.DecideRecommendationParams{ID: recID, IfMatch: "*"})
			return err
		},
	}
	for as, calls := range map[string]map[string]func(ctx context.Context) error{"agent": byAgent, "person": byPerson} {
		actor := person.As
		if as == "agent" {
			actor = agent.As
		}
		for name, call := range calls {
			t.Run(as+"/"+name, func(t *testing.T) {
				if call(context.Background()) == nil {
					t.Errorf("outside a unit of work: got no error, want one")
				}
				apitest.EveryFailure(t, person.Tenant, actor, name, call)
			})
		}
	}
	no := func(int32) error { return json.Unmarshal([]byte("x"), new(any)) }
	for name, call := range map[string]func(ctx context.Context) error{
		"end mismatch": func(ctx context.Context) error {
			_, err := agents.EndSession(ctx, session, no, agents.Usage{}, nil)
			return err
		},
		"decide mismatch": func(ctx context.Context) error {
			_, err := agents.Decide(ctx, recID, no, "accepted", "", nil)
			return err
		},
		"decide unknown": func(ctx context.Context) error {
			_, err := agents.Decide(ctx, uuid.New(), no, "accepted", "", nil)
			return err
		},
		"end unknown": func(ctx context.Context) error {
			_, err := agents.EndSession(ctx, uuid.New(), no, agents.Usage{}, nil)
			return err
		},
		"sessions order": func(ctx context.Context) error {
			_, err := h.ListAgentSessions(ctx, gen.ListAgentSessionsParams{OrderBy: gen.NewOptString("x")})
			return err
		},
		"recommendations order": func(ctx context.Context) error {
			_, err := h.ListRecommendations(ctx, gen.ListRecommendationsParams{OrderBy: gen.NewOptString("x")})
			return err
		},
		"calls page size": func(ctx context.Context) error {
			_, err := h.ListAgentToolCalls(ctx, gen.ListAgentToolCallsParams{ID: session, PageSize: gen.NewOptInt32(0)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := apitest.InRequest(t, person.Tenant, agent.As, call); err == nil {
				t.Error("got no error, want one")
			}
		})
	}
}

// TestAutonomyThroughTheAPI: an agent at level 0 reads but does not start
// a session; at level 1 it does, since a session only proposes (ADR-0036).
func TestAutonomyThroughTheAPI(t *testing.T) {
	person, agent := setup(t)
	pgtest.Exec(t, `UPDATE identity.agent_profile SET autonomy_level = 0, version = version + 1 WHERE tenant_id = $1 AND principal_id = $2`, person.Tenant.ID, agent.As.ID)
	agent.Must(200, "GET", "/v1/agent-sessions", "", "")
	agent.Problem(403, "identity.autonomy_insufficient", "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m"}`, "")
	pgtest.Exec(t, `UPDATE identity.agent_profile SET autonomy_level = 1, version = version + 1 WHERE tenant_id = $1 AND principal_id = $2`, person.Tenant.ID, agent.As.ID)
	agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m"}`, "")
}

// TestSessionsRunning: other contexts ask whether a session is the calling
// agent's and running; a session that does not exist is refused as a
// recommendation's is, naming session_id (T49g, ADR-0047).
func TestSessionsRunning(t *testing.T) {
	person, agent := setup(t)
	s, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "p", "model": "m"}`, "")
	session := uuid.MustParse(s["id"].(string))
	for name, c := range map[string]struct {
		id   uuid.UUID
		want string
	}{
		"the agent's running session": {session, "<nil>"},
		"no such session":             {uuid.New(), "request.reference_not_found/not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			err := apitest.InRequest(t, person.Tenant, agent.As, func(ctx context.Context) error { return agents.Sessions{}.Running(ctx, c.id) })
			if got := codeOf(err); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
