package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// consolMoney is an amount in EUR.
func consolMoney(amount string) string { return fmt.Sprintf(`{"amount":%q,"currency":"EUR"}`, amount) }

// consolRunJSON is a consolidation run in the status: its parent and a
// member in a role and a period status the workspace does not know, and
// an open and a matched difference counted (extra: further fields, a
// leading comma each).
func consolRunJSON(id uuid.UUID, status, extra string) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"group_code":"ACME","group_name":"Acme group","fiscal_year":2026,"period":11,"period_start":"2026-11-01",
		"period_end":"2026-11-30","status":%q,"config_version":12,"group_currency":"EUR","rate_type":"average","operation_id":%q,
		"members":[{"legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","local_currency":"EUR","role":"parent","closing_rate":"1"},
			{"legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","local_currency":"USD","role":"associate","ownership_percent":"100",
			"first_fiscal_year":2026,"first_fiscal_period":11,"closing_rate":"0.9","rate_valid_from":"2026-11-30","period_status":"frozen","period_version":2}],
		"difference_counts":[{"status":"matched","count":1},{"status":"open","count":2}],"version":4,
		"created_at":"2026-11-20T10:00:00Z","updated_at":"2026-11-20T10:00:02Z"%s}`, id, status, u(), u(), member1000, extra)
}

// member1000 is company 1000 of consolRunJSON's run.
var member1000 = uuid.New()

// consolBalancesJSON is a page of translated balances with a next page:
// a company account's with a trading partner the API names by id alone,
// and a translation difference of a kind the workspace does not know.
func consolBalancesJSON(partner uuid.UUID) string {
	return fmt.Sprintf(`{"items":[{"legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","line_no":1,"kind":"balance",
		"group_account":{"number":"G1250","name":"Intercompany receivables"},"account_id":%q,"account":{"number":"125000","name":"IC receivables"},
		"trading_partner":{"id":%q},"amount_lc":{"amount":"1000.00","currency":"USD"},"amount_gc_booked":%s,"amount_gc":%s,"closing_rate":"0.9"},
		{"legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","line_no":2,"kind":"hedge",
		"group_account":{"number":"G3900","name":"Currency translation reserve"},"amount_gc":%s}],
		"totals":{"local":[{"amount":"1000.00","currency":"USD"}],"group_booked":%s,"group":%s},"next_page_token":"b2"}`,
		member1000, uuid.New(), partner, consolMoney("850.00"), consolMoney("900.00"), member1000, consolMoney("-50.00"), consolMoney("850.00"),
		consolMoney("850.00"))
}

// consolEntriesJSON is a page of elimination entries with a next page: an
// intercompany entry with a company's line and the pair's difference,
// and an entry of a kind the workspace does not know, of no elimination.
func consolEntriesJSON() string {
	return fmt.Sprintf(`{"items":[{"entry_no":1,"kind":"intercompany","elimination":{"code":"IC_BALANCES","name":"Receivables and payables"},
		"legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","partner":{"id":%q,"code":"2000","name":"Acme GmbH"},"debits":%s,
		"lines":[{"line_no":1,"group_account":{"number":"G1250","name":"Intercompany receivables"},"legal_entity_id":%q,"company_code":"1000",
			"company_name":"Acme Corp US","account_id":%q,"account":{"number":"125000","name":"IC receivables"},"trading_partner":{"id":%q,"code":"2000"},
			"amount":%s},
			{"line_no":2,"group_account":{"number":"G6950","name":"Intercompany differences"},"component":"difference","amount":%s}]},
		{"entry_no":2,"kind":"push_down","legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","debits":%s,"lines":[]}],
		"totals":[{"kind":"intercompany","count":1,"debits":%s}],"next_page_token":"e2"}`,
		member1000, uuid.New(), consolMoney("900.00"), member1000, uuid.New(), uuid.New(), consolMoney("-900.00"), consolMoney("5.00"), member1000,
		consolMoney("0.00"), consolMoney("900.00"))
}

// consolDifferenceJSON is an intercompany difference in the status.
func consolDifferenceJSON(id uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"line_no":1,"elimination":{"code":"IC_BALANCES","name":"Receivables and payables"},"legal_entity_id":%q,
		"company_code":"1000","company_name":"Acme Corp US","partner":{"id":%q,"code":"2000","name":"Acme GmbH"},"status":%q,"amount":%s,
		"partner_amount":%s,"difference":%s,"tolerance":%s,"version":7%s}`, id, member1000, uuid.New(), status, consolMoney("900.00"),
		consolMoney("-880.00"), consolMoney("20.00"), consolMoney("10.00"), extra)
}

// consolDifferencesJSON is a page of differences with a next page: an
// open one, an accepted one and one in a status the workspace does not
// know, without a partner's side.
func consolDifferencesJSON(open uuid.UUID) string {
	accepted := consolDifferenceJSON(uuid.New(), "accepted", fmt.Sprintf(`,"accepted_by":%q,"accepted_by_name":"Avery Lee",
		"accepted_at":"2026-11-21T09:00:00Z","reason":"Timing of the goods in transit"`, uuid.New()))
	return fmt.Sprintf(`{"items":[%s,%s,{"id":%q,"line_no":3,"elimination":{"code":"IC_LOANS","name":"Loans"},"legal_entity_id":%q,"company_code":"1000",
		"company_name":"Acme Corp US","status":"disputed","amount":%s,"version":1}],
		"totals":[{"status":"open","count":1,"amount":%s,"partner_amount":%s,"difference":%s},{"status":"disputed","count":1,"amount":%s}],
		"next_page_token":"d2"}`, consolDifferenceJSON(open, "open", ""), accepted, uuid.New(), member1000, consolMoney("45.00"), consolMoney("900.00"),
		consolMoney("-880.00"), consolMoney("20.00"), consolMoney("45.00"))
}

