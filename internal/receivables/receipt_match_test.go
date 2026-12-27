package receivables_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// matchScene is company 2000 with Northwind's open invoices A 100.00 and
// B 30.00, Contoso's D 60.00, E 20.00 and its credit of 5.00, and two
// receipts the rules leave unmatched: 130.00 (Northwind's two, by a text
// no rule reads) and 55.00 (Contoso's first invoice less its credit: not
// all of its items, nor its oldest debits); the receipt matching agent,
// acting in every company, and its running session.
type matchScene struct {
	env
	contoso        uuid.UUID
	a, b, d, e, cr string
	both, netted   ledger.Entry
	agent          apitest.Client
	session, path  string // the session's id; the path of both's operations
}

func matchSetup(t *testing.T) matchScene {
	t.Helper()
	s := matchScene{env: setup(t)}
	s.contoso = s.partner(t, "BP70000002", "Contoso GmbH", "active", "customer")
	s.companyData(t, s.contoso, "NT30")
	s.BankAccount(t, s.contoso, "DE89370400440532013000", "Contoso Holding")
	s.a, s.b = s.invoiced(t, s.customer, "100.00", "2026-03-10"), s.invoiced(t, s.customer, "30.00", "2026-03-11")
	s.d, s.cr = s.invoiced(t, s.contoso, "60.00", "2026-03-10"), s.credited(t, s.contoso, 500, "2026-03-12")
	s.e = s.invoiced(t, s.contoso, "20.00", "2026-03-15")
	s.both = s.received(t, 13000, "2026-03-20", said{text: "SEPA credit", remittance: "Northwnd, our two March invoices", name: "Northwnd Trading"})
	s.netted = s.received(t, 5500, "2026-03-21", said{text: "SEPA credit", remittance: "Invoice less credit note", iban: "DE89370400440532013000"})
	s.Tenant.AllCompanies(t, s.Tenant.Agent)
	s.agent = s.As(s.Tenant.Agent)
	s.session = s.newSession(t)
	s.path = "/v1/unapplied-receipts/" + s.both.ID.String()
	return s
}

// newSession starts a session of the agent's and returns its id.
func (s matchScene) newSession(t *testing.T) string {
	t.Helper()
	started, _ := s.agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Match a receipt", "model": "erp-default"}`, "")
	return apitest.String(t, started, "id")
}

// candidates reads what the agent reads of the receipt.
func (s matchScene) candidates(t *testing.T, receipt uuid.UUID) map[string]any {
	t.Helper()
	got, _ := s.agent.Must(200, "GET", "/v1/unapplied-receipts/"+receipt.String()+"/match-candidates?legal_entity_id="+s.DE.String(), "", "")
	return got
}

// match is the agent's proposal in the session: the customer, the items,
// a reason and the confidence class medium.
func (s matchScene) match(session string, customer uuid.UUID, items ...string) string {
	return fmt.Sprintf(`{"session_id": %q, "legal_entity_id": %q, "customer_id": %q, "items": [%s], "reason": "The amounts add up to the receipt.",
		"confidence": "medium"}`, session, s.DE, customer, strings.Join(items, ","))
}

