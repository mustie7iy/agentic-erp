package web

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The received side of the e-invoices area (ADR-0061 §4, §7, §15; lane
// scrpay): the documents the accredited provider delivered, a fetch from
// it now, a document's page with its download, and a held document's
// retry, link to the invoice entered by hand, and dismissal. Every write
// is human-only (x-agent: false) under einvoicing.einvoice.manage; the
// link also reads the supplier invoices to find the one named.

// The received documents' permissions (the operations' x-permission).
const (
	permReadReceivedEInvoices   = "einvoicing.einvoice.read"
	permManageReceivedEInvoices = "einvoicing.einvoice.manage"
)

// einvoicePageSize is how many documents a page shows; maxEInvConnectors
// how many connectors the fetch offers.
const (
	einvoicePageSize  = 25
	maxEInvConnectors = 100
)

// The received statuses the catalog names, the list's tabs (the held
// ones, which wait for a person, after all), the notices of what was
// just done, and the problems a document was held or refused with.
var (
	einvStatuses = map[string]i18n.Key{"received": i18n.EInvStatusReceived, "refused": i18n.EInvStatusRefused, "entered": i18n.EInvStatusEntered,
		"held": i18n.EInvStatusHeld, "dismissed": i18n.EInvStatusDismissed}
	einvTabs = []string{"", "held", "received", "entered", "refused", "dismissed"}
	einvDone = map[string]i18n.Key{"fetching": i18n.EInvDoneFetching, "entered": i18n.EInvDoneEntered, "held": i18n.EInvDoneHeld,
		"linked": i18n.EInvDoneLinked, "dismissed": i18n.EInvDoneDismissed}
)

// einvoiceRoutes routes the received documents' pages.
func (s *Server) einvoiceRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.EInvoicesPath, s.signedIn(s.einvoices))
	route("POST "+ui.EInvoicesPath+"/"+ui.EInvoiceFetch, s.signedIn(s.csrf(s.fetchEInvoices)))
	route("GET "+ui.EInvoicesPath+"/{id}", s.signedIn(s.einvoice))
	route("GET "+ui.EInvoicesPath+"/{id}/"+ui.EInvoiceContent, s.signedIn(s.einvoiceContent))
	route("POST "+ui.EInvoicesPath+"/{id}/"+ui.EInvoiceRetry, s.signedIn(s.csrf(s.retryEInvoice)))
	route("POST "+ui.EInvoicesPath+"/{id}/"+ui.EInvoiceLink, s.signedIn(s.csrf(s.linkEInvoice)))
	route("POST "+ui.EInvoicesPath+"/{id}/"+ui.EInvoiceDismiss, s.signedIn(s.csrf(s.dismissEInvoice)))
}

// The pages' reads.
var (
	opEInvList = []Operation{opMe, opCompanies, {ID: "listEInvoices", HiddenBy: permReadReceivedEInvoices},
		{ID: "listConnectors", HiddenBy: permReadConnectors}}
	opEInvDoc = []Operation{opMe, {ID: "getEInvoice", HiddenBy: permReadReceivedEInvoices}}
)

// einvoiceScreens are the operations each route calls.
var einvoiceScreens = map[string][]Operation{
	"GET /e-invoices":               opEInvList,
	"POST /e-invoices/fetch":        append([]Operation{{ID: "fetchEInvoices", HiddenBy: permManageReceivedEInvoices, HumanOnly: true}}, opEInvList...),
	"GET /e-invoices/{id}":          opEInvDoc,
	"GET /e-invoices/{id}/content":  {opMe, {ID: "getEInvoiceContent", HiddenBy: permReadReceivedEInvoices, HumanOnly: true}},
	"POST /e-invoices/{id}/retry":   append([]Operation{{ID: "retryEInvoice", HiddenBy: permManageReceivedEInvoices, HumanOnly: true}}, opEInvDoc...),
	"POST /e-invoices/{id}/dismiss": append([]Operation{{ID: "dismissEInvoice", HiddenBy: permManageReceivedEInvoices, HumanOnly: true}}, opEInvDoc...),
	"POST /e-invoices/{id}/link": append([]Operation{{ID: "linkEInvoice", HiddenBy: permManageReceivedEInvoices, HumanOnly: true}}, append(opEInvDoc,
		Operation{ID: "listSupplierInvoices", Lookup: true})...),
}

