package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The tax number schemes (lane tns, ADR-0088): the list a tenant keeps of
// what a partner's tax number is given under, one scheme's page with the
// form that changes it, the form that adds one, and the numbers recorded
// under a scheme that is not in the list. The list is unsigned, which its
// page says.

// The pages' addresses.
const (
	TaxSchemesPath   = "/tax-number-schemes"
	NewTaxSchemePath = TaxSchemesPath + "/new"
	UnlistedTaxPath  = TaxSchemesPath + "/unlisted"
)

// TaxSchemePath is a scheme's page.
func TaxSchemePath(id string) string { return TaxSchemesPath + "/" + id }

// TaxSchemesFor is the list with the query q, UnlistedTaxFor the unlisted
// numbers'.
func TaxSchemesFor(q url.Values) string { return TaxSchemesPath + "?" + q.Encode() }

// UnlistedTaxFor is the unlisted numbers with the query q.
func UnlistedTaxFor(q url.Values) string { return UnlistedTaxPath + "?" + q.Encode() }

// The forms' fields. The list's filters are the country and the state.
const (
	FieldTaxSchemeCode     = "code"
	FieldTaxSchemeCountry  = "country_code"
	FieldTaxSchemeRegion   = "scheme_region"
	FieldTaxSchemeName     = "name"
	FieldTaxSchemePattern  = "pattern"
	FieldTaxSchemeMismatch = "on_mismatch"
	FieldTaxSchemeDefault  = "is_default"
	FieldTaxSchemeActive   = "is_active"
	FieldTaxSchemeState    = "state"
)

// The list's states, and what a mismatch is.
const (
	TaxSchemeInUse    = "in_use"
	TaxSchemeRetired  = "retired"
	TaxMismatchError  = "error"
	TaxMismatchWarned = "warning"
)

var (
	taxSchemeStates  = []EnumValue{{TaxSchemeInUse, i18n.TaxSchemeInUse}, {TaxSchemeRetired, i18n.TaxSchemeRetired}}
	taxMismatchKinds = []EnumValue{{TaxMismatchError, i18n.TaxSchemeError}, {TaxMismatchWarned, i18n.TaxSchemeWarning}}
)

// TaxSchemeRow is a scheme as the list and its page show it.
type TaxSchemeRow struct {
	Path, Code, Country, Region, Name, Pattern string
	Mismatch                                   Label
	Default, Active                            bool
}

// TaxSchemeList is a page of the list with its filters and the ways on;
// New "" for a person who may not add a scheme.
type TaxSchemeList struct {
	Country, State, New, Unlisted, More string
	Countries                           Lookup
	Invalid                             bool
	Rows                                []TaxSchemeRow
	Refusal                             *Refusal
}

// TaxSchemes is the list's page.
func TaxSchemes(s Shell, l TaxSchemeList) templ.Component { return Screen(s, taxSchemesPage(l)) }

// taxSchemesPage fills it.
func taxSchemesPage(l TaxSchemeList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.TaxSchemesTitle), Sub: ds.M(i18n.TaxSchemesLead)},
		Filters: ds.FilterBar{Action: TaxSchemesPath, Clear: TaxSchemesPath, Fields: []ds.Field{
			listFilter(ds.Field{ID: "tax-schemes-country", Name: FieldTaxSchemeCountry, Label: ds.M(i18n.TaxNumberCountry), Value: l.Country, Code: true,
				Attrs: typed("")}, l.Countries, i18n.InvoicesStatusAll),
			{Kind: ds.SelectField, ID: "tax-schemes-state", Name: FieldTaxSchemeState, Label: ds.M(i18n.TaxSchemeState),
				Options: choices(i18n.InvoicesStatusAll, taxSchemeStates, l.State)}}}}
	var actions []templ.Component
	if l.Unlisted != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.UnlistedTaxTitle), Href: l.Unlisted})
	}
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.TaxSchemeNew), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	p.Header.Actions = ds.Group(actions...)
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.TaxSchemesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = taxSchemesTable(l)
	}
	return p
}

// taxSchemesTable is a page of schemes, each leading to its page.
func taxSchemesTable(l TaxSchemeList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.TaxSchemesTitle), Pagination: ds.Pagination{Next: l.More},
		Columns: columns([]i18n.Key{i18n.TaxSchemeCode, i18n.TaxSchemeName, i18n.TaxNumberCountry, i18n.TaxSchemeRegion, i18n.TaxSchemePattern,
			i18n.TaxSchemeMismatch, i18n.TaxSchemeDefault, i18n.TaxSchemeState}),
		Empty: ds.Empty{Icon: "number-symbol", Title: ds.M(i18n.TaxSchemesEmpty)}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Code), ds.Data(r.Name), ds.Code(r.Country), codeOrNone(r.Region),
			codeOrNone(r.Pattern), labelMsg(r.Mismatch), yesOrNone(r.Default), taxSchemeState(r.Active)}})
	}
	return t
}

