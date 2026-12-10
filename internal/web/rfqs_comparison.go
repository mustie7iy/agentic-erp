package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The comparison of a request's quotations and its award
// (getRfqComparison, awardRfq, ADR-0069 §7; batch 118). The comparison is
// the API's, computed on each read: its order of the suppliers, its
// ranks, each quotation's total in its own currency and converted into
// the company's at the rate the API names, the lowest amount of each
// item and the mark on every price at it. The page shows them as
// returned: it computes, converts, ranks and adds nothing, and amounts of
// different currencies are never put together. The award is offered to a
// person who may award (advisory, ADR-0052 §7) while the request is
// published and the API ranks a quotation: a real form with the
// request's ETag as If-Match (read with getRfq: the comparison carries no
// version) and its own idempotency key. It is human-only: it commits the
// company to a supplier. What an award creates, a draft contract or a
// draft purchase order, is the request's page's to show and link.

// rfqTargets are what an award creates, in words.
var rfqTargets = map[string]i18n.Key{ui.RfqToContract: i18n.RfqAwardToContract, ui.RfqToOrder: i18n.RfqAwardToOrder}

// rfqAward is an award as typed: the quotation, what it creates, the
// contract's validity and the reason, and what is wrong with each field
// by its name.
type rfqAward struct {
	quotation, to, from, until, reason string
	errs                               map[string]i18n.Key
}

// rfqComparison is the comparison's page.
func (s *Server) rfqComparison(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRfqComparison(w, r, p, m, id, http.StatusOK, rfqAward{}, nil)
}

// showRfqComparison reads the comparison and renders its page with
// status: the award's form fresh, holding what the person typed, and the
// API's refusal of the award.
func (s *Server) showRfqComparison(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t rfqAward, refused *ui.Refusal) {
	res, err := s.API.GetRfqComparison(r.Context(), gen.GetRfqComparisonParams{ID: id})
	c, ok := res.(*gen.RfqComparison)
	if !ok {
		s.docRefused(w, r, p, m, "getRfqComparison", res, err, ui.RfqsPath, i18n.RfqCompareTitle, i18n.RfqCompareRefusedTitle, i18n.RfqBack)
		return
	}
	cp := ui.RfqComparisonPage{Number: c.RfqDocumentNumber, Back: rfqPath(id), Status: labelOf(rfqStatuses, c.Status), Company: c.CompanyName,
		Currency: c.Currency, ComparisonCurrency: c.ComparisonCurrency, RateType: c.RateType, AsOf: c.AsOf, Invited: c.InvitedCount,
		Answered: c.AnsweredCount, Ranked: c.RankedCount, Refusal: refused}
	cp.Suppliers, cp.Columns, cp.Items = rfqCompared(c)
	if c.Status == "published" && c.RankedCount > 0 && m.may(permAwardRfqs) {
		if cp.Award, ok = s.rfqAwardForm(w, r, p, m, id, c, t); !ok {
			return
		}
	}
	s.render(w, r, status, ui.RfqCompare(s.page(i18n.RfqCompareTitle, ui.RfqsPath, p, m), cp))
}

// rfqWhy says why the API does not rank a supplier's quotation, "" for
// one it ranks: by the flags the API gives, never judged here.
func rfqWhy(sup gen.RfqComparisonSupplier) i18n.Key {
	switch {
	case sup.Rank.Set:
		return ""
	case !sup.Answered:
		return i18n.RfqStateUnanswered
	case !sup.Complete:
		return i18n.RfqStateIncomplete
	case sup.Expired:
		return i18n.RfqStateExpired
	case sup.ExchangeRateMissing:
		return i18n.RfqStateNoRate
	}
	return i18n.RfqStateUnranked
}

// rfqCompared are the comparison's rows as the page shows them: the
// suppliers in the API's order, the answering ones' names as the columns
// of the items' table, and the items, each with every answering
// supplier's price of it in the columns' order.
func rfqCompared(c *gen.RfqComparison) (rows []ui.RfqCompared, columns []string, items []ui.RfqComparedItem) {
	var prices []map[int32]*ui.RfqPrice
	for _, sup := range c.Suppliers {
		name := sup.SupplierNumber + " " + sup.SupplierName
		row := ui.RfqCompared{Rank: sup.Rank.Or(0), Supplier: name, Reference: sup.SupplierReference.Or(""), Why: rfqWhy(sup), Unquoted: sup.UnquotedItemNos,
			Total: optionalMoneyOf(sup.Total), Converted: optionalMoneyOf(sup.ConvertedTotal)}
		if d, ok := sup.ValidUntil.Get(); ok {
			row.Until = &d
		}
		if rate, ok := sup.ExchangeRate.Get(); ok {
			row.Rate = &ui.RfqRate{From: rate.FromCurrency, To: rate.ToCurrency, Rate: string(rate.Rate), ValidFrom: rate.ValidFrom}
		}
		rows = append(rows, row)
		if !sup.Answered {
			continue
		}
		byItem := map[int32]*ui.RfqPrice{}
		for _, pr := range sup.Prices {
			byItem[pr.RfqItemNo] = &ui.RfqPrice{Amount: moneyOf(pr.Amount), Converted: optionalMoneyOf(pr.ConvertedAmount), Lowest: pr.Lowest}
		}
		columns, prices = append(columns, name), append(prices, byItem)
	}
	for _, it := range c.Items {
		row := ui.RfqComparedItem{RfqItem: ui.RfqItem{No: it.RfqItemNo, Key: it.MaterialKey, Description: it.Description, Quantity: it.Quantity.Value,
			Unit: it.Quantity.Unit}, Lowest: optionalMoneyOf(it.LowestAmount)}
		for _, byItem := range prices {
			row.Prices = append(row.Prices, byItem[it.RfqItemNo])
		}
		items = append(items, row)
	}
	return rows, columns, items
}