// einvoiceArea are the area's other pages the person may open.
func einvoiceArea(m me) ui.EInvoiceArea {
	var a ui.EInvoiceArea
	if m.may(permReadEInvoices) {
		a.Outgoing, a.Deadlines = ui.OutgoingEInvoicesPath, ui.EInvoiceDeadlinesPath
	}
	return a
}

// einvoices is the received list, newest first; the area's row leads a
// person who may read only the outgoing ones to theirs.
func (s *Server) einvoices(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permReadReceivedEInvoices) && m.may(permReadEInvoices) {
		http.Redirect(w, r, ui.OutgoingEInvoicesPath, http.StatusSeeOther)
		return
	}
	s.showEInvoices(w, r, p, m, http.StatusOK, nil)
}

// showEInvoices renders the received list with status and the fetch
// holding its choice and refusal.
func (s *Server) showEInvoices(w http.ResponseWriter, r *http.Request, p *person, m me, status int, fetch *ui.EInvoiceFetchForm) {
	ctx, q := r.Context(), r.URL.Query()
	l := ui.EInvoiceList{Area: einvoiceArea(m), Tabs: statusTabsOf(ui.EInvoicesFor, without(q, ui.FieldPage), einvTabs, einvStatuses, i18n.InvoicesStatusAll),
		Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Fetch: fetch,
		Done: einvDone[q.Get("done")]}
	if job := q.Get("job"); l.Done != "" && job != "" && m.may(permReadOperations) {
		if id, err := uuid.Parse(job); err == nil {
			l.DoneJob = ui.OversightJobPath(id.String())
		}
	}
	if l.Fetch == nil && m.may(permManageReceivedEInvoices) {
		l.Fetch = s.einvoiceFetch(ctx, m, p, "")
	}
	params := gen.ListEInvoicesParams{PageSize: gen.NewOptInt32(einvoicePageSize)}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	var valid bool
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListEInvoices(ctx, params)
		page, isPage := res.(*gen.EInvoicePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listEInvoices", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.EInvoiceProblems, i18n.EInvRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = einvoiceRows(page.Items), nextList(ui.EInvoicesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.EInvoices(s.page(i18n.EInvTitle, ui.EInvoicesPath, p, m), l))
}

// einvoiceRows are a page of received documents.
func einvoiceRows(items []gen.EInvoice) []ui.EInvoiceRow {
	out := make([]ui.EInvoiceRow, 0, len(items))
	for _, e := range items {
		row := ui.EInvoiceRow{Path: ui.EInvoicePath(e.ID.String()), Number: e.DocumentNumber.Or(""), Company: einvCompany(e), Connector: e.ConnectorName,
			Message: e.MessageID, Status: labelOf(einvStatuses, e.Status), Received: e.ReceivedAt, Supplier: e.SupplierName.Or(""),
			Problem: ui.Label{Raw: e.ProblemCode.Or("")}}
		if d, ok := e.IssueDate.Get(); ok {
			row.Issued = &d
		}
		if g, ok := e.GrossAmount.Get(); ok {
			m := moneyOf(g)
			row.Gross = &m
		}
		out = append(out, row)
	}
	return out
}

// einvCompany is the document's company by code and name, "" when it is
// addressed to none of the connector's companies.
func einvCompany(e gen.EInvoice) string {
	code, _ := e.CompanyCode.Get() // null: addressed to no company, named by nothing
	name, _ := e.CompanyName.Get() // as its code
	if code == "" {
		return ""
	}
	return codeName(code, name)
}

// einvoiceFetch is the fetch's form: the e-invoicing providers'
// connectors, or why there is none to choose.
func (s *Server) einvoiceFetch(ctx context.Context, m me, p *person, chosen string) *ui.EInvoiceFetchForm {
	f := &ui.EInvoiceFetchForm{CSRF: p.CSRF, Key: uuid.NewString()}
	if !m.may(permReadConnectors) {
		f.Why = i18n.EInvFetchNoConnectorRead
		return f
	}
	res, err := s.API.ListConnectors(ctx, gen.ListConnectorsParams{Kind: gen.NewOptString("einvoice_provider"), PageSize: gen.NewOptInt32(maxEInvConnectors)})
	page, ok := res.(*gen.ConnectorPage)
	switch {
	case !ok:
		s.warnUnread(ctx, "web: the e-invoicing connectors could not be read", "listConnectors", res, err)
		f.Why = i18n.EInvFetchConnectorsUnread
	case len(page.Items) == 0:
		f.Why = i18n.EInvFetchNoConnector
	}
	if f.Why != "" {
		return f
	}
	for _, c := range page.Items {
		f.Connectors = append(f.Connectors, ui.Option{Value: c.ID.String(), Text: c.Name, Selected: c.ID.String() == chosen})
	}
	sortOptions(f.Connectors)
	return f
}

// fetchEInvoices asks the chosen connector's provider for its documents
// now: queued, the list says so with the job's page; refused, the fetch
// says why.
func (s *Server) fetchEInvoices(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.EInvoicesPath, i18n.EInvBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	chosen := r.PostForm.Get(ui.FieldEInvConnector)
	connector, err := uuid.Parse(chosen)
	if err != nil {
		f := s.einvoiceFetch(r.Context(), m, p, chosen)
		f.Key, f.Error = key, i18n.EInvFetchConnectorNeeded
		s.showEInvoices(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.FetchEInvoices(r.Context(), &gen.EInvoiceFetch{ConnectorID: connector}, gen.FetchEInvoicesParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, ui.EInvoicesPath+"?done=fetching&job="+got.Response.ID.String(), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "fetchEInvoices", res, err); show {
		f := s.einvoiceFetch(r.Context(), m, p, chosen)
		f.Refusal = explainIn(i18n.EInvoiceProblems, i18n.EInvFetchRefused, prob, m)
		s.showEInvoices(w, r, p, m, int(prob.Status), f)
	}
}

// einvoice is a received document's page.
func (s *Server) einvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showEInvoice(w, r, p, m, id, http.StatusOK, einvTyped{}, nil)
}

// einvTyped is what was typed in a held document's forms.
type einvTyped struct {
	invoice, reason       string
	invoiceErr, reasonErr i18n.Key
}

// showEInvoice reads the document and renders its page with status, the
// forms holding what was typed and the API's refusal.
func (s *Server) showEInvoice(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t einvTyped, refused *ui.Refusal) {
	res, err := s.API.GetEInvoice(r.Context(), gen.GetEInvoiceParams{ID: id})
	got, ok := res.(*gen.EInvoiceHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.EInvoiceProblems, docRead{op: "getEInvoice", list: ui.EInvoicesPath, title: i18n.EInvDocTitle,
			heading: i18n.EInvDocRefused, back: i18n.EInvBack}, res, err)
		return
	}
	e := got.Response
	d := einvoiceDoc(e, m)
	d.Area, d.Done, d.Refusal = einvoiceArea(m), einvDone[r.URL.Query().Get("done")], refused
	d.Download = ui.EInvoicePath(id.String()) + "/" + ui.EInvoiceContent
	if e.Status == "held" && m.may(permManageReceivedEInvoices) {
		tag, path := got.ETag.Or(etag.Format(e.Version)), ui.EInvoicePath(id.String())+"/"
		d.Retry = &ui.EInvoiceRetryForm{Action: path + ui.EInvoiceRetry, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		d.Dismiss = &ui.ReasonForm{Action: path + ui.EInvoiceDismiss, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Reason: t.reason,
			ReasonError: t.reasonErr}
		if m.may(permReadInvoices) {
			d.Link = &ui.EInvoiceLinkForm{Action: path + ui.EInvoiceLink, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Invoice: t.invoice,
				InvoiceError: t.invoiceErr}
			if company, ok := e.LegalEntityID.Get(); ok {
				d.Link.Company = company.String()
			}
		}
	}
	s.render(w, r, status, ui.EInvoice(s.page(i18n.EInvDocTitle, ui.EInvoicesPath, p, m), d))
}

// einvoiceDoc are the document's facts as the API gives them, its
// supplier and invoice linked where the person may open them.
func einvoiceDoc(e gen.EInvoice, m me) ui.EInvoiceDoc {
	d := ui.EInvoiceDoc{Title: e.DocumentNumber.Or(e.MessageID), Company: einvCompany(e), Connector: e.ConnectorName, Message: e.MessageID,
		SHA256: e.SHA256, Specification: e.Specification.Or(""), Number: e.DocumentNumber.Or(""), Kind: e.DocumentKind.Or(""),
		Supplier: e.SupplierName.Or(""), Invoice: e.SupplierInvoiceNumber.Or(""), Reference: e.SupplierReference.Or(""),
		Resolution: e.Resolution.Or(""), Dismissal: e.DismissalReason.Or(""), Problem: e.ProblemDetail.Or(""),
		ProblemCode: ui.Label{Raw: e.ProblemCode.Or("")}, Status: labelOf(einvStatuses, e.Status), Size: e.Size, Received: e.ReceivedAt,
		Acknowledged: optTime(e.AcknowledgedAt.Get()), Processed: optTime(e.ProcessedAt.Get()), Entered: optTime(e.EnteredAt.Get()),
		ChangedAt: optTime(e.ChangedAt.Get()), Resolved: optTime(e.ResolvedAt.Get()), Issued: optTime(e.IssueDate.Get())}
	d.Receiver, _ = e.Receiver.Get()     // null: the provider named no participant
	d.Changed, _ = e.ChangedSHA256.Get() // null: no other bytes delivered
	if g, ok := e.GrossAmount.Get(); ok {
		money := moneyOf(g)
		d.Gross = &money
	}
	if sup, ok := e.SupplierID.Get(); ok && m.may(permReadSuppliers) {
		d.SupplierPath = ui.SuppliersPath + "/" + sup.String()
	}
	if inv, ok := e.SupplierInvoiceID.Get(); ok && m.may(permReadInvoices) {
		d.InvoicePath = invoicePath(inv)
	}
	return d
}

// optTime is a value an optional or nullable field gave, nil when it
// gave none.
func optTime[T any](v T, ok bool) *T {
	if !ok {
		return nil
	}
	return &v
}

// einvoiceContent downloads the document's bytes as received; a refusal
// is a page of its own with the way back to the document.
func (s *Server) einvoiceContent(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	res, err := s.API.GetEInvoiceContent(r.Context(), gen.GetEInvoiceContentParams{ID: id})
	content, ok := res.(*gen.GetEInvoiceContentOK)
	if !ok {
		m, known := s.whoami(w, r, p)
		if !known {
			return
		}
		s.unreadIn(w, r, p, m, i18n.EInvoiceProblems, docRead{op: "getEInvoiceContent", list: ui.EInvoicesPath, to: ui.EInvoicePath(id.String()),
			title: i18n.EInvDocTitle, heading: i18n.EInvDownloadRefused, back: i18n.EInvBack}, res, err)
		return
	}
	sendDownload(w, content.Data, "application/xml", "e-invoice-"+id.String()+".xml")
}

// sendDownload sends a document's bytes as an attachment, never shown in
// the workspace's own origin as a page.
func sendDownload(w http.ResponseWriter, data io.Reader, contentType, name string) {
	h := w.Header()
	h.Set("Content-Security-Policy", documentCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = io.Copy(w, data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}

// einvoiceAction reads a held document's form: its id, If-Match and key
// and who sends it; ok is false when the answer is written.
func (s *Server) einvoiceAction(w http.ResponseWriter, r *http.Request, p *person) (uuid.UUID, string, string, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, "", "", me{}, false
	}
	ifMatch, key, ok := s.formFields(w, r, ui.EInvoicePath(id.String()), i18n.EInvBack)
	if !ok {
		return uuid.Nil, "", "", me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// retryEInvoice enters the held document again: entered or still held,
// its page says which; refused, the page says why.
func (s *Server) retryEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.einvoiceAction(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RetryEInvoice(r.Context(), gen.RetryEInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.DismissEInvoiceOKHeaders); ok {
		done := "held"
		if got.Response.Status == "entered" {
			done = "entered"
		}
		http.Redirect(w, r, ui.EInvoicePath(id.String())+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "retryEInvoice", res, err); show {
		s.showEInvoice(w, r, p, m, id, int(prob.Status), einvTyped{}, explainIn(i18n.EInvoiceProblems, i18n.EInvRetryRefused, prob, m))
	}
}

// dismissEInvoice dismisses the held document with the reason typed.
func (s *Server) dismissEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.einvoiceAction(w, r, p)
	if !ok {
		return
	}
	t := einvTyped{reason: r.PostForm.Get(ui.FieldComment)}
	if t.reasonErr = reasonError(t.reason, true); t.reasonErr != "" {
		s.showEInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.DismissEInvoice(r.Context(), &gen.EInvoiceDismissal{Reason: t.reason},
		gen.DismissEInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.DismissEInvoiceOKHeaders); ok {
		http.Redirect(w, r, ui.EInvoicePath(id.String())+"?done=dismissed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "dismissEInvoice", res, err); show {
		s.showEInvoice(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.EInvoiceProblems, i18n.EInvDismissRefused, prob, m))
	}
}

// linkEInvoice links the held document to the invoice whose number was
// typed, looked up among the document's company's invoices.
func (s *Server) linkEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.einvoiceAction(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := einvTyped{invoice: strings.TrimSpace(r.PostForm.Get(ui.FieldEInvInvoice))}
	invoice := s.typedInvoice(ctx, &t, r.PostForm.Get(ui.FieldCompany))
	if t.invoiceErr != "" {
		s.showEInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.LinkEInvoice(ctx, &gen.EInvoiceLink{SupplierInvoiceID: invoice}, gen.LinkEInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.DismissEInvoiceOKHeaders); ok {
		http.Redirect(w, r, ui.EInvoicePath(id.String())+"?done=linked", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "linkEInvoice", res, err); show {
		s.showEInvoice(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.EInvoiceProblems, i18n.EInvLinkRefused, prob, m))
	}
}

// typedInvoice is the supplier invoice of the number typed (an id as it
// is), of the document's company when the form names it, as numbers
// repeat across companies (the API checks the link either way); why
// there is none is said in t.
func (s *Server) typedInvoice(ctx context.Context, t *einvTyped, company string) uuid.UUID {
	if t.invoice == "" {
		t.invoiceErr = i18n.EInvLinkNeeded
		return uuid.Nil
	}
	if id, err := uuid.Parse(t.invoice); err == nil {
		return id
	}
	params := gen.ListSupplierInvoicesParams{DocumentNumber: gen.NewOptString(t.invoice), PageSize: gen.NewOptInt32(1)}
	if id, err := uuid.Parse(company); err == nil {
		params.LegalEntityID = gen.NewOptUUID(id)
	}
	res, err := s.API.ListSupplierInvoices(ctx, params)
	page, ok := res.(*gen.SupplierInvoicePage)
	switch {
	case !ok:
		t.invoiceErr = s.lookupUnread(ctx, "listSupplierInvoices", res, err)
	case len(page.Items) == 0:
		t.invoiceErr = i18n.EInvLinkUnknown
	default:
		return page.Items[0].ID
	}
	return uuid.Nil
}
