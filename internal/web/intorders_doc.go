package web

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An internal order's page (getInternalOrder; batch 121, lane intorders;
// SAP KO03, KO23-light, KOB1-light): its facts, its budget against its
// actual costs (getInternalOrderBudget), its settlement rule
// (getInternalOrderSettlementRule), its actual costs by account and
// period in a fiscal year (listInternalOrderBalances) and its budget's
// changes (listInternalOrderBudgetChanges): six reads with who the
// person is, each refused in its own place, so a person without
// ledger.entry.read (which the budget's and the costs' actual amounts
// need) still sees the order. By its status and the person's
// permissions it offers the release, the close, the budget's and the
// rule's forms, and the lane settlements' pages that settle it.

// intOrderDone is the notice of what was just done, by the address's
// word.
var intOrderDone = map[string]i18n.Key{"created": i18n.IntOrderDoneCreated, "released": i18n.IntOrderDoneReleased,
	"closed": i18n.IntOrderDoneClosed, "budget": i18n.IntOrderDoneBudget, "changed": i18n.IntOrderDoneChanged,
	"transferred": i18n.IntOrderDoneTransferred, "rule": i18n.IntOrderDoneRule}

// The open enumerations of the budget the pages name: where the actual
// stands against the availability control, and a change's kind.
var (
	intOrderAvailability = map[string]i18n.Key{"within": i18n.IntOrderWithin, "above_warning": i18n.IntOrderAboveWarning,
		"above_refusal": i18n.IntOrderAboveRefusal}
	intOrderChangeKinds = map[string]i18n.Key{"original": i18n.IntOrderKindOriginal, "set": i18n.IntOrderKindOriginal,
		"supplement": i18n.IntOrderKindSupplement, "return": i18n.IntOrderKindReturn, "transfer_out": i18n.IntOrderKindTransferOut,
		"transfer_in": i18n.IntOrderKindTransferIn}
)

// intOrderListSize is how many of an order's actual costs or budget
// changes its page shows at a time.
const intOrderListSize = 25

// intOrderDoc is an internal order's page.
func (s *Server) intOrderDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showIntOrder(w, r, p, m, id, http.StatusOK, nil)
}

// readIntOrder reads the order and its ETag. ok is false when the answer
// is already written: not found, or the refusal on a page of its own with
// the way back to the list.
func (s *Server) readIntOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.InternalOrder, string, bool) {
	res, err := s.API.GetInternalOrder(r.Context(), gen.GetInternalOrderParams{ID: id})
	got, ok := res.(*gen.GetInternalOrderOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getInternalOrder", res: res, err: err, title: i18n.IntOrderDocTitle, nav: ui.InternalOrdersPath,
			heading: i18n.IntOrderDocRefused, backText: i18n.IntOrderBack})
		return gen.InternalOrder{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// showIntOrder reads the order and renders its page with status: its
// actions fresh (the order's current ETag, new idempotency keys), and the
// API's refusal of what was asked.
func (s *Server) showIntOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	o, tag, ok := s.readIntOrder(w, r, p, m, id)
	if !ok {
		return
	}
	op := intOrderPageOf(o, m, p, tag)
	op.Done, op.Refusal = intOrderDone[r.URL.Query().Get("done")], refused
	if op.Year = r.URL.Query().Get(ui.FieldYear); op.Year == "" {
		op.Year = s.year(r.Context(), m, o.LegalEntityID.String())
	}
	if s.intOrderBudgetOf(w, r, p, m, id, &op) && s.intOrderRuleOf(w, r, p, m, id, &op) && s.intOrderBalancesOf(w, r, p, m, id, &op) &&
		s.intOrderChangesOf(w, r, p, m, id, &op) {
		s.render(w, r, status, ui.IntOrder(s.page(i18n.IntOrderDocTitle, ui.InternalOrdersPath, p, m), op))
	}
}

