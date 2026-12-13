package ui

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SavedReport is a saved report's page (getReport): what was just done
// or the API's refusal first; the actions the person may take; its facts
// and schedule; whom its owner shared it with, which grants them its rows
// (the API decides each reader's access, ADR-0076 §7); its queries as
// saved; and its kept runs, the latest first.
func SavedReport(s Shell, rp SavedRepPage) templ.Component { return Screen(s, savedRepDocument(rp)) }

// savedRepDocument fills the document.
func savedRepDocument(rp SavedRepPage) ds.DocumentPage {
	body := []templ.Component{savedRepDecisions(rp),
		ds.Card{Title: ds.M(i18n.SavedRepFactsTitle), Body: ds.Facts{Rows: true, Items: savedRepFacts(rp)}}}
	if rp.Owned {
		body = append(body, ds.Card{Title: ds.M(i18n.SavedRepSharesTitle), Body: savedRepShares(rp)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.SavedRepQueriesTitle), Body: savedRepQueries(rp.Queries)},
		ds.Card{Title: ds.M(i18n.SavedRepRunsTitle), Body: savedRepRuns(rp)})
	if rp.Commentary != "" {
		body = append(body, ds.Card{Title: ds.M(i18n.SavedRepCommentary), Body: ds.Note{Body: ds.Data(rp.Commentary), Data: true}})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SavedRepTitle), Href: SavedReportsPath}, {Label: ds.M(i18n.SavedRepOne)}},
			Title:      ds.M(i18n.SavedRepOne), Status: savedRepStatusTag(rp.Status, rp.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SavedRepReportTitle), Value: ds.Data(rp.Title)},
				{Label: ds.M(i18n.SavedRepAccess), Value: savedRepAccessTag(rp.Access, rp.AccessState)}}},
		},
		Notice: savedRepNotice(rp),
		Body:   ds.Group(body...),
	}
}

// savedRepDone are the notices of what was just done.
var savedRepDone = map[string]i18n.Key{"created": i18n.SavedRepDoneCreated, "removed": i18n.SavedRepDoneRemoved, "scheduled": i18n.SavedRepDoneScheduled,
	"unscheduled": i18n.SavedRepDoneUnscheduled, "shared": i18n.SavedRepDoneShared, "share_ended": i18n.SavedRepDoneShareEnded}

// savedRepNotice is what was just done, the API's refusal, and for a
// report shared with the person that it is its owner's to change.
func savedRepNotice(rp SavedRepPage) templ.Component {
	parts := []templ.Component{}
	if n := journalNotice("savedrep-done", savedRepDone[rp.Done], rp.Refusal); n != nil {
		parts = append(parts, n)
	}
	if rp.AccessState == "viewer" {
		parts = append(parts, ds.Message{ID: "savedrep-viewer", Title: ds.M(i18n.SavedRepViewerTitle), Body: ds.M(i18n.SavedRepViewer, rp.Owner)})
	}
	if len(parts) == 0 {
		return nil
	}
	return ds.Group(parts...)
}

// savedRepDecisions are the actions the person may take: run it on
// current data; and for its owner its schedule's form, the end of its
// schedule, the form that shares it and its removal, the dangerous kind.
func savedRepDecisions(rp SavedRepPage) templ.Component {
	d := ds.Decisions{Label: ds.M(i18n.SavedRepActions)}
	if rp.Run != nil {
		d.Forms = append(d.Forms, SavedRepRunForm(*rp.Run, i18n.SavedRepRunButton))
	}
	if rp.Unschedule != nil {
		a := *rp.Unschedule
		d.Forms = append(d.Forms, ds.ActionForm{ID: "savedrep-unschedule", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.SavedRepUnscheduleHint), Submit: ds.Button{Label: ds.M(i18n.SavedRepUnscheduleButton)}})
	}
	if rp.Remove != nil {
		a := *rp.Remove
		d.Forms = append(d.Forms, ds.ActionForm{ID: "savedrep-remove", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.SavedRepRemoveHint), Submit: ds.Button{Label: ds.M(i18n.SavedRepRemoveButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "savedrep-remove-button"}}})
	}
	links := ds.Group(journalLinks(journalLink{rp.ScheduleForm, i18n.SavedRepScheduleLink}, journalLink{rp.ShareForm, i18n.SavedRepShareLink})...)
	return ds.Group(d, links)
}

// SavedRepRunForm runs the report on current data: a button, what it does
// said; nothing is kept.
func SavedRepRunForm(a SavedRepAction, label i18n.Key) ds.ActionForm {
	return ds.ActionForm{ID: "savedrep-run", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.SavedRepRunHint),
		Submit: ds.Button{Label: ds.M(label), Kind: ds.Primary, Attrs: templ.Attributes{"id": "savedrep-run-button"}}}
}

