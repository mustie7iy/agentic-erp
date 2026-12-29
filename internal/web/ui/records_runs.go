package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// recordsPollSeconds is how often a queued run's page asks for its status.
const recordsPollSeconds = 2

// recordsCount is a count as it is written, the dash for none.
func recordsCount(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return ds.Raw(strconv.FormatInt(int64(*n), 10))
}

// recordsBytes is a size in bytes as it is written.
func recordsBytes(n int64) ds.Msg { return ds.M(i18n.RecordsBytes, n) }

// ArchivingRuns is the archiving runs' list (listArchivingRuns; ADR-0079
// §6): newest first, filtered by company, fiscal year and status, each
// with its company, kind, year, status, who asked when and how many
// entries its file holds.
func ArchivingRuns(s Shell, l ArchivingRunList) templ.Component {
	return Screen(s, archivingRunsPage(l))
}

// archivingRunsPage fills the list: a new run is its primary action for
// a person who may start one; a filter not valid or the API's refusal
// takes the table's place.
func archivingRunsPage(l ArchivingRunList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.RecordsRunsTitle), Sub: ds.M(i18n.RecordsRunsLead), Tabs: statusTabs(i18n.RecordsRunTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RecordsRunNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: archivingRunFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RecordsRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		t := ds.Table{Caption: ds.M(i18n.RecordsRunsCaption),
			Columns: columns([]i18n.Key{i18n.RecordsYear, i18n.FilterCompany, i18n.RecordsKind, i18n.MasterStatus, i18n.RecordsRequested,
				i18n.RecordsRequestedBy, i18n.RecordsEntries}, i18n.RecordsEntries),
			Empty:      ds.Empty{Icon: "archive", Title: ds.M(i18n.RecordsRunsEmpty), Body: ds.M(i18n.RecordsRunsEmptyBody)},
			Pagination: ds.Pagination{Next: l.More}}
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{recordsYear(r.Year), ds.Code(r.Company), labelMsg(r.Kind),
				recordsStatus(r.Status, RecordsRunStatuses), ds.DateTime(r.Requested), principal(Name{Text: r.By}), recordsCount(r.Entries)}})
		}
		p.Table = t
	}
	return p
}

// archivingRunFilters are the list's filters, a plain GET form keeping
// the status tab: the company (not offered when the companies could not
// be listed) and the fiscal year.
func archivingRunFilters(l ArchivingRunList) ds.FilterBar {
	bar := ds.FilterBar{Action: ArchivingRunsPath}
	if l.Filters.Company != "" || l.Filters.Year != "" {
		bar.Clear = ArchivingRunsPath
	}
	if l.Filters.Status != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldStatus, Value: l.Filters.Status}}
	}
	if len(l.Companies) > 0 {
		bar.Fields = append(bar.Fields, companyChoice("runs-company", l.Companies))
	}
	year := recordsYearField("runs-year")
	year.Value = l.Filters.Year
	bar.Fields = append(bar.Fields, yearFilter(year, l.Years, i18n.InvoicesStatusAll, ""))
	return bar
}

// ArchivingRun is one archiving run on the document template: while it
// is queued, a status the page asks for again every two seconds (a link
// to itself without script); then why it failed, or its file and the
// manifest's figures with the download of the file or of each part.
func ArchivingRun(s Shell, rp ArchivingRunPage) templ.Component {
	return Screen(s, archivingRunDocument(rp))
}

// archivingRunDocument fills the document.
func archivingRunDocument(rp ArchivingRunPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: codeLinkData(rp.Company, rp.CompanyPath)},
		{Label: ds.M(i18n.RecordsKind), Value: labelMsg(rp.Kind)}, {Label: ds.M(i18n.RecordsYear), Value: archivingRunYear(rp)},
		{Label: ds.M(i18n.RecordsRule), Value: ds.M(i18n.RecordsRuleYears, int(rp.RetentionYears))},
		{Label: ds.M(i18n.RecordsVersion), Value: ds.Raw(strconv.FormatInt(int64(rp.Version), 10))},
		{Label: ds.M(i18n.RecordsRequested), Value: ds.DateTime(rp.Requested)}, {Label: ds.M(i18n.RecordsRequestedBy), Value: principal(Name{Text: rp.By})}}
	if rp.Completed != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RecordsCompleted), Value: ds.DateTime(*rp.Completed)})
	}
	var body []templ.Component
	if rp.Queued {
		body = append(body, ds.Card{Title: ds.M(i18n.RecordsRunWaiting), Body: ds.Group(
			ds.Live{Get: ArchivingRunStatusPath(rp.ID), Every: recordsPollSeconds, Status: true, Body: ArchivingRunStatus(rp)},
			ds.Note{Body: ds.M(i18n.RecordsRunAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.RecordsRunReload), Href: ArchivingRunPath(rp.ID), Standalone: true}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.RecordsRunFacts), Body: ds.Facts{Rows: true, Items: facts}})
	if rp.File != nil {
		body = append(body, archiveFileCard(*rp.File, rp.NoDownload))
	}
	var notices []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "records-run-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Failure != nil {
		notices = append(notices, RefusalMessage(*rp.Failure))
	}
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RecordsRunsTitle), Href: ArchivingRunsPath}, {Label: ds.M(i18n.RecordsRunOne)}},
		Title: ds.M(i18n.RecordsRunOne), Status: recordsStatus(rp.Status, RecordsRunStatuses)}
	return ds.DocumentPage{Header: header, Notice: noticeGroup(notices), Body: ds.Group(body...)}
}

