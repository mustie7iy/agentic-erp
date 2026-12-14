package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewSavedReport is the new report's form (createReport): its title and
// question, the metrics and dimensions of its one query from the
// semantic model, the order of its rows and how many it keeps. The API
// runs the query once as the person and checks the report before it
// saves it (ADR-0076 §2). A person who may not save reports gets the page
// saying so in place of the form.
func NewSavedReport(s Shell, f SavedRepForm) templ.Component { return Screen(s, savedRepFormPage(f)) }

// savedRepFormPage fills the page, under the saved reports in the
// breadcrumb.
func savedRepFormPage(f SavedRepForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.SavedRepNewTitle), Sub: ds.M(i18n.SavedRepNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SavedRepTitle), Href: SavedReportsPath}, {Label: ds.M(i18n.SavedRepNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.SavedRepBarredTitle, i18n.SavedRepBarred)
	}
	if f.ModelError != nil {
		return ds.DocumentPage{Header: header, Notice: RefusalMessage(*f.ModelError)}
	}
	fields := []ds.Field{
		{ID: "savedrep-title", Name: FieldSavedRepTitle, Label: ds.M(i18n.SavedRepReportTitle), Required: true, Attrs: templ.Attributes{"maxlength": "200"}},
		{Kind: ds.TextAreaField, ID: "savedrep-question", Name: FieldSavedRepQuestion, Label: ds.M(i18n.SavedRepQuestion), Optional: true, Wide: true},
		{Kind: ds.SelectField, ID: "savedrep-order", Name: FieldSavedRepOrderBy, Label: ds.M(i18n.SavedRepOrderBy), Optional: true,
			Options: savedRepOrderOptions(f)},
		{ID: "savedrep-limit", Name: FieldSavedRepLimit, Label: ds.M(i18n.SavedRepLimit), Help: ds.M(i18n.SavedRepLimitHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	fields[2].Value = "" // a select is chosen by its options
	fields = append(fields, ds.Field{Kind: ds.CheckboxField, ID: "savedrep-desc", Name: FieldSavedRepDesc, Value: "true",
		Label: ds.M(i18n.SavedRepDesc), Checked: f.Values[FieldSavedRepDesc] == "true"})
	if _, bad := f.Errors[FieldSavedRepMetric]; bad {
		wrong = append([]ds.Link{{Label: ds.M(i18n.SavedRepMetrics), Href: "#savedrep-metrics"}}, wrong...)
	}
	form := ds.Form{ID: "savedrep-form", Action: NewSavedReportPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.SavedRepAboutTitle), Help: ds.M(i18n.SavedRepNewHelp), Fields: fields}},
		Body: ds.Group(savedRepChecks("savedrep-metrics", i18n.SavedRepMetrics, i18n.SavedRepMetricsHint, FieldSavedRepMetric, f.Metrics, f.Errors),
			savedRepChecks("savedrep-dimensions", i18n.SavedRepDimensions, i18n.SavedRepDimensionsHint, FieldSavedRepDimension, f.Dimensions, f.Errors)),
		Actions: formActions(i18n.SavedRepNewSubmit, "savedrep-save", i18n.SavedRepCancel, SavedReportsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "savedrep-errors", Title: ds.M(i18n.SavedRepFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// savedRepOrderOptions are what the rows may be ordered by: the API's
// order (none), else a metric or a dimension, the chosen one selected.
func savedRepOrderOptions(f SavedRepForm) []ds.Option {
	chosen := f.Values[FieldSavedRepOrderBy]
	out := []ds.Option{{Label: ds.M(i18n.SavedRepOrderNone)}}
	for _, m := range append(append([]SavedRepMetric{}, f.Metrics...), f.Dimensions...) {
		out = append(out, ds.Option{Value: m.Name, Label: ds.Raw(m.Label), Selected: m.Name == chosen})
	}
	return out
}

// savedRepChecks are the model's metrics or dimensions as boxes in a
// table, each by its label and name, with what is wrong said above them.
func savedRepChecks(id string, title, help i18n.Key, name string, items []SavedRepMetric, errs map[string]FormSaid) ds.Card {
	t := ds.Table{Caption: ds.M(title), Density: "compact", Columns: columns([]i18n.Key{title, i18n.SavedRepName}),
		Empty: ds.Empty{Icon: "data-trending", Title: ds.M(i18n.SavedRepModelEmpty)}}
	describedBy := ""
	parts := []templ.Component{ds.Note{Body: ds.M(help), Muted: true}}
	if said, bad := errs[name]; bad {
		describedBy = id + "-error"
		parts = append(parts, ds.Message{Tone: ds.Danger, ID: describedBy, Title: formSaid(said)})
	}
	for i, m := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Check{ID: id + "-" + strconv.Itoa(i), Name: name, Value: m.Name, Label: ds.Data(m.Label),
			Checked: m.Chosen, DescribedBy: describedBy}, ds.Code(m.Name)}})
	}
	return ds.Card{Title: ds.M(title), Body: ds.Region{ID: id, Stack: true, Body: ds.Group(append(parts, t)...)}}
}

// SavedRepSchedulePage is a report's schedule's form (scheduleReport):
// daily, weekly on a weekday or monthly on a day, dated in a company's
// time zone; the worker runs it as its owner and keeps each run.
func SavedRepSchedulePage(s Shell, f SavedRepScheduleForm) templ.Component {
	return Screen(s, savedRepSchedulePage(f))
}