// TestReceiptMatchCandidates (V008, the assistant): the agent reads one
// waiting receipt: its amount and date, the statement line's texts and
// the payer's names, the customers the payer is and never the payer's
// account, where the matching stands and, for an unmatched receipt alone,
// the open items it may pay with their customers, a payer's first.
func TestReceiptMatchCandidates(t *testing.T) {
	s := matchSetup(t)
	got := s.candidates(t, s.netted.ID)
	for field, want := range map[string]any{"journal_entry_id": s.netted.ID.String(), "journal_entry_number": s.netted.DocumentNumber,
		"journal_entry_year": float64(2026), "legal_entity_id": s.DE.String(), "posting_date": "2026-03-21", "state": "unmatched",
		"open_items_omitted": float64(0), "open_proposal_id": nil} {
		if got[field] != want {
			t.Errorf("%s: got %v, want %v", field, got[field], want)
		}
	}
	if a := amount(t, got, "amount"); a != "55.00 EUR" {
		t.Errorf("the receipt's amount: got %s, want 55.00 EUR", a)
	}
	if texts := fmt.Sprint(got["remittance_texts"]); texts != "[SEPA credit Invoice less credit note]" {
		t.Errorf("the receipt's texts: got %s, want the line's two", texts)
	}
	if names := fmt.Sprint(got["payer_names"]); names != "[]" {
		t.Errorf("the payer's names: got %s, want none", names)
	}
	payers, _ := got["payer_customers"].([]any)
	if len(payers) != 1 {
		t.Fatalf("the payer's customers: got %v, want one, by its bank account", payers)
	}
	payer, _ := payers[0].(map[string]any)
	if payer["customer_number"] != "BP70000002" {
		t.Errorf("the payer's customer number: got %v, want BP70000002", payer["customer_number"])
	}
	if payer["customer_name"] != "Contoso GmbH" {
		t.Errorf("the payer's customer name: got %v, want Contoso GmbH", payer["customer_name"])
	}
	var open []string
	for _, raw := range got["open_items"].([]any) {
		it, _ := raw.(map[string]any)
		open = append(open, fmt.Sprintf("%v %v %s due %v", it["customer_number"], it["journal_entry_number"], amount(t, it, "amount"), it["net_due_date"]))
	}
	want := []string{"BP70000002 " + s.numberOf(t, s.cr) + " -5.00 EUR due 2026-03-12", "BP70000002 " + s.numberOf(t, s.d) + " 60.00 EUR due 2026-04-09",
		"BP70000002 " + s.numberOf(t, s.e) + " 20.00 EUR due 2026-04-14", "BP70000001 " + s.numberOf(t, s.a) + " 100.00 EUR due 2026-04-09", "BP70000001 " + s.numberOf(t, s.b) + " 30.00 EUR due 2026-04-10"}
	if strings.Join(open, "; ") != strings.Join(want, "; ") {
		t.Errorf("the open items: got %v, want %v", open, want)
	}
	// The payer's account number is no part of the answer, whole or in part.
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"0532013000", "iban", "account"} {
		if strings.Contains(string(raw), part) {
			t.Errorf("the answer: got %s, want nothing of the payer's account (%q)", raw, part)
		}
	}
	if names := fmt.Sprint(s.candidates(t, s.both.ID)["payer_names"]); names != "[Northwnd Trading]" {
		t.Errorf("the payer's names: got %s, want the bank's", names)
	}
	// A receipt the rules explain is theirs, and one with a proposal is a person's: neither lists items.
	byRules := s.received(t, 10000, "2026-03-22", said{text: "Transfer"})
	explained := s.candidates(t, byRules.ID)
	if explained["state"] != "rules" {
		t.Errorf("a receipt the rules explain: got state %v, want rules", explained["state"])
	}
	if items := explained["open_items"].([]any); len(items) != 0 {
		t.Errorf("a receipt the rules explain: got items %v, want none", items)
	}
	run := s.propose(t, byRules.ID)
	got = s.candidates(t, byRules.ID)
	if got["state"] != "proposed" {
		t.Errorf("a receipt with an open proposal: got state %v, want proposed", got["state"])
	}
	if want := proposed(t, run)[byRules.ID.String()]["id"]; got["open_proposal_id"] != want {
		t.Errorf("a receipt with an open proposal: got open proposal %v, want %v", got["open_proposal_id"], want)
	}
	if items := got["open_items"].([]any); len(items) != 0 {
		t.Errorf("a receipt with an open proposal: got items %v, want none", items)
	}
	// The item that proposal names is no candidate of another receipt.
	if n := len(s.candidates(t, s.both.ID)["open_items"].([]any)); n != 4 {
		t.Errorf("candidates beside another receipt's proposal: got %d, want 4", n)
	}
	// A receipt no statement line posted says nothing.
	bare := s.candidates(t, s.receipt(t, 777, "2026-03-23").ID)
	if texts := fmt.Sprint(bare["remittance_texts"]); texts != "[]" {
		t.Errorf("a receipt without a statement line: got texts %s, want none", texts)
	}
	if bare["state"] != "unmatched" {
		t.Errorf("a receipt without a statement line: got state %v, want unmatched", bare["state"])
	}
	query := "/match-candidates?legal_entity_id=" + s.DE.String()
	s.agent.Problem(404, "request.not_found", "GET", "/v1/unapplied-receipts/"+uuid.NewString()+query, "", "")
	s.agent.Problem(404, "request.not_found", "GET", "/v1/unapplied-receipts/"+entryOf(t, s.a).String()+query, "", "")
	s.agent.Problem(422, "request.reference_not_found", "GET", s.path+"/match-candidates?legal_entity_id="+uuid.NewString(), "", "")
	s.agent.Problem(400, "request.invalid_parameter", "GET", s.path+"/match-candidates", "", "")
	none := fixture.New(t)
	none.Problem(403, "identity.permission_missing", "GET", s.path+query, "", "")
}

