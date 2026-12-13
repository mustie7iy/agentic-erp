package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostCenter is a cost center's page on the document template (ADR-0085;
// SAP KS03): its company, status and validity; the change that waits for
// a controller's approval, on top; its requests; its texts; its periods
// with their category, profit center and locks; where it sits in each
// hierarchy; and its changes. The page computes nothing.
func CostCenter(s Shell, cp CenterPage) templ.Component { return Screen(s, centerDocumentPage(cp)) }

// centerDocumentPage fills the document.
func centerDocumentPage(cp CenterPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CenterTitle), Href: CostCentersPath}, {Label: ds.Raw(cp.Code)}},
			Title:      ds.M(i18n.CenterOne), Code: cp.Code, Sub: ds.Raw(cp.Name), Status: centerTag(cp.Status, cp.State),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.CenterCompany), Value: party(cp.Company)},
				{Label: ds.M(i18n.CenterFrom), Value: ds.Date(cp.From)},
				{Label: ds.M(i18n.CenterTo), Value: centerEnd(cp.From, cp.To)},
			}},
		},
		Notice: centerNotices(cp),
		Body: ds.Group(centerRequests(cp.Requests), ds.Card{Title: ds.M(i18n.CenterTextsTitle), Body: centerTexts(cp)},
			ds.Card{Title: ds.M(i18n.CenterPeriodsTitle), Body: centerPeriods(cp.Periods)},
			ds.Card{Title: ds.M(i18n.CenterPathsTitle), Body: centerPaths(cp)},
			ds.Card{Title: ds.M(i18n.CenterChangesTitle), Body: centerChanges(cp)}),
	}
	if cp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Audit, Icon: "history"}
	}
	return p
}

// centerNotices are what was just done, the API's refusal, and the change
// that waits for approval with the ways to it: never shown as done.
func centerNotices(cp CenterPage) templ.Component {
	var notices []templ.Component
	if done := doneOrRefused("center-done", cp.Done, cp.Refusal); done != nil {
		notices = append(notices, done)
	}
	if c := cp.Pending; c != nil {
		links := []templ.Component{ds.Button{Label: ds.M(i18n.CenterChangeOpen), Href: c.Path}}
		if c.Approval != "" {
			links = append(links, ds.Button{Label: ds.M(i18n.CenterApprovalOpen), Href: c.Approval})
		}
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "center-pending", Title: ds.M(i18n.CenterPendingTitle), Body: ds.M(i18n.CenterPendingBody),
			Actions: ds.Region{Row: true, Body: ds.Group(links...)}})
	}
	return noticeGroup(notices)
}

// centerRequests are the ways to the cost center's forms, the texts'
// first, or why there are none.
func centerRequests(r CenterRequests) templ.Component {
	var buttons []templ.Component
	for _, b := range []struct {
		path, id string
		label    i18n.Key
		kind     string
	}{{r.Edit, "center-edit", i18n.CenterEditButton, ""}, {r.Redate, "center-redate", i18n.CenterRedateButton, ""},
		{r.Move, "center-move", i18n.CenterMoveButton, ""}, {r.Lock, "center-lock", i18n.CenterLockButton, ds.DangerKind}} {
		if b.path != "" {
			buttons = append(buttons, ds.Button{Label: ds.M(b.label), Href: b.path, Kind: b.kind, Attrs: templ.Attributes{"id": b.id}})
		}
	}
	body := []templ.Component{ds.Note{Body: ds.M(i18n.CenterRequestsHelp), Muted: true}}
	if r.Why != "" {
		body = append(body, ds.Note{Body: ds.M(r.Why)})
	}
	if len(buttons) > 0 {
		body = append(body, ds.Region{Row: true, Body: ds.Group(buttons...)})
	}
	return ds.Card{Title: ds.M(i18n.CenterRequestsTitle), Body: ds.Region{Stack: true, Body: ds.Group(body...)}}
}

// centerTexts are the cost center's texts and validity.
func centerTexts(cp CenterPage) ds.Facts {
	description := none
	if cp.Description != "" {
		description = ds.Data(cp.Description)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.CenterName), Value: ds.Data(cp.Name)},
		{Label: ds.M(i18n.CenterDescription), Value: description},
		{Label: ds.M(i18n.CenterResponsible), Value: ds.Data(cp.Responsible)},
	}}
}

// centerPeriods are the cost center's periods in date order: what a
// posting dated in each reads.
func centerPeriods(periods []CenterPeriod) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CenterPeriodsTitle),
		Columns: columns([]i18n.Key{i18n.CenterFrom, i18n.CenterTo, i18n.CenterCategory, i18n.CenterProfit, i18n.CenterLockCost,
			i18n.CenterLockRevenue, i18n.CenterLockPlan}),
		Empty:   ds.Empty{Icon: "calendar", Title: ds.M(i18n.CenterPeriodsNone), Body: ds.M(i18n.CenterPeriodsNoneHint)},
		Density: "compact"}
	for _, pd := range periods {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(pd.From), centerEnd(pd.From, pd.To), code(pd.Category), codeOrNone(pd.Profit),
			centerLocked(pd.LockCost), centerLocked(pd.LockRevenue), centerLocked(pd.LockPlan)}})
	}
	return t
}

// centerLocked is a lock's state in words.
func centerLocked(locked bool) templ.Component {
	if locked {
		return ds.Tag{Label: ds.M(i18n.CenterLocked), Tone: ds.Warning, Small: true}
	}
	return ds.M(i18n.CenterUnlocked)
}

// centerPaths are where the cost center sits in each hierarchy, a page
// at a time; the API's refusal in their place.
func centerPaths(cp CenterPage) templ.Component {
	if cp.PathsError != nil {
		return RefusalMessage(*cp.PathsError)
	}
	t := ds.Table{Caption: ds.M(i18n.CenterPathsTitle), Columns: columns([]i18n.Key{i18n.CenterHierarchy, i18n.CenterPathNodes}),
		Empty: ds.Empty{Icon: "organization", Title: ds.M(i18n.CenterPathsNone)}, Density: "compact", Pagination: ds.Pagination{Next: cp.PathsMore}}
	for _, h := range cp.Paths {
		hierarchy := codeLink(h.Hierarchy, h.Path)
		if h.Standard {
			hierarchy = ds.Group(hierarchy, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CenterStandard), Small: true})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{hierarchy, ds.Data(strings.Join(h.Nodes, " / "))}})
	}
	return t
}

// centerChanges are the cost center's changes, the one waiting first, a
// page at a time; the API's refusal in their place.
func centerChanges(cp CenterPage) templ.Component {
	if cp.ChangesError != nil {
		return RefusalMessage(*cp.ChangesError)
	}
	t := ds.Table{Caption: ds.M(i18n.CenterChangesTitle),
		Columns: columns([]i18n.Key{i18n.CenterChangeKind, i18n.CenterStatus, i18n.CenterChangeAt, i18n.CenterChangeReason, i18n.CenterChangeApplied}),
		Empty:   ds.Empty{Icon: "history", Title: ds.M(i18n.CenterChangesNone)}, Density: "compact", Pagination: ds.Pagination{Next: cp.ChangesMore}}
	for _, c := range cp.Changes {
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{labelMsg(c.Kind), centerTag(c.Status, c.State), ds.DateTime(c.At),
			ds.Data(c.Reason), ds.DateTime(c.Applied)}})
	}
	return t
}