// yesOrNone says yes, or nothing.
func yesOrNone(yes bool) templ.Component {
	if yes {
		return ds.M(i18n.TaxYes)
	}
	return none
}

// taxSchemeState is whether a new number may be given under the scheme.
func taxSchemeState(active bool) ds.Tag {
	if active {
		return ds.Tag{Label: ds.M(i18n.TaxSchemeInUse), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.TaxSchemeRetired), Tone: ds.Neutral}
}

// TaxSchemeForm is the form that adds a scheme or, with Row, changes it:
// what was typed by field, what is wrong with each, and the API's
// refusal; Barred a person who may not change the list, ETag the version
// the change is made at, Done what was just done.
type TaxSchemeForm struct {
	Row             *TaxSchemeRow
	Barred          bool
	Countries       Lookup
	CSRF, Key, ETag string
	Values          map[string]string
	Errors          map[string]FormSaid
	Refusal         *Refusal
	Done            i18n.Key
}

// taxSchemeCrumbs are the way to a page under the list.
func taxSchemeCrumbs(here ds.Msg) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.TaxSchemesTitle), Href: TaxSchemesPath}, {Label: here}}
}

// NewTaxScheme is the form that adds a scheme.
func NewTaxScheme(s Shell, f TaxSchemeForm) templ.Component { return Screen(s, newTaxSchemePage(f)) }

// newTaxSchemePage fills it.
func newTaxSchemePage(f TaxSchemeForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: taxSchemeCrumbs(ds.M(i18n.TaxSchemeNew)), Title: ds.M(i18n.TaxSchemeNew), Sub: ds.M(i18n.TaxSchemeNewLead)}
	if f.Barred {
		return barredPage(header, i18n.TaxSchemeBarredTitle, i18n.TaxSchemeBarred)
	}
	fields := append([]ds.Field{
		{ID: "tax-scheme-country", Name: FieldTaxSchemeCountry, Label: ds.M(i18n.TaxNumberCountry), Required: true, Code: true,
			Pick: f.Countries.Choose(f.Values[FieldTaxSchemeCountry], false, "")},
		{ID: "tax-scheme-code", Name: FieldTaxSchemeCode, Label: ds.M(i18n.TaxSchemeCode), Help: ds.M(i18n.TaxSchemeCodeHint), Required: true, Code: true,
			Attrs: typed("")}}, taxSchemeFields(f)...)
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal),
		Form: taxSchemeFormOf(f, NewTaxSchemePath, []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, fields, i18n.TaxSchemeAdd)}
}

// taxSchemeFields are the fields a scheme is added and changed with.
func taxSchemeFields(f TaxSchemeForm) []ds.Field {
	return []ds.Field{
		{ID: "tax-scheme-name", Name: FieldTaxSchemeName, Label: ds.M(i18n.TaxSchemeName), Required: true, Attrs: typed("")},
		{ID: "tax-scheme-region", Name: FieldTaxSchemeRegion, Label: ds.M(i18n.TaxSchemeRegion), Help: ds.M(i18n.TaxSchemeRegionHint), Optional: true, Code: true,
			Attrs: typed("")},
		{ID: "tax-scheme-pattern", Name: FieldTaxSchemePattern, Label: ds.M(i18n.TaxSchemePattern), Help: ds.M(i18n.TaxSchemePatternHint), Optional: true,
			Code: true, Wide: true, Attrs: typed("")},
		{Kind: ds.SelectField, ID: "tax-scheme-mismatch", Name: FieldTaxSchemeMismatch, Label: ds.M(i18n.TaxSchemeMismatch), Required: true,
			Options: choices("", taxMismatchKinds, f.Values[FieldTaxSchemeMismatch])},
		{Kind: ds.CheckboxField, ID: "tax-scheme-default", Name: FieldTaxSchemeDefault, Label: ds.M(i18n.TaxSchemeDefault),
			Help: ds.M(i18n.TaxSchemeDefaultHint)},
	}
}

