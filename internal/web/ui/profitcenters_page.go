package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ProfitCtrDocument is a profit center on the document template (SAP
// KE53): its code, status and key facts in the header; a change that
// waits for approval, or what was just done, as notices; then the
// requests the person may make, its texts and companies, its periods,
// where it sits in the hierarchies, and its center changes. The page
// computes nothing: every value is the API's.
func ProfitCtrDocument(s Shell, pp ProfitCtrPage) templ.Component {
	return Screen(s, profitCtrDocumentPage(pp))
}

// profitCtrDocumentPage fills the document.
func profitCtrDocumentPage(pp ProfitCtrPage) ds.DocumentPage {
	return ds.DocumentPage{Header: profitCtrHeader(pp), Notice: profitCtrNotices(pp), Body: ds.Group(profitCtrCards(pp)...)}
}

// profitCtrHeader is the header: the center's code and status, its name,
// its segment, the person responsible and its validity; the form of its
// texts and its audit history as its actions.
func profitCtrHeader(pp ProfitCtrPage) ds.PageHeader {
	segment := codeOrNone(pp.Segment)
	if pp.SegmentPath != "" {
		segment = ds.Link{Label: ds.Raw(pp.Segment), Href: pp.SegmentPath}
	}
	h := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ProfitCtrTitle), Href: ProfitCentersPath}, {Label: ds.Raw(pp.Code)}},
		Title: ds.M(i18n.ProfitCtrOne), Code: pp.Code, Status: labelTag(pp.Status, profitCtrTones[pp.Status.Key]), Sub: ds.Raw(pp.Name),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ProfitCtrSegment), Value: segment},
			{Label: ds.M(i18n.ProfitCtrResponsible), Value: ds.Data(pp.Responsible)},
			{Label: ds.M(i18n.ProfitCtrFrom), Value: profitCtrDay(pp.From)}, {Label: ds.M(i18n.ProfitCtrTo), Value: profitCtrDay(pp.To)}}}}
	var actions []templ.Component
	if pp.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ProfitCtrEditTexts), Href: pp.Edit, Icon: "edit"})
	}
	if pp.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: pp.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		h.Actions = ds.Group(actions...)
	}
	return h
}

// profitCtrNotices are what was just done, and the change that waits for
// approval with the ways to it and to the approvals.
func profitCtrNotices(pp ProfitCtrPage) templ.Component {
	var notices []templ.Component
	if pp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "profitctr-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(pp.Done)})
	}
	if pp.Pending != "" {
		// Buttons, not the message's list of links: two short links one
		// under the other are targets too small to touch apart (axe).
		actions := []templ.Component{ds.Button{Label: ds.M(i18n.ProfitCtrPendingOpen), Href: pp.Pending}}
		if pp.Approvals != "" {
			actions = append(actions, ds.Button{Label: ds.M(i18n.ProfitCtrApprovalsOpen), Kind: ds.Subtle, Href: pp.Approvals})
		}
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "profitctr-pending", Title: ds.M(i18n.ProfitCtrPendingTitle),
			Body: ds.M(i18n.ProfitCtrPendingBody), Actions: ds.Group(actions...)})
	}
	return noticeGroup(notices)
}

