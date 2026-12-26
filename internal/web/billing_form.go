package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that bills a sales order (createBillingDocument, T79a): the
// order's page links to it by the order's id. It shows the order with what
// is ordered, delivered and billed of each item as the API counts them,
// and asks only for the billing date, its company's today by default. The
// API decides what is billable, delivered and not billed yet, and refuses
// an order with nothing (sales.nothing_to_bill), which the page explains:
// an item of a stocked material is delivered by an outbound delivery's
// goods issue, not on the order's page.

// billingSent is what the form's address or the form sent: the order and
// the billing date, and what is wrong with it. fresh is a form not sent
// yet, dated its order's company's today.
type billingSent struct {
	order, date string
	dateErr     i18n.Key
	fresh       bool
}

// newBillingDocument is the form for the order its address names.
func (s *Server) newBillingDocument(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showBillingForm(w, r, p, m, http.StatusOK, billingSent{order: r.URL.Query().Get(ui.BillingOrder), fresh: true}, nil)
}

// showBillingForm renders the form with status: the order, a fresh
// idempotency key, what was sent and the API's refusal of it. A person
// who may not bill gets no form and nothing read, and the page says so;
// one who may not read orders gets the form without the order's facts.
func (s *Server) showBillingForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t billingSent, refused *ui.Refusal) {
	page := s.page(i18n.BillingNewTitle, ui.BillingPath, p, m)
	if !m.may(permWriteBilling) {
		s.render(w, r, http.StatusForbidden, ui.NewBilling(page, ui.BillingForm{Barred: true}))
		return
	}
	f := ui.BillingForm{OrderID: t.order, CSRF: p.CSRF, Key: uuid.NewString(), Date: t.date, DateError: t.dateErr, Refusal: refused}
	id, err := uuid.Parse(t.order)
	switch {
	case t.order == "":
		f.NoOrder = true
	case err != nil:
		f.Invalid, status = true, max(status, http.StatusBadRequest)
	case m.may(permReadSalesOrders):
		read, ok := s.billingOrder(w, r, p, m, id, t.fresh, &f)
		if !ok {
			return
		}
		status = max(status, read)
	}
	s.render(w, r, status, ui.NewBilling(page, f))
}

// billingOrder reads the order (getSalesOrder) into the form, and its
// company's date today as the billing date of a fresh form; a refusal is
// shown in the order's place, its status returned. ok is false when the
// answer is already written: the order is not found, or the API cannot
// answer.
func (s *Server) billingOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, fresh bool, f *ui.BillingForm) (int, bool) {
	ctx := r.Context()
	res, err := s.API.GetSalesOrder(ctx, gen.GetSalesOrderParams{ID: id})
	got, ok := res.(*gen.GetSalesOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getSalesOrder", res, err)
		switch {
		case !show:
			return 0, false
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
			return 0, false
		}
		f.OrderRefusal = explainIn(i18n.BillingProblems, i18n.BillingOrderRefusedTitle, prob, m)
		return int(prob.Status), true
	}
	o := got.Response
	view := &ui.BillingOrderView{Number: o.DocumentNumber, Customer: codeName(o.CustomerNumber, o.CustomerName), Company: codeName(o.CompanyCode, o.CompanyName),
		Path: ui.SalesOrderPath(o.ID.String()), Date: o.OrderDate, Amount: moneyOf(o.NetAmount), BillTo: orderParty(o.BillTo), Payer: orderParty(o.Payer)}
	for _, it := range o.Items {
		view.Items = append(view.Items, ui.BillingOrderItem{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Ordered: it.Quantity.Value,
			Delivered: it.DeliveredQuantity.Value, Billed: it.BilledQuantity.Value})
	}
	f.Order = view
	if fresh {
		f.Date = s.today(ctx, m, o.LegalEntityID.String())
	}
	return 0, true
}

// createBillingDocument bills the order (createBillingDocument): done, the
// person goes to the new document's page, which says so; refused (nothing
// to bill, an item not billable on the date), the form says why with the
// date kept.
func (s *Server) createBillingDocument(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.BillingPath, i18n.BillingBack)
	if !ok {
		return
	}
	order, err := uuid.Parse(r.PostForm.Get(ui.BillingOrder))
	if err != nil {
		// Not the page's form: it always sends its order.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.BillingPath, i18n.BillingBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := billingSent{order: order.String(), date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate))}
	date, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	if !m.may(permWriteBilling) || t.dateErr != "" {
		// Barred, the form answers 403 and calls nothing.
		s.showBillingForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateBillingDocument(r.Context(), &gen.BillingDocumentCreate{SalesOrderID: order, BillingDate: date},
		gen.CreateBillingDocumentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.BillingDocumentHeaders); ok {
		http.Redirect(w, r, billingDocumentPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createBillingDocument", res, err); show {
		s.showBillingForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.BillingProblems, i18n.BillingCreateRefusedTitle, prob, m))
	}
}