// savedRepSchedulePage fills the page, under the report in the
// breadcrumb.
func savedRepSchedulePage(f SavedRepScheduleForm) templ.Component {
	header := savedRepFormHeader(f.ID, i18n.SavedRepScheduleTitle, i18n.SavedRepScheduleLead, f.Title)
	if f.Barred {
		return barredPage(header, i18n.SavedRepBarredTitle, i18n.SavedRepBarred)
	}
	chosen := f.Values[FieldSavedRepFrequency]
	frequencies := []ds.Option{{Value: "daily", Label: ds.M(i18n.SavedRepFreqDaily), Selected: chosen == "daily"},
		{Value: "weekly", Label: ds.M(i18n.SavedRepFreqWeekly), Selected: chosen == "weekly"},
		{Value: "monthly", Label: ds.M(i18n.SavedRepFreqMonthly), Selected: chosen == "monthly"}}
	weekdays := []ds.Option{{Label: ds.M(i18n.SavedRepWeekdayNone)}}
	for i, k := range savedRepWeekdays {
		v := strconv.Itoa(i + 1)
		weekdays = append(weekdays, ds.Option{Value: v, Label: ds.M(k), Selected: f.Values[FieldSavedRepWeekday] == v})
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "savedrep-frequency", Name: FieldSavedRepFrequency, Label: ds.M(i18n.SavedRepFrequency), Required: true,
			Options: frequencies},
		{Kind: ds.SelectField, ID: "savedrep-company", Name: FieldSavedRepCompany, Label: ds.M(i18n.SavedRepCompany), Help: ds.M(i18n.SavedRepCompanyHint),
			Required: true, Options: options(f.Companies)},
		{Kind: ds.SelectField, ID: "savedrep-weekday", Name: FieldSavedRepWeekday, Label: ds.M(i18n.SavedRepWeekday), Help: ds.M(i18n.SavedRepWeekdayHint),
			Options: weekdays},
		{ID: "savedrep-day", Name: FieldSavedRepDay, Label: ds.M(i18n.SavedRepDay), Help: ds.M(i18n.SavedRepDayHint), Attrs: templ.Attributes{"inputmode": "numeric"}},
	})
	for i := range fields[:3] {
		fields[i].Value = "" // a select is chosen by its options
	}
	if f.Companies == nil {
		fields[1] = savedRepTyped(fields[1], f.Values[FieldSavedRepCompany])
	}
	form := ds.Form{ID: "savedrep-schedule", Action: SavedRepPart(f.ID, SavedRepSchedule), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(i18n.SavedRepScheduleTitle), Help: ds.M(i18n.SavedRepScheduleHelp), Fields: fields}},
		Actions:  formActions(i18n.SavedRepScheduleSubmit, "savedrep-schedule-submit", i18n.SavedRepCancel, SavedReportPath(f.ID))}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "savedrep-errors", Title: ds.M(i18n.SavedRepFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// savedRepTyped is a choice the page could not offer (its options could
// not be read) as a field typed in, with what was typed.
func savedRepTyped(f ds.Field, value string) ds.Field {
	f.Kind, f.Options, f.Value, f.Code = ds.TextField, nil, value, true
	return f
}

// savedRepFormHeader is a report's form's header, under the report in the
// breadcrumb, its title among the facts.
func savedRepFormHeader(id string, title, lead i18n.Key, report string) ds.PageHeader {
	return ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SavedRepTitle), Href: SavedReportsPath}, {Label: ds.M(i18n.SavedRepOne), Href: SavedReportPath(id)},
			{Label: ds.M(title)}},
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SavedRepReportTitle), Value: ds.Data(report)}}}}
}

// SavedRepSharePage is the form that shares a report (createReportShare,
// a person's decision alone): with one person or one role, whose holders
// read it on the day they read; each reader sees only what their own
// access allows.
func SavedRepSharePage(s Shell, f SavedRepShareForm) templ.Component {
	return Screen(s, savedRepSharePage(f))
}

// savedRepSharePage fills the page, under the report in the breadcrumb.
func savedRepSharePage(f SavedRepShareForm) templ.Component {
	header := savedRepFormHeader(f.ID, i18n.SavedRepShareTitle, i18n.SavedRepShareLead, f.Title)
	if f.Barred {
		return barredPage(header, i18n.SavedRepBarredTitle, i18n.SavedRepBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "savedrep-person", Name: FieldSavedRepPerson, Label: ds.M(i18n.SavedRepSharePerson), Help: ds.M(i18n.SavedRepPersonHint),
			Options: append([]ds.Option{{Label: ds.M(i18n.SavedRepNobody)}}, options(f.People)...)},
		{Kind: ds.SelectField, ID: "savedrep-role", Name: FieldSavedRepRole, Label: ds.M(i18n.SavedRepShareRole), Help: ds.M(i18n.SavedRepRoleHint),
			Options: append([]ds.Option{{Label: ds.M(i18n.SavedRepNobody)}}, options(f.Roles)...)},
	})
	fields[0].Value, fields[1].Value = "", ""
	if f.People == nil {
		fields[0] = savedRepTyped(fields[0], f.Values[FieldSavedRepPerson])
		fields[0].Help = ds.M(i18n.SavedRepPersonTyped)
	}
	if f.Roles == nil {
		fields[1] = savedRepTyped(fields[1], f.Values[FieldSavedRepRole])
		fields[1].Help = ds.M(i18n.SavedRepRoleTyped)
	}
	form := ds.Form{ID: "savedrep-share", Action: NewSavedRepSharePath(f.ID), CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.SavedRepShareTitle), Help: ds.M(i18n.SavedRepShareHelp), Fields: fields}},
		Actions:  formActions(i18n.SavedRepShareSubmit, "savedrep-share-submit", i18n.SavedRepCancel, SavedReportPath(f.ID))}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "savedrep-errors", Title: ds.M(i18n.SavedRepFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}
