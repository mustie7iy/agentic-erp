package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of lane scrpur's Purchasing forms (PO 2026-12-22: a
// screen for every operation): a draft contract changed and cancelled, an
// agreement's schedule line entered and the agreement renewed. Each form
// a person types into is sent wrong once and then right; a button has no
// wrong input, and its ledger row waives the refusal.

// contractTerms is the contract as the API holds what a change and a
// renewal write: its status and version, its target, its validity, the
// contract it renews and its items "key description price unit".
func contractTerms(t *testing.T, s contracts, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/contracts/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a contract without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		p, _ := m["unit_price"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v %v", m["material_key"], m["description"], p["amount"], m["uom_code"]))
	}
	target, _ := body["target_value"].(map[string]any) // a contract has its target
	return fmt.Sprintf("%v v%v %v %v %v..%v renews=%v: %s", body["status"], body["version"], target["amount"], target["currency"], body["valid_from"],
		body["valid_to"], body["renewal_of_id"], strings.Join(items, ", "))
}

// TestRoundTripsOfContractChanges: the draft changed (refused first for
// a target that is no amount) and cancelled (a button); a line entered
// in the agreement's schedule (refused first for a quantity that is no
// number); the agreement renewed (refused first for a target that is no
// amount), its renewal a draft of its own.
func TestRoundTripsOfContractChanges(t *testing.T) {
	endToEnd(t)
	s := newContracts(t)
	v := visiting(t, s.stack)
	draft, agreement := contractPage(s.draft), contractPage(s.agreement)
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/contracts/"+s.draft.String())
	held := func(t *testing.T) string { t.Helper(); return contractTerms(t, s, s.draft.String()) }
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/edit", page: draft + "/edit", form: "contract-form", press: "contract-send-button",
		wrong: map[string]string{"valid_to": "2030-06-30", "target_value": "plenty"}, field: "target_value",
		right: map[string]string{"target_value": "120000.00"},
		read:  held, want: "draft v2 120000.00 EUR 2026-01-01..2030-06-30 renews=<nil>: CHAIR-01 Office chairs 412.50 EA",
		done: "The draft is changed.", shown: []string{"120,000.00", "2030-06-30", "CHAIR-01"}, list: "/purchasing/contracts?status=draft",
		listed: []string{number, "120,000.00"}})
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/cancel", page: draft, form: "contract-cancel",
		read: held, want: "cancelled v3 120000.00 EUR 2026-01-01..2030-06-30 renews=<nil>: CHAIR-01 Office chairs 412.50 EA",
		done: "The draft is cancelled.", shown: []string{"Cancelled"}, list: "/purchasing/contracts?status=cancelled", listed: []string{number}})

	due := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
			q, _ := l["quantity"].(map[string]any) // a line has its quantity
			value := fmt.Sprint(q["value"])
			if strings.Contains(value, ".") {
				value = strings.TrimSuffix(strings.TrimRight(value, "0"), ".")
			}
			out = append(out, fmt.Sprintf("%v %v %v %v on %v", l["line_no"], l["status"], value, q["unit"], l["delivery_date"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/new-line", page: agreement, form: "contract-new-line",
		wrong: map[string]string{"delivery_date": "2027-03-01", "quantity": "a few"}, field: "quantity", right: map[string]string{"quantity": "7"},
		read: due, want: "1 scheduled 40 EA on 2027-01-15,2 scheduled 10 EA on 2027-01-15,3 scheduled 7 EA on 2027-03-01",
		done: "The schedule line is entered.", shown: []string{"2027-03-01"}, list: agreement})

	renewals := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
			if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
				out = append(out, contractTerms(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/renew", page: agreement, form: "contract-renew",
		wrong: map[string]string{"valid_to": "2037-12-31", "target_value": "as before"}, field: "target_value",
		right: map[string]string{"target_value": "150000.00"},
		read:  renewals, want: "draft v1 150000.00 EUR 2036-01-01..2037-12-31 renews=" + s.agreement.String() + ": CHAIR-01 Office chairs 412.50 EA",
		done: "This draft renews the contract.", shown: []string{"150,000.00", "2037-12-31", "Renews"}, list: "/purchasing/contracts?status=draft",
		listed: []string{"2037-12-31"}})
	// The agreement names its renewal and offers no second one.
	if r := v.get(agreement); !strings.Contains(mainText(r), "Renewed by") || strings.Contains(mainText(r), "Renew the contract") {
		t.Errorf("the agreement once renewed: got %s, want its renewal named and no renewal offered", mainText(r))
	}
}

// TestRoundTripsOfAwardWithdrawals: a request awarded to a draft
// contract has its award withdrawn (refused first without its reason):
// the request is published again, the contract cancelled, and the award
// kept among those withdrawn with the reason.
func TestRoundTripsOfAwardWithdrawals(t *testing.T) {
	endToEnd(t)
	from, to := daysFromNow(1), daysFromNow(365)
	s := newRfqsWith(t, func(s *rfqs) {
		_, tag := s.f.Must(200, "GET", "/v1/rfqs/"+s.published, "", "")
		s.f.Must(200, "POST", "/v1/rfqs/"+s.published+":award", fmt.Sprintf(`{"quotation_id": %q, "award_to": "contract", "valid_from": %q, "valid_to": %q,
			"reason": "Delivers to Hamburg in two weeks"}`, s.dearer, from, to), tag)
	})
	v := visiting(t, s.stack)
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
	_, awarded := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
	contract, _ := awarded["contract_id"].(string) // the award made one
	held := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
		var reasons []string
		past, _ := body["withdrawn_awards"].([]any) // a request holds its withdrawn awards, none at first
		for _, w := range past {
			m, _ := w.(map[string]any) // a withdrawn award is an object
			reasons = append(reasons, fmt.Sprint(m["reason"]))
		}
		_, c := apiRead(t, s.stack, s.ten.Human, "/v1/contracts/"+contract)
		return fmt.Sprintf("%v contract=%v withdrawn=%s its contract %v", body["status"], body["contract_id"] != nil, strings.Join(reasons, ","), c["status"])
	}
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/withdraw-award", page: s.page(), form: "rfq-withdraw",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The supplier cannot deliver by the need date"},
		read: held, want: "published contract=false withdrawn=The supplier cannot deliver by the need date its contract cancelled",
		done: "The award is withdrawn.", shown: []string{"Awards withdrawn", "The supplier cannot deliver by the need date", "Delivers to Hamburg in two weeks"},
		list: "/purchasing/rfqs?status=published", listed: []string{number}})
}
