package ledger_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Changing and cancelling parked entries (T35d): only the owner does,
// while the entry is parked.

// colleague is another person of the tenant with the same roles and
// companies as its human.
func (e env) colleague(tb testing.TB) env {
	tb.Helper()
	other := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	other.Subject = "human|" + other.ID.String()
	pgtest.Exec(tb, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'Colleague', 'active', $2, $2)`, e.ten.ID, other.ID, pgtest.Issuer(tb), other.Subject)
	pgtest.Exec(tb, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		SELECT $1, gen_random_uuid(), $2, role_id, current_date - 1, $2 FROM identity.principal_role WHERE principal_id = $3`, e.ten.ID, other.ID, e.ten.Human.ID)
	e.ten.AllCompanies(tb, other)
	e.As = other
	return e
}

// parked parks an entry of 2000 as e's principal and returns its path.
func (e env) parked(tb testing.TB) string {
	tb.Helper()
	bank, revenue := e.account(tb, "2000", "100000"), e.account(tb, "2000", "400000")
	pe, _ := e.Must(201, "POST", "/v1/parked-journal-entries", entry(e.de, "2026-03-15", "EUR", line{bank, "10.00", ""}, line{revenue, "-10.00", ""}), "")
	return "/v1/parked-journal-entries/" + pe["id"].(string)
}

func lines(a, b string, amounts ...string) string {
	out := ""
	for i, amount := range amounts {
		account := a
		if i%2 == 1 {
			account = b
		}
		if out != "" {
			out += ", "
		}
		out += fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}}`, account, amount)
	}
	return `"lines": [` + out + `]`
}

func TestChangeParkedEntry(t *testing.T) {
	e := setup(t)
	bank, revenue := e.account(t, "2000", "100000"), e.account(t, "2000", "400000")
	path := e.parked(t)
	got, tag := e.Must(200, "PATCH", path, `{"header_text": "Accrual", "reference": "R-1", `+lines(bank, revenue, "5.00", "-2.00", "-3.00")+`}`, `"1"`)
	want(t, "changed entry", got, map[string]any{"header_text": "Accrual", "reference": "R-1", "version": float64(2), "status": "parked"})
	if tag != `"2"` {
		t.Errorf("changed ETag: got %s, want \"2\"", tag)
	}
	if got := amounts(t, got, "amount"); got != "5.00,-2.00,-3.00" {
		t.Errorf("changed lines: got %s, want 5.00,-2.00,-3.00", got)
	}
	// Fewer lines remove the rest; null clears; absent fields stay.
	got, _ = e.Must(200, "PATCH", path, `{"reference": null, `+lines(bank, revenue, "7.00", "-7.00")+`}`, `"2"`)
	want(t, "changed again", got, map[string]any{"header_text": "Accrual", "reference": nil, "posting_date": "2026-03-15"})
	if got := amounts(t, got, "amount"); got != "7.00,-7.00" {
		t.Errorf("shortened lines: got %s, want 7.00,-7.00", got)
	}
	// More lines bring removed numbers back, with what they now say.
	grown := `{"lines": [{"account_id": "` + bank + `", "amount": {"amount": "4.00", "currency": "EUR"}},
		{"account_id": "` + revenue + `", "amount": {"amount": "-1.00", "currency": "EUR"}},
		{"account_id": "` + bank + `", "amount": {"amount": "-3.00", "currency": "EUR"}, "quantity": {"value": "2", "unit": "EA"}}]}`
	got, _ = e.Must(200, "PATCH", path, grown, `"3"`)
	if got := amounts(t, got, "amount"); got != "4.00,-1.00,-3.00" {
		t.Errorf("grown lines: got %s, want 4.00,-1.00,-3.00", got)
	}
	var live int
	pgtest.Scan(t, `SELECT count(*) FROM ledger.parked_entry_line WHERE parked_entry_id = $1 AND NOT is_removed`,
		[]any{uuid.MustParse(got["id"].(string))}, &live)
	if live != 3 {
		t.Errorf("live lines: got %d, want 3", live)
	}
	// Line 3 comes back without the quantity it had.
	e.Must(200, "PATCH", path, `{`+lines(bank, revenue, "4.00", "-1.00", "-3.00")+`}`, `"4"`)
	var unit *string
	pgtest.Scan(t, `SELECT uom_code FROM ledger.parked_entry_line WHERE parked_entry_id = $1 AND line_no = 3`,
		[]any{uuid.MustParse(got["id"].(string))}, &unit)
	if unit != nil {
		t.Errorf("line 3 unit after its reuse: got %s, want none", *unit)
	}
	got, _ = e.Must(200, "PATCH", path, `{`+lines(bank, revenue, "7.00", "-7.00")+`}`, `"5"`)
	if got := amounts(t, got, "amount"); got != "7.00,-7.00" {
		t.Errorf("shortened again: got %s, want 7.00,-7.00", got)
	}
	got, _ = e.Must(200, "PATCH", path, `{"posting_date": "2026-04-01", "document_date": "2026-03-31", "document_type": "AB"}`, `"6"`)
	want(t, "redated", got, map[string]any{"posting_date": "2026-04-01", "document_date": "2026-03-31", "document_type": "AB"})
	if got := amounts(t, got, "amount"); got != "7.00,-7.00" {
		t.Errorf("lines kept: got %s, want 7.00,-7.00", got)
	}
	e.Problem(412, "request.version_mismatch", "PATCH", path, `{"header_text": "x"}`, `"1"`)
	e.Problem(422, "ledger.currency_mismatch", "PATCH", path, `{"currency": "USD"}`, `"7"`)
	e.Problem(422, "ledger.unbalanced", "PATCH", path, `{`+lines(bank, revenue, "7.00", "-6.00")+`}`, `"7"`)
	e.Problem(404, "request.not_found", "PATCH", "/v1/parked-journal-entries/"+uuid.NewString(), `{"header_text": "x"}`, `"1"`)
	stranger := e.Client // the agent, without company access here
	stranger.As = e.ten.Agent
	stranger.Problem(404, "request.not_found", "PATCH", path, `{"header_text": "x"}`, `"7"`)
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'ledger.parked_entry.update'`, []any{e.ten.ID}, &audited)
	if audited != 6 {
		t.Errorf("audit records of changes: got %d, want 6", audited)
	}
	var fields string
	pgtest.Scan(t, `SELECT detail->>'fields' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'ledger.parked_entry.update' ORDER BY occurred_at, seq LIMIT 1`,
		[]any{e.ten.ID}, &fields)
	if fields != `["reference", "header_text", "lines"]` {
		t.Errorf("first change's fields: got %s, want reference, header_text and lines", fields)
	}
	// A change is not a status change: only parking published.
	if changed := events(t, e.ten, "parked_journal_entry_changed"); len(changed) != 1 {
		t.Errorf("parked events: got %d, want 1", len(changed))
	}
}

