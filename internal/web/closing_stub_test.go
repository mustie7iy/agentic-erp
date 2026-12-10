package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// answerOf answers 200 with a generated schema's JSON.
func answerOf(t *testing.T, v json.Marshaler) http.HandlerFunc {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return answer(200, string(b))
}

// eur is an amount in EUR.
func eur(amount string) gen.Money { return gen.Money{Amount: amount, Currency: "EUR"} }

// closingStub is a close, its variances and an accrual proposal in states
// the real API reaches only from much more of the product (a
// revaluation, variance comments, settlements, a posted and reversed
// accrual), answered by a stub; down names the one call that answers
// 503, "" for none.
type closingStub struct {
	st             *stubbed
	down           atomic.Value
	close, accrual uuid.UUID
	run            uuid.UUID
}

// checkTask is a check task with the result.
func checkTask(id uuid.UUID, code, check, status string, res gen.CloseCheckResult) gen.CloseTask {
	res.Check, res.CheckedAt, res.CheckedByName = check, time.Date(2026, 4, 2, 9, 30, 0, 0, time.UTC), "Carla"
	return gen.CloseTask{CloseID: id, Seq: 1, Code: code, Name: "Task " + code, Kind: "check", Check: gen.NewOptString(check), Status: status,
		DueOn: time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC), CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 3, CheckResult: gen.NewOptCloseCheckResult(res)}
}

// stubbedClose is a close in a status the workspace does not know, each
// of its check tasks with a result of another kind, and a task of a kind
// and one of a status it does not know.
func stubbedClose(id, run uuid.UUID) gen.PeriodClose {
	day := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	other := gen.CloseTask{CloseID: id, Seq: 7, Code: "REVIEW", Name: "Task REVIEW", Kind: "review", Status: "open", DueOn: day}
	skipped := gen.CloseTask{CloseID: id, Seq: 8, Code: "SKIPPED", Name: "Task SKIPPED", Kind: "manual", Status: "skipped", DueOn: day}
	return gen.PeriodClose{ID: id, Version: 7, CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 3, PeriodEnd: day, ReadDate: day, TimeZone: "Europe/Berlin",
		Status: "frozen", TasksTotal: 8, TasksDone: 1, TasksOpen: 7,
		Ledgers: []gen.CloseLedger{{LedgerCode: "0L", LedgerName: "Leading ledger", IsLeading: true, PeriodStatus: "frozen"}},
		Tasks: []gen.CloseTask{
			checkTask(id, "REVALUED", "revaluation_posted", "done", gen.CloseCheckResult{Passed: true, Summary: "Revalued in one of two ledgers.",
				LedgerPeriodsCount: gen.NewOptInt32(2), Warnings: []gen.CloseCheckWarning{{Code: "closing.no_rate", Message: "No rate for USD."}},
				Ledgers: []gen.CloseCheckLedger{{LedgerCode: "0L", LedgerName: "Leading ledger", Posted: true, RevaluationRunID: gen.NewOptUUID(run)},
					{LedgerCode: "2L", LedgerName: "Local ledger"}}}),
			checkTask(id, "EXPLAINED", "variances_explained", "open", gen.CloseCheckResult{Summary: "2 rows unexplained.", UnexplainedRowsCount: gen.NewOptInt32(2),
				UnexplainedRows: []gen.CloseCheckVariance{{Basis: "prior_year", AccountNumber: "520000", AccountName: "Office supplies", Variance: eur("250.00")},
					{Basis: "plan", AccountNumber: "530000", AccountName: "Travel", Variance: eur("-75.00"), StaleComment: true}}}),
			checkTask(id, "ACCRUALS", "accruals_decided", "open", gen.CloseCheckResult{Summary: "1 proposal undecided.", AccrualsCount: gen.NewOptInt32(1),
				Accruals: []gen.CloseCheckAccrual{{ID: run, AccountNumber: "540000", AccountName: "Courier", Amount: eur("100.00"), Status: "proposed"}}}),
			checkTask(id, "SETTLED", "internal_orders_settled", "open", gen.CloseCheckResult{Summary: "1 order unsettled.", InternalOrdersCount: gen.NewOptInt32(1),
				InternalOrders: []gen.CloseCheckInternalOrder{{InternalOrderCode: "IO-7", InternalOrderName: "Trade fair", Unsettled: eur("900.00")}}}),
			checkTask(id, "PARKED", "no_parked_entries", "open", gen.CloseCheckResult{Summary: "2 parked entries.", ParkedEntriesCount: gen.NewOptInt32(2),
				ParkedEntries: []gen.CloseCheckParkedEntry{{ID: run, DocumentType: "SA", Status: "pending_approval"},
					{ID: run, DocumentType: "KR", Status: "parked", Reference: gen.NewOptString("RENT-03")}}}),
			checkTask(id, "CARRIED", "balances_carried", "done", gen.CloseCheckResult{Passed: true, Summary: "Carried forward."}),
			other, skipped},
	}
}

