package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ChangeReqFormPage is a new change request's form (createChangeRequest)
// or a draft's edit form (updateChangeRequest): its title and rationale,
// the version it is based on, and the full proposed configuration as JSON
// text, which the API reads as it is (the workspace never reads a number
// out of it). A new one starts from the active version's document. The
// form is posted as a multipart form, the document being larger than a
// plain form holds. A person who may not propose changes gets the page
// saying so in place of the form.
func ChangeReqFormPage(s Shell, f ChangeReqForm) templ.Component {
	return Screen(s, changeReqFormPage(f))
}

// changeReqFormPage fills the page, under the change requests (and the
// request edited) in the breadcrumb.
func changeReqFormPage(f ChangeReqForm) templ.Component {
	title, lead, action, back, submit := i18n.ChangeReqNewTitle, i18n.ChangeReqNewLead, NewChangeRequestPath, ChangeRequestsPath, i18n.ChangeReqNewSubmit
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.ChangeReqTitle), Href: ChangeRequestsPath}}
	if f.ID != "" {
		title, lead, back, submit = i18n.ChangeReqEditTitle, i18n.ChangeReqEditLead, ChangeRequestPath(f.ID), i18n.ChangeReqEditSubmit
		action = ChangeReqPart(f.ID, ChangeReqEdit)
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: back})
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Code: f.Number, Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)})}
	if f.Barred {
		return barredPage(header, i18n.ChangeReqBarredTitle, i18n.ChangeReqBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{ID: "changereq-title", Name: FieldChangeReqTitle, Label: ds.M(i18n.ChangeReqTitleCol), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
		{Kind: ds.TextAreaField, ID: "changereq-rationale", Name: FieldChangeReqRationale, Label: ds.M(i18n.ChangeReqRationale), Optional: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "10000"}},
		{ID: "changereq-base", Name: FieldChangeReqBase, Label: ds.M(i18n.ChangeReqBase), Help: ds.M(i18n.ChangeReqBaseHint), Required: true, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
		{Kind: ds.TextAreaField, ID: "changereq-proposed", Name: FieldChangeReqProposed, Label: ds.M(i18n.ChangeReqProposed),
			Help: ds.M(i18n.ChangeReqProposedHint), Required: true, Code: true, Wide: true,
			Attrs: templ.Attributes{"rows": "24", "spellcheck": "false", "autocomplete": "off"}},
	})
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.ETag != "" {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	}
	form := ds.Form{ID: "changereq-form", Action: action, CSRF: f.CSRF, Multipart: true, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.ChangeReqAboutTitle), Help: ds.M(i18n.ChangeReqFormHelp), Fields: fields}},
		Actions:  formActions(submit, "changereq-save", i18n.ChangeReqCancel, back)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "changereq-errors", Title: ds.M(i18n.ChangeReqFormErrors), Items: wrong}
	}
	notes := []templ.Component{orderEntryNotice(false, f.Refusal)}
	if len(f.Findings) > 0 {
		notes = append(notes, changeReqFindings(f.Findings))
	}
	if f.VersionError != nil {
		notes = append(notes, RefusalMessage(*f.VersionError))
	}
	return ds.FormPage{Header: header, Notice: ds.Group(notes...), Form: form}
}

// RegressionSuites is the regression suites' list (listRegressionSuites):
// the latest captured first, filtered by the configuration version they
// were captured under.
func RegressionSuites(s Shell, l ChangeReqSuiteList) templ.Component {
	return Screen(s, changeReqSuitesPage(l))
}

// changeReqSuitesPage fills the list.
func changeReqSuitesPage(l ChangeReqSuiteList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ChangeReqSuitesTitle), Sub: ds.M(i18n.ChangeReqSuitesLead)},
		Filters: ds.FilterBar{Action: RegressionSuitesPath, Fields: []ds.Field{{ID: "changereq-version", Name: FieldChangeReqVersion,
			Label: ds.M(i18n.ChangeReqSuiteVersion), Value: l.Version, Code: true, Attrs: templ.Attributes{"inputmode": "numeric"}}}}}
	p.Header.Actions = changeReqNewButton(l.New, i18n.ChangeReqSuiteNew)
	if p.Notice = changeReqListNotice(l.Invalid, l.Refusal, i18n.ChangeReqSuitesRefused); p.Notice == nil {
		p.Table = changeReqSuitesTable(l)
	}
	return p
}

// changeReqSuitesTable is a page of suites, each leading to its page.
func changeReqSuitesTable(l ChangeReqSuiteList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqSuitesCaption),
		Columns: columns([]i18n.Key{i18n.ChangeReqNumber, i18n.ChangeReqSuiteName, i18n.ChangeReqSuiteVersion, i18n.ChangeReqSuiteWindow,
			i18n.ChangeReqSuiteCases, i18n.ChangeReqSuiteCaptured}, i18n.ChangeReqSuiteVersion, i18n.ChangeReqSuiteWindow, i18n.ChangeReqSuiteCases),
		Empty:      ds.Empty{Icon: "beaker", Title: ds.M(i18n.ChangeReqSuitesEmpty), Body: ds.M(i18n.ChangeReqSuitesEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Data(r.Name), number(r.Version), number(r.Window),
			number(r.Cases), ds.DateTime(r.Captured)}})
	}
	return t
}

