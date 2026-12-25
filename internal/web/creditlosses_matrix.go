package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A company's provision matrix (V020): its page, the company chosen
// (the first by name until one is), the form that sets one up and the
// form that changes its buckets and rates (a group's customers are kept
// as they are: groups are set up through the API), and the rates its
// write-offs propose, which the person takes into the form and checks
// before saving.

// defaultAgingDays are the buckets a new matrix's form offers, the API's
// own default.
var defaultAgingDays = []int32{30, 60, 90}

// firstCompany is the company the address names, else the first of the
// companies by name; "" when there is none.
func firstCompany(q url.Values, companies []ui.Option) string {
	if c := q.Get(ui.FieldCompany); c != "" || len(companies) == 0 {
		return c
	}
	return companies[0].Value
}

// lossBuckets are the buckets of the days: not due, each overdue bucket
// to its day, and past the last.
func lossBuckets(days []int32) []ui.ReceivableBucket {
	out := []ui.ReceivableBucket{{Kind: labelOf(agingBuckets, "not_due")}}
	from := int32(1)
	for _, d := range days {
		out = append(out, ui.ReceivableBucket{Kind: labelOf(agingBuckets, "overdue"), From: from, To: d})
		from = d + 1
	}
	return append(out, ui.ReceivableBucket{Kind: labelOf(agingBuckets, "overdue"), From: from})
}

// ratesOf are a matrix row's rates in its buckets' order.
func ratesOf(rates []gen.CreditLossRate) []string {
	out := make([]string, 0, len(rates))
	for _, r := range rates {
		out = append(out, r.RatePercent)
	}
	return out
}

// matrixRows are the matrix's rows: its customers in no group first,
// then its groups with their customers.
func matrixRows(mx gen.CreditLossMatrix) []ui.LossRateRow {
	rows := []ui.LossRateRow{{Rates: ratesOf(mx.Rates)}}
	for _, g := range mx.Groups {
		row := ui.LossRateRow{Code: g.Code, Name: g.Name, Rates: ratesOf(g.Rates)}
		for _, c := range g.Customers {
			row.Customers = append(row.Customers, ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName})
		}
		rows = append(rows, row)
	}
	return rows
}

// creditLossMatrix is a company's matrix, or that it has none.
func (s *Server) creditLossMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := companyOptions(s.companies(r.Context(), m), "")
	mp := ui.CreditLossMatrixPage{Company: firstCompany(q, companies), Done: q.Get("done") == "saved"}
	mp.Companies = companyOptions(s.companies(r.Context(), m), mp.Company)
	status := http.StatusOK
	company, err := uuid.Parse(mp.Company)
	switch {
	case mp.Company == "":
	case err != nil:
		mp.Refusal, status = &ui.Refusal{Title: i18n.ECLMatrixRefused, Message: i18n.FilterInvalid}, http.StatusBadRequest
	default:
		res, err := s.API.GetCreditLossMatrix(r.Context(), gen.GetCreditLossMatrixParams{LegalEntityID: company})
		switch got := res.(type) {
		case *gen.GetCreditLossMatrixOKHeaders:
			mx := got.Response
			mp.CompanyCode, mp.Buckets, mp.Rows, mp.Version, mp.UpdatedAt = mx.CompanyCode, lossBuckets(mx.AgingDays), matrixRows(mx), mx.Version, &mx.UpdatedAt
			if m.may(permECLWrite) {
				mp.Edit = ui.EditECLMatrix + "?" + url.Values{ui.FieldCompany: {mp.Company}}.Encode()
			}
		case *gen.GetCreditLossMatrixNotFound:
			mp.Missing = true
			if m.may(permECLWrite) {
				mp.New = ui.NewECLMatrix + "?" + url.Values{ui.FieldCompany: {mp.Company}}.Encode()
			}
		default:
			prob, show := s.refusal(w, r, p, "getCreditLossMatrix", res, err)
			if !show {
				return
			}
			mp.Refusal, status = explainIn(i18n.ReceivableProblems, i18n.ECLMatrixRefused, prob, m), int(prob.Status)
		}
		mp.Proposal = ui.CreditLossProposalFor(url.Values{ui.FieldCompany: {mp.Company}})
	}
	s.render(w, r, status, ui.CreditLossMatrix(s.page(i18n.ECLMatrixTitle, ui.ECLRunsPath, p, m), mp))
}

