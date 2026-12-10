package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Requests for quotation: the list, a request with its quotations and their comparison, its form, its publication, closing, cancellation and award (batch 118, lane rfqs; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the list. A request's page
// and its decisions are in rfqs_document.go, the form of a new one in
// rfqs_form.go, a supplier's quotation in rfqs_quotation.go, the
// comparison and the award in rfqs_comparison.go. routes.go and
// operations.go already call both and need no further change.

// rfqRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) rfqRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.RfqsPath, s.signedIn(s.rfqList))
	route("GET "+ui.NewRfqPath, s.signedIn(s.newRfq))
	route("POST "+ui.NewRfqPath, s.signedIn(s.csrf(s.createRfq)))
	route("GET "+ui.RfqsPath+"/{id}", s.signedIn(s.rfqDoc))
	for verb := range rfqVerbs {
		route("POST "+ui.RfqsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.rfqDecide(verb))))
	}
	route("GET "+ui.RfqsPath+"/{id}/"+ui.RfqNewQuotation, s.signedIn(s.newRfqQuotation))
	route("POST "+ui.RfqsPath+"/{id}/"+ui.RfqNewQuotation, s.signedIn(s.csrf(s.createRfqQuotation)))
	route("GET "+ui.RfqsPath+"/{id}/"+ui.RfqComparison, s.signedIn(s.rfqComparison))
	route("POST "+ui.RfqsPath+"/{id}/"+ui.RfqAward, s.signedIn(s.csrf(s.awardRfq)))
}

