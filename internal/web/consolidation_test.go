package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// consolData is what consolStack's tenant holds.
type consolData struct {
	f          fixture.Env
	run        uuid.UUID    // November 2026 of group ACME, computed
	controller pgtest.Actor // starts, finalizes and discards runs and accepts differences
	viewer     pgtest.Actor // may read consolidation alone
	outsider   pgtest.Actor // may read nothing
}

// withIntercompany is fixture.Consolidation's group with intercompany
// revenue and expenses eliminated too (IC_RESULTS, tolerance 1.00) and
// the accounts of both eliminations in both companies.
func withIntercompany(doc *config.Config) {
	fixture.Consolidation(doc)
	cs := &doc.Consolidation
	cs.Accounts = append(cs.Accounts, config.GroupAccount{Number: "G4250", Name: "Intercompany revenue", Type: config.Revenue},
		config.GroupAccount{Number: "G5250", Name: "Intercompany expenses", Type: config.Expense})
	cs.Eliminations = append(cs.Eliminations, config.Elimination{Code: "IC_RESULTS", Name: "Intercompany revenue and expenses",
		Accounts: []string{"G4250", "G5250"}, DifferenceAccount: "G6950", Tolerance: "1.00"})
	for _, code := range []string{"1000", "2000"} {
		co := doc.Company(code)
		co.ChartOfAccounts = append(co.ChartOfAccounts,
			config.Account{Number: "125000", Name: "Intercompany receivables", Type: config.Asset, GroupAccount: "G1250"},
			config.Account{Number: "225000", Name: "Intercompany payables", Type: config.Liability, GroupAccount: "G2250"},
			config.Account{Number: "425000", Name: "Intercompany revenue", Type: config.Revenue, GroupAccount: "G4250"},
			config.Account{Number: "525000", Name: "Intercompany expenses", Type: config.Expense, GroupAccount: "G5250"})
	}
}