// consolFiguresJSON are a line's three figures.
func consolFiguresJSON(reported, eliminations, consolidated string) string {
	return fmt.Sprintf(`{"reported":%s,"eliminations":%s,"consolidated":%s}`, consolMoney(reported), consolMoney(eliminations), consolMoney(consolidated))
}

// consolStatementJSON is a run's statement with the items and the totals
// given (extra: further fields, a leading comma each).
func consolStatementJSON(run uuid.UUID, statement, items, totals, extra string) string {
	return fmt.Sprintf(`{"run_id":%q,"group_code":"ACME","group_name":"Acme group","fiscal_year":2026,"period":11,"period_end":"2026-11-30",
		"run_status":"computed","stale":false,"statement":%q,"group_currency":"EUR","items":[%s],"totals":{%s}%s}`, run, statement, items, totals, extra)
}

// consolAccountJSON is a group account's row of a statement.
func consolAccountJSON(number, name, kind, extra, reported, eliminations, consolidated string) string {
	return fmt.Sprintf(`{"number":%q,"name":%q,"type":%q%s,"reported":%s,"eliminations":%s,"consolidated":%s}`, number, name, kind, extra,
		consolMoney(reported), consolMoney(eliminations), consolMoney(consolidated))
}

// balanceSheetJSON is a balance sheet: an asset the eliminations bring to
// zero, a liability, the translation reserve, an account of a type the
// workspace does not know, and the API's totals, with a next page.
func balanceSheetJSON(run uuid.UUID) string {
	items := strings.Join([]string{
		consolAccountJSON("G1000", "Other assets", "asset", "", "5300.00", "0.00", "5300.00"),
		consolAccountJSON("G1250", "Intercompany receivables", "asset", "", "900.00", "-900.00", "0.00"),
		consolAccountJSON("G2000", "Liabilities", "liability", "", "-2800.00", "0.00", "-2800.00"),
		consolAccountJSON("G3900", "Currency translation reserve", "equity", `,"role":"cta"`, "-100.00", "0.00", "-100.00"),
		consolAccountJSON("G9000", "Statistical", "memo", `,"role":"hedging"`, "1.00", "0.00", "1.00"),
	}, ",")
	totals := `"assets":` + consolFiguresJSON("6200.00", "-900.00", "5300.00") + `,"liabilities":` + consolFiguresJSON("-2800.00", "0.00", "-2800.00") +
		`,"equity":` + consolFiguresJSON("-100.00", "0.00", "-100.00") + `,"profit":` + consolFiguresJSON("-3300.00", "900.00", "-2400.00")
	return consolStatementJSON(run, "balance_sheet", items, totals, `,"next_page_token":"s2"`)
}

// profitAndLossJSON is a profit and loss with every total the API gives
// and the translation reserve of a company, opening from another run.
func profitAndLossJSON(run, opening uuid.UUID) string {
	items := consolAccountJSON("G4000", "Revenue", "revenue", "", "-400.00", "0.00", "-400.00") + "," +
		consolAccountJSON("G5000", "Expenses", "expense", "", "150.00", "0.00", "150.00")
	zero := consolFiguresJSON("0.00", "0.00", "0.00")
	profit := consolFiguresJSON("-250.00", "0.00", "-250.00")
	totals := `"revenue":` + consolFiguresJSON("-400.00", "0.00", "-400.00") + `,"expenses":` + consolFiguresJSON("150.00", "0.00", "150.00") +
		`,"profit":` + profit + `,"non_controlling_interests":` + zero + `,"owners_of_the_parent":` + profit +
		`,"other_comprehensive_income":` + consolFiguresJSON("-40.00", "0.00", "-40.00") + `,"revaluation_translation":` + consolFiguresJSON("-4.00", "0.00", "-4.00") +
		`,"net_investment":` + zero + `,"total_comprehensive_income":` + consolFiguresJSON("-290.00", "0.00", "-290.00") +
		`,"comprehensive_income_non_controlling_interests":` + zero + `,"comprehensive_income_owners_of_the_parent":` + consolFiguresJSON("-290.00", "0.00", "-290.00")
	reserve := fmt.Sprintf(`,"opening_run_id":%q,"translation_reserve":[{"legal_entity_id":%q,"company_code":"1000","company_name":"Acme Corp US","role":"member",
		"ownership_percent":"100","opening":%s,"difference":%s,"closing":%s,"revaluation_translation":%s,"net_investment":%s,
		"non_controlling_interests":%s,"owners_of_the_parent":%s}]`, opening, member1000, consolMoney("-60.00"), consolMoney("-40.00"), consolMoney("-100.00"),
		consolMoney("-4.00"), consolMoney("0.00"), consolMoney("0.00"), consolMoney("-40.00"))
	return consolStatementJSON(run, "profit_and_loss", items, totals, reserve)
}

