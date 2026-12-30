package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// InvCounts is the count documents' list on the list template
// (ADR-0085): the documents of the plants the person may see, the latest
// first, by status in tabs, filtered by plant, storage location,
// material and reason, each linked to its page.
func InvCounts(s Shell, l InvCountList) templ.Component {
	return Screen(s, invCountsPage(l))
}

// invCountsPage fills the list: the new document is the page's primary
// action for a person who may create one.
func invCountsPage(l InvCountList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.InvCountTitle), Sub: ds.M(i18n.InvCountLead), Tabs: statusTabs(i18n.InvCountTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.InvCountNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: invCountFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.InvCountRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = invCountsTable(l)
	}
	return p
}

// invCountFilters are the list's filters, a plain GET form keeping the
// status: the plant and the storage location (not offered when they
// could not be listed), a material's number and a reason's code.
func invCountFilters(l InvCountList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: CountsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}}
	if f.Plant != "" || f.Location != "" || f.Material != "" || f.Reason != "" {
		bar.Clear = InvCountsFor(map[string][]string{FieldStatus: {f.Status}})
	}
	bar.Fields = append(bar.Fields, invCountUnitFields("invcount", l.Plants, l.Locations)...)
	bar.Fields = append(bar.Fields,
		materialFilter(msgError(ds.Field{ID: "invcount-material", Name: FieldMaterial, Label: ds.M(i18n.InvCountMaterial), Value: f.Material, Code: true},
			f.MaterialError), f.Materials),
		filtered(ds.Field{ID: "invcount-reason", Name: FieldInvCountReason, Label: ds.M(i18n.InvCountReason), Help: ds.M(i18n.InvCountReasonFilterHint),
			Value: f.Reason, Code: true}, f.Reasons.Filter(f.Reason, i18n.InvoicesStatusAll)))
	return bar
}

// invCountUnitFields are the plant's and the storage location's choices
// of a filter, each with "every one" first, left out when there is none
// to choose.
func invCountUnitFields(id string, plants, locations []Option) []ds.Field {
	var out []ds.Field
	if len(plants) > 0 {
		out = append(out, ds.Field{Kind: ds.SelectField, ID: id + "-plant", Name: FieldPlant, Label: ds.M(i18n.InvCountPlant),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.InvCountPlantAll)}}, options(plants)...)})
	}
	if len(locations) > 0 {
		out = append(out, ds.Field{Kind: ds.SelectField, ID: id + "-location", Name: FieldInvCountLocation, Label: ds.M(i18n.InvCountLocation),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.InvCountLocationAll)}}, options(locations)...)})
	}
	return out
}

// invCountsTable is a page of count documents.
func invCountsTable(l InvCountList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.InvCountListLabel),
		Columns: columns([]i18n.Key{i18n.InvCountNumber, i18n.InvCountDate, i18n.InvCountPlant, i18n.InvCountLocation, i18n.InvCountItems,
			i18n.InvCountStatus, i18n.InvCountApprovalValue}, i18n.InvCountItems, i18n.InvCountApprovalValue),
		Empty:      ds.Empty{Icon: "calculator", Title: ds.M(i18n.InvCountEmpty), Body: ds.M(i18n.InvCountEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), ds.Date(r.Date), ds.Raw(r.Plant), ds.Raw(r.Location), number(r.Items), invCountStatus(r.Status, r.State),
			optionalMoney(r.Value),
		}})
	}
	return t
}

// invCountStatus is a count document's status in words, toned by the
// API's value: counting goes on, counted waits to be posted, an approval
// waits, posted is done, rejected and withdrawn posted nothing.
func invCountStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"counting": ds.Info, "counted": ds.Warning, "pending_approval": ds.Warning, "posted": ds.Success,
		"rejected": ds.Danger}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// InvCountsDue is the counts due of a plant on the list template: each
// material at a storage location that is due to be counted, never
// counted first; the page's materials of one storage location lead to a
// new count document of them.
func InvCountsDue(s Shell, d InvCountDue) templ.Component {
	return Screen(s, invCountsDuePage(d))
}

// invCountsDuePage fills the list: the count of the page's materials is
// the page's primary action, once a storage location is chosen; the count
// planning agent is asked beside it.
func invCountsDuePage(d InvCountDue) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.InvCountDueTitle), Sub: ds.M(i18n.InvCountDueLead)}
	var actions []templ.Component
	if d.Count != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.InvCountDueCount), Kind: ds.Primary, Icon: "add", Href: d.Count})
	}
	if d.Ask != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.InvCountDueAsk), Icon: "sparkle", Href: d.Ask})
	}
	if len(actions) > 0 {
		header.Actions = ds.Group(actions...)
	}
	p := ds.ListPage{Header: header, Filters: invCountDueFilters(d)}
	switch {
	case d.NoPlant:
		p.Notice = ds.Message{Tone: ds.Info, Title: ds.M(i18n.InvCountDueNoPlant), Body: ds.M(i18n.InvCountDueNoPlantBody)}
	case d.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.InvCountDueRefused), Body: ds.M(i18n.FilterInvalid)}
	case d.Refusal != nil:
		p.Notice = RefusalMessage(*d.Refusal)
	default:
		p.Table = invCountsDueTable(d)
	}
	return p
}

// invCountDueFilters choose the plant (the API reads one plant's counts
// due, so it offers no "every plant") and one of its storage locations.
func invCountDueFilters(d InvCountDue) ds.FilterBar {
	bar := ds.FilterBar{Action: CountsDuePath}
	if len(d.Plants) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "invcount-due-plant", Name: FieldPlant, Label: ds.M(i18n.InvCountPlant),
			Options: options(d.Plants)})
	}
	if len(d.Locations) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "invcount-due-location", Name: FieldInvCountLocation,
			Label: ds.M(i18n.InvCountLocation), Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.InvCountLocationAll)}}, options(d.Locations)...)})
	}
	return bar
}

// invCountsDueTable is a page of counts due. A storage location links to
// its own counts due, where they can be counted together.
func invCountsDueTable(d InvCountDue) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.InvCountDueLabel),
		Columns: columns([]i18n.Key{i18n.InvCountMaterial, i18n.InvCountDescription, i18n.InvCountLocation, i18n.InvCountIndicator,
			i18n.InvCountInterval, i18n.InvCountLastCount, i18n.InvCountLastCounted, i18n.InvCountDueOn}, i18n.InvCountInterval),
		Empty:      ds.Empty{Icon: "clock-alarm", Title: ds.M(i18n.InvCountDueEmpty), Body: ds.M(i18n.InvCountDueEmptyBody)},
		Pagination: ds.Pagination{Next: d.More},
	}
	for _, r := range d.Rows {
		var location templ.Component = ds.Raw(r.Location)
		if r.LocationPath != "" {
			location = ds.Link{Label: ds.Raw(r.Location), Href: r.LocationPath}
		}
		var last templ.Component = ds.M(i18n.InvCountNeverCounted)
		if r.LastCount != "" {
			last = codeLink(r.LastCount, r.LastCountPath)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Material, r.MaterialPath), ds.Data(r.Description), location,
			ds.Code(r.Indicator), ds.M(i18n.InvCountDays, r.Interval), last, invCountDay(r.LastCounted, i18n.InvCountNeverCounted),
			invCountDay(r.DueOn, i18n.InvCountDueNow)}})
	}
	return t
}

// invCountDay is a day, or the words for none.
func invCountDay(day *time.Time, none i18n.Key) templ.Component {
	if day == nil {
		return ds.M(none)
	}
	return ds.Date(*day)
}
