package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The margin by levels per profitability segment and per node of a profit
// center hierarchy (V164; ADR-0075 As built V164, ADR-0085), batch 142's
// screens: one row per segment or node, one column per account group and
// margin level of the configuration in its order, then what no group
// holds and the result, each amount as the API gave it. The segments'
// page is reached from the profitability report, the nodes' from the
// margin report.

// The two layouts' addresses, and the hierarchy and node a node's page
// is of.
const (
	SegmentLevelsPath = MarginReportPath + "/segments"
	NodeLevelsPath    = MarginReportPath + "/nodes"
	FieldCoHierarchy  = "hierarchy_id"
	FieldCoLevelsNode = "hierarchy_node_id"
)

// CoLevelLine is one of the configuration's account groups or margin
// levels: its code, its name, and whether it is a level (a margin).
type CoLevelLine struct {
	Code, Name string
	Level      bool
}

// CoLevelRow is a segment or a node with the amount of each line, in the
// order of the report's lines, what no group holds and the result. Path
// links its first cell: a customer's page, or the report of a node.
type CoLevelRow struct {
	Code, Name, Path string
	Detail           string // a segment's item key, region, sales organization or product group
	Unassigned       bool
	Indent           int32 // a node's level below the root
	Amounts          []Money
	NotGrouped       Money
	Result           Money
}

// CoLevels is a layout as the API answered it: its currency, periods,
// whether the configuration names groups, its lines, the selection's
// figures and its rows; Outside is what a node does not hold of the
// company's (nil on the segments' page).
type CoLevels struct {
	Currency  string
	Named     bool
	Lines     []CoLevelLine
	Totals    CoLevelRow
	Rows      []CoLevelRow
	Outside   *CoLevelRow
	Hierarchy string
}

// CoLevelsPage is a layout's page: its filters, why it shows no figures,
// the report and its next page.
type CoLevelsPage struct {
	Filters     CoReportFilters
	Hierarchies []Option // the profit center hierarchies on the nodes' page
	State       CoReportState
	Levels      *CoLevels
	More        string
}

// CoSegmentLevels is the margin by levels per profitability segment.
func CoSegmentLevels(s Shell, pg CoLevelsPage) templ.Component {
	return Screen(s, coLevelsPage(pg, i18n.CoLevelsSegmentsTitle, i18n.CoLevelsSegmentsLead, i18n.CoLevelsSegment, coReportFilterBar(pg.Filters)))
}

// CoNodeLevels is the margin by levels per node of a profit center
// hierarchy, the hierarchy chosen among the filters.
func CoNodeLevels(s Shell, pg CoLevelsPage) templ.Component {
	bar := coReportFilterBar(pg.Filters)
	if pg.Hierarchies != nil {
		bar.Fields = append(bar.Fields, reportSelect("co-hierarchy", FieldCoHierarchy, i18n.CoLevelsHierarchy, pg.Hierarchies, ""))
	}
	return Screen(s, coLevelsPage(pg, i18n.CoLevelsNodesTitle, i18n.CoLevelsNodesLead, i18n.CoLevelsNode, bar))
}

// coLevelsPage fills the list template: the selection's figures in the
// table's foot, the configuration's lines as its columns.
func coLevelsPage(pg CoLevelsPage, title, lead, first i18n.Key, bar ds.FilterBar) ds.ListPage {
	p := ds.ListPage{Header: coReportHeader(title, lead, nil, "", nil), Filters: bar}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return p
	}
	l := pg.Levels
	if l == nil { // a filter's own error, or no hierarchy to choose, says why
		if pg.Hierarchies != nil && len(pg.Hierarchies) == 0 {
			p.Notice = ds.Message{Title: ds.M(i18n.CoLevelsNoHierarchy), Body: ds.M(i18n.CoLevelsNoHierarchyBody)}
		}
		return p
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoReportCurrency), Value: ds.Code(l.Currency)})
	if l.Hierarchy != "" {
		p.Header.Facts.Items = append(p.Header.Facts.Items, ds.Fact{Label: ds.M(i18n.CoLevelsHierarchy), Value: ds.Data(l.Hierarchy)})
	}
	if !l.Named {
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CoLevelsUnnamed), Body: ds.M(i18n.CoLevelsUnnamedBody)}
	}
	p.Table = coLevelsTable(*l, first, pg.More)
	return p
}

// coLevelsTable is a page of rows: a column per line, then what no group
// holds and the result; the selection's figures (and a node's outside)
// in the foot.
func coLevelsTable(l CoLevels, first i18n.Key, more string) ds.Table {
	cols := []ds.Column{reportCol(first), reportCol(i18n.CoReportName)}
	for _, ln := range l.Lines {
		cols = append(cols, ds.Column{Label: ds.Raw(ln.Name), Numeric: true})
	}
	cols = append(cols, reportNum(i18n.CoLevelsNotGrouped), reportNum(i18n.CoLevelsResult))
	t := reportTable(first, i18n.CoLevelsEmpty, more, cols...)
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: coLevelCells(r)})
	}
	if l.Outside != nil && more == "" && len(l.Rows) > 0 { // once, after the last node
		outside := coLevelCells(*l.Outside)
		outside[0], outside[1] = ds.M(i18n.CoLevelsOutside), none
		t.Rows = append(t.Rows, ds.Row{Cells: outside})
	}
	if len(l.Rows) > 0 {
		foot := coLevelCells(l.Totals)
		foot[0], foot[1] = ds.M(i18n.CoLevelsSelection), none
		t.Foot = foot
	}
	return t
}

// coLevelCells are a row's cells: its code linked where it has a page,
// its name (a segment's details under it), its amounts.
func coLevelCells(r CoLevelRow) []templ.Component {
	var head []templ.Component
	switch {
	case r.Unassigned:
		head = []templ.Component{ds.M(i18n.CoReportUnassigned), none}
	case r.Indent > 1:
		head = []templ.Component{codeLink(r.Code, r.Path), ds.Group(ds.M(i18n.CoLevelsDepth, r.Indent), ds.Data(r.Name))}
	default:
		head = []templ.Component{codeLink(r.Code, r.Path), coLevelName(r)}
	}
	cells := make([]templ.Component, 0, len(head)+len(r.Amounts)+2)
	cells = append(cells, head...)
	for _, a := range r.Amounts {
		if a.Amount == "" { // a line the API did not name for the row
			cells = append(cells, none)
			continue
		}
		cells = append(cells, money(a))
	}
	return append(cells, money(r.NotGrouped), money(r.Result))
}

// coLevelName is a segment's customer's name with its details, or a
// node's name.
func coLevelName(r CoLevelRow) templ.Component {
	if r.Detail == "" {
		return ds.Data(r.Name)
	}
	return ds.Group(ds.Data(r.Name), ds.Data(r.Detail))
}

// coLevelsLink is the way from a margin or profitability report to its
// layout by levels, keeping the company, the year and the periods.
func coLevelsLink(id string, label i18n.Key, path string, keep url.Values) ds.Button {
	q := url.Values{}
	for _, k := range []string{FieldCompany, FieldYear, FieldPeriodFrom, FieldPeriodTo} {
		if v := keep.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	return ds.Button{Label: ds.M(label), Icon: "data-bar-vertical", Href: CoReportFor(path, q), Attrs: templ.Attributes{"id": id}}
}
