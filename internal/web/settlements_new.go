package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A new settlement run (ADR-0064 As built, settlement run, T60l): the
// company and the period are asked for first, in a GET form whose
// answer is the preview (previewInternalOrderSettlementRun, a POST used
// as a read: it posts nothing) of what a run would settle; the run is
// then started from the preview's own form, which sends what was
// previewed with its idempotency key (startInternalOrderSettlementRun,
// an Operation whose resource is the run). The run settles the orders'
// balances as they stand when it starts, which the preview says is a
// statement about its moment.

// settleRunBarred answers a person who may not start runs with no form,
// and says so; it reports whether it did. Nothing but the person is
// read.
func (s *Server) settleRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permSettlePost) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.SettleRunFormPage(s.page(i18n.SettleRunNew, ui.SettlementRunsPath, p, m), ui.SettleRunForm{Barred: true}))
	return true
}

// settleRunNew is the new run's form: the company, its fiscal year today
// and the period asked for; once asked (the period in the address), what
// the run would settle and the form that starts it.
func (s *Server) settleRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.settleRunBarred(w, r, p, m) {
		return
	}
	q := r.URL.Query()
	f := ui.SettleRunForm{Company: q.Get(ui.FieldCompany), Year: strings.TrimSpace(q.Get(ui.FieldYear)), Period: strings.TrimSpace(q.Get(ui.FieldPeriod))}
	s.showSettleRunForm(w, r, p, m, http.StatusOK, f, q.Has(ui.FieldPeriod), "")
}

// showSettleRunForm renders the new run's page with status: the
// companies (the only one chosen), the year of the chosen company today
// until one is typed and, asked, the preview of the company and period
// with the start's form under key ("" a fresh one). A company, year or
// period that is not one is said on its field and nothing is previewed.
func (s *Server) showSettleRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.SettleRunForm, asked bool, key string) {
	ctx := r.Context()
	companies := s.companies(ctx, m)
	f.Company = datedCompany(f.Company, companyOptions(companies, ""))
	f.Companies = companyOptions(companies, f.Company)
	if !asked {
		if f.Year == "" && f.Company != "" {
			f.Year = s.year(ctx, m, f.Company)
		}
		s.renderSettleRunForm(w, r, p, m, status, f)
		return
	}
	req, valid := settleRunRequest(&f)
	if !valid {
		if status == http.StatusOK {
			status = http.StatusUnprocessableEntity
		}
		s.renderSettleRunForm(w, r, p, m, status, f)
		return
	}
	if key == "" {
		key = uuid.NewString()
	}
	refused, ok := s.settlePreview(w, r, p, m, req, key, &f)
	if !ok {
		return
	}
	if refused != 0 && status == http.StatusOK {
		status = refused
	}
	s.renderSettleRunForm(w, r, p, m, status, f)
}

// renderSettleRunForm renders the new run's page.
func (s *Server) renderSettleRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.SettleRunForm) {
	f.Picks = s.periodPicks(r.Context(), m, f.Company, "", f.Companies)
	s.render(w, r, status, ui.SettleRunFormPage(s.page(i18n.SettleRunNew, ui.SettlementRunsPath, p, m), f))
}

// settleRunRequest is the run the form asks for, with what is wrong with
// its company, year and period said on f; valid when none is.
func settleRunRequest(f *ui.SettleRunForm) (gen.InternalOrderSettlementRunRequest, bool) {
	var req gen.InternalOrderSettlementRunRequest
	company, err := uuid.Parse(f.Company)
	if err != nil {
		f.CompanyError = i18n.SettleCompanyNeeded
	}
	req.LegalEntityID = company
	req.FiscalYear, req.FiscalPeriod, f.YearError, f.PeriodError = settlePeriodOf(f.Year, f.Period)
	return req, f.CompanyError == "" && f.YearError == "" && f.PeriodError == ""
}