func TestCancelParkedEntry(t *testing.T) {
	e := setup(t)
	path := e.parked(t)
	bank, revenue := e.account(t, "2000", "100000"), e.account(t, "2000", "400000")
	e.Must(200, "PATCH", path, `{`+lines(bank, revenue, "25.00", "-25.00")+`}`, `"1"`)
	got, tag := e.Must(200, "POST", path+":cancel", `{"reason": "Duplicate"}`, `"2"`)
	want(t, "cancelled entry", got, map[string]any{"status": "cancelled", "version": float64(3)})
	var reason string
	pgtest.Scan(t, `SELECT detail->>'reason' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'ledger.parked_entry.cancel'`, []any{e.ten.ID}, &reason)
	if reason != "Duplicate" {
		t.Errorf("cancel reason audited: got %q, want Duplicate", reason)
	}
	e.Problem(409, "ledger.invalid_parked_status", "POST", path+":cancel", `{"reason": "Again"}`, tag)
	e.Problem(409, "ledger.invalid_parked_status", "PATCH", path, `{"header_text": "x"}`, tag)
	changed := events(t, e.ten, "parked_journal_entry_changed")
	if len(changed) != 2 {
		t.Fatalf("parked events: got %d, want 2", len(changed))
	}
	want(t, "cancel event", changed[1], map[string]any{"status": "cancelled", "previous_status": "parked"})
	want(t, "cancel event amount", changed[1]["amount"].(map[string]any), map[string]any{"amount": "25.00", "currency": "EUR"})
}

// TestParkedEntryOwners: a person's entry is theirs alone; an agent's
// proposal waits for a person, who takes it on by changing or cancelling
// it; no agent changes or cancels it, the one that parked it included
// (ADR-0058 §12, PO 2026-11-30).
func TestParkedEntryOwners(t *testing.T) {
	e := setup(t)
	colleague, agent := e.colleague(t), e.asAgent(t)
	mine := e.parked(t)
	for name, c := range map[string]env{"another person": colleague, "an agent": agent} {
		t.Run(name, func(t *testing.T) {
			c := c.in(t)
			c.Problem(403, "ledger.not_entry_owner", "PATCH", mine, `{"header_text": "x"}`, `"1"`)
			c.Problem(403, "ledger.not_entry_owner", "POST", mine+":cancel", `{"reason": "r"}`, `"1"`)
		})
	}
	proposal := agent.parked(t)
	for name, c := range map[string]env{"the agent that parked it": agent, "another agent": e.otherAgent(t, "controlling")} {
		t.Run(name, func(t *testing.T) {
			c := c.in(t)
			c.Problem(403, "ledger.proposal_decided_by_person", "PATCH", proposal, `{"header_text": "Agent's own"}`, `"1"`)
			c.Problem(403, "ledger.proposal_decided_by_person", "POST", proposal+":cancel", `{"reason": "Superseded"}`, `"1"`)
		})
	}
	got, _ := e.Must(200, "GET", proposal, "", "")
	want(t, "the proposal after the agents' attempts", got, map[string]any{"status": "parked", "owner_id": nil, "version": float64(1), "header_text": nil})
	other := e.Client
	other.As = e.ten.Service
	e.ten.AllCompanies(t, e.ten.Service)
	other.Problem(403, "ledger.not_entry_owner", "PATCH", proposal, `{"header_text": "x"}`, `"1"`)
	got, _ = e.Must(200, "PATCH", proposal, `{"header_text": "Taken on"}`, `"1"`)
	want(t, "taken on", got, map[string]any{"owner_id": e.ten.Human.ID.String(), "created_by_kind": "agent"})
	var takenOn string
	pgtest.Scan(t, `SELECT detail->>'taken_on' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'ledger.parked_entry.update'
		AND object_id = $2 AND actor_id = $3`, []any{e.ten.ID, uuid.MustParse(proposal[len("/v1/parked-journal-entries/"):]), e.ten.Human.ID}, &takenOn)
	if takenOn != "true" {
		t.Errorf("taking on audited: got %q, want true", takenOn)
	}
	// Taken on, it is the person's entry, no longer a proposal.
	agent.Problem(403, "ledger.not_entry_owner", "PATCH", proposal, `{"header_text": "x"}`, `"2"`)
	colleague.Problem(403, "ledger.not_entry_owner", "POST", proposal+":cancel", `{"reason": "r"}`, `"2"`)
	// A person cancelling a proposal takes it on too.
	rejected := agent.parked(t)
	got, _ = colleague.Must(200, "POST", rejected+":cancel", `{"reason": "Not needed"}`, `"1"`)
	want(t, "proposal cancelled", got, map[string]any{"status": "cancelled", "owner_id": colleague.As.ID.String()})
}

