package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The new report's form (createReport; ADR-0076 §1-§2): a title, the
// question it answers, and one semantic query of the governed model's
// metrics broken down by its dimensions (getAnalyticsModel), ordered by
// one of them, keeping at most a number of rows; the report shows the
// query's result as a table under the title. The explorer's form links
// here with its query in the address (ui.NewSavedReportFor), under the
// same field names. The API runs the query once as the person and checks
// the report before it saves it: a query or a report it refuses is said
// above the form, which keeps what was typed. The form's own checks keep
// its idempotency key (nothing was sent under it); the API's refusal
// gives it a new one, as the API keeps its refusal under the old. A
// person who may not save reports is told so with 403 and nothing is
// read (GET and POST alike).

// savedRepQueryID is the id the form's one query is saved under, which
// the report's table names.
const savedRepQueryID = "main"

// The contract's limits of a report: its title's and question's lengths
// in characters, the metrics and dimensions of a query, and the rows it
// keeps.
const (
	savedRepMaxTitle    = 200
	savedRepMaxQuestion = 2000
	savedRepMaxMetrics  = 20
	savedRepMaxDims     = 10
	savedRepMaxName     = 100
	savedRepMaxRows     = 500
)

// savedRepEntry is what the person typed in one of the lane's forms: its
// fields by name, the metrics and dimensions chosen, what is wrong with
// each field, the API's refusal and the key the form sends: the one it
// was sent with when the screen's own checks refuse it, a new one
// otherwise ("").
type savedRepEntry struct {
	v             map[string]string
	metrics, dims []string
	errs          map[string]ui.FormSaid
	refusal       *ui.Refusal
	key           string
}

// savedRepEntryOf reads a form's or an address's fields, trimmed, and
// the metrics and dimensions chosen, each once.
func savedRepEntryOf(values url.Values, names ...string) savedRepEntry {
	t := savedRepEntry{v: map[string]string{}, metrics: savedRepChosen(values[ui.FieldSavedRepMetric]),
		dims: savedRepChosen(values[ui.FieldSavedRepDimension])}
	for _, name := range names {
		t.v[name] = strings.TrimSpace(values.Get(name))
	}
	return t
}

// savedRepChosen are the names chosen, trimmed, each once, in order.
func savedRepChosen(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// fail records what is wrong with a field.
func (t *savedRepEntry) fail(field string, key i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: key}
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name (the API's names are the
// form's), in the code's words where the lane has them.
func (t *savedRepEntry) refuse(prob gen.Problem, m me, title i18n.Key) {
	t.refusal = explainIn(i18n.SavedRepProblems, title, prob, m)
	for _, fe := range prob.Errors {
		if _, typed := t.v[fe.Field]; typed {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[fe.Field] = ui.FormSaid{Key: i18n.SavedRepProblems[prob.Code], Code: prob.Code}
		}
	}
}

// checkText checks a text: needed (when needed is not ""), and no longer
// than max.
func (t *savedRepEntry) checkText(field string, max int, needed, long i18n.Key) {
	switch v := t.v[field]; {
	case v == "" && needed != "":
		t.fail(field, needed)
	case utf8.RuneCountInString(v) > max:
		t.fail(field, long)
	}
}

// savedRepNewFields are the new report's fields besides its metrics and
// dimensions.
var savedRepNewFields = []string{ui.FieldSavedRepTitle, ui.FieldSavedRepQuestion, ui.FieldSavedRepOrderBy, ui.FieldSavedRepDesc, ui.FieldSavedRepLimit}

// savedRepMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not save reports,
// the form's page saying so (barred) with 403, nothing more read.
func (s *Server) savedRepMay(w http.ResponseWriter, r *http.Request, p *person, title i18n.Key, barred func(ui.Shell) templ.Component) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permWriteReports) {
		s.render(w, r, http.StatusForbidden, barred(s.page(title, ui.SavedReportsPath, p, m)))
		return m, false
	}
	return m, ok
}

// savedRepNewBarred is the new report's page for a person who may not
// save one.
func savedRepNewBarred(shell ui.Shell) templ.Component {
	return ui.NewSavedReport(shell, ui.SavedRepForm{Barred: true})
}

// savedRepNew is the new report's form, holding the query the address
// names (the explorer's).
func (s *Server) savedRepNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.savedRepMay(w, r, p, i18n.SavedRepNewTitle, savedRepNewBarred)
	if !ok {
		return
	}
	s.showSavedRepNew(w, r, p, m, http.StatusOK, savedRepEntryOf(r.URL.Query(), savedRepNewFields...))
}

// showSavedRepNew renders the form with status, holding what was typed,
// with the model's metrics and dimensions to choose from; the model's
// refusal takes the form's place.
func (s *Server) showSavedRepNew(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t savedRepEntry) {
	f := ui.SavedRepForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs, Refusal: t.refusal}
	res, err := s.API.GetAnalyticsModel(r.Context(), gen.GetAnalyticsModelParams{})
	model, ok := res.(*gen.AnalyticsModel)
	if !ok {
		prob, show := s.refusal(w, r, p, "getAnalyticsModel", res, err)
		if !show {
			return
		}
		f.ModelError, status = explainIn(i18n.SavedRepProblems, i18n.SavedRepModelRefused, prob, m), int(prob.Status)
	} else {
		f.Metrics = savedRepOffered(s.savedRepModel(r.Context(), model.Model["metrics"]), t.metrics)
		f.Dimensions = savedRepOffered(s.savedRepModel(r.Context(), model.Model["dimensions"]), t.dims)
	}
	s.render(w, r, status, ui.NewSavedReport(s.page(i18n.SavedRepNewTitle, ui.SavedReportsPath, p, m), f))
}

