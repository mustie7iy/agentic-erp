package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Connector is one connector on the document template: its enable or
// disable first for a person who may manage connectors, then what it is,
// the reference to its credentials in the tenant's vault (a reference,
// never the credentials) and its settings, with its form and its
// messages' list in the header.
func Connector(s Shell, c ConnPage) templ.Component {
	return Screen(s, connDocument(c))
}

// connDocument fills the document.
func connDocument(c ConnPage) ds.DocumentPage {
	var forms []ds.ActionForm
	if c.Enable != nil {
		forms = append(forms, connEnableForm(*c.Enable))
	}
	if c.Disable != nil {
		forms = append(forms, connDisableForm(*c.Disable, c.Reason, c.ReasonErr))
	}
	var actions []templ.Component
	if c.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ConnEditButton), Icon: "edit", Href: c.Edit})
	}
	if c.Messages != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ConnMessagesButton), Icon: "mail-inbox", Href: c.Messages})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ConnTitle), Href: ConnectorsPath}, {Label: ds.Raw(c.Name)}},
			Title:      ds.M(i18n.ConnDocTitle), Status: connStatus(c.Status, c.State), Actions: ds.Group(actions...),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ConnName), Value: ds.Data(c.Name)}, {Label: ds.M(i18n.ConnKind), Value: labelMsg(c.Kind)}}},
		},
		Notice: journalNotice("conn-done", c.Done, c.Refusal),
		Body: ds.Group(ds.Decisions{Label: ds.M(i18n.ConnDecisions), Forms: forms},
			ds.Card{Title: ds.M(i18n.ConnFactsTitle), Body: ds.Facts{Rows: true, Items: connFacts(c)}},
			ds.Card{Title: ds.M(i18n.ConnSettingsTitle), Body: connShownSettings(c)}),
	}
}

// connFacts are the connector's reference to its credentials (or the
// word that it has none) and when it was made and last changed.
func connFacts(c ConnPage) []ds.Fact {
	ref := templ.Component(ds.M(i18n.ConnRefNone))
	if c.Ref != "" {
		ref = ds.Code(c.Ref)
	}
	return []ds.Fact{{Label: ds.M(i18n.ConnRef), Value: ref}, {Label: ds.M(i18n.ConnCreated), Value: ds.DateTime(c.Created.UTC())},
		{Label: ds.M(i18n.ConnUpdated), Value: ds.DateTime(c.Updated.UTC())}}
}

// connShownSettings are the settings as the form names them, the JSON of
// those it has no fields for, or the word that there are none.
func connShownSettings(c ConnPage) templ.Component {
	if c.JSON != "" {
		return ds.Code(c.JSON)
	}
	if len(c.Settings) == 0 {
		return ds.Note{Body: ds.M(i18n.ConnSettingsNone), Muted: true}
	}
	facts := make([]ds.Fact, 0, len(c.Settings))
	for _, s := range c.Settings {
		facts = append(facts, ds.Fact{Label: ds.M(s.Label), Value: ds.Code(s.Value)})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// connEnableForm enables a disabled connector: its messages are
// exchanged again.
func connEnableForm(a ConnAction) ds.ActionForm {
	return ds.ActionForm{ID: "conn-enable", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.ConnEnableHint),
		Submit: ds.Button{Label: ds.M(i18n.ConnEnableButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "conn-enable-button"}}}
}

// connDisableForm disables an active connector, the dangerous kind: its
// exchange stops and its queued messages wait; the reason the API
// records is its confirmation.
func connDisableForm(a ConnAction, reason string, wrong i18n.Key) ds.ActionForm {
	return ds.ActionForm{ID: "conn-disable", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.ConnDisableHint),
		Fields: []ds.Field{{Kind: ds.TextAreaField, ID: "conn-disable-reason", Name: FieldComment, Label: ds.M(i18n.ConnDisableReason),
			Help: ds.M(i18n.ActionReasonHint), Value: reason, Error: keyMsg(wrong), Required: true}},
		Submit: ds.Button{Label: ds.M(i18n.ConnDisableButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "conn-disable-button"}}}
}
