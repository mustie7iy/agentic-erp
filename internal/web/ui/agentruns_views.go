package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AgentRuns is the agent runs' list on the list template (ADR-0085):
// the runs people asked for, newest first, by status, of one agent or of
// the person alone when the filters say so, each linked to its page, with
// the way to ask for one.
func AgentRuns(s Shell, l AgentRunList) templ.Component {
	return Screen(s, agentRunsPage(l))
}

// agentRunsPage fills the list. Asking for a run is the page's primary
// action, for a person who may.
func agentRunsPage(l AgentRunList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.AgentRunsTitle), Sub: ds.M(i18n.AgentRunsLead), Tabs: statusTabs(i18n.AgentRunTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.AgentRunAsk), Kind: ds.Primary, Icon: "sparkle", Href: l.New,
			Attrs: templ.Attributes{"id": "agentrun-new"}}
	}
	by := AgentRunMine
	if !l.Mine {
		by = ""
	}
	bar := ds.FilterBar{Action: AgentRunsPath, Clear: AgentRunsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
		Fields: []ds.Field{
			{Kind: ds.SelectField, ID: "agentrun-filter-agent", Name: FieldAgentRunAgent, Label: ds.M(i18n.AgentRunAgent),
				Options: labelOptions(i18n.AgentRunAnyAgent, l.Agents)},
			{Kind: ds.SelectField, ID: "agentrun-filter-by", Name: FieldAgentRunBy, Label: ds.M(i18n.AgentRunAskedBy),
				Options: []ds.Option{{Label: ds.M(i18n.AgentRunByAnyone)}, {Value: AgentRunMine, Label: ds.M(i18n.AgentRunByMe), Selected: by != ""}}},
		}}
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AgentRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = agentRunsTable(l)
	}
	return p
}

// agentRunTones are the tones of the statuses the workspace knows; any
// other status the API adds is shown by its word, neutral.
var agentRunTones = map[string]string{"queued": ds.Info, "claimed": ds.Info, "running": ds.Info, "completed": ds.Success,
	"failed": ds.Danger, "refused": ds.Warning, "cancelled": ds.Neutral}

// agentRunStatus is a run's status in its words.
func agentRunStatus(l Label) ds.Tag {
	tone, ok := agentRunTones[l.Raw]
	if !ok {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// agentRunsTable is a page of runs; empty, it says how one is asked for.
func agentRunsTable(l AgentRunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.AgentRunsTitle),
		Columns: columns([]i18n.Key{i18n.AgentRunAsked, i18n.AgentRunAgent, i18n.AgentRunParams, i18n.AgentRunStatus, i18n.AgentRunAskedBy,
			i18n.AgentRunPickedUpBy}),
		Empty:      ds.Empty{Icon: "send", Title: ds.M(i18n.AgentRunsEmpty), Body: ds.M(i18n.AgentRunsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		params := templ.Component(none)
		if r.Parameters != "" {
			params = ds.Excerpt(r.Parameters)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Asked), labelMsg(r.Agent), params, agentRunStatus(r.Status),
			principal(r.By), agentRunPickedUp(r)}})
	}
	return t
}

// agentRunPickedUp is the agent that picked a run up, that a queued run
// still waits for one, or the dash for a run nobody will pick up.
func agentRunPickedUp(r AgentRunRow) templ.Component {
	switch {
	case r.Runner != nil:
		return agentAdminName(*r.Runner)
	case r.Waiting:
		return ds.Note{Body: ds.M(i18n.AgentRunWaitingShort), Muted: true}
	}
	return none
}

// AgentRunDocument is one run on the document template: its cancellation
// first (polish 2), while it is queued the runner it waits for, what was
// asked, and its record.
func AgentRunDocument(s Shell, d AgentRunPage) templ.Component {
	return Screen(s, agentRunDocument(d))
}

// agentRunDocument fills the document.
func agentRunDocument(d AgentRunPage) ds.DocumentPage {
	title := ds.M(i18n.AgentRunTitle)
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AgentRunsTitle), Href: AgentRunsPath}, {Label: title}},
			Title:      title, Sub: labelMsg(d.Agent), Status: agentRunStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AgentRunAgent), Value: ds.Code(d.Agent.Raw)},
				{Label: ds.M(i18n.AgentRunAskedBy), Value: principal(d.By)}, {Label: ds.M(i18n.AgentRunAsked), Value: ds.DateTime(d.Asked)}}},
		},
		Notice: doneOrRefused("agentrun-done", d.Done, d.Refusal),
		Body:   ds.Group(agentRunCards(d)...),
	}
	if d.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: d.Audit, Icon: "history"}
	}
	return p
}

// agentRunCards are the page's sections: what may be done, then where
// the run stands (waiting for a runner, why it ended without a result,
// what it recommended, who runs it), then what was asked and the record.
func agentRunCards(d AgentRunPage) []templ.Component {
	cards := []templ.Component{agentRunActions(d)}
	if d.Queued {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AgentRunWaitingTitle), Body: ds.Note{Body: ds.M(i18n.AgentRunWaiting)},
			Foot: ds.Link{Label: ds.M(i18n.AgentRunRefresh), Href: AgentRunPath(d.ID), Standalone: true}})
	}
	if d.Reason != nil {
		cards = append(cards, agentRunReason(*d.Reason))
	}
	if d.Session != "" {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AgentRunRecsTitle), Body: agentRunRecs(d)})
	}
	if d.Runner != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AgentRunRunnerTitle), Body: ds.Facts{Rows: true, Items: agentRunRunnerFacts(d)}, Foot: agentRunUnderWay(d)})
	}
	return append(cards, agentRunAskedCards(d)...)
}

