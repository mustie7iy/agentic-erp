package ui

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GrcControlChoice is a value of one of the contract's open enumerations
// a form offers, with its words.
type GrcControlChoice struct {
	Value string
	Label i18n.Key
}

// The values the lane's forms offer, in the contract's order, and the
// words of each: a control's frequency and nature, a test's result, a
// sign-off's conclusion and a link's kind. The lists and the pages read
// other values the API may add as they are (Label.Raw).
var (
	GrcControlFrequencies = []GrcControlChoice{{"continuous", i18n.GrcControlFreqContinuous}, {"daily", i18n.GrcControlFreqDaily},
		{"weekly", i18n.GrcControlFreqWeekly}, {"monthly", i18n.GrcControlFreqMonthly}, {"quarterly", i18n.GrcControlFreqQuarterly},
		{"yearly", i18n.GrcControlFreqYearly}, {"ad_hoc", i18n.GrcControlFreqAdHoc}}
	GrcControlNatures     = []GrcControlChoice{{"manual", i18n.GrcControlManual}, {"automated", i18n.GrcControlAutomated}}
	GrcControlResults     = []GrcControlChoice{{"passed", i18n.GrcControlPassed}, {"failed", i18n.GrcControlFailedResult}}
	GrcControlConclusions = []GrcControlChoice{{"effective", i18n.GrcControlEffective},
		{"effective_with_exceptions", i18n.GrcControlWithExceptions}, {"not_effective", i18n.GrcControlNotEffective}}
	GrcControlKinds = []GrcControlChoice{{"permission", i18n.GrcControlKindPermission}, {"sod_rule", i18n.GrcControlKindSodRule},
		{"configuration_path", i18n.GrcControlKindPath}}
)

// grcControlSelect is a select of the choices, the one typed selected;
// a field the form must have, with a first option that chooses none. A
// value the choices do not hold (one the API added since) is offered as
// it is, selected, so an edit keeps it.
func grcControlSelect(id, name string, label i18n.Key, choices []GrcControlChoice, values map[string]string, errs map[string]i18n.Key) ds.Field {
	opts := []ds.Option{{Label: ds.M(i18n.GrcControlChoose)}}
	for _, c := range choices {
		opts = append(opts, ds.Option{Value: c.Value, Label: ds.M(c.Label), Selected: values[name] == c.Value})
	}
	if v := values[name]; v != "" && !slices.ContainsFunc(choices, func(c GrcControlChoice) bool { return c.Value == v }) {
		opts = append(opts, ds.Option{Value: v, Label: ds.Raw(v), Selected: true})
	}
	return centerSaid(values, errs, ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label), Required: true, Options: opts})
}

// grcControlOptions are a select's options as the handler chose them
// (people, rules: data), the one typed selected, after one that chooses
// none.
func grcControlOptions(options []Option, chosen string) []ds.Option {
	out := []ds.Option{{Label: ds.M(i18n.GrcControlChoose)}}
	for _, o := range options {
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected || o.Value == chosen})
	}
	return out
}

// grcControlFormBody is a form page's form of the sections: its errors'
// summary, its key (and ETag), the way back.
func grcControlFormBody(id, action, csrf string, hidden []ds.Hidden, fields []ds.Field, errs map[string]i18n.Key, submit i18n.Key,
	back string) ds.Form {
	sections := []ds.Section{{Fields: fields}}
	return ds.Form{ID: id, Action: action, CSRF: csrf, Hidden: hidden, Sections: sections, Errors: centerErrors(sections, errs),
		Actions: formActions(submit, id+"-save", grcControlBackOf(back), back)}
}

// grcControlBackOf is the words of the way back: to the list from a new
// control's form, to the control from the rest.
func grcControlBackOf(back string) i18n.Key {
	if back == GrcControlsPath {
		return i18n.GrcControlBackList
	}
	return i18n.GrcControlBack
}

// grcControlCrumbs are a control's form's breadcrumb: the library, the
// control, the form.
func grcControlCrumbs(id, controlCode string, title i18n.Key) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.GrcControlTitle), Href: GrcControlsPath}, {Label: ds.Raw(controlCode), Href: GrcControlPath(id)},
		{Label: ds.M(title)}}
}

