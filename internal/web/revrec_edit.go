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

// A draft contract's obligations (updateRevenueContract, ADR-0068 §2,
// §7, T81b-T81c): per obligation that stands, its timing, an over-time
// obligation's service period, the day a point-in-time obligation is
// satisfied when that is not its deliveries, and its stand-alone selling
// price, sent whole at the version the form was opened at (If-Match). The
// person judges each; the form checks only that a date is a date and an
// amount an amount in the contract's currency's digits, and the API the
// rest, whose refusal is said on the field it names. An obligation set
// back to a point in time sends its service period as null, one set over
// time its day as null, as the API asks.

// revRecEditBarred answers a person who may not change contracts with no
// form, and says so; it reports whether it did.
func (s *Server) revRecEditBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permWriteRevenue) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.RevRecEditPage(s.page(i18n.RevRecEditTitle, ui.RevenueContractsPath, p, m), ui.RevRecEditForm{Barred: true}))
	return true
}

// revRecEditForm is the obligations' form, holding what the contract
// says of each.
func (s *Server) revRecEditForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.revRecEditBarred(w, r, p, m) {
		return
	}
	c, tag, ok := s.revRecRead(w, r, p, m, id)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	values := map[string]string{}
	for _, o := range revRecStanding(c) {
		name := func(field string) string { return ui.RevRecField(field, o.ObligationNo) }
		values[name(ui.FieldRevRecTiming)], values[name(ui.FieldRevRecPrice)] = o.Timing, loc.AmountInput(o.StandaloneSellingPrice.Amount)
		values[name(ui.FieldRevRecService)], values[name(ui.FieldRevRecServiceTo)] = dayText(o.ServiceFrom), dayText(o.ServiceTo)
		values[name(ui.FieldRevRecSatisfied)] = dayText(o.SatisfiedOn)
	}
	s.showRevRecEdit(w, r, p, m, c, http.StatusOK, ui.RevRecEditForm{ETag: tag, Values: values})
}

// revRecStanding are the contract's obligations that stand: one that has
// ended (its order item cancelled) is no longer changed.
func revRecStanding(c gen.RevenueContract) []gen.PerformanceObligation {
	out := make([]gen.PerformanceObligation, 0, len(c.Obligations))
	for _, o := range c.Obligations {
		if !o.EndedAt.Set {
			out = append(out, o)
		}
	}
	return out
}

// showRevRecEdit renders the form with status for the contract: its
// obligations that stand, its key kept when it has one (fresh
// otherwise); a contract that is no draft, or has ended, is fixed and
// offers no form (409).
func (s *Server) showRevRecEdit(w http.ResponseWriter, r *http.Request, p *person, m me, c gen.RevenueContract, status int, f ui.RevRecEditForm) {
	f.ID, f.Order, f.Currency, f.CSRF, f.Key = c.ID.String(), c.SalesOrderNumber, c.Currency, p.CSRF, keptOrNew(f.Key)
	if c.Status != "draft" || c.EndedAt.Set {
		f.Fixed, status = true, http.StatusConflict
	}
	for _, o := range revRecStanding(c) {
		f.Lines = append(f.Lines, ui.RevRecEditLine{No: o.ObligationNo, Description: o.Description, Net: moneyOf(o.NetAmount)})
	}
	s.render(w, r, status, ui.RevRecEditPage(s.page(i18n.RevRecEditTitle, ui.RevenueContractsPath, p, m), f))
}

