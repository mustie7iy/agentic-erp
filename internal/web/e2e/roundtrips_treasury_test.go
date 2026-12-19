package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The round trips of finance's treasury forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16: the form ledger): the reconciler's decisions on a
// bank statement's lines, each form filled in as the statement's page
// draws it, sent wrong once and then right, its result read on the
// statement (or the audit history), on the house bank's reconciliation
// report, whose rows are the lines as decided (the statements' list
// shows only a statement's status, which a line's decision leaves as it
// was), and through the API. The lines' forms have no id: each is the
// first the page draws posted to its path, as the lines stand when it is
// sent.

// TestRoundTripsOfAStatementsLines: the agent's proposals decided, line
// 4's rejected with its reason (refused without one) and line 5's
// accepted with a comment (refused for one too long); the incoming
// payment of line 2 excluded with its reason (refused without one), then,
// the person thinking again, matched to the incoming payments' clearing
// account with its reason (refused without one, the choice kept) and
// posted on a date after its booking with its reason (refused for a
// date that is none).
func TestRoundTripsOfAStatementsLines(t *testing.T) {
	endToEnd(t)
	b := newBank(t, false)
	b.f.Tenant.Grant(t, "audit.event.read", b.f.Approver)
	v := visiting(t, b.stack)
	page := statementPage(b.statement)
	// What the API holds of a line: its status and its matches, whether a
	// person's reason holds what they typed (an accepted proposal's
	// begins with the agent's) and the posting's reason.
	line := func(no int, typed string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			code, st := apiRead(t, b.stack, b.ten.Human, "/v1/bank-statements/"+b.statement.String())
			if code != http.StatusOK {
				return fmt.Sprintf("status=%d", code)
			}
			ls, _ := st["lines"].([]any) // a statement without lines holds none
			out := []string{fmt.Sprint(lineStatus(ls, no))}
			for _, m := range apiItems(t, b.stack, b.ten.Human, "/v1/bank-statements/"+b.statement.String()+"/matches?page_size=100") {
				switch {
				case fmt.Sprint(m["line_no"]) != fmt.Sprint(no):
				case m["kind"] == "agent":
					out = append(out, fmt.Sprintf("agent %v %v", m["status"], m["outcome"]))
				default:
					out = append(out, fmt.Sprintf("%v %v typed=%v %v %v", m["kind"], m["status"], strings.Contains(fmt.Sprint(m["reason"]), typed), m["posting_date"],
						m["posting_reason"]))
				}
			}
			return strings.Join(out, ", ")
		}
	}
	// The agent's proposal for line 4, whose rejection's reason its audit
	// history holds.
	var proposal string
	for _, m := range apiItems(t, b.stack, b.ten.Human, "/v1/bank-statements/"+b.statement.String()+"/matches?page_size=100") {
		if m["kind"] == "agent" && fmt.Sprint(m["line_no"]) == "4" {
			proposal = fmt.Sprint(m["id"])
		}
	}
	if proposal == "" {
		t.Fatal("no agent proposal on line 4")
	}
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/reject", page: page, form: page + "/reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The bank's own charge, not a correction"},
		read: line(4, ""), want: "unmatched, agent rejected rejected", done: "The agent's proposal is rejected.",
		detail: auditOf(uuid.MustParse(proposal)), shown: []string{"The bank's own charge, not a correction"}, list: b.report(), listed: []string{"4 2026-04-17 NMSC Not matched None Agent's last proposal: Rejected"}})
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/accept", page: page, form: page + "/accept",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "Checked against the charges schedule"},
		read: line(5, "Checked against the charges schedule"), want: "excluded, agent rejected accepted, manual excluded typed=true <nil> <nil>", done: "The agent's proposal is accepted.",
		detail: page, shown: []string{"Checked against the charges schedule"}, list: b.report(), listed: []string{"5 2026-04-17 NMSC Excluded Matched by hand Agent's last proposal: Accepted"}})
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/exclude", page: page, form: page + "/exclude",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Reversed by the bank the next day"},
		read: line(2, "Reversed by the bank the next day"), want: "excluded, manual excluded typed=true <nil> <nil>", done: "The line is excluded.",
		detail: page, shown: []string{"Reversed by the bank the next day"}, list: b.report(), listed: []string{"2 2026-04-17 NTRF Excluded Matched by hand None 40.00 EUR"}})
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/match", page: page, form: page + "/match",
		wrong: map[string]string{"target": "incoming", "comment": ""}, field: "comment", right: map[string]string{"comment": "Customer 4711's payment, its invoice not found"},
		read: line(2, "Customer 4711"), want: "matched, manual rejected typed=false <nil> <nil>, manual matched typed=true <nil> <nil>", done: "The line is matched.",
		detail: page, shown: []string{"Customer 4711's payment, its invoice not found"}, list: b.report(), listed: []string{"2 2026-04-17 NTRF Matched Matched by hand None 40.00 EUR"}})
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/post", page: page, form: page + "/post",
		wrong: map[string]string{"date": "20.04.2026", "comment": "Booked when the customer confirmed"}, field: "date", right: map[string]string{"date": "2026-04-20"},
		read: line(2, "Customer 4711"), want: "posted, manual rejected typed=false <nil> <nil>, manual matched typed=true 2026-04-20 Booked when the customer confirmed", done: "The line is posted.",
		detail: page, shown: []string{"Booked when the customer confirmed", "2026-04-20"}, list: b.report(), listed: []string{"2 2026-04-17 NTRF Posted Matched by hand 2026-04-20 40.00 EUR"}})
}

// lineStatus is the status of the line of the number among a statement's
// lines as the API answers them.
func lineStatus(lines []any, no int) any {
	for _, l := range lines {
		if m, ok := l.(map[string]any); ok && fmt.Sprint(m["line_no"]) == fmt.Sprint(no) {
			return m["status"]
		}
	}
	return nil
}
