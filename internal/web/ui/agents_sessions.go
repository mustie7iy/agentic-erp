package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// agentAdminStatuses are a session's statuses in their words and tones; a
// status the API adds later is shown as it wrote it.
var agentAdminStatuses = map[string]struct {
	key  i18n.Key
	tone string
}{
	"running": {i18n.AgentAdminStatusRunning, ds.Info}, "completed": {i18n.AgentAdminStatusCompleted, ds.Success},
	"failed": {i18n.AgentAdminStatusFailed, ds.Danger}, "refused": {i18n.AgentAdminStatusRefused, ds.Warning},
}

// agentAdminStatus is a session's status as a tag, in its word.
func agentAdminStatus(status string) ds.Tag {
	if s, ok := agentAdminStatuses[status]; ok {
		return ds.Tag{Label: ds.M(s.key), Tone: s.tone}
	}
	return ds.Tag{Label: ds.Raw(status)}
}

// agentAdminCount is a count of calls or tokens, grouped as the locale
// groups numbers.
func agentAdminCount(n int64) ds.Amount { return ds.Number(strconv.FormatInt(n, 10)) }

// agentAdminEnded is when a session ended, the dash while it runs.
func agentAdminEnded(s AgentAdminSessionRow) templ.Component {
	if s.Ended == nil {
		return none
	}
	return ds.DateTime(*s.Ended)
}

// AgentSessions is the agent sessions' list (listAgentSessions, ADR-0036):
// every agent's sessions, or one agent's, newest first, by status, each
// with its purpose, model, tokens and cost.
func AgentSessions(s Shell, l AgentAdminSessionList) templ.Component {
	return Screen(s, agentAdminSessionsPage(l))
}

// agentAdminSessionsPage fills the list: the agent filtered to is said
// with the way to every agent's sessions; a filter that is not one or the
// API's refusal takes the table's place.
func agentAdminSessionsPage(l AgentAdminSessionList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.AgentAdminNav), Sub: ds.M(i18n.AgentAdminSessionsLead), Tabs: statusTabs(i18n.AgentAdminTabs, l.Tabs)}
	p := ds.ListPage{Header: header}
	if l.Agent != "" {
		p.Filters = ds.FilterBar{Action: AgentSessionsPath, Clear: AgentSessionsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
			Fields: []ds.Field{{ID: "agentadmin-agent", Name: FieldAgentAdminAgent, Label: ds.M(i18n.AgentAdminAgent), Value: l.Agent, Code: true,
				ReadOnly: true, Help: agentAdminWho(l.AgentName)}}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AgentAdminSessionsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = agentAdminSessionTable(l)
	}
	return p
}

// agentAdminWho is a principal's name as a message, the unknown one's
// word where the API named none.
func agentAdminWho(n Name) ds.Msg {
	if n.Text == "" {
		return ds.M(i18n.AgentAdminUnknown)
	}
	return ds.Raw(n.Text)
}

// agentAdminName is a principal by name, an agent marked as one; the word
// for unknown where the API named none.
func agentAdminName(n Name) templ.Component {
	if n.Text == "" {
		return ds.M(i18n.AgentAdminUnknown)
	}
	return principal(n)
}

// agentAdminSessionTable is a page of sessions, each leading to its page.
func agentAdminSessionTable(l AgentAdminSessionList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AgentAdminSessionsCaption),
		Columns: columns([]i18n.Key{i18n.AgentAdminStarted, i18n.AgentAdminAgent, i18n.AgentAdminPurpose, i18n.AgentAdminModel, i18n.AgentAdminStatus,
			i18n.AgentAdminInputTokens, i18n.AgentAdminOutputTokens, i18n.AgentAdminCost, i18n.AgentAdminEnded},
			i18n.AgentAdminInputTokens, i18n.AgentAdminOutputTokens, i18n.AgentAdminCost),
		Empty:      ds.Empty{Icon: "bot", Title: ds.M(i18n.AgentAdminSessionsEmpty), Body: ds.M(i18n.AgentAdminSessionsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Started), agentAdminName(r.Agent), ds.Data(r.Purpose),
			code(r.Model), agentAdminStatus(r.Status), agentAdminCount(r.InputTokens), agentAdminCount(r.OutputTokens), optionalMoney(r.Cost),
			agentAdminEnded(r)}})
	}
	return t
}