// revRecSave sends the obligations (updateRevenueContract): saved, the
// contract's page says so; a field that is not one is said on it with
// the form's key and ETag kept; refused, the form says why, on the field
// the API names, with what was typed, a fresh key and the contract's ETag
// read again.
func (s *Server) revRecSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RevenueContractEditPath(id.String()), i18n.RevRecBackContract)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.revRecEditBarred(w, r, p, m) {
		return
	}
	c, _, ok := s.revRecRead(w, r, p, m, id)
	if !ok {
		return
	}
	body, f := revRecTyped(r, c)
	if len(f.Errors) > 0 {
		f.ETag, f.Key = ifMatch, key
		s.showRevRecEdit(w, r, p, m, c, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.UpdateRevenueContract(r.Context(), &body, gen.UpdateRevenueContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateRevenueContractOKHeaders); ok {
		http.Redirect(w, r, ui.RevenueContractPath(id.String())+"?done=changed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateRevenueContract", res, err)
	if !show {
		return
	}
	c, tag, ok := s.revRecRead(w, r, p, m, id)
	if !ok {
		return
	}
	f.Refusal, f.ETag, f.Errors = explainIn(i18n.RevRecProblems, i18n.RevRecEditRefused, prob, m), tag, revRecFieldsRefused(prob, body)
	s.showRevRecEdit(w, r, p, m, c, int(prob.Status), f)
}

// revRecTyped is the update the form asks for, every obligation that
// stands whole, and the form as typed with what is wrong with each field.
func revRecTyped(r *http.Request, c gen.RevenueContract) (gen.RevenueContractUpdate, ui.RevRecEditForm) {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := ui.RevRecEditForm{Values: map[string]string{}, Errors: map[string]ui.FormSaid{}}
	typed := func(name string) string {
		v := strings.TrimSpace(r.PostForm.Get(name))
		f.Values[name] = v
		return v
	}
	day := func(name string) gen.OptNilDate {
		d, wrong := dateParam(typed(name))
		switch {
		case wrong != "":
			f.Errors[name] = ui.FormSaid{Key: wrong}
		case d.Set:
			return gen.NewOptNilDate(d.Value)
		}
		return gen.OptNilDate{Set: true, Null: true}
	}
	body := gen.RevenueContractUpdate{Obligations: []gen.PerformanceObligationUpdate{}}
	for _, o := range revRecStanding(c) {
		name := func(field string) string { return ui.RevRecField(field, o.ObligationNo) }
		u := gen.PerformanceObligationUpdate{ObligationNo: o.ObligationNo, Timing: gen.NewOptString(typed(name(ui.FieldRevRecTiming)))}
		from, to, on := day(name(ui.FieldRevRecService)), day(name(ui.FieldRevRecServiceTo)), day(name(ui.FieldRevRecSatisfied))
		switch u.Timing.Value {
		case ui.RevRecOverTime:
			u.ServiceFrom, u.ServiceTo, u.SatisfiedOn = from, to, gen.OptNilDate{Set: true, Null: true}
		case ui.RevRecPointInTime:
			u.ServiceFrom, u.ServiceTo, u.SatisfiedOn = gen.OptNilDate{Set: true, Null: true}, gen.OptNilDate{Set: true, Null: true}, on
		default:
			f.Errors[name(ui.FieldRevRecTiming)] = ui.FormSaid{Key: i18n.RevRecTimingNeeded}
		}
		u.StandaloneSellingPrice = revRecPrice(loc, typed(name(ui.FieldRevRecPrice)), o.StandaloneSellingPrice, name(ui.FieldRevRecPrice), f.Errors)
		body.Obligations = append(body.Obligations, u)
	}
	return body, f
}

// revRecPrice is a stand-alone selling price typed in the person's
// locale, in the contract's currency and its digits (as the price the
// contract holds); what is wrong with it is said on its field.
func revRecPrice(loc i18n.Locale, typed string, held gen.Money, field string, errs map[string]ui.FormSaid) gen.OptMoney {
	if typed == "" {
		errs[field] = ui.FormSaid{Key: i18n.RevRecPriceNeeded}
		return gen.OptMoney{}
	}
	a, wrong := amountBound(loc, typed, decimals(held.Amount))
	if wrong != "" {
		errs[field] = ui.FormSaid{Key: i18n.RevRecPriceInvalid}
		return gen.OptMoney{}
	}
	return gen.NewOptMoney(gen.Money{Amount: a.Value, Currency: held.Currency})
}

// revRecFieldsRefused are the form's fields the API's refusal names
// (obligations[i].service_from and the like, i the index of the update
// sent), each said in the catalog's words for the refusal's code or with
// the code.
func revRecFieldsRefused(prob gen.Problem, body gen.RevenueContractUpdate) map[string]ui.FormSaid {
	fields := map[string]string{"timing": ui.FieldRevRecTiming, "service_from": ui.FieldRevRecService, "service_to": ui.FieldRevRecServiceTo,
		"satisfied_on": ui.FieldRevRecSatisfied, "standalone_selling_price": ui.FieldRevRecPrice}
	out := map[string]ui.FormSaid{}
	for _, fe := range prob.Errors {
		i, rest, ok := revRecErrorAt(fe.Field)
		field, known := fields[rest]
		if !ok || !known || i >= len(body.Obligations) {
			continue
		}
		out[ui.RevRecField(field, body.Obligations[i].ObligationNo)] = ui.FormSaid{Key: i18n.RevRecProblems[prob.Code], Code: prob.Code}
	}
	return out
}

// revRecErrorAt is the index of the obligation a refused field names
// (obligations[i].field…) and the field's first name; ok is false for a
// field that names none.
func revRecErrorAt(path string) (int, string, bool) {
	at, ok := strings.CutPrefix(path, "obligations[")
	index, rest, found := strings.Cut(at, "].")
	i, err := strconv.Atoi(index)
	if !ok || !found || err != nil || i < 0 {
		return 0, "", false
	}
	field, _, _ := strings.Cut(rest, ".")
	return i, field, true
}