// stubbedAccrual is a proposal posted with another amount and then
// reversed, resting on a journal entry and a purchase order.
func stubbedAccrual(id, closeID, entry uuid.UUID) gen.AccrualProposal {
	return gen.AccrualProposal{ID: id, Version: 3, CloseID: closeID, CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 3, AgentName: "Close agent",
		AccountNumber: "540000", AccountName: "Courier", AccrualAccountNumber: "219500", AccrualAccountName: "Accrued liabilities", Amount: eur("100.00"),
		PostingDate: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), Description: "Courier of March", Reason: "Not invoiced yet.", Status: "reversed",
		ParkedEntryID: entry, JournalEntryID: gen.NewOptUUID(entry), JournalEntryNumber: gen.NewOptString("100000007"), Modified: true,
		PostedAmount: gen.NewOptMoney(eur("90.00")), ReversalEntryID: gen.NewOptUUID(entry), ReversalEntryNumber: gen.NewOptString("100000009"),
		Evidence: []gen.AccrualEvidence{{Kind: "journal_entry", DocumentID: entry, DocumentNumber: "100000001"},
			{Kind: "purchase_order", DocumentID: entry, DocumentNumber: "4500000001", SupplierNumber: gen.NewOptString("BP1"), SupplierName: gen.NewOptString("Tyrell")}}}
}

// newClosingStub is the stub behind a signed-in browser, and its CSRF
// token; every list has a next page.
func newClosingStub(t *testing.T) (*closingStub, *browser, string) {
	t.Helper()
	cs := &closingStub{close: uuid.New(), accrual: uuid.New(), run: uuid.New()}
	cs.down.Store("")
	pc := stubbedClose(cs.close, cs.run)
	a := stubbedAccrual(cs.accrual, cs.close, cs.run)
	item := gen.PeriodCloseItem{ID: cs.close, CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 3, PeriodEnd: pc.PeriodEnd, Status: "frozen", TasksTotal: 8}
	next := gen.NewOptString("n2")
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadCloses, permManageCloses, permSignOffCloses, permDecideAccruals, permReadEntries)),
		"GET /v1/period-closes":  answerOf(t, &gen.PeriodClosePage{Items: []gen.PeriodCloseItem{item}, NextPageToken: next}),
		"GET /v1/period-closes/": answerOf(t, &pc),
		"GET /v1/period-closes/" + cs.close.String() + "/variances": answerOf(t, &gen.PeriodCloseVariancePage{LedgerCode: "0L", LedgerName: "Leading ledger",
			Basis: "plan", Currency: "EUR", ComparisonFiscalYear: 2026, ComparisonFiscalPeriod: 3, PlanCategoryCode: gen.NewOptString("PLAN0"),
			PlanCategoryName: gen.NewOptString("Budget"), ThresholdAmount: eur("100.00"), NextPageToken: next,
			Totals: gen.PeriodCloseVarianceTotals{Actual: eur("350.00"), Comparison: eur("100.00"), Variance: eur("250.00"), Rows: 1, RowsRequiringComment: 1, RowsExplained: 1},
			Items: []gen.PeriodCloseVariance{{AccountNumber: "520000", AccountName: "Office supplies", Actual: eur("350.00"), Comparison: eur("100.00"),
				Variance: eur("250.00"), VariancePercent: gen.NewOptDecimal("250.00"), RequiresComment: true, Explained: true, ProposedComments: 1,
				Comment: gen.NewOptVarianceRowComment(gen.VarianceRowComment{Text: "The new office was furnished.", AuthorKind: "agent", AuthorName: "Close agent",
					Actual: eur("350.00"), Comparison: eur("100.00")})}}}),
		"GET /v1/close-tasks":        answerOf(t, &gen.CloseTaskPage{Items: pc.Tasks[:1], NextPageToken: next}),
		"GET /v1/accrual-proposals":  answerOf(t, &gen.AccrualProposalPage{Items: []gen.AccrualProposal{a}, NextPageToken: next, Totals: []gen.AccrualProposalTotal{{Status: "reversed", Currency: "EUR", Count: 1, Amount: eur("100.00"), PostedAmount: gen.NewOptMoney(eur("90.00")), ModifiedCount: 1}}}),
		"GET /v1/accrual-proposals/": answerOf(t, &a),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	cs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		cs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if cs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, cs.st)
	return cs, b, token
}

