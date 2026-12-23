package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The e-invoices area (ADR-0061; lane scrpay): the documents received
// from the tenant's accredited provider, newest first, by status and
// company, with the fetch that asks the provider now; a received
// document's page with its download, and for a held one its retry, its
// link to an invoice entered by hand and its dismissal; the outgoing
// e-invoices and their tax data documents (einvoices_outgoing.go); and the
// transmission deadlines' worklist. Every fact is the API's.

// The area's addresses, the verbs on a received document, and the
// fields of its forms.
const (
	EInvoicesPath        = "/e-invoices"
	EInvoiceFetch        = "fetch"
	EInvoiceRetry        = "retry"
	EInvoiceLink         = "link"
	EInvoiceDismiss      = "dismiss"
	EInvoiceContent      = "content"
	FieldEInvConnector   = "connector"
	FieldEInvInvoice     = "invoice"
	einvoicesFilter      = "einvoices-company"
	einvoiceFetchID      = "einvoices-fetch"
	einvoiceRetryID      = "einvoice-retry"
	einvoiceLinkID       = "einvoice-link"
	einvoiceDismissID    = "einvoice-dismiss"
	einvoiceDownloadIcon = "arrow-download"
)

// EInvoicePath is a received document's page.
func EInvoicePath(id string) string { return EInvoicesPath + "/" + id }

// EInvoicesFor is the received list's address with its query.
func EInvoicesFor(q url.Values) string { return listPath(EInvoicesPath, q) }

// EInvoiceArea are the area's other pages the person may open, as the
// header's ways: the outgoing e-invoices and the deadlines.
type EInvoiceArea struct {
	Outgoing, Deadlines string
}

// ways are the area's other pages as the header's default buttons.
func (a EInvoiceArea) ways() templ.Component {
	var out []templ.Component
	if a.Outgoing != "" {
		out = append(out, ds.Button{Label: ds.M(i18n.EInvOutgoingLink), Href: a.Outgoing})
	}
	if a.Deadlines != "" {
		out = append(out, ds.Button{Label: ds.M(i18n.EInvDeadlinesLink), Href: a.Deadlines})
	}
	if len(out) == 0 {
		return nil
	}
	return ds.Group(out...)
}

// EInvoiceList is the received documents' list: its status tabs, the
// company filter, a page of documents, the fetch for a person who may
// manage them, what was just done, and a filter that is not valid or the
// API's refusal.
type EInvoiceList struct {
	Area      EInvoiceArea
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []EInvoiceRow
	More      string
	Fetch     *EInvoiceFetchForm
	Done      i18n.Key
	DoneJob   string // the fetch's job's page, where the person may open it
	Invalid   bool
	Refusal   *Refusal
}

// EInvoiceFetchForm asks the provider of a connector for its documents
// now: the connectors to choose from, what is wrong with the choice, the
// API's refusal, or why there is nothing to choose.
type EInvoiceFetchForm struct {
	CSRF, Key  string
	Connectors []Option
	Error      i18n.Key
	Why        i18n.Key
	Refusal    *Refusal
}

// EInvoiceRow is one received document in the list.
type EInvoiceRow struct {
	Path, Number, Company, Connector, Message string
	Status                                    Label
	Received                                  time.Time
	Issued                                    *time.Time
	Gross                                     *Money
	Supplier                                  string
	Problem                                   Label
}

// EInvoices is the received list on the list template.
func EInvoices(s Shell, l EInvoiceList) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.EInvTitle), Sub: ds.M(i18n.EInvLead), Tabs: statusTabs(i18n.EInvTabs, l.Tabs), Actions: l.Area.ways()}
	var notices []templ.Component
	if l.Done != "" {
		m := ds.Message{Tone: ds.Success, ID: "einvoices-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(l.Done)}
		if l.DoneJob != "" {
			m.Items = []ds.Link{{Label: ds.M(i18n.EInvFetchJob), Href: l.DoneJob}}
		}
		notices = append(notices, m)
	}
	if l.Fetch != nil {
		notices = append(notices, ds.Card{Body: einvoiceFetchForm(*l.Fetch)})
	}
	p := ds.ListPage{Header: header, Filters: companyFilter(EInvoicesPath, einvoicesFilter, l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.EInvRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = einvoicesTable(l)
	}
	p.Notice = ds.Group(notices...)
	return Screen(s, p)
}

// einvoicesTable is a page of received documents, the newest first.
func einvoicesTable(l EInvoiceList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.EInvTitle),
		Columns: columns([]i18n.Key{i18n.EInvReceived, i18n.EInvStatus, i18n.InvoiceCompany, i18n.EInvNumber, i18n.EInvIssued, i18n.EInvGross,
			i18n.EInvSupplier, i18n.EInvProblem, i18n.EInvConnector}, i18n.EInvGross),
		Empty: ds.Empty{Icon: "mail-inbox", Title: ds.M(i18n.EInvEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		var issued, gross templ.Component = ds.M(i18n.LineNone), ds.M(i18n.LineNone)
		if r.Issued != nil {
			issued = ds.Date(*r.Issued)
		}
		if r.Gross != nil {
			gross = money(*r.Gross)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Received.UTC()), einvStatus(r.Status), party(r.Company),
			codeOrNone(r.Number), issued, gross, ds.Data(r.Supplier), labelOrNone(r.Problem), ds.Data(r.Connector)}})
	}
	return t
}

