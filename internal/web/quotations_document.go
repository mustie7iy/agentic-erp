package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A quotation's page (getQuotation) with its revisions
// (listQuotationRevisions) and the sales orders made from it
// (listSalesOrders by quotation_id), and the customer's answer recorded
// on it while it is open: accepted (acceptQuotation) or declined
// (declineQuotation), each at the version the page read (If-Match) with
// the form's own idempotency key. Neither takes a text. Done, the page
// says so; refused (answered meanwhile, expired, changed since), it is
// drawn again, fresh from the API, with the refusal.

// The notices of what was done on a quotation, by the address's done,
// and the price sources and revision changes the catalog names.
var (
	quotationDone = map[string]i18n.Key{"created": i18n.QuotationDoneCreated, "accepted": i18n.QuotationDoneAccepted,
		"declined": i18n.QuotationDoneDeclined, "revised": i18n.QuotationDoneRevised}
	priceSources     = map[string]i18n.Key{"manual": i18n.QuotationSourceManual, "price_list": i18n.QuotationSourceList}
	revisionChanges  = map[string]i18n.Key{"changed": i18n.QuotationChangeChanged, "added": i18n.QuotationChangeAdded, "removed": i18n.QuotationChangeRemoved}
	salesOrderStates = map[string]i18n.Key{"draft": i18n.QuotationOrderDraft, "confirmed": i18n.QuotationOrderConfirmed,
		"cancelled": i18n.QuotationOrderCancelled}
)

// quotationPath is a quotation's page.
func quotationPath(id uuid.UUID) string { return ui.QuotationPath(id.String()) }

// quotation is a quotation's page.
func (s *Server) quotation(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showQuotation(w, r, p, m, id, http.StatusOK, nil)
}

