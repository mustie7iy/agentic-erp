package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// agentAdminOutcome is what was decided on a recommendation as a tag: open
// while nothing was, accepted the good one; an outcome the API adds later
// is shown as it wrote it.
func agentAdminOutcome(l Label) ds.Tag {
	switch l.Raw {
	case "":
		return labelTag(l, ds.Warning)
	case "accepted":
		return labelTag(l, ds.Success)
	}
	return labelTag(l, ds.Neutral)
}

// Recommendations is the recommendations' list (listRecommendations,
// ADR-0036): what agents recommended on the tenant's objects, newest
// first, by what people decided.
func Recommendations(s Shell, l AgentAdminRecList) templ.Component {
	return Screen(s, agentAdminRecsPage(l))
}

// agentAdminRecsPage fills the list: the kind of object is its filter; a
// filter that is not one or the API's refusal takes the table's place.
func agentAdminRecsPage(l AgentAdminRecList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.AgentAdminNavRecommendations), Sub: ds.M(i18n.AgentAdminRecsLead),
		Tabs: statusTabs(i18n.AgentAdminOutcomeTabs, l.Tabs)}
	p := ds.ListPage{Header: header, Filters: ds.FilterBar{Action: RecommendationsPath, Clear: RecommendationsPath,
		Hidden: []ds.Hidden{{Name: FieldAgentAdminOutcome, Value: l.Outcome}},
		Fields: []ds.Field{{ID: "agentadmin-object-type", Name: FieldAgentAdminObjectType, Label: ds.M(i18n.AgentAdminObjectType),
			Help: ds.M(i18n.AgentAdminObjectTypeHint), Value: l.ObjectType, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}}}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AgentAdminRecsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = agentAdminRecTable(l)
	}
	return p
}

// agentAdminRecTable is a page of recommendations, each leading to its
// page.
func agentAdminRecTable(l AgentAdminRecList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AgentAdminRecsCaption),
		Columns: columns([]i18n.Key{i18n.AgentAdminCreated, i18n.AgentAdminObjectType, i18n.AgentAdminKind, i18n.AgentAdminContent, i18n.AgentAdminAgent,
			i18n.AgentAdminOutcome}),
		Empty:      ds.Empty{Icon: "sparkle", Title: ds.M(i18n.AgentAdminRecsEmpty), Body: ds.M(i18n.AgentAdminRecsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Created), labelMsg(r.ObjectType), labelMsg(r.Kind),
			ds.Data(r.Content), agentAdminName(r.Agent), agentAdminOutcome(r.Outcome)}})
	}
	return t
}

// RecommendationDocument is a recommendation's page on the document
// template (ADR-0036): what an agent recommended on which object and why,
// and what a person decided. Agents recommend; people decide, on the
// object's own page or, for a count proposal, on this one.
func RecommendationDocument(s Shell, p AgentAdminRecPage) templ.Component {
	return Screen(s, agentAdminRecPage(p))
}

// agentAdminRecPage fills the document: the object's page and the
// session's are its facts' links, the way to decide its one primary
// action while it is open.
func agentAdminRecPage(p AgentAdminRecPage) ds.DocumentPage {
	object := templ.Component(ds.Code(p.ObjectID))
	if p.Object != "" {
		object = ds.Link{Label: ds.M(i18n.AgentAdminObjectOpen), Href: p.Object}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.AgentAdminObjectType), Value: labelMsg(p.ObjectType)}, {Label: ds.M(i18n.AgentAdminObject), Value: object},
		{Label: ds.M(i18n.AgentAdminAgent), Value: agentAdminName(p.Agent)},
		{Label: ds.M(i18n.AgentAdminSessionTitle), Value: ds.Link{Label: ds.M(i18n.AgentAdminSessionOpen), Href: p.Session}},
		{Label: ds.M(i18n.AgentAdminCreated), Value: ds.DateTime(p.Created)}}
	if p.Decided {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentAdminDecidedBy), Value: agentAdminName(p.DecidedBy)},
			ds.Fact{Label: ds.M(i18n.AgentAdminDecidedAt), Value: ds.DateTime(p.Updated)})
	}
	doc := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AgentAdminNavRecommendations), Href: RecommendationsPath}, {Label: labelMsg(p.Kind)}},
			Title:      ds.M(i18n.AgentAdminRecTitle), Sub: labelMsg(p.Kind), Status: agentAdminOutcome(p.Outcome), Facts: ds.Facts{Items: facts},
		},
		Body: ds.Card{Title: ds.M(i18n.AgentAdminContent), Body: ds.Note{Body: ds.Data(p.Content), Data: true}},
	}
	var actions []templ.Component
	if p.Decide != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AgentAdminDecide), Kind: ds.Primary, Href: p.Decide})
	}
	if p.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: p.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		doc.Header.Actions = ds.Group(actions...)
	}
	if p.Count != nil {
		doc.Notice, doc.Body = countProposalNotices(*p.Count), ds.Group(countProposalCards(*p.Count)...)
	}
	return doc
}
