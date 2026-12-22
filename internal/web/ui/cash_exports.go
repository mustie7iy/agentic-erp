package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The exports of snapshots to treasury systems (ADR-0051 §14; lane
// scrcash, PO 2026-12-22): their list, newest first as the API orders
// it, by status, and one export with its file and its attempts.

// CashExportsPath is the exports' list.
const CashExportsPath = CashPath + "/exports"

// CashExportPath is an export's page.
func CashExportPath(id string) string { return CashExportsPath + "/" + id }

// CashExportsFor is the exports' list with the query.
func CashExportsFor(q url.Values) string { return listPath(CashExportsPath, q) }

// CashExportStatuses name where an export stands.
var CashExportStatuses = map[string]i18n.Key{"pending": i18n.CashExportPending, "delivered": i18n.CashExportDelivered, "failed": i18n.CashExportFailed}

// exportTone is the tone of an export's status.
func exportTone(l Label) string {
	switch l.Key {
	case i18n.CashExportDelivered:
		return ds.Success
	case i18n.CashExportFailed:
		return ds.Danger
	case i18n.CashExportPending:
		return ds.Info
	}
	return ds.Neutral
}

// ExportList is the exports' page: the statuses as tabs, the company
// filter (the snapshot the address names kept), and a page of exports.
type ExportList struct {
	Tabs      []StatusTab
	Companies []Option
	Status    string
	Snapshot  string
	CashState
	Rows []ExportRow
	More string
}

// ExportRow is an export as the list shows it; Snapshot leads to the
// snapshot for a person who may read it.
type ExportRow struct {
	Path            string
	Requested       time.Time
	Company         string
	SnapshotDate    time.Time
	Snapshot        string
	Channel, Format string
	Status          Label
	Attempts        int32
	Delivered       *time.Time
}

// CashExports are the exports of snapshots.
func CashExports(s Shell, l ExportList) templ.Component { return Screen(s, exportsPage(l)) }

// exportsPage fills the list.
func exportsPage(l ExportList) ds.ListPage {
	hidden := []ds.Hidden{{Name: FieldStatus, Value: l.Status}}
	if l.Snapshot != "" {
		hidden = append(hidden, ds.Hidden{Name: FieldSnapshot, Value: l.Snapshot})
	}
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashSnapshotsTitle), Href: CashSnapshotsPath},
		{Label: ds.M(i18n.CashExportsTitle)}}, Title: ds.M(i18n.CashExportsTitle), Sub: ds.M(i18n.CashExportsLead),
		Tabs: statusTabs(i18n.CashExportsTabs, l.Tabs)}, Filters: companyFilter(CashExportsPath, "exports-company", l.Companies, hidden)}
	if m := l.message(); m != nil {
		p.Notice = m
		return p
	}
	t := reportTable(i18n.CashExportsTitle, i18n.CashExportsEmpty, l.More, reportCol(i18n.CashExportRequested), reportCol(i18n.CashCompany),
		reportCol(i18n.CashSnapshotDate), reportCol(i18n.CashExportChannel), reportCol(i18n.CashExportFormat), reportCol(i18n.CashState),
		reportNum(i18n.CashExportAttempts), reportCol(i18n.CashExportDeliveredAt))
	t.Empty = ds.Empty{Icon: "arrow-export", Title: ds.M(i18n.CashExportsEmpty), Body: ds.M(i18n.CashExportsEmptyBody)}
	for _, r := range l.Rows {
		var delivered templ.Component = none
		if r.Delivered != nil {
			delivered = ds.DateTime(*r.Delivered)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Requested), ds.Code(r.Company),
			codeLink(r.SnapshotDate.Format(time.DateOnly), r.Snapshot), ds.Data(r.Channel), ds.Code(r.Format), labelTag(r.Status, exportTone(r.Status)),
			number(r.Attempts), delivered}})
	}
	p.Table = t
	return p
}

// ExportPage is one export: what it sent where, its file and how its
// attempts went.
type ExportPage struct {
	Requested               time.Time
	Status                  Label
	Company                 string
	SnapshotDate            time.Time
	Snapshot                string
	Channel, Format         string
	Attempts                int32
	NextAttempt, Delivered  *time.Time
	File, SHA256, LastError string
	Resend                  *bool
	Done                    i18n.Key
}

// CashExport is an export's page.
func CashExport(s Shell, ep ExportPage) templ.Component { return Screen(s, exportDocument(ep)) }

// exportDocument fills the document.
func exportDocument(ep ExportPage) ds.DocumentPage {
	optionalTime := func(t *time.Time) templ.Component {
		if t == nil {
			return none
		}
		return ds.DateTime(*t)
	}
	resend := none
	if ep.Resend != nil {
		resend = ds.M(i18n.CashNo)
		if *ep.Resend {
			resend = ds.M(i18n.CashYes)
		}
	}
	return ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashExportsTitle), Href: CashExportsPath}, {Label: ds.M(i18n.CashExportTitle)}},
		Title:      ds.M(i18n.CashExportTitle), Status: labelTag(ep.Status, exportTone(ep.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashCompany), Value: ds.Code(ep.Company)},
			{Label: ds.M(i18n.CashSnapshotDate), Value: codeLink(ep.SnapshotDate.Format(time.DateOnly), ep.Snapshot)},
			{Label: ds.M(i18n.CashExportRequested), Value: ds.DateTime(ep.Requested)}}}},
		Notice: doneOrRefused("export-done", ep.Done, nil),
		Body: ds.Card{Title: ds.M(i18n.CashExportDelivery), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.CashExportChannel), Value: ds.Data(ep.Channel)}, {Label: ds.M(i18n.CashExportFormat), Value: ds.Code(ep.Format)},
			{Label: ds.M(i18n.CashExportAttempts), Value: number(ep.Attempts)}, {Label: ds.M(i18n.CashExportNext), Value: optionalTime(ep.NextAttempt)},
			{Label: ds.M(i18n.CashExportDeliveredAt), Value: optionalTime(ep.Delivered)}, {Label: ds.M(i18n.CashExportFile), Value: code(ep.File)},
			{Label: ds.M(i18n.CashExportHash), Value: code(ep.SHA256)}, {Label: ds.M(i18n.CashExportResend), Value: resend},
			{Label: ds.M(i18n.CashExportError), Value: code(ep.LastError)}}}}}
}
