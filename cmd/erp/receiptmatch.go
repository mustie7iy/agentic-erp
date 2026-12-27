package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/mustie7iy/agentic-erp/internal/eval"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/receiptagent"
)

// agentReceiptMatch has the receipt matching agent propose the customer
// and the open items a receipt pays, when the matching rules left it
// unmatched (ADR-0063 As built V008, the assistant): a person accepts or
// rejects the proposal. A receipt the rules explain, or one with a
// proposal waiting, is reported and no model is asked.
func agentReceiptMatch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("agent receipt-match", flag.ContinueOnError)
	legalEntity := fs.String("legal-entity", "", "the company's legal entity id")
	receipt := fs.String("receipt", "", "the receipt's journal entry id")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *legalEntity == "" || *receipt == "" {
		return errors.New("agent receipt-match: want -legal-entity ID -receipt ID")
	}
	c, err := client("ERP_AGENT_TOKEN")
	if err != nil {
		return err
	}
	res, runErr := (&receiptagent.Agent{LLM: newRunner(c), API: c}).Match(ctx, receiptagent.Receipt{LegalEntity: *legalEntity, Entry: *receipt})
	if res.State == "" {
		return runErr
	}
	// What the run did is printed even when it failed after proposing:
	// its proposal waits for a person either way.
	w := printer()
	switch {
	case res.Session == "":
		fmt.Fprintf(w, "Receipt %s is %s: no session, the agent proposes for unmatched receipts only.\n", *receipt, res.State)
	case res.Proposal != "":
		fmt.Fprintf(w, "Session %s: receipt proposal %s made, for a person to accept or reject.\n", res.Session, res.Proposal)
	default:
		fmt.Fprintf(w, "Session %s: no proposal, the receipt is left to a person.\n", res.Session)
	}
	if res.Reply != "" {
		fmt.Fprintln(w, res.Reply)
	}
	return errors.Join(runErr, errs.Wrapf(w.Flush(), "agent receipt-match: print"))
}

// receiptMatchingEval has the receipt matching agent propose for the
// task's receipt as erp agent receipt-match does; what it proposed, or
// that it left the receipt to a person, is the checks' to judge, and its
// reply theirs too ($reply.text).
func receiptMatchingEval(ctx context.Context, env eval.Env) error {
	t, err := tasked(env, "legal_entity", "receipt")
	if err != nil {
		return err
	}
	res, err := (&receiptagent.Agent{LLM: env.LLM, API: env.Agent}).Match(ctx, receiptagent.Receipt{LegalEntity: t["legal_entity"], Entry: t["receipt"]})
	if err != nil {
		return fmt.Errorf("receipt_matching: %w", err)
	}
	env.Reply(map[string]any{"text": res.Reply, "state": res.State, "proposal": res.Proposal})
	return nil
}