// TestProposeReceiptMatch (V008, the assistant, acceptance): the agent
// proposes the customer and the items an unmatched receipt pays, in its
// session, as a receipt proposal of rule assistant naming the session and
// the agent; nothing is posted. The same proposal again, delivered twice,
// is the first; a person accepts it, which applies the receipt as any
// proposal's acceptance does.
func TestProposeReceiptMatch(t *testing.T) {
	s := matchSetup(t)
	got, tag := s.agent.Must(201, "POST", s.path+"/proposals", s.match(s.session, s.customer, s.b, s.a), "")
	if want := "assistant medium open BP70000001 130.00 EUR [" + s.numberOf(t, s.a) + ":100.00 EUR " + s.numberOf(t, s.b) + ":30.00 EUR]"; shape(t, got) != want {
		t.Errorf("the proposal: got %s, want %s (its items oldest first)", shape(t, got), want)
	}
	for field, want := range map[string]any{"session_id": s.session, "agent_id": s.Tenant.Agent.ID.String(), "created_by": s.Tenant.Agent.ID.String(),
		"reason": "The amounts add up to the receipt.", "version": float64(1), "receipt_journal_entry_id": s.both.ID.String(), "incoming_payment_id": nil} {
		if got[field] != want {
			t.Errorf("%s: got %v, want %v", field, got[field], want)
		}
	}
	if name, _ := got["agent_name"].(string); name == "" || tag != `"1"` {
		t.Errorf("the proposal: agent named %q, tagged %s, want the agent's name and \"1\"", got["agent_name"], tag)
	}
	if n := s.payments(t); n != 0 {
		t.Errorf("incoming payments applied by proposing: got %d, want 0", n)
	}
	// Delivered twice, in either order of its items: the first, and one proposal.
	for name, body := range map[string]string{"the same again": s.match(s.session, s.customer, s.b, s.a), "its items in another order": s.match(s.session, s.customer, s.a, s.b)} {
		t.Run(name, func(t *testing.T) {
			again, _ := s.agent.In(t).Must(200, "POST", s.path+"/proposals", body, "")
			if again["id"] != got["id"] {
				t.Errorf("got proposal %v, want the first, %v", again["id"], got["id"])
			}
		})
	}
	var made, audited int
	var actor, detail string
	pgtest.Scan(t, `SELECT count(*) FROM receivables.receipt_proposal WHERE tenant_id = $1`, []any{s.Tenant.ID}, &made)
	pgtest.Scan(t, `SELECT count(*), min(actor_kind), min(detail->>'session_id') FROM audit.audit_event WHERE tenant_id = $1
		AND action = 'receivables.receipt_proposal.propose' AND object_id = $2 AND actor_id = $3`, []any{s.Tenant.ID, got["id"], s.Tenant.Agent.ID}, &audited, &actor, &detail)
	if made != 1 {
		t.Errorf("after three deliveries: got %d proposals, want 1", made)
	}
	if audited != 1 {
		t.Errorf("after three deliveries: got %d audit records, want 1", audited)
	}
	if actor != "agent" {
		t.Errorf("the audit record's actor: got %s, want agent", actor)
	}
	if detail != s.session {
		t.Errorf("the audit record's session: got %s, want %s", detail, s.session)
	}
	// A person reads it as any proposal and accepts it: the receipt is applied.
	read, _ := s.Must(200, "GET", "/v1/receipt-proposals/"+fmt.Sprint(got["id"]), "", "")
	for field, want := range map[string]any{"rule": "assistant", "session_id": s.session, "agent_name": got["agent_name"]} {
		if read[field] != want {
			t.Errorf("read by a person, %s: got %v, want %v", field, read[field], want)
		}
	}
	s.agent.Problem(403, "identity.agent_not_allowed", "POST", "/v1/receipt-proposals/"+fmt.Sprint(got["id"])+":acceptProposal", `{}`, `"1"`)
	accepted, _ := s.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(got["id"])+":acceptProposal", `{"posting_date": "2026-03-25"}`, `"1"`)
	for field, want := range map[string]any{"status": "accepted", "decided_by": s.Tenant.Human.ID.String(), "session_id": s.session} {
		if accepted[field] != want {
			t.Errorf("accepted, %s: got %v, want %v", field, accepted[field], want)
		}
	}
	if n := s.payments(t); n != 1 {
		t.Errorf("accepted: got %d payments, want 1", n)
	}
	// The session's proposal answers again as it is now, though the receipt is applied; another receipt's is not found.
	if again, _ := s.agent.Must(200, "POST", s.path+"/proposals", s.match(s.session, s.customer, s.a, s.b), ""); again["status"] != "accepted" {
		t.Errorf("the same proposal after its acceptance: got %v, want the accepted proposal", again["status"])
	}
	s.agent.Problem(404, "request.not_found", "POST", s.path+"/proposals", s.match(s.newSession(t), s.customer, s.a, s.b), "")
}

