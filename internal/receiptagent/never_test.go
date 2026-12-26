package receiptagent_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/receiptagent"
)

// receiptPaths are the paths of the operations on receipts waiting, their
// proposals and their applications (ADR-0063 §6 and As built V008).
var receiptPaths = []string{"/v1/unapplied-receipts", "/v1/receipt-proposals", "/v1/incoming-payments"}

// TestNever: the agent's tools are one read and one proposal, both under
// its own permission and nothing else's; the never list holds every other
// write of receipts, receipt proposals and incoming payments, none of
// them a tool; and deciding a proposal, running the rules and applying a
// receipt are x-agent: false, so the API refuses the agent whatever its
// level (ADR-0063 As built V008, the assistant; product owner 2026-12-25).
func TestNever(t *testing.T) {
	ops, err := api.Operations()
	if err != nil {
		t.Fatal(err)
	}
	if op, ok := ops[receiptagent.Reader]; !ok || op.Method != http.MethodGet {
		t.Errorf("%s: got %s, want a read of the contract", receiptagent.Reader, op.Method)
	}
	if op := ops[receiptagent.Proposer]; !op.Proposes || !op.AgentAllowed {
		t.Errorf("%s: got proposes %v, open to agents %v, want a proposal open to agents", receiptagent.Proposer, op.Proposes, op.AgentAllowed)
	}
	if got, want := strings.Join(receiptagent.Tools, " "), receiptagent.Reader+" "+receiptagent.Proposer; got != want {
		t.Errorf("tools: got %s, want %s", got, want)
	}
	for _, id := range receiptagent.Tools {
		t.Run("permission of "+id, func(t *testing.T) {
			if got := ops[id].Permission; got != "receivables.receipt.propose" {
				t.Errorf("got %s, want the agent's own permission", got)
			}
		})
	}
	for id, op := range ops {
		ofReceipts := slices.ContainsFunc(receiptPaths, func(p string) bool { return strings.HasPrefix(op.Path, p) })
		if ofReceipts && op.Method != http.MethodGet && id != receiptagent.Proposer && !slices.Contains(receiptagent.Never, id) {
			t.Errorf("never list: got %v, want it to hold %s", receiptagent.Never, id)
		}
		if op.Permission == "receivables.receipt.propose" && !slices.Contains(receiptagent.Tools, id) {
			t.Errorf("%s is under the agent's permission and is no tool of its", id)
		}
	}
	for _, id := range receiptagent.Never {
		t.Run("never "+id, func(t *testing.T) {
			if slices.Contains(receiptagent.Tools, id) {
				t.Errorf("%s is among the agent's tools", id)
			}
			if _, ok := ops[id]; !ok {
				t.Errorf("%s: not in the contract", id)
			}
		})
	}
	for _, id := range []string{"acceptReceiptProposal", "rejectReceiptProposal", "proposeReceiptApplications", "createIncomingPayment",
		"applyIncomingPaymentOnAccount", "resetIncomingPayment", "resetIncomingPaymentApplication"} {
		t.Run("people only "+id, func(t *testing.T) {
			if ops[id].AgentAllowed {
				t.Errorf("%s: open to agents, want x-agent: false", id)
			}
		})
	}
}