// AgentSessionDocument is a session's page on the document template
// (ADR-0036): what the agent worked on and with which model, what it used,
// its tool calls in order and the recommendations it made.
func AgentSessionDocument(s Shell, p AgentAdminSessionPage) templ.Component {
	return Screen(s, agentAdminSessionPage(p))
}

// agentAdminSessionPage fills the document.
func agentAdminSessionPage(p AgentAdminSessionPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.AgentAdminAgent), Value: agentAdminName(p.Agent)}, {Label: ds.M(i18n.AgentAdminModel), Value: code(p.Model)},
		{Label: ds.M(i18n.AgentAdminInputTokens), Value: agentAdminCount(p.InputTokens)},
		{Label: ds.M(i18n.AgentAdminOutputTokens), Value: agentAdminCount(p.OutputTokens)},
		{Label: ds.M(i18n.AgentAdminCost), Value: optionalMoney(p.Cost)}, {Label: ds.M(i18n.AgentAdminStarted), Value: ds.DateTime(p.Started)},
		{Label: ds.M(i18n.AgentAdminEnded), Value: agentAdminEnded(AgentAdminSessionRow{Ended: p.Ended})},
		{Label: ds.M(i18n.AgentAdminUpdated), Value: ds.DateTime(p.Updated)}}
	doc := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AgentAdminNav), Href: AgentSessionsPath}, {Label: ds.Raw(p.Purpose)}},
			Title:      ds.M(i18n.AgentAdminSessionTitle), Sub: ds.Raw(p.Purpose), Status: agentAdminStatus(p.Status), Facts: ds.Facts{Items: facts},
		},
		Body: ds.Group(ds.Card{Title: ds.M(i18n.AgentAdminCallsTitle), Body: agentAdminCalls(p)},
			ds.Card{Title: ds.M(i18n.AgentAdminSessionRecsTitle), Body: agentAdminSessionRecs(p)}),
	}
	var actions []templ.Component
	if p.AgentSessions != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AgentAdminAgentSessions), Href: p.AgentSessions, Icon: "bot"})
	}
	if p.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: p.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		doc.Header.Actions = ds.Group(actions...)
	}
	return doc
}

// agentAdminCalls are the session's tool calls in order with the way to
// the next page, or the API's refusal in their place.
func agentAdminCalls(p AgentAdminSessionPage) templ.Component {
	if p.CallsRefusal != nil {
		return RefusalMessage(*p.CallsRefusal)
	}
	t := ds.Table{Caption: ds.M(i18n.AgentAdminCallsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AgentAdminSeq, i18n.AgentAdminTool, i18n.AgentAdminInput, i18n.AgentAdminResult, i18n.AgentAdminCallFailed,
			i18n.AgentAdminCalledAt}, i18n.AgentAdminSeq),
		Empty: ds.Empty{Icon: "wrench", Title: ds.M(i18n.AgentAdminCallsEmpty)}, Pagination: ds.Pagination{Next: p.CallsMore}}
	linked := false
	for _, c := range p.Calls {
		failed := ds.Tag{Label: ds.M(i18n.AgentAdminCallOK), Tone: ds.Success}
		if c.Failed {
			failed = ds.Tag{Label: ds.M(i18n.AgentAdminCallError), Tone: ds.Danger}
		}
		result := templ.Component(none)
		if c.Result != "" {
			result = ds.Data(c.Result)
		}
		tool := code(c.Tool)
		if c.Source != nil {
			linked, tool = true, ds.Group(ds.Link{Label: ds.M(c.Source.Label), Href: c.Source.Path}, ds.Note{Body: code(c.Tool), Muted: true})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(c.Seq), tool, code(c.Input), result, failed, ds.DateTime(c.At)}})
	}
	if linked {
		return ds.Group(ds.Note{Body: ds.M(i18n.AgentAdminCallsHint), Muted: true}, t)
	}
	return t
}

// agentAdminSessionRecs are the session's recommendations with the way
// to all of them, or the API's refusal in their place.
func agentAdminSessionRecs(p AgentAdminSessionPage) templ.Component {
	if p.RecsRefusal != nil {
		return RefusalMessage(*p.RecsRefusal)
	}
	return ds.Group(agentAdminRecTable(AgentAdminRecList{Rows: p.Recs}), ds.Link{Label: ds.M(i18n.AgentAdminRecsAll), Href: p.RecsAll})
}