// TestProposeReceiptMatchRefusals: a proposal is made in the agent's own
// running session, for a waiting receipt the rules leave unmatched and
// without an open proposal, of ordinary open items of one customer that
// no other proposal names and that add up to the receipt exactly; what a
// person rejected is not proposed again.
func TestProposeReceiptMatchRefusals(t *testing.T) {
	s := matchSetup(t)
	propose := s.path + "/proposals"
	unknown := itemRef(uuid.NewString(), 1)
	for _, c := range []struct {
		name         string
		status       int
		code, body   string
		field, fcode string
	}{
		{"items short of the receipt", 422, "receivables.proposal_not_exact", s.match(s.session, s.customer, s.a), "items", "invalid"},
		{"another customer's item", 422, "receivables.proposal_item_not_open", s.match(s.session, s.customer, s.a, s.d), "items[1]", "not_open"},
		{"an item that is not open", 422, "receivables.proposal_item_not_open", s.match(s.session, s.customer, unknown), "items[0]", "not_open"},
		{"an item named twice", 422, "request.validation_failed", s.match(s.session, s.customer, s.a, s.a), "items[1]", "invalid"},
		{"a blank reason", 422, "request.validation_failed", strings.Replace(s.match(s.session, s.customer, s.a, s.b), "The amounts add up to the receipt.", " ", 1),
			"reason", "invalid"},
		{"a confidence that is no class", 422, "request.validation_failed", strings.Replace(s.match(s.session, s.customer, s.a, s.b), "medium", "certain", 1),
			"confidence", "invalid"},
		{"a session that is none", 422, "request.reference_not_found", s.match(uuid.NewString(), s.customer, s.a, s.b), "session_id", ""},
		{"a company that is none", 422, "request.reference_not_found", strings.Replace(s.match(s.session, s.customer, s.a, s.b), s.DE.String(), uuid.NewString(), 1),
			"legal_entity_id", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := s.agent.In(t).Problem(c.status, c.code, "POST", propose, c.body, "")
			errs, _ := got["errors"].([]any)
			if len(errs) == 0 {
				t.Fatalf("got %v, want a field error naming %s", got, c.field)
			}
			first, _ := errs[0].(map[string]any)
			if first["field"] != c.field || (c.fcode != "" && first["code"] != c.fcode) {
				t.Errorf("got field error %v, want %s %s", first, c.field, c.fcode)
			}
		})
	}
	s.agent.Problem(404, "request.not_found", "POST", "/v1/unapplied-receipts/"+uuid.NewString()+"/proposals", s.match(s.session, s.customer, s.a, s.b), "")
	s.Problem(403, "agents.not_your_session", "POST", propose, s.match(s.session, s.customer, s.a, s.b), "")
	ended := s.newSession(t)
	s.agent.Must(200, "POST", "/v1/agent-sessions/"+ended+":end", `{"status": "completed", "input_tokens": 0, "output_tokens": 0}`, `"1"`)
	s.agent.Problem(409, "agents.session_ended", "POST", propose, s.match(ended, s.customer, s.a, s.b), "")
	fixture.New(t).Problem(403, "identity.permission_missing", "POST", propose, s.match(s.session, s.customer, s.a, s.b), "")
	if n := s.proposals(t); n != 0 {
		t.Fatalf("proposals after the refusals: got %d, want 0", n)
	}

	// Contoso's invoice less its credit explains the second receipt; while that proposal is open, its items are no other receipt's.
	netted, _ := s.agent.Must(201, "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(s.session, s.contoso, s.d, s.cr), "")
	if got := s.agent.Problem(422, "receivables.proposal_item_not_open", "POST", propose, s.match(s.session, s.contoso, s.d, s.cr), ""); !strings.Contains(fmt.Sprint(got["errors"]), "in_proposal") {
		t.Errorf("items another receipt's open proposal names: got %v, want in_proposal", got["errors"])
	}
	other := s.newSession(t)
	s.agent.Problem(409, "receivables.receipt_has_proposal", "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(other, s.contoso, s.d, s.cr), "")
	s.agent.Problem(409, "receivables.receipt_has_proposal", "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(s.session, s.contoso, s.d), "")

	// A person rejects it: the same is not proposed again, by any session but the one that made it, which finds it as it is.
	s.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(netted["id"])+":rejectProposal", `{"reason": "The credit is disputed."}`, `"1"`)
	s.agent.Problem(409, "receivables.proposal_rejected_before", "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(other, s.contoso, s.cr, s.d), "")
	if again, _ := s.agent.Must(200, "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(s.session, s.contoso, s.d, s.cr), ""); again["status"] != "rejected" {
		t.Errorf("the session's own rejected proposal: got %v, want it answered as rejected", again["status"])
	}
	if got := s.candidates(t, s.netted.ID); got["state"] != "unmatched" {
		t.Errorf("after the rejection: got state %v, want unmatched", got["state"])
	}

	// An invoice of the first receipt's amount: the rules explain it now, and the assistant leaves it to them.
	s.invoiced(t, s.contoso, "130.00", "2026-03-12")
	s.agent.Problem(409, "receivables.receipt_for_rules", "POST", propose, s.match(other, s.customer, s.a, s.b), "")
	// The rules' open proposal is the receipt's: no second.
	s.propose(t, s.both.ID)
	s.agent.Problem(409, "receivables.receipt_has_proposal", "POST", propose, s.match(other, s.customer, s.a, s.b), "")
}

// proposals counts the tenant's receipt proposals.
func (e env) proposals(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM receivables.receipt_proposal WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	return n
}

// TestReceiptMatchDatabaseFailures: every database failure of the
// agent's two operations is reported, none hidden.
func TestReceiptMatchDatabaseFailures(t *testing.T) {
	s := matchSetup(t)
	h := endpoints(t)
	// A rejected proposal and an open one of the rules beside the receipts, so every read finds rows.
	first, _ := s.agent.Must(201, "POST", "/v1/unapplied-receipts/"+s.netted.ID.String()+"/proposals", s.match(s.session, s.contoso, s.d, s.cr), "")
	s.Must(200, "POST", "/v1/receipt-proposals/"+fmt.Sprint(first["id"])+":rejectProposal", `{"reason": "No"}`, `"1"`)
	s.propose(t, s.received(t, 6000, "2026-03-22", said{text: "Transfer"}).ID)
	session := uuid.MustParse(s.session)
	items := []gen.ReceiptMatchProposalItemInput{{FiscalYear: 2026, JournalEntryID: entryOf(t, s.a), LineNo: 1}, {FiscalYear: 2026, JournalEntryID: entryOf(t, s.b), LineNo: 1}}
	calls := map[string]func(ctx context.Context) error{
		"candidates": func(ctx context.Context) error {
			_, err := h.GetReceiptMatchCandidates(ctx, gen.GetReceiptMatchCandidatesParams{ID: s.both.ID, LegalEntityID: s.DE})
			return err
		},
		"propose": func(ctx context.Context) error {
			_, err := h.ProposeReceiptMatch(ctx, &gen.ReceiptMatchProposalInput{SessionID: session, LegalEntityID: s.DE, CustomerID: s.customer, Items: items,
				Reason: "The two March invoices.", Confidence: "low"}, gen.ProposeReceiptMatchParams{ID: s.both.ID})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, s.Tenant, s.Tenant.Agent, name, call)
		})
	}
	// The proposal made before, to find again: its reads fail too.
	made, _ := s.agent.Must(201, "POST", s.path+"/proposals", s.match(s.session, s.customer, s.a, s.b), "")
	t.Run("propose again", func(t *testing.T) {
		apitest.EveryFailure(t, s.Tenant, s.Tenant.Agent, "propose again", calls["propose"])
	})
	t.Run("get the assistant's", func(t *testing.T) {
		apitest.EveryFailure(t, s.Tenant, s.Tenant.Agent, "get", func(ctx context.Context) error {
			_, err := h.GetReceiptProposal(ctx, gen.GetReceiptProposalParams{ID: uuid.MustParse(fmt.Sprint(made["id"]))})
			return err
		})
	})
}