// savedRepNamed is a metric or a dimension of the model by its name and
// label.
type savedRepNamed struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// savedRepModel are the model section's metrics or dimensions; none when
// the section is not a list of them (logged): the form is not refused
// for it.
func (s *Server) savedRepModel(ctx context.Context, raw []byte) []savedRepNamed {
	var out []savedRepNamed
	if err := json.Unmarshal(raw, &out); err != nil {
		s.Log.WarnContext(ctx, "web: the analytics model could not be read", "operation", "getAnalyticsModel", "error", err)
		return nil
	}
	return out
}

// savedRepOffered are the model's names to choose from, those chosen
// ticked; a name chosen that the model has not (the address's) is kept
// at the end by itself, for the API to refuse.
func savedRepOffered(model []savedRepNamed, chosen []string) []ui.SavedRepMetric {
	out := make([]ui.SavedRepMetric, 0, len(model))
	for _, n := range model {
		label := n.Label
		if label == "" {
			label = n.Name
		}
		out = append(out, ui.SavedRepMetric{Name: n.Name, Label: label, Chosen: slices.Contains(chosen, n.Name)})
	}
	for _, c := range chosen {
		if !slices.ContainsFunc(model, func(n savedRepNamed) bool { return n.Name == c }) {
			out = append(out, ui.SavedRepMetric{Name: c, Label: c, Chosen: true})
		}
	}
	return out
}

// savedRepCreate saves the report (createReport). Done, its page says
// so; not valid or refused, the form says why and keeps what was typed.
func (s *Server) savedRepCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSavedReportPath, i18n.SavedRepBack)
	if !ok {
		return
	}
	m, ok := s.savedRepMay(w, r, p, i18n.SavedRepNewTitle, savedRepNewBarred)
	if !ok {
		return
	}
	t := savedRepEntryOf(r.PostForm, savedRepNewFields...)
	limit := t.checkNew()
	if len(t.errs) > 0 {
		t.key = key
		s.showSavedRepNew(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	body := t.newBody(limit)
	res, err := s.API.CreateReport(r.Context(), &body, gen.CreateReportParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ReportHeaders); ok {
		http.Redirect(w, r, ui.SavedReportPath(got.Response.ID.String())+"?"+savedRepDoneField+"=created", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, "createReport", res, err); show {
		t.refuse(prob, m, i18n.SavedRepNewRefused)
		s.showSavedRepNew(w, r, p, m, int(prob.Status), t)
	}
}

// checkNew checks the new report's fields as the contract has them and
// answers the rows it keeps (0: as many as the API answers).
func (t *savedRepEntry) checkNew() int {
	t.checkText(ui.FieldSavedRepTitle, savedRepMaxTitle, i18n.SavedRepTitleNeeded, i18n.SavedRepTitleLong)
	t.checkText(ui.FieldSavedRepQuestion, savedRepMaxQuestion, "", i18n.SavedRepQuestionLong)
	switch {
	case len(t.metrics) == 0:
		t.fail(ui.FieldSavedRepMetric, i18n.SavedRepMetricNeeded)
	case len(t.metrics) > savedRepMaxMetrics || len(t.dims) > savedRepMaxDims || slices.ContainsFunc(append(slices.Clone(t.metrics), t.dims...),
		func(n string) bool { return len(n) > savedRepMaxName }):
		t.fail(ui.FieldSavedRepMetric, i18n.SavedRepTooMany)
	}
	if o := t.v[ui.FieldSavedRepOrderBy]; o != "" && !slices.Contains(t.metrics, o) && !slices.Contains(t.dims, o) {
		t.fail(ui.FieldSavedRepOrderBy, i18n.SavedRepOrderNotChosen)
	}
	limit := 0
	if v := t.v[ui.FieldSavedRepLimit]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > savedRepMaxRows {
			t.fail(ui.FieldSavedRepLimit, i18n.SavedRepLimitInvalid)
		}
		limit = n
	}
	return limit
}

// newBody is the report the checked form makes: its title and question,
// its one query, and a table of the query's result under the title.
func (t *savedRepEntry) newBody(limit int) gen.ReportCreate {
	title := t.v[ui.FieldSavedRepTitle]
	q := gen.ReportQuery{Measures: t.metrics, By: t.dims, OrderBy: optText(t.v[ui.FieldSavedRepOrderBy])}
	if t.v[ui.FieldSavedRepDesc] == "true" {
		q.Desc = gen.NewOptBool(true)
	}
	if limit > 0 {
		q.Limit = gen.NewOptInt(limit)
	}
	return gen.ReportCreate{Spec: gen.ReportSpec{Title: title, Question: optText(t.v[ui.FieldSavedRepQuestion]),
		Tables: []gen.ReportTable{{Title: title, QueryID: savedRepQueryID}}}, Queries: gen.ReportCreateQueries{savedRepQueryID: q}}
}
