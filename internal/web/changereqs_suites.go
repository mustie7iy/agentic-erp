package web

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The regression suites (listRegressionSuites, getRegressionSuite,
// createRegressionSuite): a suite is a sample of the supplier invoices on
// purchase orders of a recent window with the decision each got under the
// active version, which a change request's simulation replays as its
// regression evidence. The list is the latest first, filtered by the
// version captured under; a suite's page shows the cases of the
// companies the person may access, the API's choice, each invoice linked
// for a person who may read invoices. Capturing one
// (config.regression.manage) names it and may bound its cases and window
// and record a suite of no cases where the window has no invoices, which
// each approver then acknowledges; every rule is the API's, said above the
// form. The form's own checks keep its idempotency key, the API's refusal
// gives a new one; a person who may not capture suites is told so with
// 403 and nothing more is read.

// The contract's limits of a suite: its name's length, its most cases and
// its longest window in days.
const (
	changeReqMaxSuiteName = 200
	changeReqMaxCases     = 500
	changeReqMaxWindow    = 366
)

// changeReqSuiteFields are the capture form's fields.
var changeReqSuiteFields = []string{ui.FieldChangeReqName, ui.FieldChangeReqMaxCases, ui.FieldChangeReqWindow, ui.FieldChangeReqEmpty}

// changeReqDecisions are the words of a case's decision at capture.
var changeReqDecisions = map[string]i18n.Key{"auto_post": i18n.ChangeReqDecisionAuto, "review": i18n.ChangeReqDecisionReview,
	"exception": i18n.ChangeReqDecisionException, "not_evaluable": i18n.ChangeReqDecisionNotEvaluable}

// changeReqSuiteList is the regression suites' list, the latest first,
// of the version the address names (any when none).
func (s *Server) changeReqSuiteList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.ChangeReqSuiteList{Version: strings.TrimSpace(q.Get(ui.FieldChangeReqVersion))}
	if m.may(permChangeReqSuites) {
		l.New = ui.NewRegressionSuitePath
	}
	params := gen.ListRegressionSuitesParams{PageSize: gen.NewOptInt32(changeReqPageSize), OrderBy: gen.NewOptString("captured_at desc")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	if l.Version != "" {
		n, err := strconv.ParseInt(l.Version, 10, 32)
		if err != nil || n < 1 {
			l.Invalid = true
			s.render(w, r, http.StatusBadRequest, ui.RegressionSuites(s.page(i18n.ChangeReqSuitesTitle, ui.RegressionSuitesPath, p, m), l))
			return
		}
		params.ConfigVersion = gen.NewOptInt32(int32(n))
	}
	res, err := s.API.ListRegressionSuites(r.Context(), params)
	page, ok := res.(*gen.RegressionSuitePage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listRegressionSuites", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ChangeReqProblems, i18n.ChangeReqSuitesRefused, prob, m), int(prob.Status)
	} else {
		for _, st := range page.Items {
			l.Rows = append(l.Rows, changeReqSuiteRow(st))
		}
		l.More = nextList(ui.RegressionSuitesFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.RegressionSuites(s.page(i18n.ChangeReqSuitesTitle, ui.RegressionSuitesPath, p, m), l))
}

// changeReqSuiteRow is a suite as the list and its page show it.
func changeReqSuiteRow(st gen.RegressionSuite) ui.ChangeReqSuiteRow {
	return ui.ChangeReqSuiteRow{Path: ui.RegressionSuitePath(st.ID.String()), Number: st.Number, Name: st.Name, Version: st.ConfigVersion,
		Window: st.WindowDays, Cases: st.CaseCount, Captured: st.CreatedAt}
}

// changeReqSuiteDocument is a regression suite's page.
func (s *Server) changeReqSuiteDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.changeReqID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetRegressionSuite(r.Context(), gen.GetRegressionSuiteParams{ID: id})
	got, ok := res.(*gen.GetRegressionSuiteOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getRegressionSuite", res, err, ui.RegressionSuitesPath, i18n.ChangeReqSuiteOne, i18n.ChangeReqSuiteRefused,
			i18n.ChangeReqSuitesTitle)
		return
	}
	st := got.Response
	sp := ui.ChangeReqSuitePage{Row: changeReqSuiteRow(st), By: s.names(r.Context(), p, []uuid.UUID{st.CreatedBy})[st.CreatedBy], Strata: st.Strata,
		Done: r.URL.Query().Get(changeReqDoneField) == "captured"}
	invoices := m.may(permReadInvoices)
	for _, c := range st.Cases {
		row := ui.ChangeReqCase{No: c.CaseNo, Invoice: c.DocumentNumber, Company: c.Company, Why: c.Why,
			Decision: labelOf(changeReqDecisions, c.ExpectedDecision), Issues: c.ExpectedIssues}
		if invoices {
			row.Path = invoicePath(c.SupplierInvoiceID)
		}
		sp.Cases = append(sp.Cases, row)
	}
	s.render(w, r, http.StatusOK, ui.RegressionSuite(s.page(i18n.ChangeReqSuiteOne, ui.RegressionSuitesPath, p, m), sp))
}

