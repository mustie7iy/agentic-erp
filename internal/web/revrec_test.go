package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// revRecData is what the revenue stack seeded: company 2000's confirmed
// order of EUR 1,200.00 without a contract yet (written as the sales
// context leaves it, so no event made one), and an outsider who may only
// read contracts.
type revRecData struct {
	f        fixture.Env
	order    uuid.UUID
	outsider pgtest.Actor
}

// revRecStack is the workspace in front of a configured tenant whose
// company 2000 has the contract asset and liability accounts in its
// account determination, as the revenue context's own tests set it up.
func revRecStack(t *testing.T) (*stack, *revRecData) {
	t.Helper()
	d := &revRecData{}
	perms := []string{permRevRecRead, permWriteRevenue, permRevRecActivate, permRevRecRun, permReadSalesOrders, permReadEntries}
	s := newStack(t, stackOptions{permissions: perms, extend: func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "125000", Name: "Contract assets", Type: config.Asset},
			config.Account{Number: "245000", Name: "Contract liabilities", Type: config.Liability})
		de.AccountDetermination.ContractAsset, de.AccountDetermination.ContractLiability = "125000", "245000"
	}, seed: func(f fixture.Env) {
		d.f = f
		customer := f.Customer(t, "BP70000001", "Northwind Traders")
		d.order = f.SalesOrder(t, f.DE, customer, "EUR", "2026-01-05", "confirmed", fixture.SalesItem{Net: 120000})
		d.outsider = roleHolder(t, f, "outsider", permRevRecRead, permReadCompanies)
	}})
	return s, d
}

