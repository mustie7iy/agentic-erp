package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CountryPacks is the released country packs' list (listCountryPacks),
// by country and version: the same for every tenant, read only here. A
// pack is not applied from these pages (the product owner: tax packs
// read only).
func CountryPacks(s Shell, l NumberingPackList) templ.Component {
	return Screen(s, numberingPacksPage(l))
}

// numberingPacksPage fills the list: a country typed wrong or the API's
// refusal takes the table's place.
func numberingPacksPage(l NumberingPackList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.NumberingPacksTitle), Sub: ds.M(i18n.NumberingPacksLead)},
		Filters: ds.FilterBar{Action: CountryPacksPath, Clear: CountryPacksPath, Fields: []ds.Field{
			filtered(msgError(ds.Field{ID: "packs-country", Name: FieldNumberingCountry, Label: ds.M(i18n.NumberingCountry), Help: ds.M(i18n.NumberingCountryHint),
				Value: l.Country, Code: true, Attrs: templ.Attributes{"translate": "no", "maxlength": "2", "autocomplete": "off"}}, l.CountryError),
				l.Countries.Filter(l.Country, i18n.InvoicesStatusAll))}}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.NumberingPacksRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = numberingPacksTable(l)
	}
	return p
}

// numberingPacksTable is a page of packs, each leading to its page.
func numberingPacksTable(l NumberingPackList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingPacksCaption),
		Columns: columns([]i18n.Key{i18n.NumberingPackName, i18n.NumberingCountry, i18n.NumberingPackVersion, i18n.NumberingValidFrom,
			i18n.NumberingSignOff}),
		Empty:      ds.Empty{Icon: "globe", Title: ds.M(i18n.NumberingPacksEmpty)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Name), ds.Code(r.Country), ds.Code(r.Version),
			ds.Date(r.ValidFrom), numberingSignOffTag(r.SignedOff)}})
	}
	return t
}

// numberingSignOffTag says whether a tax specialist signed a pack off.
func numberingSignOffTag(signed bool) ds.Tag {
	if signed {
		return ds.Tag{Label: ds.M(i18n.NumberingSignedOff), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.NumberingNotSignedOff), Tone: ds.Warning}
}

// CountryPack is one released country pack on the document template:
// its country, version, first day and hash, the tax specialist's
// sign-off, how many settings of each kind it holds, the legal sources it
// rests on and the retention periods it suggests.
func CountryPack(s Shell, pp NumberingPackPage) templ.Component {
	return Screen(s, numberingPackDocument(pp))
}

// numberingPackDocument fills the document; the sources and periods are
// the pack's text, data that is never translated.
func numberingPackDocument(pp NumberingPackPage) ds.DocumentPage {
	r := pp.Row
	facts := []ds.Fact{
		{Label: ds.M(i18n.NumberingCountry), Value: ds.Code(r.Country)},
		{Label: ds.M(i18n.NumberingPackVersion), Value: ds.Code(r.Version)},
		{Label: ds.M(i18n.NumberingValidFrom), Value: ds.Date(r.ValidFrom)},
		{Label: ds.M(i18n.NumberingHash), Value: ds.Code(pp.Hash)},
	}
	if pp.Specialist != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.NumberingSpecialist), Value: ds.Data(pp.Specialist)},
			ds.Fact{Label: ds.M(i18n.NumberingSignedOn), Value: code(pp.Signed)})
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NumberingNavPacks), Href: CountryPacksPath}, {Label: ds.Raw(r.Name)}},
		Title:      ds.Raw(r.Name), Code: r.Country + " " + r.Version, Status: numberingSignOffTag(r.SignedOff), Facts: ds.Facts{Items: facts},
	}
	page := ds.DocumentPage{Header: header, Body: ds.Group(
		ds.Card{Title: ds.M(i18n.NumberingContents), Body: numberingContents(pp.Contents)},
		ds.Card{Title: ds.M(i18n.NumberingSources), Body: ds.Inert(numberingSourcesTable(pp.Sources))},
		ds.Card{Title: ds.M(i18n.NumberingRetention), Body: ds.Inert(numberingRetentionTable(pp.Retention))})}
	if !r.SignedOff {
		page.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.NumberingNotSignedOff), Body: ds.M(i18n.NumberingNotSignedOffBody)}
	}
	return page
}

// numberingContents are how many settings of each kind the pack holds.
func numberingContents(c NumberingContents) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.NumberingAccounts), Value: ds.Count(c.Accounts)},
		{Label: ds.M(i18n.NumberingTaxCodes), Value: ds.Count(c.TaxCodes)},
		{Label: ds.M(i18n.NumberingHolidays), Value: ds.Count(c.Holidays)},
		{Label: ds.M(i18n.NumberingNav), Value: ds.Count(c.NumberRanges)},
		{Label: ds.M(i18n.NumberingPaymentTerms), Value: ds.Count(c.PaymentTerms)},
		{Label: ds.M(i18n.NumberingRetentionRules), Value: ds.Count(c.RetentionRules)},
	}}
}

// numberingSourcesTable is the laws, regulations and publications the
// pack follows, each with where it is published and when it was read.
func numberingSourcesTable(sources []NumberingSource) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingSources), Columns: columns([]i18n.Key{i18n.NumberingSourceTitle, i18n.NumberingSourceURL,
		i18n.NumberingRetrieved}), Empty: ds.Empty{Title: ds.M(i18n.NumberingSourcesEmpty)}}
	for _, s := range sources {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(s.Title), code(s.URL), code(s.Retrieved)}})
	}
	return t
}

// numberingRetentionTable is the retention periods the pack suggests, by
// document kind, each with the law it rests on.
func numberingRetentionTable(periods []NumberingRetention) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingRetention), Columns: columns([]i18n.Key{i18n.NumberingRetentionKind, i18n.NumberingYears,
		i18n.NumberingSourceTitle}, i18n.NumberingYears), Empty: ds.Empty{Title: ds.M(i18n.NumberingRetentionEmpty)}}
	for _, p := range periods {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(p.Kind), ds.Count(p.Years), ds.Excerpt(p.Source)}})
	}
	return t
}