// changeReqSuiteBarred is the capture form's page for a person who may
// not capture suites: 403, nothing more read. It reports whether it
// answered.
func (s *Server) changeReqSuiteBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permChangeReqSuites) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.NewRegressionSuite(s.page(i18n.ChangeReqSuiteNewTitle, ui.RegressionSuitesPath, p, m),
		ui.ChangeReqSuiteForm{Barred: true}))
	return true
}

// changeReqSuiteNew is the capture form.
func (s *Server) changeReqSuiteNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqSuiteBarred(w, r, p, m) {
		return
	}
	s.render(w, r, http.StatusOK, ui.NewRegressionSuite(s.page(i18n.ChangeReqSuiteNewTitle, ui.RegressionSuitesPath, p, m),
		ui.ChangeReqSuiteForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}}))
}

// changeReqSuiteCreate captures the suite (createRegressionSuite). Done,
// its page says so; not valid or refused, the form says why and keeps
// what was typed.
func (s *Server) changeReqSuiteCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRegressionSuitePath, i18n.ChangeReqSuitesTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqSuiteBarred(w, r, p, m) {
		return
	}
	t := changeReqEntry{v: map[string]string{}}
	for _, name := range changeReqSuiteFields {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	body := t.checkSuite()
	show := func(status int) {
		f := ui.ChangeReqSuiteForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs, Refusal: t.refusal}
		s.render(w, r, status, ui.NewRegressionSuite(s.page(i18n.ChangeReqSuiteNewTitle, ui.RegressionSuitesPath, p, m), f))
	}
	if len(t.errs) > 0 {
		t.key = key
		show(http.StatusUnprocessableEntity)
		return
	}
	res, err := s.API.CreateRegressionSuite(r.Context(), &body, gen.CreateRegressionSuiteParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RegressionSuiteHeaders); ok {
		http.Redirect(w, r, ui.RegressionSuitePath(got.Response.ID.String())+"?"+changeReqDoneField+"=captured", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, refused := s.refusal(w, r, p, "createRegressionSuite", res, err); refused {
		t.refuse(prob, m, i18n.ChangeReqSuiteNewRefused)
		show(int(prob.Status))
	}
}

// checkSuite checks the capture's fields as the contract has them and
// answers the suite they ask for.
func (t *changeReqEntry) checkSuite() gen.RegressionSuiteCreate {
	body := gen.RegressionSuiteCreate{Name: t.v[ui.FieldChangeReqName], AllowEmpty: gen.NewOptBool(t.v[ui.FieldChangeReqEmpty] == "true")}
	switch {
	case body.Name == "":
		t.fail(ui.FieldChangeReqName, i18n.ChangeReqSuiteNameNeeded)
	case utf8.RuneCountInString(body.Name) > changeReqMaxSuiteName:
		t.fail(ui.FieldChangeReqName, i18n.ChangeReqSuiteNameLong)
	}
	body.MaxCases = t.checkCount(ui.FieldChangeReqMaxCases, changeReqMaxCases, i18n.ChangeReqSuiteMaxCasesInvalid)
	body.WindowDays = t.checkCount(ui.FieldChangeReqWindow, changeReqMaxWindow, i18n.ChangeReqSuiteWindowInvalid)
	return body
}

// checkCount checks an optional count, 1 to max; none when empty.
func (t *changeReqEntry) checkCount(field string, max int64, wrong i18n.Key) gen.OptInt32 {
	if t.v[field] == "" {
		return gen.OptInt32{}
	}
	n, err := strconv.ParseInt(t.v[field], 10, 32)
	if err != nil || n < 1 || n > max {
		t.fail(field, wrong)
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(int32(n))
}
