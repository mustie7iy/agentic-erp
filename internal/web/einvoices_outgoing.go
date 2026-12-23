package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The outgoing side of the e-invoices area (ADR-0061 As built E2-E4;
// lane scrpay): the outgoing e-invoices by their tax data document's
// status, an e-invoice's page with its transmission and the requests on
// its tax data document (send again on TDD_FAILED, withdraw on a status
// the API takes back; human-only, einvoicing.outgoing.send), and the
// worklist of a UAE company's documents not yet transmitted. The
// customer document's page renders and sends; it is linked where the
// person may open it.

// outgoingPageSize is how many e-invoices or worklist rows a page shows.
const outgoingPageSize = 25

// The tax data statuses the tabs filter by, and the provider's statuses
// the catalog names; the statuses a withdrawal is asked on; the notices
// of what was just done.
var (
	outTaxTabs     = []string{"", "TDD_FAILED", "WITHDRAW_FAILED"}
	outTaxStatuses = map[string]i18n.Key{"TDD_FAILED": i18n.EInvOutTaxFailed, "WITHDRAW_FAILED": i18n.EInvOutTaxWithdrawFailed}
	outStatuses    = map[string]i18n.Key{"valid": i18n.EInvOutStatusValid, "invalid": i18n.EInvOutStatusInvalid}
	withdrawable   = map[string]bool{"TDD_SEND": true, "TDD_APPROVED": true, "TDD_ACKNOWLEDGED": true, "WITHDRAW_FAILED": true}
	outDone        = map[string]i18n.Key{"tax_retry": i18n.EInvDoneTaxRetry, "tax_withdraw": i18n.EInvDoneTaxWithdraw}
)

// outgoingRoutes routes the outgoing e-invoices' pages and the worklist.
func (s *Server) outgoingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.OutgoingEInvoicesPath, s.signedIn(s.outgoingEInvoices))
	route("GET "+ui.OutgoingEInvoicesPath+"/{id}", s.signedIn(s.outgoingEInvoice))
	route("POST "+ui.OutgoingEInvoicesPath+"/{id}/"+ui.TaxDataRetry, s.signedIn(s.csrf(s.taxDataRequest(ui.TaxDataRetry))))
	route("POST "+ui.OutgoingEInvoicesPath+"/{id}/"+ui.TaxDataWithdraw, s.signedIn(s.csrf(s.taxDataRequest(ui.TaxDataWithdraw))))
	route("GET "+ui.EInvoiceDeadlinesPath, s.signedIn(s.einvoiceDeadlines))
}

// The pages' reads.
var (
	opOutList = []Operation{opMe, opCompanies, {ID: "listOutgoingEInvoices", HiddenBy: permReadEInvoices}}
	opOutDoc  = []Operation{opMe, {ID: "getOutgoingEInvoice", HiddenBy: permReadEInvoices}}
)

// outgoingScreens are the operations each route calls.
var outgoingScreens = map[string][]Operation{
	"GET /outgoing-e-invoices":      opOutList,
	"GET /outgoing-e-invoices/{id}": opOutDoc,
	"POST /outgoing-e-invoices/{id}/retry-tax-data": append([]Operation{{ID: "retryOutgoingEInvoiceTaxData", HiddenBy: permSendEInvoices,
		HumanOnly: true}}, opOutDoc...),
	"POST /outgoing-e-invoices/{id}/withdraw-tax-data": append([]Operation{{ID: "withdrawOutgoingEInvoiceTaxData", HiddenBy: permSendEInvoices,
		HumanOnly: true}}, opOutDoc...),
	"GET /e-invoice-deadlines": {opMe, opCompanies, opToday, {ID: "listEInvoiceTransmissionDeadlines", HiddenBy: permReadEInvoices}},
}

// receivedFor is the received list's address for a person who may read
// it, "" otherwise.
func receivedFor(m me) string {
	if m.may(permReadReceivedEInvoices) {
		return ui.EInvoicesPath
	}
	return ""
}

