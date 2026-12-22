package leases_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// modifications is the path of a contract's modifications.
func modifications(id string) string { return contracts + "/" + id + "/modifications" }

// modify posts the change to the contract at the version and returns the
// modification with its ETag.
func (e env) modify(t *testing.T, id, version string, body map[string]any) (map[string]any, string) {
	t.Helper()
	return e.Must(201, "POST", modifications(id), mustJSON(t, body), version)
}

// cents is the amount of the field in minor units.
func cents(t *testing.T, m map[string]any, field string) int64 {
	t.Helper()
	a, ok := m[field].(map[string]any)
	if !ok {
		t.Fatalf("%s: got %v, want an amount", field, m[field])
	}
	var units, frac int64
	if _, err := fmt.Sscanf(strings.Replace(a["amount"].(string), ".", " ", 1), "%d %d", &units, &frac); err != nil {
		t.Fatalf("%s: %v", field, err)
	}
	if strings.HasPrefix(a["amount"].(string), "-") {
		return units*100 - frac
	}
	return units*100 + frac
}

// TestModifyRent (V093, V105; ADR-0073 §12; IFRS 16.42(b), 43, 39): the
// office's rent rises to 1,100.00 from March on a market rent review,
// reassessed at the unchanged rate after January's run. The liability at
// 1 March is remeasured, the right-of-use asset takes the difference, one
// entry dated 1 March posts it, and the schedule's new version keeps the
// first two lines as they were. The contract reads the new payment and
// version; the modification is audited, published and listed, and the
// next runs post the new version's lines.
func TestModifyRent(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	before := e.schedule(t, id)
	got, tag := e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-03-01",
		"payment_amount": map[string]any{"amount": "1100.00", "currency": "EUR"}, "reason": "Market rent review from March."})
	fields(t, got, map[string]any{"lease_contract_id": id, "company_code": "2000", "schedule_version": float64(2), "contract_version": float64(3),
		"kind": "reassessment", "effective_date": "2026-03-01", "changes_from": "2026-03-01", "first_line_no": float64(3), "term_months_before": float64(36), "term_months_after": float64(36),
		"annual_discount_rate_percent_before": "6", "annual_discount_rate_percent_after": "6", "currency": "EUR"})
	if tag != `"3"` {
		t.Errorf("ETag: got %s, want \"3\"", tag)
	}
	old := rows(t, before, "lines")
	if got, want := cents(t, got, "liability_before"), cents(t, old[2], "opening_liability"); got != want {
		t.Errorf("liability before: got %d, want line 3's opening %d", got, want)
	}
	if got, want := cents(t, got, "right_of_use_before"), cents(t, old[1], "right_of_use_closing"); got != want {
		t.Errorf("right-of-use before: got %d, want line 2's closing %d", got, want)
	}
	delta := cents(t, got, "liability_after") - cents(t, got, "liability_before")
	if delta <= 0 || cents(t, got, "right_of_use_after")-cents(t, got, "right_of_use_before") != delta || cents(t, got, "profit_or_loss") != 0 {
		t.Errorf("remeasurement: got %v, want the liability up and the asset up by as much, nothing in profit or loss", got)
	}
	if got, want := e.runEntry(t, got["journal_entry_id"]), fmt.Sprintf("160000 %d 2026-03-01 -, 260000 %d 2026-03-01 -", delta, -delta); got != want {
		t.Errorf("entry: got %s, want %s", got, want)
	}
	after := e.schedule(t, id)
	lines := rows(t, after, "lines")
	if got, want := mustJSON(t, lines[:2]), mustJSON(t, old[:2]); got != want {
		t.Errorf("lines 1 and 2: got %s, want them as they were, %s", got, want)
	}
	if got, want := fmt.Sprint(after["schedule_version"], " ", amount(t, lines[2], "payment"), " ", cents(t, lines[2], "opening_liability"), " ",
		amount(t, lines[35], "closing_liability"), " ", amount(t, lines[35], "right_of_use_closing")),
		fmt.Sprint(2, " 1100.00 EUR ", cents(t, got, "liability_after"), " 0.00 EUR 0.00 EUR"); got != want {
		t.Errorf("new version: got %s, want %s", got, want)
	}
	contract, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	fields(t, contract, map[string]any{"version": float64(3), "schedule_version": float64(2), "payment_count": float64(36)})
	if got, want := amount(t, contract, "payment_amount")+" "+amount(t, contract, "total_payments"), "1100.00 EUR 39400.00 EUR"; got != want {
		t.Errorf("contract's payment and total: got %s, want %s", got, want)
	}
	events := e.events(t, id)
	fields(t, events[len(events)-1], map[string]any{"schedule_version": float64(2), "modification_kind": "reassessment",
		"modification_effective_date": "2026-03-01", "modification_changes_from": "2026-03-01", "status": "active", "status_before": "active"})
	if _, ok := events[len(events)-1]["reason"]; ok {
		t.Error("event: got the reason, want none")
	}
	detail := e.auditDetail(t, id, "leases.contract.modify")
	if m, _ := detail["modification"].(map[string]any); m["reason"] != "Market rent review from March." || m["first_line_no"] != float64(3) {
		t.Errorf("audit: got %v, want the modification with its reason", detail)
	}
	page, _ := e.Must(200, "GET", modifications(id), "", "")
	if items := rows(t, page, "items"); len(items) != 1 || mustJSON(t, items[0]) != mustJSON(t, got) {
		t.Errorf("listed: got %v, want the modification as answered", items)
	}
	run, _ := e.Must(201, "POST", runs, e.runBody(2026, 3), "")
	postings := rows(t, run, "postings")
	interest := cents(t, lines[1], "interest") + cents(t, lines[2], "interest")
	if len(postings) != 1 || cents(t, postings[0], "interest_amount") != interest {
		t.Errorf("run of March: got %v, want lines 2 and 3 of the new version, interest %d", postings, interest)
	}
	if n := e.count(t, `SELECT count(*) FROM leases.run_posting WHERE tenant_id = $1 AND contract_id = $2 AND schedule_version = 2`, id); n != 1 {
		t.Errorf("postings of version 2: got %d, want 1", n)
	}
}

