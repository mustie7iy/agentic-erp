package ui

import (
	"context"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SavedReports is the saved reports' list (listReports): the person's own
// first, then those shared with them and the removed, each with its
// owner, the person's access, its schedule and status, by title.
func SavedReports(s Shell, l SavedRepList) templ.Component { return Screen(s, savedRepListPage(l)) }

// savedRepListPage fills the list: the views are its tabs, a new report
// its primary action; a view that is not valid or the API's refusal
// takes the table's place.
func savedRepListPage(l SavedRepList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.SavedRepTitle), Sub: ds.M(i18n.SavedRepLead), Tabs: statusTabs(i18n.SavedRepViews, l.Tabs)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.SavedRepNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.SavedRepRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = savedRepTable(l)
	}
	return p
}

// savedRepTable is a page of reports, each leading to its page.
func savedRepTable(l SavedRepList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.SavedRepCaption),
		Columns: columns([]i18n.Key{i18n.SavedRepReportTitle, i18n.SavedRepQuestion, i18n.SavedRepOwner, i18n.SavedRepAccess, i18n.SavedRepScheduleCol,
			i18n.SavedRepStatus}),
		Empty:      ds.Empty{Icon: "bookmark", Title: ds.M(i18n.SavedRepEmpty), Body: ds.M(i18n.SavedRepEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Title), ds.Excerpt(r.Question), party(r.Owner),
			savedRepAccessTag(r.Access, r.AccessState), savedRepPlanText(r.Schedule), savedRepStatusTag(r.Status, r.State)}})
	}
	return t
}

// savedRepTones are the tones of a report's, a share's and a run's
// status, and of the person's access.
var savedRepTones = map[string]string{"active": ds.Success, "removed": ds.Neutral, "ended": ds.Neutral, "succeeded": ds.Success, "failed": ds.Danger,
	"owner": ds.Info, "viewer": ds.Neutral}

// savedRepStatusTag is a status in its words, with its tone.
func savedRepStatusTag(l Label, state string) ds.Tag { return labelTag(l, savedRepTones[state]) }

// savedRepAccessTag is the person's access to a report: its owner, or a
// viewer of a report shared with them.
func savedRepAccessTag(l Label, state string) ds.Tag {
	return ds.Tag{Label: labelMsg(l), Tone: savedRepTones[state], Small: true}
}

// savedRepPlanText is a schedule in words: how often, on which day, dated
// in which company; the words for none where there is none.
func savedRepPlanText(p *SavedRepPlan) templ.Component {
	if p == nil {
		return ds.M(i18n.SavedRepNoSchedule)
	}
	switch p.State {
	case "daily":
		return ds.M(i18n.SavedRepDaily, p.Company)
	case "monthly":
		return ds.M(i18n.SavedRepMonthly, p.DayOfMonth, p.Company)
	}
	return ds.Text(func(ctx context.Context) string {
		if p.State == "weekly" {
			return i18n.T(ctx, i18n.SavedRepWeekly, savedRepWeekday(p.Weekday).String(ctx), p.Company)
		}
		return i18n.T(ctx, i18n.SavedRepOtherFrequency, labelMsg(p.Frequency).String(ctx), p.Company)
	})
}

// savedRepWeekdays are the ISO weekdays' names, Monday first.
var savedRepWeekdays = []i18n.Key{i18n.SavedRepDayMon, i18n.SavedRepDayTue, i18n.SavedRepDayWed, i18n.SavedRepDayThu, i18n.SavedRepDayFri,
	i18n.SavedRepDaySat, i18n.SavedRepDaySun}

// savedRepWeekday is an ISO weekday's name; its number where it is none.
func savedRepWeekday(day int32) ds.Msg {
	if day < 1 || int(day) > len(savedRepWeekdays) {
		return number(day)
	}
	return ds.M(savedRepWeekdays[day-1])
}

// ReportRuns is the report runs' list (listReportRuns): the runs the
// worker kept of the scheduled reports the person reads, the latest
// first, each with its report, its day, its outcome, whom it ran as and
// the companies it covered.
func ReportRuns(s Shell, l SavedRepRunList) templ.Component { return Screen(s, savedRepRunsPage(l)) }

// savedRepRunsPage fills the list: the outcomes are its tabs.
func savedRepRunsPage(l SavedRepRunList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.SavedRepRunsTitle), Sub: ds.M(i18n.SavedRepRunsLead),
		Tabs: statusTabs(i18n.SavedRepRunViews, l.Tabs)}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.SavedRepRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = savedRepRunTable(l.Rows, l.More)
	}
	return p
}

// savedRepRunTable is a page of kept runs, each leading to its page.
func savedRepRunTable(rows []SavedRepRunRow, more string) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.SavedRepRunsCaption),
		Columns: columns([]i18n.Key{i18n.SavedRepRunDay, i18n.SavedRepRunReport, i18n.SavedRepStatus, i18n.SavedRepRunAs, i18n.SavedRepRunCompanies,
			i18n.SavedRepRunThrough}),
		Empty:      ds.Empty{Icon: "document-multiple", Title: ds.M(i18n.SavedRepRunsEmpty), Body: ds.M(i18n.SavedRepRunsEmptyHint)},
		Pagination: ds.Pagination{Next: more}}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Day), ds.Data(r.Report), savedRepStatusTag(r.Status, r.State),
			party(r.RunAs), savedRepCodes(r.Companies), ds.Data(r.Through)}})
	}
	return t
}

// savedRepCodes are company codes, or the dash for none.
func savedRepCodes(codes []string) templ.Component { return code(strings.Join(codes, ", ")) }
