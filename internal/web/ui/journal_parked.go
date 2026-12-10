package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ParkedEntry is one parked entry (ADR-0052 §2, T73h): its summary and
// lines, its approval request and the journal entry it became, and the
// person's decisions on it: a document of the design system (ADR-0085).
func ParkedEntry(s Shell, pp ParkedPage) templ.Component {
	return Screen(s, parkedDocument(pp))
}

// parkedDocument fills the document: the entry's status and key facts in
// the header with the way to its change, then its summary, its links, its
// lines and the person's decisions.
func parkedDocument(pp ParkedPage) ds.DocumentPage {
	h := pp.Header
	body := []templ.Component{ds.Card{Title: ds.M(i18n.EntryHeaderTitle), Body: parkedFacts(h)}}
	body = append(body, journalLinks(journalLink{pp.Audit, i18n.AuditLink}, journalLink{pp.Approval, i18n.ParkedApprovalLink},
		journalLink{pp.Journal, i18n.ParkedJournalLink})...)
	body = append(body, journalLines(pp.Lines, false))
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JournalTitle), Href: pp.Back}, {Label: ds.M(i18n.ParkedTitle)}},
			Title:      ds.M(i18n.ParkedHeading, h.DocType, isoDate(h.Posting)), Status: parkedStatus(h.Status), Facts: parkedKeyFacts(h),
		},
		Notice: journalNotice("parked-done", pp.Done, pp.Refusal),
		Body:   ds.Group(append(body, parkedActions(pp)...)...),
	}
	if pp.Edit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ParkedEditButton), Icon: "edit", Href: pp.Edit}
	}
	return p
}

// parkedKeyFacts are a parked entry's key facts, in the page's header:
// its owner too, or that an agent's proposal has none yet.
func parkedKeyFacts(h ParkedHeader) ds.Facts {
	var facts []ds.Fact
	if h.Company != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(h.Company)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryPostingDate), Value: ds.Date(h.Posting)})
	if h.Debits != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryDebits), Value: ds.Amount{Value: h.Debits.Amount, Currency: h.Debits.Currency, Large: true}})
	}
	var owner templ.Component = ds.M(i18n.ParkedNoOwner)
	if h.Owner != nil {
		owner = ds.Principal{Name: h.Owner.Text, Agent: h.Owner.Agent}
	}
	return ds.Facts{Items: append(facts, ds.Fact{Label: ds.M(i18n.ParkedOwner), Value: owner})}
}

// parkedFacts are the rest of a parked entry's summary. Its reference
// and header text are data, an agent's perhaps.
func parkedFacts(h ParkedHeader) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.EntryDocType), Value: ds.Code(h.DocType)}, {Label: ds.M(i18n.EntryDocDate), Value: ds.Date(h.DocDate)}}
	if h.TaxDate != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryTaxDate), Value: ds.Date(*h.TaxDate)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryCurrency), Value: ds.Code(h.Currency)})
	facts = append(facts, textFacts(h.Reference, h.Header)...)
	return ds.Facts{Rows: true, Items: append(facts,
		ds.Fact{Label: ds.M(i18n.ParkedBy), Value: ds.Principal{Name: h.CreatedBy.Text, Agent: h.CreatedBy.Agent}},
		ds.Fact{Label: ds.M(i18n.ParkedAt), Value: ds.Date(h.Created.UTC())})}
}

// parkedActions are the person's decisions on a parked entry, each a
// form in its card, and the upload of its lines; or why there are none.
// A person who would take an agent's proposal on is told so first.
func parkedActions(pp ParkedPage) []templ.Component {
	if pp.Why == "" && len(pp.Actions) == 0 && pp.Edit == "" && pp.Upload == nil {
		return nil
	}
	var out []templ.Component
	if pp.TakeOn {
		out = append(out, ds.Message{Tone: ds.Warning, ID: "parked-take-on", Title: ds.M(i18n.ParkedTakeOnTitle), Body: ds.M(i18n.ParkedTakeOn)})
	}
	if pp.Why != "" {
		out = append(out, ds.Message{Title: ds.M(i18n.ParkedActionsTitle), Body: ds.M(pp.Why)})
	}
	for _, f := range pp.Actions {
		out = append(out, ds.Card{Body: parkedForm(f)})
	}
	if pp.Upload != nil {
		out = append(out, ds.Card{Body: linesUploadForm(*pp.Upload)})
	}
	return out
}

