package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// request is a Messages request of an agent: its system prompt, its
// prompt, and the model's turns the session already holds, each followed
// by its tool results.
func request(t *testing.T, system, prompt string, played int) string {
	t.Helper()
	msgs := []map[string]any{{"role": "user", "content": []map[string]any{{"type": "text", "text": prompt}}}}
	for range played {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": "x", "name": "y", "input": map[string]any{}}}},
			map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": "x", "content": "{}"}}})
	}
	b, err := json.Marshal(map[string]any{"model": "erp-agent", "system": []map[string]any{{"type": "text", "text": system}}, "messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// answer is the stand-in's answer, decoded: its stop reason and content.
type answer struct {
	Stop    string `json:"stop_reason"`
	Content []struct {
		Type  string          `json:"type"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Text  string          `json:"text"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
}

func decode(t *testing.T, body string) answer {
	t.Helper()
	var a answer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatalf("got %s, want an answer: %v", body, err)
	}
	return a
}

const testScript = `{"agent": "test", "system": "^You test",
  "vars": {"session": "session id is ([0-9a-f-]{36})", "absent": "nothing like (this)"},
  "lists": {"lines": "(?m)^(Count [^\\n]+)$", "none": "(?m)^(Never [^\\n]+)$"},
  "turns": [
    {"calls": [{"when": ["(?m)^Skip"], "tool": "never", "input": {}}]},
    {"calls": [
      {"each": "Object (?P<object>[0-9a-f-]{36}): (?P<kind>[a-z]+)", "tool": "createRecommendation",
       "input": {"body": {"session_id": "{{session}}", "object_id": "{{object}}", "kind": "{{kind}}", "content": "{{lines}}\nWhy."}}},
      {"when": ["Object "], "unless": ["(?m)^Quiet"], "tool": "listThings", "input": {"q": "{{session}}"}}]},
    {"final": "Done."}]}`

const testPrompt = "Count A at P (material 1)\nObject 0192a000-0000-7000-8000-00000000000a: keep\nObject 0192a000-0000-7000-8000-00000000000b: raise\n" +
	"Count B at P (material 2)\nYour session id is 0192a000-0000-7000-8000-000000000d01."

// TestAgentScripts: a request whose system an agent script matches is
// answered by the script's turn for the session's own count of turns, the
// calls the prompt leaves, each filled from the prompt; a session past its
// turns is refused; the script file, while it exists, still wins; a request
// no script matches gets the answer file.
func TestAgentScripts(t *testing.T) {
	dir := t.TempDir()
	answerFile, scriptFile, agents := filepath.Join(dir, "answer.json"), filepath.Join(dir, "turns.json"), filepath.Join(dir, "agents")
	write(t, answerFile, `{"invoice_number": "RE-1"}`)
	srv := httptest.NewServer(handler(answerFile, scriptFile, agents))
	t.Cleanup(srv.Close)

	t.Run("no agents directory: the answer file", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test.", testPrompt, 0))
		if status != 200 || !strings.Contains(got, "RE-1") {
			t.Errorf("got %d %s, want 200 with RE-1", status, got)
		}
	})
	if err := os.Mkdir(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(agents, "test.json"), testScript)

	t.Run("the first turn, its calls one per match, filled", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test the stand-in.", testPrompt, 0))
		a := decode(t, got)
		if status != 200 || a.Stop != "tool_use" || len(a.Content) != 3 {
			t.Fatalf("got %d %s, want 200 with three tool calls", status, got)
		}
		want := []string{
			`{"body": {"session_id": "0192a000-0000-7000-8000-000000000d01", "object_id": "0192a000-0000-7000-8000-00000000000a", "kind": "keep", "content": "Count A at P (material 1)\nCount B at P (material 2)\nWhy."}}`,
			`{"body": {"session_id": "0192a000-0000-7000-8000-000000000d01", "object_id": "0192a000-0000-7000-8000-00000000000b", "kind": "raise", "content": "Count A at P (material 1)\nCount B at P (material 2)\nWhy."}}`,
			`{"q": "0192a000-0000-7000-8000-000000000d01"}`,
		}
		for i, c := range a.Content {
			var w bytes.Buffer
			if err := json.Compact(&w, []byte(want[i])); err != nil {
				t.Fatal(err)
			}
			if string(c.Input) != w.String() {
				t.Errorf("call %d: got %s, want %s", i+1, c.Input, want[i])
			}
		}
		if a.Content[0].Name != "createRecommendation" || a.Content[2].Name != "listThings" || a.Content[2].ID != "toolu_standin_1_3" {
			t.Errorf("got %+v, want createRecommendation twice, then listThings as toolu_standin_1_3", a.Content)
		}
	})
	t.Run("the session's second turn, whatever another session played", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test.", testPrompt, 1))
		a := decode(t, got)
		if status != 200 || a.Stop != "end_turn" || a.Content[0].Text != "Done." {
			t.Errorf("got %d %s, want 200 with Done.", status, got)
		}
		status, got = post(t, srv.URL, request(t, "You test.", testPrompt, 0))
		if a := decode(t, got); status != 200 || a.Stop != "tool_use" {
			t.Errorf("got %d %s, want another session's first turn", status, got)
		}
	})
	t.Run("a call the prompt leaves out", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test.", "Quiet\n"+testPrompt, 0))
		if a := decode(t, got); status != 200 || len(a.Content) != 2 {
			t.Errorf("got %d %s, want the two recommendations alone", status, got)
		}
	})
	t.Run("a turn whose calls all fall away is skipped", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test.", "Your session id is 0192a000-0000-7000-8000-000000000d01.", 0))
		if a := decode(t, got); status != 200 || a.Content[0].Text != "Done." {
			t.Errorf("got %d %s, want Done.", status, got)
		}
	})
	t.Run("past the last turn", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You test.", testPrompt, 2))
		if status != 500 || !strings.Contains(got, "agent script test: its 2 turns are played") {
			t.Errorf("got %d %s, want 500 with its 2 turns are played", status, got)
		}
	})
	t.Run("a capture: no script's system", func(t *testing.T) {
		status, got := post(t, srv.URL, request(t, "You extract an invoice.", testPrompt, 0))
		if status != 200 || !strings.Contains(got, "RE-1") {
			t.Errorf("got %d %s, want 200 with RE-1", status, got)
		}
	})
	t.Run("the script file wins while it exists", func(t *testing.T) {
		write(t, scriptFile, `{"turns": [{"final": "The walkthrough's."}]}`)
		t.Cleanup(func() { _ = os.Remove(scriptFile) })
		status, got := post(t, srv.URL, request(t, "You test.", testPrompt, 0))
		if status != 200 || !strings.Contains(got, "The walkthrough's.") {
			t.Errorf("got %d %s, want 200 with The walkthrough's.", status, got)
		}
	})
}

