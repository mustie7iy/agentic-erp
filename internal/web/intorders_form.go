package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An internal order's forms (batch 121, lane intorders; ADR-0064 §3; SAP
// KO22, KO24, KO26-light, KO02's settlement rule): its budget
// (updateInternalOrderBudget), a supplement or return of it
// (createInternalOrderBudgetChange) and a transfer of some of it to
// another order (createInternalOrderBudgetTransfer), each at the budget's
// version (If-Match: the budget's ETag), and its settlement rule
// (updateInternalOrderSettlementRule) at the order's version. Each form
// reads what it changes, whose ETag it keeps when it is refused, so a
// change made meanwhile is refused (412) rather than overwritten unseen,
// and the order's company's currency its amounts are in. A person without
// the form's permission is told so with 403, reading nothing more (GET
// and POST alike). Amounts are read as typed in the person's locale,
// without a sign and with at most the currency's digits (ADR-0005); the
// workspace adds, compares and rounds nothing, and budgets are no
// postings.

// intOrderBase is what an order's form reads before it is drawn or sent:
// the order's code, name and company, the currency of its amounts and
// its digits, the ETag of what it changes, and the budget itself (nil
// for the rule's form).
type intOrderBase struct {
	code, name, currency, etag string
	digits                     int
	company                    uuid.UUID
	budget                     *gen.InternalOrderBudget
}

// intOrderSent is what the person sent on an order's form: the values by
// field, what is wrong with each, the annual budgets' lines, the ETag
// the form was opened at, and its key when the screen's own checks
// refused it (nothing was sent under it, so the form keeps it; "" after
// the API's refusal, which the API keeps under the key it was sent).
type intOrderSent struct {
	by     me // who sent it: what was picked is found under their lookup permissions
	values map[string]string
	errs   map[string]i18n.Key
	lines  []ui.IntOrderYearLine
	etag   string
	key    string
}

// intOrderFormKind tells one of an order's forms from another: its
// segment, the permission it needs, its title and the title of its
// refusal, its view, whether it reads the rule rather than the budget,
// the values it opens with, how what was sent becomes its write (false:
// what is wrong is on the form), and the word its done notice is.
type intOrderFormKind struct {
	segment, perm, op, done string
	title, refused          i18n.Key
	view                    func(ui.Shell, ui.IntOrderForm) templ.Component
	rule                    bool
	fresh                   func(loc i18n.Locale, b intOrderBase) intOrderSent
	send                    func(s *Server, r *http.Request, b intOrderBase, t *intOrderSent, id uuid.UUID, ifMatch, key string) (any, error, bool)
	success                 func(res any) bool
}

// intOrderForms are an order's forms.
var intOrderForms = []intOrderFormKind{
	{segment: ui.IntOrderBudget, perm: permIntOrderBudget, op: "updateInternalOrderBudget", done: "budget", title: i18n.IntOrderSetBudget,
		refused: i18n.IntOrderBudgetSendRefused, view: ui.IntOrderSetBudget, fresh: intOrderBudgetFresh, send: (*Server).intOrderSendBudget,
		success: func(res any) bool { _, ok := res.(*gen.UpdateInternalOrderBudgetOKHeaders); return ok }},
	{segment: ui.IntOrderBudgetChange, perm: permIntOrderBudget, op: "createInternalOrderBudgetChange", done: "changed",
		title: i18n.IntOrderChangeBudget, refused: i18n.IntOrderChangeRefused, view: ui.IntOrderChangeBudget, fresh: intOrderBlank,
		send:    (*Server).intOrderSendChange,
		success: func(res any) bool { _, ok := res.(*gen.InternalOrderBudgetChangeHeaders); return ok }},
	{segment: ui.IntOrderTransfer, perm: permIntOrderBudget, op: "createInternalOrderBudgetTransfer", done: "transferred",
		title: i18n.IntOrderTransferBudget, refused: i18n.IntOrderTransferRefused, view: ui.IntOrderTransferBudget, fresh: intOrderBlank,
		send:    (*Server).intOrderSendTransfer,
		success: func(res any) bool { _, ok := res.(*gen.InternalOrderBudgetTransferHeaders); return ok }},
	{segment: ui.IntOrderRule, perm: permIntOrderWrite, op: "updateInternalOrderSettlementRule", done: "rule", title: i18n.IntOrderSetRule,
		refused: i18n.IntOrderRuleSendRefused, view: ui.IntOrderSetRule, rule: true, fresh: intOrderBlank, send: (*Server).intOrderSendRule,
		success: func(res any) bool { _, ok := res.(*gen.UpdateInternalOrderSettlementRuleOKHeaders); return ok }},
}