// TestProposalDecidedByPerson: each kind of agent that parks entries, the
// close agent (accruals, ADR-0058 §8), the controlling agent (repostings,
// ADR-0050 §12) and the tax agent (adjustments), is refused changing and
// cancelling the entry it parked, through the API with its own token and
// at level 2; a person then decides it (ADR-0058 §12, PO 2026-11-30).
func TestProposalDecidedByPerson(t *testing.T) {
	e := setup(t)
	for _, kind := range []string{"close", "controlling", "tax"} {
		t.Run(kind, func(t *testing.T) {
			agent := e.otherAgent(t, kind).in(t)
			proposal := agent.parked(t)
			agent.Problem(403, "ledger.proposal_decided_by_person", "PATCH", proposal, `{"header_text": "Changed by the agent"}`, `"1"`)
			agent.Problem(403, "ledger.proposal_decided_by_person", "POST", proposal+":cancel", `{"reason": "Withdrawn by the agent"}`, `"1"`)
			got, _ := e.in(t).Must(200, "POST", proposal+":cancel", `{"reason": "Not needed"}`, `"1"`)
			want(t, "the person's decision", got, map[string]any{"status": "cancelled", "owner_id": e.ten.Human.ID.String(), "created_by_kind": "agent"})
		})
	}
}

// otherAgent is another agent of the tenant, of the agent type kind, with
// the same roles, level and companies as its agent.
func (e env) otherAgent(tb testing.TB, kind string) env {
	tb.Helper()
	other := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "agent"}
	other.Subject = "agent|" + other.ID.String()
	pgtest.Exec(tb, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
		VALUES ($1, $2, 'agent', $3, $4, 'Other agent', 'active', $5, $5)`, e.ten.ID, other.ID, pgtest.Issuer(tb), other.Subject, e.ten.Human.ID)
	pgtest.Exec(tb, `INSERT INTO identity.agent_profile (tenant_id, principal_id, autonomy_level, model, description, agent_type, created_by, updated_by)
		SELECT tenant_id, $2, autonomy_level, model, 'Other agent', $3, $4, $4 FROM identity.agent_profile WHERE principal_id = $1`,
		e.ten.Agent.ID, other.ID, kind, e.ten.Human.ID)
	pgtest.Exec(tb, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		SELECT $1, gen_random_uuid(), $2, role_id, current_date - 1, $3 FROM identity.principal_role WHERE principal_id = $4`, e.ten.ID, other.ID, e.ten.Human.ID, e.ten.Agent.ID)
	e.ten.AllCompanies(tb, other)
	e.As = other
	return e
}

// TestChangeWaitsForTheEntry: a change reads the entry FOR UPDATE, so one
// that waited for another sees its version and is refused rather than
// writing over it.
func TestChangeWaitsForTheEntry(t *testing.T) {
	e := setup(t)
	path := e.parked(t)
	id := uuid.MustParse(path[len("/v1/parked-journal-entries/"):])
	admin := pgtest.Admin(t)
	tx, err := admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var pid int32
	if err := tx.QueryRow(context.Background(), `SELECT pg_backend_pid() FROM ledger.parked_entry WHERE id = $1 FOR UPDATE`, id).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		code, _, _ := e.Do("PATCH", path, `{"header_text": "Mine"}`, `"1"`)
		done <- code
	}()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var n int
		pgtest.Scan(t, `SELECT count(*) FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, []any{pid}, &n)
		return n > 0
	}, "the change to wait for the entry")
	if _, err := tx.Exec(context.Background(), `UPDATE ledger.parked_entry SET header_text = 'Theirs', version = version + 1 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 412 {
		t.Errorf("change after another: got %d, want 412", code)
	}
}
