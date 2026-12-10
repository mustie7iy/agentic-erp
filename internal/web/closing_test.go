package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// closingData is what closingStack's tenant holds.
type closingData struct {
	f        fixture.Env
	march    uuid.UUID    // company 2000's close of March 2026
	accrual  uuid.UUID    // the agent's accrual proposal of March
	parked   uuid.UUID    // its parked entry
	invoice  uuid.UUID    // the supplier invoice it cites
	viewer   pgtest.Actor // may read closes and entries alone
	outsider pgtest.Actor // may read nothing
}

// closingPermissions are the approver's, who starts closes, completes
// their tasks, signs them off and rejects accrual proposals, the agent's,
// who proposes them, and what the evidence is entered and posted with.
var closingPermissions = []string{permReadCloses, permManageCloses, permSignOffCloses, permDecideAccruals, "closing.accrual.propose", permReadEntries,
	"ledger.entry.park", "ledger.entry.post", permReadPeriods, "ledger.period.manage", "ledger.period.lock", "ledger.account.read",
	"ledger.cost_center.read", "ledger.cost_center.change", "agents.session.record", permReadInvoices, "payables.invoice.capture",
	"payables.invoice.post", "procurement.order.read"}

// withClosing is the configuration of closingStack's tenant: company 2000
// keeps 2L beside 0L, signs its closes off without separation, reports
// variances against the prior period and credits accruals to 219500; a
// close is a manual task and, waiting for it, the parked-entries check.
func withClosing(doc *config.Config) {
	fixture.Parallel(doc)
	for i := range doc.Companies {
		doc.Companies[i].Close.SignOffSeparation = new(false)
	}
	doc.Close.Tasks = []config.CloseTask{
		{Code: "AP_CUTOFF", Name: "Supplier invoices of the period entered", Kind: config.CloseManual, DueDay: 2},
		{Code: "NO_PARKED", Name: "No entry of the period left parked", Kind: config.CloseCheck, Check: "no_parked_entries", DueDay: 3,
			DependsOn: []string{"AP_CUTOFF"}},
	}
	co := doc.Company("2000")
	co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "219500", Name: "Accrued liabilities", Type: config.Liability})
	co.Close.AccrualAccount = "219500"
	co.Close.Variance = &config.CloseVariance{Bases: []string{config.BasisPriorPeriod}, ThresholdAmount: "100.00", ThresholdPercent: "10"}
}

