package ui

import (
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// UserFormPage is the form of a new principal (createPrincipal) or of a
// principal's change (updatePrincipal): its kind (a new one's only), name,
// e-mail, sign-in subject (a new one's only) and companies, and an agent's
// profile. A person who may not manage access gets the page saying so in
// place of the form.
func UserFormPage(s Shell, f UserForm) templ.Component {
	return Screen(s, userFormPage(f))
}

// userFormPage fills the page, under the principals in the breadcrumb.
func userFormPage(f UserForm) templ.Component {
	title, lead, submit := i18n.UserNewTitle, i18n.UserNewLead, i18n.UserCreate
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.UserTitle), Href: UsersPath}}
	if f.Edit {
		title, lead, submit = i18n.UserEditTitle, i18n.UserEditLead, i18n.UserSave
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Name), Href: f.Back})
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)})}
	if f.Barred {
		return barredPage(header, i18n.UserBarredTitle, i18n.UserBarred)
	}
	who, wrongWho := saidWrong(f.Values, f.Errors, userWhoFields(f))
	agent, wrongAgent := saidWrong(f.Values, f.Errors, userAgentFields(f))
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldUserKind, Value: f.Kind})
	}
	form := ds.Form{ID: "user-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.UserWhoTitle), Fields: who}},
		Actions:  formActions(submit, "user-save", i18n.UserBack, f.Back)}
	if !f.Edit || f.Kind == "agent" {
		form.Sections = append(form.Sections, ds.Section{Title: ds.M(i18n.UserAgentTitle), Help: ds.M(i18n.UserAgentHelp), Fields: agent})
	}
	if wrong := slices.Concat(wrongWho, wrongAgent); len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "user-errors", Title: ds.M(i18n.UserFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// userWhoFields are what every principal has: a new one's kind and
// sign-in subject, its name, e-mail and companies.
func userWhoFields(f UserForm) []ds.Field {
	var fields []ds.Field
	if !f.Edit {
		kinds := []ds.Option{}
		for _, k := range UserKinds {
			kinds = append(kinds, ds.Option{Value: k, Label: userKind(k), Selected: k == f.Values[FieldUserKind]})
		}
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "user-kind", Name: FieldUserKind, Label: ds.M(i18n.UserKind), Required: true,
			Options: kinds})
	}
	fields = append(fields, ds.Field{ID: "user-name", Name: FieldUserName, Label: ds.M(i18n.UserName), Required: true, Wide: true,
		Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "200"}},
		ds.Field{ID: "user-email", Name: FieldUserEmail, Label: ds.M(i18n.UserEmail), Optional: true,
			Attrs: templ.Attributes{"type": "email", "autocomplete": "off"}})
	if !f.Edit {
		fields = append(fields, ds.Field{ID: "user-subject", Name: FieldUserSubject, Label: ds.M(i18n.UserSubject), Help: ds.M(i18n.UserSubjectHelp),
			Optional: true, Code: true, Attrs: templ.Attributes{"autocomplete": "off"}})
	}
	return append(fields, ds.Field{Kind: ds.CheckboxField, ID: "user-all", Name: FieldUserAll, Label: ds.M(i18n.UserAllLabel),
		Help: ds.M(i18n.UserAllHelp), Checked: f.Values[FieldUserAll] == "true"})
}

// userAgentFields are an agent's profile: its autonomy, type, model,
// description and monthly budget.
func userAgentFields(f UserForm) []ds.Field {
	autonomy := []ds.Option{{Label: ds.M(i18n.UserChoose)}}
	for n := range 4 {
		v := strconv.Itoa(n)
		autonomy = append(autonomy, ds.Option{Value: v, Label: ds.Raw(v), Selected: v == f.Values[FieldUserAutonomy]})
	}
	types := []ds.Option{{Label: ds.M(i18n.UserNoType)}}
	for _, t := range UserAgentTypes {
		types = append(types, ds.Option{Value: t, Label: ds.Raw(t), Selected: t == f.Values[FieldUserAgentType]})
	}
	off := templ.Attributes{"autocomplete": "off"}
	return []ds.Field{
		{Kind: ds.SelectField, ID: "user-autonomy", Name: FieldUserAutonomy, Label: ds.M(i18n.UserAutonomy), Help: ds.M(i18n.UserAutonomyHelp),
			Options: autonomy},
		{Kind: ds.SelectField, ID: "user-agent-type", Name: FieldUserAgentType, Label: ds.M(i18n.UserAgentType), Optional: true, Options: types},
		picked(ds.Field{ID: "user-model", Name: FieldUserModel, Label: ds.M(i18n.UserModel), Help: ds.M(i18n.UserModelHelp), Code: true, Attrs: off},
			f.Models.Choose(f.Values[FieldUserModel], true, "")),
		{Kind: ds.TextAreaField, ID: "user-about", Name: FieldUserAbout, Label: ds.M(i18n.UserAbout), Wide: true},
		{ID: "user-budget", Name: FieldUserBudget, Label: ds.M(i18n.UserBudget), Optional: true,
			Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}},
		picked(ds.Field{ID: "user-currency", Name: FieldUserCurrency, Label: ds.M(i18n.UserCurrency), Optional: true, Code: true,
			Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "3"}}, f.Currencies.Choose(f.Values[FieldUserCurrency], true, "")),
	}
}
