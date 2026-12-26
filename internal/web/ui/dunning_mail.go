package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A dunning run's letters and e-mails (lane scrdun; V071, ADR-0065 As
// built V071, ADR-0085): a notice written out as the letter its customer
// is sent, the run's notices as e-mails with their status, and what
// sending the run queued. The letter's text is the company's or the
// product's, written by the API with the notice's values: the views show
// it as it is, data, and add, net and round nothing. The addresses the
// letters go to are in dunning_recipients.go.

// DunningSend is the verb of the route that e-mails a confirmed run's
// notices.
const DunningSend = "send"

// DunningLetterPath is a notice's letter, under its run.
func DunningLetterPath(run, notice string) string {
	return DunningRunPath(run) + "/notices/" + notice + "/letter"
}

// DunningEmailsPath is a run's e-mails.
func DunningEmailsPath(run string) string { return DunningRunPath(run) + "/emails" }

// DunningEmailsFor is a run's e-mails with the query, "" values left out.
func DunningEmailsFor(run string, q url.Values) string { return listPath(DunningEmailsPath(run), q) }

// DunningLetter is a notice written out as its letter (getDunningLetter):
// the customer's number, the notice's level, the language the text is in
// and where it came from, its subject and its plain-text body.
type DunningLetter struct {
	Run      string // the run's page
	Customer string
	Level    int32
	Language string
	Source   Label
	Subject  string
	Body     string
}

// DunningLetterPage is the letter on the document template: its facts in
// the header, a note that reading it sends nothing, and its subject and
// text as the API wrote them, with their line breaks.
func DunningLetterPage(s Shell, l DunningLetter) templ.Component {
	return Screen(s, dunningLetterDocument(l))
}

// dunningLetterDocument fills the document.
func dunningLetterDocument(l DunningLetter) ds.DocumentPage {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDunning), Href: DunningPath}, {Label: ds.M(i18n.CollectionRunTitle), Href: l.Run},
			{Label: ds.M(i18n.DunMailLetterTitle)}},
		Title: ds.M(i18n.DunMailLetterTitle), Code: l.Customer, Sub: ds.M(i18n.DunMailLetterLead),
		Facts: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.CollectionCustomer), Value: code(l.Customer)},
			{Label: ds.M(i18n.CollectionLevel), Value: number(l.Level)},
			{Label: ds.M(i18n.DunMailLanguage), Value: code(l.Language)},
			{Label: ds.M(i18n.DunMailSource), Value: labelTag(l.Source, ds.Neutral)},
		}},
	}
	text := ds.Card{Title: ds.M(i18n.DunMailLetterText), Body: ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.DunMailSubject), Value: ds.Data(l.Subject)},
		{Label: ds.M(i18n.DunMailBody), Value: ds.Data(l.Body)},
	}}}
	return ds.DocumentPage{Header: header, Body: text}
}

// DunningSent is what sending a run did, as sendDunningRun answers it:
// the e-mails it queued and queued again, and the run's notices counted
// by e-mail status after it.
type DunningSent struct {
	Queued, Requeued, Pending, Sent, Failed, Withdrawn, NoAddress int32
}

// dunningSentMessage says what the send did, each count the API's, with
// the way to the run's e-mails.
func dunningSentMessage(sent DunningSent, emails string) ds.Message {
	fact := func(k i18n.Key, n int32) ds.Fact { return ds.Fact{Label: ds.M(k), Value: number(n)} }
	return ds.Message{Tone: ds.Success, ID: "run-sent", Title: ds.M(i18n.DunMailSentTitle), Body: ds.Group(
		ds.Facts{Rows: true, Items: []ds.Fact{fact(i18n.DunMailSentQueued, sent.Queued), fact(i18n.DunMailSentRequeued, sent.Requeued),
			fact(i18n.DunMailStatusPending, sent.Pending), fact(i18n.DunMailStatusSent, sent.Sent), fact(i18n.DunMailStatusFailed, sent.Failed),
			fact(i18n.DunMailStatusWithdrawn, sent.Withdrawn), fact(i18n.DunMailStatusNoAddress, sent.NoAddress)}},
		ds.Link{Label: ds.M(i18n.DunMailEmailsLink), Href: emails, Standalone: true})}
}

