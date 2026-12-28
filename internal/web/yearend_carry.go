package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The balance carry-forwards (ADR-0060 §5, §7): the runs' list with the
// run of a company's fiscal year, which makes one run per ledger at once
// (runBalanceCarryForward answers with them, so there is no progress to
// poll), and a run's page with its totals and its rows, the next year's
// opening balances. The totals are the API's of the whole run: the
// workspace sums nothing (ADR-0052 §2).

// A run's page shows carryBalancePageSize rows; with getCurrentPrincipal
// and the run it makes three calls (ADR-0052 §10).
const carryBalancePageSize = 50

// The run statuses, bases, row kinds and account types the catalog
// names, and the list's tabs (every status first).
var (
	carryStatuses = map[string]i18n.Key{"current": i18n.YearEndCarryCurrent, "superseded": i18n.YearEndCarrySuperseded}
	carryTabs     = []string{"", "current", "superseded"}
	carryBases    = map[string]i18n.Key{"chained": i18n.YearEndCarryBasisChained, "all_years": i18n.YearEndCarryBasisAllYears}
	carryKinds    = map[string]i18n.Key{"balance": i18n.YearEndCarryKindBalance, "result": i18n.YearEndCarryKindResult}
	carryTypes    = map[string]i18n.Key{"asset": i18n.YearEndTypeAsset, "liability": i18n.YearEndTypeLiability, "equity": i18n.YearEndTypeEquity}
)

// carryPath is a carry-forward run's page.
func carryPath(id uuid.UUID) string { return ui.CarryForwardsPath + "/" + id.String() }

// carryForwards is the carry-forward runs' list.
func (s *Server) carryForwards(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCarryForwards(w, r, p, m, http.StatusOK, yearEndTyped{fresh: true})
}

// showCarryForwards renders the list as the query asks, with the run's
// form holding what was sent, and its refusal.
func (s *Server) showCarryForwards(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t yearEndTyped) {
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	yq := yearEndQueryOf(q, companies)
	yq.filters.Years = s.fiscalYears(r.Context(), m, q.Get(ui.FieldCompany), yq.filters.Companies)
	l := ui.CarryList{Tabs: yearEndTabs(ui.CarryForwardsFor, q, carryTabs, carryStatuses), Filters: yq.filters, RunRefusal: t.refusal}
	if q.Get("done") == "run" {
		l.DoneNotice = i18n.YearEndCarryDone
	}
	// The run shows balances, so it needs that permission besides its own
	// (x-also-permissions).
	if m.may(permCarryRun) && m.may(permReadEntries) && len(companies) > 0 {
		l.Run = s.yearEndStart(r.Context(), p, m, companies, q, t)
	}
	got, ok := s.yearEndRead(w, r, p, m, yq, status, "listBalanceCarryForwards", i18n.YearEndCarryRefusedTitle, func() (any, bool, error) {
		res, err := s.API.ListBalanceCarryForwards(r.Context(), gen.ListBalanceCarryForwardsParams{LegalEntityID: yq.company, FiscalYear: yq.year,
			Status: yq.status, PageSize: gen.NewOptInt32(yearEndPageSize), PageToken: yq.page, OrderBy: gen.NewOptString("created_at desc")})
		page, ok := res.(*gen.BalanceCarryForwardPage)
		if ok {
			l.Rows, l.More = carryRows(page.Items), nextList(ui.CarryForwardsFor, yearEndKept(q), page.NextPageToken)
		}
		return res, ok, err
	})
	if !ok {
		return
	}
	l.Invalid, l.Refusal = got.invalid, got.refusal
	s.render(w, r, got.status, ui.CarryForwards(s.page(i18n.YearEndCarryTitle, ui.YearEndPath, p, m), l))
}

// carryRows are a page of runs, each as the API names and totals it.
func carryRows(items []gen.BalanceCarryForward) []ui.CarryRow {
	out := make([]ui.CarryRow, 0, len(items))
	for _, run := range items {
		out = append(out, ui.CarryRow{Path: carryPath(run.ID), CompanyCode: run.CompanyCode, Company: run.CompanyName,
			Ledger: run.LedgerCode + " " + run.LedgerName, From: run.FromFiscalYear, To: run.ToFiscalYear, Status: labelOf(carryStatuses, run.Status),
			Stale: run.Stale, Basis: labelOf(carryBases, run.Basis), Result: moneyOf(run.ResultLc), Rows: run.RowCount, RunBy: run.CreatedByName,
			RunAt: run.CreatedAt})
	}
	return out
}

