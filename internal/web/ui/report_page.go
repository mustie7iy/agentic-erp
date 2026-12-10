package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The reports' screens (ADR-0052 §2, T73j) are lists of the design system
// (ADR-0085): the header with the way back to the reports' index as its
// breadcrumb, the report's parameters as the filter bar (a plain GET
// form, so a report is an address to keep or share), the download in the
// table's toolbar, and the rows a page at a time. This file holds what
// they share.

// reportHeader is a report's header: where it is under the reports (and
// under the report it was opened from), its title and what it shows.
func reportHeader(title, lead i18n.Key, from ...ds.Crumb) ds.PageHeader {
	crumbs := append(ds.Breadcrumb{{Label: ds.M(i18n.ReportsTitle), Href: ReportsPath}}, from...)
	return ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)}), Title: ds.M(title), Sub: ds.M(lead)}
}

// reportInvalid says the address holds a filter the report cannot read.
func reportInvalid() ds.Message {
	return ds.Message{Tone: ds.Danger, ID: "report-invalid", Title: ds.M(i18n.ReportRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
}

// reportDownload is the toolbar of a report's table: its CSV download,
// the rows its filters select up to the workspace's limit (ADR-0052 G5).
// A report without a download has no toolbar.
func reportDownload(csv string) ds.Toolbar {
	if csv == "" {
		return ds.Toolbar{}
	}
	return ds.Toolbar{Start: ds.M(i18n.ReportDownloadHint), End: ds.Button{Label: ds.M(i18n.ReportDownload), Icon: "arrow-download", Href: csv,
		Attrs: templ.Attributes{"download": true}}}
}

// reportField is a text filter with its hint and its error.
func reportField(id, name string, label, help i18n.Key, value string, err i18n.Key) ds.Field {
	f := ds.Field{ID: id, Name: name, Label: ds.M(label), Value: value}
	if help != "" {
		f.Help = ds.M(help)
	}
	if err != "" {
		f.Error = ds.M(err)
	}
	return f
}

// reportDate is a date filter with its hint and its error.
func reportDate(id, name string, label, help i18n.Key, value string, err i18n.Key) ds.Field {
	f := reportField(id, name, label, help, value, err)
	f.Kind = ds.DateField
	return f
}

// reportSelect is a filter chosen from a list, with its error.
func reportSelect(id, name string, label i18n.Key, choices []Option, err i18n.Key) ds.Field {
	f := reportField(id, name, label, "", "", err)
	f.Kind, f.Options = ds.SelectField, options(choices)
	return f
}

// reportTable is a report's table before its rows: named, striped as a
// wide table that is only read, with what it says when it is empty and
// the way to its next page.
func reportTable(caption, empty i18n.Key, more string, columns ...ds.Column) ds.Table {
	return ds.Table{Caption: ds.M(caption), Columns: columns, Empty: ds.Empty{Title: ds.M(empty)}, Zebra: true, Pagination: ds.Pagination{Next: more}}
}

// reportCol is a column of texts, codes or dates; reportNum one of
// amounts, quantities or counts.
func reportCol(label i18n.Key) ds.Column { return ds.Column{Label: ds.M(label)} }

func reportNum(label i18n.Key) ds.Column { return ds.Column{Label: ds.M(label), Numeric: true} }

// reportMoney is an amount with its currency, as the API gives it.
func reportMoney(m Money) ds.Amount { return ds.Money(m.Amount, m.Currency) }

// reportEntry is a document's number, linked to its journal entry.
func reportEntry(number, entry string) ds.Link {
	return ds.Link{Label: ds.Raw(number), Href: entry, Code: true}
}

// reportCode is a code, or the dash where there is none.
func reportCode(code string) templ.Component {
	if code == "" {
		return ds.Dash
	}
	return ds.Code(code)
}

// reportCount is a period, a line number or a count as it is written,
// never grouped.
func reportCount(n int64) ds.Msg { return ds.Raw(strconv.FormatInt(n, 10)) }

// reportChecked is a check's result in words: nothing to look at, or
// something.
func reportChecked(clear bool) ds.Tag {
	if clear {
		return ds.Tag{Label: ds.M(i18n.CheckClear), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.CheckAttention), Tone: ds.Warning}
}