// labelOrNone is an open enumeration's value, or the word for none.
func labelOrNone(l Label) templ.Component {
	if l.Key == "" && l.Raw == "" {
		return ds.M(i18n.LineNone)
	}
	return labelMsg(l)
}

// einvTones are the tones of the statuses the catalog names: a held one
// waits for a person.
var einvTones = map[string]string{"received": ds.Info, "entered": ds.Success, "held": ds.Warning, "refused": ds.Danger, "dismissed": ds.Neutral}

// einvStatus is a received document's status in its words.
func einvStatus(l Label) ds.Tag { return labelTag(l, einvTones[l.Raw]) }

// einvoiceFetchForm is the fetch: the connector chosen and the one
// button, or why there is none to choose.
func einvoiceFetchForm(f EInvoiceFetchForm) templ.Component {
	if f.Why != "" {
		return ds.Note{Body: ds.M(f.Why)}
	}
	form := ds.ActionForm{ID: einvoiceFetchID, Action: EInvoicesPath + "/" + EInvoiceFetch, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Title: ds.M(i18n.EInvFetchTitle), Help: ds.M(i18n.EInvFetchHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.SelectField, ID: einvoiceFetchID + "-connector", Name: FieldEInvConnector,
			Label: ds.M(i18n.EInvConnector), Options: options(f.Connectors)}, f.Error)},
		Submit: ds.Button{Label: ds.M(i18n.EInvFetchButton), Attrs: templ.Attributes{"id": einvoiceFetchID + "-button"}}}
	if f.Refusal != nil {
		return ds.Group(RefusalMessage(*f.Refusal), form)
	}
	return form
}

// EInvoiceDoc is a received document's page: its facts as the API gives
// them, the download for a person who may read it, what was just done,
// the API's refusal, and a held document's retry, link and dismissal.
type EInvoiceDoc struct {
	Area                                      EInvoiceArea
	Title, Company, Connector, Message        string
	Receiver, SHA256, Changed, Specification  string
	Number, Kind, Supplier, SupplierPath      string
	Invoice, InvoicePath, InvoiceStatus       string
	Reference, Resolution, Dismissal, Problem string
	ProblemCode                               Label
	Status                                    Label
	Size                                      int64
	Received                                  time.Time
	Acknowledged, Processed, Entered          *time.Time
	ChangedAt, Resolved                       *time.Time
	Issued                                    *time.Time
	Gross                                     *Money
	Download                                  string
	Done                                      i18n.Key
	Refusal                                   *Refusal
	Retry                                     *EInvoiceRetryForm
	Link                                      *EInvoiceLinkForm
	Dismiss                                   *ReasonForm
}

// EInvoiceRetryForm enters a held document again: a button at its
// version with its own key.
type EInvoiceRetryForm struct {
	Action, CSRF, ETag, Key string
}

// EInvoiceLinkForm links a held document to the invoice a person
// entered by hand: the invoice's number typed and what is wrong with it;
// Company is the document's company ("" for none), among whose invoices
// the number is looked up.
type EInvoiceLinkForm struct {
	Action, CSRF, ETag, Key, Invoice, Company string
	InvoiceError                              i18n.Key
}

// EInvoice is a received document's page on the document template.
func EInvoice(s Shell, d EInvoiceDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "einvoice-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	if d.Problem != "" || d.ProblemCode.Raw != "" {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "einvoice-problem", Title: labelMsg(d.ProblemCode), Body: ds.Raw(d.Problem)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.EInvDocument), Body: ds.Facts{Items: einvoiceDocFacts(d)}},
		ds.Card{Title: ds.M(i18n.EInvReceipt), Body: ds.Facts{Items: einvoiceReceiptFacts(d)}}}
	body = append(body, einvoiceActions(d)...)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.EInvTitle), Href: EInvoicesPath}, {Label: ds.Raw(d.Title)}},
		Title: ds.M(i18n.EInvDocTitle), Code: d.Title, Status: einvStatus(d.Status)}
	if d.Download != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.EInvDownload), Href: d.Download, Icon: einvoiceDownloadIcon, Attrs: templ.Attributes{"download": ""}}
	}
	return Screen(s, ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Group(body...)})
}

