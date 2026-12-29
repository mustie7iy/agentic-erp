package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// orgUnitComponents are the lane orgunits's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func orgUnitComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"OrgUnits":                OrgUnits(signedIn(), orgUnitListOf(true)),
		"orgunits plain":          orgUnitsPage(orgUnitListOf(false)),
		"orgunits invalid":        orgUnitsPage(OrgUnitList{Invalid: true}),
		"orgunits refused":        orgUnitsPage(OrgUnitList{Refusal: &r}),
		"OrgUnit":                 OrgUnit(signedIn(), orgUnitPageOf(true)),
		"orgunit plain":           orgUnitDocument(orgUnitPageOf(false)),
		"NewOrgUnit":              NewOrgUnit(signedIn(), orgUnitFormOf(true)),
		"orgunit new plain":       newOrgUnitPage(orgUnitFormOf(false)),
		"orgunit new barred":      newOrgUnitPage(OrgUnitForm{Barred: true}),
		"orgunit new picked":      newOrgUnitPage(laOrgUnitPicked(orgUnitFormOf(true))),
		"orgunit change picked":   changeOrgUnitPage(laOrgUnitPicked(orgUnitChangeFormOf(true))),
		"company new picked":      companyFormNewPage(laCompanyPicked()),
		"ChangeOrgUnit":           ChangeOrgUnit(signedIn(), orgUnitChangeFormOf(true)),
		"orgunit change plain":    changeOrgUnitPage(orgUnitChangeFormOf(false)),
		"orgunit change barred":   changeOrgUnitPage(OrgUnitForm{Unit: "/org-units/1", Barred: true}),
		"CompaniesManaged":        CompaniesManaged(signedIn(), companyList(), CompanyFormManage{New: NewCompanyPath}),
		"companies managed plain": CompaniesManaged(signedIn(), companyList(), CompanyFormManage{}),
		"CompanyManaged":          CompanyManaged(signedIn(), companyPageOf(true), companyManageOf(true)),
		"company managed plain":   CompanyManaged(signedIn(), CompanyPage{Code: "2000"}, companyManageOf(false)),
		"CompanyFormNewScreen":    CompanyFormNewScreen(signedIn(), companyFormNewOf(true)),
		"company new plain":       companyFormNewPage(companyFormNewOf(false)),
		"company new barred":      companyFormNewPage(CompanyFormNew{Barred: true}),
		"CompanyFormEditScreen":   CompanyFormEditScreen(signedIn(), companyFormEditOf(true)),
		"company edit plain":      companyFormEditPage(companyFormEditOf(false)),
		"company edit barred":     companyFormEditPage(CompanyFormEdit{Company: "/companies/1", Barred: true}),
	}
}

// orgUnitListOf is the list: a plant and a unit of a kind the workspace
// does not know, with a next page, the companies and the way to a new
// one; or one row alone.
func orgUnitListOf(full bool) OrgUnitList {
	row := OrgUnitRow{Path: "/org-units/1", Code: "P100", Name: "Plant Dubai", Company: "Acme LLC", Kind: Label{Key: i18n.OrgUnitKindPlant},
		Status: Label{Key: i18n.MasterStatusActive}}
	if !full {
		return OrgUnitList{Rows: []OrgUnitRow{row}}
	}
	odd := OrgUnitRow{Path: "/org-units/2", Code: "W1", Name: "Warehouse", Kind: Label{Raw: "shipping_point"}, Status: Label{Raw: "archived"}}
	return OrgUnitList{Filters: OrgUnitFilters{Company: "c1", Kind: "plant", Status: "active"}, Companies: []Option{{Value: "c1", Text: "Acme LLC",
		Selected: true}}, New: NewOrgUnitPath, Rows: []OrgUnitRow{row, odd}, More: "/org-units?page=t"}
}

