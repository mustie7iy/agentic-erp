package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GrcControls is the control library (listControls; SAP GRC Process
// Control's control list): the active controls first, by code, each with
// its objective, process, owner, frequency, last test and whether its
// owner signed it off for its current period; a new control is the
// page's primary action for a person who may write the library, and the
// matrix is a way on.
func GrcControls(s Shell, l GrcControlList) templ.Component { return Screen(s, grcControlsPage(l)) }

// grcControlsPage fills the list: a view in the address that is not one,
// or the API's refusal, takes the table's place.
func grcControlsPage(l GrcControlList) ds.ListPage {
	h := ds.PageHeader{Title: ds.M(i18n.GrcControlTitle), Sub: ds.M(i18n.GrcControlLead), Tabs: statusTabs(i18n.GrcControlTabs, l.Tabs)}
	var actions []templ.Component
	if l.Matrix != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.GrcControlMatrixNav), Icon: "table", Href: l.Matrix})
	}
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.GrcControlNew), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	if len(actions) > 0 {
		h.Actions = ds.Group(actions...)
	}
	p := ds.ListPage{Header: h}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.GrcControlRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = grcControlTable(l)
	}
	return p
}

// grcControlTable is a page of controls, each leading to its page.
func grcControlTable(l GrcControlList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.GrcControlCaption),
		Columns: columns([]i18n.Key{i18n.GrcControlCode, i18n.GrcControlObjective, i18n.GrcControlProcess, i18n.GrcControlOwner,
			i18n.GrcControlFrequency, i18n.GrcControlLastTest, i18n.GrcControlPeriod, i18n.GrcControlStatus}),
		Empty:      ds.Empty{Icon: "shield-checkmark", Title: ds.M(i18n.GrcControlEmpty), Body: ds.M(i18n.GrcControlEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Excerpt(r.Objective), ds.Data(r.Process),
			principal(r.Owner), labelMsg(r.Frequency), grcControlLast(r.Last), grcControlSigned(r.Period, r.SignedOff),
			grcControlTag(r.Status, r.State)}})
	}
	return t
}

// grcControlLast is a control's last test, its result and date, or the
// words for never tested.
func grcControlLast(last *GrcControlTestRow) templ.Component {
	if last == nil {
		return ds.M(i18n.GrcControlNeverTested)
	}
	return ds.Group(grcControlResult(last.Result, last.State), ds.Date(last.On))
}

// grcControlResult is a test's result in its words: passed in the
// success tone, failed in the danger tone, any other neutral.
func grcControlResult(l Label, state string) ds.Tag {
	switch state {
	case "passed":
		return labelTag(l, ds.Success)
	case "failed":
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// grcControlSigned is the control's current period and whether its
// owner signed it off for it, in words.
func grcControlSigned(period string, signed bool) templ.Component {
	if signed {
		return ds.Group(ds.Code(period), ds.Tag{Label: ds.M(i18n.GrcControlSignedOff), Tone: ds.Success})
	}
	return ds.Group(ds.Code(period), ds.Tag{Label: ds.M(i18n.GrcControlNotSignedOff), Tone: ds.Warning})
}

// grcControlTag is a control's status in its words: active in the
// success tone, any other neutral.
func grcControlTag(l Label, state string) ds.Tag {
	if state == "active" {
		return labelTag(l, ds.Success)
	}
	return labelTag(l, ds.Neutral)
}

// GrcControlMatrixPage is the control matrix (getControlMatrix; ADR-0078
// §8): the active controls by code with what enforces each in the
// product, judged on the day the API names, and whether each link holds
// or why not, with the API's totals over every page. A link is removed
// here by a person who may write the library; one is made from the
// control's page. The page computes nothing: the states and totals are
// the API's.
func GrcControlMatrixPage(s Shell, m GrcControlMatrix) templ.Component {
	return Screen(s, grcControlMatrixPage(m))
}

// grcControlMatrixPage fills the matrix: a view in the address that is
// not one, or the API's refusal, takes the table's place.
func grcControlMatrixPage(m GrcControlMatrix) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.GrcControlMatrixTitle), Sub: ds.M(i18n.GrcControlMatrixLead),
			Tabs: statusTabs(i18n.GrcControlMatrixTabs, m.Tabs)},
		Filters: ds.FilterBar{Action: GrcControlMatrixPath, Clear: GrcControlMatrixPath, Fields: []ds.Field{
			{ID: "grccontrol-filter-process", Name: FieldGrcControlProcess, Label: ds.M(i18n.GrcControlProcess), Value: m.Process},
			{ID: "grccontrol-filter-framework", Name: FieldGrcControlFramework, Label: ds.M(i18n.GrcControlFramework), Value: m.Framework}}},
	}
	switch {
	case m.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.GrcControlMatrixRefused), Body: ds.M(i18n.FilterInvalid)}
		return p
	case m.Refusal != nil:
		p.Notice = RefusalMessage(*m.Refusal)
		return p
	}
	p.Notice = doneOrRefused("grccontrol-done", m.Done, m.Refused)
	p.Header.Facts = grcControlTotals(m)
	p.Table = grcControlMatrixTable(m)
	return p
}

