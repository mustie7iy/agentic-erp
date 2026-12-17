package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// UserGrantFormPage is the form that grants a principal a role
// (createRoleAssignment) or a company (createCompanyAccess) for a period:
// from today or a later day, open or until a day. A person who may not
// manage access gets the page saying so in place of the form.
func UserGrantFormPage(s Shell, f UserGrantForm) templ.Component {
	return Screen(s, userGrantFormPage(f))
}

// userGrantTexts are a grant's form's texts: a role's or a company's.
func userGrantTexts(role bool) (title, lead, field, choose i18n.Key) {
	if role {
		return i18n.UserRoleNewTitle, i18n.UserRoleNewLead, i18n.UserRole, i18n.UserRoleChoose
	}
	return i18n.UserCompanyNewTitle, i18n.UserCompanyNewLead, i18n.UserCompany, i18n.UserCompanyChoose
}

// userGrantCrumbs are a grant's or an end's breadcrumb: the principals,
// the principal and the form.
func userGrantCrumbs(person, back string, title i18n.Key) ds.Breadcrumb {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.UserTitle), Href: UsersPath}}
	if back != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(person), Href: back})
	}
	return append(crumbs, ds.Crumb{Label: ds.M(title)})
}

// userGrantFormPage fills the page.
func userGrantFormPage(f UserGrantForm) templ.Component {
	title, lead, label, choose := userGrantTexts(f.Role)
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Breadcrumb: userGrantCrumbs(f.Person, f.Back, title)}
	if f.Barred {
		return barredPage(header, i18n.UserBarredTitle, i18n.UserBarred)
	}
	header.Sub = ds.Raw(f.Person)
	name := FieldCompany
	if f.Role {
		name = FieldUserRole
	}
	what := ds.Field{Kind: ds.SelectField, ID: "user-grant-what", Name: name, Label: ds.M(label), Required: true}
	if f.Options == nil {
		what.Kind, what.Help, what.Code = ds.TextField, ds.M(i18n.UserGrantTyped), true
	} else {
		what.Options = []ds.Option{{Label: ds.M(choose)}}
		for _, o := range f.Options {
			what.Options = append(what.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected})
		}
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{what,
		{Kind: ds.DateField, ID: "user-grant-from", Name: FieldUserFrom, Label: ds.M(i18n.UserFrom), Help: ds.M(i18n.UserFromHelp), Optional: true},
		{Kind: ds.DateField, ID: "user-grant-to", Name: FieldUserTo, Label: ds.M(i18n.UserUntil), Help: ds.M(i18n.UserUntilHelp), Optional: true}})
	form := ds.Form{ID: "user-grant-form", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(lead), Fields: fields}},
		Actions:  formActions(i18n.UserGrantButton, "user-grant-save", i18n.UserBackOne, f.Back)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "user-grant-errors", Title: ds.M(i18n.UserFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "user-grant-kept", orderEntryNotice(false, f.Refusal)), Form: form}
}

// UserEndFormPage is the form that ends a principal's role or company
// grant (endRoleAssignment, endCompanyAccess) on a day, today or later,
// from which it no longer holds: a danger, said in its help. A grant that
// has ended has no form; a person who may not manage access gets the page
// saying so.
func UserEndFormPage(s Shell, f UserEndForm) templ.Component {
	return Screen(s, userEndFormPage(f))
}

// userEndFormPage fills the page: the grant's facts, then its form.
func userEndFormPage(f UserEndForm) templ.Component {
	title, label := i18n.UserCompanyEndTitle, i18n.UserCompany
	if f.Role {
		title, label = i18n.UserRoleEndTitle, i18n.UserRole
	}
	header := ds.PageHeader{Title: ds.M(title), Breadcrumb: userGrantCrumbs(f.Person, f.Back, title)}
	if f.Barred {
		return barredPage(header, i18n.UserBarredTitle, i18n.UserBarred)
	}
	header.Sub = ds.Raw(f.Person)
	header.Status = userGrantState(f.Grant.State)
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(label), Value: userGrantName(f.Grant)}, {Label: ds.M(i18n.UserFrom), Value: ds.Date(f.Grant.From)},
		{Label: ds.M(i18n.UserUntil), Value: userUntil(f.Grant)}}}
	p := ds.DocumentPage{Header: header, Notice: keptNotice(f.Kept, "user-end-kept", orderEntryNotice(false, f.Refusal))}
	if f.Ended {
		p.Body = ds.Message{ID: "user-ended", Title: ds.M(i18n.UserEndedTitle), Body: ds.M(i18n.UserEnded)}
		return p
	}
	until := ds.Field{Kind: ds.DateField, ID: "user-end-until", Name: FieldUserTo, Label: ds.M(i18n.UserEndUntil), Value: f.Until, Required: true}
	if f.UntilError != (FormSaid{}) {
		until.Error = formSaid(f.UntilError)
	}
	p.Body = ds.Form{ID: "user-end-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(title), Help: ds.M(i18n.UserEndHint), Fields: []ds.Field{until}}},
		Actions:  dangerActions(i18n.UserEndButton, "user-end-save", i18n.UserBackOne, f.Back)}
	return p
}