// TestAgentScriptRefusals: a script the stand-in cannot play is refused
// with what is wrong, named by its agent.
func TestAgentScriptRefusals(t *testing.T) {
	cases := []struct{ name, script, want string }{
		{"a system that is no expression", `{"agent": "a", "system": "("}`, "agent script a: its system is no expression"},
		{"a var that is no expression", `{"agent": "a", "system": "^You", "vars": {"v": "("}, "turns": [{"final": "x"}]}`, "var v is no expression"},
		{"a list that is no expression", `{"agent": "a", "system": "^You", "lists": {"l": "("}, "turns": [{"final": "x"}]}`, "list l is no expression"},
		{"a condition that is no expression", `{"agent": "a", "system": "^You", "turns": [{"calls": [{"when": ["("], "tool": "x", "input": {}}]}]}`, "agent script a, turn 1: \"(\" is no expression"},
		{"an each that is no expression", `{"agent": "a", "system": "^You", "turns": [{"calls": [{"each": "(", "tool": "x", "input": {}}]}]}`, "each \"(\" is no expression"},
		{"a value the prompt does not give", `{"agent": "a", "system": "^You", "turns": [{"calls": [{"tool": "x", "input": {"id": "{{close}}"}}]}]}`, "give a value for {{close}}"},
		{"a read that is no expression", `{"agent": "a", "system": "^You", "turns": [{"calls": [{"read": {"r": "("}, "tool": "x", "input": {}}]}]}`, "read r is no expression"},
		{"a read the tools did not answer", `{"agent": "a", "system": "^You", "turns": [{"calls": [{"read": {"r": "amount ([0-9]+)"}, "tool": "x", "input": {"a": "{{r}}"}}]}]}`, "give a value for {{r}}"},
		{"a script that is no script", `[`, "the agent script a.json is no script"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "a.json"), c.script)
			srv := httptest.NewServer(handler(filepath.Join(dir, "none"), "", dir))
			t.Cleanup(srv.Close)
			status, got := post(t, srv.URL, request(t, "You test.", "Your session id is 0192a000-0000-7000-8000-000000000d01.", 0))
			if status != 500 || !strings.Contains(got, c.want) {
				t.Errorf("got %d %s, want 500 with %s", status, got, c.want)
			}
		})
	}
	t.Run("a script that cannot be read", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "a.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(handler(filepath.Join(dir, "none"), "", dir))
		t.Cleanup(srv.Close)
		status, got := post(t, srv.URL, request(t, "You test.", "x", 0))
		if status != 500 || !strings.Contains(got, "read the agent script a.json") {
			t.Errorf("got %d %s, want 500 with read the agent script a.json", status, got)
		}
	})
	t.Run("a directory whose name is no pattern", func(t *testing.T) {
		_, _, ok, err := agentReply("[", []byte(`{"messages": []}`))
		if !ok || err == nil || !strings.Contains(err.Error(), "the agent scripts") {
			t.Errorf("got %v %v, want the agent scripts refused", ok, err)
		}
	})
}