// outgoingEInvoices is the outgoing list, newest rendered first, by its
// tax data document's status.
func (s *Server) outgoingEInvoices(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.OutgoingList{Area: einvoiceArea(m), Received: receivedFor(m), TaxData: q.Get(ui.FieldTaxData),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	for _, st := range outTaxTabs {
		k := outTaxStatuses[st]
		if st == "" {
			k = i18n.EInvOutTaxAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.OutgoingEInvoicesFor(with(without(q, ui.FieldPage), ui.FieldTaxData, st)), Current: l.TaxData == st})
	}
	params := gen.ListOutgoingEInvoicesParams{PageSize: gen.NewOptInt32(outgoingPageSize)}
	if l.TaxData != "" {
		params.TaxDataStatus = gen.NewOptString(l.TaxData)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListOutgoingEInvoices(ctx, params)
		page, isPage := res.(*gen.OutgoingEInvoicePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listOutgoingEInvoices", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.EInvoiceProblems, i18n.EInvOutgoingRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = outgoingRows(page.Items), nextList(ui.OutgoingEInvoicesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.OutgoingEInvoices(s.page(i18n.EInvOutgoingTitle, ui.EInvoicesPath, p, m), l))
}

// outgoingRows are a page of outgoing e-invoices.
func outgoingRows(items []gen.OutgoingEInvoice) []ui.OutgoingRow {
	out := make([]ui.OutgoingRow, 0, len(items))
	for _, e := range items {
		row := ui.OutgoingRow{Path: ui.OutgoingEInvoicePath(e.ID.String()), Document: e.CustomerInvoiceNumber, Company: codeName(e.CompanyCode, e.CompanyName),
			TypeCode: e.TypeCode, Customer: ui.PartyName{Number: e.CustomerNumber, Name: e.CustomerName}, Issued: e.IssueDate,
			Status: labelOf(outStatuses, e.Status), Gross: moneyOf(e.GrossAmount)}
		if tr, sent := e.Transmission.Get(); sent {
			row.Transmission = ui.Label{Raw: tr.Status}
			row.TaxData.Raw, _ = tr.TaxDataStatus.Get() // null: no tax data document reported yet
		}
		out = append(out, row)
	}
	return out
}

// outgoingEInvoice is an outgoing e-invoice's page.
func (s *Server) outgoingEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showOutgoing(w, r, p, m, id, http.StatusOK, nil)
}

// showOutgoing reads the e-invoice and renders its page with status and
// the API's refusal; its tax data document's requests are offered on the
// statuses the API takes them on.
func (s *Server) showOutgoing(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	res, err := s.API.GetOutgoingEInvoice(r.Context(), gen.GetOutgoingEInvoiceParams{ID: id})
	got, ok := res.(*gen.GetOutgoingEInvoiceOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.EInvoiceProblems, docRead{op: "getOutgoingEInvoice", list: ui.EInvoicesPath, to: ui.OutgoingEInvoicesPath,
			title: i18n.EInvOutDocTitle, heading: i18n.EInvOutDocRefused, back: i18n.EInvOutBack}, res, err)
		return
	}
	e, q := got.Response, r.URL.Query()
	d := ui.OutgoingDoc{Document: e.CustomerInvoiceNumber, Company: codeName(e.CompanyCode, e.CompanyName), TypeCode: e.TypeCode, Kind: e.Kind,
		Specification: e.Specification, Transaction: e.TransactionType, Customer: ui.PartyName{Number: e.CustomerNumber, Name: e.CustomerName},
		Status: labelOf(outStatuses, e.Status), Issued: e.IssueDate, Rendered: e.RenderedAt, Net: moneyOf(e.NetAmount), Tax: moneyOf(e.TaxAmount),
		Gross: moneyOf(e.GrossAmount), Done: outDone[q.Get("done")], Refusal: refused}
	d.Reference, _ = e.ReferenceInvoiceNumber.Get() // null: an invoice credits none
	if e.CustomerDocument == "customer_invoice" && m.may(permReadReceivables) {
		d.DocumentPath = arInvoicePath(e.CustomerInvoiceID)
	}
	if job := q.Get("job"); d.Done != "" && m.may(permReadOperations) {
		if jid, err := uuid.Parse(job); err == nil {
			d.Job = ui.OversightJobPath(jid.String())
		}
	}
	for _, pr := range e.Problems {
		d.Problems = append(d.Problems, pr.Rule+": "+pr.Message)
	}
	if tr, sent := e.Transmission.Get(); sent {
		d.Transmission = transmissionOf(tr)
		s.taxDataForms(&d, p, m, id, got.ETag.Or(e.Etag), tr)
	}
	s.render(w, r, status, ui.OutgoingEInvoice(s.page(i18n.EInvOutDocTitle, ui.EInvoicesPath, p, m), d))
}

