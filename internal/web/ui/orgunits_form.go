package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms of the org units (ADR-0003; ADR-0085's form template): a new
// unit (its company, kind, code, name, parent and a plant's region) and a
// unit's change (its name, parent and region; its company, kind and code
// are immutable). Each is a real form posting the CSRF token and its own
// idempotency key; the change posts the ETag it was opened at as
// If-Match, so a change made meanwhile is refused (412) rather than
// overwritten unseen. Every rule is the API's: a parent of the same
// company (tenancy.invalid_parent), a region of the company's country and
// for a plant alone (tenancy.invalid_region), a code not taken. A
// region is chosen from the company's tax jurisdictions (ADR-0087).

// NewOrgUnit is the form of a new org unit.
func NewOrgUnit(s Shell, f OrgUnitForm) templ.Component {
	return Screen(s, newOrgUnitPage(f))
}

// newOrgUnitPage fills the page: no form for a person who may not
// create org units.
func newOrgUnitPage(f OrgUnitForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrgUnitTitle), Href: OrgUnitsPath}, {Label: ds.M(i18n.OrgUnitNew)}},
		Title:      ds.M(i18n.OrgUnitNew), Sub: ds.M(i18n.OrgUnitNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.OrgUnitBarredTitle, i18n.OrgUnitBarred)
	}
	kinds := choices("", OrgUnitKinds, f.Values[FieldOrgUnitKind])
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "orgunit-new-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.OrgUnitCompanyChoose)}}, options(f.Companies)...)},
		{Kind: ds.SelectField, ID: "orgunit-new-kind", Name: FieldOrgUnitKind, Label: ds.M(i18n.OrgUnitKind), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.OrgUnitKindChoose)}}, kinds...)},
		{ID: "orgunit-new-code", Name: FieldOrgUnitCode, Label: ds.M(i18n.OrgUnitCode), Help: ds.M(i18n.OrgUnitCodeHint), Required: true, Code: true,
			Attrs: orgUnitCodeAttrs("10")},
		orgUnitNameField("orgunit-new-name"), orgUnitParentField("orgunit-new-parent", f),
		orgUnitRegionField("orgunit-new-region", f, "#orgunit-new-company")})
	form := ds.Form{ID: "orgunit-new", Action: NewOrgUnitPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Errors: orgUnitErrors(wrong), Sections: []ds.Section{{Title: ds.M(i18n.OrgUnitWhat), Fields: fields}},
		Actions: formActions(i18n.OrgUnitCreate, "orgunit-create", i18n.OrgUnitBack, OrgUnitsPath)}
	return ds.FormPage{Header: header, Notice: orgUnitRefusal(f.Refusal), Form: form}
}

// ChangeOrgUnit is the form that changes an org unit.
func ChangeOrgUnit(s Shell, f OrgUnitForm) templ.Component {
	return Screen(s, changeOrgUnitPage(f))
}

// changeOrgUnitPage fills the page under the unit's breadcrumb: no form
// for a person who may not change org units.
func changeOrgUnitPage(f OrgUnitForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrgUnitTitle), Href: OrgUnitsPath}, {Label: ds.Raw(f.Code), Href: f.Unit},
			{Label: ds.M(i18n.OrgUnitEditTitle)}},
		Title: ds.M(i18n.OrgUnitEditTitle), Code: f.Code, Sub: ds.M(i18n.OrgUnitEditLead),
	}
	if f.Barred {
		return barredPage(header, i18n.OrgUnitBarredTitle, i18n.OrgUnitBarredChange)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{orgUnitNameField("orgunit-name"), orgUnitParentField("orgunit-parent", f),
		orgUnitRegionField("orgunit-region", f, "")})
	form := ds.Form{ID: "orgunit-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Errors: orgUnitErrors(wrong),
		Sections: []ds.Section{{Title: ds.M(i18n.OrgUnitWhat), Fields: fields}},
		Actions:  formActions(i18n.OrgUnitSave, "orgunit-save", i18n.OrgUnitBackTo, f.Unit)}
	return ds.FormPage{Header: header, Notice: orgUnitRefusal(f.Refusal), Form: form}
}

// orgUnitNameField is a unit's name.
func orgUnitNameField(id string) ds.Field {
	return ds.Field{ID: id, Name: FieldOrgUnitName, Label: ds.M(i18n.OrgUnitName), Required: true, Wide: true,
		Attrs: templ.Attributes{"maxlength": "200"}}
}

// orgUnitParentField is the unit a unit belongs to, among the company's:
// none, or one of them.
func orgUnitParentField(id string, f OrgUnitForm) ds.Field {
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldOrgUnitParent, Label: ds.M(i18n.OrgUnitParent), Help: ds.M(i18n.OrgUnitParentHint),
		Optional: true, Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.OrgUnitParentNone)}}, options(f.Parents)...)}
}

// orgUnitRegionField is a plant's region, an ISO 3166-2 code: chosen
// from the tax jurisdictions of the unit's company, the list asked for
// again when the company's field (a selector; "" for a unit that has
// its company) changes. The API holds a region to the company's country
// and to a plant, whatever was chosen. A person who may not read the
// list, and a company whose tax codes name no jurisdiction, type it.
func orgUnitRegionField(id string, f OrgUnitForm, company string) ds.Field {
	field := ds.Field{ID: id, Name: FieldOrgUnitRegion, Label: ds.M(i18n.OrgUnitRegion), Help: ds.M(i18n.OrgUnitRegionHint), Optional: true, Code: true,
		Attrs: orgUnitCodeAttrs("6")}
	field = picked(field, f.Regions.Choose(f.Values[FieldOrgUnitRegion], true, company))
	if f.Regions.searched() {
		field.Help = ds.M(i18n.OrgUnitRegionPickHint)
	}
	return field
}

// orgUnitErrors is a form's summary of what is wrong, each wrong field
// linked; nil when nothing is.
func orgUnitErrors(wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "orgunit-errors", Title: ds.M(i18n.OrgUnitFormErrors), Items: wrong}
}

// orgUnitRefusal is the API's refusal as the page's notice, none without
// one.
func orgUnitRefusal(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}
