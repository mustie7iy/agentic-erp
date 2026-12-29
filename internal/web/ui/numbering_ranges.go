package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NumberRanges is the number ranges' list (listNumberRanges), by document
// type: each range's company, document type, fiscal year, prefix,
// interval, next number, whether it is gapless and its state. Ranges are
// read only here: they change through a change request.
func NumberRanges(s Shell, l NumberingRangeList) templ.Component {
	return Screen(s, numberingRangesPage(l))
}

// numberingRangesPage fills the list: a filter typed wrong or the API's
// refusal takes the table's place.
func numberingRangesPage(l NumberingRangeList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.NumberingRangesTitle), Sub: ds.M(i18n.NumberingRangesLead)},
		Filters: numberingRangeFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.NumberingRangesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = numberingRangesTable(l)
	}
	return p
}

// numberingRangeFilters are the list's filters, a plain GET form: the
// company where the companies could be listed, the document type, chosen
// from the types number ranges exist for, and the fiscal year.
func numberingRangeFilters(l NumberingRangeList) ds.FilterBar {
	bar := ds.FilterBar{Action: NumberRangesPath, Clear: NumberRangesPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("ranges-company", l.Companies))
	}
	bar.Fields = append(bar.Fields,
		listFilter(msgError(ds.Field{ID: "ranges-type", Name: FieldNumberingDocType, Label: ds.M(i18n.NumberingDocType), Help: ds.M(i18n.NumberingDocTypeHint),
			Value: l.DocType, Code: true, Attrs: templ.Attributes{"translate": "no", "maxlength": "40"}}, l.DocTypeError), l.Types, i18n.InvoicesStatusAll),
		yearFilter(msgError(ds.Field{ID: "ranges-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint), Value: l.Year,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, l.YearError), l.Years, i18n.InvoicesStatusAll, ""))
	return bar
}

// numberingRangesTable is a page of ranges, each leading to its page.
func numberingRangesTable(l NumberingRangeList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingRangesCaption),
		Columns: columns([]i18n.Key{i18n.NumberingDocType, i18n.FilterCompany, i18n.PeriodYear, i18n.NumberingPrefix, i18n.NumberingFirst,
			i18n.NumberingLast, i18n.NumberingNext, i18n.NumberingGapless, i18n.NumberingState}),
		Empty:      ds.Empty{Icon: "number-symbol", Title: ds.M(i18n.NumberingRangesEmpty), Body: ds.M(i18n.NumberingRangesEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.DocType), code(r.Company), number(r.Year), code(r.Prefix),
			numberingValue(r.First), numberingValue(r.Last), numberingValue(r.Next), yesNoTag(r.Gapless), numberingStateTag(r.State)}})
	}
	return t
}

// numberingValue is a number of a range, as the documents carry it: a
// code, never grouped.
func numberingValue(n int64) templ.Component { return ds.Code(strconv.FormatInt(n, 10)) }

// yesNoTag is a flag in words, small.
func yesNoTag(v bool) ds.Tag {
	if v {
		return ds.Tag{Label: ds.M(i18n.NumberingYes), Tone: ds.Info, Small: true}
	}
	return ds.Tag{Label: ds.M(i18n.NumberingNo), Small: true}
}

// numberingStateTag is a range's state in its words: nothing issued yet,
// in use, or every number issued.
func numberingStateTag(state string) ds.Tag {
	switch state {
	case NumberingUnused:
		return ds.Tag{Label: ds.M(i18n.NumberingStateUnused)}
	case NumberingExhausted:
		return ds.Tag{Label: ds.M(i18n.NumberingStateExhausted), Tone: ds.Danger}
	}
	return ds.Tag{Label: ds.M(i18n.NumberingStateInUse), Tone: ds.Success}
}

// NumberRange is one number range on the document template: its company,
// document type and year, its prefix, interval and next number, whether
// it is gapless, its state, and who set it up and when it last changed.
func NumberRange(s Shell, rp NumberingRangePage) templ.Component {
	return Screen(s, numberingRangeDocument(rp))
}

// numberingRangeDocument fills the document; the way to the change
// requests, where a range changes, is its action for a person who reads
// them.
func numberingRangeDocument(rp NumberingRangePage) ds.DocumentPage {
	r := rp.Row
	company := code(r.Company)
	if rp.CompanyName != "" {
		company = ds.Party{Name: rp.CompanyName, Number: r.Company, Href: rp.CompanyLink}
	}
	facts := []ds.Fact{
		{Label: ds.M(i18n.FilterCompany), Value: company},
		{Label: ds.M(i18n.PeriodYear), Value: number(r.Year)},
		{Label: ds.M(i18n.NumberingPrefix), Value: code(r.Prefix)},
		{Label: ds.M(i18n.NumberingInterval), Value: ds.M(i18n.NumberingFromTo, strconv.FormatInt(r.First, 10), strconv.FormatInt(r.Last, 10))},
		{Label: ds.M(i18n.NumberingNext), Value: numberingValue(r.Next)},
		{Label: ds.M(i18n.NumberingGapless), Value: yesNoTag(r.Gapless)},
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NumberingNav), Href: NumberRangesPath}, {Label: ds.M(i18n.NumberingRangeTitle)}},
		Title:      ds.M(i18n.NumberingRangeTitle), Code: r.DocType, Status: numberingStateTag(r.State), Facts: ds.Facts{Items: facts},
	}
	if rp.Changes != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.NumberingChanges), Href: rp.Changes}
	}
	audit := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.NumberingVersion), Value: number(rp.Version)},
		{Label: ds.M(i18n.NumberingCreated), Value: ds.DateTime(rp.Created.UTC())},
		{Label: ds.M(i18n.NumberingCreatedBy), Value: principal(rp.CreatedBy)},
		{Label: ds.M(i18n.NumberingUpdated), Value: ds.DateTime(rp.Updated.UTC())},
	}}
	return ds.DocumentPage{Header: header,
		Notice: ds.Message{Tone: ds.Info, Title: ds.M(i18n.NumberingReadOnly), Body: ds.M(i18n.NumberingRangeChangeHint)},
		Body:   ds.Card{Title: ds.M(i18n.NumberingRecord), Body: audit}}
}
