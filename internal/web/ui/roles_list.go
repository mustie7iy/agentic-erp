package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AccessRoles is the roles' list (listRoles; SAP PFCG's list of roles):
// the active ones first, by code, each with its name, how many
// permissions it grants today and its status; a new role is the page's
// primary action for a person who may manage access.
func AccessRoles(s Shell, l AccessRoleList) templ.Component { return Screen(s, accessRolesPage(l)) }

// accessRolesPage fills the list: a filter in the address that is not
// valid, or the API's refusal, takes the table's place.
func accessRolesPage(l AccessRoleList) ds.ListPage {
	p := ds.ListPage{Header: accessRoleListHeader(i18n.AccessRoleTitle, i18n.AccessRoleLead, i18n.AccessRoleTabs, l.Tabs, i18n.AccessRoleNew, l.New)}
	if l.Invalid {
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AccessRoleRefused), Body: ds.M(i18n.FilterInvalid)}
		return p
	}
	if p.Notice = accessRoleRefusal(l.Refusal); p.Notice == nil {
		p.Table = accessRoleTable(l)
	}
	return p
}

// accessRoleListHeader is a list's header: its title, lead and tabs, and
// its new object's way as the primary action when there is one.
func accessRoleListHeader(title, lead, tabsLabel i18n.Key, tabs []StatusTab, newLabel i18n.Key, newPath string) ds.PageHeader {
	h := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead), Tabs: statusTabs(tabsLabel, tabs)}
	if newPath != "" {
		h.Actions = ds.Button{Label: ds.M(newLabel), Kind: ds.Primary, Icon: "add", Href: newPath}
	}
	return h
}

// accessRoleTable is a page of roles, each leading to its page.
func accessRoleTable(l AccessRoleList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AccessRoleCaption),
		Columns: columns([]i18n.Key{i18n.AccessRoleCode, i18n.AccessRoleName, i18n.AccessRolePermCount, i18n.AccessRoleStatus},
			i18n.AccessRolePermCount),
		Empty:      ds.Empty{Icon: "person-key", Title: ds.M(i18n.AccessRoleEmpty), Body: ds.M(i18n.AccessRoleEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), number(r.Permissions),
			accessRoleTag(r.Status, r.State)}})
	}
	return t
}

// accessRoleTag is a role's status in its words: active in the success
// tone, any other neutral.
func accessRoleTag(l Label, state string) ds.Tag {
	if state == "active" {
		return labelTag(l, ds.Success)
	}
	return labelTag(l, ds.Neutral)
}

// accessRoleEnd is the end (exclusive) of a validity: the day, or the
// words for an open end.
func accessRoleEnd(to time.Time) templ.Component {
	if to.IsZero() {
		return ds.M(i18n.AccessRoleOpenEnd)
	}
	return ds.Date(to)
}

// SodRules is the segregation-of-duties rules' list (listSodRules): the
// rules in force today first, each pair of permissions no one may hold
// both of, why, and its validity; a new rule is the page's primary
// action for a person who may manage access.
func SodRules(s Shell, l SodRuleList) templ.Component { return Screen(s, sodRulesPage(l)) }

// sodRulesPage fills the list; the API's refusal takes the table's place.
func sodRulesPage(l SodRuleList) ds.ListPage {
	p := ds.ListPage{Header: accessRoleListHeader(i18n.SodRuleTitle, i18n.SodRuleLead, i18n.SodRuleTabs, l.Tabs, i18n.SodRuleNew, l.New)}
	if p.Notice = accessRoleRefusal(l.Refusal); p.Notice != nil {
		return p
	}
	t := ds.Table{Caption: ds.M(i18n.SodRuleCaption),
		Columns:    columns([]i18n.Key{i18n.SodRuleA, i18n.SodRuleB, i18n.SodRuleWhy, i18n.AccessRoleFrom, i18n.AccessRoleTo}),
		Empty:      ds.Empty{Icon: "scales", Title: ds.M(i18n.SodRuleEmpty), Body: ds.M(i18n.SodRuleEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.A), ds.Code(r.B), ds.Excerpt(r.Description),
			ds.Date(r.From), accessRoleEnd(r.To)}})
	}
	p.Table = t
	return p
}
