package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// agentRunComponents are the agent runs' screens (batch 129, lane
// askscreen) and their parts, with the variants their branches need.
func agentRunComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"AgentRuns":                  AgentRuns(signedIn(), agentRunListOf(true)),
		"agentrun list plain":        agentRunsPage(agentRunListOf(false)),
		"agentrun list refused":      agentRunsPage(AgentRunList{Refusal: &r}),
		"agentrun list invalid":      agentRunsPage(AgentRunList{Invalid: true}),
		"AgentRunDocument":           AgentRunDocument(signedIn(), agentRunPageOf(true)),
		"agentrun page cancelled":    agentRunDocument(agentRunPageOf(false)),
		"AgentRunFormPage":           AgentRunFormPage(signedIn(), agentRunFormOf(true)),
		"agentrun form plain":        agentRunFormPage(agentRunFormOf(false)),
		"agentrun form none":         agentRunFormPage(AgentRunForm{Agent: Label{Key: i18n.AgentRunAgentRisk, Raw: "risk"}}),
		"agentrun form barred":       agentRunFormPage(AgentRunForm{Barred: true}),
		"agentrun form picked":       agentRunFormPage(laAgentRunPicked()),
		"agentrun form choices":      agentRunFormPage(agentRunChoicesOf()),
		"agentrun form choices none": agentRunFormPage(AgentRunForm{}),
		"agentrun form policy":       agentRunFormPage(AgentRunForm{Agent: Label{Raw: "risk"}, Refusal: &r, Policy: AIPolicyPath}),
	}
}

// agentRunListOf is the runs' list with a row of each status the
// workspace has words for and one it does not, a next page and the way
// to ask; or one row and nothing more.
func agentRunListOf(full bool) AgentRunList {
	row := AgentRunRow{Path: AgentRunPath("1"), Agent: Label{Key: i18n.AgentRunAgentBids, Raw: "bid-compare"}, Parameters: "rfq=0192",
		Status: Label{Key: i18n.AgentRunStatusQueued, Raw: "queued"}, By: Name{Text: "Avery"}, Asked: day}
	if !full {
		return AgentRunList{Rows: []AgentRunRow{row}}
	}
	cancelled, other := row, row
	cancelled.Status = Label{Key: i18n.AgentRunStatusCancelled, Raw: "cancelled"}
	other.Status, other.Agent = Label{Raw: "running"}, Label{Raw: "new-agent"}
	return AgentRunList{Status: "queued", Mine: true, Agents: []LabelOption{{Value: "risk", Label: Label{Key: i18n.AgentRunAgentRisk}, Selected: true}},
		Rows: []AgentRunRow{row, cancelled, other}, More: AgentRunsPath + "?page=t", New: NewAgentRunPath,
		Tabs: []StatusTab{{Label: i18n.AgentRunTabAll, Path: AgentRunsPath}, {Label: i18n.AgentRunStatusQueued, Path: AgentRunsPath + "?status=queued",
			Current: true}}}
}

// agentRunPageOf is a run's page: queued, the person's to cancel, just
// asked, with a refusal; or cancelled, with why it is not cancelled again
// and no parameters.
func agentRunPageOf(queued bool) AgentRunPage {
	d := AgentRunPage{ID: "1", Operation: "2", AgentRuns: AgentRunsPath + "?agent=bid-compare", Audit: "/audit?object=1",
		Agent: Label{Key: i18n.AgentRunAgentBids, Raw: "bid-compare"}, Lead: i18n.AgentRunLeadBids, By: Name{Text: "Avery"}, Asked: day, Updated: day}
	if !queued {
		d.Status, d.Cancelled, d.CancelledBy, d.Why = Label{Key: i18n.AgentRunStatusCancelled, Raw: "cancelled"}, &day, Name{Text: "Avery"},
			i18n.AgentRunNotQueued
		d.Lead, d.Audit = "", ""
		return d
	}
	r := refusal()
	d.Status, d.Queued, d.Done, d.Refusal = Label{Key: i18n.AgentRunStatusQueued, Raw: "queued"}, true, i18n.AgentRunDoneAsked, &r
	d.Params = []AgentRunParam{{Label: Label{Key: i18n.AgentRunParamRfq, Raw: "rfq"}, Value: "0192"}, {Label: Label{Raw: "other"}, Value: "x"}}
	d.Cancel = &AgentRunAction{Action: AgentRunCancelPath("1"), CSRF: "c", ETag: `"1"`, Key: "k"}
	return d
}

// agentRunFormOf is an agent's form: every kind of field, each error,
// and a refusal with all it adds; or the fields alone.
func agentRunFormOf(full bool) AgentRunForm {
	f := AgentRunForm{Agent: Label{Key: i18n.AgentRunAgentSavings, Raw: "savings"}, Lead: i18n.AgentRunLeadSavings, CSRF: "c", Key: "k",
		Fields: []AgentRunField{
			{Name: "parameters.company", Kind: AgentRunCode, Label: i18n.AgentRunParamCompany, Help: i18n.AgentRunHelpCompany, Required: true},
			{Name: "parameters.period.from", Kind: AgentRunDate, Label: i18n.AgentRunParamPeriodFrom},
			{Name: "parameters.add", Kind: AgentRunCodes, Label: i18n.AgentRunParamAdd},
			{Name: "parameters.max", Kind: AgentRunNumber, Label: i18n.AgentRunParamMax},
			{Name: "parameters.process", Kind: AgentRunText, Label: i18n.AgentRunParamProcess},
		}, Values: map[string]string{"parameters.company": "1000"}}
	if !full {
		return f
	}
	r := refusal()
	f.Errors = map[string]FormSaid{"parameters.company": {Key: i18n.AgentRunRequired}, "parameters.max": {Key: i18n.AgentRunInvalidCount}}
	f.Refusal, f.Detail, f.Queued, f.RetryAt = &r, "missing agents.run.request", AgentRunPath("1"), &day
	return f
}

// agentRunChoicesOf is the agents to choose from, one taking parameters,
// one none, after an agent that may not be asked for.
func agentRunChoicesOf() AgentRunForm {
	return AgentRunForm{Unknown: true, Choices: []AgentRunChoice{
		{Label: i18n.AgentRunAgentBids, Lead: i18n.AgentRunLeadBids, Takes: []i18n.Key{i18n.AgentRunParamCompany, i18n.AgentRunParamRfq},
			Path: NewAgentRunPath + "?agent=bid-compare"},
		{Label: i18n.AgentRunAgentRisk, Lead: i18n.AgentRunLeadRisk, Path: NewAgentRunPath + "?agent=risk"},
	}}
}