// consolEntry posts a manual entry of the company on 10 November 2026:
// the debit account against the credit account, the line of an
// intercompany account naming the partner.
func consolEntry(t *testing.T, f fixture.Env, company uuid.UUID, code, currency, debit, credit, amount string, partner uuid.UUID) {
	t.Helper()
	line := func(account, amount string) string {
		tp := ""
		if strings.HasSuffix(account, "25000") {
			tp = fmt.Sprintf(`, "trading_partner_id": %q`, partner)
		}
		return fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": %q}%s}`, f.Account(t, code, account), amount, currency, tp)
	}
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-11-10", "posting_date": "2026-11-10",
		"currency": %q, "lines": [%s, %s]}`, company, currency, line(debit, amount), line(credit, "-"+amount)), "")
}

// carryOutConsolidation carries a run out as its workflow does, each step
// committed in its own transaction as the tenant's person.
func carryOutConsolidation(t *testing.T, f fixture.Env, run uuid.UUID) {
	t.Helper()
	h := app.Consolidation(app.Config{})
	step := func(name string, fn func(ctx context.Context) error) {
		t.Helper()
		if err := apitest.Committed(t, f.Tenant, f.Tenant.Human, fn); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var companies []uuid.UUID
	step("prepare", func(ctx context.Context) error {
		var err error
		companies, err = h.PrepareConsolidationRun(ctx, run)
		return err
	})
	for _, c := range companies {
		step("translate "+c.String(), func(ctx context.Context) error { return h.TranslateMember(ctx, run, c) })
	}
	step("eliminate", func(ctx context.Context) error { return h.EliminateConsolidationRun(ctx, run) })
	step("complete", func(ctx context.Context) error { return h.CompleteConsolidationRun(ctx, run) })
}

// lockNovember closes and locks November 2026 of both companies, and
// October of company 1000, where its acquisition is measured, as the
// ledger's period operations do: a run is finalized on the periods it
// read, locked.
func lockNovember(t *testing.T, f fixture.Env) {
	t.Helper()
	for _, st := range []string{"closed", "locked"} {
		pgtest.Exec(t, `UPDATE ledger.period_status SET status = $2, version = version + 1 WHERE tenant_id = $1 AND fiscal_year = 2026
			AND (period = 11 OR (period = 10 AND legal_entity_id = $3)) AND ledger_id = (SELECT id FROM ledger.ledger WHERE tenant_id = $1 AND is_leading)`,
			f.Tenant.ID, st, f.US)
	}
}

// consolStack is the workspace in front of a configured tenant with the
// group ACME (company 2000, in EUR, holding company 1000, in USD) and
// its November 2026 computed. Company 1000 has a receivable of USD
// 1,000.00 from company 2000 (EUR 900.00 at the closing rate 0.90),
// which has a payable of EUR 895.00 to it: within the tolerance, so
// matched; and revenue of USD 200.00 from company 2000 (EUR 170.00 at
// the rate of its day, 0.85), which has an expense of EUR 150.00 from
// it: a difference of EUR 20.00, open. A controller holds every
// permission, a viewer may only read, an outsider nothing.
func consolStack(t *testing.T) (*stack, *consolData) {
	t.Helper()
	d := &consolData{}
	perms := []string{permReadConsolidation, permManageRuns, permFinalizeRuns, permAcceptDifferences, "ledger.entry.read", "ledger.entry.post",
		"platform.operation.read"}
	s := newStack(t, stackOptions{permissions: perms, extend: withIntercompany, seed: func(f fixture.Env) {
		d.f = f
		pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
			VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-10-01', 0.85, 'ECB', $2),
			       ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-11-30', 0.9, 'ECB', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
		// Both companies on one fiscal calendar, as a group's are.
		pgtest.Exec(t, `UPDATE tenancy.legal_entity u SET fiscal_calendar_id = d.fiscal_calendar_id, version = u.version + 1
			FROM tenancy.legal_entity d WHERE u.id = $1 AND d.id = $2`, f.US, f.DE)
		pgtest.Exec(t, `UPDATE ledger.period_status u SET calendar_id = d.fiscal_calendar_id, version = u.version + 1
			FROM tenancy.legal_entity d WHERE u.legal_entity_id = $1 AND d.id = $2`, f.US, f.DE)
		consolEntry(t, f, f.US, "1000", "USD", "125000", "100000", "1000.00", f.DE)
		consolEntry(t, f, f.US, "1000", "USD", "100000", "425000", "200.00", f.DE)
		consolEntry(t, f, f.DE, "2000", "EUR", "100000", "225000", "895.00", f.US)
		consolEntry(t, f, f.DE, "2000", "EUR", "525000", "100000", "150.00", f.US)
		lockNovember(t, f)
		o, _ := f.Must(202, "POST", "/v1/consolidation-runs", `{"group_code": "ACME", "fiscal_year": 2026, "period": 11}`, "")
		d.run = uuid.MustParse(strings.TrimPrefix(o["resource"].(string), "/v1/consolidation-runs/"))
		carryOutConsolidation(t, f, d.run)
		d.controller = f.Person(t, "controller")
		d.viewer = roleHolder(t, f, "viewer", permReadConsolidation, "ledger.entry.read")
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// TestConsolidationJob is the group accountant's job in the workspace,
// against the API: the list shows November's draft with its open
// difference; the run shows its companies with their closing rates, its
// translated balances and its elimination entries; the balance sheet and
// the profit and loss show the API's figures; finalizing is refused
// while a difference is open; the difference is accepted with a reason
// and the run finalized; a second run is started from the list, waits,
// is computed and discarded. Each page calls only the operations its
// inventory lists.
func TestConsolidationJob(t *testing.T) {
	t.Parallel()
	s, d := consolStack(t)
	b := s.as(d.controller)
	rec := recordCalls(t, s)
	path := consolRunPath(d.run)

	list := b.get("/consolidation?status=computed&group_code=ACME&fiscal_year=2026&period=11")
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /consolidation", rec.take())
	holds(t, "the list", list.page(t).mainText(), "New run", "ACME Acme group Period 11 of 2026 2026-11-30 Draft 1")
	current := ""
	for _, a := range list.page(t).all("a", "erp-sidenav-item") {
		if attrOf(a, "aria-current") == "page" {
			current = attrOf(a, "href")
		}
	}
	if current != "/consolidation" {
		t.Errorf("navigation: the current entry is %q, want /consolidation", current)
	}

	holds(t, "the run", b.get(path).page(t).mainText(), "Consolidation run ACME Draft", "Group currency EUR", "2000 Acme GmbH Parent EUR – – 1 – Locked",
		"1000 Acme Corp US Subsidiary USD 100 Period 11 of 2026 0.9 2026-11-30 Locked", "Within tolerance 1 Open 1", "Finalize run", "Discard run")
	inventoried(t, "GET /consolidation/{id}", rec.take())
	holds(t, "the balances", b.get(path+"?tab=balances&group_account=G1250").page(t).mainText(),
		"1000 Acme Corp US Balance G1250 Intercompany receivables 125000 Intercompany receivables 2000 Acme GmbH 1,000.00 USD 0.9 850.00 EUR 900.00 EUR",
		"Total local amount 1,000.00 USD", "Total group amount as booked 850.00 EUR", "Total group amount 900.00 EUR")
	inventoried(t, "GET /consolidation/{id}", rec.take())
	holds(t, "the entries", b.get(path+"?tab=entries").page(t).mainText(), "Intercompany 2 1,070.00 EUR",
		"Elimination IC_BALANCES Intercompany receivables and payables Company 1000 Acme Corp US Partner 2000 Acme GmbH",
		"1 G1250 Intercompany receivables 1000 Acme Corp US 125000 Intercompany receivables 2000 Acme GmbH – (900.00) EUR",
		"2 G2250 Intercompany payables 2000 Acme GmbH 225000 Intercompany payables 1000 Acme Corp US – 895.00 EUR",
		"3 G6950 Intercompany differences – – – – 5.00 EUR Debits 900.00 EUR")
	inventoried(t, "GET /consolidation/{id}", rec.take())
	holds(t, "the balance sheet", b.get(path+"/statements/balance_sheet").page(t).mainText(), "Consolidated balance sheet Period end 2026-11-30",
		"G1250 Intercompany receivables 900.00 EUR (900.00) EUR 0.00 EUR", "Total assets 925.00 EUR (900.00) EUR 25.00 EUR",
		"Total liabilities (895.00) EUR 895.00 EUR 0.00 EUR", "G3900 Currency translation reserve Translation reserve (10.00) EUR 0.00 EUR (10.00) EUR",
		"Total equity (10.00) EUR 0.00 EUR (10.00) EUR", "Profit or loss of the fiscal year through the period (20.00) EUR 5.00 EUR (15.00) EUR")
	inventoried(t, "GET /consolidation/{id}/statements/{statement}", rec.take())
	holds(t, "the profit and loss", b.get(path+"/statements/profit_and_loss").page(t).mainText(), "Consolidated profit and loss",
		"Total revenue (170.00) EUR 170.00 EUR 0.00 EUR", "G6950 Intercompany differences 0.00 EUR (15.00) EUR (15.00) EUR",
		"Total expenses 150.00 EUR (165.00) EUR (15.00) EUR",
		"Profit or loss of the fiscal year through the period (20.00) EUR 5.00 EUR (15.00) EUR Attributable to non-controlling interests 0.00 EUR 0.00 EUR 0.00 EUR Attributable to owners of the parent (20.00) EUR 5.00 EUR (15.00) EUR",
		"Translation differences of the fiscal year through the period (10.00) EUR 0.00 EUR (10.00) EUR",
		"Total comprehensive income (30.00) EUR 5.00 EUR (25.00) EUR", "1000 Acme Corp US Subsidiary 100 0.00 EUR (10.00) EUR (10.00) EUR")
	inventoried(t, "GET /consolidation/{id}/statements/{statement}", rec.take())

	decide := func(verb string) response {
		f := b.get(path).page(t).form(path + "/" + verb)
		rec.take()
		return b.do(http.MethodPost, path+"/"+verb, url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")},
			"idempotency_key": {field(f, "idempotency_key")}})
	}
	early := decide("finalize")
	inventoried(t, "POST /consolidation/{id}/finalize", rec.take())
	status(t, "finalizing with a difference open", early, http.StatusConflict)
	holds(t, "the refusal", early.page(t).mainText(), "The run was not changed", "Intercompany differences of the run are still open", "consolidation.differences_open",
		"Finalize run")

	diffs := b.get(path + "/differences?status=open").page(t)
	inventoried(t, "GET /consolidation/{id}/differences", rec.take())
	holds(t, "the open difference", diffs.mainText(), "Open 1 (170.00) EUR 150.00 EUR (20.00) EUR",
		"IC_RESULTS Intercompany revenue and expenses 1000 Acme Corp US 2000 Acme GmbH (170.00) EUR 150.00 EUR (20.00) EUR 1.00 EUR Open – – Accept")
	offer := ""
	for _, a := range diffs.all("a", "") {
		if strings.Contains(attrOf(a, "href"), "accept=") {
			offer = attrOf(a, "href")
		}
	}
	form := b.get(offer).page(t).form(path + "/differences/accept?status=open")
	rec.take()
	accepted := b.do(http.MethodPost, path+"/differences/accept?status=open", url.Values{"csrf_token": {field(form, "csrf_token")}, "if_match": {field(form, "if_match")},
		"idempotency_key": {field(form, "idempotency_key")}, "difference": {field(form, "difference")}, "comment": {"Goods in transit at the period end"}})
	inventoried(t, "POST /consolidation/{id}/differences/accept", rec.take())
	if accepted.status != http.StatusSeeOther || accepted.location() != path+"/differences?done=accepted" {
		t.Fatalf("accepted: got %d to %q, want the differences: %s", accepted.status, accepted.location(), accepted.body)
	}
	after := b.get(accepted.location()).page(t)
	holds(t, "the accepted difference", after.mainText(), "The difference is accepted.", "Accepted 1 (170.00) EUR 150.00 EUR (20.00) EUR",
		"1.00 EUR Accepted controller", "Goods in transit at the period end")
	if acceptLinks(after) != 0 {
		t.Error("no difference open: an acceptance is offered")
	}

	final := decide("finalize")
	if final.status != http.StatusSeeOther || final.location() != path+"?done=finalized" {
		t.Fatalf("finalized: got %d to %q, want the run: %s", final.status, final.location(), final.body)
	}
	done := b.get(final.location()).page(t)
	holds(t, "the final run", done.mainText(), "Consolidation run ACME Final", "Finalized by controller", "The run is final", "Within tolerance 1 Accepted 1")
	if len(done.all("form", "erp-action-form")) != 0 {
		t.Error("a final run: offers a decision")
	}

	lf := b.get("/consolidation").page(t).form("/consolidation/new")
	rec.take()
	started := b.do(http.MethodPost, "/consolidation/new", url.Values{"csrf_token": {field(lf, "csrf_token")}, "idempotency_key": {field(lf, "idempotency_key")},
		"group_code": {"ACME"}, "fiscal_year": {"2026"}, "period": {"11"}})
	inventoried(t, "POST /consolidation/new", rec.take())
	second, err := uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(started.location(), "/consolidation/"), "?done=started"))
	if err != nil {
		t.Fatalf("started: got %d to %q, want the new run's page: %s", started.status, started.location(), started.body)
	}
	waiting := b.get(started.location()).page(t)
	holds(t, "the new run", waiting.mainText(), "Consolidation run ACME Queued", "The run is started.", "The run is being computed", "Reload the run",
		"The run has not read its companies yet.")
	if len(waiting.all("form", "erp-action-form")) != 0 {
		t.Error("a queued run: offers a decision")
	}
	carryOutConsolidation(t, d.f, second)
	path = consolRunPath(second)
	discarded := decide("discard")
	inventoried(t, "POST /consolidation/{id}/discard", rec.take())
	if discarded.status != http.StatusSeeOther || discarded.location() != path+"?done=discarded" {
		t.Fatalf("discarded: got %d to %q, want the run: %s", discarded.status, discarded.location(), discarded.body)
	}
	holds(t, "the discarded run", b.get(discarded.location()).page(t).mainText(), "Consolidation run ACME Discarded", "The run is discarded.")
	holds(t, "French", b.get("/consolidation", "Accept-Language", "fr-CA").page(t).mainText(), "Cycles de consolidation", "Période 11, exercice 2026",
		"Écarté 1", "Définitif –")
	holds(t, "the French balance sheet", b.get(consolRunPath(d.run)+"/statements/balance_sheet", "Accept-Language", "fr-CA").page(t).mainText(),
		"Bilan consolidé", "Total de l'actif 925,00 EUR (900,00) EUR 25,00 EUR", "Résultat de l'exercice jusqu'à la période (20,00) EUR 5,00 EUR (15,00) EUR")
}

// TestConsolidationAsOthers: a person who may only read sees the runs,
// a run, its differences and its statements, and is offered no new run,
// no decision and no acceptance; a write they send is refused by the
// API and said in its place. A person who may read nothing is told why
// on every page, and consolidation is not in their navigation.
func TestConsolidationAsOthers(t *testing.T) {
	t.Parallel()
	s, d := consolStack(t)
	path := consolRunPath(d.run)
	viewer := s.as(d.viewer)
	list := viewer.get("/consolidation")
	status(t, "the viewer's list", list, http.StatusOK)
	holds(t, "the viewer's list", list.page(t).mainText(), "Period 11 of 2026 2026-11-30 Draft 1")
	if strings.Contains(list.body, "/consolidation/new") {
		t.Error("the viewer is offered a new run")
	}
	run := viewer.get(path).page(t)
	holds(t, "the viewer's run", run.mainText(), "You do not have the permission to finalize or discard runs.")
	if len(run.all("form", "erp-action-form")) != 0 {
		t.Error("the viewer is offered a decision")
	}
	diffs := viewer.get(path + "/differences").page(t)
	holds(t, "the viewer's differences", diffs.mainText(), "IC_RESULTS Intercompany revenue and expenses")
	if acceptLinks(diffs) != 0 {
		t.Error("the viewer is offered an acceptance")
	}
	status(t, "the viewer's balance sheet", viewer.get(path+"/statements/balance_sheet"), http.StatusOK)
	sent := func() url.Values {
		return url.Values{"csrf_token": {viewer.csrf()}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()}, "group_code": {"ACME"},
			"fiscal_year": {"2026"}, "period": {"11"}, "difference": {uuid.NewString()}, "comment": {"Timing"}}
	}
	for _, action := range []string{"/consolidation/new", path + "/finalize", path + "/discard", path + "/differences/accept"} {
		r := viewer.do(http.MethodPost, action, sent())
		status(t, "the viewer's "+action, r, http.StatusForbidden)
		holds(t, action, r.page(t).mainText(), "You do not have the permission this needs.")
	}
	outsider := s.as(d.outsider)
	r := outsider.get("/consolidation")
	status(t, "the outsider's list", r, http.StatusForbidden)
	holds(t, "the outsider's list", r.page(t).mainText(), "The consolidation runs could not be shown", "You do not have the permission this needs.")
	for _, a := range r.page(t).all("a", "erp-sidenav-item") {
		if attrOf(a, "href") == "/consolidation" {
			t.Error("the outsider's navigation offers consolidation")
		}
	}
	for _, p := range []string{path, path + "/differences", path + "/statements/profit_and_loss"} {
		got := outsider.get(p)
		status(t, p, got, http.StatusForbidden)
		holds(t, p, got.page(t).mainText(), "You do not have the permission this needs.")
	}
}
