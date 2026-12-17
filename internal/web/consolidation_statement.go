package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A statement's page reads the run, for the header its pages share, and
// the statement (getConsolidatedStatement): with getCurrentPrincipal
// three calls (ADR-0052 §10: six). The group's balance sheet and profit
// and loss are shown as the API returns them: each account's three
// figures and the totals of the whole statement. The workspace computes
// none of them, changes no sign and rounds nothing; a total the API does
// not give is not shown.

// consolHasStatements reports whether a run in the status has statements
// to read: getConsolidatedStatement reads a computed, final or superseded
// run's and refuses any other's (409 consolidation.run_not_computed).
func consolHasStatements(status string) bool {
	return status == "computed" || status == "final" || status == "superseded"
}

// consolidationStatement is a consolidated statement of a run; for a run
// with none yet, a page that says so.
func (s *Server) consolidationStatement(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	statement := r.PathValue("statement")
	if err != nil || (statement != ui.BalanceSheet && statement != ui.ProfitAndLoss) {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	run, _, ok := s.readConsolidationRun(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	sp := ui.ConsolStatementPage{Header: consolHeader(run, statement), Statement: statement, Currency: run.GroupCurrency}
	if !sp.Header.Statements {
		// Queued, running, failed or discarded: no statement yet, which is
		// the run's state and no error (the crawl's findings: a 409).
		sp.NotYet = true
		s.render(w, r, http.StatusOK, ui.ConsolidationStatement(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), sp))
		return
	}
	params := gen.GetConsolidatedStatementParams{ID: id, Statement: statement, PageSize: gen.NewOptInt32(consolStatementSize)}
	setString(&params.PageToken, q.Get("page"))
	status := http.StatusOK
	res, err := s.API.GetConsolidatedStatement(r.Context(), params)
	if got, ok := res.(*gen.ConsolidatedStatement); ok {
		fillStatement(&sp, *got, q)
	} else {
		prob, show := s.refusal(w, r, p, "getConsolidatedStatement", res, err)
		if !show {
			return
		}
		sp.Refusal, status = explainIn(i18n.ConsolProblems, i18n.ConsolStmtRefusedTitle, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.ConsolidationStatement(s.page(i18n.ConsolRunTitle, ui.ConsolidationPath, p, m), sp))
}

// consolFiguresOf are a line's three figures as the API gives them.
func consolFiguresOf(f gen.ConsolidatedFigures) ui.ConsolFigures {
	return ui.ConsolFigures{Reported: moneyOf(f.Reported), Eliminations: moneyOf(f.Eliminations), Consolidated: moneyOf(f.Consolidated)}
}

// optionalFigures are a total the API gives, nil for one it does not.
func optionalFigures(f gen.OptConsolidatedFigures) *ui.ConsolFigures {
	if v, ok := f.Get(); ok {
		out := consolFiguresOf(v)
		return &out
	}
	return nil
}

// fillStatement puts the API's statement on the page: its accounts, each
// leading to the run's translated balances on it, its totals, and the
// profit and loss's translation reserve.
func fillStatement(sp *ui.ConsolStatementPage, st gen.ConsolidatedStatement, q url.Values) {
	run := ui.ConsolRunPath(sp.Header.ID)
	sp.Currency = st.GroupCurrency
	for _, row := range st.Items {
		sp.Accounts = append(sp.Accounts, ui.ConsolAccountLine{Account: ui.ConsolAccount{Number: row.Number, Name: row.Name}, Type: row.Type,
			Role:     labelOf(accountRoles, row.Role.Or("")),
			Balances: run + "?" + url.Values{ui.TabParam: {ui.ConsolBalances}, ui.FieldGroupAccount: {row.Number}}.Encode(),
			Figures:  ui.ConsolFigures{Reported: moneyOf(row.Reported), Eliminations: moneyOf(row.Eliminations), Consolidated: moneyOf(row.Consolidated)}})
	}
	t := st.Totals
	sp.Totals = ui.ConsolTotals{Assets: optionalFigures(t.Assets), Liabilities: optionalFigures(t.Liabilities), Equity: optionalFigures(t.Equity),
		Revenue: optionalFigures(t.Revenue), Expenses: optionalFigures(t.Expenses), Profit: consolFiguresOf(t.Profit),
		NonControlling: optionalFigures(t.NonControllingInterests), Owners: optionalFigures(t.OwnersOfTheParent),
		OtherComprehensive: optionalFigures(t.OtherComprehensiveIncome), RevaluationTranslation: optionalFigures(t.RevaluationTranslation),
		NetInvestment: optionalFigures(t.NetInvestment), TotalComprehensive: optionalFigures(t.TotalComprehensiveIncome),
		ComprehensiveNonControlling: optionalFigures(t.ComprehensiveIncomeNonControllingInterests),
		ComprehensiveOwners:         optionalFigures(t.ComprehensiveIncomeOwnersOfTheParent)}
	for _, c := range st.TranslationReserve {
		sp.Reserve = append(sp.Reserve, ui.ConsolReserve{Code: c.CompanyCode, Name: c.CompanyName, Role: labelOf(consolRoles, c.Role),
			Ownership: c.OwnershipPercent.Or(""), Opening: moneyOf(c.Opening), Difference: moneyOf(c.Difference), Closing: moneyOf(c.Closing),
			Revaluation: moneyOf(c.RevaluationTranslation), NetInvestment: moneyOf(c.NetInvestment),
			NonControlling: moneyOf(c.NonControllingInterests), Owners: moneyOf(c.OwnersOfTheParent)})
	}
	if opening, ok := st.OpeningRunID.Get(); ok {
		sp.OpeningRun = consolRunPath(opening)
	}
	next := st.NextPageToken.Or("")
	sp.Paged = next != "" || q.Get("page") != ""
	if next != "" {
		sp.More = ui.ConsolStatementPath(sp.Header.ID, sp.Statement) + "?" + url.Values{"page": {next}}.Encode()
	}
}