// TestClosingStubbed: the cockpit's rarer answers: lists with a next
// page, asked for by the API's token; a close in a status the workspace
// does not know; each check's result with what it found, linked where the
// workspace has its page; a task of a kind or status the workspace does
// not know, offered no decision; a variance row with its accepted
// comment, by an agent; an accrual posted with another amount and
// reversed, with its entries linked.
func TestClosingStubbed(t *testing.T) {
	cs, b, _ := newClosingStub(t)
	path := closePath(cs.close)
	for name, tc := range map[string]struct {
		path  string
		wants []string
	}{
		"the closes":   {"/closing?page=n1", []string{"Period 3 of 2026 Acme GmbH 2026-03-31 frozen", `href="/closing?page=n2"`}},
		"the worklist": {"/closing/tasks?page=n1", []string{"Task REVALUED", `href="/closing/tasks?page=n2"`}},
		"the close":    {path, []string{"Close of period 3 of 2026 frozen", "Europe/Berlin", "0L Leading ledger Leading frozen", "Task REVIEW", "review"}},
		"a revaluation": {path + "?task=REVALUED", []string{"Revalued in one of two ledgers.", "No rate for USD.", "0L Leading ledger Posted", "2L Local ledger Not posted",
			`href="` + revaluationRunPath(cs.run) + `"`, "Run the check", "Reopen the task"}},
		"variances found": {path + "?task=EXPLAINED", []string{"520000 Office supplies Same period last year 250.00 EUR", "530000 Travel Comment out of date (75.00) EUR",
			`href="` + path + `/variances?basis=prior_year&amp;rows=unexplained"`}},
		"accruals found":   {path + "?task=ACCRUALS", []string{"540000 Courier Proposed 100.00 EUR", `href="` + accrualPath(cs.run) + `"`}},
		"orders found":     {path + "?task=SETTLED", []string{"IO-7 Trade fair", "900.00 EUR"}},
		"parked found":     {path + "?task=PARKED", []string{"SA Waiting for approval", "RENT-03 Parked", `href="` + parkedPath(cs.run) + `"`}},
		"a check unknown":  {path + "?task=CARRIED", []string{"balances_carried", "Carried forward."}},
		"a status unknown": {path + "?task=SKIPPED", []string{"Task SKIPPED", "skipped"}},
		"the variances": {path + "/variances?basis=plan&page=n1", []string{"Compared with Period 3 of 2026", "PLAN0 Budget", "250.00", "The new office was furnished.",
			"Close agent", `href="` + path + `/variances?basis=plan&amp;page=n2"`}},
		"the accruals": {"/accruals?page=n1", []string{"Courier of March", "Reversed 1 100.00 EUR 90.00 EUR 1", `href="/accruals?page=n2"`}},
		"the accrual": {accrualPath(cs.accrual), []string{"Accrual proposal Reversed", "Its journal entry was posted and then reversed in the ledger.", "90.00 EUR",
			"100000007", "100000009", `href="` + entryPath(cs.run) + `"`, "Purchase order", "BP1 Tyrell"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
		})
	}
	for _, task := range []string{"REVIEW", "SKIPPED"} {
		if p := b.get(path + "?task=" + task).page(t); strings.Contains(p.raw, `action="`+path+`/complete"`) || strings.Contains(p.raw, `action="`+path+`/reopen"`) {
			t.Errorf("task %s, of a kind or status the workspace does not know: got a decision offered, want none", task)
		}
	}
	if got := cs.st.queries[len(cs.st.queries)-1]; got == nil {
		t.Error("the stub recorded no query")
	}
}