// grcControlBarred is a form's page for a person without its write's
// permission, under the library and the form's title.
func grcControlBarred(title, lead, body i18n.Key) ds.DocumentPage {
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.GrcControlTitle), Href: GrcControlsPath},
		{Label: ds.M(title)}}}
	return barredPage(header, i18n.GrcControlBarredTitle, body)
}

// GrcControlFormPage is a control's form (createControl, or updateControl
// at the control's ETag): a new control's code, which never changes
// after; its objective, process, owner (an active person), frequency,
// nature and the tenant's own framework references, one a line. A person
// who may not write the library gets the page saying so.
func GrcControlFormPage(s Shell, f GrcControlForm) templ.Component {
	return Screen(s, grcControlFormPage(f))
}

// grcControlFormPage fills the page.
func grcControlFormPage(f GrcControlForm) templ.Component {
	title, lead := i18n.GrcControlNewTitle, i18n.GrcControlNewLead
	if f.Edit {
		title, lead = i18n.GrcControlEditTitle, i18n.GrcControlEditLead
	}
	if f.Barred {
		return grcControlBarred(title, lead, i18n.GrcControlBarredWrite)
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead)}
	action, back, hidden := NewGrcControlPath, GrcControlsPath, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	var fields []ds.Field
	if f.Edit {
		action, back, hidden = GrcControlEditPath(f.ID), GrcControlPath(f.ID), sentHidden(f.ETag, f.Key)
		header.Breadcrumb = grcControlCrumbs(f.ID, f.Code, title)
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlCode), Value: code(f.Code)}}}
	} else {
		header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.GrcControlTitle), Href: GrcControlsPath}, {Label: ds.M(title)}}
		fields = append(fields, centerSaid(f.Values, f.Errors, ds.Field{ID: "grccontrol-code", Name: FieldGrcControlCode,
			Label: ds.M(i18n.GrcControlCode), Help: ds.M(i18n.GrcControlCodeHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off"}}))
	}
	fields = append(fields,
		centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "grccontrol-objective", Name: FieldGrcControlObjective,
			Label: ds.M(i18n.GrcControlObjective), Help: ds.M(i18n.GrcControlObjectiveHint), Required: true, Wide: true}),
		centerSaid(f.Values, f.Errors, ds.Field{ID: "grccontrol-process", Name: FieldGrcControlProcess, Label: ds.M(i18n.GrcControlProcess),
			Help: ds.M(i18n.GrcControlProcessHint), Required: true}),
		msgError(ds.Field{Kind: ds.SelectField, ID: "grccontrol-owner", Name: FieldGrcControlOwner, Label: ds.M(i18n.GrcControlOwner),
			Help: ds.M(i18n.GrcControlOwnerHint), Required: true, Options: grcControlOptions(f.Owners, f.Values[FieldGrcControlOwner])},
			f.Errors[FieldGrcControlOwner]),
		grcControlSelect("grccontrol-frequency", FieldGrcControlFrequency, i18n.GrcControlFrequency, GrcControlFrequencies, f.Values, f.Errors),
		grcControlSelect("grccontrol-nature", FieldGrcControlNature, i18n.GrcControlNature, GrcControlNatures, f.Values, f.Errors),
		centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "grccontrol-refs", Name: FieldGrcControlRefs,
			Label: ds.M(i18n.GrcControlRefsLabel), Help: ds.M(i18n.GrcControlRefsHint), Optional: true, Wide: true}))
	form := grcControlFormBody("grccontrol-form", action, f.CSRF, hidden, fields, f.Errors, i18n.GrcControlSave, back)
	return ds.FormPage{Header: header, Notice: accessRoleRefusal(f.Refusal), Form: form}
}

// GrcControlTestPage records a test of a control (createControlTest,
// human-only): its date, today or earlier, its result and a note of the
// evidence seen; the tester is the person. A test is never changed: a
// correction is another test. A person who may not test controls gets
// the page saying so.
func GrcControlTestPage(s Shell, f GrcControlTestForm) templ.Component {
	return Screen(s, grcControlTestPage(f))
}