// TestModifyTerm (V093, V105; ADR-0073 §12; IFRS 16.45(c), 46): the office
// lease extended to four years from its thirteenth month, agreed in June
// and posted then, at a revised 7 percent adjusts the asset by the liability's change; cut to two years
// it is a decrease in scope: half the intervals left are taken away, the
// asset and the liability lose half, the difference is a gain or a loss
// on the cost center, and the rest of the remeasurement adjusts the asset.
func TestModifyTerm(t *testing.T) {
	e := setup(t)
	for _, c := range []struct {
		name      string
		term      int
		lines     int
		account   string
		scopeDown bool
	}{{"extended", 48, 48, "", false}, {"cut", 24, 24, "471000 674000", true}} {
		t.Run(c.name, func(t *testing.T) {
			id := e.active(t, office)
			old := rows(t, e.schedule(t, id), "lines")
			got, _ := e.modify(t, id, `"2"`, map[string]any{"kind": "modification", "effective_date": "2026-06-15", "changes_from": "2027-01-01",
				"term_months":                  c.term,
				"annual_discount_rate_percent": "7", "reason": "Agreed with the landlord."})
			fields(t, got, map[string]any{"first_line_no": float64(13), "term_months_after": float64(c.term), "annual_discount_rate_percent_after": "7"})
			rou, liability := cents(t, got, "right_of_use_before"), cents(t, got, "liability_before")
			wantRou := rou + cents(t, got, "liability_after") - liability
			if c.scopeDown {
				wantRou = rou - (rou+1)/2 + cents(t, got, "liability_after") - (liability - (liability+1)/2)
			}
			if got := cents(t, got, "right_of_use_after"); got != wantRou {
				t.Errorf("right-of-use after: got %d, want %d", got, wantRou)
			}
			if cents(t, got, "liability_before") != cents(t, old[12], "opening_liability") {
				t.Errorf("liability before: got %v, want line 13's opening", got["liability_before"])
			}
			if pl := cents(t, got, "profit_or_loss"); (pl != 0) != c.scopeDown {
				t.Errorf("profit or loss: got %d, want one only for the cut", pl)
			}
			if got := len(rows(t, e.schedule(t, id), "lines")); got != c.lines {
				t.Errorf("lines: got %d, want %d", got, c.lines)
			}
			entry := e.runEntry(t, got["journal_entry_id"])
			if c.scopeDown && !strings.Contains(entry, "471000 ") && !strings.Contains(entry, "674000 ") {
				t.Errorf("entry: got %s, want a gain or loss line", entry)
			}
		})
	}
}

