package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// agentAdminPolicyStatus is whether the tenant's AI runs, as the API says
// (active), as a tag: suspended by the platform's operators, which wins
// over the tenant's switch, off, or on.
func agentAdminPolicyStatus(p AgentAdminPolicyPage) ds.Tag {
	switch {
	case p.Suspended:
		return ds.Tag{Label: ds.M(i18n.AgentAdminPolicySuspended), Tone: ds.Danger}
	case !p.Active:
		return ds.Tag{Label: ds.M(i18n.AgentAdminPolicyOff), Tone: ds.Warning}
	}
	return ds.Tag{Label: ds.M(i18n.AgentAdminPolicyOn), Tone: ds.Success}
}

// agentAdminYesNo is a yes or a no.
func agentAdminYesNo(yes bool) ds.Msg {
	if yes {
		return ds.M(i18n.AgentAdminYes)
	}
	return ds.M(i18n.AgentAdminNo)
}

// agentAdminCap is the monthly cap, or the word for none.
func agentAdminCap(c *Money) templ.Component {
	if c == nil {
		return ds.M(i18n.AgentAdminNoCap)
	}
	return money(*c)
}

// AIPolicy is the tenant's AI policy with its usage of a month
// (getAiPolicy, getAiUsage; ADR-0036): read first, changed behind a
// button, the current month's usage unless another is asked.
func AIPolicy(s Shell, p AgentAdminPolicyPage) templ.Component {
	return Screen(s, agentAdminPolicyPage(p))
}

// agentAdminPolicyPage fills the document: the operators' suspension
// first, then the routes, the models allowed and the usage.
func agentAdminPolicyPage(p AgentAdminPolicyPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.AgentAdminPolicyEnabled), Value: agentAdminYesNo(p.Enabled)},
		{Label: ds.M(i18n.AgentAdminPolicyCap), Value: agentAdminCap(p.Cap)},
		{Label: ds.M(i18n.AgentAdminPolicyDocuments), Value: agentAdminYesNo(p.Documents)},
		{Label: ds.M(i18n.AgentAdminPolicyVersion), Value: number(p.Version)}}
	if p.Updated != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentAdminUpdated), Value: ds.DateTime(*p.Updated)},
			ds.Fact{Label: ds.M(i18n.AgentAdminUpdatedBy), Value: agentAdminName(p.UpdatedBy)})
	} else {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AgentAdminUpdated), Value: ds.M(i18n.AgentAdminPolicyDefaults)})
	}
	doc := ds.DocumentPage{
		Header: ds.PageHeader{Title: ds.M(i18n.AgentAdminNavPolicy), Sub: ds.M(i18n.AgentAdminPolicyLead), Status: agentAdminPolicyStatus(p),
			Facts: ds.Facts{Items: facts}},
		Body: ds.Group(agentAdminPolicyCards(p)...),
	}
	if p.Done != "" {
		doc.Notice = ds.Message{Tone: ds.Success, ID: "agentadmin-done", Title: ds.M(p.Done)}
	}
	if p.Edit != "" {
		doc.Header.Actions = ds.Button{Label: ds.M(i18n.AgentAdminPolicyEdit), Kind: ds.Primary, Icon: "edit", Href: p.Edit,
			Attrs: templ.Attributes{"id": "agentadmin-edit"}}
	}
	return doc
}

// agentAdminPolicyCards are the page's sections.
func agentAdminPolicyCards(p AgentAdminPolicyPage) []templ.Component {
	var cards []templ.Component
	if p.Suspended {
		cards = append(cards, ds.Message{Tone: ds.Danger, ID: "agentadmin-suspended", Title: ds.M(i18n.AgentAdminSuspendedTitle),
			Body: ds.Group(ds.M(i18n.AgentAdminSuspendedBody), ds.Data(p.SuspendedReason))})
	}
	models := templ.Component(ds.M(i18n.AgentAdminAnyModel))
	if len(p.Models) > 0 {
		codes := make([]templ.Component, 0, len(p.Models))
		for _, m := range p.Models {
			codes = append(codes, ds.Code(m))
		}
		models = ds.Group(codes...)
	}
	return append(cards, ds.Card{Title: ds.M(i18n.AgentAdminRoutesTitle), Body: agentAdminRouteTable(p.Routes)},
		ds.Card{Title: ds.M(i18n.AgentAdminModelsTitle), Body: models},
		ds.Card{Title: ds.M(i18n.AgentAdminUsageTitle), Body: agentAdminUsage(p)})
}

