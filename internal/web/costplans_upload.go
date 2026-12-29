package web

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that loads plan lines from a CSV file (uploadPlanLines,
// ADR-0050 §8 As built V175): a version, a company and a year, and the
// file a planning tool or a spreadsheet wrote, whose rows replace the
// plan of the centers they name. The file is the API's to read: the
// workspace checks only that one was chosen and is within the API's
// size, and relays it whole, never kept. Every row is checked by the API
// first; a refusal names each wrong row by the file's line and column,
// listed under the refusal. The batch's key is made once for the form
// and kept while it is drawn again, as the batch form's is
// (costplans_batch.go): the same file again plans nothing twice.

// costPlanMaxFile is the largest file the API takes (1 MB).
const costPlanMaxFile = 1 << 20

// costPlanMaxRows bounds the row numbers a refusal may name: the API's
// 5,000 rows after the header.
const costPlanMaxRows = 5002

// costPlanUploadTyped is what the person sent in the form: the company,
// version, year and batch's key, what is wrong with each, whether a file
// was sent, the API's refusal and the rows it names, and the form's
// idempotency key while nothing was sent under it (keptOrNew).
type costPlanUploadTyped struct {
	company, version, year, key string
	sentKey                     string
	errs                        map[string]ui.FormSaid
	sent                        bool
	refusal                     *ui.Refusal
	rows                        []ui.CostPlanUploadRow
}

// costPlanUploadMay reads the signed-in person; ok is false when the
// answer is written: the API's own, or, for a person who may not plan,
// the page that says so with 403 and no form.
func (s *Server) costPlanUploadMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCostPlanWrite) {
		s.render(w, r, http.StatusForbidden, ui.CostPlanUploadPage(s.page(i18n.CostPlanUploadTitle, ui.PlanLinesPath, p, m),
			ui.CostPlanUploadForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// costPlanUploadNew is the form, fresh: of the company and version the
// address names (else the default company, defaultCompany), in its year
// today.
func (s *Server) costPlanUploadNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.costPlanUploadMay(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	s.showCostPlanUpload(w, r, p, m, http.StatusOK, costPlanUploadTyped{company: q.Get(ui.FieldCompany), version: q.Get(ui.FieldPlanVersion),
		year: strings.TrimSpace(q.Get(ui.FieldYear)), key: costPlanNewKey()})
}

// showCostPlanUpload renders the form with status, holding what was
// chosen, its idempotency key (keptOrNew), the batch's key and the API's refusal
// with the rows it names.
func (s *Server) showCostPlanUpload(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t costPlanUploadTyped) {
	ctx := r.Context()
	f := ui.CostPlanUploadForm{CSRF: p.CSRF, Key: keptOrNew(t.sentKey), BatchKey: t.key, Versions: costPlanOptions(s.costPlanVersions(ctx, m), t.version, ""),
		Companies: companyOptions(s.companies(ctx, m), t.company), Errors: t.errs, Again: t.sent && t.errs[ui.FieldFile] == (ui.FormSaid{}),
		Refusal: t.refusal, Rows: t.rows, Year: t.year}
	company := defaultCompany(t.company, recentCompany(r), f.Companies)
	if f.Year == "" && company != "" {
		f.Year = s.year(ctx, m, company)
	}
	f.Years = s.fiscalYears(ctx, m, company, nil)
	s.render(w, r, status, ui.CostPlanUploadPage(s.page(i18n.CostPlanUploadTitle, ui.PlanLinesPath, p, m), f))
}

// costPlanUploadSend loads the file (uploadPlanLines): done, the lines it
// wrote are listed and say so; the form not valid or the API's refusal,
// the form says why, each wrong row by its line in the file.
func (s *Server) costPlanUploadSend(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.UploadPlanLinesPath, i18n.CostPlanBackLines)
	if !ok {
		return
	}
	m, ok := s.costPlanUploadMay(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := costPlanUploadTyped{company: f.Get(ui.FieldCompany), version: f.Get(ui.FieldPlanVersion), year: strings.TrimSpace(f.Get(ui.FieldYear)),
		key: f.Get(ui.FieldCostPlanBatchKey), errs: map[string]ui.FormSaid{}, sent: true, sentKey: key}
	if !costPlanKeyShape.MatchString(t.key) {
		t.key = costPlanNewKey()
	}
	body := t.check(r)
	if len(t.errs) > 0 {
		s.showCostPlanUpload(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.UploadPlanLines(r.Context(), body, gen.UploadPlanLinesParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PlanBatchHeaders); ok {
		http.Redirect(w, r, costPlanBatchPath(got.Response, costPlanApplied(got.Response, "uploaded")), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "uploadPlanLines", res, err); show {
		t.refusal, t.sentKey = explainIn(i18n.CostPlanProblems, i18n.CostPlanUploadRefused, prob, m), ""
		if prob.Code == "controlling.plan_batch_reused" {
			t.key = costPlanNewKey()
		}
		t.rows = costPlanRefusedRows(prob)
		for _, fe := range prob.Errors {
			if fe.Field == ui.FieldFile {
				t.errs[ui.FieldFile] = ui.FormSaid{Code: fe.Code}
			}
		}
		s.showCostPlanUpload(w, r, p, m, int(prob.Status), t)
	}
}

// check checks the form before the API is called: a company, a version
// and a year chosen, and a file within the API's size; it answers the
// upload as the API takes it.
func (t *costPlanUploadTyped) check(r *http.Request) *gen.PlanUploadMultipart {
	body := &gen.PlanUploadMultipart{BatchKey: t.key}
	var err error
	if body.LegalEntityID, err = uuid.Parse(t.company); err != nil {
		t.errs[ui.FieldCompany] = ui.FormSaid{Key: i18n.CostPlanCompanyInvalid}
	}
	if body.PlanCategoryID, err = uuid.Parse(t.version); err != nil {
		t.errs[ui.FieldPlanVersion] = ui.FormSaid{Key: i18n.CostPlanVersionNeeded}
	}
	var why i18n.Key
	if body.FiscalYear, why = fiscalYear(t.year); why != "" || body.FiscalYear == 0 {
		t.errs[ui.FieldYear] = ui.FormSaid{Key: i18n.ConsolYearInvalid}
	}
	file, wrong := formFile(r, i18n.CSVFileNeeded, i18n.CostPlanFileTooLarge)
	if wrong == "" && len(file) > costPlanMaxFile {
		wrong = i18n.CostPlanFileTooLarge
	}
	if wrong != "" {
		t.errs[ui.FieldFile] = ui.FormSaid{Key: wrong}
	}
	body.File = string(file)
	return body
}

// costPlanRefusedRows are the rows a refusal names (rows[N].column, N the
// file's line), by line then column, with the API's reason.
func costPlanRefusedRows(prob gen.Problem) []ui.CostPlanUploadRow {
	var out []ui.CostPlanUploadRow
	byRow := refusedFields(prob, "rows", costPlanMaxRows)
	for _, n := range slices.Sorted(maps.Keys(byRow)) {
		fields := byRow[n]
		slices.SortFunc(fields, func(a, b refusedField) int { return cmp.Compare(a.api, b.api) })
		for _, rf := range fields {
			out = append(out, ui.CostPlanUploadRow{Row: strconv.Itoa(n), Column: rf.api, Reason: rf.reason})
		}
	}
	return out
}
