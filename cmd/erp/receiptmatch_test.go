package main

import (
	"context"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/eval"
	"github.com/mustie7iy/agentic-erp/internal/llm"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
)

// TestAgentReceiptMatch: erp agent receipt-match needs -legal-entity and
// -receipt, reads the receipt, runs the receipt matching agent's session
// for an unmatched one and prints the proposal it made, or that it made
// none, and the model's reply, also when the run failed after starting
// its session; a receipt the rules explain is reported without a session
// (ADR-0063 As built V008, the assistant).
func TestAgentReceiptMatch(t *testing.T) {
	t.Chdir(t.TempDir())
	model(t)
	fakeAPI(t, routes{})
	fails(t, "flag provided", "agent", "receipt-match", "-x")
	fails(t, "want -legal-entity ID -receipt ID", "agent", "receipt-match", "-legal-entity", "le")
	fails(t, "want -legal-entity ID -receipt ID", "agent", "receipt-match", "-receipt", "r1")
	fails(t, "404", "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	unmatched := sessionRoutes(routes{"GET /v1/unapplied-receipts/r1/match-candidates": {ok(`{"journal_entry_id": "r1", "state": "unmatched", "open_items": []}`)},
		"POST /v1/unapplied-receipts/r1/proposals": {reply{201, `{"id": "p1", "status": "open", "rule": "assistant"}`}}})
	fakeAPI(t, unmatched)
	model(t, llmtest.Tool("getReceiptMatchCandidates", map[string]any{"id": "r1", "legal_entity_id": "le"}),
		llmtest.Tool("proposeReceiptMatch", map[string]any{"id": "r1", "body": map[string]any{"session_id": agentSession, "legal_entity_id": "le",
			"customer_id": "c1", "items": []any{map[string]any{"fiscal_year": 2026, "journal_entry_id": "e1", "line_no": 1}}, "reason": "The one invoice.",
			"confidence": "low"}}),
		llmtest.Final("Proposed the invoice; a person decides."))
	got := must(t, "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	if want := "Session " + agentSession + ": receipt proposal p1 made, for a person to accept or reject.\nProposed the invoice; a person decides.\n"; got != want {
		t.Errorf("agent receipt-match: got %q, want %q", got, want)
	}
	model(t, llmtest.Final("Nothing adds up."))
	got = must(t, "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	if want := "Session " + agentSession + ": no proposal, the receipt is left to a person.\nNothing adds up.\n"; got != want {
		t.Errorf("agent receipt-match without a proposal: got %q, want %q", got, want)
	}
	model(t, llmtest.Final("Nothing."))
	printFails(t, "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	model(t)
	// A failed run still names its session, then fails.
	fails(t, "Session "+agentSession+": no proposal, the receipt is left to a person.", "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	fails(t, "500", "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	fakeAPI(t, routes{"GET /v1/unapplied-receipts/r1/match-candidates": {ok(`{"journal_entry_id": "r1", "state": "rules", "open_items": []}`)}})
	got = must(t, "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
	if want := "Receipt r1 is rules: no session, the agent proposes for unmatched receipts only.\n"; got != want {
		t.Errorf("agent receipt-match on a receipt the rules explain: got %q, want %q", got, want)
	}
	fakeAPI(t, routes{}, "ERP_AGENT_TOKEN", "")
	fails(t, "ERP_AGENT_TOKEN is not set", "agent", "receipt-match", "-legal-entity", "le", "-receipt", "r1")
}

// TestReceiptMatchingEvalFailures: a task without its company or its
// receipt, and an API that is not there, fail the case before anything
// is graded.
func TestReceiptMatchingEvalFailures(t *testing.T) {
	gone := &apitools.Client{BaseURL: "http://127.0.0.1:1", Token: "t"}
	for name, task := range map[string]map[string]any{
		"without a receipt": {"legal_entity": "le"},
		"without a company": {"receipt": "r1"},
		"without its API":   {"legal_entity": "le", "receipt": "r1"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := receiptMatchingEval(context.Background(), eval.Env{Agent: gone, LLM: &llm.Runner{}, Task: task}); err == nil {
				t.Error("got no error")
			}
		})
	}
}