// RegressionSuite is a regression suite's page (getRegressionSuite): its
// facts, the strata its cases were chosen by, and the cases of the
// companies the person may access, each with the decision it got.
func RegressionSuite(s Shell, sp ChangeReqSuitePage) templ.Component {
	return Screen(s, changeReqSuiteDocument(sp))
}

// changeReqSuiteDocument fills the document.
func changeReqSuiteDocument(sp ChangeReqSuitePage) ds.DocumentPage {
	r := sp.Row
	var notice templ.Component
	if sp.Done {
		notice = ds.Message{Tone: ds.Success, ID: "changereq-suite-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.ChangeReqSuiteDone)}
	}
	strata := templ.Component(none)
	if len(sp.Strata) > 0 {
		strata = ds.Data(strings.Join(sp.Strata, "; "))
	}
	facts := []ds.Fact{{Label: ds.M(i18n.ChangeReqSuiteVersion), Value: number(r.Version)}, {Label: ds.M(i18n.ChangeReqSuiteWindow), Value: number(r.Window)},
		{Label: ds.M(i18n.ChangeReqSuiteCases), Value: number(r.Cases)}, {Label: ds.M(i18n.ChangeReqSuiteStrata), Value: strata},
		{Label: ds.M(i18n.ChangeReqSuiteCaptured), Value: ds.DateTime(r.Captured)}, {Label: ds.M(i18n.ChangeReqSuiteBy), Value: principal(sp.By)}}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ChangeReqSuitesTitle), Href: RegressionSuitesPath}, {Label: ds.Raw(r.Number)}},
			Title:      ds.M(i18n.ChangeReqSuiteOne), Code: r.Number,
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ChangeReqSuiteName), Value: ds.Data(r.Name)}}},
		},
		Notice: notice,
		Body: ds.Group(ds.Card{Title: ds.M(i18n.ChangeReqFactsTitle), Body: ds.Facts{Rows: true, Items: facts}},
			ds.Card{Title: ds.M(i18n.ChangeReqCasesTitle), Body: changeReqCases(sp.Cases)}),
	}
}

// changeReqCases are the suite's cases: each invoice (linked for a
// person who may read it), its company, why it was chosen, the decision
// it got and its match issues.
func changeReqCases(cases []ChangeReqCase) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ChangeReqCasesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ChangeReqCaseNo, i18n.ChangeReqCaseInvoice, i18n.ChangeReqCaseCompany, i18n.ChangeReqCaseWhy,
			i18n.ChangeReqCaseDecision, i18n.ChangeReqCaseIssues}, i18n.ChangeReqCaseNo),
		Empty: ds.Empty{Icon: "beaker", Title: ds.M(i18n.ChangeReqCasesNone), Body: ds.M(i18n.ChangeReqCasesNoneHint)}}
	for _, c := range cases {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(c.No), codeLink(c.Invoice, c.Path), ds.Code(c.Company), ds.Excerpt(c.Why),
			labelMsg(c.Decision), codeOrNone(strings.Join(c.Issues, ", "))}})
	}
	return t
}

// NewRegressionSuite is the form that captures a regression suite
// (createRegressionSuite): its name, the most cases, the window of
// invoices it samples, and whether a window without invoices records an
// empty suite. The API captures it under the active version.
func NewRegressionSuite(s Shell, f ChangeReqSuiteForm) templ.Component {
	return Screen(s, changeReqSuiteFormPage(f))
}

// changeReqSuiteFormPage fills the page.
func changeReqSuiteFormPage(f ChangeReqSuiteForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.ChangeReqSuiteNewTitle), Sub: ds.M(i18n.ChangeReqSuiteNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ChangeReqSuitesTitle), Href: RegressionSuitesPath}, {Label: ds.M(i18n.ChangeReqSuiteNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.ChangeReqSuiteBarredTitle, i18n.ChangeReqSuiteBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{ID: "changereq-suite-name", Name: FieldChangeReqName, Label: ds.M(i18n.ChangeReqSuiteName), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
		{ID: "changereq-suite-cases", Name: FieldChangeReqMaxCases, Label: ds.M(i18n.ChangeReqSuiteMaxCases), Help: ds.M(i18n.ChangeReqSuiteMaxCasesHint),
			Optional: true, Attrs: templ.Attributes{"inputmode": "numeric"}},
		{ID: "changereq-suite-window", Name: FieldChangeReqWindow, Label: ds.M(i18n.ChangeReqSuiteWindow), Help: ds.M(i18n.ChangeReqSuiteWindowHint),
			Optional: true, Attrs: templ.Attributes{"inputmode": "numeric"}},
	})
	fields = append(fields, ds.Field{Kind: ds.CheckboxField, ID: "changereq-suite-empty", Name: FieldChangeReqEmpty, Value: "true",
		Label: ds.M(i18n.ChangeReqSuiteEmpty), Help: ds.M(i18n.ChangeReqSuiteEmptyHint), Checked: f.Values[FieldChangeReqEmpty] == "true"})
	form := ds.Form{ID: "changereq-suite-form", Action: NewRegressionSuitePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ChangeReqSuiteAbout), Fields: fields}},
		Actions:  formActions(i18n.ChangeReqSuiteSubmit, "changereq-suite-save", i18n.ChangeReqCancel, RegressionSuitesPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "changereq-suite-errors", Title: ds.M(i18n.ChangeReqFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}
