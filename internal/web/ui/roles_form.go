package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AccessRoleFormPage is a role's form (createRole, or updateRole at the
// role's ETag): a new role's code, which never changes after, its name
// and description; an existing role's name and description. A person who
// may not manage access gets the page saying so in place of the form.
func AccessRoleFormPage(s Shell, f AccessRoleForm) templ.Component {
	return Screen(s, accessRoleFormPage(f))
}

// accessRoleFormPage fills the page, under the roles (and the role) in
// the breadcrumb.
func accessRoleFormPage(f AccessRoleForm) templ.Component {
	title, lead := i18n.AccessRoleNewTitle, i18n.AccessRoleNewLead
	if f.Edit {
		title, lead = i18n.AccessRoleEditTitle, i18n.AccessRoleEditLead
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AccessRoleTitle), Href: RolesPath}}}
	if f.Barred {
		header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.M(title)})
		return barredPage(header, i18n.AccessRoleBarredTitle, i18n.AccessRoleBarred)
	}
	action, back, hidden := NewRolePath, RolesPath, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	fields := []ds.Field{}
	if f.Edit {
		action, back, hidden = RoleEditPath(f.ID), RolePath(f.ID), sentHidden(f.ETag, f.Key)
		header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.Raw(f.Code), Href: back})
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AccessRoleCode), Value: code(f.Code)}}}
	} else {
		fields = append(fields, ds.Field{ID: "accessrole-code", Name: FieldAccessRoleCode, Label: ds.M(i18n.AccessRoleCode),
			Help: ds.M(i18n.AccessRoleCodeHint), Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"}})
	}
	header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.M(title)})
	fields = append(fields, ds.Field{ID: "accessrole-name", Name: FieldAccessRoleName, Label: ds.M(i18n.AccessRoleName), Required: true},
		ds.Field{Kind: ds.TextAreaField, ID: "accessrole-description", Name: FieldAccessRoleText, Label: ds.M(i18n.AccessRoleDescription),
			Help: ds.M(i18n.AccessRoleDescriptionHint), Optional: true, Wide: true})
	for i := range fields {
		fields[i] = centerSaid(f.Values, f.Errors, fields[i])
	}
	sections := []ds.Section{{Fields: fields}}
	form := ds.Form{ID: "accessrole-form", Action: action, CSRF: f.CSRF, Hidden: hidden, Sections: sections, Errors: centerErrors(sections, f.Errors),
		Actions: formActions(i18n.AccessRoleSave, "accessrole-save", i18n.AccessRoleBack, back)}
	return ds.FormPage{Header: header, Notice: accessRoleRefusal(f.Refusal), Form: form}
}

// accessRoleRefusal is the API's refusal as a form page's notice, none
// without one.
func accessRoleRefusal(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}

// accessRoleCrumbs are a role's form's breadcrumb: the roles, the role,
// the form.
func accessRoleCrumbs(id, roleCode string, title i18n.Key) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.AccessRoleTitle), Href: RolesPath}, {Label: ds.Raw(roleCode), Href: RolePath(id)}, {Label: ds.M(title)}}
}

// AccessRoleGrantPage grants a role a permission (grantRolePermission):
// its code, searched in the API's catalog (for a person who may not read
// the list: typed, with suggestions that are not the catalog), and
// its validity: from today unless a later day is typed, open-ended unless
// an end is. A person who may not manage access gets the page saying so.
func AccessRoleGrantPage(s Shell, f AccessRoleGrantForm) templ.Component {
	return Screen(s, accessRoleGrantPage(f))
}