// settlePreview reads what the run would settle into f (a page of its
// orders, the page the address names) with the start's form under key;
// the status of the API's refusal, said on the page, or 0. ok is false
// when the answer was written instead.
func (s *Server) settlePreview(w http.ResponseWriter, r *http.Request, p *person, m me, req gen.InternalOrderSettlementRunRequest, key string,
	f *ui.SettleRunForm) (int, bool) {
	q := r.URL.Query()
	params := gen.PreviewInternalOrderSettlementRunParams{IdempotencyKey: uuid.NewString(), PageSize: gen.NewOptInt32(settlePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.PreviewInternalOrderSettlementRun(r.Context(), &req, params)
	got, ok := res.(*gen.InternalOrderSettlementRunPreviewHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "previewInternalOrderSettlementRun", res, err)
		if !show {
			return 0, false
		}
		if f.Refusal == nil {
			f.Refusal = explainIn(i18n.SettleProblems, i18n.SettleRunPreviewRefusedTitle, prob, m)
		}
		return int(prob.Status), true
	}
	v := got.Response
	asked := url.Values{ui.FieldCompany: {f.Company}, ui.FieldYear: {f.Year}, ui.FieldPeriod: {f.Period}}
	pv := &ui.SettlePreview{Company: v.CompanyCode, Year: v.FiscalYear, Period: v.FiscalPeriod, Posted: v.PostingDate, Selected: v.OrdersSelected,
		ToSettle: v.OrdersToSettle, Refused: v.OrdersRefused, Amount: moneyOf(v.Amount), More: nextList(ui.NewSettlementRunFor, asked, v.NextPageToken),
		Start: ui.SettleStart{CSRF: p.CSRF, Key: key, Company: req.LegalEntityID.String(), Year: strconv.Itoa(int(req.FiscalYear)),
			Period: strconv.Itoa(int(req.FiscalPeriod))}}
	for _, o := range v.Items {
		pv.Orders = append(pv.Orders, settlePreviewOrderOf(o))
	}
	f.Preview = pv
	return 0, true
}

// settlePreviewOrderOf is what the run would do with one order.
func settlePreviewOrderOf(o gen.InternalOrderSettlementRunPreviewOrder) ui.SettlePreviewOrder {
	row := ui.SettlePreviewOrder{Code: o.InternalOrderCode, Name: o.InternalOrderName, Path: ui.InternalOrderPath(o.InternalOrderID.String()),
		Receiver: o.ReceiverCostCenterCode.Or(""), Outcome: labelOf(settleOutcomes, o.Outcome), Amount: settleAmount(o.Amount),
		Accounts: optionalInt32(o.AccountCount)}
	if rf, ok := o.Refusal.Get(); ok {
		row.Refusal = settleReason(rf)
	}
	return row
}

// settleRunStart starts the previewed run (startInternalOrderSettlementRun):
// started, the person goes to the run's page, which says so and waits for
// it; a company, year or period the form did not send whole is said with
// the key kept; refused (a run of the company in progress, a period that
// is not a regular one), the page says why with the preview read again
// and a fresh key.
func (s *Server) settleRunStart(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSettlementRunPath, i18n.SettleNav)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.settleRunBarred(w, r, p, m) {
		return
	}
	f := ui.SettleRunForm{Company: r.PostForm.Get(ui.FieldCompany), Year: strings.TrimSpace(r.PostForm.Get(ui.FieldYear)),
		Period: strings.TrimSpace(r.PostForm.Get(ui.FieldPeriod))}
	req, valid := settleRunRequest(&f)
	if !valid {
		s.showSettleRunForm(w, r, p, m, http.StatusUnprocessableEntity, f, true, key)
		return
	}
	res, err := s.API.StartInternalOrderSettlementRun(r.Context(), &req, gen.StartInternalOrderSettlementRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, settleStarted(got.Response), http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "startInternalOrderSettlementRun", res, err)
	if !show {
		return
	}
	f.Refusal = explainIn(i18n.SettleProblems, i18n.SettleRunStartRefusedTitle, prob, m)
	s.showSettleRunForm(w, r, p, m, int(prob.Status), f, true, "")
}

// settleStarted is where a started run is shown: its page, by the
// Operation's resource (/v1/internal-order-settlement-runs/{id}); the
// runs' list should the resource name none.
func settleStarted(op gen.Operation) string {
	id, err := uuid.Parse(strings.TrimPrefix(op.Resource.Value, "/v1/internal-order-settlement-runs/"))
	if err != nil {
		return ui.SettlementRunsPath
	}
	return ui.SettlementRunPath(id.String()) + "?done=started"
}
