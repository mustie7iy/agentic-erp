package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The outgoing side of the e-invoices area (ADR-0061 As built E2-E4;
// lane scrpay): the e-invoices rendered from posted customer documents,
// newest first, by their tax data document's status (TDD_FAILED: those
// to send again); an outgoing e-invoice's page with its transmission and
// the requests on its tax data document (send again, withdraw); and the
// worklist of a UAE company's documents not yet transmitted by their
// deadline. Rendering and sending stay on the customer document's page.

// The pages' addresses, the verbs on a tax data document and the
// worklist's fields.
const (
	OutgoingEInvoicesPath = "/outgoing-e-invoices"
	EInvoiceDeadlinesPath = "/e-invoice-deadlines"
	TaxDataRetry          = "retry-tax-data"
	TaxDataWithdraw       = "withdraw-tax-data"
	FieldTaxData          = "tax_data_status"
	FieldIssuedFrom       = "issued_from"
	outgoingFilter        = "outgoing-company"
	deadlinesFilter       = "deadlines"
)

// OutgoingEInvoicePath is an outgoing e-invoice's page.
func OutgoingEInvoicePath(id string) string { return OutgoingEInvoicesPath + "/" + id }

// OutgoingEInvoicesFor is the outgoing list's address with its query;
// EInvoiceDeadlinesFor the worklist's.
func OutgoingEInvoicesFor(q url.Values) string { return listPath(OutgoingEInvoicesPath, q) }

func EInvoiceDeadlinesFor(q url.Values) string { return listPath(EInvoiceDeadlinesPath, q) }

// OutgoingList is the outgoing e-invoices' list: tabs by the tax data
// document's status, the company filter, a page of e-invoices, the
// area's other pages, and a filter that is not valid or the API's
// refusal.
type OutgoingList struct {
	Area      EInvoiceArea
	Received  string // the received list, for a person who may read it
	Tabs      []StatusTab
	TaxData   string
	Companies []Option
	Rows      []OutgoingRow
	More      string
	Invalid   bool
	Refusal   *Refusal
}

// OutgoingRow is one outgoing e-invoice in the list.
type OutgoingRow struct {
	Path, Document, Company, TypeCode string
	Customer                          PartyName
	Issued                            time.Time
	Status, Transmission, TaxData     Label
	Gross                             Money
}

// OutgoingEInvoices is the outgoing list on the list template.
func OutgoingEInvoices(s Shell, l OutgoingList) templ.Component {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.EInvOutgoingTitle)}}
	if l.Received != "" {
		crumbs = ds.Breadcrumb{{Label: ds.M(i18n.EInvTitle), Href: l.Received}, {Label: ds.M(i18n.EInvOutgoingTitle)}}
	}
	header := ds.PageHeader{Breadcrumb: crumbs, Title: ds.M(i18n.EInvOutgoingTitle), Sub: ds.M(i18n.EInvOutgoingLead),
		Tabs: statusTabs(i18n.EInvOutgoingTabs, l.Tabs), Actions: EInvoiceArea{Deadlines: l.Area.Deadlines}.ways()}
	p := ds.ListPage{Header: header, Filters: companyFilter(OutgoingEInvoicesPath, outgoingFilter, l.Companies, []ds.Hidden{{Name: FieldTaxData, Value: l.TaxData}})}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.EInvOutgoingRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		t := ds.Table{Caption: ds.M(i18n.EInvOutgoingTitle),
			Columns: columns([]i18n.Key{i18n.EInvOutDocument, i18n.EInvIssued, i18n.InvoiceCompany, i18n.EInvOutCustomer, i18n.EInvOutType, i18n.EInvGross,
				i18n.EInvStatus, i18n.EInvOutTransmission, i18n.EInvOutTaxData}, i18n.EInvGross),
			Empty: ds.Empty{Icon: "send", Title: ds.M(i18n.EInvOutgoingEmpty)}, Pagination: ds.Pagination{Next: l.More}}
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Document), ds.Date(r.Issued), party(r.Company),
				partyCell(r.Customer), ds.Code(r.TypeCode), money(r.Gross), outStatus(r.Status), labelOrNone(r.Transmission), labelOrNone(r.TaxData)}})
		}
		p.Table = t
	}
	return Screen(s, p)
}

// outTones are the tones of an outgoing e-invoice's statuses.
var outTones = map[string]string{"valid": ds.Success, "invalid": ds.Danger}

// outStatus is an outgoing e-invoice's status in its words.
func outStatus(l Label) ds.Tag { return labelTag(l, outTones[l.Raw]) }

// OutgoingDoc is an outgoing e-invoice's page: its facts and the
// problems of its last render, its transmission, the customer document's
// page where the person may open it, what was just done, the API's
// refusal, and the requests on its tax data document.
type OutgoingDoc struct {
	Document, DocumentPath, Company, TypeCode, Kind string
	Specification, Transaction, Reference           string
	Customer                                        PartyName
	Status                                          Label
	Issued, Rendered                                time.Time
	Net, Tax, Gross                                 Money
	Problems                                        []string
	Transmission                                    *OutgoingTransmission
	Done                                            i18n.Key
	Job                                             string // the request's job, where the person may open it
	Refusal                                         *Refusal
	Retry, Withdraw                                 *EInvoiceRetryForm
}

