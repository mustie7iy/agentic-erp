package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MetricWatcherFormPage is the form of a new metric watcher
// (createMetricWatcher, ADR-0077 §1): its name, the governed metric, one
// company or every one, the period, a filter on one of the metric's
// dimensions, and one condition with exactly its settings. A person who
// may not set watchers gets the page saying so in place of the form.
func MetricWatcherFormPage(s Shell, f MetricWatcherForm) templ.Component {
	return Screen(s, metricWatcherFormPage(f))
}

// metricWatcherFormPage fills the page, under the watchers in the
// breadcrumb.
func metricWatcherFormPage(f MetricWatcherForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.MetricNewTitle), Sub: ds.M(i18n.MetricNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MetricTitle), Href: MetricWatchersPath}, {Label: ds.M(i18n.MetricNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.MetricBarredTitle, i18n.MetricBarred)
	}
	what, wrongWhat := saidWrong(f.Values, f.Errors, metricWhatFields(f))
	filter, wrongFilter := saidWrong(f.Values, f.Errors, metricFilterFields(f))
	cond, wrongCond := saidWrong(f.Values, f.Errors, metricConditionFields(f))
	form := ds.Form{ID: "metric-form", Action: NewMetricWatcherPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.MetricWhatTitle), Fields: what}, {Title: ds.M(i18n.MetricFilterTitle), Help: ds.M(i18n.MetricFilterHelp),
			Fields: filter}, {Title: ds.M(i18n.MetricConditionTitle), Help: ds.M(i18n.MetricConditionHelp), Fields: cond}},
		Actions: formActions(i18n.MetricCreate, "metric-save", i18n.MetricBack, MetricWatchersPath)}
	if wrong := append(append(wrongWhat, wrongFilter...), wrongCond...); len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "metric-errors", Title: ds.M(i18n.MetricFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// metricChoice is a field offered as a choice of what could be read, the
// value typed marked; typed as a code when nothing could be read.
func metricChoice(field ds.Field, choices []Option, value string, first ds.Option) ds.Field {
	if choices == nil {
		field.Code, field.Attrs = true, templ.Attributes{"autocomplete": "off", "translate": "no"}
		return field
	}
	field.Kind, field.Options = ds.SelectField, []ds.Option{first}
	for _, c := range choices {
		field.Options = append(field.Options, ds.Option{Value: c.Value, Label: ds.Raw(c.Text), Selected: c.Value == value})
	}
	return field
}

// metricWhatFields are what the watcher watches: its name, the metric,
// the company, the period and a plan's category, chosen from the
// tenant's plan categories.
func metricWhatFields(f MetricWatcherForm) []ds.Field {
	grain := f.Values[FieldMetricGrain]
	return []ds.Field{
		{ID: "metric-name", Name: FieldMetricName, Label: ds.M(i18n.MetricName), Required: true, Wide: true},
		metricListed(metricChoice(ds.Field{ID: "metric-metric", Name: FieldMetricMetric, Label: ds.M(i18n.MetricMetric), Help: ds.M(i18n.MetricMetricHelp),
			Required: true}, f.Metrics, f.Values[FieldMetricMetric], ds.Option{Label: ds.M(i18n.MetricChoose)}), f.Metrics, f.MetricList, f.Values[FieldMetricMetric], false),
		metricChoice(ds.Field{ID: "metric-company", Name: FieldMetricCompany, Label: ds.M(i18n.MetricCompany), Help: ds.M(i18n.MetricCompanyHelp),
			Optional: true}, f.Companies, f.Values[FieldMetricCompany], ds.Option{Label: ds.M(i18n.MetricEveryCompany)}),
		{Kind: ds.SelectField, ID: "metric-grain", Name: FieldMetricGrain, Label: ds.M(i18n.MetricGrain), Required: true,
			Options: []ds.Option{{Value: "month", Label: ds.M(i18n.MetricGrainMonth), Selected: grain != "year"},
				{Value: "year", Label: ds.M(i18n.MetricGrainYear), Selected: grain == "year"}}},
		listedField(rehinted(ds.Field{ID: "metric-plan", Name: FieldMetricPlan, Label: ds.M(i18n.MetricPlan), Help: ds.M(i18n.MetricPlanHelp), Optional: true,
			Code: true, Attrs: templ.Attributes{"autocomplete": "off"}}, f.Plans, i18n.MetricPlanPick), f.Plans.Choose(f.Values[FieldMetricPlan], true, "")),
	}
}

// metricFilterFields are the one filter the form offers: a dimension and
// the values it is one of.
func metricFilterFields(f MetricWatcherForm) []ds.Field {
	return []ds.Field{
		metricChoice(ds.Field{ID: "metric-dimension", Name: FieldMetricDimension, Label: ds.M(i18n.MetricDimension), Optional: true}, f.Dimensions,
			f.Values[FieldMetricDimension], ds.Option{Label: ds.M(i18n.MetricNoFilter)}),
		{ID: "metric-values", Name: FieldMetricValues, Label: ds.M(i18n.MetricValues), Help: ds.M(i18n.MetricValuesHelp), Optional: true, Wide: true,
			Attrs: templ.Attributes{"autocomplete": "off"}},
	}
}

// metricConditionFields are the condition's kind and every setting a kind
// may take; the help says which kind takes which.
func metricConditionFields(f MetricWatcherForm) []ds.Field {
	kind := f.Values[FieldMetricKind]
	kinds := []ds.Option{}
	for _, k := range []struct {
		value string
		label i18n.Key
	}{{"above", i18n.MetricKindAbove}, {"below", i18n.MetricKindBelow}, {"change", i18n.MetricKindChange}, {"deviation", i18n.MetricKindDeviation}} {
		kinds = append(kinds, ds.Option{Value: k.value, Label: ds.M(k.label), Selected: k.value == kind})
	}
	numeric := templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}
	return []ds.Field{
		{Kind: ds.SelectField, ID: "metric-kind", Name: FieldMetricKind, Label: ds.M(i18n.MetricKind), Required: true, Options: kinds},
		{ID: "metric-value", Name: FieldMetricValue, Label: ds.M(i18n.MetricValue), Help: ds.M(i18n.MetricValueHelp), Attrs: numeric},
		listedField(ds.Field{ID: "metric-currency", Name: FieldMetricCurrency, Label: ds.M(i18n.MetricCurrency), Help: ds.M(i18n.MetricCurrencyHelp),
			Code: true, Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "3"}}, f.Currencies.Choose(f.Values[FieldMetricCurrency], true, "")),
		{ID: "metric-percent", Name: FieldMetricPercent, Label: ds.M(i18n.MetricPercent), Help: ds.M(i18n.MetricPercentHelp), Attrs: numeric},
		{ID: "metric-periods", Name: FieldMetricPeriods, Label: ds.M(i18n.MetricPeriods), Help: ds.M(i18n.MetricPeriodsHelp),
			Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}},
	}
}
