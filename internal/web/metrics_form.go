package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new watcher (createMetricWatcher, ADR-0077 §1): the
// metrics and dimensions are the governed model's (getAnalyticsModel),
// offered as choices to a person who may run its queries and typed by
// name otherwise; the company is one by its code or every one. The form
// sends exactly the settings of the condition chosen (the API refuses
// others), and one filter, a dimension's values, when one is typed. The
// API checks the rest: a metric the model lacks, a dimension the metric
// lacks, a plan's category the metric does not take.

// The shapes the API takes: a percentage, a currency code and a plan
// category's code.
var (
	metricPercentShape  = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,4})?$`)
	metricCurrencyShape = regexp.MustCompile(`^[A-Z]{3}$`)
	metricPlanShape     = regexp.MustCompile(`^[0-9A-Z_]{1,10}$`)
)

// metricMaxName is the API's longest watcher name, metricMaxPeriods the
// most previous periods a deviation averages.
const (
	metricMaxName    = 200
	metricMaxPeriods = 12
)

// metricFormFields are the form's fields by the name it sends them
// under; metricAPIFields the API's names of a body's fields with the
// form's field each is typed in.
var (
	metricFormFields = []string{ui.FieldMetricName, ui.FieldMetricMetric, ui.FieldMetricCompany, ui.FieldMetricGrain, ui.FieldMetricPlan,
		ui.FieldMetricDimension, ui.FieldMetricValues, ui.FieldMetricKind, ui.FieldMetricValue, ui.FieldMetricCurrency, ui.FieldMetricPercent,
		ui.FieldMetricPeriods}
	metricAPIFields = map[string]string{"name": ui.FieldMetricName, "metric": ui.FieldMetricMetric, "company": ui.FieldMetricCompany,
		"grain": ui.FieldMetricGrain, "plan_category": ui.FieldMetricPlan, "condition.kind": ui.FieldMetricKind,
		"condition.value": ui.FieldMetricValue, "condition.currency": ui.FieldMetricCurrency, "condition.percent": ui.FieldMetricPercent,
		"condition.periods": ui.FieldMetricPeriods}
)

// metricMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not set watchers, the
// page that says so with 403 and no form.
func (s *Server) metricMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permMetricWrite) {
		s.render(w, r, http.StatusForbidden, ui.MetricWatcherFormPage(s.page(i18n.MetricNewTitle, ui.MetricWatchersPath, p, m),
			ui.MetricWatcherForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// metricNew is the form of a new watcher, by month and above a value
// until the person chooses otherwise.
func (s *Server) metricNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.metricMay(w, r, p)
	if !ok {
		return
	}
	f := ui.MetricWatcherForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{ui.FieldMetricGrain: "month", ui.FieldMetricKind: "above"}}
	s.metricPicks(r.Context(), m, &f)
	s.render(w, r, http.StatusOK, ui.MetricWatcherFormPage(s.page(i18n.MetricNewTitle, ui.MetricWatchersPath, p, m), f))
}

// metricCreate sets the watcher: done, its page says so; refused, the
// form says why, beside the fields the API names, and keeps what was
// typed.
func (s *Server) metricCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewMetricWatcherPath, i18n.MetricBack)
	if !ok {
		return
	}
	m, ok := s.metricMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.MetricWatcherForm{CSRF: p.CSRF, Key: key, Values: metricTyped(r.PostForm)}
	body, errs := metricBody(f.Values, localeOf(ctx))
	shell := s.page(i18n.MetricNewTitle, ui.MetricWatchersPath, p, m)
	if f.Errors = errs; len(errs) > 0 {
		s.metricPicks(ctx, m, &f)
		s.render(w, r, http.StatusUnprocessableEntity, ui.MetricWatcherFormPage(shell, f))
		return
	}
	res, err := s.API.CreateMetricWatcher(ctx, body, gen.CreateMetricWatcherParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MetricWatcherHeaders); ok {
		http.Redirect(w, r, metricDonePath(ui.MetricWatcherPath(got.Response.ID.String()), "created"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMetricWatcher", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.MetricProblems, i18n.MetricCreateRefused, prob, m), uuid.NewString()
		why := ui.FormSaid{Key: i18n.MetricProblems[prob.Code], Code: prob.Code}
		for _, fe := range prob.Errors {
			if name, ok := metricAPIFields[fe.Field]; ok {
				f.Errors[name] = why
			} else if strings.HasPrefix(fe.Field, "filters") {
				f.Errors[ui.FieldMetricDimension] = why
			}
		}
		s.metricPicks(ctx, m, &f)
		s.render(w, r, int(prob.Status), ui.MetricWatcherFormPage(shell, f))
	}
}

// metricTyped is what the form sent, each field trimmed and a currency or
// a plan's code in capitals, as the API keeps them.
func metricTyped(sent url.Values) map[string]string {
	out := make(map[string]string, len(metricFormFields))
	for _, name := range metricFormFields {
		out[name] = strings.TrimSpace(sent.Get(name))
	}
	out[ui.FieldMetricCurrency] = strings.ToUpper(out[ui.FieldMetricCurrency])
	out[ui.FieldMetricPlan] = strings.ToUpper(out[ui.FieldMetricPlan])
	return out
}

// metricBody is the watcher the form asks for, and what is wrong with
// what was typed, by field.
func metricBody(v map[string]string, loc i18n.Locale) (*gen.MetricWatcherCreate, map[string]ui.FormSaid) {
	errs := map[string]ui.FormSaid{}
	fail := func(field string, k i18n.Key) { errs[field] = ui.FormSaid{Key: k} }
	b := &gen.MetricWatcherCreate{Name: v[ui.FieldMetricName], Metric: v[ui.FieldMetricMetric], Grain: v[ui.FieldMetricGrain]}
	if n := utf8.RuneCountInString(b.Name); n == 0 || n > metricMaxName {
		fail(ui.FieldMetricName, i18n.MetricNameNeeded)
	}
	if n := utf8.RuneCountInString(b.Metric); n == 0 || n > metricMaxMetric {
		fail(ui.FieldMetricMetric, i18n.MetricMetricNeeded)
	}
	if b.Grain != "month" && b.Grain != "year" {
		fail(ui.FieldMetricGrain, i18n.MetricGrainNeeded)
	}
	setString(&b.Company, v[ui.FieldMetricCompany])
	if plan := v[ui.FieldMetricPlan]; plan != "" && !metricPlanShape.MatchString(plan) {
		fail(ui.FieldMetricPlan, i18n.MetricPlanInvalid)
	} else {
		setString(&b.PlanCategory, plan)
	}
	b.Filters = metricFilterOf(v, fail)
	b.Condition = metricConditionOf(v, loc, fail)
	return b, errs
}

// metricFilterOf is the form's one filter: the dimension's values, typed
// separated by commas; none when neither is typed.
func metricFilterOf(v map[string]string, fail func(string, i18n.Key)) []gen.AnalyticsFilter {
	var values []string
	for _, x := range strings.Split(v[ui.FieldMetricValues], ",") {
		if x = strings.TrimSpace(x); x != "" {
			values = append(values, x)
		}
	}
	dim := v[ui.FieldMetricDimension]
	switch {
	case dim == "" && len(values) == 0:
		return []gen.AnalyticsFilter{}
	case dim == "":
		fail(ui.FieldMetricDimension, i18n.MetricDimensionNeeded)
	case len(values) == 0:
		fail(ui.FieldMetricValues, i18n.MetricValuesNeeded)
	}
	return []gen.AnalyticsFilter{{Dim: dim, Op: "in", Values: values}}
}

// metricConditionOf is the condition chosen with exactly its settings:
// a value (and the currency of a money metric's) above or below which,
// or the percentage of a change or a deviation, and the periods a
// deviation averages.
func metricConditionOf(v map[string]string, loc i18n.Locale, fail func(string, i18n.Key)) gen.MetricWatcherCondition {
	c := gen.MetricWatcherCondition{Kind: v[ui.FieldMetricKind]}
	switch c.Kind {
	case "above", "below":
		if value, ok := loc.Quantity(v[ui.FieldMetricValue]); ok {
			c.Value = gen.NewOptString(value)
		} else {
			fail(ui.FieldMetricValue, i18n.MetricValueInvalid)
		}
		if cur := v[ui.FieldMetricCurrency]; cur != "" && !metricCurrencyShape.MatchString(cur) {
			fail(ui.FieldMetricCurrency, i18n.MetricCurrencyInvalid)
		} else {
			setString(&c.Currency, cur)
		}
	case "change", "deviation":
		if pct, ok := loc.Quantity(v[ui.FieldMetricPercent]); ok && metricPercentShape.MatchString(pct) {
			c.Percent = gen.NewOptString(pct)
		} else {
			fail(ui.FieldMetricPercent, i18n.MetricPercentInvalid)
		}
		if c.Kind == "deviation" {
			if n, err := strconv.ParseInt(v[ui.FieldMetricPeriods], 10, 32); err == nil && n >= 1 && n <= metricMaxPeriods {
				c.Periods = gen.NewOptInt32(int32(n))
			} else {
				fail(ui.FieldMetricPeriods, i18n.MetricPeriodsInvalid)
			}
		}
	default:
		fail(ui.FieldMetricKind, i18n.MetricKindNeeded)
	}
	return c
}

// metricPicks are the form's choices (metricChoices) and its pick lists
// (ADR-0087): the tenant's plan categories and the currencies, each a
// drop-down; a tenant without a plan category leaves its field typed.
func (s *Server) metricPicks(ctx context.Context, m me, f *ui.MetricWatcherForm) {
	s.metricChoices(ctx, m, f)
	f.Plans = listedOrTyped(s.lookupList(ctx, m, ui.LookupPlanVersion, uuid.Nil))
	f.Currencies = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
}

// metricChoices are the form's choices: the model's metrics and
// dimensions, and the companies by code; each nil when it could not be
// read (logged), so the form asks for it typed; without the model the
// metric is chosen from the metrics' pick list by a person who reads it
// (ADR-0087, lane lks). It answers the
// companies read, by id (nil when they could not be).
func (s *Server) metricChoices(ctx context.Context, m me, f *ui.MetricWatcherForm) map[uuid.UUID]gen.LegalEntity {
	model, ok := listed[*gen.AnalyticsModel](ctx, s, m, permSpendAnalytics, "getAnalyticsModel", func() (any, error) {
		return s.API.GetAnalyticsModel(ctx, gen.GetAnalyticsModelParams{})
	})
	if ok {
		f.Metrics, f.Dimensions = metricEntries(model.Model["metrics"]), metricEntries(model.Model["dimensions"])
	} else {
		f.MetricList = listedOrTyped(s.lookupList(ctx, m, ui.LookupMetric, uuid.Nil))
	}
	entities := s.entities(ctx, m)
	if entities != nil {
		f.Companies = []ui.Option{}
		for _, e := range entities {
			f.Companies = append(f.Companies, ui.Option{Value: e.Code, Text: codeName(e.Code, e.Name)})
		}
		slices.SortFunc(f.Companies, func(a, b ui.Option) int { return strings.Compare(a.Value, b.Value) })
	}
	return entities
}

// modelNamed is a metric or a dimension of the governed model by its
// name and label.
type modelNamed struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// modelSection is a model section's metrics or dimensions, in the
// model's order; the error says why the section is not a list of them
// (missing, or of another shape).
func modelSection(section []byte) ([]modelNamed, error) {
	var out []modelNamed
	if err := json.Unmarshal(section, &out); err != nil {
		return nil, fmt.Errorf("web: the analytics model's section: %w", err)
	}
	return out, nil
}

// metricEntries are a model section's metrics or dimensions as choices,
// each by its label and name, in the model's order; nil when the section
// is not a list of them.
func metricEntries(section jx.Raw) []ui.Option {
	entries, err := modelSection(section)
	if err != nil {
		// A model whose section is missing or of another shape offers no
		// choice: the form asks for the name typed, and the API checks it.
		return nil
	}
	out := make([]ui.Option, 0, len(entries))
	for _, e := range entries {
		out = append(out, ui.Option{Value: e.Name, Text: codeName(e.Label, "("+e.Name+")")})
	}
	return out
}
