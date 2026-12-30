package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConsolidationRuns is the consolidation runs' list on the list template
// (ADR-0085): the runs by status as tabs, filtered by group, fiscal year
// and period in a plain GET form, each linked to its page, and above them
// the start of a run for a person who may start one.
func ConsolidationRuns(s Shell, l ConsolList) templ.Component {
	return Screen(s, consolListPage(l))
}

// consolListPage fills the list: the new run and the refusals are its
// notices.
func consolListPage(l ConsolList) ds.ListPage {
	// The group's reads (lane scrclose): its chart and, for a person who
	// may read it, its asset history sheet.
	reads := []templ.Component{ds.Button{Label: ds.M(i18n.GroupAccountsTitle), Href: GroupAccountsPath}}
	if l.AssetSheet {
		reads = append(reads, ds.Button{Label: ds.M(i18n.ConsolSheetTitle), Href: ConsolAssetSheetPath})
	}
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.ConsolTitle), Sub: ds.M(i18n.ConsolLead), Tabs: statusTabs(i18n.ConsolStatusNav, l.Tabs),
			Actions: ds.Group(reads...)},
		Filters: consolFilters(l.Filters),
	}
	notices := consolStartNotices(l)
	if why := consolListRefusal(l); why != nil {
		p.Notice = ds.Group(append(notices, why)...)
		return p
	}
	p.Notice, p.Table = ds.Group(notices...), consolRunsTable(l)
	return p
}

// consolStartNotices are the new run's form, where the person may start
// one, under the API's refusal of the last one sent.
func consolStartNotices(l ConsolList) []templ.Component {
	var notices []templ.Component
	if l.StartRefusal != nil {
		notices = append(notices, RefusalMessage(*l.StartRefusal))
	}
	if l.Start != nil {
		notices = append(notices, ds.Card{Body: consolStartForm(*l.Start)})
	}
	return notices
}

// consolListRefusal says why the runs are not listed: a filter in the
// address that is not valid, or the API's refusal; nil when they are.
func consolListRefusal(l ConsolList) templ.Component {
	if l.Invalid {
		return ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ConsolRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	}
	if l.Refusal != nil {
		return RefusalMessage(*l.Refusal)
	}
	return nil
}

// consolFilters are the list's filters, keeping the status. The groups
// are not offered when they could not be listed.
func consolFilters(f ConsolFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ConsolidationPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}, Clear: ConsolRunsPath(statusOnly(f.Status))}
	if f.Groups != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.ConsolFilterGroupAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-group", Name: FieldGroup, Label: ds.M(i18n.ConsolGroup),
			Options: append(all, options(f.Groups)...)})
	}
	bar.Fields = append(bar.Fields,
		listFilter(msgError(consolYearField("filter-year", f.Year), f.YearError), f.Picks.Years, i18n.InvoicesStatusAll),
		listFilter(msgError(consolPeriodField("filter-period", f.Period), f.PeriodError), f.Picks.Periods, i18n.InvoicesStatusAll))
	return bar
}

// consolYearField and consolPeriodField are a fiscal year and a regular
// period as the filters and the new run ask for them.
func consolYearField(id, value string) ds.Field {
	return ds.Field{ID: id, Name: FieldYear, Label: ds.M(i18n.ConsolYear), Help: ds.M(i18n.ConsolYearHint), Value: value,
		Attrs: templ.Attributes{"inputmode": "numeric"}}
}

func consolPeriodField(id, value string) ds.Field {
	return ds.Field{ID: id, Name: FieldPeriod, Label: ds.M(i18n.ConsolPeriod), Help: ds.M(i18n.ConsolPeriodHint), Value: value,
		Attrs: templ.Attributes{"inputmode": "numeric"}}
}

// consolRunsTable is a page of runs, the newest first.
func consolRunsTable(l ConsolList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolGroup)}, {Label: ds.M(i18n.ConsolPeriod)}, {Label: ds.M(i18n.ConsolPeriodEnd)},
			{Label: ds.M(i18n.ConsolStatus)}, {Label: ds.M(i18n.ConsolOpenDifferences), Numeric: true}, {Label: ds.M(i18n.ConsolStarted)}},
		Empty:      ds.Empty{Icon: "building-multiple", Title: ds.M(i18n.ConsolEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		open := templ.Component(none)
		if r.Open != nil {
			open = number(*r.Open)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Group(ds.Code(r.Group), ds.Value(" "), ds.Data(r.GroupName)), ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)), ds.Date(r.End),
			consolState(r.Status, r.Stale), open, ds.Date(r.Started.UTC()),
		}})
	}
	return t
}

// consolState is a run's status in words, and that its figures may be out
// of date beside it.
func consolState(status Label, stale bool) templ.Component {
	state := []templ.Component{labelTag(status, consolTone(status))}
	if stale {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ConsolStale), Tone: ds.Warning})
	}
	return ds.Group(state...)
}

// consolTone is the tone of a run's status; the word says it.
func consolTone(l Label) string {
	switch l.Key {
	case i18n.ConsolStatusFinal:
		return ds.Success
	case i18n.ConsolStatusQueued, i18n.ConsolStatusRunning, i18n.ConsolStatusComputed:
		return ds.Info
	case i18n.ConsolStatusFailed:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// consolStartForm starts a run: the group, and the fiscal year and the
// period chosen from the group's (both asked for again when the group
// changes), posted with the CSRF token and a fresh idempotency key. Its
// button is the list's primary action.
func consolStartForm(f ConsolStartForm) ds.Form {
	year, period := consolYearField("start-year", f.Year), consolPeriodField("start-period", f.Period)
	year.Required, period.Required = true, true
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "start-group", Name: FieldGroup, Label: ds.M(i18n.ConsolGroup), Options: options(f.Groups),
			Required: true}, f.GroupError),
		picked(msgError(year, f.YearError), f.Picks.Years.Choose(f.Year, false, "#start-group")),
		picked(msgError(period, f.PeriodError), f.Picks.Periods.Choose(f.Period, false, "#start-group"))}
	return ds.Form{Action: ConsolStartPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ConsolStartTitle), Help: ds.M(i18n.ConsolStartLead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(i18n.ConsolStartSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "start-button"}}}
}