// accessRoleGrantPage fills the page.
func accessRoleGrantPage(f AccessRoleGrantForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.AccessRoleGrantTitle), Sub: ds.M(i18n.AccessRoleGrantLead)}
	if f.Barred {
		header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.AccessRoleTitle), Href: RolesPath}, {Label: ds.M(i18n.AccessRoleGrantTitle)}}
		return barredPage(header, i18n.AccessRoleBarredTitle, i18n.AccessRoleBarred)
	}
	header.Breadcrumb = accessRoleCrumbs(f.ID, f.Code, i18n.AccessRoleGrantTitle)
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AccessRoleOne), Value: code(f.Code)}, {Label: ds.M(i18n.AccessRoleName), Value: ds.Data(f.Name)}}}
	fields := []ds.Field{
		accessRolePermField("accessrole-permission", FieldAccessRolePerm, i18n.AccessRolePermission, f.Permissions),
		{Kind: ds.DateField, ID: "accessrole-from", Name: FieldValidFrom, Label: ds.M(i18n.AccessRoleFrom), Help: ds.M(i18n.AccessRoleFromHint), Optional: true},
		{Kind: ds.DateField, ID: "accessrole-to", Name: FieldValidTo, Label: ds.M(i18n.AccessRoleTo), Help: ds.M(i18n.AccessRoleToHint), Optional: true},
	}
	for i := range fields {
		fields[i] = centerSaid(f.Values, f.Errors, fields[i])
	}
	sections := []ds.Section{{Fields: fields}}
	form := ds.Form{ID: "accessrole-grant-form", Action: RoleGrantPath(f.ID), CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Body:    suggestionsUnless(f.Permissions, accessRoleSuggestions(f.Suggested)),
		Actions: formActions(i18n.AccessRoleGrantSubmit, "accessrole-grant-save", i18n.AccessRoleBack, RolePath(f.ID))}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "accessrole-grant-kept", accessRoleRefusal(f.Refusal)), Form: form}
}

// accessRolePermField is a permission code's field: the search picker
// of the API's catalog; for a person who may not read it, the typed
// field that offers the suggestions and says that they are not the
// catalog.
func accessRolePermField(id, name string, label i18n.Key, permissions Lookup) ds.Field {
	return searchField(ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(i18n.AccessRolePermHint), Code: true, Required: true,
		Attrs: templ.Attributes{"list": AccessRolePermSuggests, "autocomplete": "off"}}, permissions, i18n.AccessRolePermPickHint)
}

// accessRoleSuggestions are the permission codes a code's field
// suggests, data as they are.
func accessRoleSuggestions(codes []string) ds.Suggestions {
	s := ds.Suggestions{ID: AccessRolePermSuggests, Options: make([]ds.Option, 0, len(codes))}
	for _, c := range codes {
		s.Options = append(s.Options, ds.Option{Value: c, Label: ds.Raw(c)})
	}
	return s
}

// AccessRoleEndPage ends one of a role's grants (endRolePermission at the
// grant's ETag): the grant's code and validity, and the day from which
// the role no longer grants it, today or later; nothing is deleted, and
// every holder of the role loses the permission from that day. Its
// button is the dangerous kind. A person who may not manage access gets
// the page saying so.
func AccessRoleEndPage(s Shell, f AccessRoleEndForm) templ.Component {
	return Screen(s, accessRoleEndPage(f))
}

// accessRoleEndPage fills the page.
func accessRoleEndPage(f AccessRoleEndForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.AccessRoleEndTitle), Sub: ds.M(i18n.AccessRoleEndLead)}
	if f.Barred {
		header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.AccessRoleTitle), Href: RolesPath}, {Label: ds.M(i18n.AccessRoleEndTitle)}}
		return barredPage(header, i18n.AccessRoleBarredTitle, i18n.AccessRoleBarred)
	}
	header.Breadcrumb = accessRoleCrumbs(f.ID, f.Code, i18n.AccessRoleEndTitle)
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AccessRoleOne), Value: code(f.Code)},
		{Label: ds.M(i18n.AccessRolePermission), Value: code(f.Permission)}, {Label: ds.M(i18n.AccessRoleFrom), Value: ds.Date(f.From)},
		{Label: ds.M(i18n.AccessRoleTo), Value: accessRoleEnd(f.To)}}}
	fields := []ds.Field{centerSaid(f.Values, f.Errors, ds.Field{Kind: ds.DateField, ID: "accessrole-end-to", Name: FieldValidTo,
		Label: ds.M(i18n.AccessRoleEndOn), Help: ds.M(i18n.AccessRoleEndOnHint), Required: true})}
	sections := []ds.Section{{Help: ds.M(i18n.AccessRoleEndWarning), Fields: fields}}
	form := ds.Form{ID: "accessrole-end-form", Action: RoleGrantEndPath(f.ID, f.Grant), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Actions: dangerActions(i18n.AccessRoleEndSubmit, "accessrole-end-save", i18n.AccessRoleBack, RolePath(f.ID))}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "accessrole-end-kept", accessRoleRefusal(f.Refusal)), Form: form}
}