// parkedForm is one decision on a parked entry: a real form posting the
// CSRF token, the ETag as If-Match and the form's own idempotency key,
// with its reason where it needs one. The post is the page's primary
// action; the cancellation, which nothing undoes, the danger kind.
func parkedForm(f ParkedForm) ds.Form {
	spec := parkedSpecs[f.Verb]
	hidden := []ds.Hidden{{Name: FieldIfMatch, Value: f.ETag}, {Name: FieldIdempotency, Value: f.Key}}
	if f.Request != "" {
		hidden = append(hidden, ds.Hidden{Name: FieldRequest, Value: f.Request})
	}
	section := ds.Section{Title: ds.M(spec.Button), Help: ds.M(spec.Hint)}
	if spec.Text != "" {
		reason := ds.Field{Kind: ds.TextAreaField, ID: "parked-" + f.Verb + "-text", Name: FieldComment, Label: ds.M(spec.Text),
			Help: ds.M(spec.TextHint), Value: f.Text, Required: true, Wide: true}
		if f.TextError != "" {
			reason.Error = ds.M(f.TextError)
		}
		section.Fields = []ds.Field{reason}
	}
	return ds.Form{Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Sections: []ds.Section{section},
		Actions: ds.Button{Label: ds.M(spec.Button), Kind: spec.Kind, Submit: true, Attrs: templ.Attributes{"id": "parked-" + f.Verb + "-button"}}}
}

// linesUploadForm replaces the entry's lines with a CSV file's: a
// multipart form with the CSRF token, the entry's ETag and a fresh
// idempotency key, and what is wrong with the file or its rows. The file
// is never kept: after a refusal the form says to choose it again.
func linesUploadForm(f LinesUpload) ds.Form {
	form := ds.Form{Action: f.Action, Multipart: true, CSRF: f.CSRF, Errors: rowErrors(f),
		Hidden:   []ds.Hidden{{Name: FieldIfMatch, Value: f.ETag}, {Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.UploadLinesTitle), Help: ds.M(i18n.UploadLinesLead), Fields: []ds.Field{csvField("upload-file", i18n.UploadLinesFileHint, f.FileError)}}},
		Actions:  ds.Button{Label: ds.M(i18n.UploadLinesSubmit), Icon: "arrow-upload", Submit: true, Attrs: templ.Attributes{"id": "upload-lines-button"}}}
	if f.Again {
		form.Note = ds.M(i18n.UploadChooseAgain)
	}
	return form
}

// csvField is a CSV file's field: one file, its hint and its error.
func csvField(id string, hint, err i18n.Key) ds.Field {
	file := ds.Field{ID: id, Name: FieldFile, Label: ds.M(i18n.UploadLinesFile), Help: ds.M(hint), Wide: true,
		Attrs: templ.Attributes{"type": "file", "accept": ".csv,text/csv"}}
	if err != "" {
		file.Error = ds.M(err)
	}
	return file
}

// rowErrors are the rows of a file to correct, as a form's error summary:
// each row's line in the file, its column and what is wrong with it, and
// how many more there are; nil when no row is wrong.
func rowErrors(f LinesUpload) *ds.Message {
	if len(f.Rows) == 0 {
		return nil
	}
	var rows ds.List
	for _, e := range f.Rows {
		where, what := ds.M(i18n.UploadLinesRow, e.Row), ds.M(e.Error)
		if e.Column != "" {
			where = ds.M(i18n.UploadLinesRowColumn, e.Row, e.Column)
		}
		if e.Reason != "" {
			what = ds.M(e.Error, e.Reason)
		}
		rows = append(rows, ds.ListItem{Title: ds.Group(where, ds.Value(" "), what)})
	}
	if f.More > 0 {
		rows = append(rows, ds.ListItem{Title: ds.M(i18n.UploadLinesMore, f.More)})
	}
	return &ds.Message{Title: ds.M(i18n.UploadLinesRowsTitle), Body: rows}
}