// rfqAwardForm is the award's form: the quotations the API ranks, by
// rank, and what an award may create: a contract, unless the request
// comes from a requisition (the API awards it to a purchase order only),
// and a purchase order for a person who may create orders. Nil when
// neither is open to the person; ok is false when the answer is already
// written (the request could not be read).
func (s *Server) rfqAwardForm(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, c *gen.RfqComparison, t rfqAward) (*ui.RfqAwardForm, bool) {
	rfq, tag, ok := s.readRfq(w, r, p, m, id)
	if !ok {
		return nil, false
	}
	var targets []string
	if !rfq.RequisitionID.Set {
		targets = append(targets, ui.RfqToContract)
	}
	if m.may(permCreateOrdersRfq) {
		targets = append(targets, ui.RfqToOrder)
	}
	if targets == nil {
		return nil, true
	}
	f := &ui.RfqAwardForm{Action: ui.RfqActionPath(id.String(), ui.RfqAward), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), ValidFrom: t.from,
		ValidTo: t.until, Reason: t.reason, Errors: t.errs}
	for _, v := range targets {
		f.Targets = append(f.Targets, ui.LabelOption{Value: v, Label: labelOf(rfqTargets, v), Selected: v == t.to})
	}
	for _, sup := range c.Suppliers {
		if rank, ranked := sup.Rank.Get(); ranked {
			quotation := sup.SupplierQuotationID.Or(uuid.Nil).String()
			f.Quotations = append(f.Quotations, ui.Option{Value: quotation, Selected: quotation == t.quotation,
				Text: strconv.FormatInt(int64(rank), 10) + " · " + sup.SupplierNumber + " " + sup.SupplierName})
		}
	}
	return f, true
}

// awardRfq awards the request to the quotation chosen, at the version
// the comparison's page read it at (awardRfq): done, the person goes to
// the request's page, which says so and links the contract or the
// purchase order the award created; not valid or refused (a quotation
// expired since, a reason needed, validity dates missing, a version
// passed), the comparison says why and keeps what was typed.
func (s *Server) awardRfq(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RfqComparisonPath(id.String()), i18n.RfqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := rfqAward{quotation: f.Get(ui.FieldRfqQuotation), to: f.Get(ui.FieldRfqAwardTo), from: strings.TrimSpace(f.Get(ui.FieldValidFrom)),
		until: strings.TrimSpace(f.Get(ui.FieldRfqValidTo)), errs: map[string]i18n.Key{}}
	var body gen.RfqAward
	if body.QuotationID, err = uuid.Parse(t.quotation); err != nil {
		t.errs[ui.FieldRfqQuotation] = i18n.RfqAwardQuotationNeeded
	}
	if t.to != "" {
		body.AwardTo = gen.NewOptString(t.to)
	}
	for _, d := range []struct {
		field, typed string
		into         *gen.OptDate
	}{{ui.FieldValidFrom, t.from, &body.ValidFrom}, {ui.FieldRfqValidTo, t.until, &body.ValidTo}} {
		var wrong i18n.Key
		if *d.into, wrong = dateParam(d.typed); wrong != "" {
			t.errs[d.field] = i18n.ActionDateInvalid
		}
	}
	var wrong i18n.Key
	if t.reason, wrong = rfqReason(f.Get(ui.FieldComment), false); wrong != "" {
		t.errs[ui.FieldComment] = wrong
	} else if t.reason != "" {
		body.Reason = gen.NewOptString(t.reason)
	}
	if len(t.errs) > 0 {
		s.showRfqComparison(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.AwardRfq(r.Context(), &body, gen.AwardRfqParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AwardRfqOKHeaders); ok {
		http.Redirect(w, r, rfqPath(id)+"?done=awarded", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "awardRfq", res, err); show {
		s.showRfqComparison(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.RfqProblems, i18n.RfqAwardRefusedTitle, prob, m))
	}
}
