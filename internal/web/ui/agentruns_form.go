package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AgentRunFormPage is the form that asks an agent for a run: first the
// agents a person may ask for, each with what it does and what it takes;
// then the chosen agent's parameters as fields, each with its words, its
// help and whether the agent needs it; a parameter that names a company,
// a role, a plan category, a customer or a material is picked from its
// list. A person who may not ask gets the
// page saying so in place of the form.
func AgentRunFormPage(s Shell, f AgentRunForm) templ.Component {
	return Screen(s, agentRunFormPage(f))
}

// agentRunFormPage fills the page, under the runs in the breadcrumb.
func agentRunFormPage(f AgentRunForm) templ.Component {
	title := ds.M(i18n.AgentRunNewTitle)
	header := ds.PageHeader{Title: title, Sub: ds.M(i18n.AgentRunNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AgentRunsTitle), Href: AgentRunsPath}, {Label: title}}}
	switch {
	case f.Barred:
		return barredPage(header, i18n.AgentRunBarredTitle, i18n.AgentRunBarred)
	case f.Agent.Raw == "":
		return agentRunChoices(header, f)
	}
	header.Sub = labelMsg(f.Agent)
	fields, wrong := saidWrong(f.Values, f.Errors, agentRunFields(f.Fields, f.Values))
	section := ds.Section{Title: ds.M(f.Lead), Help: ds.M(i18n.AgentRunFormHelp), Fields: fields}
	if len(fields) == 0 {
		section.Help = ds.M(i18n.AgentRunNoParamsHelp)
	}
	form := ds.Form{ID: "agentrun-form", Action: NewAgentRunPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldAgentRunAgent, Value: f.Agent.Raw}, {Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{section}, Actions: formActions(i18n.AgentRunAskButton, "agentrun-send", i18n.AgentRunChooseOther, NewAgentRunPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "agentrun-errors", Title: ds.M(i18n.AgentRunFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: agentRunRefusal(f), Form: form}
}

// agentRunChoices are the agents to choose from, each row leading to its
// form; an agent the address named that may not be asked for is said
// first.
func agentRunChoices(header ds.PageHeader, f AgentRunForm) ds.ListPage {
	t := ds.Table{Caption: ds.M(i18n.AgentRunChoicesTitle), Columns: columns([]i18n.Key{i18n.AgentRunAgent, i18n.AgentRunWhat, i18n.AgentRunTakes}),
		Empty: ds.Empty{Icon: "bot", Title: ds.M(i18n.AgentRunChoicesEmpty)}}
	for _, c := range f.Choices {
		takes := templ.Component(ds.M(i18n.AgentRunTakesNothing))
		if len(c.Takes) > 0 {
			parts := make([]templ.Component, 0, 2*len(c.Takes))
			for i, k := range c.Takes {
				if i > 0 {
					parts = append(parts, ds.Value(", "))
				}
				parts = append(parts, ds.M(k))
			}
			takes = ds.Group(parts...)
		}
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{ds.M(c.Label), ds.M(c.Lead), takes}})
	}
	p := ds.ListPage{Header: header, Table: t}
	if f.Unknown {
		p.Notice = ds.Message{Tone: ds.Warning, ID: "agentrun-unknown", Title: ds.M(i18n.AgentRunUnknownTitle), Body: ds.M(i18n.AgentRunUnknown)}
	}
	return p
}

// agentRunFields are the agent's parameters as the form's fields, one
// picked from a list as the drop-down of its entries, with the value it
// holds chosen, or the search picker of a long list.
func agentRunFields(in []AgentRunField, values map[string]string) []ds.Field {
	out := make([]ds.Field, 0, len(in))
	for _, p := range in {
		f := ds.Field{ID: "agentrun-" + strings.ReplaceAll(p.Name, ".", "-"), Name: p.Name, Label: ds.M(p.Label), Help: keyMsg(p.Help),
			Required: p.Required, Optional: !p.Required, Attrs: templ.Attributes{"autocomplete": "off"}}
		switch p.Kind {
		case AgentRunDate:
			f.Kind = ds.DateField
		case AgentRunCode:
			f.Code = true
			f.Attrs["maxlength"] = "40"
		case AgentRunCodes:
			f.Code, f.Wide = true, true
		case AgentRunNumber:
			f.Attrs["inputmode"], f.Attrs["maxlength"] = "numeric", "4"
		default:
			f.Wide = true
			f.Attrs["maxlength"] = "200"
		}
		switch {
		case p.List.Kind == "":
		case p.Choose:
			f = picked(f, p.List.Choose(values[p.Name], !p.Required, ""))
		default:
			f = searchField(f, p.List, i18n.AgentRunHelpPick)
		}
		out = append(out, f)
	}
	return out
}

// agentRunRefusal is the API's refusal of the run asked for, with what
// it adds: the API's own words naming what the person lacks, the way to
// the run already queued or back to the invoice, when the person may ask again, the AI policy's
// page.
func agentRunRefusal(f AgentRunForm) templ.Component {
	if f.Refusal == nil {
		return nil
	}
	m := RefusalMessage(*f.Refusal)
	var more []templ.Component
	if f.Detail != "" {
		more = append(more, ds.Note{Body: ds.Group(ds.M(i18n.AgentRunDetail), ds.Value(" "), ds.Data(f.Detail))})
	}
	if f.RetryAt != nil {
		more = append(more, ds.Note{Body: ds.Group(ds.M(i18n.AgentRunRetryAt), ds.Value(" "), ds.DateTime(*f.RetryAt))})
	}
	if len(more) > 0 {
		m.Body = ds.Group(append([]templ.Component{m.Body}, more...)...)
	}
	switch {
	case f.Queued != "":
		m.Actions = ds.Link{Label: ds.M(i18n.AgentRunOpenQueued), Href: f.Queued}
	case f.Invoice != "":
		m.Actions = ds.Link{Label: ds.M(i18n.AgentRunOpenInvoice), Href: f.Invoice}
	case f.Policy != "":
		m.Actions = ds.Link{Label: ds.M(i18n.AgentRunOpenPolicy), Href: f.Policy}
	}
	return m
}