// intOrderBlank is a form that opens empty.
func intOrderBlank(i18n.Locale, intOrderBase) intOrderSent { return intOrderSent{} }

// shell is the form's page in the order's module.
func (k intOrderFormKind) shell(s *Server, p *person, m me) ui.Shell {
	return s.page(k.title, ui.InternalOrdersPath, p, m)
}

// barred answers a person without the form's permission with its page
// that says so (403), reading nothing more; false when they may use it.
func (k intOrderFormKind) barred(s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) bool {
	if m.may(k.perm) {
		return false
	}
	s.render(w, r, http.StatusForbidden, k.view(k.shell(s, p, m), ui.IntOrderForm{Order: intOrderPath(id), Barred: true}))
	return true
}

// read reads what the form changes: the budget, or the settlement rule.
// ok is false when the answer is already written: not found, or the
// refusal on a page of its own with the way back to the order.
func (k intOrderFormKind) read(s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (intOrderBase, bool) {
	ctx, op := r.Context(), "getInternalOrderBudget"
	var res any
	var err error
	if k.rule {
		op = "getInternalOrderSettlementRule"
		res, err = s.API.GetInternalOrderSettlementRule(ctx, gen.GetInternalOrderSettlementRuleParams{ID: id})
	} else {
		res, err = s.API.GetInternalOrderBudget(ctx, gen.GetInternalOrderBudgetParams{ID: id})
	}
	switch got := res.(type) {
	case *gen.InternalOrderSettlementRuleHeaders:
		o := got.Response
		return intOrderBase{code: o.InternalOrderCode, name: o.InternalOrderName, company: o.LegalEntityID,
			etag: got.ETag.Or(etag.Format(o.Version))}, true
	case *gen.InternalOrderBudgetHeaders:
		b := got.Response
		return intOrderBase{code: b.InternalOrderCode, name: b.InternalOrderName, company: b.LegalEntityID, currency: b.Actual.Currency,
			digits: decimals(b.Actual.Amount), etag: got.ETag.Or(etag.Format(b.Version)), budget: &b}, true
	}
	s.unread(w, r, p, m, unreadable{op: op, res: res, err: err, title: k.title, nav: ui.InternalOrdersPath, heading: k.refused,
		backText: i18n.IntOrderBack})
	return intOrderBase{}, false
}

// show renders the form with status: with what was sent, at the ETag it
// was opened at when it was sent, its key kept when the screen's checks
// refused it (a new one otherwise), and the API's refusal.
func (k intOrderFormKind) show(s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, b intOrderBase, status int,
	t intOrderSent, refused *ui.Refusal) {
	f := ui.IntOrderForm{Order: intOrderPath(id), Code: b.code, Name: b.name, Action: intOrderPath(id) + "/" + k.segment, CSRF: p.CSRF, ETag: b.etag,
		Key: keptOrNew(t.key), Currency: b.currency, Values: t.values, Errors: t.errs, Lines: t.lines, Refusal: refused,
		Picks: s.intOrderPicks(r.Context(), m, b.company, k.rule)}
	if t.etag != "" {
		f.ETag = t.etag
	}
	if !k.rule { // the annual budgets' lines, two more than typed for a year to add
		f.Lines = append(f.Lines, ui.IntOrderYearLine{}, ui.IntOrderYearLine{})
	}
	s.render(w, r, status, k.view(k.shell(s, p, m), f))
}

// intOrderFormOf is the form's page.
func (s *Server) intOrderFormOf(k intOrderFormKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok || k.barred(s, w, r, p, m, id) {
			return
		}
		if b, ok := k.read(s, w, r, p, m, id); ok {
			loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
			k.show(s, w, r, p, m, id, b, http.StatusOK, k.fresh(loc, b), nil)
		}
	}
}

