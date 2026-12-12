package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SopPlans is the S&OP plans' list (ADR-0084 As built S2n, batch 120) on
// the list template (ADR-0085): the versions by status as tabs, of a
// company or of every one, each linked to its page, with the way to a new
// review.
func SopPlans(s Shell, l SopList) templ.Component {
	return Screen(s, sopPlansPage(l))
}

// sopPlansPage fills the list. A new review is the page's primary action,
// for a person who may start one.
func sopPlansPage(l SopList) ds.ListPage {
	return statusList{Title: i18n.SopTitle, Lead: i18n.SopLead, TabsLabel: i18n.SopStatusNav, NewLabel: i18n.SopNew, RefusedTitle: i18n.SopRefusedTitle,
		Path: SopPlansPath, FilterID: "sop-company", New: l.New, Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return sopPlansTable(l) })
}

// sopPlansTable is a page of versions, the latest started first.
func sopPlansTable(l SopList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SopTitle),
		Columns: columns([]i18n.Key{i18n.SopVersion, i18n.InvoiceCompany, i18n.SopAsOf, i18n.SopFrom, i18n.SopTo, i18n.SopLinesCount, i18n.SopStatus},
			i18n.SopLinesCount),
		Empty:      ds.Empty{Icon: "chart-multiple", Title: ds.M(i18n.SopEmpty), Body: ds.M(i18n.SopEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{number(r.Number), party(r.Company), ds.Date(r.AsOf), ds.Date(r.First),
			ds.Date(r.Last), number(r.Lines), sopStatus(r.Status)}})
	}
	return t
}

// sopTones are the tones of the statuses that are not neutral: a version
// waiting for its approval, and the consensus fixed.
var sopTones = map[i18n.Key]string{i18n.SopStatusSubmitted: ds.Info, i18n.SopStatusFixed: ds.Success}

// sopStatus is a version's status in words, a status the workspace does
// not know as it is.
func sopStatus(l Label) ds.Tag { return labelTag(l, sopTones[l.Key]) }

// SopPlan is one plan version on the document template: its company,
// day and horizon in the header, where it stands, the person's decisions
// on it, and its lines by material group, unit and month.
func SopPlan(s Shell, sp SopPlanPage) templ.Component {
	return Screen(s, sopPlanDocument(sp))
}

// sopPlanDocument fills the document. Changing a draft's consensus is a
// link in the header; submitting it is the page's primary action.
func sopPlanDocument(sp SopPlanPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: party(sp.Company)},
		{Label: ds.M(i18n.SopAsOf), Value: ds.Date(sp.AsOf)},
		{Label: ds.M(i18n.SopFrom), Value: ds.Date(sp.First)},
		{Label: ds.M(i18n.SopTo), Value: ds.Date(sp.Last)},
		{Label: ds.M(i18n.SopMonths), Value: number(sp.Months)},
	}
	var actions []templ.Component
	if sp.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.SopEditLink), Icon: "edit", Href: sp.Edit, Attrs: templ.Attributes{"id": "sop-edit-link"}})
	}
	if sp.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: sp.Audit, Icon: "history"})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SopTitle), Href: SopPlansPath}, {Label: ds.M(i18n.SopDocTitle)}},
			Title:      ds.M(i18n.SopDocTitle), Code: number(sp.Number).Text, Status: sopStatus(sp.Status), Actions: ds.Group(actions...),
			Facts: ds.Facts{Items: facts},
		},
		Notice: doneOrRefused("sop-done", sp.Done, sp.Refusal),
		Body:   ds.Group(sopDecisions(sp), ds.Card{Title: ds.M(i18n.SopStandingTitle), Body: ds.Group(sopStanding(sp)...)}),
		Lines:  sopLines(sp.Lines),
	}
}

// sopStanding is where the version stands, in its status' sentence (none
// for a status the workspace does not know), who fixed it and when, and
// its approval request, linked where the person may read it.
func sopStanding(sp SopPlanPage) []templ.Component {
	var out []templ.Component
	if sp.Next != "" {
		out = append(out, ds.Note{Body: ds.M(sp.Next)})
	}
	var facts []ds.Fact
	if sp.FixedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SopFixedAt), Value: ds.DateTime(*sp.FixedAt)})
	}
	if sp.FixedBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SopFixedBy), Value: principal(*sp.FixedBy)})
	}
	if sp.Approval != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SopApproval), Value: ds.Link{Label: ds.M(i18n.SopApprovalLink), Href: sp.Approval}})
	}
	return append(out, ds.Facts{Rows: true, Items: facts})
}

// sopDecisions are the version's decisions, or why there are none:
// submitting a draft for approval (the company's plans approved or not:
// without steps it is fixed at once), and fixing it without approval.
func sopDecisions(sp SopPlanPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.SopActionsTitle)}
	if sp.Why != "" {
		d.Note = ds.Note{Body: ds.M(sp.Why)}
	}
	if a := sp.Submit; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "sop-submit", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.SopSubmitHint), Submit: ds.Button{Label: ds.M(i18n.SopSubmitButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "sop-submit-button"}}})
	}
	if a := sp.Fix; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "sop-fix", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.SopFixHint), Submit: ds.Button{Label: ds.M(i18n.SopFixButton), Attrs: templ.Attributes{"id": "sop-fix-button"}}})
	}
	return d
}

// sopLines are the version's lines: per material group, unit and month,
// the forecast and the orders in it, the supply the plants have in the
// first month, the consensus and the stock it leaves, each in the line's
// unit. Quantities of different units are never added, so there is no
// total.
func sopLines(lines []SopLine) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.SopLinesTitle),
		Columns: columns([]i18n.Key{i18n.SopGroup, i18n.SopUnit, i18n.SopMonth, i18n.SopMaterials, i18n.SopForecast, i18n.SopOrders, i18n.SopOpening,
			i18n.SopPurchases, i18n.SopTransports, i18n.SopProposals, i18n.SopConsensus, i18n.SopProjected},
			i18n.SopMaterials, i18n.SopForecast, i18n.SopOrders, i18n.SopOpening, i18n.SopPurchases, i18n.SopTransports, i18n.SopProposals,
			i18n.SopConsensus, i18n.SopProjected),
		Empty: ds.Empty{Title: ds.M(i18n.SopLinesEmpty)},
	}
	for _, l := range lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(l.Group), ds.Code(l.Unit), ds.Code(l.Month), number(l.Materials), ds.Number(l.Forecast),
			ds.Number(l.Orders), ds.Number(l.Opening), ds.Number(l.Purchases), ds.Number(l.Transports), ds.Number(l.Proposals), ds.Number(l.Consensus),
			ds.Number(l.Projected)}})
	}
	return &ds.LineItems{Table: t, Below: ds.Note{Body: ds.M(i18n.SopLinesNote)}}
}