// grcControlTestPage fills the page.
func grcControlTestPage(f GrcControlTestForm) templ.Component {
	if f.Barred {
		return grcControlBarred(i18n.GrcControlTestTitle, i18n.GrcControlTestLead, i18n.GrcControlBarredTest)
	}
	header := ds.PageHeader{Title: ds.M(i18n.GrcControlTestTitle), Sub: ds.M(i18n.GrcControlTestLead),
		Breadcrumb: grcControlCrumbs(f.ID, f.Code, i18n.GrcControlTestTitle),
		Facts:      ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlOne), Value: code(f.Code)}, {Label: ds.M(i18n.GrcControlObjective), Value: ds.Data(f.Objective)}}}}
	fields := []ds.Field{
		centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.DateField, ID: "grccontrol-tested-on", Name: FieldGrcControlTestedOn,
			Label: ds.M(i18n.GrcControlTestedOn), Required: true}),
		grcControlSelect("grccontrol-result", FieldGrcControlResult, i18n.GrcControlResult, GrcControlResults, f.Values, f.Errors),
		centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "grccontrol-note", Name: FieldGrcControlNote, Label: ds.M(i18n.GrcControlNote),
			Help: ds.M(i18n.GrcControlNoteHint), Required: true, Wide: true}),
	}
	form := grcControlFormBody("grccontrol-test-form", GrcControlTestPath(f.ID), f.CSRF, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, fields,
		f.Errors, i18n.GrcControlTestSave, GrcControlPath(f.ID))
	return ds.FormPage{Header: header, Notice: accessRoleRefusal(f.Refusal), Form: form}
}

// GrcControlSignOffPage signs a control off for a period
// (createControlSignOff, human-only): the period in the form the
// control's frequency gives, its current one unless an earlier is typed,
// the owner's conclusion and the comment it rests on. Only the owner the
// control names signs it off, which the API decides; the page says who
// that is. A person who may not sign controls off gets the page saying
// so.
func GrcControlSignOffPage(s Shell, f GrcControlSignOffForm) templ.Component {
	return Screen(s, grcControlSignOffPage(f))
}

// grcControlSignOffPage fills the page.
func grcControlSignOffPage(f GrcControlSignOffForm) templ.Component {
	if f.Barred {
		return grcControlBarred(i18n.GrcControlSignOffTitle, i18n.GrcControlSignOffLead, i18n.GrcControlBarredSignOff)
	}
	header := ds.PageHeader{Title: ds.M(i18n.GrcControlSignOffTitle), Sub: ds.M(i18n.GrcControlSignOffLead),
		Breadcrumb: grcControlCrumbs(f.ID, f.Code, i18n.GrcControlSignOffTitle),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlOne), Value: code(f.Code)}, {Label: ds.M(i18n.GrcControlObjective), Value: ds.Data(f.Objective)},
			{Label: ds.M(i18n.GrcControlOwner), Value: principal(f.Owner)}, {Label: ds.M(i18n.GrcControlPeriod), Value: code(f.Period)}}}}
	fields := []ds.Field{
		centerSaid(f.Values, f.Errors, ds.Field{ID: "grccontrol-period", Name: FieldGrcControlPeriod, Label: ds.M(i18n.GrcControlPeriodOne),
			Help: ds.M(i18n.GrcControlPeriodHint), Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"}}),
		grcControlSelect("grccontrol-conclusion", FieldGrcControlConclude, i18n.GrcControlConclusion, GrcControlConclusions, f.Values, f.Errors),
		centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "grccontrol-comment", Name: FieldGrcControlComment,
			Label: ds.M(i18n.GrcControlComment), Help: ds.M(i18n.GrcControlCommentHint), Required: true, Wide: true}),
	}
	form := grcControlFormBody("grccontrol-sign-off-form", GrcControlSignOffPath(f.ID), f.CSRF, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		fields, f.Errors, i18n.GrcControlSignOffSave, GrcControlPath(f.ID))
	return ds.FormPage{Header: header, Notice: grcControlOwnerNote(f.Refusal), Form: form}
}

