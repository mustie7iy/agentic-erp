package web

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The allowance for expected credit losses on trade receivables (V020;
// IFRS 9 ¶5.5.15 and B5.5.35, the simplified approach with a provision
// matrix; ADR-0063 As built V020; lane scr147, PO 2026-12-22: a screen
// for every operation): the runs and the form that computes one, in this
// file with the routes and the inventory; a company's matrix, the form
// that sets it up or changes its rates and the rates its write-offs
// propose in creditlosses_matrix.go; a run's page with its report, its
// customers, its posting and its reversal in creditlosses_run.go. Every
// amount and rate is the API's decimal string; the workspace computes
// nothing.

// permECLWrite is the permission that sets up the matrix and
// computes, posts and reverses runs.
const permECLWrite = "receivables.credit_loss.write"

// creditLossPageSize is how many runs or customers a page shows.
const creditLossPageSize = 25

// The lane's reads.
var (
	opCreditLossMatrix = Operation{ID: "getCreditLossMatrix", HiddenBy: permReadReceivables}
	opCreditLossRuns   = []Operation{opMe, opCompanies, {ID: "listCreditLossRuns", HiddenBy: permReadReceivables}}
	opCreditLossPage   = []Operation{opMe, {ID: "getCreditLossRun", HiddenBy: permReadReceivables},
		{ID: "getCreditLossRunReport", HiddenBy: permReadReceivables}, {ID: "listCreditLossRunCustomers", HiddenBy: permReadReceivables}, opNames}
	opMatrixPage   = []Operation{opMe, opCompanies, opCreditLossMatrix}
	opRateProposal = Operation{ID: "getCreditLossRateProposal", HiddenBy: permReadReceivables}
	// The forms read the proposal themselves when their address asks for
	// it: the rates are never taken from the address.
	opMatrixEdit = []Operation{opMe, opCreditLossMatrix, opRateProposal}
)

// creditLossRoutes routes the screens; routes.go's laterScreenRoutes
// calls it.
func (s *Server) creditLossRoutes(route func(string, http.HandlerFunc)) {
	for path, page := range map[string]func(http.ResponseWriter, *http.Request, *person){ui.ECLRunsPath: s.creditLosses,
		ui.ECLRunsPath + "/{id}": s.creditLoss, ui.ECLMatrixPath: s.creditLossMatrix, ui.NewECLMatrix: s.newCreditLossMatrix,
		ui.EditECLMatrix: s.editCreditLossMatrix, ui.ECLProposalPath: s.creditLossProposal} {
		route("GET "+path, s.signedIn(page))
	}
	for path, send := range map[string]func(http.ResponseWriter, *http.Request, *person){ui.NewECLRunPath: s.computeCreditLoss,
		ui.ECLRunsPath + "/{id}/" + ui.ECLPost: s.postCreditLoss, ui.ECLRunsPath + "/{id}/" + ui.ECLReverse: s.reverseCreditLoss,
		ui.NewECLMatrix: s.createCreditLossMatrix, ui.EditECLMatrix: s.updateCreditLossMatrix} {
		route("POST "+path, s.signedIn(s.csrf(send)))
	}
}

// creditLossScreens are the operations each route calls, by its pattern;
// operations.go's Screens takes them in.
var creditLossScreens = map[string][]Operation{
	"GET /credit-losses": opCreditLossRuns,
	"POST /credit-losses/new": append([]Operation{{ID: "createCreditLossRun", HiddenBy: permECLWrite, HumanOnly: true}},
		opCreditLossRuns...),
	"GET /credit-losses/{id}": opCreditLossPage,
	"POST /credit-losses/{id}/post": append([]Operation{{ID: "postCreditLossRun", HiddenBy: permECLWrite, HumanOnly: true}},
		opCreditLossPage...),
	"POST /credit-losses/{id}/reverse": append([]Operation{{ID: "reverseCreditLossRun", HiddenBy: permECLWrite, HumanOnly: true}},
		opCreditLossPage...),
	"GET /credit-loss-matrix":       opMatrixPage,
	"GET /credit-loss-matrix/new":   {opMe, opRateProposal},
	"POST /credit-loss-matrix/new":  {{ID: "createCreditLossMatrix", HiddenBy: permECLWrite, HumanOnly: true}, opMe},
	"GET /credit-loss-matrix/edit":  opMatrixEdit,
	"POST /credit-loss-matrix/edit": {{ID: "updateCreditLossMatrix", HiddenBy: permECLWrite, HumanOnly: true}, opMe, opCreditLossMatrix},
	"GET /credit-loss-proposal":     {opMe, opCompanies, opRateProposal},
}

// The run statuses the catalog names and the notices of what was just
// done.
var (
	creditLossStatuses = map[string]i18n.Key{"computed": i18n.ECLStatusComputed, "posted": i18n.ECLStatusPosted,
		"superseded": i18n.ECLStatusSuperseded, "reversed": i18n.ECLStatusReversed}
	creditLossDone = map[string]i18n.Key{"computed": i18n.ECLDoneComputed, "posted": i18n.ECLDonePosted,
		"reversed": i18n.ECLDoneReversed}
)

// creditLosses is the runs' list as the address filters it.
func (s *Server) creditLosses(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCreditLosses(w, r, p, m, http.StatusOK, computeTyped{}, nil)
}

// showCreditLosses renders the list with status, the computation's form
// holding what was sent (for a person who may compute, where the
// companies could be listed) and the API's refusal of it.
func (s *Server) showCreditLosses(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t computeTyped, refused *ui.Refusal) {
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.CreditLossList{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), ComputeRefusal: refused}
	if m.may(permECLWrite) && companies != nil {
		l.Compute = &ui.CreditLossCompute{CSRF: p.CSRF, Key: keptOrNew(t.key), KeyDate: t.keyDate, Companies: companyOptions(companies, t.company),
			CompanyError: t.companyErr, KeyDateError: t.keyDateErr}
	}
	params := gen.ListCreditLossRunsParams{PageSize: gen.NewOptInt32(creditLossPageSize), PageToken: optText(q.Get(ui.FieldPage))}
	var valid bool
	if params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany)); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCreditLossRuns(ctx, params)
		if page, ok := res.(*gen.CreditLossRunPage); ok {
			l.Rows, l.More = creditLossRows(page.Items), nextList(ui.CreditLossesFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listCreditLossRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ReceivableProblems, i18n.ECLRefused, prob, m), max(status, int(prob.Status))
		}
	}
	s.render(w, r, status, ui.CreditLosses(s.page(i18n.ECLTitle, ui.ECLRunsPath, p, m), l))
}