// taxDataForms offers the requests the transmission's tax data document
// takes, to a person who may send e-invoices, while no request is
// pending or awaited.
func (s *Server) taxDataForms(d *ui.OutgoingDoc, p *person, m me, id uuid.UUID, tag string, tr gen.OutgoingEInvoiceTransmission) {
	status, _ := tr.TaxDataStatus.Get() // null: none reported yet, so nothing to ask
	_, awaited := tr.TaxDataAwaited.Get()
	_, pending := tr.TaxDataRequest.Get()
	if !m.may(permSendEInvoices) || tr.Status != "completed" || awaited || pending {
		return
	}
	path := ui.OutgoingEInvoicePath(id.String()) + "/"
	if status == "TDD_FAILED" {
		d.Retry = &ui.EInvoiceRetryForm{Action: path + ui.TaxDataRetry, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if withdrawable[status] {
		d.Withdraw = &ui.EInvoiceRetryForm{Action: path + ui.TaxDataWithdraw, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
}

// transmissionOf is the submission as the page shows it.
func transmissionOf(tr gen.OutgoingEInvoiceTransmission) *ui.OutgoingTransmission {
	v := &ui.OutgoingTransmission{Connector: tr.ConnectorName, BusinessType: tr.BusinessType, Status: ui.Label{Raw: tr.Status}, Attempts: tr.Attempts,
		Submitted: optTime(tr.SubmittedAt.Get()), Completed: optTime(tr.CompletedAt.Get()), TaxDataAt: optTime(tr.TaxDataAt.Get())}
	v.Tracking, _ = tr.TrackingID.Get()          // null: the provider gave none yet
	v.Delivery.Raw, _ = tr.DeliveryOutcome.Get() // null: no outcome yet
	v.TaxData.Raw, _ = tr.TaxDataStatus.Get()    // null: none reported
	v.Request.Raw, _ = tr.TaxDataRequest.Get()   // null: no request made
	v.Awaited, _ = tr.TaxDataAwaited.Get()       // null: nothing awaited
	if pr, ok := tr.Problem.Get(); ok {
		v.Problem = pr.Code + ": " + pr.Detail
	}
	return v
}

// taxDataRequest asks the provider to send the tax data document again
// or to withdraw it: queued, the page says so with the job's page;
// refused, the page says why.
func (s *Server) taxDataRequest(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		back := ui.OutgoingEInvoicePath(id.String())
		ifMatch, key, ok := s.formFields(w, r, back, i18n.EInvOutBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		op, done, title := "retryOutgoingEInvoiceTaxData", "tax_retry", i18n.EInvTaxRetryRefused
		var res any
		if verb == ui.TaxDataWithdraw {
			op, done, title = "withdrawOutgoingEInvoiceTaxData", "tax_withdraw", i18n.EInvTaxWithdrawRefused
			res, err = s.API.WithdrawOutgoingEInvoiceTaxData(r.Context(), gen.WithdrawOutgoingEInvoiceTaxDataParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else {
			res, err = s.API.RetryOutgoingEInvoiceTaxData(r.Context(), gen.RetryOutgoingEInvoiceTaxDataParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if got, ok := res.(*gen.OperationHeaders); ok {
			http.Redirect(w, r, back+"?done="+done+"&job="+got.Response.ID.String(), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, op, res, err); show {
			s.showOutgoing(w, r, p, m, id, int(prob.Status), explainIn(i18n.EInvoiceProblems, title, prob, m))
		}
	}
}

// einvoiceDeadlines is the worklist of the UAE company chosen, judged on
// the date chosen, the company's today by default.
func (s *Server) einvoiceDeadlines(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))
	l := ui.DeadlineList{Area: einvoiceArea(m), Received: receivedFor(m), Companies: companies, KeyDate: q.Get(ui.FieldKeyDate),
		IssuedFrom: q.Get(ui.FieldIssuedFrom)}
	company := datedCompany(q.Get(ui.FieldCompany), companies)
	status := http.StatusOK
	if company == "" {
		l.CompanyNeeded = true
		s.render(w, r, status, ui.EInvoiceDeadlines(s.page(i18n.EInvDeadlinesTitle, ui.EInvoicesPath, p, m), l))
		return
	}
	if l.KeyDate == "" {
		l.KeyDate = s.today(ctx, m, company)
	}
	params, ok := deadlineParams(q, company, l.KeyDate, l.IssuedFrom)
	if !ok {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListEInvoiceTransmissionDeadlines(ctx, params)
		page, isPage := res.(*gen.EInvoiceDeadlinePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listEInvoiceTransmissionDeadlines", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.EInvoiceProblems, i18n.EInvDeadlinesRefused, prob, m), int(prob.Status)
		} else {
			l.Count, l.Overdue, l.More = page.Count, page.OverdueCount, nextList(ui.EInvoiceDeadlinesFor, q, page.NextPageToken)
			l.Rows = deadlineRows(page.Items, m)
		}
	}
	s.render(w, r, status, ui.EInvoiceDeadlines(s.page(i18n.EInvDeadlinesTitle, ui.EInvoicesPath, p, m), l))
}

// deadlineParams are the worklist's query as the API takes it; ok is
// false when a date or the page token is not one.
func deadlineParams(q url.Values, company, keyDate, issuedFrom string) (gen.ListEInvoiceTransmissionDeadlinesParams, bool) {
	params := gen.ListEInvoiceTransmissionDeadlinesParams{LegalEntityID: uuidOr(company), PageSize: gen.NewOptInt32(outgoingPageSize)}
	key, wrong := requiredDate(keyDate)
	from, wrongFrom := dateParam(issuedFrom)
	params.KeyDate, params.IssuedFrom = key, from
	if page := q.Get(ui.FieldPage); page != "" {
		params.PageToken = gen.NewOptString(page)
	}
	return params, wrong == "" && wrongFrom == ""
}

// deadlineRows are a page of the worklist, each document and e-invoice
// linked where the person may open it.
func deadlineRows(items []gen.EInvoiceDeadline, m me) []ui.DeadlineRow {
	out := make([]ui.DeadlineRow, 0, len(items))
	for _, d := range items {
		row := ui.DeadlineRow{Document: d.CustomerInvoiceNumber, Kind: d.Kind, Customer: ui.PartyName{Number: d.CustomerNumber, Name: d.CustomerName},
			Issued: d.IssueDate, Deadline: d.Deadline, Overdue: d.Overdue, DaysLeft: d.BusinessDaysLeft, Gross: moneyOf(d.GrossAmount)}
		if m.may(permReadReceivables) {
			row.DocumentPath = arInvoicePath(d.CustomerInvoiceID)
		}
		if einv, ok := d.OutgoingEinvoiceID.Get(); ok {
			row.EInvoicePath = ui.OutgoingEInvoicePath(einv.String())
			st, _ := d.EinvoiceStatus.Get() // null with no e-invoice
			row.EInvoiceStatus = labelOf(outStatuses, st)
		}
		row.Transmission.Raw, _ = d.TransmissionStatus.Get() // null: not sent
		out = append(out, row)
	}
	return out
}
