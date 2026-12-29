package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// recordsTones are the tones of the holds' and runs' statuses; a status
// the API adds later is shown as it wrote it, untoned.
var recordsTones = map[string]string{"active": ds.Warning, "released": ds.Neutral, "queued": ds.Info, "completed": ds.Success, "failed": ds.Danger}

// recordsStatus is a hold's or a run's status as a tag, in its word.
func recordsStatus(status string, of []EnumValue) ds.Tag {
	for _, v := range of {
		if v.Value == status {
			return ds.Tag{Label: ds.M(v.Label), Tone: recordsTones[status]}
		}
	}
	return ds.Tag{Label: ds.Raw(status)}
}

// recordsYear is a fiscal year as it is written.
func recordsYear(y int32) ds.Msg { return ds.Raw(strconv.FormatInt(int64(y), 10)) }

// legalHoldCovers is what a hold covers: the partner by name over its
// number, or the company by name over its code and the year.
func legalHoldCovers(c LegalHoldCover) templ.Component {
	if c.PartnerNumber != "" || c.PartnerName != "" {
		return ds.Party{Name: c.PartnerName, Number: c.PartnerNumber}
	}
	if c.CompanyCode == "" && c.CompanyName == "" {
		return none
	}
	return ds.Group(ds.Party{Name: c.CompanyName, Number: c.CompanyCode}, ds.M(i18n.RecordsCoverYear, recordsYear(c.Year).Text))
}

// LegalHolds is the legal holds' list (listLegalHolds; ADR-0079 §13):
// active first, newest first, filtered by scope and company, each with
// what it covers, why, its status and who placed it when.
func LegalHolds(s Shell, l LegalHoldList) templ.Component { return Screen(s, legalHoldsPage(l)) }

// legalHoldsPage fills the list: placing a hold is its primary action
// for a person who may; a filter not valid or the API's refusal takes
// the table's place.
func legalHoldsPage(l LegalHoldList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.RecordsHoldsTitle), Sub: ds.M(i18n.RecordsHoldsLead), Tabs: statusTabs(i18n.RecordsHoldTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RecordsHoldNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: legalHoldFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RecordsHoldsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		t := ds.Table{Caption: ds.M(i18n.RecordsHoldsCaption),
			Columns: columns([]i18n.Key{i18n.RecordsCovers, i18n.RecordsScope, i18n.RecordsReason, i18n.MasterStatus, i18n.RecordsPlaced,
				i18n.RecordsPlacedBy}),
			Empty:      ds.Empty{Icon: "gavel", Title: ds.M(i18n.RecordsHoldsEmpty), Body: ds.M(i18n.RecordsHoldsEmptyBody)},
			Pagination: ds.Pagination{Next: l.More}}
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{legalHoldCovers(r.Cover), labelMsg(r.Cover.Scope), ds.Data(r.Reason),
				recordsStatus(r.Status, RecordsHoldStatus), ds.DateTime(r.Placed), principal(Name{Text: r.PlacedBy})}})
		}
		p.Table = t
	}
	return p
}

// legalHoldFilters are the list's filters, a plain GET form keeping the
// status tab: the scope, the company (not offered when the companies
// could not be listed) and the fiscal year.
func legalHoldFilters(l LegalHoldList) ds.FilterBar {
	bar := ds.FilterBar{Action: LegalHoldsPath}
	if l.Filters.Scope != "" || l.Filters.Company != "" || l.Filters.Year != "" {
		bar.Clear = LegalHoldsPath
	}
	if l.Filters.Status != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldStatus, Value: l.Filters.Status}}
	}
	bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "holds-scope", Name: FieldRecordsScope, Label: ds.M(i18n.RecordsScope),
		Options: choices(i18n.RecordsScopeAll, RecordsScopes, l.Filters.Scope)})
	if len(l.Companies) > 0 {
		bar.Fields = append(bar.Fields, companyChoice("holds-company", l.Companies))
	}
	year := recordsYearField("holds-year")
	year.Value = l.Filters.Year
	bar.Fields = append(bar.Fields, yearFilter(year, l.Years, i18n.InvoicesStatusAll, ""))
	return bar
}

// LegalHold is one legal hold on the document template: its release
// first for a person who may manage holds while it is active (the
// dangerous kind, with the reason it needs), then what it covers, why,
// and who placed and released it.
func LegalHold(s Shell, hp LegalHoldPage) templ.Component { return Screen(s, legalHoldDocument(hp)) }

// legalHoldDocument fills the document.
func legalHoldDocument(hp LegalHoldPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.RecordsScope), Value: labelMsg(hp.Cover.Scope)}, {Label: ds.M(i18n.RecordsCovers), Value: legalHoldCover(hp)},
		{Label: ds.M(i18n.RecordsReason), Value: ds.Data(hp.Reason)}, {Label: ds.M(i18n.RecordsPlaced), Value: ds.DateTime(hp.Placed)},
		{Label: ds.M(i18n.RecordsPlacedBy), Value: principal(Name{Text: hp.PlacedBy})}}
	if hp.Released != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RecordsReleased), Value: ds.DateTime(*hp.Released)},
			ds.Fact{Label: ds.M(i18n.RecordsReleasedBy), Value: principal(Name{Text: hp.ReleasedBy})},
			ds.Fact{Label: ds.M(i18n.RecordsReleaseReason), Value: ds.Data(hp.ReleaseReason)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.RecordsHoldFacts), Body: ds.Facts{Rows: true, Items: facts}}}
	if hp.Release != nil {
		body = append([]templ.Component{ds.Decisions{Label: ds.M(i18n.RecordsHoldDecisions), Forms: []ds.ActionForm{legalHoldRelease(*hp.Release)}}},
			body...)
	}
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RecordsHoldsTitle), Href: LegalHoldsPath}, {Label: ds.M(i18n.RecordsHoldOne)}},
		Title: ds.M(i18n.RecordsHoldOne), Status: recordsStatus(hp.Status, RecordsHoldStatus)}
	if hp.Audit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: hp.Audit, Icon: "history"}
	}
	return ds.DocumentPage{Header: header, Notice: doneOrRefused("records-hold-done", hp.Done, hp.Refusal), Body: ds.Group(body...)}
}