// agentRunUnderWay is the way to see where a run a runner holds stands now,
// as a queued run has: the page does not change by itself. An ended run
// has none.
func agentRunUnderWay(d AgentRunPage) templ.Component {
	if d.Lease == nil {
		return nil
	}
	return ds.Link{Label: ds.M(i18n.AgentRunRefresh), Href: AgentRunPath(d.ID), Standalone: true}
}

// agentRunAskedCards are what was asked and the run's record.
func agentRunAskedCards(d AgentRunPage) []templ.Component {
	var cards []templ.Component
	asked := []templ.Component{}
	if d.Lead != "" {
		asked = append(asked, ds.Note{Body: ds.M(d.Lead), Muted: true})
	}
	asked = append(asked, agentRunParams(d.Params))
	cards = append(cards, ds.Card{Title: ds.M(i18n.AgentRunAskedTitle), Body: ds.Group(asked...),
		Foot: ds.Link{Label: ds.M(i18n.AgentRunOthers), Href: d.AgentRuns, Standalone: true}})
	record := []ds.Fact{{Label: ds.M(i18n.AgentRunOperation), Value: ds.Code(d.Operation)}, {Label: ds.M(i18n.AgentRunUpdated), Value: ds.DateTime(d.Updated)}}
	if d.Ended != nil {
		record = append(record, ds.Fact{Label: ds.M(i18n.AgentRunEndedAt), Value: ds.DateTime(*d.Ended)})
	}
	if d.Cancelled != nil {
		record = append(record, ds.Fact{Label: ds.M(i18n.AgentRunCancelledBy), Value: principal(d.CancelledBy)},
			ds.Fact{Label: ds.M(i18n.AgentRunCancelledAt), Value: ds.DateTime(*d.Cancelled)})
	}
	return append(cards, ds.Card{Title: ds.M(i18n.AgentRunRecordTitle), Body: ds.Facts{Rows: true, Items: record}})
}

// agentRunActions is the run's cancellation, or why there is none. A
// cancelled run is not taken up again, so the button is the dangerous
// kind.
func agentRunActions(d AgentRunPage) ds.Decisions {
	out := ds.Decisions{Label: ds.M(i18n.AgentRunActions)}
	switch a := d.Cancel; {
	case a != nil:
		out.Forms = []ds.ActionForm{{ID: "agentrun-cancel", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.AgentRunCancelHint), Submit: ds.Button{Label: ds.M(i18n.AgentRunCancelButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "agentrun-cancel-button"}}}}
	case d.Why != "":
		out.Note = ds.Note{Body: ds.M(d.Why)}
	}
	return out
}

// agentRunParams are the run's parameters, each in its words where the
// workspace knows it and its value as the API holds it; none said so.
func agentRunParams(params []AgentRunParam) templ.Component {
	if len(params) == 0 {
		return ds.Note{Body: ds.M(i18n.AgentRunNoParams)}
	}
	facts := ds.Facts{Rows: true}
	for _, p := range params {
		value := templ.Component(ds.Data(p.Value))
		if p.Invoice != "" {
			value = ds.Link{Label: ds.M(i18n.AgentRunOpenInvoice), Href: p.Invoice, Standalone: true}
		}
		facts.Items = append(facts.Items, ds.Fact{Label: labelMsg(p.Label), Value: value})
	}
	return facts
}

// agentRunReason is why the run failed or was refused: in the
// workspace's words for its code, else in the API's own, with the code
// and the API's words (what the runner or the agent said) beneath.
func agentRunReason(r AgentRunReason) ds.Card {
	title := i18n.AgentRunFailedTitle
	if r.Refused {
		title = i18n.AgentRunRefusedTitle
	}
	facts := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.AgentRunReasonCode), Value: ds.Code(r.Code)}}}
	var body []templ.Component
	switch {
	case r.Key != "":
		body = append(body, ds.Note{Body: ds.M(r.Key)})
		if r.Text != "" {
			facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.AgentRunReasonText), Value: ds.Data(r.Text)})
		}
	case r.Text != "":
		body = append(body, ds.Note{Body: ds.Data(r.Text)})
	}
	return ds.Card{Title: ds.M(title), Body: ds.Group(append(body, facts)...)}
}

// agentRunRecs are the recommendations the run's session made with the way
// to all of them, or the API's refusal in their place.
func agentRunRecs(d AgentRunPage) templ.Component {
	if d.RecsRefusal != nil {
		return RefusalMessage(*d.RecsRefusal)
	}
	return ds.Group(agentAdminRecTable(AgentAdminRecList{Rows: d.Recs}),
		ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.AgentRunSources), Value: ds.Link{Label: ds.M(i18n.AgentRunSourcesOpen), Href: d.SessionPath}}}},
		ds.Link{Label: ds.M(i18n.AgentAdminRecsAll), Href: d.RecsAll})
}

// agentRunRunnerFacts are who picked the run up and when, its hold on the
// run in plain words, and its session with the way to its page.
func agentRunRunnerFacts(d AgentRunPage) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.AgentRunPickedUpBy), Value: agentAdminName(*d.Runner)}}
	if d.Claimed != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentRunPickedUpAt), Value: ds.DateTime(*d.Claimed)})
	}
	switch l := d.Lease; {
	case l != nil && l.Passed:
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentRunLeaseLapsed), Value: ds.Group(ds.DateTime(l.Until),
			ds.Note{Body: ds.M(i18n.AgentRunLeaseLapsedHint), Muted: true})})
	case l != nil:
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentRunLeaseHeld), Value: ds.Group(ds.DateTime(l.Until),
			ds.Note{Body: ds.M(i18n.AgentRunLeaseHeldHint), Muted: true})})
	}
	if d.Session != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentRunSession), Value: ds.Link{Label: ds.Raw(d.Session), Href: d.SessionPath, Code: true}})
	}
	return facts
}