// TestModifyRightOfUseToZero (V105; ADR-0073 §12; IFRS 16.39): a rent cut
// to 0.01 late in the lease takes more off the liability than the asset
// holds: the asset goes to zero and the rest is a gain on 471000, posted
// on the day it was agreed, long before the change applies.
func TestModifyRightOfUseToZero(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	got, _ := e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-06-30", "changes_from": "2028-11-01",
		"payment_amount": map[string]any{"amount": "0.01", "currency": "EUR"}, "reason": "Rent waived."})
	gain := cents(t, got, "liability_before") - cents(t, got, "liability_after") - cents(t, got, "right_of_use_before")
	if gain <= 0 || cents(t, got, "right_of_use_after") != 0 || cents(t, got, "profit_or_loss") != gain {
		t.Fatalf("got %v, want the asset at zero and a gain of %d", got, gain)
	}
	if entry := e.runEntry(t, got["journal_entry_id"]); !strings.Contains(entry, fmt.Sprintf("471000 %d 2026-06-30 -", -gain)) {
		t.Errorf("entry: got %s, want the gain credited to 471000, on no cost center", entry)
	}
}

// TestModifyRefusals (V093; ADR-0073 §12): each wrong change is refused
// with its code, naming its field, and changes nothing.
func TestModifyRefusals(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	draft := e.create(t, office)["id"].(string)
	e.Must(201, "POST", runs, e.runBody(2026, 2), "")
	rent := map[string]any{"amount": "1100.00", "currency": "EUR"}
	cases := []struct {
		name, contract, version string
		body                    map[string]any
		status                  int
		code, field             string
	}{
		{"an unknown kind", id, `"2"`, map[string]any{"kind": "rebate", "effective_date": "2026-04-01", "payment_amount": rent, "reason": "r"}, 422,
			"leases.unknown_modification_kind", "kind"},
		{"a reason of white space", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "payment_amount": rent,
			"reason": " "}, 422, "request.validation_failed", "reason"},
		{"nothing changed", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "reason": "r"}, 422,
			"leases.modification_changes_nothing", "term_months"},
		{"the same payment", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "reason": "r",
			"payment_amount": map[string]any{"amount": "1000.00", "currency": "EUR"}}, 422, "leases.modification_changes_nothing", "payment_amount"},
		{"mid-interval", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-15", "payment_amount": rent, "reason": "r"}, 422,
			"leases.changes_not_from_interval_start", "changes_from"},
		{"the commencement date", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-01-01", "payment_amount": rent, "reason": "r"},
			422, "leases.changes_not_from_interval_start", "changes_from"},
		{"an interval posted", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-01-20", "changes_from": "2026-02-01",
			"payment_amount": rent, "reason": "r"}, 409, "leases.modification_before_posted", "changes_from"},
		{"changes before the agreement", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-05-02", "changes_from": "2026-05-01",
			"payment_amount": rent, "reason": "r"}, 422, "leases.changes_before_effective_date", "changes_from"},
		{"an agreement before commencement", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2025-12-31", "changes_from": "2026-05-01",
			"payment_amount": rent, "reason": "r"}, 422, "leases.effective_date_before_commencement", "effective_date"},
		{"a modification without a rate", id, `"2"`, map[string]any{"kind": "modification", "effective_date": "2026-04-01", "payment_amount": rent,
			"reason": "r"}, 422, "leases.revised_rate_required", "annual_discount_rate_percent"},
		{"a term reassessed without a rate", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "term_months": 48,
			"reason": "r"}, 422, "leases.revised_rate_required", "annual_discount_rate_percent"},
		{"another rate on the payments' reassessment", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01",
			"payment_amount": rent, "annual_discount_rate_percent": "7", "reason": "r"}, 422, "leases.rate_unchanged_on_reassessment",
			"annual_discount_rate_percent"},
		{"a term ending before", id, `"2"`, map[string]any{"kind": "modification", "effective_date": "2026-04-01", "term_months": 3,
			"annual_discount_rate_percent": "6", "reason": "r"}, 422, "leases.term_ends_before_changes", "term_months"},
		{"a rate that is none", id, `"2"`, map[string]any{"kind": "modification", "effective_date": "2026-04-01", "term_months": 48,
			"annual_discount_rate_percent": "x", "reason": "r"}, 422, "leases.invalid_discount_rate", "annual_discount_rate_percent"},
		{"a foreign currency", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "reason": "r",
			"payment_amount": map[string]any{"amount": "1100.00", "currency": "USD"}}, 422, "leases.foreign_currency", "payment_amount.currency"},
		{"a payment of zero", id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "reason": "r",
			"payment_amount": map[string]any{"amount": "0.00", "currency": "EUR"}}, 422, "leases.payment_not_positive", "payment_amount.amount"},
		{"a draft", draft, `"1"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "payment_amount": rent, "reason": "r"}, 409,
			"leases.invalid_status", ""},
		{"another version", id, `"1"`, map[string]any{"kind": "reassessment", "effective_date": "2026-04-01", "payment_amount": rent, "reason": "r"}, 412,
			"request.version_mismatch", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.Problem(c.status, c.code, "POST", modifications(c.contract), mustJSON(t, c.body), c.version)
			if c.field != "" && field(got) != c.field {
				t.Errorf("field: got %v, want %s", field(got), c.field)
			}
		})
	}
	if n := e.count(t, `SELECT count(*) FROM leases.modification WHERE tenant_id = $1`); n != 0 {
		t.Errorf("modifications kept: got %d, want none", n)
	}
	t.Run("a quarterly contract's term", func(t *testing.T) {
		q := e.active(t, lease{commencement: "2026-01-01", term: 36, amount: "3000.00", frequency: "quarterly", timing: "arrears", rate: "6"})
		got := e.Problem(422, "leases.frequency_not_dividing_term", "POST", modifications(q), mustJSON(t, map[string]any{"kind": "modification",
			"effective_date": "2026-07-01", "term_months": 40, "annual_discount_rate_percent": "6", "reason": "r"}), `"2"`)
		if field(got) != "term_months" {
			t.Errorf("field: got %v, want term_months", field(got))
		}
	})
}

// TestModifyAccounts (V105; ADR-0073 §12): a company without the gain and
// loss accounts modifies what posts no gain or loss, and a decrease in
// scope that posts one is refused naming the key; a closed period refuses
// the remeasurement's entry.
func TestModifyAccounts(t *testing.T) {
	e := withAccounts(t, false)
	id := e.active(t, office)
	got := e.Problem(422, "leases.no_lease_accounts", "POST", modifications(id), mustJSON(t, map[string]any{"kind": "modification",
		"effective_date": "2026-06-01", "changes_from": "2027-01-01", "term_months": 24, "annual_discount_rate_percent": "6", "reason": "Shorter."}), `"2"`)
	if d, _ := got["detail"].(string); !strings.Contains(d, "lease_modification_") {
		t.Errorf("detail: got %q, want the gain or loss key named", d)
	}
	e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-06-01", "changes_from": "2027-01-01",
		"payment_amount": map[string]any{"amount": "1050.00", "currency": "EUR"}, "reason": "Indexed."})
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026 AND period = 5`,
		e.Tenant.ID)
	other := e.active(t, office)
	e.Problem(409, "ledger.period_not_open", "POST", modifications(other), mustJSON(t, map[string]any{"kind": "reassessment",
		"effective_date": "2026-05-01", "payment_amount": map[string]any{"amount": "1050.00", "currency": "EUR"}, "reason": "Indexed."}), `"2"`)
}