// readQuotation reads the quotation (getQuotation) and its ETag. ok is
// false when the answer is already written: not found, or the refusal on
// a page of its own.
func (s *Server) readQuotation(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Quotation, string, bool) {
	res, err := s.API.GetQuotation(r.Context(), gen.GetQuotationParams{ID: id})
	got, ok := res.(*gen.GetQuotationOKHeaders)
	if !ok {
		s.unread(w, r, p, m, quotationUnread(res, err))
		return gen.Quotation{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// quotationUnread is a quotation the API did not give, as its page says
// it.
func quotationUnread(res any, err error) unreadable {
	return unreadable{op: "getQuotation", res: res, err: err, title: i18n.QuotationTitle, nav: ui.QuotationsPath, heading: i18n.QuotationRefusedTitle,
		backText: i18n.QuotationBack}
}

// showQuotation reads the quotation and renders its page with status:
// its answers fresh (the quotation's current ETag, new idempotency keys)
// while it is open, and the API's refusal of what was asked.
func (s *Server) showQuotation(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	q, tag, ok := s.readQuotation(w, r, p, m, id)
	if !ok {
		return
	}
	qp := quotationPage(q, m)
	qp.Done, qp.Refusal = quotationDone[r.URL.Query().Get("done")], refused
	if !s.quotationRevisions(w, r, p, m, id, &qp) || !s.quotationOrders(w, r, p, m, q, &qp) {
		return
	}
	switch {
	case q.Status != "open":
	case m.may(permWriteQuotations):
		path := quotationPath(id)
		qp.Accept = &ui.QuotationAction{Action: path + "/" + ui.QuotationAccept, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		qp.Decline = &ui.QuotationAction{Action: path + "/" + ui.QuotationDecline, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		qp.Revise = ui.QuotationRevisePath(id.String())
	default:
		qp.Why = i18n.QuotationNotYours
	}
	s.render(w, r, status, ui.Quotation(s.page(i18n.QuotationTitle, ui.QuotationsPath, p, m), qp))
}

// quotationPage is a quotation as its page shows it.
func quotationPage(q gen.Quotation, m me) ui.QuotationPage {
	qp := ui.QuotationPage{Number: q.DocumentNumber, Company: codeName(q.CompanyCode, q.CompanyName), Customer: codeName(q.CustomerNumber, q.CustomerName),
		Date: q.QuotationDate, ValidUntil: q.ValidUntil, Net: moneyOf(q.NetAmount), Status: labelOf(quotationStatuses, q.Status), Revision: q.Revision,
		Audit: auditLink(m, q.ID)}
	for _, it := range q.Items {
		qp.Items = append(qp.Items, ui.QuotationItem{No: it.ItemNo, Key: it.ItemKey.Or(""), Description: it.Description, Quantity: it.Quantity.Value,
			Unit: it.Quantity.Unit, Price: moneyOf(it.UnitPrice), PriceUnit: it.PriceUnit, Source: labelOf(priceSources, it.PriceSource),
			Net: moneyOf(it.NetAmount), Account: codeName(it.AccountNumber, it.AccountName), TaxCode: it.TaxCode.Or(""), TaxArea: it.TaxJurisdiction.Or("")})
	}
	return qp
}

// quotationRevisions reads a page of the quotation's revisions, the
// latest first, the next page by the address's page; refused, the
// refusal is shown in their place. ok is false when the answer was
// written instead.
func (s *Server) quotationRevisions(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, qp *ui.QuotationPage) bool {
	q := r.URL.Query()
	res, err := s.API.ListQuotationRevisions(r.Context(), gen.ListQuotationRevisionsParams{ID: id, PageSize: gen.NewOptInt32(quotationCardSize),
		OrderBy: gen.NewOptString("revision desc"), PageToken: optional(q.Get(ui.FieldPage))})
	page, ok := res.(*gen.QuotationRevisionPage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, i18n.QuotationProblems, "listQuotationRevisions", res, err, i18n.QuotationRevisionsRefused,
			"quotation-revisions-refusal")
		qp.RevisionsRefusal = refused
		return shown
	}
	for _, rv := range page.Items {
		row := ui.QuotationRevisionRow{No: rv.Revision, At: rv.CreatedAt, By: rv.CreatedByName, Reason: rv.Reason.Or(""), NetBefore: moneyOf(rv.NetAmountBefore),
			NetAfter: moneyOf(rv.NetAmountAfter), UntilBefore: rv.ValidUntilBefore, UntilAfter: rv.ValidUntilAfter}
		for _, it := range rv.Items {
			row.Items = append(row.Items, ui.QuotationRevisionItem{No: it.ItemNo, Description: it.Description, Change: labelOf(revisionChanges, it.Change),
				QtyBefore: it.QuantityBefore.Value, UnitBefore: it.QuantityBefore.Unit, QtyAfter: it.QuantityAfter.Value, Unit: it.QuantityAfter.Unit,
				NetBefore: moneyOf(it.NetAmountBefore), NetAfter: moneyOf(it.NetAmountAfter)})
		}
		qp.Revisions = append(qp.Revisions, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		qp.MoreRevisions = quotationPath(id) + "?" + url.Values{ui.FieldPage: {next}}.Encode()
	}
	return true
}

// quotationOrders reads the sales orders made from the quotation
// (listSalesOrders by quotation_id), for a person who may read orders; an
// accepted quotation from which none is made yet leads to the order's
// form, for a person who may make one. Refused, the refusal is shown in
// their place. ok is false when the answer was written instead.
func (s *Server) quotationOrders(w http.ResponseWriter, r *http.Request, p *person, m me, q gen.Quotation, qp *ui.QuotationPage) bool {
	if !m.may(permReadSalesOrders) {
		return true
	}
	qp.OrdersShown = true
	res, err := s.API.ListSalesOrders(r.Context(), gen.ListSalesOrdersParams{QuotationID: gen.NewOptUUID(q.ID), PageSize: gen.NewOptInt32(quotationCardSize)})
	page, ok := res.(*gen.SalesOrderPage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, i18n.QuotationProblems, "listSalesOrders", res, err, i18n.QuotationOrdersRefused, "quotation-orders-refusal")
		qp.OrdersRefusal = refused
		return shown
	}
	for _, o := range page.Items {
		qp.Orders = append(qp.Orders, ui.QuotationOrder{Path: ui.SalesOrderPath(o.ID.String()), Number: o.DocumentNumber, Date: o.OrderDate,
			Net: moneyOf(o.NetAmount), Status: labelOf(salesOrderStates, o.Status)})
	}
	if len(qp.Orders) == 0 && q.Status == "accepted" && m.may(permWriteSalesOrders) {
		qp.NewOrder = &ui.QuotationAction{Action: quotationPath(q.ID) + "/" + ui.QuotationToOrder, CSRF: p.CSRF, Key: uuid.NewString()}
	}
	return true
}

// orderQuotation makes the sales order of an accepted quotation
// (createSalesOrder with quotation_id alone: the API copies its company,
// customer, currency and items as last revised, and refuses anything
// else sent with it). Done, the person goes to the draft order's page;
// refused, the quotation's page says why. The order is a person's alone
// (x-agent: false) and the API decides who may make it.
func (s *Server) orderQuotation(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, quotationPath(id), i18n.QuotationBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.CreateSalesOrder(r.Context(), &gen.SalesOrderCreate{QuotationID: gen.NewOptUUID(id)}, gen.CreateSalesOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SalesOrderHeaders); ok {
		// The workspace's own path with the id the API gave the order.
		http.Redirect(w, r, ui.SalesOrderPath(got.Response.ID.String()), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSalesOrder", res, err); show {
		s.showQuotation(w, r, p, m, id, int(prob.Status), explainIn(i18n.QuotationProblems, i18n.QuotationOrderRefused, prob, m))
	}
}

// answerQuotation records the customer's answer the verb names
// (acceptQuotation, declineQuotation): done, the page says so; refused,
// it is drawn again with the refusal.
func (s *Server) answerQuotation(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, quotationPath(id), i18n.QuotationBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok || !s.mayWriteQuotations(w, r, p, m, i18n.QuotationTitle) {
			return
		}
		op, done := "acceptQuotation", "accepted"
		var res any
		if verb == ui.QuotationAccept {
			res, err = s.API.AcceptQuotation(r.Context(), gen.AcceptQuotationParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else {
			op, done = "declineQuotation", "declined"
			res, err = s.API.DeclineQuotation(r.Context(), gen.DeclineQuotationParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.AcceptQuotationOKHeaders); ok {
			http.Redirect(w, r, quotationPath(id)+"?done="+done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, op, res, err); show {
			s.showQuotation(w, r, p, m, id, int(prob.Status), explainIn(i18n.QuotationProblems, i18n.QuotationAnswerRefusedTitle, prob, m))
		}
	}
}
