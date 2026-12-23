package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CapturePath is where a supplier invoice is captured from its document
// (ADR-0052 §7, PO 2026-11-01): the form, posted to the same path, and
// with OperationParam the capture's progress until it names the invoice.
// A path of its own under the invoices would collide with an invoice's
// actions (/invoices/{id}/{verb}).
const CapturePath = InvoicesPath + "/capture"

// OperationParam names the capture's operation on CapturePath.
const OperationParam = "operation"

// CaptureWaitPath is the progress of a capture's operation.
func CaptureWaitPath(operation string) string {
	return CapturePath + "?" + url.Values{OperationParam: {operation}}.Encode()
}

// CaptureForm is the capture form: the company the invoice is addressed to
// and the document, posted as a multipart form with the CSRF token and a
// fresh idempotency key, in that order, the document last, so erp-web
// checks the token before a byte of the document arrives and streams the
// document on to the API as it does.
type CaptureForm struct {
	CSRF         string
	Key          string
	Companies    []Option // nil: the companies could not be listed, so the form cannot be sent
	CompanyError i18n.Key
	FileError    i18n.Key
	Again        bool     // the form was sent and is shown again: its file is chosen again
	Refusal      *Refusal // the API's refusal of the upload or of the capture
	// SentBefore is set when this form's key was sent before: the invoice
	// captured then, or CapturePath when none was.
	SentBefore string
}

// CaptureWait is a capture's operation while it runs, or why it stopped.
type CaptureWait struct {
	Self    string // the wait's own path
	Status  Label
	Running bool
	Shown   string   // while it runs, the digest of the status shown, which the poll sends back
	Error   *Refusal // why the operation failed
	Refusal *Refusal // the API's refusal to read it
}

// captureHeader is the header of the capture's pages, under the invoices.
func captureHeader(title i18n.Key) ds.PageHeader {
	return ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NavInvoices), Href: InvoicesPath}, {Label: ds.M(title)}}, Title: ds.M(title)}
}

// Capture is the capture of a supplier invoice from its document
// (ADR-0052 §7, PO 2026-11-01) on the form template: the company and the
// document, which erp-web streams to the API's own signed upload path and
// captures from. Without the companies there is no form to send, and the
// page says so.
func Capture(s Shell, f CaptureForm) templ.Component {
	return Screen(s, capturePage(f))
}

// capturePage fills the form's page.
func capturePage(f CaptureForm) templ.Component {
	header := captureHeader(i18n.CaptureTitle)
	header.Sub = ds.M(i18n.CaptureLead)
	if f.Companies == nil {
		return ds.DocumentPage{Header: header, Notice: captureNotices(f)}
	}
	return ds.FormPage{Header: header, Notice: captureNotices(f), Form: captureForm(f)}
}

// captureNotices are what the page says first: the API's refusal of the
// upload or the capture, that this form was sent before, with the invoice
// captured then, that the file is to be chosen again, and that the
// companies could not be read.
func captureNotices(f CaptureForm) templ.Component {
	return uploadNotices(uploadNotice{id: "capture", refusal: f.Refusal, sentBefore: f.SentBefore, form: CapturePath, sentLink: i18n.CaptureSentInvoice,
		again: f.Again, noCompanies: f.Companies == nil, refusedTitle: i18n.CaptureRefusedTitle})
}

// uploadNotice is what a capture's page says first (captureNotices,
// salesCaptureNotices): id prefixes the messages' ids; sentBefore is the
// document captured when the form was sent before (form itself when there
// is none to show), sentLink the words of the link to it.
type uploadNotice struct {
	id                     string
	refusal                *Refusal
	sentBefore, form       string
	sentLink, refusedTitle i18n.Key
	again, noCompanies     bool
}

// uploadNotices are the API's refusal, that the form was sent before with
// the document captured then, that the file is to be chosen again, and
// that the companies could not be read.
func uploadNotices(n uploadNotice) templ.Component {
	var notices []templ.Component
	if n.refusal != nil {
		notices = append(notices, RefusalMessage(*n.refusal))
	}
	if n.sentBefore != "" {
		sent := ds.Message{ID: n.id + "-sent", Title: ds.M(i18n.CaptureSentTitle), Body: ds.M(i18n.CaptureSentBody)}
		if n.sentBefore != n.form {
			sent.Items = []ds.Link{{Label: ds.M(n.sentLink), Href: n.sentBefore}}
		}
		notices = append(notices, sent)
	}
	if n.again {
		notices = append(notices, ds.Message{ID: n.id + "-again", Body: ds.M(i18n.UploadChooseAgain)})
	}
	if n.noCompanies {
		notices = append(notices, ds.Message{Tone: ds.Danger, ID: n.id + "-companies", Title: ds.M(n.refusedTitle),
			Body: ds.M(i18n.CaptureNoCompanies)})
	}
	return noticeGroup(notices)
}