// profitCtrCards are the page's sections: the requests first (polish 2),
// its texts and companies, its periods, its hierarchy paths and its
// changes.
func profitCtrCards(pp ProfitCtrPage) []templ.Component {
	var cards []templ.Component
	if len(pp.Requests) > 0 {
		var list ds.List
		for _, l := range pp.Requests {
			list = append(list, ds.ListItem{Title: ds.M(l.Label), Href: l.Path, End: ds.Glyph{Name: "chevron-right", Small: true, Flip: true}})
		}
		cards = append(cards, ds.Card{Title: ds.M(i18n.ProfitCtrRequestsTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.ProfitCtrRequestsHint), Muted: true},
			list)})
	}
	return append(cards,
		ds.Card{Title: ds.M(i18n.ProfitCtrDetailsTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.ProfitCtrName), Value: ds.Data(pp.Name)},
			{Label: ds.M(i18n.ProfitCtrDescription), Value: profitCtrText(pp.Description)},
			{Label: ds.M(i18n.ProfitCtrResponsible), Value: ds.Data(pp.Responsible)},
			{Label: ds.M(i18n.ProfitCtrCompanies), Value: profitCtrCompanies(pp.Companies)}}}},
		ds.Card{Title: ds.M(i18n.ProfitCtrPeriodsTitle), Body: profitCtrPeriods(pp.Periods)},
		ds.Card{Title: ds.M(i18n.ProfitCtrPathsTitle), Body: profitCtrPaths(pp)},
		ds.Card{Title: ds.M(i18n.ProfitCtrChangesTitle), Body: profitCtrChanges(pp)})
}

// profitCtrPeriods are the center's periods, each with its lock.
func profitCtrPeriods(periods []ProfitCtrPeriod) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ProfitCtrPeriodsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ProfitCtrFrom, i18n.ProfitCtrTo, i18n.ProfitCtrLocked}),
		Empty:   ds.Empty{Icon: "calendar", Title: ds.M(i18n.ProfitCtrPeriodsNone)}}
	for _, p := range periods {
		locked := templ.Component(ds.M(i18n.ProfitCtrUnlocked))
		if p.Locked {
			locked = ds.Tag{Label: ds.M(i18n.ProfitCtrLockedTag), Tone: ds.Warning, Small: true}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(p.From), profitCtrDay(p.To), locked}})
	}
	return t
}

// profitCtrPaths are the hierarchies the center sits in, the nodes from
// the root to its own; the API's refusal in their place.
func profitCtrPaths(pp ProfitCtrPage) templ.Component {
	if pp.PathsError != nil {
		return RefusalMessage(*pp.PathsError)
	}
	t := ds.Table{Caption: ds.M(i18n.ProfitCtrPathsTitle), Density: "compact",
		Columns:    columns([]i18n.Key{i18n.ProfitCtrHierarchy, i18n.ProfitCtrPath}),
		Empty:      ds.Empty{Icon: "organization", Title: ds.M(i18n.ProfitCtrPathsNone)},
		Pagination: ds.Pagination{Next: pp.PathsMore}}
	for _, p := range pp.Paths {
		hierarchy := codeLink(p.Hierarchy, p.Path)
		if p.Standard {
			hierarchy = ds.Group(hierarchy, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ProfitCtrStandard), Small: true})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{hierarchy, ds.Data(strings.Join(p.Nodes, " › "))}})
	}
	return t
}

// profitCtrChanges are the center's changes, the newest first, each
// leading to its page; the API's refusal in their place.
func profitCtrChanges(pp ProfitCtrPage) templ.Component {
	if pp.ChangesError != nil {
		return RefusalMessage(*pp.ChangesError)
	}
	t := ds.Table{Caption: ds.M(i18n.ProfitCtrChangesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ProfitCtrChangeKind, i18n.ProfitCtrStatus, i18n.ProfitCtrReason, i18n.ProfitCtrRequestedAt,
			i18n.ProfitCtrAppliedAt}),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.ProfitCtrChangesNone)},
		Pagination: ds.Pagination{Next: pp.ChangesMore}}
	for _, c := range pp.Changes {
		applied := templ.Component(none)
		if c.Applied != nil {
			applied = ds.DateTime(*c.Applied)
		}
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{labelMsg(c.Kind),
			labelTag(c.Status, profitCtrChangeTones[c.Status.Key]), ds.Data(c.Reason), ds.DateTime(c.Created), applied}})
	}
	return t
}

// profitCtrChangeTones are the tones of a center change's statuses.
var profitCtrChangeTones = map[i18n.Key]string{i18n.ProfitCtrChangeStatusPending: ds.Warning, i18n.ProfitCtrChangeStatusApplied: ds.Success}