// OutgoingTransmission is the e-invoice's submission as the API gives
// it.
type OutgoingTransmission struct {
	Connector, BusinessType, Tracking, Problem string
	Status, Delivery, TaxData, Request         Label
	Awaited                                    string
	Attempts                                   int32
	Submitted, Completed, TaxDataAt            *time.Time
}

// OutgoingEInvoice is an outgoing e-invoice's page on the document
// template.
func OutgoingEInvoice(s Shell, d OutgoingDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		m := ds.Message{Tone: ds.Success, ID: "outgoing-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)}
		if d.Job != "" {
			m.Items = []ds.Link{{Label: ds.M(i18n.EInvFetchJob), Href: d.Job}}
		}
		notices = append(notices, m)
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	if len(d.Problems) > 0 {
		m := ds.Message{Tone: ds.Danger, ID: "outgoing-problems", Title: ds.M(i18n.EInvOutProblems)}
		for _, pr := range d.Problems {
			m.Items = append(m.Items, ds.Link{Label: ds.Raw(pr)})
		}
		notices = append(notices, m)
	}
	facts := []ds.Fact{{Label: ds.M(i18n.EInvOutDocument), Value: codeLinkOrNone(d.Document, d.DocumentPath)},
		{Label: ds.M(i18n.InvoiceCompany), Value: party(d.Company)}, {Label: ds.M(i18n.EInvOutCustomer), Value: partyCell(d.Customer)},
		{Label: ds.M(i18n.EInvOutType), Value: ds.Code(d.TypeCode)}, {Label: ds.M(i18n.EInvKind), Value: ds.Code(d.Kind)},
		{Label: ds.M(i18n.EInvOutTransactionType), Value: ds.Code(d.Transaction)}, {Label: ds.M(i18n.EInvOutReference), Value: codeOrNone(d.Reference)},
		{Label: ds.M(i18n.ExpNet), Value: money(d.Net)}, {Label: ds.M(i18n.ExpTax), Value: money(d.Tax)},
		{Label: ds.M(i18n.EInvSpecification), Value: ds.Code(d.Specification)}, {Label: ds.M(i18n.EInvOutRendered), Value: ds.Date(d.Rendered.UTC())}}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.EInvDocument), Body: ds.Facts{Items: facts}}}
	if tr := d.Transmission; tr != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.EInvOutTransmission), Body: ds.Facts{Items: transmissionFacts(*tr)}})
	} else {
		body = append(body, ds.Note{Body: ds.M(i18n.EInvOutNotSent)})
	}
	if f := d.Retry; f != nil {
		body = append(body, ds.Card{Body: ds.ActionForm{ID: "outgoing-retry", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
			Title: ds.M(i18n.EInvTaxRetryTitle), Help: ds.M(i18n.EInvTaxRetryHint),
			Submit: ds.Button{Label: ds.M(i18n.EInvTaxRetryButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "outgoing-retry-button"}}}})
	}
	if f := d.Withdraw; f != nil {
		body = append(body, ds.Card{Body: ds.ActionForm{ID: "outgoing-withdraw", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
			Title: ds.M(i18n.EInvTaxWithdrawTitle), Help: ds.M(i18n.EInvTaxWithdrawHint),
			Submit: ds.Button{Label: ds.M(i18n.EInvTaxWithdrawButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "outgoing-withdraw-button"}}}})
	}
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.EInvOutgoingTitle), Href: OutgoingEInvoicesPath}, {Label: ds.Raw(d.Document)}},
			Title: ds.M(i18n.EInvOutDocTitle), Code: d.Document, Status: outStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.EInvGross), Value: ds.Amount{Value: d.Gross.Amount, Currency: d.Gross.Currency, Large: true}},
				{Label: ds.M(i18n.EInvIssued), Value: ds.Date(d.Issued)}}}},
		Notice: ds.Group(notices...), Body: ds.Group(body...)})
}

// transmissionFacts are the submission's facts as the API gives them.
func transmissionFacts(tr OutgoingTransmission) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.EInvConnector), Value: ds.Data(tr.Connector)}, {Label: ds.M(i18n.EInvOutBusinessType), Value: ds.Code(tr.BusinessType)},
		{Label: ds.M(i18n.EInvStatus), Value: labelOrNone(tr.Status)}, {Label: ds.M(i18n.EInvOutAttempts), Value: ds.Raw(strconv.Itoa(int(tr.Attempts)))},
		{Label: ds.M(i18n.EInvOutTracking), Value: codeOrNone(tr.Tracking)}, {Label: ds.M(i18n.EInvOutSubmitted), Value: dateOrNone(tr.Submitted)},
		{Label: ds.M(i18n.EInvOutCompleted), Value: dateOrNone(tr.Completed)}, {Label: ds.M(i18n.EInvOutDelivery), Value: labelOrNone(tr.Delivery)},
		{Label: ds.M(i18n.EInvOutTaxData), Value: labelOrNone(tr.TaxData)}, {Label: ds.M(i18n.EInvOutTaxDataAt), Value: dateOrNone(tr.TaxDataAt)},
		{Label: ds.M(i18n.EInvOutTaxRequest), Value: labelOrNone(tr.Request)}}
	if tr.Awaited != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvOutTaxAwaited), Value: ds.Code(tr.Awaited)})
	}
	if tr.Problem != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.EInvProblem), Value: ds.Data(tr.Problem)})
	}
	return facts
}