// archivingRunYear is the run's year, linked to its company's retention
// status where there is one to link.
func archivingRunYear(rp ArchivingRunPage) templ.Component {
	if rp.RetentionPath == "" {
		return recordsYear(rp.Year)
	}
	return ds.Link{Label: recordsYear(rp.Year), Href: rp.RetentionPath}
}

// ArchivingRunStatus is the run's status as its queued page asks for
// it: still waiting, or ended (the page is then loaded again).
func ArchivingRunStatus(rp ArchivingRunPage) templ.Component {
	if rp.Queued {
		return ds.Message{ID: "records-run-status", Title: ds.M(i18n.RecordsRunWaiting), Body: ds.M(i18n.RecordsRunWaitingBody)}
	}
	return ds.Message{ID: "records-run-status", Tone: ds.Success, Title: ds.M(i18n.RecordsRunEnded)}
}

// archiveFileCard is a completed run's file: its name, hashes, size and
// the manifest's figures, the debits' sum in the company's currency, and
// the download of the file, or of each of its parts.
func archiveFileCard(f ArchiveFile, noDownload bool) ds.Card {
	facts := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.RecordsFileName), Value: ds.Code(f.Name)},
		{Label: ds.M(i18n.RecordsFileHash), Value: ds.Code(f.SHA256)}, {Label: ds.M(i18n.RecordsManifestHash), Value: ds.Code(f.Manifest)},
		{Label: ds.M(i18n.RecordsFileSize), Value: recordsBytes(f.Size)}, {Label: ds.M(i18n.RecordsEntries), Value: recordsCount(&f.Entries)},
		{Label: ds.M(i18n.RecordsLines), Value: recordsCount(&f.Lines)}, {Label: ds.M(i18n.RecordsDebits), Value: amount(f.Debits)}}}
	parts := []templ.Component{facts}
	switch {
	case noDownload:
		parts = append(parts, ds.Message{ID: "records-no-download", Title: ds.M(i18n.RecordsNoDownload), Body: ds.M(i18n.RecordsNoDownloadBody)})
	case len(f.Parts) > 0:
		parts = append(parts, archivePartsTable(f.Parts))
	default:
		parts = append(parts, ds.Button{Label: ds.M(i18n.RecordsDownload), Icon: "arrow-download", Href: f.Download,
			Attrs: templ.Attributes{"id": "records-download", "download": ""}})
	}
	return ds.Card{Title: ds.M(i18n.RecordsFileTitle), Body: ds.Group(parts...)}
}

// archivePartsTable is a file written in parts: each with its figures
// and its download, in order.
func archivePartsTable(parts []ArchivePart) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RecordsPartsCaption),
		Columns: append(columns([]i18n.Key{i18n.RecordsPart, i18n.RecordsFileName, i18n.RecordsFileHash, i18n.RecordsFileSize, i18n.RecordsEntries},
			i18n.RecordsFileSize, i18n.RecordsEntries), ds.Column{Label: ds.M(i18n.RecordsDownload), Hidden: true})}
	for _, p := range parts {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{recordsYear(p.Part), ds.Code(p.Name), ds.Code(p.SHA256), recordsBytes(p.Size),
			recordsCount(&p.Entries), ds.Link{Label: ds.M(i18n.RecordsDownloadPart, int(p.Part)), Href: p.Download}}})
	}
	return t
}

// ArchivingRunFormPage is the form that starts an archiving run
// (createArchivingRun): a company's closed fiscal year past retention,
// of journal entries. A person who may not start one gets the page
// saying so.
func ArchivingRunFormPage(s Shell, f RecordsForm) templ.Component {
	return Screen(s, archivingRunFormPage(f))
}

// archivingRunFormPage fills the page, under the runs in the
// breadcrumb; its submit says that the year's entries are written to a
// file kept in object storage.
func archivingRunFormPage(f RecordsForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.RecordsRunNewTitle), Sub: ds.M(i18n.RecordsRunNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RecordsRunsTitle), Href: ArchivingRunsPath}, {Label: ds.M(i18n.RecordsRunNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.RecordsBarredTitle, i18n.RecordsRunBarred)
	}
	kind := ds.Field{Kind: ds.SelectField, ID: "records-run-kind", Name: FieldRecordsKind, Label: ds.M(i18n.RecordsKind),
		Options: choices("", RecordsRunKinds, f.Values[FieldRecordsKind])}
	sections := []ds.Section{{Help: ds.M(i18n.RecordsRunNewHelp),
		Fields: []ds.Field{recordsCompanyField("records-run-company", f), kind,
			yearChoice(recordsYearField("records-run-year"), f.Years, f.Values[FieldYear], "#records-run-company")}}}
	recordsSaid(sections, f)
	form := ds.Form{ID: "records-run-form", Action: NewArchivingRunPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Actions: dangerActions(i18n.RecordsRunSave, "records-run-save", i18n.RecordsRunBack, ArchivingRunsPath)}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}