// intOrderSendOf sends the form: done, the order's page says so; not
// valid or refused, the form is drawn again, fresh from the API, with
// the refusal and what was typed.
func (s *Server) intOrderSendOf(k intOrderFormKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, intOrderPath(id)+"/"+k.segment, i18n.IntOrderBackTo)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok || k.barred(s, w, r, p, m, id) {
			return
		}
		b, ok := k.read(s, w, r, p, m, id)
		if !ok {
			return
		}
		t := intOrderSent{by: m, values: map[string]string{}, errs: map[string]i18n.Key{}, etag: ifMatch}
		res, err, sent := k.send(s, r, b, &t, id, ifMatch, key)
		if !sent {
			t.key = key
			k.show(s, w, r, p, m, id, b, http.StatusUnprocessableEntity, t, nil)
			return
		}
		if k.success(res) {
			http.Redirect(w, r, intOrderPath(id)+"?done="+k.done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, k.op, res, err); show {
			if b, ok = k.read(s, w, r, p, m, id); ok {
				k.show(s, w, r, p, m, id, b, int(prob.Status), t, explainIn(i18n.IntOrderProblems, k.refused, prob, m))
			}
		}
	}
}

// typed is the field as sent, its spaces trimmed, kept to be drawn again.
func (t *intOrderSent) typed(r *http.Request, name string) string {
	v := strings.TrimSpace(r.PostForm.Get(name))
	t.values[name] = v
	return v
}

// amount is the amount field as the API takes it, in the currency's
// digits; what is wrong with it is said on the field.
func (t *intOrderSent) amount(r *http.Request, b intOrderBase) gen.Money {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	typed := t.typed(r, ui.FieldIntOrderAmount)
	if typed == "" {
		t.errs[ui.FieldIntOrderAmount] = i18n.IntOrderAmountNeeded
		return gen.Money{}
	}
	a, wrong := amountBound(loc, typed, b.digits)
	if wrong != "" {
		t.errs[ui.FieldIntOrderAmount] = i18n.IntOrderAmountInvalid
	}
	return gen.Money{Amount: a.Value, Currency: b.currency}
}