// TestModifyAgain (V093; ADR-0073 §12): a second modification remeasures
// the first's version; the list pages by schedule version and filters by
// it, and another company's contract is not found.
func TestModifyAgain(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-06-01",
		"payment_amount": map[string]any{"amount": "1050.00", "currency": "EUR"}, "reason": "Indexed."})
	second, _ := e.modify(t, id, `"3"`, map[string]any{"kind": "modification", "effective_date": "2026-09-01", "term_months": 48,
		"annual_discount_rate_percent": "6.5", "reason": "Extended."})
	fields(t, second, map[string]any{"schedule_version": float64(3), "contract_version": float64(4), "term_months_before": float64(36)})
	if got, want := amount(t, second, "payment_before"), "1050.00 EUR"; got != want {
		t.Errorf("payment before: got %s, want the first modification's %s", got, want)
	}
	page, _ := e.Must(200, "GET", modifications(id)+"?page_size=1", "", "")
	next, _ := page["next_page_token"].(string)
	rest, _ := e.Must(200, "GET", modifications(id)+"?page_size=1&page_token="+next, "", "")
	if items := rows(t, rest, "items"); next == "" || len(items) != 1 || items[0]["schedule_version"] != float64(3) {
		t.Errorf("second page: got %v, want version 3", items)
	}
	one, _ := e.Must(200, "GET", modifications(id)+"?schedule_version=2", "", "")
	if items := rows(t, one, "items"); len(items) != 1 || items[0]["schedule_version"] != float64(2) {
		t.Errorf("filtered: got %v, want version 2", items)
	}
	other := setup(t)
	other.Problem(404, "request.not_found", "GET", modifications(id), "", "")
}

