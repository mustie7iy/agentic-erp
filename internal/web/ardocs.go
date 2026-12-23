package web

import (
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Receivables' documents without a screen until lane scrcoll (ADR-0063
// As built V005, V011; ADR-0049 As built, bad debt relief; ADR-0085):
// customer down payments and refunds, a list by company and a document's
// page each, with the person's decisions on it (ardocs_actions.go), and
// the bad debt reliefs' list and pages. A down payment and a refund are
// requested on the records' forms (collforms.go); a relief is posted from
// its invoice's page. The customer invoices' list links to the three
// lists. Who may do what is the API's to decide: the pages hide only what
// the person's permissions do not hold (advisory, ADR-0052 §7).

// The permissions the documents' writes hide by, their operations'
// x-permissions.
const (
	permRequestDownPayments = "receivables.down_payment.request"
	permRequestRefunds      = "receivables.refund.request"
)

// arKind is what differs between the kinds: the list's and the page's
// operations, the statuses the list has as tabs, and the permission that
// requests one ("" for none from its list).
type arKind struct {
	list, get string
	statuses  map[string]i18n.Key
	tabs      []string
	request   string
}

// arKinds are the three kinds.
var arKinds = map[string]arKind{
	ui.ArDownPayments: {list: "listCustomerDownPayments", get: "getCustomerDownPayment", tabs: []string{"", "requested", "received", "cleared",
		"cancelled", "reversed"}, statuses: map[string]i18n.Key{"requested": i18n.ArDocRequested, "received": i18n.ArDocReceived,
		"cleared": i18n.ArDocCleared, "cancelled": i18n.ArDocCancelled, "reversed": i18n.ArDocReversed}, request: permRequestDownPayments},
	ui.ArRefunds: {list: "listCustomerRefunds", get: "getCustomerRefund", tabs: []string{"", "requested", "paid", "cancelled"},
		statuses: map[string]i18n.Key{"requested": i18n.ArDocRequested, "paid": i18n.ArDocPaid, "cancelled": i18n.ArDocCancelled},
		request:  permRequestRefunds},
	ui.ArReliefs: {list: "listBadDebtReliefs", get: "getBadDebtRelief"},
}

// arOrder is the kinds in the order they are routed.
var arOrder = []string{ui.ArDownPayments, ui.ArRefunds, ui.ArReliefs}

// arDocRoutes routes the documents' pages; routes.go's screenRoutes calls
// it.
func (s *Server) arDocRoutes(route func(string, http.HandlerFunc)) {
	for _, kind := range arOrder {
		route("GET "+ui.ArDocListPath(kind, nil), s.signedIn(s.arDocList(kind)))
		route("GET "+ui.ArDocListPath(kind, nil)+"/{id}", s.signedIn(s.arDocShow(kind)))
	}
	for _, a := range arActions {
		route("POST "+ui.ArDocListPath(a.kind, nil)+"/{id}/"+a.verb, s.signedIn(s.csrf(s.arAct(a))))
	}
	doc := "GET " + ui.ArInvoicesPath + "/{id}/"
	route(doc+ui.ArInvoiceEdit, s.signedIn(s.editArInvoice))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceEdit, s.signedIn(s.csrf(s.updateArInvoice)))
	for _, verb := range []string{arInvoiceRefund, arInvoiceRelief} {
		route("POST "+ui.ArInvoicesPath+"/{id}/"+verb, s.signedIn(s.csrf(s.arInvoiceAct(verb))))
	}
}

// arDocScreens are the operations each of the documents' routes calls;
// operations.go's Screens takes them in.
var arDocScreens = func() map[string][]Operation {
	out := map[string][]Operation{}
	for _, kind := range arOrder {
		k, path := arKinds[kind], ui.ArDocListPath(kind, nil)
		out["GET "+path] = []Operation{opMe, opCompanies, {ID: k.list, HiddenBy: permReadReceivables}}
		out["GET "+path+"/{id}"] = arPageReads(kind)
	}
	for _, a := range arActions {
		out["POST "+ui.ArDocListPath(a.kind, nil)+"/{id}/"+a.verb] = append([]Operation{{ID: a.op, HiddenBy: a.perm, HumanOnly: true}},
			arPageReads(a.kind)...)
	}
	doc, draft := ui.ArInvoicesPath+"/{id}/", append([]Operation{{ID: "getCustomerInvoice", HiddenBy: permReadReceivables}}, opArInvoiceForm...)
	out["GET "+doc+ui.ArInvoiceEdit] = draft
	out["POST "+doc+ui.ArInvoiceEdit] = append(append([]Operation{{ID: "updateCustomerInvoice", HiddenBy: permWriteArInvoices, HumanOnly: true}},
		opArInvoiceLookups...), draft...)
	out["POST "+doc+arInvoiceRefund] = append([]Operation{{ID: "refundCustomerCreditMemo", HiddenBy: permRequestRefunds, HumanOnly: true}},
		opArInvoicePage...)
	out["POST "+doc+arInvoiceRelief] = append([]Operation{{ID: "createBadDebtRelief", HiddenBy: permPostArInvoices, HumanOnly: true}},
		opArInvoicePage...)
	return out
}()

