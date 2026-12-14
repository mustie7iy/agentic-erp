package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OrgUnit is one org unit on the document template: its decisions in its
// status first for a person who may manage the organisation, its facts
// (its kind, company, parent and region) and the units under it.
func OrgUnit(s Shell, up OrgUnitPage) templ.Component {
	return Screen(s, orgUnitDocument(up))
}

// orgUnitDocument fills the document.
func orgUnitDocument(up OrgUnitPage) ds.DocumentPage {
	forms := make([]ds.ActionForm, 0, len(up.Actions))
	for _, a := range up.Actions {
		forms = append(forms, orgUnitDecision(a))
	}
	facts := []ds.Fact{{Label: ds.M(i18n.OrgUnitKind), Value: labelMsg(up.Kind)},
		{Label: ds.M(i18n.FilterCompany), Value: codeLinkData(up.Company, up.CompanyPath)},
		{Label: ds.M(i18n.OrgUnitParent), Value: orNone(up.Parent, codeLinkData(up.Parent, up.ParentPath))}, {Label: ds.M(i18n.OrgUnitRegion), Value: codeOrNone(up.Region)},
		{Label: ds.M(i18n.MasterUpdated), Value: ds.Date(up.UpdatedAt.UTC())}}
	var children templ.Component = orgUnitTable(up.Children, false)
	if up.ChildrenUnread {
		children = ds.Message{Tone: ds.Warning, ID: "orgunit-children-unread", Title: ds.M(i18n.OrgUnitChildrenUnread)}
	}
	body := ds.Group(ds.Decisions{Label: ds.M(i18n.OrgUnitDecisions), Forms: forms},
		ds.Card{Title: ds.M(i18n.OrgUnitFacts), Body: ds.Facts{Rows: true, Items: facts}},
		ds.Card{Title: ds.M(i18n.OrgUnitChildren), Body: children})
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrgUnitTitle), Href: OrgUnitsPath}, {Label: ds.Raw(up.Code)}},
		Title:      ds.M(i18n.OrgUnitOne), Code: up.Code, Status: masterStatus(up.Status),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OrgUnitName), Value: ds.Data(up.Name)}}},
	}
	if up.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.OrgUnitEditTitle), Icon: "edit", Href: up.Edit}
	}
	return ds.DocumentPage{Header: header, Notice: journalNotice("orgunit-done", up.Done, up.Refusal), Body: body}
}

// orNone is the value, or the word for none when its text is empty.
func orNone(text string, value templ.Component) templ.Component {
	if text == "" {
		return ds.M(i18n.LineNone)
	}
	return value
}

// orgUnitDecisionTexts are a decision's words by its verb: what it does
// to a unit and to a company, its button, and whether it asks for a
// reason (the API's block takes one) and cannot be undone as it was.
var orgUnitDecisionTexts = map[string]struct {
	unit, company, button i18n.Key
	reason, danger        bool
}{
	OrgUnitActivate: {i18n.OrgUnitActivateHint, i18n.OrgUnitCompanyActivateHint, i18n.OrgUnitActivateButton, false, true},
	OrgUnitBlock:    {i18n.OrgUnitBlockHint, i18n.OrgUnitCompanyBlockHint, i18n.OrgUnitBlockButton, true, true},
	OrgUnitUnblock:  {i18n.OrgUnitUnblockHint, i18n.OrgUnitCompanyUnblockHint, i18n.OrgUnitUnblockButton, false, false},
}

// orgUnitDecision is a decision on a unit or a company: activate (it
// cannot be taken back to inactive) and block (with the reason it needs)
// are the dangerous kind, confirmed in their fold; unblock is a button.
func orgUnitDecision(a OrgUnitAction) ds.ActionForm {
	t := orgUnitDecisionTexts[a.Verb]
	prefix := "orgunit-"
	hint := t.unit
	if a.Company {
		prefix, hint = "company-", t.company
	}
	button := ds.Button{Label: ds.M(t.button), Kind: ds.Primary, Attrs: templ.Attributes{"id": prefix + a.Verb + "-button"}}
	if t.danger {
		button.Kind = ds.DangerKind
	}
	f := ds.ActionForm{ID: prefix + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint), Submit: button}
	if t.reason {
		field := commentField(prefix+a.Verb+"-text", i18n.OrgUnitBlockReason, i18n.OrgUnitBlockReasonHint, a.Text, a.TextError)
		field.Required = true
		f.Fields = []ds.Field{field}
	}
	return f
}
