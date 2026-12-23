package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// An entry template saved from the new entry's form (createEntryTemplate)
// and changed on its page (updateEntryTemplate) (ADR-0056; lane scrclose,
// PO 2026-12-22).

// The template forms' paths and fields.
const (
	// NewEntryTemplatePath saves the new entry's form as a template: the
	// form's second button posts there.
	NewEntryTemplatePath = NewEntryPath + "/template"
	TemplateChange       = "change"
	FieldTemplateName    = "template_name"
	FieldFrequency       = "frequency"
	FieldDayOfMonth      = "day_of_month"
	FieldStartsOn        = "starts_on"
	FieldEndsOn          = "ends_on"
	FieldOccurrences     = "occurrences"
)

// TemplateChangeForm changes a template's name, reference, header text
// and schedule at its ETag with the form's own key; its lines are
// changed by saving a new template. Errors are by field name.
type TemplateChangeForm struct {
	Action, CSRF, ETag, Key string
	Name, Reference, Header string
	Frequency, Day          string
	Starts, Ends, Count     string
	Errors                  map[string]i18n.Key
}

// templateFrequencies are the schedule's frequencies the API names, in
// its order.
var templateFrequencies = []struct {
	value string
	label i18n.Key
}{{"monthly", i18n.ClearingFrequencyMonthly}, {"quarterly", i18n.ClearingFrequencyQuarterly}, {"yearly", i18n.ClearingFrequencyYearly}}

// templateChangeForm is the template's change, in a card of its own.
func templateChangeForm(f TemplateChangeForm) ds.ActionForm {
	field := func(fl ds.Field) ds.Field { return msgError(fl, f.Errors[fl.Name]) }
	frequencies := []ds.Option{{Value: "", Label: ds.M(i18n.TemplateNoSchedule), Selected: f.Frequency == ""}}
	known := f.Frequency == ""
	for _, fr := range templateFrequencies {
		known = known || fr.value == f.Frequency
		frequencies = append(frequencies, ds.Option{Value: fr.value, Label: ds.M(fr.label), Selected: fr.value == f.Frequency})
	}
	if !known {
		frequencies = append(frequencies, ds.Option{Value: f.Frequency, Label: ds.Raw(f.Frequency), Selected: true})
	}
	return ds.ActionForm{ID: "template-change", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.TemplateChangeTitle), Help: ds.M(i18n.TemplateChangeHelp),
		Fields: []ds.Field{
			field(ds.Field{ID: "template-name", Name: FieldTemplateName, Label: ds.M(i18n.ClearingTemplateName), Value: f.Name, Required: true}),
			field(ds.Field{ID: "template-change-reference", Name: FieldReference, Label: ds.M(i18n.EntryReference), Value: f.Reference, Optional: true}),
			field(ds.Field{ID: "template-change-header", Name: FieldHeaderText, Label: ds.M(i18n.EntryHeaderText), Value: f.Header, Optional: true,
				Wide: true}),
			field(ds.Field{Kind: ds.SelectField, ID: "template-frequency", Name: FieldFrequency, Label: ds.M(i18n.ClearingTemplateFrequency),
				Options: frequencies}),
			field(ds.Field{ID: "template-day", Name: FieldDayOfMonth, Label: ds.M(i18n.ClearingScheduleDay), Help: ds.M(i18n.TemplateDayHint), Value: f.Day,
				Attrs: templ.Attributes{"inputmode": "numeric"}}),
			field(ds.Field{Kind: ds.DateField, ID: "template-starts", Name: FieldStartsOn, Label: ds.M(i18n.ClearingScheduleStarts), Value: f.Starts}),
			field(ds.Field{Kind: ds.DateField, ID: "template-ends", Name: FieldEndsOn, Label: ds.M(i18n.ClearingScheduleEnds), Help: ds.M(i18n.TemplateEndsHint),
				Value: f.Ends, Optional: true}),
			field(ds.Field{ID: "template-occurrences", Name: FieldOccurrences, Label: ds.M(i18n.ClearingScheduleOccurrences),
				Help: ds.M(i18n.TemplateOccurrencesHint), Value: f.Count, Optional: true, Attrs: templ.Attributes{"inputmode": "numeric"}}),
		},
		Submit: ds.Button{Label: ds.M(i18n.TemplateChangeSubmit), Attrs: templ.Attributes{"id": "template-change-button"}}}
}

// entryTemplateSection is the new entry's template: its name, which the
// form's "Save as a template" button saves the entry under. It follows
// the lines, so the header's last field leads on to the first line.
func entryTemplateSection(f EntryForm) ds.Card {
	return ds.Card{Body: ds.Fieldset{Legend: ds.M(i18n.EntryTemplateSection), Fields: []ds.Field{entryField(f, ds.Field{ID: "entry-template-name",
		Name: FieldTemplateName, Label: ds.M(i18n.ClearingTemplateName), Help: ds.M(i18n.EntryTemplateNameHint), Value: f.TemplateName, Optional: true})}}}
}

// entryTemplateButton saves the form as a template, posting to its own
// address.
func entryTemplateButton() ds.Button {
	return ds.Button{Label: ds.M(i18n.EntryTemplateButton), Submit: true, Attrs: templ.Attributes{"id": "entry-template-button",
		"formaction": string(templ.URL(NewEntryTemplatePath)), "formmethod": "post"}}
}