// matrixTyped is what the matrix's form holds: the company, its days as
// typed, a row per group (the customers in no group first) with the rates
// typed, and the matrix it changes (nil for a new one).
type matrixTyped struct {
	company, days, key, tag string
	rows                    []ui.LossRateRow
	daysErr                 i18n.Key
	proposal                *ui.MatrixProposal
	matrix                  *gen.CreditLossMatrix
}

// matrixForm is the form's page as typed.
func (t matrixTyped) form(p *person, refused *ui.Refusal) ui.CreditLossMatrixForm {
	days, ok := parseAgingDays(t.days)
	if !ok || len(days) == 0 { // the days typed are not valid: the rates stay under the buckets they were typed in
		days = defaultAgingDays
		if t.matrix != nil {
			days = t.matrix.AgingDays
		}
	}
	f := ui.CreditLossMatrixForm{Update: t.matrix != nil, CSRF: p.CSRF, Key: keptOrNew(t.key), ETag: t.tag, Company: t.company, AgingDays: t.days,
		AgingDaysError: t.daysErr, Buckets: lossBuckets(days), Rows: t.rows, Refusal: refused, Proposal: t.proposal,
		Cancel: ui.CreditLossMatrixFor(url.Values{ui.FieldCompany: {t.company}})}
	if t.matrix != nil {
		f.Code = t.matrix.CompanyCode
	}
	return f
}

// parseAgingDays are the days typed, separated by commas or spaces; ok is
// false when one is not a whole number above zero.
func parseAgingDays(typed string) ([]int32, bool) {
	var out []int32
	for _, v := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		d, err := strconv.ParseInt(v, 10, 32)
		if err != nil || d < 1 {
			return nil, false
		}
		out = append(out, int32(d))
	}
	return out, true
}

// joinDays are the days as the form shows them.
func joinDays(days []int32) string {
	out := make([]string, 0, len(days))
	for _, d := range days {
		out = append(out, strconv.Itoa(int(d)))
	}
	return strings.Join(out, ", ")
}

// proposalFill reads the proposal the address asks for (its company,
// cohort date and observed-until; never a rate or a day, which the API's
// answer gives) as the person, and fills the form's rows with it: each
// bucket the proposed rate, else the rate the form already holds (the
// matrix's, or none on a new one), named in the notice. Fail closed: the
// form stays as it is, without the notice, when no proposal is asked
// for, the person may not read it, the read does not answer with one, or
// the proposal is of another matrix (version) than the form's.
func (s *Server) proposalFill(r *http.Request, m me, t *matrixTyped, version gen.OptInt32) {
	q := r.URL.Query()
	cohort, err := time.Parse(time.DateOnly, q.Get(ui.FieldCohortDate))
	company, cerr := uuid.Parse(t.company)
	observed, oerr := dateParam(q.Get(ui.FieldObservedUntil))
	if err != nil || cerr != nil || oerr != "" || !m.may(permReadReceivables) {
		return
	}
	res, err := s.API.GetCreditLossRateProposal(r.Context(), gen.GetCreditLossRateProposalParams{LegalEntityID: company, CohortDate: cohort,
		ObservedUntil: observed})
	got, ok := res.(*gen.CreditLossRateProposal)
	// A refused or failed read is not an error of the form: it is drawn
	// as it is, without the proposal (err is nil whenever got is set).
	if err != nil || !ok || got.LegalEntityID != company || got.MatrixVersion != version || len(got.Rows) == 0 {
		return
	}
	if t.matrix != nil && !slices.Equal(got.AgingDays, t.matrix.AgingDays) {
		return
	}
	t.days = joinDays(got.AgingDays)
	t.proposal = &ui.MatrixProposal{Cohort: got.CohortDate.Format(time.DateOnly)}
	byCode := map[string]gen.CreditLossProposalRow{}
	for _, row := range got.Rows {
		byCode[row.GroupCode.Or("")] = row
	}
	buckets := lossBuckets(got.AgingDays)
	for i := range t.rows {
		t.rows[i].Rates, t.proposal.Missing = fillRates(t.rows[i], byCode[t.rows[i].Code], buckets, t.proposal.Missing)
	}
}

