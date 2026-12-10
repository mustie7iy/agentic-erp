package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Entry is one posted entry (ADR-0052 §2, T73h): its summary and lines,
// the entries it is linked to, and its reversal: a document of the design
// system (ADR-0085).
func Entry(s Shell, ep EntryPage) templ.Component {
	return Screen(s, entryDocument(ep))
}

// entryDocument fills the document: the entry's number and key facts in
// the header, then its summary, its links, its lines and its reversal.
func entryDocument(ep EntryPage) ds.DocumentPage {
	h := ep.Header
	body := []templ.Component{ds.Card{Title: ds.M(i18n.EntryHeaderTitle), Body: entryFacts(h)}}
	body = append(body, journalLinks(journalLink{ep.Audit, i18n.AuditLink}, journalLink{h.Parked, i18n.EntryParkedLink},
		journalLink{h.ReversalOf, i18n.EntryReversalOfLink}, journalLink{h.ReversedBy, i18n.EntryReversedByLink})...)
	body = append(body, journalLines(ep.Lines, true))
	switch {
	case ep.Reverse != nil:
		body = append(body, ds.Card{Body: reverseForm(*ep.Reverse)})
	case ep.Why != "":
		body = append(body, ds.Message{Title: ds.M(i18n.EntryReverseTitle), Body: ds.M(ep.Why)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JournalTitle), Href: JournalPath}, {Label: ds.M(i18n.EntriesTitle), Href: ep.Back},
				{Label: ds.M(i18n.EntryHeading, ep.Number)}},
			Title: ds.M(i18n.EntryTitle), Code: ep.Number, Status: reversalStatus(h), Facts: entryKeyFacts(h),
		},
		Notice: journalNotice("entry-done", ep.Done, ep.Refusal),
		Body:   ds.Group(body...),
	}
}

// reversalStatus says in the header that the entry was reversed, or is a
// reversal; an entry that is neither has no tag.
func reversalStatus(h EntryHeader) templ.Component {
	if h.ReversedBy == "" && h.ReversalOf == "" {
		return nil
	}
	return reversalTag(h.ReversedBy != "", h.ReversalOf != "")
}

// journalNotice are a document's messages: what was just done, said as a
// status, and the API's refusal of what was asked; nil for neither.
func journalNotice(id string, done i18n.Key, refusal *Refusal) templ.Component {
	var notes []templ.Component
	if done != "" {
		notes = append(notes, ds.Message{Tone: ds.Success, ID: id, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(done)})
	}
	if refusal != nil {
		notes = append(notes, RefusalMessage(*refusal))
	}
	if notes == nil {
		return nil
	}
	return ds.Group(notes...)
}

// entryKeyFacts are a posted entry's key facts, in the page's header.
func entryKeyFacts(h EntryHeader) ds.Facts {
	var facts []ds.Fact
	if h.Company != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(h.Company)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryPostingDate), Value: ds.Date(h.Posting)},
		ds.Fact{Label: ds.M(i18n.EntryPeriod), Value: ds.M(i18n.PeriodHeading, h.Period, yearText(h.Year))})
	if h.Debits != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryDebits), Value: ds.Amount{Value: h.Debits.Amount, Currency: h.Debits.Currency, Large: true}})
	}
	return ds.Facts{Items: facts}
}

// entryFacts are the rest of a posted entry's summary. Its reference and
// header text are data.
func entryFacts(h EntryHeader) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.PeriodLedger), Value: ds.Raw(h.Ledger)}, {Label: ds.M(i18n.EntryDocType), Value: ds.Code(h.DocType)},
		{Label: ds.M(i18n.EntryDocDate), Value: ds.Date(h.DocDate)}}
	if h.TaxDate != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryTaxDate), Value: ds.Date(*h.TaxDate)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryCurrencies), Value: ds.M(i18n.EntryCurrencyLine, h.Currency, h.Local, h.Group)},
		ds.Fact{Label: ds.M(i18n.EntryRates), Value: ds.M(i18n.EntryRateLine, h.RateLC, h.RateGC)})
	facts = append(facts, textFacts(h.Reference, h.Header)...)
	return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.EntrySource), Value: labelMsg(h.Source)},
		ds.Fact{Label: ds.M(i18n.EntryPostedBy), Value: ds.Principal{Name: h.PostedBy.Text, Agent: h.PostedBy.Agent}},
		ds.Fact{Label: ds.M(i18n.EntryPostedAt), Value: ds.Date(h.PostedAt.UTC())})}
}