// DeadlineList is the transmission deadlines' worklist: the UAE company
// and the dates it is judged on, the API's totals, a page of documents,
// and what is wrong with the filter or the API's refusal.
type DeadlineList struct {
	Area                   EInvoiceArea
	Received               string
	Companies              []Option
	KeyDate, IssuedFrom    string
	DateError              i18n.Key
	Chosen                 bool
	Count, Overdue         int32
	Rows                   []DeadlineRow
	More                   string
	Refusal                *Refusal
	CompanyNeeded, Invalid bool
}

// DeadlineRow is one customer document not yet transmitted.
type DeadlineRow struct {
	Document, DocumentPath, Kind string
	Customer                     PartyName
	Issued, Deadline             time.Time
	Overdue                      bool
	DaysLeft                     int32
	Gross                        Money
	EInvoicePath                 string // the e-invoice's page; "" when none is rendered
	EInvoiceStatus, Transmission Label
}

// EInvoiceDeadlines is the worklist on the list template.
func EInvoiceDeadlines(s Shell, l DeadlineList) templ.Component {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.EInvDeadlinesTitle)}}
	if l.Received != "" {
		crumbs = ds.Breadcrumb{{Label: ds.M(i18n.EInvTitle), Href: l.Received}, {Label: ds.M(i18n.EInvDeadlinesTitle)}}
	}
	header := ds.PageHeader{Breadcrumb: crumbs, Title: ds.M(i18n.EInvDeadlinesTitle), Sub: ds.M(i18n.EInvDeadlinesLead),
		Actions: EInvoiceArea{Outgoing: l.Area.Outgoing}.ways()}
	filters := ds.FilterBar{Action: EInvoiceDeadlinesPath, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: deadlinesFilter + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(l.Companies)...)},
		msgError(ds.Field{Kind: ds.DateField, ID: deadlinesFilter + "-key", Name: FieldKeyDate, Label: ds.M(i18n.EInvKeyDate), Value: l.KeyDate}, l.DateError),
		{Kind: ds.DateField, ID: deadlinesFilter + "-from", Name: FieldIssuedFrom, Label: ds.M(i18n.EInvIssuedFrom), Help: ds.M(i18n.EInvIssuedFromHint),
			Value: l.IssuedFrom, Optional: true}}}
	p := ds.ListPage{Header: header, Filters: filters}
	switch {
	case l.CompanyNeeded:
		p.Notice = ds.Note{Body: ds.M(i18n.EInvDeadlinesChoose)}
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.EInvDeadlinesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Notice = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.EInvDeadlinesCount), Value: ds.Raw(strconv.Itoa(int(l.Count)))},
			{Label: ds.M(i18n.EInvDeadlinesOverdue), Value: ds.Raw(strconv.Itoa(int(l.Overdue)))}}}
		p.Table = deadlinesTable(l)
	}
	return Screen(s, p)
}

// deadlinesTable is a page of the worklist, in the API's order: by
// deadline, the overdue first.
func deadlinesTable(l DeadlineList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.EInvDeadlinesTitle),
		Columns: columns([]i18n.Key{i18n.EInvOutDocument, i18n.EInvKind, i18n.EInvOutCustomer, i18n.EInvIssued, i18n.EInvDeadline, i18n.EInvDaysLeft,
			i18n.EInvGross, i18n.EInvOutDocTitle, i18n.EInvOutTransmission}, i18n.EInvDaysLeft, i18n.EInvGross),
		Empty: ds.Empty{Icon: "calendar-checkmark", Title: ds.M(i18n.EInvDeadlinesEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		deadline := ds.Group(ds.Date(r.Deadline))
		if r.Overdue {
			deadline = ds.Group(ds.Date(r.Deadline), ds.Raw(" "), ds.Tag{Label: ds.M(i18n.EInvOverdue), Tone: ds.Danger})
		}
		var einv templ.Component = ds.M(i18n.EInvOutNotRendered)
		if r.EInvoicePath != "" {
			einv = ds.Link{Label: labelMsg(r.EInvoiceStatus), Href: r.EInvoicePath}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Document, r.DocumentPath), ds.Code(r.Kind), partyCell(r.Customer),
			ds.Date(r.Issued), deadline, ds.Raw(strconv.Itoa(int(r.DaysLeft))), money(r.Gross), einv, labelOrNone(r.Transmission)}})
	}
	return t
}
