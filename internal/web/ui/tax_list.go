package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// TaxRegistrations is the tax registrations' list (ADR-0049 §10) on the
// list template (ADR-0085): the registrations covering a company the
// person may act in, filtered by company and authority in a plain GET
// form, each linked to its page.
func TaxRegistrations(s Shell, l TaxRegistrationList) templ.Component {
	return Screen(s, taxRegistrationsPage(l))
}

// taxRegistrationsPage fills the list.
func taxRegistrationsPage(l TaxRegistrationList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.TaxTitle), Sub: ds.M(i18n.TaxLead)},
		Filters: taxFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.TaxRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = taxRegistrationsTable(l)
	}
	return p
}

// taxFilters are the list's filters; the companies are not offered when
// they could not be listed.
func taxFilters(f TaxFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: TaxPath, Clear: TaxPath}
	if f.Companies != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "tax-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append(all, options(f.Companies)...)})
	}
	bar.Fields = append(bar.Fields, filtered(ds.Field{ID: "tax-authority", Name: "authority", Label: ds.M(i18n.TaxAuthority),
		Help: ds.M(i18n.TaxAuthorityHint), Value: f.Authority, Code: true}, f.Authorities.Filter(f.Authority, i18n.InvoicesStatusAll)))
	return bar
}

// taxRegistrationsTable is a page of registrations by code. The number is
// what the API gives of it: its last characters.
func taxRegistrationsTable(l TaxRegistrationList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.TaxTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.TaxRegistration)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.TaxMembers)},
			{Label: ds.M(i18n.TaxAuthority)}, {Label: ds.M(i18n.TaxNumberEnds)}, {Label: ds.M(i18n.TaxReturnType)}, {Label: ds.M(i18n.TaxFrequency)},
			{Label: ds.M(i18n.TaxFirstPeriod)}, {Label: ds.M(i18n.TaxLastPeriod)}, {Label: ds.M(i18n.TaxStatus)}},
		Empty:      ds.Empty{Icon: "gavel", Title: ds.M(i18n.TaxEmpty), Body: ds.M(i18n.TaxEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		last := templ.Component(none)
		if r.Last != nil {
			last = ds.Date(*r.Last)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Code), taxCompany(r.CompanyCode, r.Company), taxMembers(r.Members), code(r.Authority), code(r.NumberLast4),
			code(r.ReturnType), labelMsg(r.Frequency), ds.Date(r.First), last, labelTag(r.Status, taxRegistrationTone(r.Status)),
		}})
	}
	return t
}

// taxCompany is a registration's company: its code, as the API gives it,
// and its name when it could be read.
func taxCompany(companyCode, name string) templ.Component {
	if name == "" {
		return code(companyCode)
	}
	return ds.Group(code(companyCode), ds.Value(" "), party(name))
}

// taxMembers are a tax group's other members by their company codes, or
// the dash for a registration of one company.
func taxMembers(codes []string) templ.Component {
	if len(codes) == 0 {
		return none
	}
	out := make([]templ.Component, 0, 2*len(codes))
	for i, c := range codes {
		if i > 0 {
			out = append(out, ds.Value(" "))
		}
		out = append(out, ds.Code(c))
	}
	return ds.Group(out...)
}

// taxRegistrationTone is the tone of a registration's status; the word
// says it.
func taxRegistrationTone(l Label) string {
	if l.Key == i18n.TaxStatusActive {
		return ds.Success
	}
	return ds.Neutral
}

// taxCrumbs is where a page of a registration is: the registrations'
// list, the registration (by its page, "" on its own page) and the page.
func taxCrumbs(registration, registrationCode string, page ds.Msg) ds.Breadcrumb {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.TaxNav), Href: TaxPath}}
	if registration != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(registrationCode), Href: registration})
	}
	return append(crumbs, ds.Crumb{Label: page})
}

// TaxRegistration is one registration (ADR-0049 §10, §11) on the document
// template: its filing periods, each linked to its draft return for a
// person who may read returns, and the returns prepared for it.
func TaxRegistration(s Shell, rp TaxRegistrationPage) templ.Component {
	return Screen(s, taxRegistrationDocument(rp))
}

// taxRegistrationDocument fills the document: the periods, then the
// returns.
func taxRegistrationDocument(rp TaxRegistrationPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.TaxPeriodsUpTo), Value: ds.Date(rp.UpTo)}}
	if rp.TimeZone != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxTimeZone), Value: ds.Code(rp.TimeZone)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.TaxPeriodsTitle), Body: taxPeriodsTable(rp)}}
	if rp.Returns != nil {
		body = append(body, taxReturnsCard(*rp.Returns))
	}
	h := ds.PageHeader{Breadcrumb: taxCrumbs("", "", ds.Raw(rp.Code)), Title: ds.M(i18n.TaxRegistrationTitle), Code: rp.Code,
		Facts: ds.Facts{Items: facts}}
	if rp.AuditFiles != "" {
		h.Actions = ds.Button{Label: ds.M(i18n.TaxAuditTitle), Href: rp.AuditFiles}
	}
	return ds.DocumentPage{Header: h, Body: ds.Group(body...)}
}

// taxPeriodsTable is a page of the registration's periods, the latest
// first; a period's first day is the link to its draft return.
func taxPeriodsTable(rp TaxRegistrationPage) ds.Table {
	t := ds.Table{
		Caption:    ds.M(i18n.TaxPeriodsTitle),
		Columns:    []ds.Column{{Label: ds.M(i18n.TaxPeriodStart)}, {Label: ds.M(i18n.TaxPeriodEnd)}},
		Empty:      ds.Empty{Icon: "calendar-month", Title: ds.M(i18n.TaxPeriodsEmpty)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: rp.PeriodsMore},
	}
	for _, p := range rp.Periods {
		t.Rows = append(t.Rows, ds.Row{Href: p.Draft, Cells: []templ.Component{ds.Date(p.Start), ds.Date(p.End)}})
	}
	return t
}

// taxReturnsCard is a page of the registration's returns, the latest
// period first, each linked to its page; the API's refusal to list them
// in their place.
func taxReturnsCard(l TaxReturnList) ds.Card {
	c := ds.Card{Title: ds.M(i18n.TaxReturnsTitle)}
	if l.Refusal != nil {
		c.Body = RefusalMessage(*l.Refusal)
		return c
	}
	t := ds.Table{
		Caption: ds.M(i18n.TaxReturnsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.TaxPeriodStart)}, {Label: ds.M(i18n.TaxPeriodEnd)}, {Label: ds.M(i18n.TaxReturnKind)},
			{Label: ds.M(i18n.TaxStatus)}, {Label: ds.M(i18n.TaxReturnType)}, {Label: ds.M(i18n.TaxPreparedBy)}, {Label: ds.M(i18n.TaxPreparedOn)}},
		Empty:      ds.Empty{Icon: "document", Title: ds.M(i18n.TaxReturnsEmpty)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: l.More},
	}
	// The day of the preparation in UTC, as the other screens show a
	// time: none states a time's zone yet.
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Start), ds.Date(r.End), labelMsg(r.Kind),
			labelTag(r.Status, taxReturnTone(r.Status)), code(r.ReturnType), principal(r.PreparedBy), ds.Date(r.PreparedAt.UTC())}})
	}
	c.Body = t
	return c
}

// taxReturnTone is the tone of a return's status; the word says it.
func taxReturnTone(l Label) string {
	switch l.Key {
	case i18n.TaxReturnFiled:
		return ds.Success
	case i18n.TaxReturnApproved:
		return ds.Info
	case i18n.TaxReturnPrepared:
		return ds.Warning
	case i18n.TaxReturnRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}