// intOrderPageOf is the order as its page shows it, with the actions and
// forms the person may use in its status: release a created order, close
// a released one and settle it, and change its budget and settlement
// rule while it is not closed.
func intOrderPageOf(o gen.InternalOrder, m me, p *person, tag string) ui.IntOrderPage {
	path := intOrderPath(o.ID)
	op := ui.IntOrderPage{Code: o.Code, Name: o.Name, Center: o.ResponsibleCostCenterCode, Type: o.OrderType.Or(""),
		Status: labelOf(intOrderStatuses, o.Status), State: o.Status, Created: o.CreatedAt, Path: path, Settlements: ui.IntOrderSettlementsPath(o.ID.String()),
		CenterPath: centerLink(m, o.ResponsibleCostCenterID)}
	action := func(segment string) *ui.IntOrderAction {
		return &ui.IntOrderAction{Action: path + "/" + segment, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if o.Status == "created" && m.may(permIntOrderRelease) {
		op.Release = action(ui.IntOrderRelease)
	}
	if o.Status == "released" && m.may(permSettlePost) {
		op.Close, op.Settle = action(ui.IntOrderClose), ui.IntOrderSettlePath(o.ID.String())
	}
	if o.Status == "closed" {
		return op
	}
	if m.may(permIntOrderBudget) {
		op.SetBudget, op.ChangeBudget, op.Transfer = path+"/"+ui.IntOrderBudget, path+"/"+ui.IntOrderBudgetChange, path+"/"+ui.IntOrderTransfer
	}
	if m.may(permIntOrderWrite) {
		op.SetRule = path + "/" + ui.IntOrderRule
	}
	return op
}

// intOrderBudgetOf reads the order's budget into its page; refused, the
// refusal takes its place. ok is false when the answer was written
// instead.
func (s *Server) intOrderBudgetOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op *ui.IntOrderPage) bool {
	res, err := s.API.GetInternalOrderBudget(r.Context(), gen.GetInternalOrderBudgetParams{ID: id})
	got, ok := res.(*gen.InternalOrderBudgetHeaders)
	if !ok {
		op.BudgetError, ok = s.inPlace(w, r, p, m, i18n.IntOrderProblems, "getInternalOrderBudget", res, err, i18n.IntOrderBudgetRefused, "budget-refusal")
		return ok
	}
	op.Budget = intOrderFiguresOf(got.Response)
	return true
}

// intOrderFiguresOf are the budget's figures as the API gave them.
func intOrderFiguresOf(b gen.InternalOrderBudget) *ui.IntOrderFigures {
	f := &ui.IntOrderFigures{Budget: optionalMoneyOf(b.Budget), Original: optionalMoneyOf(b.Original), Supplements: optionalMoneyOf(b.Supplements),
		Returns: optionalMoneyOf(b.Returns), TransfersIn: optionalMoneyOf(b.TransfersIn), TransfersOut: optionalMoneyOf(b.TransfersOut),
		Remaining: optionalMoneyOf(b.Remaining), Actual: moneyOf(b.Actual), Consumed: b.ConsumedPercent.Or(""), Exceeded: b.Exceeded}
	if c, ok := b.AvailabilityControl.Get(); ok {
		f.Warn, f.Refuse = percentText(c.WarnPercent), percentText(c.RefusePercent)
	}
	f.Availability, f.State = intOrderAvailabilityOf(b.Availability)
	for _, y := range b.AnnualBudgets {
		year := ui.IntOrderYear{Year: y.FiscalYear, Budget: moneyOf(y.Budget), Actual: moneyOf(y.Actual), Remaining: moneyOf(y.Remaining),
			Consumed: y.ConsumedPercent.Or(""), Exceeded: y.Exceeded}
		year.Availability, year.State = intOrderAvailabilityOf(y.Availability)
		f.Years = append(f.Years, year)
	}
	return f
}

// percentText is a limit the API may leave out, as written.
func percentText(v gen.OptInt32) string {
	if n, ok := v.Get(); ok {
		return strconv.FormatInt(int64(n), 10)
	}
	return ""
}

// intOrderAvailabilityOf is where the actual stands against the
// availability control, in words and by the API's value; nil without
// one.
func intOrderAvailabilityOf(v gen.OptString) (*ui.Label, string) {
	a, ok := v.Get()
	if !ok {
		return nil, ""
	}
	l := labelOf(intOrderAvailability, a)
	return &l, a
}

// intOrderRuleOf reads the order's settlement rule into its page;
// refused, the refusal takes its place. ok is false when the answer was
// written instead.
func (s *Server) intOrderRuleOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op *ui.IntOrderPage) bool {
	res, err := s.API.GetInternalOrderSettlementRule(r.Context(), gen.GetInternalOrderSettlementRuleParams{ID: id})
	got, ok := res.(*gen.InternalOrderSettlementRuleHeaders)
	if !ok {
		op.RuleError, ok = s.inPlace(w, r, p, m, i18n.IntOrderProblems, "getInternalOrderSettlementRule", res, err, i18n.IntOrderRuleRefused, "rule-refusal")
		return ok
	}
	op.Receiver = got.Response.ReceiverCostCenterCode.Or("")
	if receiver, set := got.Response.ReceiverCostCenterID.Get(); set {
		op.ReceiverPath = centerLink(m, receiver)
	}
	return true
}

