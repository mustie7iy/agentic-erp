package e2e

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// TestRoundTripsOfCloseVarianceComments: March's variance report against the
// prior period, whose courier row (account 520000, the invoice of
// AccrualProposal posted on 12 March) the closer explains: their comment
// written from the row (refused first without its text, the row kept);
// then the close agent's two proposals on the row, one accepted with a
// replacing text (refused first for one too long), which supersedes the
// closer's, and one rejected with its reason (refused first without one).
func TestRoundTripsOfCloseVarianceComments(t *testing.T) {
	endToEnd(t)
	s := newCockpit(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	march := s.march.String()
	courier := s.f.Account(t, "2000", "520000").String()
	comments := "/closing/" + march + "/comments"
	statuses := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/variance-comments?close_id="+march+"&account_id="+courier) {
			out = append(out, fmt.Sprintf("%v: %v", c["status"], c["text"]))
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	report := "/closing/" + march + "/variances?" + url.Values{"basis": {"prior_period"}, "explain": {courier}}.Encode()
	roundTrip(t, v, trip{route: "POST /closing/{id}/comments", page: report, form: "variance-comment",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The courier's February invoice came in March"},
		read: statuses, want: "accepted: The courier's February invoice came in March", done: "The comment is saved: it explains the row.",
		detail: comments, shown: []string{"The courier's February invoice came in March"}, list: comments + "?status=accepted",
		listed: []string{"520000"}})

	agent := s.f.Tenant.Agent
	propose := func(text string) string {
		session := apiSend(t, s.stack, agent, 201, "/v1/agent-sessions", `{"purpose": "Explain March's variances", "model": "erp-default"}`, "")
		made := apiSend(t, s.stack, agent, 201, "/v1/variance-comment-proposals", fmt.Sprintf(`{"session_id": %q, "close_id": %q, "basis": "prior_period",
			"account_id": %q, "text": %q}`, session["id"], march, courier, text), "")
		return fmt.Sprintf("/variance-comments/%v", made["id"])
	}
	first, second := propose("A courier invoice of February posted in March"), propose("Courier rates went up in March")
	roundTrip(t, v, trip{route: "POST /variance-comments/{id}/accept", page: first, form: "comment-accept",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment",
		right: map[string]string{"comment": "February's courier invoice, posted on 12 March"},
		read:  statuses, want: "accepted: February's courier invoice, posted on 12 March, proposed: Courier rates went up in March, " +
			"superseded: The courier's February invoice came in March",
		done: "The comment is accepted: it explains the row.", shown: []string{"February's courier invoice, posted on 12 March"},
		list: comments + "?status=accepted", listed: []string{"February's courier invoice, posted on 12 March"}})
	roundTrip(t, v, trip{route: "POST /variance-comments/{id}/reject", page: second, form: "comment-reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The rates did not change"},
		read: statuses, want: "accepted: February's courier invoice, posted on 12 March, rejected: Courier rates went up in March, " +
			"superseded: The courier's February invoice came in March",
		done: "The proposal is rejected.", shown: []string{"The rates did not change"},
		list: comments + "?status=rejected", listed: []string{"Courier rates went up in March"}})
}