// creditLossRows are a page of runs as the list shows them.
func creditLossRows(items []gen.CreditLossRun) []ui.CreditLossRow {
	out := make([]ui.CreditLossRow, 0, len(items))
	for _, run := range items {
		out = append(out, ui.CreditLossRow{Path: ui.CreditLossPath(run.ID.String()), Company: run.CompanyCode, KeyDate: run.KeyDate,
			Status: labelOf(creditLossStatuses, run.Status), Open: moneyOf(run.OpenAmount), Base: moneyOf(run.BaseAmount),
			Allowance: moneyOf(run.Allowance), Customers: run.CustomerCount, CreatedAt: run.CreatedAt})
	}
	return out
}

// computeCreditLoss computes the run asked for (computeRun).
func (s *Server) computeCreditLoss(w http.ResponseWriter, r *http.Request, p *person) {
	s.computeRun(w, r, p, runCompute{back: ui.ECLRunsPath, backText: i18n.ECLBack, companyNeeded: i18n.ECLCompanyNeeded,
		keyDateNeeded: i18n.ECLKeyDateNeeded, op: "createCreditLossRun", show: s.showCreditLosses, problems: i18n.ReceivableProblems,
		refused: i18n.ECLComputeRefused, keyDateCode: "receivables.key_date_out_of_range", keyDateRefused: i18n.ReceivableProblemKeyDate,
		create: s.createCreditLoss})
}

// createCreditLoss asks the API for the run: its page once computed.
func (s *Server) createCreditLoss(ctx context.Context, company uuid.UUID, day time.Time, key string) (page string, res any, err error) {
	res, err = s.API.CreateCreditLossRun(ctx, &gen.CreditLossRunCreate{LegalEntityID: company, KeyDate: day}, gen.CreateCreditLossRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CreditLossRunHeaders); ok {
		page = ui.CreditLossPath(got.Response.ID.String())
	}
	return page, res, err
}