const consolGroupsJSON = `{"items":[{"code":"ACME","name":"Acme group","group_currency":"EUR","parent":{"legal_entity_id":"0190a3c4-5b6d-7e8f-9a0b-1c2d3e4f5a6b",
	"company_code":"2000","company_name":"Acme GmbH","local_currency":"EUR"},"members":[],"net_investments":[]}]}`

// consolPerms are every permission the lane's pages hide by.
var consolPerms = []string{permReadConsolidation, permManageRuns, permFinalizeRuns, permAcceptDifferences}

// consolStub is a stub of the consolidation API around a computed run
// with an open difference, and a final run that superseded another.
func consolStub(run, final, open uuid.UUID, perms ...string) *stubbed {
	runs := "GET /v1/consolidation-runs/" + run.String()
	finalized := fmt.Sprintf(`,"computed_at":"2026-11-20T10:00:02Z","stale":true,"finalized_by":%q,"finalized_by_name":"Avery Lee",
		"finalized_at":"2026-11-22T08:00:00Z","superseded_by":%q,"supersedes":%q`, uuid.New(), run, run)
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                   answer(200, meJSON(perms...)),
		"GET /v1/consolidation-groups": answer(200, consolGroupsJSON),
		"GET /v1/consolidation-runs": answer(200, `{"items":[`+consolRunJSON(run, "on_hold", `,"stale":true`)+`,`+
			consolRunJSON(final, "final", `,"difference_counts":[]`)+`],"next_page_token":"r2"}`),
		runs: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"4"`)
			answer(200, consolRunJSON(run, "computed", `,"computed_at":"2026-11-20T10:00:02Z"`))(w, r)
		},
		runs + "/balances":                             answer(200, consolBalancesJSON(uuid.New())),
		runs + "/entries":                              answer(200, consolEntriesJSON()),
		runs + "/differences":                          answer(200, consolDifferencesJSON(open)),
		runs + "/statements/balance_sheet":             answer(200, balanceSheetJSON(run)),
		runs + "/statements/profit_and_loss":           answer(200, profitAndLossJSON(run, final)),
		"GET /v1/consolidation-runs/" + final.String(): answer(200, consolRunJSON(final, "final", finalized)),
	}}
}

// asked reports whether the stub was asked with the parameter's value.
func asked(st *stubbed, key, value string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, q := range st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// TestConsolidationStubbed: the consolidation pages on the API's rarer
// answers, from a stub behind the real sign-in. The list with its
// filters, a next page, a status the workspace does not know and the new
// run's form; a computed run with its companies, the counts of its
// differences and its decisions at its ETag; its balances and entries
// with their filters, totals and next pages; a final run with who
// finalized it and the runs it superseded and was superseded by, without
// decisions.
func TestConsolidationStubbed(t *testing.T) {
	t.Parallel()
	run, final, open := uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, consolPerms...)
	_, b, _ := stubStack(t, st)
	l := b.get("/consolidation?status=on_hold&group_code=ACME&fiscal_year=2026&period=11&page=r1").page(t)
	holds(t, "the list", l.mainText(), "Consolidation runs", "New run", "ACME Acme group Period 11 of 2026 2026-11-30 on_hold Out of date 2 2026-11-20",
		"Final – 2026-11-20")
	if more := nextPageOf(l, 0); more != "/consolidation?fiscal_year=2026&group_code=ACME&page=r2&period=11&status=on_hold" {
		t.Errorf("next page: got %q", more)
	}
	for k, v := range map[string]string{"group_code": "ACME", "fiscal_year": "2026", "period": "11", "status": "on_hold", "page_token": "r1"} {
		if !asked(st, k, v) {
			t.Errorf("the list's filter %s=%s: not asked of the API", k, v)
		}
	}
	if f := l.form("/consolidation/new"); field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
		t.Error("the new run's form: no key or no token")
	}
	// The group's asset history sheet reads the journals and the assets
	// too: its link is for a person who may read both.
	if strings.Contains(l.raw, `href="`+ui.ConsolAssetSheetPath+`"`) {
		t.Error("the list of a person who may not read the journals and assets: got the asset history sheet linked, want it hidden")
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(append(slices.Clone(consolPerms), permReadEntries, permReadAssets)...))
	holds(t, "the list of a person who may read the sheet", b.get("/consolidation").page(t).raw, `href="`+ui.ConsolAssetSheetPath+`"`)
	st.routes["GET /v1/me"] = answer(200, meJSON(consolPerms...))
	bad := b.get("/consolidation?fiscal_year=26&period=13")
	status(t, "filters that are no year and no period", bad, http.StatusBadRequest)
	holds(t, "the filters", bad.page(t).mainText(), "Enter a fiscal year of four digits", "Enter a period from 1 to 12", "A filter in the address is not valid")

	p := b.get(consolRunPath(run) + "?done=started").page(t)
	holds(t, "the computed run", p.mainText(), "Consolidation run ACME Draft", "The run is started.", "Group Acme group", "Period 11 of 2026",
		"Group currency EUR", "Closing rate type average", "Configuration version 12", "Computed on 2026-11-20",
		"2000 Acme GmbH Parent EUR – – 1 – –", "1000 Acme Corp US associate USD 100 Period 11 of 2026 0.9 2026-11-30 frozen",
		"Matched 1", "Open 2", "Finalize run", "Discard run")
	for _, verb := range []string{"finalize", "discard"} {
		if f := p.form(consolRunPath(run) + "/" + verb); field(f, "if_match") != `"4"` || field(f, "idempotency_key") == "" {
			t.Errorf("%s: If-Match %q, want the run's ETag, and a key", verb, field(f, "if_match"))
		}
	}
	bal := b.get(consolRunPath(run) + "?tab=balances&kind=balance&group_account=G1250&legal_entity_id=" + member1000.String() + "&page=b1").page(t)
	holds(t, "the balances", bal.mainText(), "1000 Acme Corp US Balance G1250 Intercompany receivables 125000 IC receivables", "1,000.00 USD 0.9 850.00 EUR 900.00 EUR",
		"hedge G3900 Currency translation reserve – – – – – (50.00) EUR", "Total local amount 1,000.00 USD", "Total group amount as booked 850.00 EUR",
		"Total group amount 850.00 EUR")
	if strings.Contains(bal.mainText(), "Finalized by") {
		t.Error("a draft: says who finalized it")
	}
	if more := nextPageOf(bal, 0); !strings.Contains(more, "page=b2") || !strings.Contains(more, "tab=balances") || !strings.Contains(more, "group_account=G1250") {
		t.Errorf("the balances' next page: got %q, want the tab, the filters and the token", more)
	}
	for k, v := range map[string]string{"kind": "balance", "group_account": "G1250", "legal_entity_id": member1000.String(), "page_token": "b1"} {
		if !asked(st, k, v) {
			t.Errorf("the balances' filter %s=%s: not asked of the API", k, v)
		}
	}
	for _, q := range []string{"legal_entity_id=x", "group_account=g-1"} {
		invalid := b.get(consolRunPath(run) + "?tab=balances&" + q)
		status(t, "a filter that is not valid: "+q, invalid, http.StatusOK)
		holds(t, q, invalid.page(t).mainText(), "A filter in the address is not valid")
	}
	en := b.get(consolRunPath(run) + "?tab=entries&kind=intercompany&page=e1").page(t)
	holds(t, "the entries", en.mainText(), "Intercompany 1 900.00 EUR", "Entry 1", "Elimination IC_BALANCES Receivables and payables",
		"Company 1000 Acme Corp US", "Partner 2000 Acme GmbH", "1 G1250 Intercompany receivables 1000 Acme Corp US 125000 IC receivables 2000 – (900.00) EUR",
		"2 G6950 Intercompany differences – – – difference 5.00 EUR", "Debits 900.00 EUR", "Entry 2", "push_down")
	if more := nextPageOf(en, 0); !strings.Contains(more, "page=e2") || !strings.Contains(more, "tab=entries") {
		t.Errorf("the entries' next page: got %q", more)
	}
	if !asked(st, "page_token", "e1") {
		t.Error("the entries' page: not asked of the API")
	}
	f := b.get(consolRunPath(final)).page(t)
	holds(t, "the final run", f.mainText(), "Final Out of date", "Finalized by Avery Lee", "Finalized on 2026-11-22", "Superseded by Open the run",
		"Supersedes Open the run", "The run's figures may be out of date")
	if len(f.all("form", "erp-action-form")) != 0 {
		t.Error("a final run: offers a decision")
	}
}

// TestConsolidationDifferencesStubbed: a run's differences with the
// API's totals, a next page and a status the workspace does not know;
// the acceptance of the open one at its version, offered on the page
// that lists it and to no one who may not accept; its reason required;
// the API's refusal said with the form holding what was typed.
func TestConsolidationDifferencesStubbed(t *testing.T) {
	t.Parallel()
	run, final, open := uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, consolPerms...)
	accept := "POST /v1/consolidation-runs/" + run.String() + "/differences/" + open.String() + ":accept"
	st.routes[accept] = answer(409, problemJSON(409, "consolidation.difference_not_open"))
	_, b, token := stubStack(t, st)
	list := consolRunPath(run) + "/differences"
	d := b.get(list + "?status=open&page=d1&done=accepted").page(t)
	holds(t, "the differences", d.mainText(), "The difference is accepted.", "Totals by status", "Open 1 900.00 EUR (880.00) EUR 20.00 EUR",
		"disputed 1 45.00 EUR – –", "IC_BALANCES Receivables and payables 1000 Acme Corp US 2000 Acme GmbH 900.00 EUR (880.00) EUR 20.00 EUR 10.00 EUR Open – – Accept",
		"Accepted Avery Lee 2026-11-21 Timing of the goods in transit", "IC_LOANS Loans 1000 Acme Corp US – 45.00 EUR – – – disputed")
	if more := nextPageOf(d, 0); more != list+"?page=d2&status=open" {
		t.Errorf("next page: got %q", more)
	}
	if !asked(st, "page_token", "d1") || !asked(st, "status", "open") {
		t.Error("the differences' status and page: not asked of the API")
	}
	if len(d.all("form", "erp-action-form")) != 0 {
		t.Error("no difference chosen: a form is shown")
	}
	offered := b.get(list + "?status=open&accept=" + open.String()).page(t)
	form := offered.form(list + "/accept?status=open")
	if field(form, "if_match") != `"7"` || field(form, "idempotency_key") == "" || field(form, "difference") != open.String() {
		t.Errorf("the acceptance: If-Match %q, want the difference's version, and a key", field(form, "if_match"))
	}
	holds(t, "the acceptance", offered.mainText(), "Accept the difference", "Amount of company 1000 900.00 EUR", "Amount of partner 2000 Acme GmbH (880.00) EUR",
		"Tolerance 10.00 EUR")
	for _, other := range []string{uuid.NewString(), "x"} {
		if n := len(b.get(list+"?accept="+other).page(t).all("form", "erp-action-form")); n != 0 {
			t.Errorf("accept=%s, no difference of the page: got %d forms", other, n)
		}
	}
	send := func(reason string) response {
		return b.do(http.MethodPost, list+"/accept", url.Values{"csrf_token": {token}, "if_match": {`"7"`},
			"idempotency_key": {uuid.NewString()}, "difference": {open.String()}, "comment": {reason}})
	}
	blank := send(" ")
	status(t, "no reason", blank, http.StatusUnprocessableEntity)
	holds(t, "no reason", blank.page(t).mainText(), "Accept the difference", "Enter the reason")
	refused := send("Timing")
	status(t, "a difference no longer open", refused, http.StatusConflict)
	holds(t, "the refusal", refused.page(t).mainText(), "The difference was not accepted", "The difference is not open any more.", "consolidation.difference_not_open")
	if got := textarea(refused.page(t).form(list + "/accept")); got != "Timing" {
		t.Errorf("the reason typed: got %q, want it kept", got)
	}
	// Refused from a page further on of one status: that page is read
	// again, and the form on it keeps the reason and its address.
	st.mu.Lock()
	st.queries = nil
	st.mu.Unlock()
	further := b.do(http.MethodPost, list+"/accept?page=d1&status=open", url.Values{"csrf_token": {token}, "if_match": {`"7"`},
		"idempotency_key": {uuid.NewString()}, "difference": {open.String()}, "comment": {"Later"}})
	status(t, "refused on a further page", further, http.StatusConflict)
	if !asked(st, "page_token", "d1") || !asked(st, "status", "open") {
		t.Error("refused on a further page: the page the form was on is not read again")
	}
	if got := textarea(further.page(t).form(list + "/accept?page=d1&status=open")); got != "Later" {
		t.Errorf("refused on a further page: the reason typed: got %q, want it kept", got)
	}
	st.routes[accept] = answer(200, consolDifferenceJSON(open, "accepted", ""))
	done := send("Timing")
	if done.status != http.StatusSeeOther || done.location() != list+"?done=accepted" {
		t.Errorf("accepted: got %d to %q, want the differences", done.status, done.location())
	}

	// Someone who may only read is offered no acceptance; nor is anyone on
	// a run that is final.
	_, viewer, _ := stubStack(t, consolStub(run, final, open, permReadConsolidation))
	if got := viewer.get(list + "?accept=" + open.String()).page(t); len(got.all("form", "erp-action-form")) != 0 || acceptLinks(got) != 0 {
		t.Error("a reader: offered the acceptance")
	}
	if n := acceptLinks(d); n != 1 {
		t.Errorf("the open difference: got %d ways to accept on the page, want 1", n)
	}
	holds(t, "a reader's run", viewer.get(consolRunPath(run)).page(t).mainText(), "You do not have the permission to finalize or discard runs.")
	st.routes["GET /v1/consolidation-runs/"+final.String()+"/differences"] = answer(200, consolDifferencesJSON(open))
	if got := b.get(consolRunPath(final) + "/differences").page(t); acceptLinks(got) != 0 {
		t.Error("a final run: offers the acceptance of a difference")
	}
}

// acceptLinks counts the page's links that offer a difference's
// acceptance.
func acceptLinks(p page) int {
	n := 0
	for _, a := range p.all("a", "") {
		if strings.Contains(attrOf(a, "href"), "accept=") {
			n++
		}
	}
	return n
}

// TestConsolidationStatementsStubbed: the balance sheet and the profit
// and loss show the API's figures in their sections and nothing the API
// did not return: each account once, the section totals and the closing
// totals as given, amounts debit positive with a credit in parentheses;
// an account leads to its translated balances; a statement the API
// refuses says why in its place; a run with no statements in its status
// offers none, and a statement's address says they come once computed.
func TestConsolidationStatementsStubbed(t *testing.T) {
	t.Parallel()
	run, final, open := uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, consolPerms...)
	st.routes["GET /v1/consolidation-runs/"+final.String()+"/statements/"] = answer(409, problemJSON(409, "consolidation.run_not_computed"))
	_, b, _ := stubStack(t, st)
	sheet := b.get(consolRunPath(run) + "/statements/balance_sheet?page=s1").page(t)
	holds(t, "the balance sheet", sheet.mainText(), "Consolidated balance sheet Period end 2026-11-30",
		"Group account Reported Eliminations Consolidated",
		"Assets G1000 Other assets 5,300.00 EUR 0.00 EUR 5,300.00 EUR G1250 Intercompany receivables 900.00 EUR (900.00) EUR 0.00 EUR Total assets 6,200.00 EUR (900.00) EUR 5,300.00 EUR",
		"Liabilities G2000 Liabilities (2,800.00) EUR 0.00 EUR (2,800.00) EUR Total liabilities (2,800.00) EUR 0.00 EUR (2,800.00) EUR",
		"Equity G3900 Currency translation reserve Translation reserve (100.00) EUR 0.00 EUR (100.00) EUR Total equity (100.00) EUR 0.00 EUR (100.00) EUR",
		"Other accounts G9000 Statistical hedging 1.00 EUR 0.00 EUR 1.00 EUR",
		"Profit or loss of the fiscal year through the period (3,300.00) EUR 900.00 EUR (2,400.00) EUR",
		"The accounts continue on another page", "Every figure is in EUR and debit positive")
	if more := nextPageOf(sheet, 0); more != consolRunPath(run)+"/statements/balance_sheet?page=s2" {
		t.Errorf("the statement's next page: got %q", more)
	}
	if !asked(st, "page_token", "s1") || !asked(st, "page_size", "500") {
		t.Error("the statement: not asked at the page and the API's largest page size")
	}
	found := false
	for _, a := range sheet.all("a", "") {
		found = found || attrOf(a, "href") == consolRunPath(run)+"?group_account=G1250&tab=balances"
	}
	if !found {
		t.Error("the account G1250: no link to its translated balances")
	}
	pl := b.get(consolRunPath(run) + "/statements/profit_and_loss").page(t)
	holds(t, "the profit and loss", pl.mainText(), "Consolidated profit and loss",
		"Revenue G4000 Revenue (400.00) EUR 0.00 EUR (400.00) EUR Total revenue (400.00) EUR 0.00 EUR (400.00) EUR",
		"Expenses G5000 Expenses 150.00 EUR 0.00 EUR 150.00 EUR Total expenses 150.00 EUR 0.00 EUR 150.00 EUR",
		"Profit or loss of the fiscal year through the period (250.00) EUR 0.00 EUR (250.00) EUR Attributable to non-controlling interests 0.00 EUR 0.00 EUR 0.00 EUR Attributable to owners of the parent (250.00) EUR",
		"Other comprehensive income Translation differences of the fiscal year through the period (40.00) EUR 0.00 EUR (40.00) EUR of which translation of group-currency revaluation differences (4.00) EUR",
		"Total comprehensive income (290.00) EUR 0.00 EUR (290.00) EUR Attributable to non-controlling interests 0.00 EUR",
		"Translation reserve by company", "1000 Acme Corp US Subsidiary 100 (60.00) EUR (40.00) EUR (100.00) EUR (4.00) EUR 0.00 EUR 0.00 EUR (40.00) EUR",
		"The run the reserve opens from")
	if strings.Contains(pl.mainText(), "continue on another page") {
		t.Error("a whole statement: says it continues")
	}
	none := b.get(consolRunPath(final) + "/statements/balance_sheet")
	status(t, "a statement of a run without figures", none, http.StatusConflict)
	holds(t, "the refusal", none.page(t).mainText(), "The statement could not be shown", "The run is not a draft with figures", "Final")
	status(t, "a statement the workspace does not have", b.get(consolRunPath(run)+"/statements/cash_flow"), http.StatusNotFound)
	status(t, "a run that is no id", b.get("/consolidation/x/statements/balance_sheet"), http.StatusNotFound)

	// A run with no statements in its status (the crawl's findings: a
	// 409): its page offers no statement, and a statement's address says
	// they come once it is computed, asking the API nothing more.
	for _, state := range []string{"queued", "running", "failed", "discarded"} {
		waiting := uuid.New()
		st.routes["GET /v1/consolidation-runs/"+waiting.String()] = answer(200, consolRunJSON(waiting, state, ""))
		st.routes["GET /v1/consolidation-runs/"+waiting.String()+"/statements/"] = answer(409, problemJSON(409, "consolidation.run_not_computed"))
		if l := links(b.get(consolRunPath(waiting)).page(t)); l[ui.ConsolStatementPath(waiting.String(), ui.BalanceSheet)] ||
			l[ui.ConsolStatementPath(waiting.String(), ui.ProfitAndLoss)] {
			t.Errorf("a %s run: got its statements offered, want none", state)
		}
		notYet := b.get(ui.ConsolStatementPath(waiting.String(), ui.ProfitAndLoss))
		status(t, "a "+state+" run's statement", notYet, http.StatusOK)
		holds(t, "a "+state+" run's statement", notYet.page(t).mainText(), "No statements yet", "drawn once the run is computed")
	}
	if l := links(b.get(consolRunPath(run)).page(t)); !l[ui.ConsolStatementPath(run.String(), ui.BalanceSheet)] {
		t.Error("a computed run: got no statement offered, want its two")
	}
}

// TestConsolidationWrites: a run is started after its fields are checked
// here, and the person goes to its page, or to the list when the
// operation names no run; the API's refusal is said on the list with
// what was sent. A run is finalized and discarded at its ETag; a refusal
// is said on its page. A failed run says why and may only be discarded.
func TestConsolidationWrites(t *testing.T) {
	t.Parallel()
	run, final, open, op := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := consolStub(run, final, open, consolPerms...)
	st.routes["POST /v1/consolidation-runs"] = answer(202, operationJSON(op, "consolidation.run", "queued", `"/v1/consolidation-runs/`+run.String()+`"`, ""))
	_, b, token := stubStack(t, st)
	start := func(group, year, period string) response {
		return b.do(http.MethodPost, "/consolidation/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "group_code": {group},
			"fiscal_year": {year}, "period": {period}})
	}
	invalid := start("", "", "13")
	status(t, "a run without a group, a year and a period", invalid, http.StatusUnprocessableEntity)
	holds(t, "the form", invalid.page(t).mainText(), "Choose a group.", "Enter a fiscal year of four digits", "Enter a period from 1 to 12")
	if r := start("ACME", "2026", "11"); r.status != http.StatusSeeOther || r.location() != consolRunPath(run)+"?done=started" {
		t.Errorf("started: got %d to %q, want the run's page", r.status, r.location())
	}
	for name, resource := range map[string]string{"no resource": "null", "another resource": `"/v1/payment-runs/x"`, "no id": `"/v1/consolidation-runs/x"`} {
		st.routes["POST /v1/consolidation-runs"] = answer(202, operationJSON(op, "consolidation.run", "queued", resource, ""))
		if r := start("ACME", "2026", "11"); r.status != http.StatusSeeOther || r.location() != "/consolidation" {
			t.Errorf("%s: got %d to %q, want the list", name, r.status, r.location())
		}
	}
	st.routes["POST /v1/consolidation-runs"] = answer(422, problemJSON(422, "consolidation.rate_missing"))
	refused := start("ACME", "2026", "11")
	status(t, "a run without a rate", refused, http.StatusUnprocessableEntity)
	holds(t, "the refusal", refused.page(t).mainText(), "The run was not started", "has no closing rate for the period", "consolidation.rate_missing")
	if f := refused.page(t).form("/consolidation/new"); field(f, "fiscal_year") != "2026" || field(f, "period") != "11" {
		t.Error("the refused run: its year and period are not kept")
	}
	status(t, "a form without a key", b.do(http.MethodPost, "/consolidation/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	decide := func(id uuid.UUID, verb string, fields url.Values) response {
		fields.Set("csrf_token", token)
		return b.do(http.MethodPost, consolRunPath(id)+"/"+verb, fields)
	}
	sent := func() url.Values { return url.Values{"if_match": {`"4"`}, "idempotency_key": {uuid.NewString()}} }
	st.routes["POST /v1/consolidation-runs/"+run.String()+":finalize"] = answer(409, problemJSON(409, "consolidation.differences_open"))
	open2 := decide(run, "finalize", sent())
	status(t, "differences open", open2, http.StatusConflict)
	holds(t, "the refusal", open2.page(t).mainText(), "The run was not changed", "Intercompany differences of the run are still open", "Finalize run")
	st.routes["POST /v1/consolidation-runs/"+run.String()+":finalize"] = answer(200, consolRunJSON(run, "final", ""))
	if r := decide(run, "finalize", sent()); r.status != http.StatusSeeOther || r.location() != consolRunPath(run)+"?done=finalized" {
		t.Errorf("finalized: got %d to %q", r.status, r.location())
	}
	st.routes["POST /v1/consolidation-runs/"+run.String()+":discard"] = answer(200, consolRunJSON(run, "discarded", ""))
	if r := decide(run, "discard", sent()); r.status != http.StatusSeeOther || r.location() != consolRunPath(run)+"?done=discarded" {
		t.Errorf("discarded: got %d to %q", r.status, r.location())
	}
	status(t, "a decision without the version", decide(run, "finalize", url.Values{"idempotency_key": {uuid.NewString()}}), http.StatusBadRequest)
	status(t, "a decision on no run", b.do(http.MethodPost, "/consolidation/x/discard", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "an acceptance on no run", b.do(http.MethodPost, "/consolidation/x/differences/accept", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	noDifference := sent()
	noDifference.Set("csrf_token", token)
	status(t, "an acceptance of no difference", b.do(http.MethodPost, consolRunPath(run)+"/differences/accept", noDifference), http.StatusBadRequest)
	status(t, "an acceptance without the version", b.do(http.MethodPost, consolRunPath(run)+"/differences/accept",
		url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "difference": {open.String()}}), http.StatusBadRequest)

	failed := uuid.New()
	st.routes["GET /v1/consolidation-runs/"+failed.String()] = answer(200, consolRunJSON(failed, "failed",
		`,"members":[],"difference_counts":[],"problem":{"code":"consolidation.account_unmapped","detail":"Account 199999 of company 1000 has no group account."}`))
	f := b.get(consolRunPath(failed)).page(t)
	holds(t, "the failed run", f.mainText(), "Failed", "The run failed", "Account 199999 of company 1000 has no group account.", "consolidation.account_unmapped",
		"The run has not read its companies yet.", "Discard run")
	if strings.Contains(f.mainText(), "Finalize run") {
		t.Error("a failed run: offers its finalization")
	}
	queued := uuid.New()
	st.routes["GET /v1/consolidation-runs/"+queued.String()] = answer(200, consolRunJSON(queued, "queued", `,"members":[],"difference_counts":[]`))
	holds(t, "the queued run", b.get(consolRunPath(queued)).page(t).mainText(), "Queued", "The run is being computed", "Reload the run")
}

// TestConsolidationUnavailable: an API that cannot answer makes a page
// unavailable, never a half page; its 401 signs the person in again; a
// run it refuses is said on a page of its own, one it does not know is
// not found; a list of a run it refuses is said in its place, and the
// groups it does not list leave the list without the new run.
func TestConsolidationUnavailable(t *testing.T) {
	t.Parallel()
	id, difference := uuid.New(), uuid.New()
	me := answer(200, meJSON(consolPerms...))
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	run := answer(200, consolRunJSON(id, "computed", ""))
	groups := answer(200, consolGroupsJSON)
	path, api := consolRunPath(id), "/v1/consolidation-runs/"+id.String()
	accept := path + "/differences/accept"
	back := "return=%2Fconsolidation%2F" + id.String()
	type routes = map[string]http.HandlerFunc
	for name, tc := range map[string]struct {
		routes   routes
		method   string
		path     string
		status   int
		location string
		says     string
	}{
		"list: who am I, 401":        {routes{"GET /v1/me": challenge}, http.MethodGet, "/consolidation", http.StatusSeeOther, "return=%2Fconsolidation", ""},
		"list: unavailable":          {routes{"GET /v1/me": me, "GET /v1/consolidation-groups": groups, "GET /v1/consolidation-runs": unavailable}, http.MethodGet, "/consolidation", http.StatusServiceUnavailable, "", ""},
		"list: refused":              {routes{"GET /v1/me": me, "GET /v1/consolidation-groups": forbidden, "GET /v1/consolidation-runs": forbidden}, http.MethodGet, "/consolidation", http.StatusForbidden, "", "The consolidation runs could not be shown"},
		"list: no groups":            {routes{"GET /v1/me": me, "GET /v1/consolidation-groups": unavailable, "GET /v1/consolidation-runs": answer(200, `{"items":[]}`)}, http.MethodGet, "/consolidation", http.StatusOK, "", "No consolidation run matches."},
		"start: who am I, 401":       {routes{"GET /v1/me": challenge}, http.MethodPost, "/consolidation/new", http.StatusOK, "return=%2Fconsolidation", ""},
		"start: unavailable":         {routes{"GET /v1/me": me, "POST /v1/consolidation-runs": unavailable}, http.MethodPost, "/consolidation/new", http.StatusServiceUnavailable, "", ""},
		"run: who am I, 401":         {routes{"GET /v1/me": challenge}, http.MethodGet, path, http.StatusSeeOther, back, ""},
		"run: unavailable":           {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable, "", ""},
		"run: refused":               {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": forbidden}, http.MethodGet, path, http.StatusForbidden, "", "You do not have the permission this needs."},
		"run: unknown":               {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": answer(404, problemJSON(404, "request.not_found"))}, http.MethodGet, path, http.StatusNotFound, "", ""},
		"run: no id":                 {routes{}, http.MethodGet, "/consolidation/x", http.StatusNotFound, "", ""},
		"balances: 503":              {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/balances": unavailable}, http.MethodGet, path + "?tab=balances", http.StatusServiceUnavailable, "", ""},
		"balances: refused":          {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/balances": forbidden}, http.MethodGet, path + "?tab=balances", http.StatusOK, "", "You do not have the permission this needs."},
		"entries: 503":               {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/entries": unavailable}, http.MethodGet, path + "?tab=entries", http.StatusServiceUnavailable, "", ""},
		"entries: refused":           {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/entries": forbidden}, http.MethodGet, path + "?tab=entries", http.StatusOK, "", "You do not have the permission this needs."},
		"decision: who am I, 401":    {routes{"GET /v1/me": challenge}, http.MethodPost, path + "/finalize", http.StatusOK, back, ""},
		"decision: unavailable":      {routes{"GET /v1/me": me, "POST /v1/consolidation-runs/": unavailable}, http.MethodPost, path + "/discard", http.StatusServiceUnavailable, "", ""},
		"differences: who am I, 401": {routes{"GET /v1/me": challenge}, http.MethodGet, path + "/differences", http.StatusSeeOther, back + "%2Fdifferences", ""},
		"differences: no id":         {routes{}, http.MethodGet, "/consolidation/x/differences", http.StatusNotFound, "", ""},
		"differences: no run":        {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": unavailable}, http.MethodGet, path + "/differences", http.StatusServiceUnavailable, "", ""},
		"differences: 503":           {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/differences": unavailable}, http.MethodGet, path + "/differences", http.StatusServiceUnavailable, "", ""},
		"differences: refused":       {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/differences": forbidden}, http.MethodGet, path + "/differences", http.StatusOK, "", "You do not have the permission this needs."},
		"accept: who am I, 401":      {routes{"GET /v1/me": challenge}, http.MethodPost, accept, http.StatusOK, back + "%2Fdifferences", ""},
		"accept: unavailable":        {routes{"GET /v1/me": me, "POST /v1/consolidation-runs/": unavailable}, http.MethodPost, accept, http.StatusServiceUnavailable, "", ""},
		"statement: who am I, 401":   {routes{"GET /v1/me": challenge}, http.MethodGet, path + "/statements/balance_sheet", http.StatusSeeOther, back + "%2Fstatements%2Fbalance_sheet", ""},
		"statement: no run":          {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": unavailable}, http.MethodGet, path + "/statements/balance_sheet", http.StatusServiceUnavailable, "", ""},
		"statement: 503":             {routes{"GET /v1/me": me, "GET /v1/consolidation-runs/": run, "GET " + api + "/statements/": unavailable}, http.MethodGet, path + "/statements/profit_and_loss", http.StatusServiceUnavailable, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
					"group_code": {"ACME"}, "fiscal_year": {"2026"}, "period": {"11"}, "comment": {"Timing"}, "difference": {difference.String()}})
			}
			if r.status != tc.status || !strings.HasSuffix(r.next(t), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.next(t), tc.status, tc.location)
			}
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
			if name == "list: no groups" && strings.Contains(r.body, "/consolidation/new") {
				t.Error("the groups not listed: the new run is offered")
			}
		})
	}
}