// The lane's permissions, each an operation's x-permission: the reads;
// creating, publishing, closing and cancelling a request and recording a
// quotation; the award. An award to a purchase order needs the orders'
// own besides, as the API says (permCreateOrdersRfq: other lanes of
// batch 118 declare the same permission under their own names, made one
// at integration).
const (
	permReadRfqs        = "procurement.rfq.read"
	permManageRfqs      = "procurement.rfq.manage"
	permAwardRfqs       = "procurement.rfq.award"
	permCreateOrdersRfq = "procurement.order.create"
	permReadContracts   = "procurement.contract.read"
	permReadRequests    = "procurement.requisition.read"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the list names
// its companies; a request's page lists its quotations; a new request's
// form suggests its company's accounts and looks its items' accounts and
// its suppliers up by their numbers when it is sent; a quotation's form
// reads the request it is for; the comparison reads the request besides,
// for the version an award is sent at.
var (
	opGetRfq        = Operation{ID: "getRfq", HiddenBy: permReadRfqs}
	opRfqList       = []Operation{opMe, opCompanies, {ID: "listRfqs", HiddenBy: permReadRfqs}}
	opRfq           = []Operation{opMe, opGetRfq, {ID: "listSupplierQuotations", HiddenBy: permReadRfqs}}
	opRfqForm       = []Operation{opMe, opCompanies, opAccounts}
	opRfqQuote      = []Operation{opMe, opGetRfq}
	opRfqComparison = []Operation{opMe, {ID: "getRfqComparison", HiddenBy: permReadRfqs}, opGetRfq}
)

// rfqVerbs are a request's decisions on its page, by their route's last
// segment: the operation each calls.
var rfqVerbs = map[string]string{ui.RfqPublish: "publishRfq", ui.RfqClose: "closeRfq", ui.RfqCancel: "cancelRfq"}

// rfqScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The award is
// human-only (x-agent: false): it commits the company to a supplier.
var rfqScreens = func() map[string][]Operation {
	out := map[string][]Operation{
		"GET /purchasing/rfqs":      opRfqList,
		"GET /purchasing/rfqs/new":  opRfqForm,
		"GET /purchasing/rfqs/{id}": opRfq,
		"POST /purchasing/rfqs/new": append(append([]Operation{{ID: "createRfq", HiddenBy: permManageRfqs}}, opRfqForm...),
			Operation{ID: "listAccounts", Lookup: true}, Operation{ID: "listBusinessPartners", Lookup: true}),
		"GET /purchasing/rfqs/{id}/quotations/new":  opRfqQuote,
		"POST /purchasing/rfqs/{id}/quotations/new": append([]Operation{{ID: "createSupplierQuotation", HiddenBy: permManageRfqs}}, opRfqQuote...),
		"GET /purchasing/rfqs/{id}/comparison":      opRfqComparison,
		"POST /purchasing/rfqs/{id}/award":          append([]Operation{{ID: "awardRfq", HiddenBy: permAwardRfqs, HumanOnly: true}}, opRfqComparison...),
	}
	for verb, operation := range rfqVerbs {
		out["POST /purchasing/rfqs/{id}/"+verb] = append([]Operation{{ID: operation, HiddenBy: permManageRfqs}}, opRfq...)
	}
	return out
}()

// rfqPageSize is how many requests a list page shows.
const rfqPageSize = 25

// The statuses of a request and of a quotation the catalog names, the
// list's tabs (every status first) and the notice of what was just done.
var (
	rfqStatuses = map[string]i18n.Key{"draft": i18n.RfqStatusDraft, "published": i18n.RfqStatusPublished, "awarded": i18n.RfqStatusAwarded,
		"cancelled": i18n.RfqStatusCancelled, "closed": i18n.RfqStatusClosed, "order_cancelled": i18n.RfqStatusOrderCancelled}
	rfqTabs       = []string{"", "draft", "published", "awarded", "closed", "cancelled", "order_cancelled"}
	rfqQuoteState = map[string]i18n.Key{"recorded": i18n.RfqQuoteRecorded, "awarded": i18n.RfqQuoteAwarded, "not_awarded": i18n.RfqQuoteNotAwarded}
	rfqDone       = map[string]i18n.Key{"created": i18n.RfqDoneCreated, "quoted": i18n.RfqDoneQuoted, "awarded": i18n.RfqDoneAwarded,
		ui.RfqPublish: i18n.RfqDonePublished, ui.RfqClose: i18n.RfqDoneClosed, ui.RfqCancel: i18n.RfqDoneCancelled}
)

// rfqPath is a request's page.
func rfqPath(id uuid.UUID) string { return ui.RfqPath(id.String()) }

// rfqList is the requests' list: a company's or every company's, in a
// status or in every one, the latest number first.
func (s *Server) rfqList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.RfqList{Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	for _, st := range rfqTabs {
		k := rfqStatuses[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: k, Path: ui.RfqsFor(with(q, ui.FieldStatus, st)), Current: l.Status == st})
	}
	if m.may(permManageRfqs) {
		l.New = ui.NewRfqPath
	}
	params := gen.ListRfqsParams{PageSize: gen.NewOptInt32(rfqPageSize), OrderBy: gen.NewOptString("document_number desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListRfqs(ctx, params)
		page, ok := readList[gen.RfqPage](s, w, r, p, m, "listRfqs", res, err, i18n.RfqRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, rfq := range page.Items {
				l.Rows = append(l.Rows, ui.RfqRow{Path: rfqPath(rfq.ID), Number: rfq.DocumentNumber, Company: rfq.CompanyName, Due: rfq.DueDate,
					Currency: rfq.Currency, Items: len(rfq.Items), Suppliers: len(rfq.Suppliers), Status: labelOf(rfqStatuses, rfq.Status)})
			}
			l.More = nextList(ui.RfqsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Rfqs(s.page(i18n.RfqTitle, ui.RfqsPath, p, m), l))
}

// rfqItems are a request's items as its pages show them.
func rfqItems(items []gen.RfqItem) []ui.RfqItem {
	out := make([]ui.RfqItem, 0, len(items))
	for _, it := range items {
		row := ui.RfqItem{No: it.ItemNo.Or(0), Key: it.MaterialKey, Description: it.Description, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit,
			Account: it.AccountNumber + " " + it.AccountName}
		if d, ok := it.DeliveryDate.Get(); ok {
			row.Delivery = &d
		}
		out = append(out, row)
	}
	return out
}