// legalHoldCover is what the hold covers on its page: a company linked to
// its page for a reader of companies, and its year to the company's
// retention status.
func legalHoldCover(hp LegalHoldPage) templ.Component {
	c := hp.Cover
	if c.CompanyCode == "" && c.CompanyName == "" {
		return legalHoldCovers(c)
	}
	year := templ.Component(ds.M(i18n.RecordsCoverYear, recordsYear(c.Year).Text))
	if hp.RetentionPath != "" {
		year = ds.Link{Label: ds.M(i18n.RecordsCoverYear, recordsYear(c.Year).Text), Href: hp.RetentionPath}
	}
	return ds.Group(ds.Party{Name: c.CompanyName, Number: c.CompanyCode, Href: hp.CompanyPath}, year)
}

// legalHoldRelease is the hold's release: why it ends, said beside its
// dangerous button.
func legalHoldRelease(r LegalHoldRelease) ds.ActionForm {
	field := commentField("records-release-text", i18n.RecordsReleaseReason, i18n.RecordsReleaseHint, r.Text, r.TextError)
	field.Required = true
	return dangerFieldForm("records-release", r.Action, r.CSRF, sentHidden(r.ETag, r.Key), i18n.RecordsReleaseHelp, i18n.RecordsReleaseSubmit, field)
}

// LegalHoldFormPage is the form that places a legal hold
// (createLegalHold): of a company's fiscal year, chosen from the
// company's, or of a business partner searched by its number or name,
// with the reason. A person who may not place one
// gets the page saying so.
func LegalHoldFormPage(s Shell, f RecordsForm) templ.Component {
	return Screen(s, legalHoldFormPage(f))
}

// legalHoldFormPage fills the page, under the holds in the breadcrumb.
func legalHoldFormPage(f RecordsForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.RecordsHoldNewTitle), Sub: ds.M(i18n.RecordsHoldNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RecordsHoldsTitle), Href: LegalHoldsPath}, {Label: ds.M(i18n.RecordsHoldNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.RecordsBarredTitle, i18n.RecordsHoldBarred)
	}
	scope := ds.Field{Kind: ds.SelectField, ID: "records-hold-scope", Name: FieldRecordsScope, Label: ds.M(i18n.RecordsScope),
		Help: ds.M(i18n.RecordsScopeHint), Required: true, Options: choices("", RecordsScopes, f.Values[FieldRecordsScope])}
	year := []ds.Field{recordsCompanyField("records-hold-company", f),
		yearChoice(recordsYearField("records-hold-year"), f.Years, f.Values[FieldYear], "#records-hold-company")}
	partner := []ds.Field{searchField(ds.Field{ID: "records-hold-partner", Name: FieldRecordsPartner, Label: ds.M(i18n.RecordsPartner),
		Help: ds.M(i18n.RecordsPartnerHint), Code: true}, f.Partners, i18n.RecordsPartnerPickHint)}
	reason := []ds.Field{{Kind: ds.TextAreaField, ID: "records-hold-reason", Name: FieldRecordsReason, Label: ds.M(i18n.RecordsReason),
		Help: ds.M(i18n.RecordsReasonHint), Required: true, Wide: true}}
	sections := []ds.Section{{Fields: []ds.Field{scope}}, {Title: ds.M(i18n.RecordsScopeYear), Help: ds.M(i18n.RecordsYearSectionHint), Fields: year},
		{Title: ds.M(i18n.RecordsScopePartner), Help: ds.M(i18n.RecordsPartnerSectionHint), Fields: partner}, {Fields: reason}}
	recordsSaid(sections, f)
	form := ds.Form{ID: "records-hold-form", Action: NewLegalHoldPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Actions: formActions(i18n.RecordsHoldSave, "records-hold-save", i18n.RecordsHoldBack, LegalHoldsPath)}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// recordsCompanyField is a form's company, chosen from those the API
// listed to the person.
func recordsCompanyField(id string, f RecordsForm) ds.Field {
	opts := []ds.Option{{Value: "", Label: ds.M(i18n.RecordsChooseCompany)}}
	for _, o := range f.Companies {
		opts = append(opts, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == f.Values[FieldCompany]})
	}
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Options: opts}
}

// recordsYearField is a fiscal year's field as it is typed; a form and a
// filter bar give it the list of the years (yearChoice, yearFilter).
func recordsYearField(id string) ds.Field {
	return ds.Field{ID: id, Name: FieldYear, Label: ds.M(i18n.RecordsYear), Help: ds.M(i18n.RecordsYearHint),
		Attrs: templ.Attributes{"inputmode": "numeric", "maxlength": "4"}}
}

// recordsSaid fills the sections' fields with what was typed and what is
// wrong with each.
func recordsSaid(sections []ds.Section, f RecordsForm) {
	for _, s := range sections {
		for j, field := range s.Fields {
			s.Fields[j] = centerSaid(f.Values, f.Errors, field)
		}
	}
}
