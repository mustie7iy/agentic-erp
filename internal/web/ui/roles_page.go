package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AccessRole is a role's page on the document template (getRole; SAP
// PFCG's role): its code, name, status and description; what was just
// done; the ways to its texts' form and to a new grant for a person who
// may manage access; its permission grants, those valid today unless all
// are asked for, each with the way to its end while it has not ended; and
// the principals holding it today. The page computes nothing: what the
// role grants and who holds it are the API's answers.
func AccessRole(s Shell, rp AccessRolePage) templ.Component { return Screen(s, accessRoleDocument(rp)) }

// accessRoleDocument fills the document.
func accessRoleDocument(rp AccessRolePage) ds.DocumentPage {
	description := none
	if rp.Description != "" {
		description = ds.Data(rp.Description)
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AccessRoleTitle), Href: RolesPath}, {Label: ds.Raw(rp.Code)}},
			Title:      ds.M(i18n.AccessRoleOne), Code: rp.Code, Sub: ds.Raw(rp.Name), Status: accessRoleTag(rp.Status, rp.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AccessRoleDescription), Value: description}}},
		},
		Notice: doneOrRefused("accessrole-done", rp.Done, nil),
		Body: ds.Group(accessRoleActions(rp), ds.Card{Title: ds.M(i18n.AccessRoleGrantsTitle), Body: accessRoleGrants(rp)},
			ds.Card{Title: ds.M(i18n.AccessRoleHoldersTitle), Body: accessRoleHolders(rp)}),
	}
	if rp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: rp.Audit, Icon: "history"}
	}
	return p
}

// accessRoleActions are the ways to the role's forms, the texts' first,
// or why there are none.
func accessRoleActions(rp AccessRolePage) templ.Component {
	if rp.Edit == "" && rp.Grant == "" {
		return ds.Note{Body: ds.M(i18n.AccessRoleNotYours), Muted: true}
	}
	return ds.Region{Row: true, Body: ds.Group(
		ds.Button{Label: ds.M(i18n.AccessRoleEditButton), Href: rp.Edit, Attrs: templ.Attributes{"id": "accessrole-edit"}},
		ds.Button{Label: ds.M(i18n.AccessRoleGrantButton), Href: rp.Grant, Icon: "add", Attrs: templ.Attributes{"id": "accessrole-grant"}})}
}

// accessRoleGrants are the role's grants as the tab chose them, a page at
// a time, each ending at its day or open-ended; the API's refusal in
// their place.
func accessRoleGrants(rp AccessRolePage) templ.Component {
	tabs := statusTabs(i18n.AccessRoleGrantsTabs, rp.GrantTabs)
	if rp.GrantsError != nil {
		return ds.Group(tabs, RefusalMessage(*rp.GrantsError))
	}
	t := ds.Table{Caption: ds.M(i18n.AccessRoleGrantsTitle), Density: "compact",
		Columns: append(columns([]i18n.Key{i18n.AccessRolePermission, i18n.AccessRoleFrom, i18n.AccessRoleTo}),
			ds.Column{Label: ds.M(i18n.AccessRoleActions), Hidden: true}),
		Empty:      ds.Empty{Icon: "person-key", Title: ds.M(i18n.AccessRoleGrantsNone), Body: ds.M(i18n.AccessRoleGrantsNoneHint)},
		Pagination: ds.Pagination{Next: rp.GrantsMore}}
	for _, g := range rp.Grants {
		end := none
		if g.End != "" {
			end = ds.Link{Label: ds.M(i18n.AccessRoleEndLink, g.Code), Href: g.End}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(g.Code), ds.Date(g.From), accessRoleEnd(g.To), end}})
	}
	return ds.Group(tabs, t)
}

// accessRoleHolders are the principals holding the role today, each
// leading to their page, a page at a time; the API's refusal in their
// place.
func accessRoleHolders(rp AccessRolePage) templ.Component {
	if rp.HoldersError != nil {
		return RefusalMessage(*rp.HoldersError)
	}
	t := ds.Table{Caption: ds.M(i18n.AccessRoleHoldersTitle), Density: "compact",
		Columns:    columns([]i18n.Key{i18n.AccessRoleHolder, i18n.AccessRoleFrom, i18n.AccessRoleTo}),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.AccessRoleHoldersNone), Body: ds.M(i18n.AccessRoleHoldersNoneHint)},
		Pagination: ds.Pagination{Next: rp.HoldersMore}}
	for _, h := range rp.Holders {
		who := templ.Component(principal(h.Who))
		if h.Who.Text == "" {
			who = ds.M(i18n.AccessRoleUnnamed)
		}
		t.Rows = append(t.Rows, ds.Row{Href: h.Path, Cells: []templ.Component{who, ds.Date(h.From), accessRoleEnd(h.To)}})
	}
	return t
}
