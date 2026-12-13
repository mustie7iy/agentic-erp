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

// A new depreciation run (ADR-0057 §7, T57e, T57f; SAP's AFAB): the
// company, the ledger and the period are asked for first, in a GET form
// whose answer is the preview (previewDepreciationRun, a POST used as a
// read: it posts nothing) of what a run would post; the run is then
// started from the preview's own form, which sends what was previewed
// with its idempotency key (startDepreciationRun, an Operation whose
// resource is the run). The run posts what is planned less what is
// booked when it runs, which the preview says is a statement about its
// moment.

// deprRunBarred answers a person who may not start runs with no form,
// and says so; it reports whether it did. Nothing but the person is
// read.
func (s *Server) deprRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permDeprRunStart) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.DeprRunFormPage(s.page(i18n.DeprRunNew, ui.DepreciationRunsPath, p, m), ui.DeprRunForm{Barred: true}))
	return true
}

// deprRunFormOf is the new run's form as values sent it, from the
// address or the posted form.
func deprRunFormOf(v url.Values) ui.DeprRunForm {
	return ui.DeprRunForm{Company: v.Get(ui.FieldCompany), Ledger: v.Get(ui.FieldLedger), Year: strings.TrimSpace(v.Get(ui.FieldYear)),
		Period: strings.TrimSpace(v.Get(ui.FieldPeriod))}
}

// deprRunNew is the new run's form: the company, the ledger, its fiscal
// year today and the period asked for; once asked (the period in the
// address), what the run would post and the form that starts it.
func (s *Server) deprRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.deprRunBarred(w, r, p, m) {
		return
	}
	q := r.URL.Query()
	s.showDeprRunForm(w, r, p, m, http.StatusOK, deprRunFormOf(q), q.Has(ui.FieldPeriod), "")
}

// showDeprRunForm renders the new run's page with status: the companies
// (the only one chosen), the ledgers, the year of the chosen company
// today until one is typed and, asked, the preview of the company,
// ledger and period with the start's form under key (keptOrNew). A
// company, ledger, year or period that is not one is said on its field
// and nothing is previewed.
func (s *Server) showDeprRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.DeprRunForm, asked bool, key string) {
	ctx := r.Context()
	companies := s.companies(ctx, m)
	f.Company = datedCompany(f.Company, companyOptions(companies, ""))
	f.Companies = companyOptions(companies, f.Company)
	f.Ledgers = ledgerOptions(s.ledgers(ctx, m), f.Ledger)
	if !asked {
		if f.Year == "" && f.Company != "" {
			f.Year = s.year(ctx, m, f.Company)
		}
		s.renderDeprRunForm(w, r, p, m, status, f)
		return
	}
	req, valid := deprRunRequest(&f)
	if !valid {
		if status == http.StatusOK {
			status = http.StatusUnprocessableEntity
		}
		s.renderDeprRunForm(w, r, p, m, status, f)
		return
	}
	refused, ok := s.deprRunPreview(w, r, p, m, req, keptOrNew(key), &f)
	if !ok {
		return
	}
	if refused != 0 && status == http.StatusOK {
		status = refused
	}
	s.renderDeprRunForm(w, r, p, m, status, f)
}

// renderDeprRunForm renders the new run's page.
func (s *Server) renderDeprRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.DeprRunForm) {
	s.render(w, r, status, ui.DeprRunFormPage(s.page(i18n.DeprRunNew, ui.DepreciationRunsPath, p, m), f))
}

// deprRunRequest is the run the form asks for, with what is wrong with
// its company, ledger, year and period said on f; valid when none is.
// A period above twelve may be a special one, which the API refuses in
// its words (assets.special_period).
func deprRunRequest(f *ui.DeprRunForm) (gen.DepreciationRunPreviewRequest, bool) {
	var req gen.DepreciationRunPreviewRequest
	company, err := uuid.Parse(f.Company)
	if err != nil {
		f.CompanyError = i18n.DeprRunCompanyNeeded
	}
	req.LegalEntityID = company
	ledger, ok := idParam(f.Ledger)
	if !ok {
		f.LedgerError = i18n.DeprRunLedgerInvalid
	}
	req.LedgerID = ledger
	req.FiscalYear, f.YearError = deprRunNumber(f.Year, 1900, 2999, i18n.DeprRunYearNeeded, i18n.DeprRunYearInvalid)
	req.Period, f.PeriodError = deprRunNumber(f.Period, 1, 16, i18n.DeprRunPeriodNeeded, i18n.DeprRunPeriodInvalid)
	return req, f.CompanyError == "" && f.LedgerError == "" && f.YearError == "" && f.PeriodError == ""
}

// deprRunNumber is a fiscal year or a period typed, and what is wrong
// with it: needed when it is empty.
func deprRunNumber(v string, lowest, highest int64, needed, invalid i18n.Key) (int32, i18n.Key) {
	if v == "" {
		return 0, needed
	}
	return numberIn(v, lowest, highest, invalid)
}