// agentAdminRouteTable is where each of the platform's aliases routes,
// those the tenant's own routes set marked.
func agentAdminRouteTable(routes []AgentAdminRoute) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AgentAdminRoutesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AgentAdminAlias, i18n.AgentAdminModel, i18n.AgentAdminRouteSetBy}),
		Empty:   ds.Empty{Icon: "branch", Title: ds.M(i18n.AgentAdminRoutesEmpty)}}
	for _, r := range routes {
		by := ds.Tag{Label: ds.M(i18n.AgentAdminRoutePlatform)}
		if r.Own {
			by = ds.Tag{Label: ds.M(i18n.AgentAdminRouteTenant), Tone: ds.Info}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Alias), ds.Code(r.Model), by}})
	}
	return t
}

// agentAdminUsage is the month's usage under the month's filter: its
// figures and who called; a month that is not one, or the API's refusal,
// in their place.
func agentAdminUsage(p AgentAdminPolicyPage) templ.Component {
	bar := ds.FilterBar{Action: AIPolicyPath, Clear: AIPolicyPath, Fields: []ds.Field{{ID: "agentadmin-month", Name: FieldAgentAdminMonth,
		Label: ds.M(i18n.AgentAdminMonth), Help: ds.M(i18n.AgentAdminMonthHint), Value: p.Month, Code: true,
		Attrs: templ.Attributes{"autocomplete": "off", "inputmode": "numeric", "maxlength": "7"}}}}
	switch {
	case p.MonthInvalid:
		return ds.Group(bar, ds.Message{Tone: ds.Danger, ID: "agentadmin-month-invalid", Title: ds.M(i18n.AgentAdminMonthInvalid)})
	case p.UsageRefusal != nil:
		return ds.Group(bar, RefusalMessage(*p.UsageRefusal))
	case p.Usage == nil:
		return bar
	}
	u := *p.Usage
	facts := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AgentAdminMonth), Value: ds.Code(u.Month)},
		{Label: ds.M(i18n.AgentAdminCalls), Value: agentAdminCount(u.Calls)}, {Label: ds.M(i18n.AgentAdminCost), Value: money(u.Cost)},
		{Label: ds.M(i18n.AgentAdminPolicyCap), Value: agentAdminCap(u.Cap)}}}
	t := ds.Table{Caption: ds.M(i18n.AgentAdminUsageCaption), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AgentAdminWho, i18n.AgentAdminCalls, i18n.AgentAdminInputTokens, i18n.AgentAdminOutputTokens,
			i18n.AgentAdminCacheWrite, i18n.AgentAdminCacheRead, i18n.AgentAdminRedactions, i18n.AgentAdminCost}, i18n.AgentAdminCalls,
			i18n.AgentAdminInputTokens, i18n.AgentAdminOutputTokens, i18n.AgentAdminCacheWrite, i18n.AgentAdminCacheRead, i18n.AgentAdminRedactions,
			i18n.AgentAdminCost),
		Empty: ds.Empty{Icon: "data-bar-vertical", Title: ds.M(i18n.AgentAdminUsageEmpty)}}
	for _, r := range u.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{agentAdminName(r.Who), agentAdminCount(r.Calls), agentAdminCount(r.Input),
			agentAdminCount(r.Output), agentAdminCount(r.CacheWrite), agentAdminCount(r.CacheRead), agentAdminCount(r.Redactions), money(r.Cost)}})
	}
	parts := []templ.Component{bar, facts, t}
	if u.More > 0 {
		parts = append(parts, ds.Note{Body: ds.M(i18n.AgentAdminUsageMore, strconv.Itoa(u.More)), Muted: true})
	}
	return ds.Group(parts...)
}