// savedRepFacts are the report's facts: its question, owner, schedule
// and when it was saved.
func savedRepFacts(rp SavedRepPage) []ds.Fact {
	return []ds.Fact{{Label: ds.M(i18n.SavedRepQuestion), Value: ds.Data(rp.Question)}, {Label: ds.M(i18n.SavedRepOwner), Value: party(rp.Owner)},
		{Label: ds.M(i18n.SavedRepScheduleCol), Value: savedRepPlanText(rp.Schedule)}, {Label: ds.M(i18n.SavedRepSince), Value: savedRepSince(rp.Schedule)},
		{Label: ds.M(i18n.SavedRepCreated), Value: ds.DateTime(rp.Created)}}
}

// savedRepSince is the day a schedule was set on, the dash for none.
func savedRepSince(p *SavedRepPlan) templ.Component {
	if p == nil {
		return none
	}
	return ds.Date(p.From)
}

// savedRepShares are whom the report is shared with, each with the form
// that ends the share while it is active; the API's refusal in their
// place.
func savedRepShares(rp SavedRepPage) templ.Component {
	if rp.SharesError != nil {
		return RefusalMessage(*rp.SharesError)
	}
	t := ds.Table{Caption: ds.M(i18n.SavedRepSharesTitle), Density: "compact",
		Columns: append(columns([]i18n.Key{i18n.SavedRepSharedWith, i18n.SavedRepShareKind, i18n.SavedRepShareSince, i18n.SavedRepStatus}),
			ds.Column{Label: ds.M(i18n.SavedRepActions), Hidden: true}),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.SavedRepSharesNone), Body: ds.M(i18n.SavedRepSharesNoneHint)},
		Pagination: ds.Pagination{Next: rp.SharesMore}}
	for i, sh := range rp.Shares {
		who, kind := party(sh.Person), ds.M(i18n.SavedRepSharePerson)
		if sh.RoleCode != "" {
			who, kind = ds.Group(ds.Code(sh.RoleCode), ds.Value(" "), ds.Data(sh.RoleName)), ds.M(i18n.SavedRepShareRole)
		}
		end := none
		if sh.End != nil {
			end = ds.Decisions{Label: ds.M(i18n.SavedRepShareEndButton), Forms: []ds.ActionForm{{ID: "savedrep-end-" + strconv.Itoa(i), Action: sh.End.Action,
				CSRF: sh.End.CSRF, Hidden: sentHidden(sh.End.ETag, sh.End.Key), Help: ds.M(i18n.SavedRepShareEndHint),
				Submit: ds.Button{Label: ds.M(i18n.SavedRepShareEndButton), Kind: ds.DangerKind}}}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{who, kind, ds.DateTime(sh.Since), savedRepStatusTag(sh.Status, sh.State), end}})
	}
	return t
}

// savedRepQueries are the report's queries as saved: each one's id, its
// metrics and dimensions by name, its filters and its order.
func savedRepQueries(queries []SavedRepQuery) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.SavedRepQueriesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.SavedRepQueryID, i18n.SavedRepMetrics, i18n.SavedRepDimensions, i18n.SavedRepFilters, i18n.SavedRepOrder,
			i18n.SavedRepLimit}, i18n.SavedRepFilters, i18n.SavedRepLimit)}
	for _, q := range queries {
		order, limit := templ.Component(none), templ.Component(none)
		switch {
		case q.OrderBy != "" && q.Desc:
			order = ds.M(i18n.SavedRepOrderDesc, q.OrderBy)
		case q.OrderBy != "":
			order = ds.M(i18n.SavedRepOrderAsc, q.OrderBy)
		}
		if q.Limit > 0 {
			limit = number(q.Limit)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(q.ID), code(strings.Join(q.Measures, ", ")), code(strings.Join(q.By, ", ")),
			number(q.Filters), order, limit}})
	}
	return t
}

// savedRepRuns are the report's kept runs, the latest first, with the way
// to all of them; the API's refusal in their place.
func savedRepRuns(rp SavedRepPage) templ.Component {
	if rp.RunsError != nil {
		return RefusalMessage(*rp.RunsError)
	}
	t := savedRepRunTable(rp.Runs, rp.RunsMore)
	t.Density = "compact"
	return ds.Group(t, ds.Group(journalLinks(journalLink{rp.RunsAll, i18n.SavedRepRunsAll})...))
}