// year is a change's optional fiscal year.
func (t *intOrderSent) year(r *http.Request) gen.OptInt32 {
	year, wrong := numberIn(t.typed(r, ui.FieldIntOrderYear), 1900, 2999, i18n.IntOrderYearInvalid)
	if wrong != "" {
		t.errs[ui.FieldIntOrderYear] = wrong
	}
	if year == 0 {
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(year)
}

// intOrderSendChange supplements the budget or returns some of it.
func (s *Server) intOrderSendChange(r *http.Request, b intOrderBase, t *intOrderSent, id uuid.UUID, ifMatch, key string) (any, error, bool) {
	body := gen.InternalOrderBudgetChangeCreate{Kind: t.typed(r, ui.FieldIntOrderKind), Amount: t.amount(r, b), FiscalYear: t.year(r),
		Text: optional(t.typed(r, ui.FieldIntOrderText))}
	if body.Kind != ui.IntOrderSupplement && body.Kind != ui.IntOrderReturn {
		t.errs[ui.FieldIntOrderKind] = i18n.IntOrderKindNeeded
	}
	if len(t.errs) > 0 {
		return nil, nil, false
	}
	res, err := s.API.CreateInternalOrderBudgetChange(r.Context(), &body, gen.CreateInternalOrderBudgetChangeParams{ID: id, IfMatch: ifMatch,
		IdempotencyKey: key})
	return res, err, true
}

// intOrderSendTransfer transfers some of the budget to the order of the
// company with the code typed, looked up before the API is called.
func (s *Server) intOrderSendTransfer(r *http.Request, b intOrderBase, t *intOrderSent, id uuid.UUID, ifMatch, key string) (any, error, bool) {
	ctx := r.Context()
	code := strings.ToUpper(t.typed(r, ui.FieldIntOrderTarget))
	t.values[ui.FieldIntOrderTarget] = code
	body := gen.InternalOrderBudgetTransferCreate{Amount: t.amount(r, b), FiscalYear: t.year(r), Text: optional(t.typed(r, ui.FieldIntOrderText))}
	if code == "" {
		t.errs[ui.FieldIntOrderTarget] = i18n.IntOrderTargetNeeded
	} else {
		body.ReceivingInternalOrderID = s.intOrderByCode(ctx, t.by, b.company, code, t.errs)
	}
	if len(t.errs) > 0 {
		return nil, nil, false
	}
	res, err := s.API.CreateInternalOrderBudgetTransfer(ctx, &body, gen.CreateInternalOrderBudgetTransferParams{ID: id, IfMatch: ifMatch,
		IdempotencyKey: key})
	return res, err, true
}

// intOrderByCode is the id of the company's order of the code: for a
// person who reads the orders' pick list the entry of it, whatever its
// status (pickedBy as a filter's: the list flags an order not released,
// and a budget moves to one all the same, as the API judges), else the
// order found by the orders' own read; a code no order has, or a lookup
// that failed, is said on the field (uuid.Nil).
func (s *Server) intOrderByCode(ctx context.Context, m me, company uuid.UUID, code string, errs map[string]i18n.Key) uuid.UUID {
	find, picks := s.pickedBy(ctx, m, ui.LookupInternalOrder, company, true)
	if !picks {
		find = finderOf(s, ctx, "internal order", func(code string) (any, error) {
			return s.API.ListInternalOrders(ctx, gen.ListInternalOrdersParams{LegalEntityID: gen.NewOptUUID(company), Code: gen.NewOptString(code)})
		}, func(p *gen.InternalOrderPage) ([]gen.InternalOrder, bool) { return p.Items, false }, func(o gen.InternalOrder) uuid.UUID { return o.ID })
	}
	id, known, why := find(code)
	switch {
	case why != "":
		errs[ui.FieldIntOrderTarget] = why
	case !known:
		errs[ui.FieldIntOrderTarget] = i18n.IntOrderTargetUnknown
	}
	return id
}

// intOrderSendRule sets the settlement rule's receiver: the company's
// cost center with the code typed, looked up before the API is called.
func (s *Server) intOrderSendRule(r *http.Request, b intOrderBase, t *intOrderSent, id uuid.UUID, ifMatch, key string) (any, error, bool) {
	ctx := r.Context()
	code := strings.ToUpper(t.typed(r, ui.FieldIntOrderCenter))
	t.values[ui.FieldIntOrderCenter] = code
	if code == "" {
		t.errs[ui.FieldIntOrderCenter] = i18n.IntOrderReceiverNeeded
		return nil, nil, false
	}
	center := s.intOrderPickedCenter(ctx, t.by, b.company, code, t.errs)
	if len(t.errs) > 0 {
		return nil, nil, false
	}
	res, err := s.API.UpdateInternalOrderSettlementRule(ctx, &gen.InternalOrderSettlementRuleUpdate{ReceiverCostCenterID: center},
		gen.UpdateInternalOrderSettlementRuleParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	return res, err, true
}