// orgUnitPageOf is a unit: a plant with its company, parent, region,
// child, every decision and a refusal; or bare, its children unread.
func orgUnitPageOf(full bool) OrgUnitPage {
	up := OrgUnitPage{Code: "P100", Name: "Plant Dubai", Kind: Label{Key: i18n.OrgUnitKindPlant}, Status: Label{Key: i18n.MasterStatusActive},
		UpdatedAt: day, ChildrenUnread: true}
	if !full {
		return up
	}
	r := refusal()
	up.ChildrenUnread, up.Region, up.Company, up.CompanyPath = false, "AE-DU", "Acme LLC", "/companies/c1"
	up.Parent, up.ParentPath, up.Edit, up.Done, up.Refusal = "S100 Sales", "/org-units/0", "/org-units/1/edit", i18n.OrgUnitDoneChanged, &r
	up.Children = []OrgUnitRow{{Path: "/org-units/2", Code: "W1", Name: "Warehouse", Kind: Label{Key: i18n.OrgUnitKindStorage},
		Status: Label{Key: i18n.MasterStatusActive}}}
	up.Actions = []OrgUnitAction{{Verb: OrgUnitBlock, Action: "/org-units/1/block", CSRF: "c", ETag: `"3"`, Key: "k", Text: "x",
		TextError: i18n.OrgUnitNameNeeded}, {Verb: OrgUnitActivate, Action: "/org-units/1/activate", CSRF: "c", ETag: `"3"`, Key: "k"},
		{Verb: OrgUnitUnblock, Action: "/org-units/1/unblock", CSRF: "c", ETag: `"3"`, Key: "k"}}
	return up
}