// captureForm is the capture's form: the CSRF token and the idempotency
// key first, then the company, the document last (CaptureForm). With
// several companies none is chosen for the person.
func captureForm(f CaptureForm) ds.Form {
	company := ds.Field{Kind: ds.SelectField, ID: "capture-company", Name: FieldCompany, Label: ds.M(i18n.CaptureCompany), Options: options(f.Companies)}
	if len(f.Companies) > 1 {
		company.Options = append([]ds.Option{{Label: ds.M(i18n.CaptureCompanyChoose)}}, company.Options...)
	}
	if f.CompanyError != "" {
		company.Error = ds.M(f.CompanyError)
	}
	file := ds.Field{ID: "upload-file", Name: FieldFile, Label: ds.M(i18n.CaptureFile), Help: ds.M(i18n.CaptureFileHint)}
	if f.FileError != "" {
		file.Error = ds.M(f.FileError)
	}
	return ds.Form{Action: CapturePath, Multipart: true, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Body: ds.Group(company, ds.File(file, "")),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.CaptureSubmit), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.CaptureBack), Kind: ds.Subtle, Href: InvoicesPath})}
}

// CaptureWaitPage is a capture's operation while it runs: its state,
// asked for again every two seconds with htmx, and a link to ask again
// without it; or why it stopped.
func CaptureWaitPage(s Shell, v CaptureWait) templ.Component {
	return Screen(s, captureWaitPage(v))
}

// captureWaitPage fills the progress's page.
func captureWaitPage(v CaptureWait) ds.DocumentPage {
	p := ds.DocumentPage{Header: captureHeader(i18n.CaptureWaitTitle)}
	switch {
	case v.Refusal != nil:
		p.Notice = RefusalMessage(*v.Refusal)
	case v.Running:
		p.Header.Sub = ds.M(i18n.CaptureWaitLead)
		p.Body = ds.Card{Body: ds.Live{Get: capturePoll(v.Self, v.Shown), Every: capturePollSeconds, Status: true, Body: captureStatus(v)},
			Foot: ds.Group(ds.M(i18n.CaptureWaitAuto), ds.Value(" "), ds.Link{Label: ds.M(i18n.CaptureWaitRefresh), Href: v.Self, Inline: true})}
	default:
		p.Body = ds.Card{Body: ds.Live{Status: true, Body: captureStatus(v)},
			Foot: ds.Link{Label: ds.M(i18n.CaptureTitle), Href: CapturePath, Standalone: true}}
	}
	return p
}

// capturePollSeconds is how often the progress is asked for again.
const capturePollSeconds = 2

// CaptureWaitPoll is the capture's state while it runs, as the poll's
// answer: the part again, which keeps asking.
func CaptureWaitPoll(v CaptureWait) templ.Component {
	return ds.Live{Get: capturePoll(v.Self, v.Shown), Every: capturePollSeconds, Body: captureStatus(v)}.Part()
}

// CaptureWaitStatus is the capture's state, and why it stopped, as the
// poll's last answer: the part without another ask.
func CaptureWaitStatus(v CaptureWait) templ.Component {
	return ds.Live{Body: captureStatus(v)}.Part()
}

// captureStatus is the capture's state in words, and why it stopped.
func captureStatus(v CaptureWait) templ.Component {
	state := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CaptureWaitState), Value: ds.Tag{Label: labelMsg(v.Status), Tone: operationTone(v.Status)}}}}
	if v.Error == nil {
		return state
	}
	return ds.Group(state, RefusalMessage(*v.Error))
}

// operationTone is the tone of an operation's state; the word says it.
func operationTone(l Label) string {
	switch l.Key {
	case i18n.OperationSucceeded:
		return ds.Success
	case i18n.OperationQueued, i18n.OperationRunning:
		return ds.Info
	case i18n.OperationFailed:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// capturePoll is the address the progress is asked for again at: the
// wait's own, for its status alone, with the digest of the status shown.
func capturePoll(self, shown string) string {
	u, _ := url.Parse(self) // CaptureWaitPath's, which parses
	q := u.Query()
	q.Set("part", "status")
	q.Set(ShownParam, shown)
	u.RawQuery = q.Encode()
	return u.String()
}