// closingStack is the workspace in front of a configured tenant whose
// approver closes company 2000's March 2026: its close started, and the
// close agent's accrual proposal of 100.00 for the courier, citing a
// posted supplier invoice, parked; a person may only read closes and one
// may read nothing.
func closingStack(t *testing.T) (*stack, *closingData) {
	t.Helper()
	d := &closingData{}
	s := newStack(t, stackOptions{permissions: closingPermissions, extend: withClosing, seed: func(f fixture.Env) {
		d.f = f
		march, _ := f.Must(201, "POST", "/v1/period-closes", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 3}`, f.DE), "")
		d.march = uuid.MustParse(apitest.String(t, march, "id"))
		f.Tenant.AllCompanies(t, f.Tenant.Agent)
		agent := f.As(f.Tenant.Agent)
		session, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Propose the accruals of March", "model": "erp-default"}`, "")
		d.invoice = f.SupplierInvoice(t, f.Supplier, "COURIER-02", "119.00", "19.00", f.AccountItem(t, "Courier of February", "100.00"))
		_, tag := f.Must(200, "GET", "/v1/supplier-invoices/"+d.invoice.String(), "", "")
		f.Must(200, "POST", "/v1/supplier-invoices/"+d.invoice.String()+":post", `{"posting_date": "2026-03-12"}`, tag)
		a, _ := agent.Must(201, "POST", "/v1/accrual-proposals", fmt.Sprintf(`{"session_id": %q, "close_id": %q, "account_id": %q,
			"amount": {"amount": "100.00", "currency": "EUR"}, "description": "Courier of March",
			"reason": "The courier invoices monthly; March's invoice has not arrived.", "evidence": [{"kind": "supplier_invoice", "document_id": %q}],
			"supplier_id": %q}`, apitest.String(t, session, "id"), d.march, f.Account(t, "2000", "520000"), d.invoice, f.Supplier), "")
		d.accrual, d.parked = uuid.MustParse(apitest.String(t, a, "id")), uuid.MustParse(apitest.String(t, a, "parked_entry_id"))
		d.viewer = roleHolder(t, f, "viewer", permReadCloses, permReadEntries)
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// closingForm posts the form of page that posts to action, with the
// fields given besides its hidden ones.
func closingForm(b *browser, page, action string, fields url.Values) response {
	b.s.t.Helper()
	return postForm(b, b.get(page).page(b.s.t).form(action), action, fields)
}

// closingDone checks a decision went back to the page with its notice.
func closingDone(t *testing.T, b *browser, what string, r response, want string) page {
	t.Helper()
	status(t, what, r, http.StatusSeeOther)
	p := b.get(r.location()).page(t)
	holds(t, what, p.mainText(), want)
	return p
}

// closingRefused checks a decision is refused with status, the page
// saying why.
func closingRefused(t *testing.T, what string, r response, want int, texts ...string) {
	t.Helper()
	status(t, what, r, want)
	holds(t, what, r.page(t).mainText(), texts...)
}

// TestClosesList: the closes' list shows each close with its tasks'
// counts and filters by status, company and year; a close is started
// from it, the person landing on the new close; a period that is none, a
// form without a company and a close the company already has are said on
// the list, which keeps what was typed.
func TestClosesList(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	l := b.get("/closing").page(t)
	inventoried(t, "GET /closing", rec.take())
	holds(t, "the list", l.mainText(), "Period 3 of 2026 Acme GmbH 2026-03-31 Open 0 of 2 done 2 overdue", "Start a close")
	if got := field(l.form(ui.ClosingStartPath), "fiscal_year"); got != "" {
		t.Errorf("the start form's year without a company: got %q, want none", got)
	}
	dated := b.get("/closing?legal_entity_id=" + d.f.DE.String()).page(t)
	if got := field(dated.form(ui.ClosingStartPath), "fiscal_year"); got != strconv.Itoa(s.clock.Now().UTC().Year()) {
		t.Errorf("the start form's year: got %q, want the year of the company's date today", got)
	}
	for query, want := range map[string]string{"status=signed_off": "No period close matches these filters.", "status=open&fiscal_year=2026": "Period 3 of 2026",
		"legal_entity_id=" + d.f.US.String(): "No period close matches these filters.", "legal_entity_id=" + d.f.DE.String(): "Period 3 of 2026"} {
		holds(t, "the list filtered by "+query, b.get("/closing?"+query).page(t).mainText(), want)
	}
	closingRefused(t, "a year that is none", b.get("/closing?fiscal_year=26"), http.StatusUnprocessableEntity, "Enter the fiscal year as four digits, for example 2026.")
	closingRefused(t, "a company that is no id", b.get("/closing?legal_entity_id=x"), http.StatusBadRequest, "A filter in the address is not valid.")

	start := func(company, year, period string) response {
		return closingForm(b, "/closing", ui.ClosingStartPath, url.Values{"legal_entity_id": {company}, "fiscal_year": {year}, "fiscal_period": {period}})
	}
	closingRefused(t, "a period that is none", start(d.f.DE.String(), "2026", "13b"), http.StatusUnprocessableEntity, "Enter a period from 1 to 12.")
	closingRefused(t, "no company and no year", start("", "", "2"), http.StatusUnprocessableEntity, "Choose the company.", "Enter the fiscal year as four digits, for example 2026.")
	rec.take()
	r := start(d.f.DE.String(), "2026", "2")
	inventoried(t, "POST /closing/start", rec.take())
	p := closingDone(t, b, "a close started", r, "The close is started. Its tasks are below.")
	holds(t, "the new close", p.mainText(), "Close of period 2 of 2026", "Supplier invoices of the period entered")
	rec.take()
	again := start(d.f.DE.String(), "2026", "2")
	inventoried(t, "POST /closing/start", rec.take())
	closingRefused(t, "the same close again", again, http.StatusConflict, "The close was not started", "The company already has a close of this period. Open it from the list.",
		"Period 2 of 2026 Acme GmbH")
	if got := formValues(again.page(t).form(ui.ClosingStartPath)).Get("fiscal_period"); got != "2" {
		t.Errorf("the refused form's period: got %q, want what was typed", got)
	}
	closingRefused(t, "a special period", start(d.f.DE.String(), "2026", "13"), http.StatusUnprocessableEntity, "Special periods (13 to 16) belong to the year-end close.")
}

// TestCloseWorklist: the worklist shows the person's own open tasks
// unless everyone's are asked for, each linked to its close with the task
// chosen; filters that cannot be read are said.
func TestCloseWorklist(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	mine := b.get("/closing/tasks").page(t)
	inventoried(t, "GET /closing/tasks", rec.take())
	holds(t, "my tasks", mine.mainText(), "No task matches these filters.")
	all := b.get("/closing/tasks?assignee=all&legal_entity_id=" + d.f.DE.String()).page(t)
	holds(t, "everyone's tasks", all.mainText(), "Supplier invoices of the period entered Period 3 of 2026 Acme GmbH 2026-04-02 Open Overdue Manual",
		"No entry of the period left parked Period 3 of 2026 Acme GmbH 2026-04-03 Open Overdue Waits for another task Check")
	linked := false
	for _, a := range all.all("a", "") {
		linked = linked || attrOf(a, "href") == closePath(d.march)+"?task=NO_PARKED#task"
	}
	if !linked {
		t.Errorf("everyone's tasks: got no link to the task on its close in %s", all.raw)
	}
	holds(t, "the done tasks", b.get("/closing/tasks?assignee=all&status=done").page(t).mainText(), "No task matches these filters.")
	holds(t, "tasks of every status", b.get("/closing/tasks?assignee=all&status=all").page(t).mainText(), "Supplier invoices of the period entered")
	for _, query := range []string{"assignee=someone", "legal_entity_id=x"} {
		closingRefused(t, "the worklist with "+query, b.get("/closing/tasks?"+query), http.StatusBadRequest, "A filter in the address is not valid.")
	}
}

// closePeriods closes the periods the close of March covers, as their
// own pages do.
func closePeriods(t *testing.T, d *closingData) {
	t.Helper()
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND legal_entity_id = $2 AND fiscal_year = 2026
		AND period = 3`, d.f.Tenant.ID, d.f.DE)
}

// TestCloseTasksAndSignOff: a close's page is about one task at a time.
// A manual task is completed with a note and reopened with a reason; a
// check task waits for the task before it, then fails on the accrual's
// parked entry, which the page lists and links; the sign-off is refused
// while a check fails and while a period is open, each said in the
// cockpit's words; once the proposal is rejected and the periods are
// closed, the check passes and the sign-off locks the periods, after
// which the page offers no decision.
func TestCloseTasksAndSignOff(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	path := closePath(d.march)
	p := b.get(path).page(t)
	inventoried(t, "GET /closing/{id}", rec.take())
	holds(t, "the close", p.mainText(), "Close of period 3 of 2026 Open", "Task Supplier invoices of the period entered Code AP_CUTOFF", "Mark as done",
		"Checklist 0 of 2 done", "0L Leading ledger Leading Open 2L HGB Open", "Show this close's accrual proposals")
	holds(t, "a waiting task", b.get(path+"?task=NO_PARKED").page(t).mainText(), "Check No parked entries in the period", "Waits for AP_CUTOFF",
		"This task waits for the tasks listed as still open. Finish them first.")
	act := func(verb, task string, fields url.Values) response {
		t.Helper()
		rec.take()
		r := closingForm(b, path+"?task="+task, path+"/"+verb, fields)
		inventoried(t, "POST /closing/{id}/"+verb, rec.take())
		return r
	}
	closingDone(t, b, "a task completed", act("complete", "AP_CUTOFF", url.Values{"comment": {"All of March's invoices are in."}}), "The task is done.")
	holds(t, "the done task", b.get(path+"?task=AP_CUTOFF").page(t).mainText(), "Done by approver1", "Note All of March's invoices are in.", "Reopen the task")
	closingRefused(t, "a reopening without a reason", act("reopen", "AP_CUTOFF", nil), http.StatusUnprocessableEntity, "Enter the reason.")
	closingDone(t, b, "a task reopened", act("reopen", "AP_CUTOFF", url.Values{"comment": {"One more invoice arrived."}}), "The task is open again.")
	closingRefused(t, "a sign-off with a task open", act("sign-off", "AP_CUTOFF", nil), http.StatusConflict, "That was not done",
		"Manual tasks are still open. Complete them before signing off.")
	closingDone(t, b, "the task completed again", act("complete", "AP_CUTOFF", nil), "The task is done.")

	failed := closingDone(t, b, "a check that fails", act("check", "NO_PARKED", nil), "The task stays open. What the check found is shown with the task.")
	holds(t, "the failed check", failed.mainText(), "The check did not pass 1 parked entry dated 2026-03-01 to 2026-03-31 is parked or pending approval", "Run by approver1", "Found 1",
		"Accrual proposal", "Parked")
	if !strings.Contains(failed.raw, `href="`+parkedPath(d.parked)+`"`) {
		t.Errorf("the failed check: got no link to the parked entry in %s", failed.mainText())
	}
	closingRefused(t, "a sign-off with a check failing", act("sign-off", "NO_PARKED", nil), http.StatusConflict, "A check does not pass, so the close is not signed off")
	rejectAccrualIn(t, b, d)
	closingRefused(t, "a sign-off with a period open", act("sign-off", "NO_PARKED", url.Values{"comment": {"March closed"}}), http.StatusConflict,
		"A covered ledger's period is still open.", "March closed")
	closePeriods(t, d)
	closingDone(t, b, "a check that passes", act("check", "NO_PARKED", nil), "The check passed: its task is done.")
	signed := closingDone(t, b, "the sign-off", act("sign-off", "NO_PARKED", url.Values{"comment": {"March closed"}}), "The close is signed off.")
	holds(t, "the signed-off close", signed.mainText(), "Close of period 3 of 2026 Signed off", "approver1", "March closed", "Locked the period in 0L, 2L",
		"0L Leading ledger Leading Locked")
	locked := b.get(path + "?task=AP_CUTOFF").page(t)
	holds(t, "a task of the signed-off close", locked.mainText(), "The close is signed off and its periods are locked: its tasks no longer change.")
	if strings.Contains(locked.raw, `action="`+path+`/`) {
		t.Error("the signed-off close: got a decision's form, want none")
	}
	holds(t, "the list after the sign-off", b.get("/closing?status=signed_off").page(t).mainText(), "Signed off 2 of 2 done approver1")
}

// rejectAccrualIn rejects the stack's accrual proposal on its page.
func rejectAccrualIn(t *testing.T, b *browser, d *closingData) response {
	t.Helper()
	path := accrualPath(d.accrual)
	r := closingForm(b, path, path+"/reject", url.Values{"comment": {"The invoice arrived on 2 April."}})
	closingDone(t, b, "the rejection", r, "The proposal is rejected: its parked entry is cancelled.")
	return r
}

// TestCloseTaskForms: a decision sent without a task the close could
// have, to a close that is none, or at a version the close has left, is
// refused; the last is rendered again fresh.
func TestCloseTaskForms(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	path := closePath(d.march)
	form := formValues(b.get(path).page(t).form(path + "/complete"))
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("task", "no such task")
	status(t, "a task that is no code", b.do(http.MethodPost, path+"/complete", bad), http.StatusBadRequest)
	status(t, "a close that is no id", b.do(http.MethodPost, "/closing/x/complete", form), http.StatusNotFound)
	status(t, "a form without its key", b.do(http.MethodPost, path+"/complete", url.Values{"csrf_token": form["csrf_token"]}), http.StatusBadRequest)
	status(t, "the first send", b.do(http.MethodPost, path+"/complete", form), http.StatusSeeOther)
	form.Set("idempotency_key", uuid.NewString())
	stale := b.do(http.MethodPost, path+"/reopen", url.Values{"csrf_token": form["csrf_token"], "if_match": form["if_match"], "idempotency_key": {uuid.NewString()},
		"task": {"AP_CUTOFF"}, "comment": {"Again"}})
	closingRefused(t, "a decision at an old version", stale, http.StatusPreconditionFailed, "That was not done",
		"It changed since you opened the page. The page shows it as it is now; look again, then decide.", "Again")
	gone := b.do(http.MethodPost, closePath(uuid.New())+"/complete", form)
	status(t, "a close that does not exist", gone, http.StatusNotFound)
}

// TestCloseVariances: a close's variance report shows the API's rows,
// figures and totals against the previous period, filtered to the rows
// needing a comment or unexplained; a basis the company does not compare
// against and filters that cannot be read are said.
func TestCloseVariances(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	path := variancesPath(d.march)
	p := b.get(path).page(t)
	inventoried(t, "GET /closing/{id}/variances", rec.take())
	holds(t, "the report", p.mainText(), "Ledger 0L Leading ledger Compared with Period 2 of 2026 Comment needed from 100.00 EUR and 10%",
		"520000 Office Supplies 100.00 EUR 0.00 EUR 100.00 EUR – Needs a comment", "Whole report 100.00 EUR 0.00 EUR 100.00 EUR")
	for _, rows := range []string{"requires_comment", "unexplained"} {
		holds(t, "the rows "+rows, b.get(path+"?basis=prior_period&rows="+rows).page(t).mainText(), "520000 Office Supplies")
	}
	closingRefused(t, "a basis the company does not compare against", b.get(path+"?basis=plan"), http.StatusUnprocessableEntity, "The variances cannot be shown",
		"The company does not compare against this basis. Choose another.")
	for _, query := range []string{"basis=Plan!", "rows=some"} {
		closingRefused(t, "the report with "+query, b.get(path+"?"+query), http.StatusBadRequest, "A filter in the address is not valid.")
	}
	status(t, "the variances of a close that is no id", b.get("/closing/x/variances"), http.StatusNotFound)
	status(t, "the variances of a close that does not exist", b.get(variancesPath(uuid.New())), http.StatusNotFound)
}

// TestAccrualProposalsPages: the proposals' list shows the close's
// proposals with the API's totals; a proposal's page says how it is
// accepted (its parked entry is posted, on that entry's page), links the
// entry, its close and its evidence, and rejects it with a reason; a
// rejected proposal offers no rejection and a second one is refused.
func TestAccrualProposalsPages(t *testing.T) {
	s, d := closingStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	l := b.get("/accruals?close_id=" + d.march.String() + "&legal_entity_id=" + d.f.DE.String()).page(t)
	inventoried(t, "GET /accruals", rec.take())
	holds(t, "the list", l.mainText(), "Open its period close", "Proposed 1 100.00 EUR – 0",
		"Courier of March Acme GmbH Period 3 of 2026 520000 Office Supplies BP90000001 100.00 EUR Proposed agent")
	holds(t, "the rejected proposals", b.get("/accruals?status=rejected").page(t).mainText(), "No accrual proposal matches these filters.")
	for _, query := range []string{"close_id=x", "legal_entity_id=x"} {
		closingRefused(t, "the list with "+query, b.get("/accruals?"+query), http.StatusBadRequest, "A filter in the address is not valid.")
	}

	path := accrualPath(d.accrual)
	rec.take()
	p := b.get(path).page(t)
	inventoried(t, "GET /accruals/{id}", rec.take())
	holds(t, "the proposal", p.mainText(), "Accrual proposal Proposed", "Amount proposed 100.00 EUR Posting date 2026-03-31",
		"Expense account 520000 Office Supplies Accrual account 219500 Accrued liabilities", "Supplier invoice",
		"To accept the accrual, a person posts the parked entry, within their approval limit, and may change it first.")
	for _, href := range []string{parkedPath(d.parked), closePath(d.march), invoicePath(d.invoice)} {
		if !strings.Contains(p.raw, `href="`+href+`"`) {
			t.Errorf("the proposal: got no link to %s", href)
		}
	}
	closingRefused(t, "a rejection without a reason", closingForm(b, path, path+"/reject", nil), http.StatusUnprocessableEntity, "Enter the reason.")
	old := formValues(p.form(path + "/reject"))
	rec.take()
	rejectAccrualIn(t, b, d)
	inventoried(t, "POST /accruals/{id}/reject", rec.take())
	after := b.get(path).page(t)
	holds(t, "the rejected proposal", after.mainText(), "Accrual proposal Rejected", "Rejected: its parked entry is cancelled and nothing was posted.",
		"approver1", "The invoice arrived on 2 April.")
	if strings.Contains(after.raw, `action="`+path+`/reject"`) {
		t.Error("the rejected proposal: got its rejection's form, want none")
	}
	old.Set("comment", "Twice")
	old.Set("idempotency_key", uuid.NewString())
	again := b.do(http.MethodPost, path+"/reject", old)
	inventoried(t, "POST /accruals/{id}/reject", rec.take())
	closingRefused(t, "a second rejection", again, http.StatusPreconditionFailed, "The proposal was not rejected", "It changed since you opened the page.")
	status(t, "a rejection without its key", b.do(http.MethodPost, path+"/reject", url.Values{"csrf_token": old["csrf_token"]}), http.StatusBadRequest)
	for what, r := range map[string]response{"a proposal that is no id": b.get("/accruals/x"), "a proposal that does not exist": b.get(accrualPath(uuid.New())),
		"a rejection of one that is no id": b.do(http.MethodPost, "/accruals/x/reject", old), "a close that is no id": b.get("/closing/x"),
		"a close that does not exist": b.get(closePath(uuid.New()))} {
		status(t, what, r, http.StatusNotFound)
	}
}

// TestClosingPermissions: a person who may only read closes sees the
// pages without a decision and is told which permission each needs; one
// who may read nothing is refused each page, on a page that says so.
func TestClosingPermissions(t *testing.T) {
	s, d := closingStack(t)
	v := s.as(d.viewer)
	if got := v.get("/closing").page(t); len(got.all("form", "erp-action-form")) != 0 || strings.Contains(got.mainText(), "Start a close") {
		t.Errorf("the list for a reader: got the start form in %s", got.mainText())
	}
	c := v.get(closePath(d.march)).page(t)
	holds(t, "the close for a reader", c.mainText(), "You may read this close; changing its tasks needs the permission to manage closes.",
		"Signing off needs the permission to sign off closes; another person signs this close off.", "0L Leading ledger")
	if strings.Contains(c.raw, `href="/close/periods/`) || strings.Contains(c.raw, "<form") && strings.Contains(c.raw, "/complete") {
		t.Error("the close for a reader: got a period's link or a decision, want neither")
	}
	a := v.get(accrualPath(d.accrual)).page(t)
	holds(t, "the proposal for a reader", a.mainText(), "You may read this proposal; rejecting it needs the permission to decide accrual proposals.")
	if strings.Contains(a.raw, `href="`+invoicePath(d.invoice)+`"`) || strings.Contains(a.raw, "/reject") {
		t.Error("the proposal for a reader: got the invoice's link or the rejection, want neither")
	}
	o := s.as(d.outsider)
	for path, title := range map[string]string{"/closing": "The closes cannot be shown", "/closing/tasks": "The tasks cannot be shown",
		closePath(d.march): "The close cannot be shown", variancesPath(d.march): "The close cannot be shown", "/accruals": "The accrual proposals cannot be shown",
		accrualPath(d.accrual): "The accrual proposal cannot be shown"} {
		closingRefused(t, path+" for an outsider", o.get(path), http.StatusForbidden, title, "You do not have the permission this needs.")
	}
}
