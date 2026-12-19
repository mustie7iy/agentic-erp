package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Retention is the retention status of a company's documents of one kind
// (getRetentionStatus; ADR-0079 §2-§4) on the list template: the rule
// the active configuration holds and the totals in the header, each
// fiscal year set up for the company, the earliest first, with the day
// its retention ends and whether it is past retention, archived and
// held; from a year, the ways the person may take (archive it, hold it,
// its runs and holds). Nothing is archived or changed here.
func Retention(s Shell, v RetentionView) templ.Component { return Screen(s, retentionPage(v)) }

// retentionPage fills the list: a company and a kind chosen, the API's
// answer; else why there is none in the table's place.
func retentionPage(v RetentionView) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.RecordsRetentionTitle), Sub: ds.M(i18n.RecordsRetentionLead)},
		Filters: retentionFilters(v)}
	switch {
	case v.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RecordsRetentionRefused), Body: ds.M(i18n.FilterInvalid)}
	case v.NoCompany:
		p.Notice = ds.Message{Title: ds.M(i18n.RecordsNoCompany), Body: ds.M(i18n.RecordsNoCompanyBody)}
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Read:
		p.Header.Facts = retentionFacts(v)
		p.Table = retentionTable(v)
	}
	return p
}

// retentionFilters choose the company (no "every company": the status
// is one company's) and the kind of document, a plain GET form.
func retentionFilters(v RetentionView) ds.FilterBar {
	bar := ds.FilterBar{Action: RetentionPath}
	if len(v.Companies) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "retention-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(v.Companies)})
	}
	bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "retention-kind", Name: FieldRecordsKind, Label: ds.M(i18n.RecordsKind),
		Options: choices("", RecordsKinds, v.Kind)})
	return bar
}

// retentionFacts are the rule and the totals: the company, the years the
// rule keeps a document (or that it has none: nothing is past
// retention), the law it rests on, the configuration version it was read
// from, the company's day it was judged on, and how many years are
// listed and past retention.
func retentionFacts(v RetentionView) ds.Facts {
	rule := templ.Component(ds.M(i18n.RecordsNoRule))
	if v.HasRule {
		rule = ds.M(i18n.RecordsRuleYears, int(v.RuleYears))
	}
	return ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: ds.Party{Name: v.CompanyName, Number: v.CompanyCode}},
		{Label: ds.M(i18n.RecordsRule), Value: rule}, {Label: ds.M(i18n.RecordsSource), Value: orNone(v.Source, ds.Data(v.Source))},
		{Label: ds.M(i18n.RecordsVersion), Value: ds.Raw(strconv.FormatInt(int64(v.Version), 10))},
		{Label: ds.M(i18n.RecordsAsOf), Value: ds.Date(v.AsOf)},
		{Label: ds.M(i18n.RecordsYearCount), Value: ds.Raw(strconv.FormatInt(int64(v.Count), 10))},
		{Label: ds.M(i18n.RecordsPastCount), Value: ds.Raw(strconv.FormatInt(int64(v.PastCnt), 10))}}}
}

// retentionTable is the company's fiscal years, the earliest first.
func retentionTable(v RetentionView) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RecordsRetentionCaption),
		Columns: append(columns([]i18n.Key{i18n.RecordsYear, i18n.RecordsYearStart, i18n.RecordsYearEnd, i18n.RecordsEnds, i18n.RecordsPast,
			i18n.RecordsArchived, i18n.RecordsHeld}), ds.Column{Label: ds.M(i18n.RecordsWays), Hidden: true}),
		Empty: ds.Empty{Icon: "hourglass", Title: ds.M(i18n.RecordsRetentionEmpty), Body: ds.M(i18n.RecordsRetentionEmptyBody)}}
	for _, y := range v.Rows {
		ends := templ.Component(none)
		if y.Ends != nil {
			ends = ds.Date(*y.Ends)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Raw(strconv.FormatInt(int64(y.Year), 10)), ds.Date(y.Start), ds.Date(y.End), ends,
			recordsYes(y.Past, ds.Warning), recordsYes(y.Archived, ds.Success), recordsYes(y.Held, ds.Warning), retentionWays(y)}})
	}
	return t
}

// recordsYes is a yes in the tone given, or a plain no.
func recordsYes(v bool, tone string) ds.Tag {
	if v {
		return ds.Tag{Label: ds.M(i18n.RecordsYes), Tone: tone, Small: true}
	}
	return ds.Tag{Label: ds.M(i18n.RecordsNo), Small: true}
}

// retentionWays are the links from a year the person may follow.
func retentionWays(y RetentionYear) templ.Component {
	var links []templ.Component
	for _, l := range []struct {
		href string
		key  i18n.Key
	}{{y.Archive, i18n.RecordsArchiveYear}, {y.Hold, i18n.RecordsHoldYear}, {y.Runs, i18n.RecordsYearRuns}, {y.Holds, i18n.RecordsYearHolds}} {
		if l.href != "" {
			links = append(links, ds.Link{Label: ds.M(l.key), Href: l.href})
		}
	}
	if len(links) == 0 {
		return none
	}
	return ds.Region{Row: true, Body: ds.Group(links...)}
}
