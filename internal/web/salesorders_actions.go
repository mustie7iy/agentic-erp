package web

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The actions on an order: its confirmation, its cancellation, the
// release and the rejection of its credit block, each with the order's
// ETag as If-Match and the form's own idempotency key, and a delivery
// confirmed, with its own key (confirmSalesDelivery takes no If-Match:
// the API locks the order). All are people's alone (x-agent: false).

// salesOrderDoneOf is the notice's parameter of each action done.
var salesOrderDoneOf = map[string]string{ui.SalesOrderConfirm: "confirmed", ui.SalesOrderCancel: "cancelled",
	ui.SalesOrderRelease: "released", ui.SalesOrderReject: "rejected", ui.SalesOrderWithdraw: "withdrawn"}

// deliveryQuantity is a quantity as a delivery's line takes it: a
// decimal of at most six places (a quantity's scale), never negative.
var deliveryQuantity = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)

// deliveryTyped is what the person typed in the delivery's form, by the
// item's number, and what is wrong with it.
type deliveryTyped struct {
	date       string
	dateErr    i18n.Key
	quantities map[int32]string
	errs       map[int32]i18n.Key
	linesErr   i18n.Key
}

// salesOrderActions are the person's actions on the order in its state
// (advisory, ADR-0052 §7: the API decides each call): a draft is
// confirmed or cancelled, a confirmed order blocked for credit released
// or rejected, any confirmed order cancelled; the reason typed is kept
// on the action it was typed for.
func salesOrderActions(o gen.SalesOrder, m me, p *person, tag string, t salesOrderTyped) []ui.SalesOrderAction {
	var verbs []string
	switch {
	case o.Status == "draft":
		verbs = []string{ui.SalesOrderConfirm, ui.SalesOrderCancel}
	case o.Status == "confirmed" && o.CreditBlock == "blocked":
		verbs = []string{ui.SalesOrderRelease, ui.SalesOrderReject, ui.SalesOrderCancel}
	case o.Status == "confirmed":
		verbs = []string{ui.SalesOrderCancel}
	}
	out := withdrawals(o, m, p, tag, t)
	for _, verb := range verbs {
		if !m.may(salesOrderOps[verb].HiddenBy) {
			continue
		}
		a := ui.SalesOrderAction{Verb: verb, Action: salesOrderPath(o.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			a.Reason, a.ReasonError = t.reason, t.reasonErr
		}
		out = append(out, a)
	}
	return out
}

// withdrawals are the withdrawals of the rejections of the order's items
// (T78g) a person who may change orders is offered: one for each item
// whose rest is rejected and the rejection not withdrawn, of an order
// neither cancelled nor rejected for credit; the reason typed kept on
// the item it was typed for.
func withdrawals(o gen.SalesOrder, m me, p *person, tag string, t salesOrderTyped) []ui.SalesOrderAction {
	if o.Status == "cancelled" || !m.may(permWriteSalesOrders) {
		return nil
	}
	var out []ui.SalesOrderAction
	for _, it := range o.Items {
		if !it.RejectedInChange.Set || it.RejectionWithdrawnInChange.Set {
			continue
		}
		a := ui.SalesOrderAction{Verb: ui.SalesOrderWithdraw, Action: salesOrderPath(o.ID) + "/" + ui.SalesOrderWithdraw, CSRF: p.CSRF, ETag: tag,
			Key: uuid.NewString(), Item: it.ItemNo}
		if t.verb == ui.SalesOrderWithdraw && t.item == it.ItemNo {
			a.Reason, a.ReasonError = t.reason, t.reasonErr
		}
		out = append(out, a)
	}
	return out
}

// salesOrderAct takes the action verb on the order. Done, the order's
// page says so; refused, it is rendered again, fresh from the API, with
// the refusal and the reason typed.
func (s *Server) salesOrderAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, salesOrderPath(id), i18n.SalesOrderBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := salesOrderTyped{verb: verb, reason: r.PostForm.Get(ui.FieldComment)}
		if item, err := strconv.ParseInt(r.PostForm.Get(ui.FieldWithdrawItem), 10, 32); err == nil {
			t.item = int32(item)
		}
		reasoned := verb == ui.SalesOrderCancel || verb == ui.SalesOrderReject || verb == ui.SalesOrderWithdraw
		if t.reasonErr = reasonError(t.reason, reasoned); t.reasonErr != "" {
			s.showSalesOrder(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendSalesOrderAction(r, verb, id, ifMatch, key, t)
		if _, ok := res.(*gen.CancelSalesOrderOKHeaders); ok {
			http.Redirect(w, r, salesOrderPath(id)+"?done="+salesOrderDoneOf[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, salesOrderOps[verb].ID, res, err); show {
			s.showSalesOrder(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.SalesOrderProblems, i18n.SalesOrderActionRefused, prob, m))
		}
	}
}

// sendSalesOrderAction calls the verb's operation, with the reason where
// it takes one.
func (s *Server) sendSalesOrderAction(r *http.Request, verb string, id uuid.UUID, ifMatch, key string, t salesOrderTyped) (any, error) {
	ctx, reason := r.Context(), t.reason
	switch verb {
	case ui.SalesOrderWithdraw:
		return s.API.WithdrawSalesOrderItemRejection(ctx, &gen.SalesOrderRejectionWithdrawal{ItemNo: t.item, Reason: reason},
			gen.WithdrawSalesOrderItemRejectionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.SalesOrderConfirm:
		return s.API.ConfirmSalesOrder(ctx, gen.ConfirmSalesOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.SalesOrderCancel:
		return s.API.CancelSalesOrder(ctx, &gen.ReasonInput{Reason: reason}, gen.CancelSalesOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.SalesOrderRelease:
		return s.API.ReleaseSalesOrderCreditBlock(ctx, gen.ReleaseSalesOrderCreditBlockParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	default: // ui.SalesOrderReject: the routes are the verbs of salesOrderOps
		return s.API.RejectSalesOrderCreditBlock(ctx, &gen.ReasonInput{Reason: reason},
			gen.RejectSalesOrderCreditBlockParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
}

// salesOrderDeliverForm is the delivery's form, fresh or holding what was
// typed, for a person who may confirm deliveries of a confirmed order
// not blocked for credit: a line for each item still on the order.
func salesOrderDeliverForm(o gen.SalesOrder, m me, p *person, t *deliveryTyped) *ui.SalesOrderDeliveryForm {
	if o.Status != "confirmed" || o.CreditBlock == "blocked" || !m.may(permConfirmDeliveries) {
		return nil
	}
	if t == nil {
		t = &deliveryTyped{}
	}
	f := &ui.SalesOrderDeliveryForm{Action: salesOrderPath(o.ID) + "/" + ui.SalesOrderDeliver, CSRF: p.CSRF, Key: uuid.NewString(), Date: t.date,
		DateError: t.dateErr, LinesError: t.linesErr}
	for _, it := range o.Items {
		if it.RemovedInChange.Set {
			continue
		}
		f.Lines = append(f.Lines, ui.SalesOrderDeliveryLine{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit,
			Quantity: t.quantities[it.ItemNo], Error: t.errs[it.ItemNo]})
	}
	return f
}

// salesOrderDeliver confirms the delivery typed (confirmSalesDelivery):
// done, the order's page says so; refused, it is rendered again with the
// refusal, the lines it names marked, and what was typed.
func (s *Server) salesOrderDeliver(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, salesOrderPath(id), i18n.SalesOrderBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, body, sent := salesDeliveryOf(r)
	if t.dateErr != "" || t.linesErr != "" || len(t.errs) > 0 {
		s.showSalesOrder(w, r, p, m, id, http.StatusUnprocessableEntity, salesOrderTyped{delivery: t}, nil)
		return
	}
	res, err := s.API.ConfirmSalesDelivery(r.Context(), body, gen.ConfirmSalesDeliveryParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.SalesDeliveryHeaders); ok {
		http.Redirect(w, r, salesOrderPath(id)+"?done=delivered", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, opSalesDelivery.ID, res, err)
	if !show {
		return
	}
	for i, fields := range refusedFields(prob, "items", len(sent)) {
		t.errs[sent[i]] = i18n.SalesOrderDeliverLineRefused
		if k, ok := i18n.SalesOrderProblems[fields[0].reason]; ok {
			t.errs[sent[i]] = k
		}
	}
	s.showSalesOrder(w, r, p, m, id, int(prob.Status), salesOrderTyped{delivery: t}, explainIn(i18n.SalesOrderProblems, i18n.SalesOrderDeliverRefused, prob, m))
}

// salesDeliveryOf is the delivery the form sent: its date and the lines with a
// quantity, each by the item's number and unit sent beside it, checked
// before the API is called; sent are the item numbers of the body's
// items, in its order.
func salesDeliveryOf(r *http.Request) (*deliveryTyped, *gen.SalesDeliveryCreate, []int32) {
	t := &deliveryTyped{date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate)), quantities: map[int32]string{}, errs: map[int32]i18n.Key{}}
	body := &gen.SalesDeliveryCreate{}
	body.DeliveryDate, t.dateErr = requiredDate(t.date)
	items, units, quantities := r.PostForm[ui.FieldDeliveryItem], r.PostForm[ui.FieldDeliveryUnit], r.PostForm[ui.FieldDeliveryQuantity]
	var sent []int32
	for i, v := range items {
		no, err := strconv.ParseInt(v, 10, 32)
		if err != nil || i >= len(units) || i >= len(quantities) {
			// Not the page's form: its lines are rendered from the order.
			t.linesErr = i18n.SalesOrderDeliverNone
			return t, body, nil
		}
		q := strings.TrimSpace(quantities[i])
		t.quantities[int32(no)] = q
		switch {
		case q == "":
			continue
		case !deliveryQuantity.MatchString(q) || strings.Trim(q, "0.") == "":
			t.errs[int32(no)] = i18n.SalesOrderDeliverQuantityInvalid
			continue
		}
		body.Items = append(body.Items, gen.SalesDeliveryItemCreate{ItemNo: int32(no), Quantity: gen.Quantity{Value: q, Unit: units[i]}})
		sent = append(sent, int32(no))
	}
	if len(body.Items) == 0 && len(t.errs) == 0 {
		t.linesErr = i18n.SalesOrderDeliverNone
	}
	return t, body, sent
}
