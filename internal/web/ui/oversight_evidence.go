package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OversightExports is the audit evidence exports' list on the list
// template: newest first, by status and company, each linked to its page,
// with the ways to request one and to check the audit chain.
func OversightExports(s Shell, l OversightExportList) templ.Component {
	return Screen(s, oversightExportsPage(l))
}

// oversightExportsPage fills the list. Requesting an export is the page's
// primary action, the check of the audit chain its second, each for a
// person who may.
func oversightExportsPage(l OversightExportList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.OversightExportsTitle), Sub: ds.M(i18n.OversightExportsLead),
		Tabs: statusTabs(i18n.OversightExportTabs, l.Tabs)}
	var actions []templ.Component
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OversightExportNew), Kind: ds.Primary, Icon: "add", Href: l.New,
			Attrs: templ.Attributes{"id": "oversight-export-new"}})
	}
	if l.Verify != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OversightVerifyTitle), Icon: "shield-checkmark", Href: l.Verify,
			Attrs: templ.Attributes{"id": "oversight-verify"}})
	}
	header.Actions = ds.Group(actions...)
	p := ds.ListPage{Header: header}
	if l.Companies != nil {
		p.Filters = ds.FilterBar{Action: OversightExportsPath, Clear: OversightExportsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
			Fields: []ds.Field{{Kind: ds.SelectField, ID: "oversight-filter-company", Name: FieldCompany, Label: ds.M(i18n.OversightExportCompany),
				Options: append([]ds.Option{{Label: ds.M(i18n.OversightAnyCompany)}}, options(l.Companies)...)}}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.OversightExportsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = oversightExportsTable(l)
	}
	return p
}

// oversightExportsTable is a page of exports; empty, it says how one is
// requested.
func oversightExportsTable(l OversightExportList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.OversightExportsTitle),
		Columns: columns([]i18n.Key{i18n.OversightExportRequested, i18n.OversightExportPeriod, i18n.OversightExportCompanies,
			i18n.OversightExportStatus, i18n.OversightExportBy}),
		Empty:      ds.Empty{Icon: "shield-checkmark", Title: ds.M(i18n.OversightExportsEmpty), Body: ds.M(i18n.OversightExportsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Requested), oversightPeriod(r.From, r.To),
			ds.Code(r.Companies), oversightStatus(r.Status), ds.Principal{Name: r.By}}})
	}
	return t
}

// OversightExport is an export's page on the document template: while it
// is queued, its status asked for again until the exporter has written
// it; completed, what it holds, the check of the audit chain and its
// files; failed, why.
func OversightExport(s Shell, d OversightExportPage) templ.Component {
	return Screen(s, oversightExportDocument(d))
}

// oversightExportDocument fills the document.
func oversightExportDocument(d OversightExportPage) ds.DocumentPage {
	title := ds.M(i18n.OversightExportTitle)
	notices := oversightNotices(d.Notice, nil, d.Failure)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OversightExportsTitle), Href: OversightExportsPath}, {Label: title}},
			Title:      title, Status: oversightStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OversightExportCompanies), Value: ds.Code(d.Companies)},
				{Label: ds.M(i18n.OversightExportPeriod), Value: oversightPeriod(d.From, d.To)},
				{Label: ds.M(i18n.OversightExportBy), Value: ds.Principal{Name: d.By}},
				{Label: ds.M(i18n.OversightExportRequested), Value: ds.DateTime(d.Requested)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(oversightExportCards(d)...),
	}
}

// oversightExportCards are the export's sections.
func oversightExportCards(d OversightExportPage) []templ.Component {
	var cards []templ.Component
	if d.Queued {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightExportWaitingTitle), Body: ds.Group(
			ds.Live{Get: OversightExportStatusPath(d.ID), Every: oversightPollSeconds, Status: true, Body: OversightExportStatus(d)},
			ds.Note{Body: ds.M(i18n.OversightExportAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.OversightRefresh), Href: OversightExportPath(d.ID), Standalone: true}})
	}
	if len(d.Files) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightFilesTitle), Body: oversightFiles(d)})
	}
	if d.Counts != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightContentsTitle), Body: oversightContents(d)})
	}
	if d.Chain != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OversightChainTitle), Body: oversightChainFacts(*d.Chain)})
	}
	return cards
}

// OversightExportStatus is a queued export's status, as its page asks for
// it.
func OversightExportStatus(d OversightExportPage) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OversightExportStatus), Value: oversightStatus(d.Status)}}}
}

// oversightContents are what a completed export holds and when it was
// written; its audit events with their client addresses or without.
func oversightContents(d OversightExportPage) ds.Facts {
	addresses := ds.M(i18n.OversightAddressesWithout)
	if d.WithAddresses {
		addresses = ds.M(i18n.OversightAddressesWith)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OversightCountEvents), Value: number(d.Counts.Events)},
		{Label: ds.M(i18n.OversightCountEntries), Value: number(d.Counts.Entries)},
		{Label: ds.M(i18n.OversightCountDecisions), Value: number(d.Counts.Decisions)},
		{Label: ds.M(i18n.OversightAddresses), Value: addresses}, {Label: ds.M(i18n.OversightExportCompleted), Value: optionalDateTime(d.Completed)}}}
}

// oversightFiles are a completed export's files, the manifest first, each
// downloaded by its name, with its SHA-256 to check it by; an export whose
// audit events carry client addresses says who may download them.
func oversightFiles(d OversightExportPage) templ.Component {
	t := ds.Table{Caption: ds.M(i18n.OversightFilesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.OversightFileName, i18n.OversightFilePart, i18n.OversightFileRecords, i18n.OversightFileSize,
			i18n.OversightFileSHA}, i18n.OversightFilePart, i18n.OversightFileRecords, i18n.OversightFileSize)}
	for _, f := range d.Files {
		part, records, size := templ.Component(none), templ.Component(none), templ.Component(none)
		if f.Part > 0 {
			part = number(f.Part)
		}
		if f.Records != nil {
			records = number(*f.Records)
		}
		if f.Size != nil {
			size = number(*f.Size)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Link{Label: ds.Raw(f.Name), Href: f.Path, Code: true}, part, records, size,
			ds.Code(f.SHA256)}})
	}
	note := ds.Note{Body: ds.M(i18n.OversightFilesHint), Muted: true}
	if !d.WithAddresses {
		return ds.Group(note, t)
	}
	return ds.Group(ds.Message{Tone: ds.Info, ID: "oversight-addresses", Title: ds.M(i18n.OversightAddressesWith),
		Body: ds.M(i18n.OversightAddressesHint)}, note, t)
}

// oversightPeriod is an export's period, its first and last day.
func oversightPeriod(from, to time.Time) templ.Component {
	return ds.Group(ds.Date(from), ds.Data(" – "), ds.Date(to))
}

// optionalDateTime is an instant, or the dash where there is none.
func optionalDateTime(t *time.Time) templ.Component {
	if t == nil {
		return none
	}
	return ds.DateTime(*t)
}