// revRecCount is how many of the tenant's rows the table holds.
func revRecCount(t *testing.T, f fixture.Env, table string) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM revenue.`+table+` WHERE tenant_id = $1`, []any{f.Tenant.ID}, &n)
	return n
}

// TestRevRecPages: against the real API, a revenue accountant creates the
// order's contract from its link, sends the form again and it creates
// one; the link then leads to the contract; she sets the obligation over
// the year, activates the contract (twice, activated once), reads its
// schedule, and runs recognition for May 2026 twice, posted once, then
// reads the run and the lists. Each page calls only the operations its
// inventory lists and stays far below a page's weight. An outsider is
// barred from every write.
func TestRevRecPages(t *testing.T) {
	t.Parallel()
	s, d := revRecStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	number := "SO" + d.order.String()[24:]

	newPage := b.get(ui.NewRevenueContractFor(d.order.String()))
	status(t, "the new contract", newPage, http.StatusOK)
	holds(t, "the new contract", newPage.page(t).mainText(), number, "Northwind Traders", "1,200.00")
	inventoried(t, "GET /revenue-contracts/new", rec.take())
	weigh(t, "the new contract", newPage)
	v := formValues(formByID(t, newPage.page(t), "revrec-new"))
	var created string
	for _, try := range []string{"created", "sent again"} {
		r := b.do(http.MethodPost, ui.NewRevenueContractPath, v)
		if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=created") || (created != "" && r.location() != created) {
			t.Fatalf("%s: got %d to %q, want 303 to the one contract", try, r.status, r.location())
		}
		created = r.location()
	}
	inventoried(t, "POST /revenue-contracts/new", rec.take())
	if n := revRecCount(t, d.f, "contract"); n != 1 {
		t.Errorf("the form sent twice: got %d contracts, want 1", n)
	}
	contract := strings.TrimSuffix(created, "?done=created")
	id := strings.TrimPrefix(contract, ui.RevenueContractsPath+"/")
	if again := b.get(ui.NewRevenueContractFor(d.order.String())); again.location() != contract {
		t.Errorf("the order's link again: got to %q, want its contract", again.location())
	}
	rec.take()

	draft := b.get(created)
	holds(t, "the draft", draft.page(t).mainText(), "is created, as a draft", number, "At a point in time")
	inventoried(t, "GET /revenue-contracts/{id}", rec.take())
	weigh(t, "the draft", draft)

	revRecObligationsSet(t, b, rec, id)
	revRecActivated(t, b, rec, d, id)
	revRecRunPosted(t, b, rec, d, number)

	outsider := s.as(d.outsider)
	// A reader of contracts follows the order's link to its contract.
	if led := outsider.get(ui.NewRevenueContractFor(d.order.String())); led.status != http.StatusSeeOther || led.location() != contract {
		t.Errorf("the outsider at the order's link: got %d to %q, want 303 to its contract", led.status, led.location())
	}
	for _, path := range []string{ui.RevenueContractEditPath(id), ui.NewRevenueRunPath} {
		status(t, "the outsider at "+path, outsider.get(path), http.StatusForbidden)
	}
	status(t, "the outsider's run sent", outsider.do(http.MethodPost, ui.NewRevenueRunPath, url.Values{"csrf_token": {outsider.csrf()},
		"idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
}

// revRecObligationsSet sets the contract's one obligation over 2026
// through its form.
func revRecObligationsSet(t *testing.T, b *browser, rec *recorded, id string) {
	t.Helper()
	form := b.get(ui.RevenueContractEditPath(id))
	status(t, "the obligations' form", form, http.StatusOK)
	inventoried(t, "GET /revenue-contracts/{id}/edit", rec.take())
	weigh(t, "the obligations' form", form)
	v := formValues(formByID(t, form.page(t), "revrec-edit-form"))
	v.Set(ui.RevRecField(ui.FieldRevRecTiming, 1), ui.RevRecOverTime)
	v.Set(ui.RevRecField(ui.FieldRevRecService, 1), "2026-01-01")
	v.Set(ui.RevRecField(ui.FieldRevRecServiceTo, 1), "2026-12-31")
	saved := b.do(http.MethodPost, ui.RevenueContractEditPath(id), v)
	if saved.status != http.StatusSeeOther || saved.location() != ui.RevenueContractPath(id)+"?done=changed" {
		t.Fatalf("saved: got %d to %q, want 303 to the contract", saved.status, saved.location())
	}
	inventoried(t, "POST /revenue-contracts/{id}/edit", rec.take())
}

// revRecActivated activates the contract, sends the activation again,
// and reads its schedule and the active contracts.
func revRecActivated(t *testing.T, b *browser, rec *recorded, d *revRecData, id string) {
	t.Helper()
	changed := b.get(ui.RevenueContractPath(id) + "?done=changed")
	holds(t, "changed", changed.page(t).mainText(), "The obligations are saved.", "Over time", "2026-12-31")
	rec.take()
	act := formByID(t, changed.page(t), "revrec-activate")
	for _, try := range []string{"activated", "sent again"} {
		r := b.do(http.MethodPost, attrOf(act, "action"), formValues(act))
		if r.status != http.StatusSeeOther || r.location() != ui.RevenueContractPath(id)+"?done=activated" {
			t.Fatalf("%s: got %d to %q, want 303 to the contract", try, r.status, r.location())
		}
	}
	inventoried(t, "POST /revenue-contracts/{id}/activate", rec.take())
	var status string
	pgtest.Scan(t, `SELECT status FROM revenue.contract WHERE tenant_id = $1`, []any{d.f.Tenant.ID}, &status)
	if status != "active" {
		t.Errorf("activated: got %s, want active", status)
	}
	sched := b.get(ui.RevenueContractSchedulePath(id))
	holds(t, "the schedule", sched.page(t).mainText(), "By fiscal period", "1,200.00")
	inventoried(t, "GET /revenue-contracts/{id}", rec.take())
	weigh(t, "the schedule", sched)
	list := b.get(ui.RevenueContractsPath + "?status=active")
	holds(t, "the active contracts", list.page(t).mainText(), "Northwind Traders", "1,200.00")
	inventoried(t, "GET /revenue-contracts", rec.take())
	weigh(t, "the active contracts", list)
}

// revRecRunPosted runs recognition for May 2026 through the form twice,
// posted once, and reads the run and the runs.
func revRecRunPosted(t *testing.T, b *browser, rec *recorded, d *revRecData, number string) {
	t.Helper()
	form := b.get(ui.NewRevenueRunPath + "?legal_entity_id=" + d.f.DE.String())
	status(t, "the run's form", form, http.StatusOK)
	inventoried(t, "GET /revenue-runs/new", rec.take())
	weigh(t, "the run's form", form)
	v := formValues(formByID(t, form.page(t), "revrec-run-form"))
	v.Set(ui.FieldYear, "2026")
	v.Set(ui.FieldPeriod, "5")
	var posted string
	for _, try := range []string{"posted", "sent again"} {
		r := b.do(http.MethodPost, ui.NewRevenueRunPath, v)
		if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=posted") || (posted != "" && r.location() != posted) {
			t.Fatalf("%s: got %d to %q, want 303 to the one run", try, r.status, r.location())
		}
		posted = r.location()
	}
	inventoried(t, "POST /revenue-runs/new", rec.take())
	if n := revRecCount(t, d.f, "recognition_run"); n != 1 {
		t.Errorf("the run sent twice: got %d runs, want 1", n)
	}
	run := b.get(posted)
	holds(t, "the run", run.page(t).mainText(), "The run is posted.", number, "Period 5 of 2026")
	if !strings.Contains(run.body, "/journal/entries/") {
		t.Error("the run: got no entry's link")
	}
	inventoried(t, "GET /revenue-runs/{id}", rec.take())
	weigh(t, "the run", run)
	runs := b.get(ui.RevenueRunsPath)
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Period 5 of 2026")
	inventoried(t, "GET /revenue-runs", rec.take())
	weigh(t, "the runs", runs)
}