// runCarryForward carries a company's fiscal year forward in every ledger
// it keeps (runBalanceCarryForward, people only): done, the list shows
// the year's runs; refused, it says why and keeps what was sent.
func (s *Server) runCarryForward(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.CarryForwardsPath, i18n.YearEndCarryBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := yearEndSent(r)
	company, year := t.check()
	if t.companyErr != "" || t.yearErr != "" {
		s.showCarryForwards(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.RunBalanceCarryForward(r.Context(), &gen.BalanceCarryForwardRequest{LegalEntityID: company, FiscalYear: year},
		gen.RunBalanceCarryForwardParams{IdempotencyKey: key})
	if _, ok := res.(*gen.BalanceCarryForwardRunsHeaders); ok {
		http.Redirect(w, r, ui.CarryForwardsFor(url.Values{ui.FieldCompany: {company.String()}, ui.FieldYear: {yearEndYear(year)}, "done": {"run"}}),
			http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "runBalanceCarryForward", res, err); show {
		t.refusal = explainIn(i18n.YearEndProblems, i18n.YearEndCarryRunRefusedTitle, prob, m)
		t.refusal.ID = "carry-run-refusal"
		s.showCarryForwards(w, r, p, m, int(prob.Status), t)
	}
}

// carryForward is a carry-forward run's page: the run, and a page of its
// rows; a refusal to list the rows is shown in their place.
func (s *Server) carryForward(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetBalanceCarryForward(r.Context(), gen.GetBalanceCarryForwardParams{ID: id})
	got, ok := res.(*gen.BalanceCarryForwardHeaders)
	if !ok {
		s.yearEndRefused(w, r, p, m, "getBalanceCarryForward", res, err, i18n.YearEndCarryOneRefusedTitle, ui.CarryForwardsPath, i18n.YearEndCarryBack)
		return
	}
	cp := carryPage(got.Response, m)
	params := gen.ListBalanceCarryForwardBalancesParams{ID: id, PageSize: gen.NewOptInt32(carryBalancePageSize)}
	if v := r.URL.Query().Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	rows, err := s.API.ListBalanceCarryForwardBalances(r.Context(), params)
	if page, ok := rows.(*gen.CarryForwardBalancePage); ok {
		cp.Balances = carryBalances(page.Items)
		if next := page.NextPageToken.Or(""); next != "" {
			cp.BalancesMore = carryPath(id) + "?" + url.Values{"page": {next}}.Encode()
		}
	} else {
		prob, show := s.refusal(w, r, p, "listBalanceCarryForwardBalances", rows, err)
		if !show {
			return
		}
		cp.BalancesError = explainIn(i18n.YearEndProblems, i18n.YearEndCarryOneRefusedTitle, prob, m)
	}
	s.render(w, r, http.StatusOK, ui.CarryForward(s.page(i18n.YearEndCarryOneTitle, ui.YearEndPath, p, m), cp))
}

// carryPage is a run's summary and totals as the API gives them.
func carryPage(run gen.BalanceCarryForward, m me) ui.CarryPage {
	cp := ui.CarryPage{CompanyCode: run.CompanyCode, Company: run.CompanyName, Ledger: run.LedgerCode + " " + run.LedgerName,
		From: run.FromFiscalYear, To: run.ToFiscalYear, Status: labelOf(carryStatuses, run.Status), Stale: run.Stale, Basis: labelOf(carryBases, run.Basis),
		Retained: run.RetainedEarningsAccount.Number + " " + run.RetainedEarningsAccount.Name, Rows: run.RowCount, RunBy: run.CreatedByName,
		RunAt: run.CreatedAt, ResultLC: moneyOf(run.ResultLc), ResultGC: moneyOf(run.ResultGc), DebitLC: moneyOf(run.DebitLc),
		CreditLC: moneyOf(run.CreditLc), DebitGC: moneyOf(run.DebitGc), CreditGC: moneyOf(run.CreditGc), Audit: auditLink(m, run.ID),
		Back: ui.CarryForwardsFor(url.Values{ui.FieldCompany: {run.LegalEntityID.String()}, ui.FieldYear: {yearEndYear(run.FromFiscalYear)}})}
	if from, ok := run.ChainedFromID.Get(); ok {
		cp.ChainedFrom = carryPath(from)
	}
	if by, ok := run.SupersededByID.Get(); ok {
		cp.SupersededBy = carryPath(by)
	}
	if at, ok := run.SupersededAt.Get(); ok {
		cp.SupersededAt = &at
	}
	for _, o := range run.OpenedSince {
		cp.Opened = append(cp.Opened, ui.CarryOpened{Ledger: o.LedgerCode, Year: o.FiscalYear, Period: o.Period})
	}
	for _, t := range run.Totals {
		cp.Totals = append(cp.Totals, ui.CarryTotal{Currency: t.Currency, Result: moneyOf(t.Result), Debit: moneyOf(t.Debit), Credit: moneyOf(t.Credit),
			ResultLC: moneyOf(t.ResultLc), DebitLC: moneyOf(t.DebitLc), CreditLC: moneyOf(t.CreditLc)})
	}
	return cp
}

// carryBalances are a page of a run's rows.
func carryBalances(items []gen.CarryForwardBalance) []ui.CarryBalance {
	out := make([]ui.CarryBalance, 0, len(items))
	for _, b := range items {
		out = append(out, ui.CarryBalance{Number: b.Account.Number, Name: b.Account.Name, Type: labelOf(carryTypes, b.Account.Type),
			Kind: labelOf(carryKinds, b.Kind), Amount: moneyOf(b.Amount), AmountLC: moneyOf(b.AmountLc), AmountGC: moneyOf(b.AmountGc)})
	}
	return out
}