// arPageReads are a document's page's reads: the document and, for a down
// payment, the receipts and invoices its decisions choose among.
func arPageReads(kind string) []Operation {
	reads := []Operation{opMe, {ID: arKinds[kind].get, HiddenBy: permReadReceivables}}
	if kind == ui.ArDownPayments {
		reads = append(reads, Operation{ID: "listUnappliedReceipts", HiddenBy: permReadReceivables},
			Operation{ID: "listCustomerInvoices", HiddenBy: permReadReceivables})
	}
	return reads
}

// arDocList is a kind's list: a company's, or every company's the person
// may see, as the API orders it.
func (s *Server) arDocList(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		k, q := arKinds[kind], r.URL.Query()
		listOf := func(v url.Values) string { return ui.ArDocListPath(kind, v) }
		l := ui.ArDocList{Kind: kind, Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany)),
			Links: arDocLinks(kind, m.may(permRequestRefunds))}
		if k.tabs != nil {
			l.Tabs = statusTabsOf(listOf, q, k.tabs, k.statuses, i18n.InvoicesStatusAll)
		}
		if k.request != "" && m.may(k.request) {
			l.New = ui.CollNewPath(arFormKind(kind), url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
		}
		status := http.StatusOK
		company, token, valid := companyAndPage(q)
		invoice, invoiceValid := idParam(q.Get(ui.FieldArInvoiceID))
		if !valid || !invoiceValid {
			l.Invalid, status = true, http.StatusBadRequest
		} else {
			if invoice.Set {
				l.Hidden = append(l.Hidden, ui.ArHidden(ui.FieldArInvoiceID, invoice.Value.String()))
			}
			res, err := s.arPage(r, kind, company, invoice, l.Status, token)
			rows, next, isPage := arRows(kind, res)
			if !isPage {
				prob, show := s.refusal(w, r, p, k.list, res, err)
				if !show {
					return
				}
				l.Refusal, status = explainIn(i18n.ArDocProblems, arTitles(kind).refused, prob, m), int(prob.Status)
			}
			l.Rows, l.More = rows, nextList(listOf, q, next)
		}
		s.render(w, r, status, ui.ArDocs(s.page(arTitles(kind).title, ui.ArDocListPath(kind, nil), p, m), l))
	}
}

// arFormKind is the records' form that requests a kind's document.
func arFormKind(kind string) string {
	if kind == ui.ArDownPayments {
		return ui.CollDownPayments
	}
	return ui.CollRefunds
}

// arDocLinks are a list's links to the area's other lists, and the
// refunds' to a credit memo request's refund when the person may ask for
// one.
func arDocLinks(kind string, mayRefund bool) []ui.ArLink {
	var out []ui.ArLink
	for _, other := range arOrder {
		if other != kind {
			out = append(out, ui.ArLink{Kind: other})
		}
	}
	if kind == ui.ArRefunds && mayRefund {
		out = append(out, ui.ArLink{Kind: ui.ArRequestRefund})
	}
	return out
}

// arTitle are a kind's list's title, refusal's title and document's
// title.
type arTitle struct{ title, refused, record i18n.Key }

// arTitles are the kind's titles.
func arTitles(kind string) arTitle {
	return map[string]arTitle{
		ui.ArDownPayments: {i18n.ArDocDownPaymentsTitle, i18n.ArDocDownPaymentsRefused, i18n.ArDocDownPaymentTitle},
		ui.ArRefunds:      {i18n.ArDocRefundsTitle, i18n.ArDocRefundsRefused, i18n.ArDocRefundTitle},
		ui.ArReliefs:      {i18n.ArDocReliefsTitle, i18n.ArDocReliefsRefused, i18n.ArDocReliefTitle},
	}[kind]
}

// arPage reads a page of the kind's documents of the company (every
// company's when unset) in the status, a relief's of the invoice.
func (s *Server) arPage(r *http.Request, kind string, company, invoice gen.OptUUID, status string, token gen.OptString) (any, error) {
	ctx, size, st := r.Context(), gen.NewOptInt32(collectionPageSize), gen.OptString{}
	setString(&st, status)
	switch kind {
	case ui.ArDownPayments:
		return s.API.ListCustomerDownPayments(ctx, gen.ListCustomerDownPaymentsParams{LegalEntityID: company, Status: st, PageSize: size,
			PageToken: token})
	case ui.ArRefunds:
		return s.API.ListCustomerRefunds(ctx, gen.ListCustomerRefundsParams{LegalEntityID: company, Status: st, PageSize: size, PageToken: token})
	default:
		return s.API.ListBadDebtReliefs(ctx, gen.ListBadDebtReliefsParams{LegalEntityID: company, CustomerInvoiceID: invoice, PageSize: size,
			PageToken: token})
	}
}

