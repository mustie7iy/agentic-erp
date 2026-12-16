package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AIPolicyFormPage is the form that changes the AI policy (updateAiPolicy,
// human-only, ADR-0036): the tenant's switch, whether documents may go to
// models, the monthly cap in USD, the routes of the platform's aliases
// and the models allowed. A change that widens what reaches models (a
// route moved, a model allowed, documents let through) is confirmed
// first, its button then the dangerous kind. A person who may not change
// the policy gets the page saying so in place of the form.
func AIPolicyFormPage(s Shell, f AgentAdminPolicyForm) templ.Component {
	return Screen(s, agentAdminPolicyFormPage(f))
}

// agentAdminPolicyFormPage fills the page, under the policy in the
// breadcrumb.
func agentAdminPolicyFormPage(f AgentAdminPolicyForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.AgentAdminPolicyEditTitle), Sub: ds.M(i18n.AgentAdminPolicyEditLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AgentAdminNavPolicy), Href: AIPolicyPath}, {Label: ds.M(i18n.AgentAdminPolicyEditTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.AgentAdminBarredTitle, i18n.AgentAdminBarred)
	}
	switches, wrongSwitches := saidWrong(f.Values, f.Errors, agentAdminSwitchFields())
	spend, wrongSpend := saidWrong(f.Values, f.Errors, []ds.Field{{Kind: ds.AmountField, ID: "agentadmin-cap", Name: FieldAgentAdminCap,
		Label: ds.M(i18n.AgentAdminPolicyCap), Help: ds.M(i18n.AgentAdminCapHint), Unit: AgentAdminUSD, Optional: true,
		Attrs: templ.Attributes{"autocomplete": "off"}}})
	models, wrongModels := saidWrong(f.Values, f.Errors, agentAdminModelFields(f))
	sections := []ds.Section{{Title: ds.M(i18n.AgentAdminFormSwitches), Fields: agentAdminTicked(f.Values, switches)},
		{Title: ds.M(i18n.AgentAdminFormSpending), Fields: spend}, {Title: ds.M(i18n.AgentAdminFormModels), Help: ds.M(i18n.AgentAdminFormModelsHelp),
			Fields: models}}
	wrong := append(append(wrongSwitches, wrongSpend...), wrongModels...)
	actions := formActions(i18n.AgentAdminSave, "agentadmin-save", i18n.AgentAdminBack, AIPolicyPath)
	if len(f.Widens) > 0 {
		confirm, wrongConfirm := saidWrong(f.Values, f.Errors, []ds.Field{{Kind: ds.CheckboxField, ID: "agentadmin-confirm", Name: FieldAgentAdminConfirm,
			Label: ds.M(i18n.AgentAdminConfirm), Required: true, Wide: true}})
		sections = append(sections, ds.Section{Title: ds.M(i18n.AgentAdminWidensTitle), Help: ds.M(i18n.AgentAdminWidensHelp),
			Fields: agentAdminTicked(f.Values, confirm)})
		wrong = append(wrong, wrongConfirm...)
		actions = dangerActions(i18n.AgentAdminSaveWidening, "agentadmin-save", i18n.AgentAdminBack, AIPolicyPath)
	}
	form := ds.Form{ID: "agentadmin-form", Action: AIPolicyEditPath, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Sections: sections,
		Actions: actions}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "agentadmin-errors", Title: ds.M(i18n.AgentAdminFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "agentadmin-kept", agentAdminFormNotice(f)), Form: form}
}

// agentAdminFormNotice is what the form says above itself: the API's
// refusal, that nothing was changed, or what the change widens.
func agentAdminFormNotice(f AgentAdminPolicyForm) templ.Component {
	switch {
	case f.Refusal != nil:
		return RefusalMessage(*f.Refusal)
	case f.Unchanged:
		return ds.Message{Tone: ds.Warning, ID: "agentadmin-unchanged", Title: ds.M(i18n.AgentAdminUnchanged)}
	case len(f.Widens) > 0:
		items := make([]templ.Component, 0, len(f.Widens))
		for _, k := range f.Widens {
			items = append(items, ds.Note{Body: ds.M(k)})
		}
		return ds.Message{Tone: ds.Warning, ID: "agentadmin-widens", Title: ds.M(i18n.AgentAdminWidensTitle), Body: ds.Group(items...)}
	}
	return ds.Group()
}

// agentAdminTicked are fields with each checkbox ticked as it was sent.
func agentAdminTicked(values map[string]string, fields []ds.Field) []ds.Field {
	for i := range fields {
		if fields[i].Kind == ds.CheckboxField {
			fields[i].Checked, fields[i].Value = values[fields[i].Name] == "true", ""
		}
	}
	return fields
}

// agentAdminSwitchFields are the tenant's switch and whether documents
// may go to models.
func agentAdminSwitchFields() []ds.Field {
	return []ds.Field{
		{Kind: ds.CheckboxField, ID: "agentadmin-enabled", Name: FieldAgentAdminEnabled, Label: ds.M(i18n.AgentAdminPolicyEnabled),
			Help: ds.M(i18n.AgentAdminEnabledHint), Wide: true},
		{Kind: ds.CheckboxField, ID: "agentadmin-documents", Name: FieldAgentAdminDocuments, Label: ds.M(i18n.AgentAdminPolicyDocuments),
			Help: ds.M(i18n.AgentAdminDocumentsHint), Wide: true},
	}
}

// agentAdminModelFields are the routes, one alias and its model a line,
// with the platform's aliases named, and the models allowed, one a line.
func agentAdminModelFields(f AgentAdminPolicyForm) []ds.Field {
	routesHelp := ds.M(i18n.AgentAdminRoutesHint, strings.Join(f.Aliases, ", "))
	if len(f.Aliases) == 0 {
		routesHelp = ds.M(i18n.AgentAdminRoutesHintNone)
	}
	area := templ.Attributes{"autocomplete": "off", "spellcheck": "false"}
	return []ds.Field{
		{Kind: ds.TextAreaField, ID: "agentadmin-routes", Name: FieldAgentAdminRoutes, Label: ds.M(i18n.AgentAdminRoutesTitle), Help: routesHelp,
			Optional: true, Wide: true, Attrs: area},
		{Kind: ds.TextAreaField, ID: "agentadmin-models", Name: FieldAgentAdminModels, Label: ds.M(i18n.AgentAdminModelsTitle),
			Help: ds.M(i18n.AgentAdminModelsHint), Optional: true, Wide: true, Attrs: area},
	}
}