// TestManyCalls: a turn's calls beyond MaxCallsPerTurn go to the next
// turns, numbered on.
func TestManyCalls(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.json"), `{"agent": "a", "system": "^You", "turns": [
	  {"calls": [{"each": "Object (?P<o>[0-9]+)", "tool": "x", "input": {"id": "{{o}}"}}]}, {"final": "Done."}]}`)
	srv := httptest.NewServer(handler(filepath.Join(dir, "none"), "", dir))
	t.Cleanup(srv.Close)
	prompt := strings.Repeat("Object 7\n", MaxCallsPerTurn+3)
	for played, want := range []int{MaxCallsPerTurn, 3} {
		_, got := post(t, srv.URL, request(t, "You test.", prompt, played))
		if a := decode(t, got); len(a.Content) != want || a.Content[0].ID != fmt.Sprintf("toolu_standin_%d_1", played+1) {
			t.Errorf("turn %d: got %s, want %d calls numbered from toolu_standin_%d_1", played+1, got, want, played+1)
		}
	}
	if _, got := post(t, srv.URL, request(t, "You test.", prompt, 2)); !strings.Contains(got, "Done.") {
		t.Errorf("got %s, want Done. after the calls", got)
	}
}

// TestTexts: a content's text is a string's, or its text blocks' joined;
// anything else has none.
func TestTexts(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"a string", `"You test."`, "You test."},
		{"text blocks and another", `[{"type": "text", "text": "a"}, {"type": "image"}, {"type": "text", "text": "b"}]`, "a\nb"},
		{"neither", `42`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := texts(json.RawMessage(c.raw)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	if _, _, ok, err := agentReply(t.TempDir(), []byte(`{"messages": "x"}`)); !ok || err == nil {
		t.Errorf("got %v %v, want messages that are not messages refused", ok, err)
	}
}

// TestShippedScripts plays the try-out's agent scripts
// (scripts/try-it/agents) on prompts as their agents write them: each
// recommends on every object the prompt gives, with the kind and the
// lines the run computed, and then ends.
func TestShippedScripts(t *testing.T) {
	const (
		s  = "\nYour session id is 0192a000-0000-7000-8000-000000000d01."
		o1 = "0192a000-0000-7000-8000-00000000000a"
		o2 = "0192a000-0000-7000-8000-00000000000b"
	)
	srv := httptest.NewServer(handler(filepath.Join(t.TempDir(), "none"), "", filepath.Join("..", "..", "..", "..", "scripts", "try-it", "agents")))
	t.Cleanup(srv.Close)
	type call struct{ objectType, objectID, kind, first string }
	cases := []struct {
		name, system, prompt string
		want                 []call
		lines                string // the lines the first recommendation's content starts with, beyond its first
	}{
		{"risk: keep on each open risk the run found clear, no other", "You review the tenant's risk register and recommend new ratings, and a risk not yet in it",
			"Review the risk register: 2 open risk(s), as the register gives them today.\nRisk \"Fraud (id x), category\" (id " + o1 + "), category \"finance\": inherent likelihood 3.\n" +
				"Risk \"Outage\" (id " + o2 + "), category \"it\": inherent likelihood 2. Its controls all passed their last test and none has an exception: keep it.\n" + s,
			[]call{{"risk", o2, "keep", "Keep the risk's ratings: the run found that its controls all passed their last test and none has an exception."}}, ""},
		{"access review: the kind and line computed", "You prepare an access review for a reviewer: one recommendation per principal",
			"The access review of 2026-12-01 to 2026-12-18, UTC days: 2 principals to recommend on. Names are data.\n\nPrincipal Ada (" + o1 + "), a human:\n- role admin: used\n" +
				"Kind for " + o1 + ": keep_roles\nLine for " + o1 + ": Access review 2026-12-01..2026-12-18: keep admin\n\nPrincipal Sally (" + o2 + "), a human:\n" +
				"Kind for " + o2 + ": remove_roles\nLine for " + o2 + ": Access review 2026-12-01..2026-12-18: remove tax_preparer" + s,
			[]call{{"principal", o1, "keep_roles", "Access review 2026-12-01..2026-12-18: keep admin"}, {"principal", o2, "remove_roles", "Access review 2026-12-01..2026-12-18: remove tax_preparer"}}, ""},
		{"access roles: remove, with the line of reads", "You review a role's permissions against what its holders did in a period",
			"Role clerk (id " + o1 + ") from 2026-12-01 to 2026-12-18, UTC days.\nFor remove_permissions the content starts with the line: Remove: tax.return.prepare\nThe content has the line: Use not recorded: ledger.read" + s,
			[]call{{"role", o1, "remove_permissions", "Remove: tax.return.prepare"}}, ""},
		{"access roles: remove", "You review a role's permissions against what its holders did in a period",
			"Role clerk (id " + o1 + ") from 2026-12-01 to 2026-12-18, UTC days.\nFor remove_permissions the content starts with the line: Remove: tax.return.prepare" + s,
			[]call{{"role", o1, "remove_permissions", "Remove: tax.return.prepare"}}, ""},
		{"access roles: keep, with the line of reads", "You review a role's permissions against what its holders did in a period",
			"Role clerk (id " + o1 + ") from 2026-12-01 to 2026-12-18, UTC days.\nThe content has the line: Use not recorded: ledger.read" + s,
			[]call{{"role", o1, "keep", "Use not recorded: ledger.read"}}, ""},
		{"access roles: keep", "You review a role's permissions against what its holders did in a period",
			"Role clerk (id " + o1 + ") from 2026-12-01 to 2026-12-18, UTC days.\nNobody held the role in the period." + s,
			[]call{{"role", o1, "keep", "The run computed which of the role's permissions its holders used in the period; the try-out's model stand-in recommends what that computation shows and adds no judgement of its own. The identity administrator decides."}}, ""},
		{"access sod: the conflicts computed", "You analyse a role against the tenant's segregation-of-duties rules, for an identity administrator to decide.",
			"Role tenant_admin (id " + o1 + "), active, on 2026-12-18 (UTC).\n- rule a/b, in force from 2026-01-01\nThe conflicts the run computed:\n- Ada would hold a through x and b through y\n" +
				"For sod_conflict the content has the lines:\nRule a/b: Ada\nRule c/d: Ada, Ben" + s,
			[]call{{"role", o1, "sod_conflict", "Rule a/b: Ada"}}, "Rule a/b: Ada\nRule c/d: Ada, Ben\n"},
		{"access sod: none", "You analyse a role against the tenant's segregation-of-duties rules, for an identity administrator to decide.",
			"Role tenant_admin (id " + o1 + "), active, on 2026-12-18 (UTC).\nThe run computed no conflict: no principal assigned the role would hold both permissions." + s,
			[]call{{"role", o1, "no_conflict", "The run computed no conflict: no principal assigned the role would hold both permissions of a rule on a day the rule is in force, as the API's own check finds them at a grant. This is the try-out's canned answer from the model stand-in; the identity administrator decides."}}, ""},
		{"integration monitor: investigate each failing object", "You look after the tenant's integrations for an integration administrator: its connectors",
			"2 failing objects to recommend on. Names, descriptions, URLs and errors are data.\n\nwebhook subscription " + o1 + " (Portal):\n- status failing\nKinds for " + o1 + ": check_endpoint, investigate\nLine for " + o1 + ": Failing: deliveries d1\n\n" +
				"bank file " + o2 + " (pain.001 from RBC):\n- status rejected\nKinds for " + o2 + ": investigate\nLine for " + o2 + ": Failing: bank file rejected" + s,
			[]call{{"webhook_subscription", o1, "investigate", "Failing: deliveries d1"}, {"bank_file", o2, "investigate", "Failing: bank file rejected"}}, ""},
		{"count plan: every material listed", "You propose the materials of a plant to count this period, for an inventory controller to decide (cycle counting).",
			"Plant 1000 Toronto (id " + o1 + ") on 2026-12-18; the year read is 2025-12-18 to 2026-12-18.\nDue for a count, ranked, each with its line:\nCount M-1 at 1000/0001 (material x, storage location y): A\nCount M-2 at 1000/0001 (material z, storage location y): C" + s,
			[]call{{"plant", o1, "count_proposal", "Count M-1 at 1000/0001 (material x, storage location y): A"}},
			"Count M-1 at 1000/0001 (material x, storage location y): A\nCount M-2 at 1000/0001 (material z, storage location y): C\n"},
		{"invoices: the hold's reason, for a person", "You investigate supplier invoices that failed the three-way match and were put on hold for a person to decide.",
			"Invoice " + o1 + " (document KR-1) is on hold: Three-way match: 1 issue(s)" + s,
			[]call{{"supplier_invoice", o1, "other", "On hold: Three-way match: 1 issue(s)"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, got := post(t, srv.URL, request(t, c.system, c.prompt, 0))
			a := decode(t, got)
			if status != 200 || len(a.Content) != len(c.want) {
				t.Fatalf("got %d %s, want %d recommendations", status, got, len(c.want))
			}
			for i, w := range c.want {
				var in struct {
					Body struct {
						SessionID  string `json:"session_id"`
						ObjectType string `json:"object_type"`
						ObjectID   string `json:"object_id"`
						Kind       string `json:"kind"`
						Content    string `json:"content"`
					} `json:"body"`
				}
				if err := json.Unmarshal(a.Content[i].Input, &in); err != nil {
					t.Fatal(err)
				}
				b := in.Body
				got := call{b.ObjectType, b.ObjectID, b.Kind, strings.Split(b.Content, "\n")[0]}
				if a.Content[i].Name != "createRecommendation" || got != w {
					t.Errorf("recommendation %d: got %s %+v, want createRecommendation %+v", i+1, a.Content[i].Name, got, w)
				}
				if i == 0 && !strings.HasPrefix(b.Content, c.lines) {
					t.Errorf("got %q, want it to start with %q", b.Content, c.lines)
				}
				if b.SessionID != "0192a000-0000-7000-8000-000000000d01" {
					t.Errorf("recommendation %d: got session %q, want the prompt's", i+1, b.SessionID)
				}
				if strings.IndexFunc(lastLine(b.Content), isDigit) >= 0 {
					t.Errorf("recommendation %d: got %q, want no figure of the stand-in's own in its last line", i+1, b.Content)
				}
			}
			status, got = post(t, srv.URL, request(t, c.system, c.prompt, 1))
			if a := decode(t, got); status != 200 || a.Stop != "end_turn" {
				t.Errorf("got %d %s, want the final text", status, got)
			}
		})
	}
}

// turn is a request whose session holds one turn per result, each result
// the text its tools returned, as the agents' tool loop sends it.
func turn(t *testing.T, system, prompt string, results ...string) string {
	t.Helper()
	msgs := []map[string]any{{"role": "user", "content": prompt}}
	for _, r := range results {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": "x", "name": "y", "input": map[string]any{}}}},
			map[string]any{"role": "user", "content": []map[string]any{{"type": "text", "text": "not a result"},
				{"type": "tool_result", "tool_use_id": "x", "content": []map[string]any{{"type": "text", "text": r}}}}})
	}
	b, err := json.Marshal(map[string]any{"model": "erp-agent", "system": system, "messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestShippedCollections plays the collections agent's script as a session
// does: it reads the worklist, then each customer's open items and cases,
// and recommends with the figures the worklist's answer gave, each
// customer's its own.
func TestShippedCollections(t *testing.T) {
	const (
		company = "0192a000-0000-7000-8000-00000000000c"
		o1      = "0192a000-0000-7000-8000-00000000000a"
		o2      = "0192a000-0000-7000-8000-00000000000b"
		system  = "You prepare a company's collections for a collections specialist to decide: x"
		prompt  = "Company 3000 (legal entity " + company + "), whose currency is CAD; the key date is 2026-12-30. The worklist's customers:\n" +
			"Customer BP1 Northwind (Canada) Ltd (business partner " + o1 + "): some of its items are disputed in open cases, not every overdue one.\n" +
			"Customer BP2 Bayview (business partner " + o2 + "): every overdue item of it is disputed in an open case.\n" +
			"Your session id is 0192a000-0000-7000-8000-000000000d01."
		worklist = `{"body":{"items":[{"customer_id":"` + o1 + `","open_amount":{"amount":"9.00","currency":"CAD"},"overdue_amount":{"amount":"3050.00","currency":"CAD"},` +
			`"oldest_due_date":"2026-12-10","dunning_level":2,"disputed_amount":{"amount":"240.00","currency":"CAD"}},` +
			`{"customer_id":"` + o2 + `","open_amount":{"amount":"400.00","currency":"CAD"},"overdue_amount":{"amount":"400.00","currency":"CAD"},` +
			`"oldest_due_date":"2026-12-15","dunning_level":0,"disputed_amount":{"amount":"400.00","currency":"CAD"}}]},"status":200}`
	)
	srv := httptest.NewServer(handler(filepath.Join(t.TempDir(), "none"), "", filepath.Join("..", "..", "..", "..", "scripts", "try-it", "agents")))
	t.Cleanup(srv.Close)
	play := func(t *testing.T, results ...string) answer {
		t.Helper()
		status, got := post(t, srv.URL, turn(t, system, prompt, results...))
		if status != 200 {
			t.Fatalf("got %d %s, want 200", status, got)
		}
		return decode(t, got)
	}
	for played, want := range [][]string{{"getCollectionWorklist", "listDunningRuns"}, {"listOpenItems", "listOpenItems", "listDisputeCases", "listDisputeCases"}} {
		t.Run(fmt.Sprintf("the reads of turn %d", played+1), func(t *testing.T) {
			var got []string
			for _, c := range play(t, []string{worklist}[:played]...).Content {
				got = append(got, c.Name)
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
	t.Run("the recommendations", func(t *testing.T) {
		a := play(t, worklist, "{}")
		if len(a.Content) != 2 {
			t.Fatalf("got %+v, want two recommendations", a.Content)
		}
		wants := []struct{ kind, object, figures, last string }{
			{"wait_for_dispute", o2, "Overdue 400.00 CAD, the oldest item due 2026-12-15, at dunning level 0; 400.00 CAD disputed in open cases. Customer BP2 Bayview.", "This is the try-out's canned answer"},
			{"send_reminder", o1, "Overdue 3050.00 CAD, the oldest item due 2026-12-10, at dunning level 2; 240.00 CAD disputed in open cases. Customer BP1 Northwind (Canada) Ltd.",
				"Draft message: Dear Northwind (Canada) Ltd, 3050.00 CAD of your account is overdue."},
		}
		for i, w := range wants {
			var in struct {
				Body struct {
					ObjectID      string `json:"object_id"`
					Kind, Content string
				}
			}
			if err := json.Unmarshal(a.Content[i].Input, &in); err != nil {
				t.Fatal(err)
			}
			if in.Body.Kind != w.kind || in.Body.ObjectID != w.object {
				t.Errorf("recommendation %d: got %s on %s, want %s on %s", i+1, in.Body.Kind, in.Body.ObjectID, w.kind, w.object)
			}
			if first := strings.Split(in.Body.Content, "\n")[0]; first != w.figures {
				t.Errorf("recommendation %d: got %q, want %q", i+1, first, w.figures)
			}
			if last := lastLine(in.Body.Content); !strings.HasPrefix(last, w.last) {
				t.Errorf("recommendation %d: got its last line %q, want it to start with %q", i+1, last, w.last)
			}
		}
	})
	t.Run("the end", func(t *testing.T) {
		if a := play(t, worklist, "{}", "{}"); a.Stop != "end_turn" {
			t.Errorf("got %+v, want the final text", a)
		}
	})
}

func lastLine(s string) string { return s[strings.LastIndex(s, "\n")+1:] }

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