// TestModifySplit (V105; ADR-0073 §11, §12): after a modification the
// liability split reads the remeasured schedule and still reconciles to
// the account: the remeasurement's credit is in both.
func TestModifySplit(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-03-01",
		"payment_amount": map[string]any{"amount": "1200.00", "currency": "EUR"}, "reason": "Indexed."})
	lines := rows(t, e.schedule(t, id), "lines")
	split, _ := e.Must(200, "GET", "/v1/lease-liability-split?legal_entity_id="+e.DE.String()+"&key_date=2026-03-31", "", "")
	items := rows(t, split, "items")
	if len(items) != 1 || cents(t, items[0], "liability") != cents(t, lines[2], "closing_liability") ||
		cents(t, items[0], "non_current") != cents(t, lines[14], "closing_liability") {
		t.Errorf("split: got %v, want line 3's closing liability and line 15's as non-current", items)
	}
}

// TestModifyAmountTooLarge (V093): a term extended at an unchanged payment
// whose payments would add up to more than an amount holds is refused
// naming the payment.
func TestModifyAmountTooLarge(t *testing.T) {
	e := setup(t)
	id := e.active(t, lease{commencement: "2026-01-01", term: 36, amount: "2500000000000000.00", frequency: "monthly", timing: "advance", rate: "6"})
	got := e.Problem(422, "leases.amount_too_large", "POST", modifications(id), mustJSON(t, map[string]any{"kind": "reassessment",
		"effective_date": "2026-02-01", "term_months": 72, "annual_discount_rate_percent": "6", "reason": "Option to extend."}), `"2"`)
	if field(got) != "payment_amount.amount" {
		t.Errorf("field: got %v, want payment_amount.amount", field(got))
	}
}