// grcControlOwnerNote says that only the owner signs off, above the
// API's refusal when there is one.
func grcControlOwnerNote(r *Refusal) templ.Component {
	note := ds.Message{ID: "grccontrol-owner-note", Title: ds.M(i18n.GrcControlOwnerOnly)}
	if r == nil {
		return note
	}
	return ds.Group(note, RefusalMessage(*r))
}

// GrcControlLinkPage links a control to what enforces it in the product
// (createControlLink): a permission searched in the API's catalog
// (typed, with suggestions that are not the catalog, by a person who may
// not read it); one of the tenant's
// segregation-of-duties rules; or a path of the configuration that the
// active version has a value at. Only the chosen kind's field is sent.
// A person who may not write the library gets the page saying so.
func GrcControlLinkPage(s Shell, f GrcControlLinkForm) templ.Component {
	return Screen(s, grcControlLinkPage(f))
}

// grcControlLinkPage fills the page.
func grcControlLinkPage(f GrcControlLinkForm) templ.Component {
	if f.Barred {
		return grcControlBarred(i18n.GrcControlLinkTitle, i18n.GrcControlLinkLead, i18n.GrcControlBarredWrite)
	}
	header := ds.PageHeader{Title: ds.M(i18n.GrcControlLinkTitle), Sub: ds.M(i18n.GrcControlLinkLead),
		Breadcrumb: grcControlCrumbs(f.ID, f.Code, i18n.GrcControlLinkTitle),
		Facts:      ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlOne), Value: code(f.Code)}, {Label: ds.M(i18n.GrcControlObjective), Value: ds.Data(f.Objective)}}}}
	rule := ds.Field{Kind: ds.SelectField, ID: "grccontrol-rule", Name: FieldGrcControlRule, Label: ds.M(i18n.GrcControlKindSodRule),
		Help: ds.M(i18n.GrcControlRuleHint), Optional: true, Options: grcControlOptions(f.Rules, f.Values[FieldGrcControlRule])}
	if f.Rules == nil {
		rule = centerSaid(f.Values, nil, ds.Field{ID: "grccontrol-rule", Name: FieldGrcControlRule, Label: ds.M(i18n.GrcControlKindSodRule),
			Help: ds.M(i18n.GrcControlRuleTyped), Code: true, Optional: true, Attrs: templ.Attributes{"autocomplete": "off"}})
	}
	fields := []ds.Field{
		grcControlSelect("grccontrol-kind", FieldGrcControlKind, i18n.GrcControlLinkKind, GrcControlKinds, f.Values, f.Errors),
		searchField(centerSaid(f.Values, f.Errors, ds.Field{ID: "grccontrol-permission", Name: FieldGrcControlPerm, Label: ds.M(i18n.GrcControlKindPermission),
			Help: ds.M(i18n.GrcControlPermHint), Code: true, Optional: true, Attrs: templ.Attributes{"list": GrcControlPermSuggests, "autocomplete": "off"}}),
			f.Permissions, i18n.GrcControlPermPickHint),
		msgError(rule, f.Errors[FieldGrcControlRule]),
		centerSaid(f.Values, f.Errors, ds.Field{ID: "grccontrol-path", Name: FieldGrcControlPath, Label: ds.M(i18n.GrcControlKindPath),
			Help: ds.M(i18n.GrcControlPathHint), Code: true, Optional: true, Attrs: templ.Attributes{"autocomplete": "off"}}),
	}
	form := grcControlFormBody("grccontrol-link-form", GrcControlLinkPath(f.ID), f.CSRF, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, fields,
		f.Errors, i18n.GrcControlLinkSave, GrcControlPath(f.ID))
	form.Body = suggestionsUnless(f.Permissions, accessRoleSuggestionsOf(GrcControlPermSuggests, f.Suggested))
	return ds.FormPage{Header: header, Notice: accessRoleRefusal(f.Refusal), Form: form}
}

// accessRoleSuggestionsOf are the permission codes a code's field of the
// id suggests, data as they are.
func accessRoleSuggestionsOf(id string, codes []string) ds.Suggestions {
	s := accessRoleSuggestions(codes)
	s.ID = id
	return s
}