// textFacts are an entry's reference and header text, those it has.
func textFacts(reference, header string) []ds.Fact {
	var facts []ds.Fact
	if reference != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryReference), Value: ds.Raw(reference)})
	}
	if header != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EntryHeaderText), Value: ds.Raw(header)})
	}
	return facts
}

// journalLink is a link from an entry's page to what belongs to it.
type journalLink struct {
	path  string
	label i18n.Key
}

// journalLinks are the links that have a path, as a card's list; none
// without any.
func journalLinks(links ...journalLink) []templ.Component {
	var list ds.List
	for _, l := range links {
		if l.path != "" {
			list = append(list, ds.ListItem{Title: ds.M(l.label), Href: l.path, End: ds.Glyph{Name: "chevron-right", Small: true, Flip: true}})
		}
	}
	if list == nil {
		return nil
	}
	return []templ.Component{ds.Card{Body: list}}
}

// journalLines are an entry's lines, posted (with their amounts in the
// company's currency) or parked, in a table that scrolls sideways on its
// own on a phone. Their texts are data.
func journalLines(lines []JournalLine, posted bool) ds.Card {
	cols := journalColumns{{Label: ds.M(i18n.LineNo)}, {Label: ds.M(i18n.EntryLineAccount)}, {Label: ds.M(i18n.EntryLineAmount), Numeric: true}}
	cols = cols.when(posted, ds.Column{Label: ds.M(i18n.EntryLineAmountLC), Numeric: true})
	cols = append(cols, ds.Column{Label: ds.M(i18n.EntryLineCostCenter)}, ds.Column{Label: ds.M(i18n.EntryLineProfitCenter)},
		ds.Column{Label: ds.M(i18n.EntryLineSegment)}, ds.Column{Label: ds.M(i18n.EntryLinePartner)}, ds.Column{Label: ds.M(i18n.EntryLineTaxCode)},
		ds.Column{Label: ds.M(i18n.EntryLineText)})
	t := ds.Table{Caption: ds.M(i18n.EntryLinesTitle), Columns: cols}
	for _, l := range lines {
		cells := journalCells{ds.Raw(strconv.Itoa(int(l.No))), ds.Code(l.Account), ds.Money(l.Amount.Amount, l.Amount.Currency)}
		cells = cells.when(posted, journalAmount(l.AmountLC))
		t.Rows = append(t.Rows, ds.Row{Cells: append(cells, journalCode(l.CostCenter), journalCode(l.ProfitCenter), journalCode(l.Segment),
			journalCode(l.Partner), journalCode(l.TaxCode), ds.OrDash(l.Text))})
	}
	return ds.Card{Title: ds.M(i18n.EntryLinesTitle), Body: ds.LineItems{Table: t}}
}

// journalCode is a code, or that there is none.
func journalCode(code string) templ.Component {
	if code == "" {
		return ds.M(i18n.LineNone)
	}
	return ds.Code(code)
}

// reverseForm reverses a posted entry: a real form posting the CSRF
// token, the entry's ETag as If-Match and the form's own idempotency key,
// with the reversal's posting date and header text. Nothing undoes a
// reversal, so its button is the danger kind.
func reverseForm(f ReverseForm) ds.Form {
	date := ds.Field{Kind: ds.DateField, ID: "reverse-date", Name: FieldPostingDate, Label: ds.M(i18n.EntryReverseDate),
		Help: ds.M(i18n.EntryReverseDateHint), Value: f.Date, Attrs: templ.Attributes{"translate": "no"}}
	if f.DateError != "" {
		date.Error = ds.M(f.DateError)
	}
	text := ds.Field{ID: "reverse-text", Name: FieldHeaderText, Label: ds.M(i18n.EntryHeaderText), Help: ds.M(i18n.EntryHeaderTextHint),
		Value: f.Text, Wide: true, Attrs: templ.Attributes{"translate": "no"}}
	if f.TextError != "" {
		text.Error = ds.M(f.TextError)
	}
	return ds.Form{Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIfMatch, Value: f.ETag}, {Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.EntryReverseTitle), Help: ds.M(i18n.EntryReverseHint), Fields: []ds.Field{date, text}}},
		Actions:  ds.Button{Label: ds.M(i18n.EntryReverseButton), Kind: ds.DangerKind, Submit: true, Attrs: templ.Attributes{"id": "entry-reverse-button"}}}
}
