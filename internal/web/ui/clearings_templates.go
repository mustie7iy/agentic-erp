package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Templates is the entry templates' list (ADR-0056, batch 117) on the
// list template (ADR-0085): the saved manual entries by status as tabs,
// of a company or of every one, each linked to its page.
func Templates(s Shell, l TemplateList) templ.Component {
	return Screen(s, templatesPage(l))
}

// templatesPage fills the list.
func templatesPage(l TemplateList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.ClearingTemplatesTitle), Sub: ds.M(i18n.ClearingTemplatesLead),
			Tabs: statusTabs(i18n.ClearingTemplatesStatusNav, l.Tabs)},
		Filters: companyFilter(TemplatesPath, "templates-company", l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}}),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClearingTemplatesRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = templatesTable(l)
	}
	return p
}

// templatesTable is a page of templates. Their names are what people
// typed: data.
func templatesTable(l TemplateList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClearingTemplatesListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.ClearingTemplateName)}, {Label: ds.M(i18n.ClearingTemplateStatus)}, {Label: ds.M(i18n.InvoiceCompany)},
			{Label: ds.M(i18n.EntryDocType)}, {Label: ds.M(i18n.EntryCurrency)}, {Label: ds.M(i18n.ClearingTemplateFrequency)},
			{Label: ds.M(i18n.ClearingTemplateNextDue)}, {Label: ds.M(i18n.ParkedOwner)}},
		Empty:      ds.Empty{Icon: "arrow-repeat-all", Title: ds.M(i18n.ClearingTemplatesEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Data(r.Name), templateStatus(r.Status), party(r.Company), ds.Code(r.DocType), ds.Code(r.Currency), templateFrequency(r.Frequency),
			optionalDate(r.NextDue), templateOwner(r.Owner),
		}})
	}
	return t
}

// templateStatus is a template's status in words: active, retired, or a
// status the workspace does not know, as it is.
func templateStatus(l Label) ds.Tag {
	tone := ds.Neutral
	if l.Key == i18n.ClearingTemplateActive {
		tone = ds.Success
	}
	return labelTag(l, tone)
}

// templateFrequency is how often a template's entry recurs, or that it
// has no schedule.
func templateFrequency(l *Label) templ.Component {
	if l == nil {
		return ds.M(i18n.ClearingTemplateNoSchedule)
	}
	return labelMsg(*l)
}

// templateOwner is the person who owns a template, or that none does yet.
func templateOwner(n *Name) templ.Component {
	if n == nil {
		return ds.M(i18n.ClearingTemplateNoOwner)
	}
	return principal(*n)
}

// Template is one entry template on the document template: its summary,
// its schedule, its lines, and the person's decisions on it: an entry
// parked from it, and its retirement.
func Template(s Shell, tp TemplatePage) templ.Component {
	return Screen(s, templateDocument(tp))
}

// templateDocument fills the document: the template's facts and schedule,
// its lines as a parked entry's, then the decisions.
func templateDocument(tp TemplatePage) ds.DocumentPage {
	var header []ds.Fact
	if tp.Company != "" {
		header = append(header, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(tp.Company)})
	}
	header = append(header, ds.Fact{Label: ds.M(i18n.EntryCurrency), Value: ds.Code(tp.Currency)},
		ds.Fact{Label: ds.M(i18n.ParkedOwner), Value: templateOwner(tp.Owner)})
	var notices []templ.Component
	if n := journalNotice("template-done", tp.Done, tp.Refusal); n != nil {
		notices = append(notices, n)
	}
	if tp.Retired {
		notices = append(notices, ds.Message{ID: "template-retired", Title: ds.M(i18n.ClearingTemplateRetired), Body: ds.M(i18n.ClearingTemplateIsRetired)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.ClearingTemplateFacts), Body: templateFacts(tp)}}
	body = append(body, templateSchedule(tp)...)
	body = append(body, journalLines(tp.Lines, false))
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClearingTemplatesTitle), Href: TemplatesPath}, {Label: ds.M(i18n.ClearingTemplateTitle)}},
			Title:      ds.M(i18n.ClearingTemplateTitle), Sub: ds.Raw(tp.Name), Status: templateStatus(tp.Status), Facts: ds.Facts{Items: header},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(append(body, templateActions(tp)...)...),
	}
}

// templateFacts are the rest of a template's summary. Its reference and
// header text are data.
func templateFacts(tp TemplatePage) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.ClearingTemplateName), Value: ds.Data(tp.Name)}, {Label: ds.M(i18n.EntryDocType), Value: ds.Code(tp.DocType)}}
	facts = append(facts, textFacts(tp.Reference, tp.Header)...)
	return ds.Facts{Rows: true, Items: append(facts,
		ds.Fact{Label: ds.M(i18n.ClearingTemplateSavedBy), Value: principal(tp.SavedBy)},
		ds.Fact{Label: ds.M(i18n.ClearingTemplateSavedAt), Value: ds.Date(tp.SavedAt.UTC())})}
}