// orgUnitFormOf is the new unit's form: holding errors, choices and a
// refusal, or fresh.
func orgUnitFormOf(full bool) OrgUnitForm {
	f := OrgUnitForm{CSRF: "c", Key: "k", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Companies = &r, []Option{{Value: "c1", Text: "Acme LLC", Selected: true}}
	f.Parents = []Option{{Value: "u1", Text: "Acme LLC · P100 Plant", Selected: true}}
	f.Values = map[string]string{FieldCompany: "c1", FieldOrgUnitKind: "storage_location", FieldOrgUnitCode: "W1", FieldOrgUnitParent: "u1"}
	f.Errors = map[string]FormSaid{FieldOrgUnitName: {Key: i18n.OrgUnitNameNeeded}}
	return f
}

// orgUnitChangeFormOf is a unit's change form: holding an error and a
// refusal, or fresh.
func orgUnitChangeFormOf(full bool) OrgUnitForm {
	f := OrgUnitForm{Unit: "/org-units/1", Code: "P100", Action: "/org-units/1/edit", CSRF: "c", ETag: `"3"`, Key: "k",
		Values: map[string]string{FieldOrgUnitName: "Plant"}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Errors = &r, map[string]FormSaid{FieldOrgUnitName: {Key: i18n.OrgUnitNothingChanged}}
	return f
}

// companyManageOf is what a manager is offered on a company: its change
// form, its units, a block refused for want of its reason, what was done
// and a refusal; or its units alone.
func companyManageOf(full bool) CompanyFormManage {
	ma := CompanyFormManage{Units: "/org-units?legal_entity_id=1"}
	if !full {
		return ma
	}
	r := refusal()
	ma.Edit, ma.Done, ma.Refusal = "/companies/1/edit", i18n.OrgUnitCompanyDoneChanged, &r
	ma.Actions = []OrgUnitAction{{Verb: OrgUnitBlock, Action: "/companies/1/block", CSRF: "c", ETag: `"3"`, Key: "k", Company: true,
		TextError: i18n.OrgUnitNameNeeded}}
	return ma
}

// companyFormNewOf is the new company's form: holding errors, calendars
// and a refusal, or fresh.
func companyFormNewOf(full bool) CompanyFormNew {
	f := CompanyFormNew{CSRF: "c", Key: "k", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Calendars = &r, []Option{{Value: "k1", Text: "2000, 3000", Selected: true}}
	f.Values = map[string]string{FieldOrgUnitCode: "4000", FieldCompanyFormCalendar: "k1"}
	f.Errors = map[string]FormSaid{FieldCompanyFormCountry: {Key: i18n.OrgUnitCompanyCountryNeeded}}
	return f
}

// companyFormEditOf is a company's change form: holding an error and a
// refusal, or fresh.
func companyFormEditOf(full bool) CompanyFormEdit {
	f := CompanyFormEdit{Company: "/companies/1", Code: "2000", Action: "/companies/1/edit", CSRF: "c", ETag: `"3"`, Key: "k",
		Values: map[string]string{FieldOrgUnitName: "Acme"}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Errors = &r, map[string]FormSaid{FieldOrgUnitName: {Key: i18n.OrgUnitNameNeeded}}
	return f
}

// TestOrgUnitForms: each form posts what its operation needs: the CSRF
// token first, a change's If-Match and its own idempotency key, and the
// fields the person fills; block and activate are the dangerous kind,
// block asking for its reason.
func TestOrgUnitForms(t *testing.T) {
	const sent = "csrf_token if_match idempotency_key"
	decision := func(verb string, company bool) templ.Component {
		return orgUnitDecision(OrgUnitAction{Verb: verb, Action: "/x/" + verb, CSRF: "c", ETag: `"3"`, Key: "k", Company: company})
	}
	for name, tc := range map[string]struct {
		form           templ.Component
		fields, button string
		danger         bool
	}{
		"new unit":       {newOrgUnitPage(orgUnitFormOf(false)), "csrf_token idempotency_key legal_entity_id kind code name parent_id region", "orgunit-create", false},
		"unit change":    {changeOrgUnitPage(orgUnitChangeFormOf(false)), sent + " name parent_id region", "orgunit-save", false},
		"new company":    {companyFormNewPage(companyFormNewOf(false)), "csrf_token idempotency_key code name country_code local_currency fiscal_calendar_id", "company-create", false},
		"company change": {companyFormEditPage(companyFormEditOf(false)), sent + " name", "company-save", false},
		"block":          {decision(OrgUnitBlock, false), sent + " comment", "orgunit-block-button", true},
		"activate":       {decision(OrgUnitActivate, false), sent, "orgunit-activate-button", true},
		"unblock":        {decision(OrgUnitUnblock, true), sent, "company-unblock-button", false},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "class"); strings.Contains(got, "erp-btn--danger") != tc.danger {
				t.Errorf("button: got class %q, want the dangerous kind %v", got, tc.danger)
			}
		})
	}
}

// TestOrgUnitPagesShow: the list keeps its filters and offers a new unit
// and the companies; a unit's page shows its company, parent, region and
// children linked, its change form and its decisions; a reader's offers
// none and says its children could not be read; a company's page offers
// its writes to a manager and its units to everyone.
func TestOrgUnitPagesShow(t *testing.T) {
	for name, tc := range map[string]struct {
		page        templ.Component
		wants, nots []string
	}{
		"list": {orgUnitsPage(orgUnitListOf(true)), []string{`href="/org-units/new"`, `href="/companies"`, "shipping_point", "Acme LLC",
			`<option selected value="plant">`, `href="/org-units?page=t"`}, nil},
		"list plain": {orgUnitsPage(orgUnitListOf(false)), []string{`href="/companies"`}, []string{`href="/org-units/new"`}},
		"unit": {orgUnitDocument(orgUnitPageOf(true)), []string{`href="/companies/c1"`, `href="/org-units/0"`, "AE-DU", `href="/org-units/2"`,
			`href="/org-units/1/edit"`, `action="/org-units/1/block"`, `action="/org-units/1/unblock"`, "The org unit is changed."}, nil},
		"unit plain": {orgUnitDocument(orgUnitPageOf(false)), []string{`id="orgunit-children-unread"`}, []string{`/org-units/1/`, "<form"}},
		"company": {CompanyManaged(signedIn(), companyPageOf(true), companyManageOf(true)), []string{`href="/companies/1/edit"`,
			`href="/org-units?legal_entity_id=1"`, `action="/companies/1/block"`, `href="/accounts?legal_entity_id=1"`, "The company is changed."}, nil},
		"company plain": {CompanyManaged(signedIn(), CompanyPage{Code: "2000"}, companyManageOf(false)), []string{`href="/org-units?legal_entity_id=1"`},
			[]string{"/companies/1/edit", `action="/companies/`}},
		"companies": {CompaniesManaged(signedIn(), companyList(), CompanyFormManage{New: NewCompanyPath}), []string{`href="/companies/new"`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q in %s", want, got)
				}
			}
			for _, not := range tc.nots {
				if strings.Contains(got, not) {
					t.Errorf("got %q, want none, in %s", not, got)
				}
			}
		})
	}
}

// TestOrgUnitPaths: a unit's and a company's pages under them, and the
// list filtered, are their addresses, empty filters left out.
func TestOrgUnitPaths(t *testing.T) {
	for got, want := range map[string]string{
		OrgUnitPart("1", OrgUnitBlock):                                        "/org-units/1/block",
		CompanyFormPart("1", OrgUnitUnblock):                                  "/companies/1/unblock",
		OrgUnitsFor(url.Values{FieldCompany: {"c1"}, FieldOrgUnitKind: {""}}): "/org-units?legal_entity_id=c1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
