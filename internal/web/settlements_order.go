package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An internal order's settlements (ADR-0064 §3, T60e, T60i): their list,
// the latest first, with the reversal of the latest in force, and the
// form that settles the order up to a period. A settlement posts one
// journal entry, dated the period's last day, that moves the order's
// unsettled costs to the receiver of its settlement rule; its reversal
// reverses that entry on its own date. Both send the order's ETag as
// If-Match: a rule replaced since the page was read is refused (412),
// never settled to a receiver the person did not see.

// settleOrderRead reads the order a settlement page is about, with its
// ETag; ok is false when the answer was written instead (not found, the
// API's refusal or failure).
func (s *Server) settleOrderRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.InternalOrder, string, bool) {
	res, err := s.API.GetInternalOrder(r.Context(), gen.GetInternalOrderParams{ID: id})
	if got, ok := res.(*gen.GetInternalOrderOKHeaders); ok {
		return got.Response, got.ETag.Or(""), true
	}
	s.settleReadRefused(w, r, p, m, "getInternalOrder", res, err, settleBack{i18n.SettleOrderTitle, i18n.SettleOrderRefusedTitle, ui.InternalOrdersPath,
		i18n.IntOrderNav})
	return gen.InternalOrder{}, "", false
}

// settleBack is a page the lane reads a document for: its title, the
// title of the read's refusal, and the list it goes back to.
type settleBack struct {
	title, refused i18n.Key
	list           string
	listText       i18n.Key
}

// settleReadRefused answers a document's read that failed: not found, or
// the API's refusal on a page of its own with the way back to the list,
// or its failure (apiFailed).
func (s *Server) settleReadRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, b settleBack) {
	prob, show := s.refusal(w, r, p, op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(b.title, b.list, p, m), b.refused, b.list, b.listText,
			*explainIn(i18n.SettleProblems, b.refused, prob, m)))
	}
}

// settleOrderList is an order's settlements, with what was just done.
func (s *Server) settleOrderList(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSettlements(w, r, p, m, id, http.StatusOK, ui.SettleOrderPage{Done: settleDone[r.URL.Query().Get("done")]})
}

// showSettlements renders the order's settlements with status: the
// order, a page of its settlements, the way to settle a released order
// and to reverse its latest settlement in force for a person who may.
// The list's refusal is said in its place; the order's is the page's.
func (s *Server) showSettlements(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, page ui.SettleOrderPage) {
	order, tag, ok := s.settleOrderRead(w, r, p, m, id)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	page.Order = settleOrderOf(order)
	may := m.may(permSettlePost) && order.Status == "released"
	if may {
		page.Settle = ui.IntOrderSettlePath(page.Order.ID)
	}
	params := gen.ListInternalOrderSettlementsParams{ID: id, PageSize: gen.NewOptInt32(settlePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListInternalOrderSettlements(ctx, params)
	got, isPage := res.(*gen.InternalOrderSettlementPage)
	if !isPage {
		prob, show := s.refusal(w, r, p, "listInternalOrderSettlements", res, err)
		if !show {
			return
		}
		page.ListRefusal = explainIn(i18n.SettleProblems, i18n.SettleListRefusedTitle, prob, m)
		if status == http.StatusOK {
			status = int(prob.Status)
		}
	} else {
		page.Rows = s.settleRows(ctx, p, m, got.Items)
		page.More = nextList(func(v url.Values) string { return ui.IntOrderSettlementsFor(page.Order.ID, v) }, q, got.NextPageToken)
		if may && q.Get(ui.FieldPage) == "" {
			page.Reverse = settleReverseAction(p, order, tag, got.Items)
		}
	}
	s.render(w, r, status, ui.SettleOrderSettlements(s.page(i18n.SettleOrderTitle, ui.InternalOrdersPath, p, m), page))
}

// settleReverseAction is the reversal of the order's latest settlement in
// force, the first not reversed of the latest first (the API reverses no
// other), with a fresh idempotency key; nil when every one is reversed.
func settleReverseAction(p *person, order gen.InternalOrder, tag string, items []gen.InternalOrderSettlement) *ui.SettleAction {
	for _, it := range items {
		if !it.ReversalJournalEntryID.Set {
			return &ui.SettleAction{Action: ui.SettlementReversePath(order.ID.String(), it.ID.String()), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
				Entry: it.JournalEntryNumber}
		}
	}
	return nil
}

// settleRows are a page of settlements, who settled each by name, their entries linked for a person who may read entries.
func (s *Server) settleRows(ctx context.Context, p *person, m me, items []gen.InternalOrderSettlement) []ui.SettleRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.CreatedBy)
	}
	names := s.names(ctx, p, ids)
	out := make([]ui.SettleRow, 0, len(items))
	for _, it := range items {
		row := ui.SettleRow{Year: it.FiscalYear, Period: it.FiscalPeriod, Accounts: it.AccountCount, Posted: it.PostingDate, At: it.CreatedAt,
			Receiver: it.ReceiverCostCenterCode, Amount: moneyOf(it.Amount), Entry: *settleEntryOf(m, it.JournalEntryID, it.JournalEntryNumber),
			By: names[it.CreatedBy], ReversedAt: instantOf(it.ReversedAt)}
		if e, ok := it.ReversalJournalEntryID.Get(); ok {
			row.Reversal = settleEntryOf(m, e, it.ReversalJournalEntryNumber.Or(""))
		}
		out = append(out, row)
	}
	return out
}