// fillRates are the row's rates with the proposal's row: a bucket's
// proposed rate, else the rate the row holds ("" on a new matrix), that
// bucket then added to missing.
func fillRates(row ui.LossRateRow, proposed gen.CreditLossProposalRow, buckets []ui.ReceivableBucket,
	missing []ui.MissingRate) ([]string, []ui.MissingRate) {
	rates := make([]string, len(buckets))
	for j := range buckets {
		if j < len(proposed.Buckets) && proposed.Buckets[j].ProposedRatePercent.Set {
			rates[j] = proposed.Buckets[j].ProposedRatePercent.Value
			continue
		}
		if j < len(row.Rates) {
			rates[j] = row.Rates[j]
		}
		missing = append(missing, ui.MissingRate{Code: row.Code, Name: row.Name, Bucket: buckets[j]})
	}
	return rates, missing
}

// newCreditLossMatrix is the form that sets up a company's matrix: the
// default buckets, or the proposal's, and no rate.
func (s *Server) newCreditLossMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.barredMatrix(w, r, p, m, false) {
		return
	}
	t := matrixTyped{company: r.URL.Query().Get(ui.FieldCompany), days: joinDays(defaultAgingDays), rows: []ui.LossRateRow{{}}}
	s.proposalFill(r, m, &t, gen.OptInt32{})
	s.render(w, r, http.StatusOK, ui.CreditLossMatrixEdit(s.page(i18n.ECLMatrixNew, ui.ECLRunsPath, p, m), t.form(p, nil)))
}

// barredMatrix answers 403 with the barred form for a person who may not
// write a matrix; true when it did.
func (s *Server) barredMatrix(w http.ResponseWriter, r *http.Request, p *person, m me, update bool) bool {
	if m.may(permECLWrite) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.CreditLossMatrixEdit(s.page(i18n.ECLMatrixTitle, ui.ECLRunsPath, p, m),
		ui.CreditLossMatrixForm{Update: update, Barred: true, Cancel: ui.ECLMatrixPath}))
	return true
}

// editCreditLossMatrix is the form that changes a company's matrix: its
// buckets and rates as they are, or the proposal's.
func (s *Server) editCreditLossMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.barredMatrix(w, r, p, m, true) {
		return
	}
	mx, tag, ok := s.readMatrix(w, r, p, m, r.URL.Query().Get(ui.FieldCompany))
	if !ok {
		return
	}
	t := matrixTyped{company: mx.LegalEntityID.String(), days: joinDays(mx.AgingDays), tag: tag, matrix: &mx, rows: matrixRows(mx)}
	s.proposalFill(r, m, &t, gen.NewOptInt32(mx.Version))
	s.render(w, r, http.StatusOK, ui.CreditLossMatrixEdit(s.page(i18n.ECLMatrixEdit, ui.ECLRunsPath, p, m), t.form(p, nil)))
}

// matrixRead is how the matrix's form answers its read refused.
var matrixRead = docRead{op: "getCreditLossMatrix", list: ui.ECLMatrixPath, title: i18n.ECLMatrixTitle,
	heading: i18n.ECLMatrixRefused, back: i18n.ECLMatrixBack}