// dunningSendForm is the send of a confirmed run's notices: the page's
// primary action, a fold whose text says what is sent to whom before its
// button sends it, at the run's ETag with the form's own key.
func dunningSendForm(a DunningAction) ds.ActionForm {
	return ds.ActionForm{ID: "run-send", Action: a.Action, CSRF: a.CSRF, Title: ds.M(i18n.DunMailSendTitle), Hidden: sentHidden(a.ETag, a.Key),
		Body:   ds.Note{Body: ds.M(i18n.DunMailSendHint)},
		Submit: ds.Button{Label: ds.M(i18n.DunMailSendButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "run-send-button"}}}
}

// DunningEmailRow is a notice of a run as an e-mail (listDunningEmails):
// its customer, level and status, the address and language it was queued
// with, its attempts, when it is tried next or was sent, the code of its
// last failure, the way to its letter and, for a notice without an
// address, to the form that adds one (for a person who may).
type DunningEmailRow struct {
	Customer  string
	Level     int32
	Status    Label
	Recipient string
	Language  string
	Attempts  int32
	Next      *time.Time
	SentAt    *time.Time
	LastError string
	Letter    string
	Add       string
}

// DunningEmailList is a run's e-mails: the run's header, the statuses as
// tabs, a page of notices with the next page's path, and why there are
// none.
type DunningEmailList struct {
	Header     DunningRunHeader
	Run        string // the run's page
	Tabs       []StatusTab
	Recipients string // the addresses' list
	Refusal    *Refusal
	Rows       []DunningEmailRow
	More       string
}

// DunningEmails is a run's notices as e-mails on the list template, by
// customer number as the API orders them.
func DunningEmails(s Shell, l DunningEmailList) templ.Component {
	return Screen(s, dunningEmailsPage(l))
}

// dunningEmailsPage fills the list.
func dunningEmailsPage(l DunningEmailList) ds.ListPage {
	h := l.Header
	p := ds.ListPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDunning), Href: DunningPath}, {Label: ds.M(i18n.CollectionRunTitle), Href: l.Run},
				{Label: ds.M(i18n.DunMailEmailsTitle)}},
			Title: ds.M(i18n.DunMailEmailsTitle), Code: h.Company, Sub: ds.M(i18n.DunMailEmailsLead), Status: labelTag(h.Status, dunningTone(h.Status)),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CollectionCompany), Value: named(h.Company, h.CompanyName)},
				{Label: ds.M(i18n.CollectionKeyDate), Value: ds.Date(h.KeyDate)}, {Label: ds.M(i18n.CollectionNotices), Value: number(h.Notices)}}},
			Tabs: statusTabs(i18n.CollectionStatusNav, l.Tabs)},
		Toolbar: ds.Toolbar{End: ds.Link{Label: ds.M(i18n.DunMailRecipientsTitle), Href: l.Recipients, Standalone: true}},
	}
	if l.Refusal != nil {
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	p.Table = dunningEmailsTable(l)
	return p
}

// dunningEmailTone is the tone of an e-mail's status; the word says it.
func dunningEmailTone(l Label) string {
	switch l.Key {
	case i18n.DunMailStatusSent:
		return ds.Success
	case i18n.DunMailStatusFailed:
		return ds.Danger
	case i18n.DunMailStatusNoAddress:
		return ds.Warning
	case i18n.DunMailStatusPending:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// dunningEmailsTable is a page of the run's notices as e-mails. An
// address is the customer's, data; a failure is the API's code.
func dunningEmailsTable(l DunningEmailList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DunMailEmailsTitle),
		Columns: columns([]i18n.Key{i18n.CollectionCustomer, i18n.CollectionLevel, i18n.CollectionStatus, i18n.DunMailAddress, i18n.DunMailLanguage,
			i18n.DunMailAttempts, i18n.DunMailNextAttempt, i18n.DunMailSentAt, i18n.DunMailLastError, i18n.DunMailLetterTitle},
			i18n.CollectionLevel, i18n.DunMailAttempts),
		Empty:      ds.Empty{Icon: "mail", Title: ds.M(i18n.DunMailEmailsEmpty), Body: ds.M(i18n.DunMailEmailsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		links := ds.Actions{{Label: ds.M(i18n.DunMailLetterLink), Href: r.Letter}}
		if r.Add != "" {
			links = append(links, ds.Link{Label: ds.M(i18n.DunMailRecipientsNew), Href: r.Add})
		}
		address := templ.Component(none)
		if r.Recipient != "" {
			address = ds.Data(r.Recipient)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(r.Customer), number(r.Level), labelTag(r.Status, dunningEmailTone(r.Status)),
			address, code(r.Language), number(r.Attempts), optionalDateTime(r.Next), optionalDateTime(r.SentAt), code(r.LastError), links}})
	}
	return t
}