// arRows are the page's documents as the list shows them and the next
// page's token; isPage is false when the answer is no page.
func arRows(kind string, res any) (rows []ui.ArDocRow, next gen.OptString, isPage bool) {
	switch page := res.(type) {
	case *gen.CustomerDownPaymentPage:
		for _, d := range page.Items {
			left := optionalAmount(d.LeftAmount)
			rows = append(rows, ui.ArDocRow{Path: ui.ArDocPath(kind, d.ID.String()), Cells: []ui.ArCell{{Code: d.DocumentNumber},
				partyOf(d.CustomerNumber, d.CustomerName), dayCell(d.DueDate), statusCell(kind, d.Status), moneyCell(d.Amount), {Money: left}}})
		}
		return rows, page.NextPageToken, true
	case *gen.CustomerRefundPage:
		for _, d := range page.Items {
			rows = append(rows, ui.ArDocRow{Path: ui.ArDocPath(kind, d.ID.String()), Cells: []ui.ArCell{{Code: d.DocumentNumber},
				partyOf(d.CustomerNumber, d.CustomerName), dayCell(d.RequestedOn), statusCell(kind, d.Status), moneyCell(d.Amount)}})
		}
		return rows, page.NextPageToken, true
	case *gen.BadDebtReliefPage:
		for _, d := range page.Items {
			rows = append(rows, ui.ArDocRow{Path: ui.ArDocPath(kind, d.ID.String()), Cells: []ui.ArCell{{Code: d.CustomerInvoiceNumber},
				partyOf(d.CustomerNumber, d.CustomerName), dayCell(d.PostingDate), moneyCell(d.WrittenOffAmount), moneyCell(d.TaxAmount)}})
		}
		return rows, page.NextPageToken, true
	}
	return nil, gen.OptString{}, false
}

// The cells of the API's values.
func partyOf(number, name string) ui.ArCell {
	return ui.ArCell{Party: &ui.PartyName{Number: number, Name: name}}
}

func moneyCell(m gen.Money) ui.ArCell { v := moneyOf(m); return ui.ArCell{Money: &v} }

func dayCell(d time.Time) ui.ArCell { return ui.ArCell{Date: &d} }

func statusCell(kind, raw string) ui.ArCell {
	l := labelOf(arKinds[kind].statuses, raw)
	return ui.ArCell{Status: &l}
}

// arDocShow is a document's page.
func (s *Server) arDocShow(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		s.showArDoc(w, r, p, m, kind, id, http.StatusOK, nil, nil)
	}
}

// showArDoc reads the document and renders its page with status: its
// decisions fresh (its current ETag, new keys) or, for the one sent back,
// with what was typed, and the API's refusal.
func (s *Server) showArDoc(w http.ResponseWriter, r *http.Request, p *person, m me, kind string, id uuid.UUID, status int, refused *ui.Refusal,
	typed *arDocTyped) {
	dp, doc, tag, res, err := s.arDoc(r, m, kind, id)
	if dp == nil {
		s.noCollectionDocument(w, r, p, m, arKinds[kind].get, res, err, arTitles(kind).record, ui.ArDocListPath(kind, nil))
		return
	}
	if m.may(permReadSuppliers) {
		dp.CustomerTo = ui.CustomerPath(dp.CustomerTo)
	} else {
		dp.CustomerTo = ""
	}
	dp.Done, dp.Refusal = arDocDone[r.URL.Query().Get("done")], refused
	dp.Actions = s.arDocActions(r, p, m, kind, doc, tag, typed)
	s.render(w, r, status, ui.ArDoc(s.page(arTitles(kind).record, ui.ArDocListPath(kind, nil), p, m), *dp))
}

// arDoc reads the document: its page (its customer's id in CustomerTo,
// made a path by showArDoc), the API's document and its ETag; the page is
// nil when the API gave none, res and err its answer.
func (s *Server) arDoc(r *http.Request, m me, kind string, id uuid.UUID) (dp *ui.ArDocPage, doc any, tag string, res any, err error) {
	ctx := r.Context()
	switch kind {
	case ui.ArDownPayments:
		res, err = s.API.GetCustomerDownPayment(ctx, gen.GetCustomerDownPaymentParams{ID: id})
		if got, ok := res.(*gen.GetCustomerDownPaymentOKHeaders); ok {
			return downPaymentPage(got.Response, m), got.Response, got.ETag.Or(etag.Format(got.Response.Version)), res, err
		}
	case ui.ArRefunds:
		res, err = s.API.GetCustomerRefund(ctx, gen.GetCustomerRefundParams{ID: id})
		if got, ok := res.(*gen.GetCustomerRefundOKHeaders); ok {
			return refundPage(got.Response, m), got.Response, got.ETag.Or(etag.Format(got.Response.Version)), res, err
		}
	default:
		res, err = s.API.GetBadDebtRelief(ctx, gen.GetBadDebtReliefParams{ID: id})
		if got, ok := res.(*gen.BadDebtRelief); ok {
			return reliefPage(*got, m), *got, "", res, err
		}
	}
	return nil, nil, "", res, err
}