// optionalDate is a date, or the dash where there is none.
func optionalDate(t *time.Time) templ.Component {
	if t == nil {
		return none
	}
	return ds.Date(*t)
}

// templateSchedule is the template's schedule in a card, with the last
// date it could not park an entry for, as the API explained it; nothing
// without a schedule. A schedule no person owns parks nothing, said so.
func templateSchedule(tp TemplatePage) []templ.Component {
	sc := tp.Schedule
	if sc == nil {
		return nil
	}
	facts := []ds.Fact{{Label: ds.M(i18n.ClearingTemplateFrequency), Value: labelMsg(sc.Frequency)},
		{Label: ds.M(i18n.ClearingScheduleDay), Value: number(sc.Day)}, {Label: ds.M(i18n.ClearingScheduleStarts), Value: ds.Date(sc.Starts)}}
	if sc.Ends != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClearingScheduleEnds), Value: ds.Date(*sc.Ends)})
	}
	if sc.Occurrences > 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClearingScheduleOccurrences), Value: number(sc.Occurrences)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.ClearingTemplateNextDue), Value: optionalDate(sc.NextDue)},
		ds.Fact{Label: ds.M(i18n.ClearingScheduleLast), Value: optionalDate(sc.Last)})
	parts := []templ.Component{ds.Facts{Rows: true, Items: facts}}
	if tp.Owner == nil && !tp.Retired {
		parts = append(parts, ds.Note{Body: ds.M(i18n.ClearingScheduleNoOwner), Muted: true})
	}
	if u := tp.Unparked; u != nil {
		parts = append(parts, ds.Message{Tone: ds.Warning, ID: "template-unparked", Title: ds.M(i18n.ClearingRefusalTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.ClearingRefusalDate), Value: ds.Date(u.Date)}, {Label: ds.M(i18n.ClearingRefusalCode), Value: ds.Code(u.Code)},
			{Label: ds.M(i18n.ClearingRefusalDetail), Value: ds.Data(u.Detail)}}}})
	}
	return []templ.Component{ds.Card{Title: ds.M(i18n.ClearingScheduleTitle), Body: ds.Group(parts...)}}
}

// templateActions are the person's decisions on a template, each a form
// in its card, and why this person does not retire it.
func templateActions(tp TemplatePage) []templ.Component {
	var out []templ.Component
	if tp.Park != nil {
		out = append(out, ds.Card{Body: templateParkForm(*tp.Park)})
	}
	if tp.Change != nil {
		out = append(out, ds.Card{Body: templateChangeForm(*tp.Change)})
	}
	if tp.Retire != nil {
		out = append(out, ds.Card{Body: templateRetireForm(*tp.Retire)})
	}
	if tp.Why != "" {
		out = append(out, ds.Message{ID: "template-why", Title: ds.M(i18n.ClearingRetireTitle), Body: ds.M(tp.Why)})
	}
	return out
}

// templateParkForm parks an entry from the template (the page's primary
// action): a real form posting the CSRF token, the template's ETag as
// If-Match and the form's own idempotency key, with the entry's dates and
// its reference.
func templateParkForm(f TemplateParkForm) ds.ActionForm {
	return ds.ActionForm{ID: "template-park", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.ClearingParkTitle), Help: ds.M(i18n.ClearingParkHint),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "template-posting", Name: FieldPostingDate, Label: ds.M(i18n.EntryPostingDate),
				Help: ds.M(i18n.EntryPostingDateHint), Value: f.Posting, Required: true}, f.PostingError),
			msgError(ds.Field{Kind: ds.DateField, ID: "template-docdate", Name: FieldDocDate, Label: ds.M(i18n.EntryDocDate),
				Help: ds.M(i18n.ClearingParkDocDateHint), Value: f.DocDate, Optional: true}, f.DocDateError),
			msgError(ds.Field{ID: "template-reference", Name: FieldReference, Label: ds.M(i18n.EntryReference),
				Help: ds.M(i18n.ClearingParkReferenceHint), Value: f.Reference, Optional: true}, f.RefError),
		},
		Submit: ds.Button{Label: ds.M(i18n.ClearingParkSubmit), Kind: ds.Primary}}
}

// templateRetireForm retires the template, which nothing undoes: the
// danger kind, and its help says so.
func templateRetireForm(f TemplateRetireForm) ds.ActionForm {
	return ds.ActionForm{ID: "template-retire", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.ClearingRetireTitle), Help: ds.M(i18n.ClearingRetireHint),
		Submit: ds.Button{Label: ds.M(i18n.ClearingRetireSubmit), Kind: ds.DangerKind}}
}