// readMatrix reads the company's matrix and its ETag. ok is false when
// the answer is already written: not found (a company that is no id, or
// has no matrix), or the refusal on a page of its own.
func (s *Server) readMatrix(w http.ResponseWriter, r *http.Request, p *person, m me, company string) (gen.CreditLossMatrix, string, bool) {
	id, err := uuid.Parse(company)
	if err != nil {
		s.notFound(w, r)
		return gen.CreditLossMatrix{}, "", false
	}
	res, err := s.API.GetCreditLossMatrix(r.Context(), gen.GetCreditLossMatrixParams{LegalEntityID: id})
	return readTagged(s, w, r, p, m, matrixRead, res, err, func(got *gen.GetCreditLossMatrixOKHeaders) (gen.CreditLossMatrix, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// typedMatrix reads the form as sent: the days, and each row's rates
// under its group's name; ok is false when something is to be typed
// again, said beside it.
func typedMatrix(f url.Values, t *matrixTyped) (days []int32, ok bool) {
	t.days = strings.TrimSpace(f.Get(ui.FieldAgingDays))
	days, valid := parseAgingDays(t.days)
	valid = valid && len(days) > 0
	ok = valid
	if !valid {
		t.daysErr = i18n.ECLAgingDaysInvalid
	}
	for i := range t.rows {
		t.rows[i].Rates = f[ui.LossRateField(t.rows[i].Code)]
		for j, rate := range t.rows[i].Rates {
			t.rows[i].Rates[j] = strings.TrimSpace(rate)
		}
		switch {
		case !valid:
		case len(t.rows[i].Rates) != len(days)+2:
			t.daysErr, ok = i18n.ECLAgingDaysChanged, false
		case slices.Contains(t.rows[i].Rates, ""):
			t.rows[i].Error, ok = i18n.ECLRatesNeeded, false
		}
	}
	return days, ok
}

// createCreditLossMatrix sets up the company's matrix: done, its page
// says so; refused, the form says why with what was typed.
func (s *Server) createCreditLossMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ECLMatrixPath, i18n.ECLMatrixBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := matrixTyped{company: r.PostForm.Get(ui.FieldCompany), key: key, rows: []ui.LossRateRow{{}}}
	company, err := uuid.Parse(t.company)
	if err != nil {
		s.notFound(w, r)
		return
	}
	days, ok := typedMatrix(r.PostForm, &t)
	if !ok {
		s.render(w, r, http.StatusUnprocessableEntity, ui.CreditLossMatrixEdit(s.page(i18n.ECLMatrixNew, ui.ECLRunsPath, p, m), t.form(p, nil)))
		return
	}
	res, err := s.API.CreateCreditLossMatrix(r.Context(), &gen.CreditLossMatrixCreate{LegalEntityID: company, AgingDays: days, Rates: t.rows[0].Rates},
		gen.CreateCreditLossMatrixParams{IdempotencyKey: key})
	if _, ok := res.(*gen.CreditLossMatrixHeaders); ok {
		s.matrixSaved(w, r, t.company)
		return
	}
	s.matrixRefused(w, r, p, m, "createCreditLossMatrix", res, err, t, i18n.ECLMatrixNew)
}

// matrixSaved sends the person to the matrix saved.
func (s *Server) matrixSaved(w http.ResponseWriter, r *http.Request, company string) {
	http.Redirect(w, r, ui.CreditLossMatrixFor(url.Values{ui.FieldCompany: {company}, "done": {"saved"}}), http.StatusSeeOther)
}

// matrixRefused draws the form again with the API's refusal, the days'
// own beside them, and a fresh key.
func (s *Server) matrixRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, t matrixTyped, title i18n.Key) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	t.key = "" // the API keeps its refusal under the key: a resend is another request
	if prob.Code == "receivables.invalid_aging_days" {
		t.daysErr = i18n.ECLProblemDays
	}
	s.render(w, r, int(prob.Status), ui.CreditLossMatrixEdit(s.page(title, ui.ECLRunsPath, p, m),
		t.form(p, explainIn(i18n.ReceivableProblems, i18n.ECLMatrixSaveRefused, prob, m))))
}