// grcControlTotals are the API's totals and the day it judged the links
// on.
func grcControlTotals(m GrcControlMatrix) ds.Facts {
	t := m.Totals
	return ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlAsOf), Value: ds.Date(m.AsOf)},
		{Label: ds.M(i18n.GrcControlTotalControls), Value: number(t.Controls)},
		{Label: ds.M(i18n.GrcControlTotalHolding), Value: number(t.Holding)},
		{Label: ds.M(i18n.GrcControlTotalBroken), Value: number(t.Broken)},
		{Label: ds.M(i18n.GrcControlTotalUnlinked), Value: number(t.Unlinked)},
		{Label: ds.M(i18n.GrcControlTotalLinks), Value: number(t.Links)},
		{Label: ds.M(i18n.GrcControlTotalLinksBroken), Value: number(t.LinksBroken)}}}
}

// grcControlMatrixTable is the matrix's page of controls, a row for each
// link (a control without one, a row saying so), the control's code
// leading to its page.
func grcControlMatrixTable(m GrcControlMatrix) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.GrcControlMatrixCaption),
		Columns: append(columns([]i18n.Key{i18n.GrcControlCode, i18n.GrcControlProcess, i18n.GrcControlLinkState, i18n.GrcControlLinkKind,
			i18n.GrcControlLinkTarget, i18n.GrcControlLinkHolds}), ds.Column{Label: ds.M(i18n.GrcControlActions), Hidden: true}),
		Empty:      ds.Empty{Icon: "table", Title: ds.M(i18n.GrcControlMatrixEmpty), Body: ds.M(i18n.GrcControlMatrixEmptyHint)},
		Pagination: ds.Pagination{Next: m.More}}
	for _, r := range m.Rows {
		control := ds.Link{Label: ds.Raw(r.Code), Href: r.Path}
		state := grcControlState(r.State, r.Stated)
		if len(r.Links) == 0 {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{control, ds.Data(r.Process), state, none, ds.M(i18n.GrcControlNoLink), none, none}})
		}
		for _, l := range r.Links {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{control, ds.Data(r.Process), state, labelMsg(l.Kind), grcControlTarget(l),
				grcControlHolds(l), grcControlRemove(l)}})
		}
	}
	return t
}

// grcControlState is the state of a control's links in words: holding
// in the success tone, broken in the danger tone, none and any other
// neutral.
func grcControlState(l Label, state string) ds.Tag {
	switch state {
	case "holding":
		return labelTag(l, ds.Success)
	case "broken":
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// grcControlTarget is what a link names, as a code leading to its own
// page where it has one, with what the API says of it under it.
func grcControlTarget(l GrcControlLinkRow) templ.Component {
	target := code(l.Target)
	if l.Href != "" {
		target = ds.Link{Label: ds.Raw(l.Target), Href: l.Href, Code: true}
	}
	if l.Detail == "" {
		return target
	}
	return ds.Group(target, ds.Excerpt(l.Detail))
}

// grcControlHolds is whether a link holds, or why not.
func grcControlHolds(l GrcControlLinkRow) ds.Tag {
	if l.Holds {
		return ds.Tag{Label: ds.M(i18n.GrcControlHolds), Tone: ds.Success}
	}
	return labelTag(l.Broken, ds.Danger)
}

// grcControlRemove is a link's removal as a small form of its own, sent
// at the link's version under its own key; the dash without one.
func grcControlRemove(l GrcControlLinkRow) templ.Component {
	a := l.Remove
	if a == nil {
		return none
	}
	return ds.ActionForm{Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
		Submit: ds.Button{Label: ds.M(i18n.GrcControlUnlink), Size: "xs"}}
}