// intOrderBalancesOf reads a page of the order's actual costs in the
// fiscal year the page holds (the address's, else the year of the
// order's company's date today: a filter shown on the page, today.go's
// year, set by the caller) into its page; a year that is not one is said
// on its field, and a refusal takes the costs' place. ok is false when
// the answer was written instead.
func (s *Server) intOrderBalancesOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op *ui.IntOrderPage) bool {
	q := r.URL.Query()
	year, wrong := numberIn(op.Year, 1900, 2999, i18n.IntOrderYearInvalid)
	if wrong != "" {
		op.YearError = wrong
		return true
	}
	res, err := s.API.ListInternalOrderBalances(r.Context(), gen.ListInternalOrderBalancesParams{InternalOrderID: id, FiscalYear: year,
		PageSize: gen.NewOptInt32(intOrderListSize), PageToken: optional(q.Get(ui.FieldIntOrderBalances))})
	page, ok := res.(*gen.InternalOrderBalancePage)
	if !ok {
		op.BalancesError, ok = s.inPlace(w, r, p, m, i18n.IntOrderProblems, "listInternalOrderBalances", res, err, i18n.IntOrderActualRefused,
			"balances-refusal")
		return ok
	}
	for _, b := range page.Items {
		op.Balances = append(op.Balances, ui.IntOrderBalance{Account: b.AccountNumber, Name: b.AccountName, Period: b.FiscalPeriod,
			Debit: moneyOf(b.Debit), Credit: moneyOf(b.Credit), Balance: moneyOf(b.Balance)})
	}
	op.Totals = []ui.Money{moneyOf(page.Totals.Debit), moneyOf(page.Totals.Credit), moneyOf(page.Totals.Balance)}
	op.BalancesMore = intOrderMore(op.Path, q, ui.FieldIntOrderBalances, page.NextPageToken)
	return true
}

// intOrderMore is the order's page with the next page of one of its
// lists, the rest of the address kept but what was just done; "" on the
// last page.
func intOrderMore(path string, q url.Values, field string, token gen.OptString) string {
	next, ok := token.Get()
	if !ok {
		return ""
	}
	return path + "?" + with(without(q, "done"), field, next).Encode()
}

// intOrderChangesOf reads a page of the budget's changes, the latest
// first, into the order's page; refused, the refusal takes their place.
// ok is false when the answer was written instead.
func (s *Server) intOrderChangesOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op *ui.IntOrderPage) bool {
	q := r.URL.Query()
	res, err := s.API.ListInternalOrderBudgetChanges(r.Context(), gen.ListInternalOrderBudgetChangesParams{ID: id,
		PageSize: gen.NewOptInt32(intOrderListSize), PageToken: optional(q.Get(ui.FieldIntOrderChanges))})
	page, ok := res.(*gen.InternalOrderBudgetChangePage)
	if !ok {
		op.ChangesError, ok = s.inPlace(w, r, p, m, i18n.IntOrderProblems, "listInternalOrderBudgetChanges", res, err, i18n.IntOrderChangesRefused,
			"changes-refusal")
		return ok
	}
	for _, c := range page.Items {
		v := ui.IntOrderChange{Version: c.Version, Kind: labelOf(intOrderChangeKinds, c.Kind), Year: c.FiscalYear.Or(0), Change: moneyOf(c.Change),
			Budget: moneyOf(c.Budget), Before: optionalMoneyOf(c.BudgetBefore), Counterpart: c.CounterpartInternalOrderCode.Or(""),
			Text: c.Text.Or(""), At: c.CreatedAt}
		if other, ok := c.CounterpartInternalOrderID.Get(); ok {
			v.CounterpartPath = intOrderPath(other)
		}
		op.Changes = append(op.Changes, v)
	}
	op.ChangesMore = intOrderMore(op.Path, q, ui.FieldIntOrderChanges, page.NextPageToken)
	return true
}