// TestClosingUnavailable: an API that cannot answer makes each page of
// the cockpit unavailable, never half a page, and each decision too:
// who the person is, or the page's own read.
func TestClosingUnavailable(t *testing.T) {
	cs, b, token := newClosingStub(t)
	path, accrual := closePath(cs.close), accrualPath(cs.accrual)
	form := url.Values{"csrf_token": {token}, "if_match": {`"7"`}, "idempotency_key": {uuid.NewString()}, "task": {"REVIEW"}, "comment": {"A reason"},
		"legal_entity_id": {uuid.NewString()}, "fiscal_year": {"2026"}, "fiscal_period": {"3"}}
	const me, closes, one, variances, tasks, accruals, proposal = "GET /v1/me", "GET /v1/period-closes", "GET /v1/period-closes/", "/variances",
		"GET /v1/close-tasks", "GET /v1/accrual-proposals", "GET /v1/accrual-proposals/"
	for name, tc := range map[string]struct{ down, method, path string }{
		"the closes: who am I":        {me, http.MethodGet, "/closing"},
		"the closes":                  {closes, http.MethodGet, "/closing"},
		"a start: who am I":           {me, http.MethodPost, "/closing/start"},
		"the worklist: who am I":      {me, http.MethodGet, "/closing/tasks"},
		"the worklist":                {tasks, http.MethodGet, "/closing/tasks"},
		"a close: who am I":           {me, http.MethodGet, path},
		"a close":                     {one, http.MethodGet, path},
		"a decision: who am I":        {me, http.MethodPost, path + "/reopen"},
		"the variances: who am I":     {me, http.MethodGet, path + "/variances"},
		"the variances: their close":  {one, http.MethodGet, path + "/variances"},
		"the variances":               {one + cs.close.String() + variances, http.MethodGet, path + "/variances"},
		"the accruals: who am I":      {me, http.MethodGet, "/accruals"},
		"the accruals":                {accruals, http.MethodGet, "/accruals"},
		"an accrual: who am I":        {me, http.MethodGet, accrual},
		"an accrual":                  {proposal, http.MethodGet, accrual},
		"a rejection: who am I":       {me, http.MethodPost, accrual + "/reject"},
		"a start without its key":     {"", http.MethodPost, "/closing/start"},
		"a start the API cannot take": {"", http.MethodPost, "/closing/start"},
	} {
		t.Run(name, func(t *testing.T) {
			cs.down.Store(tc.down)
			defer cs.down.Store("")
			want := http.StatusServiceUnavailable
			var r response
			switch {
			case name == "a start without its key":
				r, want = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), http.StatusBadRequest
			case tc.method == http.MethodPost:
				r = b.do(tc.method, tc.path, form)
			default:
				r = b.get(tc.path)
			}
			status(t, name, r, want)
		})
	}
}