// taxSchemeFormOf is the form with the fields: what was typed in each and
// what is wrong with it, a summary of that first, and its one button.
func taxSchemeFormOf(f TaxSchemeForm, action string, hidden []ds.Hidden, fields []ds.Field, submit i18n.Key) ds.Form {
	said, wrong := saidWrong(f.Values, f.Errors, fields)
	form := ds.Form{ID: "tax-scheme-form", Action: action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.TaxSchemeOne), Help: ds.M(i18n.TaxSchemesUnsigned), Fields: agentAdminTicked(f.Values, said)}},
		Actions:  formActions(submit, "tax-scheme-submit", i18n.TaxSchemesBack, TaxSchemesPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "tax-scheme-errors", Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
	}
	return form
}

// TaxScheme is a scheme's page: what it is, and the form that changes it
// for a person who may.
func TaxScheme(s Shell, f TaxSchemeForm) templ.Component { return Screen(s, taxSchemePage(f)) }

// taxSchemePage fills it.
func taxSchemePage(f TaxSchemeForm) templ.Component {
	r := f.Row
	header := ds.PageHeader{Breadcrumb: taxSchemeCrumbs(ds.Raw(r.Code)), Title: ds.Raw(r.Name), Code: r.Code, Status: taxSchemeState(r.Active),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.TaxNumberCountry), Value: ds.Code(r.Country)}, {Label: ds.M(i18n.TaxSchemeRegion), Value: codeOrNone(r.Region)},
			{Label: ds.M(i18n.TaxSchemePattern), Value: codeOrNone(r.Pattern)}, {Label: ds.M(i18n.TaxSchemeMismatch), Value: labelMsg(r.Mismatch)},
			{Label: ds.M(i18n.TaxSchemeDefault), Value: yesOrNone(r.Default)}}}}
	notice := journalNotice("tax-scheme-done", f.Done, f.Refusal)
	if f.Barred {
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Note{Body: ds.M(i18n.TaxSchemeReadOnly)}}
	}
	fields := append(taxSchemeFields(f), ds.Field{Kind: ds.CheckboxField, ID: "tax-scheme-active", Name: FieldTaxSchemeActive,
		Label: ds.M(i18n.TaxSchemeActive), Help: ds.M(i18n.TaxSchemeActiveHint)})
	return ds.FormPage{Header: header, Notice: notice, Form: taxSchemeFormOf(f, r.Path, sentHidden(f.ETag, f.Key), fields, i18n.TaxSchemeSave)}
}

// UnlistedTaxRow is a partner with its numbers under schemes that are not
// in the list, Path its page.
type UnlistedTaxRow struct {
	Path, Number, Name, Country string
	Taxes                       []SupplierTaxID
}

// UnlistedTaxList is a page of them, of the scheme the filter names.
type UnlistedTaxList struct {
	Scheme, More string
	SchemeError  i18n.Key
	Rows         []UnlistedTaxRow
	Refusal      *Refusal
}

// UnlistedTax is the page of the numbers whose scheme is not in the list.
func UnlistedTax(s Shell, l UnlistedTaxList) templ.Component { return Screen(s, unlistedTaxPage(l)) }

// unlistedTaxPage fills it.
func unlistedTaxPage(l UnlistedTaxList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: taxSchemeCrumbs(ds.M(i18n.UnlistedTaxTitle)), Title: ds.M(i18n.UnlistedTaxTitle),
		Sub: ds.M(i18n.UnlistedTaxLead)},
		Filters: ds.FilterBar{Action: UnlistedTaxPath, Clear: UnlistedTaxPath, Fields: []ds.Field{msgError(ds.Field{ID: "unlisted-scheme",
			Name: FieldTaxSchemeCode, Label: ds.M(i18n.UnlistedTaxScheme), Help: ds.M(i18n.UnlistedTaxSchemeHint), Value: l.Scheme, Code: true,
			Attrs: typed("")}, l.SchemeError)}}}
	switch {
	case l.SchemeError != "":
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.UnlistedTaxRefused), Body: ds.M(i18n.FilterInvalid)}
		return p
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	p.Table = ds.Table{Caption: ds.M(i18n.UnlistedTaxTitle), Pagination: ds.Pagination{Next: l.More},
		Columns: columns([]i18n.Key{i18n.UnlistedTaxPartner, i18n.TaxSchemeName, i18n.SupplierCountry, i18n.UnlistedTaxNumbers}),
		Empty:   ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.UnlistedTaxEmpty)}}
	for _, r := range l.Rows {
		var taxes []templ.Component
		for _, x := range r.Taxes {
			taxes = append(taxes, ds.Data(x.Scheme+" "+Masked(x.Last4)+" "))
		}
		p.Table.Rows = append(p.Table.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Data(r.Name), ds.Code(r.Country), ds.Group(taxes...)}})
	}
	return p
}