// updateCreditLossMatrix changes the matrix read at the ETag the form was
// drawn with: its days and every row's rates, each group's customers as
// they are.
func (s *Server) updateCreditLossMatrix(w http.ResponseWriter, r *http.Request, p *person) {
	ifMatch, key, ok := s.formFields(w, r, ui.ECLMatrixPath, i18n.ECLMatrixBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	mx, _, ok := s.readMatrix(w, r, p, m, r.PostForm.Get(ui.FieldCompany))
	if !ok {
		return
	}
	t := matrixTyped{company: mx.LegalEntityID.String(), key: key, tag: ifMatch, matrix: &mx, rows: matrixRows(mx)}
	days, ok := typedMatrix(r.PostForm, &t)
	if !ok {
		s.render(w, r, http.StatusUnprocessableEntity, ui.CreditLossMatrixEdit(s.page(i18n.ECLMatrixEdit, ui.ECLRunsPath, p, m), t.form(p, nil)))
		return
	}
	change := &gen.CreditLossMatrixUpdate{AgingDays: days, Rates: t.rows[0].Rates}
	for i, g := range mx.Groups {
		in := gen.CreditLossGroupInput{Code: g.Code, Name: g.Name, Rates: t.rows[i+1].Rates, CustomerIds: []uuid.UUID{}}
		for _, c := range g.Customers {
			in.CustomerIds = append(in.CustomerIds, c.CustomerID)
		}
		change.Groups = append(change.Groups, in)
	}
	res, err := s.API.UpdateCreditLossMatrix(r.Context(), change,
		gen.UpdateCreditLossMatrixParams{LegalEntityID: mx.LegalEntityID, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateCreditLossMatrixOKHeaders); ok {
		s.matrixSaved(w, r, t.company)
		return
	}
	s.matrixRefused(w, r, p, m, "updateCreditLossMatrix", res, err, t, i18n.ECLMatrixEdit)
}

// creditLossProposal is the rates the company's write-offs propose for
// the cohort date, once one is chosen.
func (s *Server) creditLossProposal(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := companyOptions(s.companies(r.Context(), m), "")
	company := firstCompany(q, companies)
	pp := ui.CreditLossProposalPage{Companies: companyOptions(s.companies(r.Context(), m), company),
		Cohort: strings.TrimSpace(q.Get(ui.FieldCohortDate)), Observed: strings.TrimSpace(q.Get(ui.FieldObservedUntil))}
	params, status := proposalParams(company, &pp)
	if status == http.StatusOK && pp.Asked {
		res, err := s.API.GetCreditLossRateProposal(r.Context(), params)
		if got, ok := res.(*gen.CreditLossRateProposal); ok {
			pp.Rows, pp.Use = proposalRows(*got), proposalUse(*got, m)
		} else {
			prob, show := s.refusal(w, r, p, "getCreditLossRateProposal", res, err)
			if !show {
				return
			}
			pp.Refusal, status = explainIn(i18n.ReceivableProblems, i18n.ECLProposalRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.CreditLossProposal(s.page(i18n.ECLProposalTitle, ui.ECLRunsPath, p, m), pp))
}

// proposalParams are the proposal's question as the filters ask it, and
// the page's status: 400 for a filter that is not valid. Asked is set
// once a company and a cohort date are chosen.
func proposalParams(company string, pp *ui.CreditLossProposalPage) (gen.GetCreditLossRateProposalParams, int) {
	var params gen.GetCreditLossRateProposalParams
	if pp.Cohort == "" || company == "" {
		return params, http.StatusOK
	}
	id, err := uuid.Parse(company)
	if err != nil {
		pp.Invalid = true
		return params, http.StatusBadRequest
	}
	params.LegalEntityID = id
	if params.CohortDate, err = time.Parse(time.DateOnly, pp.Cohort); err != nil {
		pp.CohortError = i18n.ECLDateInvalid
	}
	if params.ObservedUntil, pp.ObservedError = dateParam(pp.Observed); pp.ObservedError != "" {
		pp.ObservedError = i18n.ECLDateInvalid
	}
	if pp.CohortError != "" || pp.ObservedError != "" {
		return params, http.StatusBadRequest
	}
	pp.Asked = true
	return params, http.StatusOK
}

// proposalRows are a row per group and bucket, the customers in no group
// first.
func proposalRows(got gen.CreditLossRateProposal) []ui.LossProposalRow {
	var out []ui.LossProposalRow
	for _, row := range got.Rows {
		for i, b := range row.Buckets {
			out = append(out, ui.LossProposalRow{Code: row.GroupCode.Or(""), Name: row.GroupName.Or(""), Customers: row.CustomerCount,
				Bucket: ui.ReceivableBucket{Kind: labelOf(agingBuckets, b.Bucket), From: b.DaysFrom.Or(0), To: b.DaysTo.Or(0)}, Items: b.ItemCount,
				Open: moneyOf(b.OpenAmount), WrittenOff: moneyOf(b.WrittenOffAmount), Proposed: b.ProposedRatePercent.Or(""),
				Current: b.CurrentRatePercent.Or(""), FirstOfGroup: i == 0})
		}
	}
	return out
}

// proposalUse is the way to the matrix's form filled with the proposal,
// for a person who may write it: the change of the company's matrix, or
// the set-up of its first. The address names only the proposal's
// question; the form reads the proposal itself, so no rate a link
// carries is ever presented as the proposal's.
func proposalUse(got gen.CreditLossRateProposal, m me) string {
	if !m.may(permECLWrite) || len(got.Rows) == 0 {
		return ""
	}
	q := url.Values{ui.FieldCompany: {got.LegalEntityID.String()}, ui.FieldCohortDate: {got.CohortDate.Format(time.DateOnly)},
		ui.FieldObservedUntil: {got.ObservedUntil.Format(time.DateOnly)}}
	if got.MatrixVersion.Set {
		return ui.EditECLMatrix + "?" + q.Encode()
	}
	return ui.NewECLMatrix + "?" + q.Encode()
}