// settleReverse reverses one of the order's settlements: done, the
// settlements say so; refused, they are read again and say why, the
// reversal offered with a fresh key.
func (s *Server) settleReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	settlement, serr := uuid.Parse(r.PathValue("settlement"))
	if err != nil || serr != nil {
		s.notFound(w, r)
		return
	}
	back := ui.IntOrderSettlementsPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.SettleOrderTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReverseInternalOrderSettlement(r.Context(), gen.ReverseInternalOrderSettlementParams{ID: id, SettlementID: settlement,
		IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.InternalOrderSettlementHeaders); ok {
		http.Redirect(w, r, back+"?done=reversed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "reverseInternalOrderSettlement", res, err)
	if !show {
		return
	}
	s.showSettlements(w, r, p, m, id, int(prob.Status),
		ui.SettleOrderPage{Refusal: explainIn(i18n.SettleProblems, i18n.SettleReverseRefusedTitle, prob, m)})
}

// settleBarred answers a person who may not settle with no form, and
// says so; it reports whether it did. Nothing but the person is read.
func (s *Server) settleBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permSettlePost) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.SettleFormPage(s.page(i18n.SettleFormTitle, ui.InternalOrdersPath, p, m), ui.SettleForm{Barred: true}))
	return true
}

// settleNew is the form that settles the order, its fiscal year the
// company's year today.
func (s *Server) settleNew(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.settleBarred(w, r, p, m) {
		return
	}
	order, tag, ok := s.settleOrderRead(w, r, p, m, id)
	if !ok {
		return
	}
	f := ui.SettleForm{Order: settleOrderOf(order), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Year: s.year(r.Context(), m, order.LegalEntityID.String())}
	f.Picks = s.periodPicks(r.Context(), m, order.LegalEntityID.String(), "", nil)
	s.render(w, r, http.StatusOK, ui.SettleFormPage(s.page(i18n.SettleFormTitle, ui.InternalOrdersPath, p, m), f))
}

// settleOrder settles the order up to the period typed
// (settleInternalOrder): done, its settlements say what was posted, or
// that nothing was unsettled; a year or period that is not one is said on
// its field with the form's key and ETag kept; refused, the form says why
// with what was typed, a fresh key and the order's ETag read again.
func (s *Server) settleOrder(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.IntOrderSettlePath(id.String()), i18n.SettleFormTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.settleBarred(w, r, p, m) {
		return
	}
	f := ui.SettleForm{CSRF: p.CSRF, ETag: ifMatch, Key: key, Year: strings.TrimSpace(r.PostForm.Get(ui.FieldYear)),
		Period: strings.TrimSpace(r.PostForm.Get(ui.FieldPeriod))}
	var year, period int32
	if year, period, f.YearError, f.PeriodError = settlePeriodOf(f.Year, f.Period); f.YearError != "" || f.PeriodError != "" {
		s.showSettleForm(w, r, p, m, id, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.SettleInternalOrder(r.Context(), &gen.InternalOrderSettle{FiscalYear: year, FiscalPeriod: period},
		gen.SettleInternalOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.InternalOrderSettlementResultHeaders); ok {
		done := "nothing"
		if got.Response.Settled {
			done = "settled"
		}
		http.Redirect(w, r, ui.IntOrderSettlementsPath(id.String())+"?done="+done, http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "settleInternalOrder", res, err)
	if !show {
		return
	}
	f.Refusal, f.Key, f.ETag = explainIn(i18n.SettleProblems, i18n.SettleRefusedTitle, prob, m), uuid.NewString(), ""
	s.showSettleForm(w, r, p, m, id, int(prob.Status), f)
}

// showSettleForm renders the form with status, the order read for its
// header; a form without an ETag takes the order's as read.
func (s *Server) showSettleForm(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, f ui.SettleForm) {
	order, tag, ok := s.settleOrderRead(w, r, p, m, id)
	if !ok {
		return
	}
	f.Order, f.Picks = settleOrderOf(order), s.periodPicks(r.Context(), m, order.LegalEntityID.String(), "", nil)
	if f.ETag == "" {
		f.ETag = tag
	}
	s.render(w, r, status, ui.SettleFormPage(s.page(i18n.SettleFormTitle, ui.InternalOrdersPath, p, m), f))
}