// einvoiceDocFacts are what the document says and what became of it.
func einvoiceDocFacts(d EInvoiceDoc) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(d.Company)}, {Label: ds.M(i18n.EInvNumber), Value: codeOrNone(d.Number)},
		{Label: ds.M(i18n.EInvKind), Value: codeOrNone(d.Kind)}, {Label: ds.M(i18n.EInvIssued), Value: dateOrNone(d.Issued)}}
	if d.Gross != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvGross), Value: money(*d.Gross)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvSpecification), Value: codeOrNone(d.Specification)},
		ds.Fact{Label: ds.M(i18n.EInvSupplier), Value: dataLinkOrNone(d.Supplier, d.SupplierPath)},
		ds.Fact{Label: ds.M(i18n.EInvInvoice), Value: codeLinkOrNone(d.Invoice, d.InvoicePath)})
	if d.Reference != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.NewInvReference), Value: ds.Data(d.Reference)})
	}
	if d.Resolution != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvResolution), Value: ds.Code(d.Resolution)},
			ds.Fact{Label: ds.M(i18n.EInvResolved), Value: dateOrNone(d.Resolved)})
	}
	if d.Dismissal != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvDismissReason), Value: ds.Data(d.Dismissal)})
	}
	return facts
}

// einvoiceReceiptFacts are how and when the document was received and
// what its bytes are.
func einvoiceReceiptFacts(d EInvoiceDoc) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.EInvConnector), Value: ds.Data(d.Connector)}, {Label: ds.M(i18n.EInvMessage), Value: ds.Code(d.Message)},
		{Label: ds.M(i18n.EInvReceiver), Value: codeOrNone(d.Receiver)}, {Label: ds.M(i18n.EInvReceived), Value: ds.Date(d.Received.UTC())},
		{Label: ds.M(i18n.EInvAcknowledged), Value: dateOrNone(d.Acknowledged)}, {Label: ds.M(i18n.EInvProcessed), Value: dateOrNone(d.Processed)},
		{Label: ds.M(i18n.EInvEnteredAt), Value: dateOrNone(d.Entered)},
		{Label: ds.M(i18n.EInvSize), Value: ds.Raw(strconv.FormatInt(d.Size, 10))}, {Label: ds.M(i18n.EInvHash), Value: ds.Code(d.SHA256)}}
	if d.Changed != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvChanged), Value: ds.Code(d.Changed)}, ds.Fact{Label: ds.M(i18n.EInvChangedAt), Value: dateOrNone(d.ChangedAt)})
	}
	return facts
}

// dateOrNone is a day, or the word for none.
func dateOrNone(t *time.Time) templ.Component {
	if t == nil {
		return ds.M(i18n.LineNone)
	}
	return ds.Date(t.UTC())
}

// dataLinkOrNone is another party's text linked to its page where the
// person may open it, the text alone, or the word for none.
func dataLinkOrNone(text, path string) templ.Component {
	switch {
	case text == "":
		return ds.M(i18n.LineNone)
	case path == "":
		return ds.Data(text)
	}
	return ds.DataLink{Text: text, Href: path}
}

// einvoiceActions are a held document's ways out: entered again, linked
// to the invoice entered by hand, or dismissed.
func einvoiceActions(d EInvoiceDoc) []templ.Component {
	var out []templ.Component
	if f := d.Retry; f != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: einvoiceRetryID, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
			Title: ds.M(i18n.EInvRetryTitle), Help: ds.M(i18n.EInvRetryHint),
			Submit: ds.Button{Label: ds.M(i18n.EInvRetryButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": einvoiceRetryID + "-button"}}}})
	}
	if f := d.Link; f != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: einvoiceLinkID, Action: f.Action, CSRF: f.CSRF, Hidden: linkHidden(f),
			Title: ds.M(i18n.EInvLinkTitle), Help: ds.M(i18n.EInvLinkHint),
			Fields: []ds.Field{msgError(ds.Field{ID: einvoiceLinkID + "-invoice", Name: FieldEInvInvoice, Label: ds.M(i18n.EInvLinkInvoice),
				Help: ds.M(i18n.EInvLinkInvoiceHint), Value: f.Invoice, Required: true, Code: true}, f.InvoiceError)},
			Submit: ds.Button{Label: ds.M(i18n.EInvLinkButton), Attrs: templ.Attributes{"id": einvoiceLinkID + "-button"}}}})
	}
	if c := d.Dismiss; c != nil {
		out = append(out, ds.Card{Body: dangerFieldForm(einvoiceDismissID, c.Action, c.CSRF, sentHidden(c.ETag, c.Key), i18n.EInvDismissHint,
			i18n.EInvDismissButton, msgError(ds.Field{Kind: ds.TextAreaField, ID: einvoiceDismissID + "-reason", Name: FieldComment,
				Label: ds.M(i18n.EInvDismissReason), Value: c.Reason, Required: true}, c.ReasonError))})
	}
	return out
}

// linkHidden are the link's version and key, and the document's company
// when it has one.
func linkHidden(f *EInvoiceLinkForm) []ds.Hidden {
	out := sentHidden(f.ETag, f.Key)
	if f.Company != "" {
		out = append(out, ds.Hidden{Name: FieldCompany, Value: f.Company})
	}
	return out
}
