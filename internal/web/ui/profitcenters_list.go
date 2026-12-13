package ui

import (
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// profitCtrTones are the tones of a profit center's statuses; a status
// the workspace does not know is neutral.
var profitCtrTones = map[i18n.Key]string{i18n.ProfitCtrStatusActive: ds.Success, i18n.ProfitCtrStatusPending: ds.Warning}

// ProfitCenters is the profit centers' list (listProfitCenters, SAP
// KE53): the active ones first, each with its segment, its companies, its
// validity and its status, filtered by company, segment and code.
func ProfitCenters(s Shell, l ProfitCtrList) templ.Component { return Screen(s, profitCentersPage(l)) }

// profitCentersPage fills the list: the request of a new profit center is
// its primary action; a filter that is not valid or the API's refusal
// takes the table's place.
func profitCentersPage(l ProfitCtrList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ProfitCtrTitle), Sub: ds.M(i18n.ProfitCtrLead), Tabs: statusTabs(i18n.ProfitCtrTabs, l.Tabs)},
		Filters: profitCtrFilters(l), Toolbar: ds.Toolbar{End: ds.Link{Label: ds.M(i18n.ProfitCtrSegmentsLink), Href: SegmentsPath}}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ProfitCtrNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ProfitCtrRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.CodeError == "":
		p.Table = profitCtrTable(l.Rows, l.More, true)
	}
	return p
}

// profitCtrFilters are the list's company, segment and code, a plain GET
// form keeping the status; a choice that could not be read is not
// offered.
func profitCtrFilters(l ProfitCtrList) ds.FilterBar {
	bar := ds.FilterBar{Action: ProfitCentersPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}, Clear: ProfitCentersPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("profitctrs-company", l.Companies))
	}
	if l.Segments != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "profitctrs-segment", Name: FieldProfitCtrSegment,
			Label: ds.M(i18n.ProfitCtrSegment), Options: append([]ds.Option{{Label: ds.M(i18n.ProfitCtrSegmentAll)}}, options(l.Segments)...)})
	}
	bar.Fields = append(bar.Fields, msgError(ds.Field{ID: "profitctrs-code", Name: FieldProfitCtrCode, Label: ds.M(i18n.ProfitCtrCode),
		Help: ds.M(i18n.ProfitCtrCodeHint), Value: l.Code, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, l.CodeError))
	return bar
}

// profitCtrTable is a page of profit centers, each leading to its page;
// companies says whether the companies are a column (a segment's page
// leaves it out for room).
func profitCtrTable(rows []ProfitCtrRow, more string, companies bool) ds.Table {
	labels := []i18n.Key{i18n.ProfitCtrCode, i18n.ProfitCtrName, i18n.ProfitCtrSegment, i18n.ProfitCtrCompanies, i18n.ProfitCtrFrom,
		i18n.ProfitCtrTo, i18n.ProfitCtrStatus}
	if !companies {
		labels = []i18n.Key{i18n.ProfitCtrCode, i18n.ProfitCtrName, i18n.ProfitCtrFrom, i18n.ProfitCtrTo, i18n.ProfitCtrStatus}
	}
	t := ds.Table{Caption: ds.M(i18n.ProfitCtrCaption), Columns: columns(labels),
		Empty:      ds.Empty{Icon: "target", Title: ds.M(i18n.ProfitCtrEmpty), Body: ds.M(i18n.ProfitCtrEmptyHint)},
		Pagination: ds.Pagination{Next: more}}
	for _, r := range rows {
		cells := []templ.Component{code(r.Code), ds.Data(r.Name)}
		if companies {
			cells = append(cells, codeOrNone(r.Segment), profitCtrCompanies(r.Companies))
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, profitCtrDay(r.From), profitCtrDay(r.To), profitCtrStatus(r.Status, r.Pending))})
	}
	return t
}

// profitCtrCompanies are a profit center's companies by name, as data;
// the dash for none the person may see.
func profitCtrCompanies(names []string) templ.Component {
	if len(names) == 0 {
		return none
	}
	return ds.Data(strings.Join(names, ", "))
}

// profitCtrDay is a day of a validity; the dash for none (open-ended).
func profitCtrDay(d *time.Time) templ.Component {
	if d == nil {
		return none
	}
	return ds.Date(*d)
}

// profitCtrStatus is a status as a tag in its tone, with a tag saying a
// change waits for approval.
func profitCtrStatus(l Label, pending bool) templ.Component {
	tag := labelTag(l, profitCtrTones[l.Key])
	if !pending {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ProfitCtrChangePending), Tone: ds.Warning, Small: true})
}

// ProfitCtrSegments is the segments' list (listSegments, IFRS 8
// operating segments), by code.
func ProfitCtrSegments(s Shell, l ProfitCtrSegmentList) templ.Component {
	return Screen(s, profitCtrSegmentsPage(l))
}

// profitCtrSegmentsPage fills the list: a new segment is its primary
// action; the API's refusal takes the table's place.
func profitCtrSegmentsPage(l ProfitCtrSegmentList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ProfitCtrSegmentsTitle), Sub: ds.M(i18n.ProfitCtrSegmentsLead)},
		Filters: ds.FilterBar{Action: SegmentsPath, Clear: SegmentsPath, Fields: []ds.Field{msgError(ds.Field{ID: "segments-code",
			Name: FieldProfitCtrCode, Label: ds.M(i18n.ProfitCtrCode), Help: ds.M(i18n.ProfitCtrCodeHint), Value: l.Code, Code: true,
			Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, l.CodeError)}},
		Toolbar: ds.Toolbar{End: ds.Link{Label: ds.M(i18n.ProfitCtrCentersLink), Href: ProfitCentersPath}}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ProfitCtrSegmentNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.CodeError == "":
		t := ds.Table{Caption: ds.M(i18n.ProfitCtrSegmentsTitle),
			Columns:    columns([]i18n.Key{i18n.ProfitCtrCode, i18n.ProfitCtrName, i18n.ProfitCtrDescription}),
			Empty:      ds.Empty{Icon: "layer", Title: ds.M(i18n.ProfitCtrSegmentsEmpty), Body: ds.M(i18n.ProfitCtrSegmentsEmptyHint)},
			Pagination: ds.Pagination{Next: l.More}}
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), profitCtrText(r.Description)}})
		}
		p.Table = t
	}
	return p
}

// profitCtrText is a text the API keeps, as data; the dash for none.
func profitCtrText(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}