// deprRunPreview reads what the run would post into f (a page of its
// assets, the page the address names) with the start's form under key;
// the status of the API's refusal, said on the page, or 0. ok is false
// when the answer was written instead.
func (s *Server) deprRunPreview(w http.ResponseWriter, r *http.Request, p *person, m me, req gen.DepreciationRunPreviewRequest, key string,
	f *ui.DeprRunForm) (int, bool) {
	params := gen.PreviewDepreciationRunParams{IdempotencyKey: uuid.NewString(), PageSize: gen.NewOptInt32(deprRunPageSize)}
	setString(&params.PageToken, r.URL.Query().Get(ui.FieldPage))
	res, err := s.API.PreviewDepreciationRun(r.Context(), &req, params)
	got, ok := res.(*gen.DepreciationRunPreviewHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "previewDepreciationRun", res, err)
		if !show {
			return 0, false
		}
		if f.Refusal == nil {
			f.Refusal = explainIn(i18n.DeprRunProblems, i18n.DeprRunPreviewRefused, prob, m)
		}
		return int(prob.Status), true
	}
	v := got.Response
	asked := url.Values{ui.FieldCompany: {f.Company}, ui.FieldLedger: {f.Ledger}, ui.FieldYear: {f.Year}, ui.FieldPeriod: {f.Period}}
	pv := &ui.DeprRunPreview{Company: v.CompanyCode, Ledger: deprRunLedgerText(v.LedgerCode, v.LedgerName), Year: v.FiscalYear, Period: v.Period,
		From: v.PeriodStart, To: v.PeriodEnd, Assets: v.Totals.Assets, Planned: moneyOf(v.Totals.Planned), Booked: moneyOf(v.Totals.Booked),
		Difference: moneyOf(v.Totals.Difference), More: nextList(ui.NewDepreciationRunFor, asked, v.NextPageToken),
		Start: ui.DeprRunStart{CSRF: p.CSRF, Key: key, Company: req.LegalEntityID.String(), Ledger: f.Ledger,
			Year: strconv.Itoa(int(req.FiscalYear)), Period: strconv.Itoa(int(req.Period))}}
	for _, l := range v.Totals.Lines {
		pv.Lines = append(pv.Lines, ui.DeprRunLine{Account: l.AccountNumber + " " + l.AccountName, CostCenter: l.CostCenterCode.Or(""),
			ProfitCenter: l.ProfitCenterCode.Or(""), Amount: moneyOf(l.Amount)})
	}
	for _, it := range v.Items {
		pv.Items = append(pv.Items, ui.DeprRunItem{Number: it.AssetNumber, Path: ui.FixedAssetPath(it.AssetID.String()), Description: it.Description,
			Class: it.ClassCode, Method: ui.DeprRunMethod(it.Method), CostCenter: it.CostCenterCode.Or(""), Planned: moneyOf(it.Planned),
			Booked: moneyOf(it.Booked), Difference: moneyOf(it.Difference)})
	}
	f.Preview = pv
	return 0, true
}

// deprRunStart starts the previewed run (startDepreciationRun): started,
// the person goes to the run's page, which says so and waits for it; a
// company, ledger, year or period the form did not send whole is said
// with the key kept; refused (a run of the company and ledger in
// progress, a period not open, one before the latest run's), the page
// says why with the preview read again and a fresh key.
func (s *Server) deprRunStart(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewDepreciationRunPath, i18n.DeprRunNav)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.deprRunBarred(w, r, p, m) {
		return
	}
	f := deprRunFormOf(r.PostForm)
	req, valid := deprRunRequest(&f)
	if !valid {
		s.showDeprRunForm(w, r, p, m, http.StatusUnprocessableEntity, f, true, key)
		return
	}
	res, err := s.API.StartDepreciationRun(r.Context(), &gen.DepreciationRunStart{LegalEntityID: req.LegalEntityID, LedgerID: req.LedgerID,
		FiscalYear: req.FiscalYear, Period: req.Period}, gen.StartDepreciationRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, deprRunStarted(got.Response), http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "startDepreciationRun", res, err)
	if !show {
		return
	}
	f.Refusal = explainIn(i18n.DeprRunProblems, i18n.DeprRunStartRefused, prob, m)
	s.showDeprRunForm(w, r, p, m, int(prob.Status), f, true, "")
}

// deprRunStarted is where a started run is shown: its page, by the
// Operation's resource (/v1/depreciation-runs/{id}); the runs' list
// should the resource name none.
func deprRunStarted(op gen.Operation) string {
	id, err := uuid.Parse(strings.TrimPrefix(op.Resource.Value, "/v1/depreciation-runs/"))
	if err != nil {
		return ui.DepreciationRunsPath
	}
	return ui.DepreciationRunPath(id.String()) + "?done=started"
}
