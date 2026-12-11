package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The credit limit's page (batch 119, lane customers; ADR-0066 §2, T77d):
// a customer's limit in one company, set the first time with
// createCreditLimit and changed with updateCreditLimit (If-Match: the
// limit's version). The API decides what waits for approval: a first
// limit, a raise or a change of the validity opens a change that a
// controller other than the requester approves, which the page shows
// with its approval request; a lowering holds at once. The page reads
// the companies (to choose one when none is given), the customer's
// exposure there, its limit, the limit's changes and who asked for them:
// with getCurrentPrincipal six calls. A person who may not set limits is
// told so with 403 and nothing is read (GET and POST alike).
//
// The amount is read as typed in the person's locale, without a sign,
// and given the currency's minor-unit digits, which an amount of the
// company's currency the API answered shows (the exposure's, ADR-0005);
// the page adds, compares and rounds nothing.

// limitChangeSize is how many of a limit's changes the page lists at a
// time.
const limitChangeSize = 10

// The values of the open enumerations of the credit limit's page the
// catalog names, and the notices of what was just done.
var (
	limitChangeKinds    = map[string]i18n.Key{"create": i18n.CustomerLimitKindCreate, "change": i18n.CustomerLimitKindChange}
	limitChangeStatuses = map[string]i18n.Key{"pending": i18n.SupplierChangePending, "applied": i18n.SupplierChangeAppliedStatus,
		"rejected": i18n.SupplierChangeRejected, "cancelled": i18n.SupplierChangeCancelled}
	limitDone = map[string]i18n.Key{"requested": i18n.CustomerLimitRequested, "changed": i18n.CustomerLimitChanged}
)

// limitDates are the form's days, by field, as the API names them.
var limitDates = []string{ui.FieldLimitFrom, ui.FieldLimitTo, ui.FieldLimitReview}

// limitState is what the page reads of the limit before it is drawn or
// changed: the customer's exposure in the company (nil when the API
// refused it, with the refusal), and its limit there (nil: none yet).
type limitState struct {
	company  uuid.UUID
	exposure *gen.CreditExposure
	refused  *ui.Refusal
	limit    *gen.CustomerCreditLimit
}

// currency is the company's currency and its minor-unit digits, as an
// amount the API answered in it shows them; ok is false when none was
// answered.
func (st limitState) currency() (code string, digits int, ok bool) {
	switch {
	case st.exposure != nil:
		return st.exposure.Currency, decimals(st.exposure.Exposure.Amount), true
	case st.limit != nil:
		return st.limit.Limit.Currency, decimals(st.limit.Limit.Amount), true
	}
	return "", 0, false
}

// limitTyped is what the person sent: the values by field, what is
// wrong with each and the ETag of the version the form was opened at,
// which a refused form keeps so that a change made meanwhile is refused
// (412) rather than overwritten unseen.
type limitTyped struct {
	values map[string]string
	errs   map[string]i18n.Key
	etag   string
}

// customerLimit is the credit limit's page.
func (s *Server) customerLimit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permWriteCredit) {
		s.limitBarred(w, r, p, m)
		return
	}
	company, chosen := s.limitCompany(w, r, p, m, id, r.URL.Query().Get(ui.FieldCompany))
	if !chosen {
		return
	}
	st, ok := s.readLimit(w, r, p, m, id, company)
	if ok {
		s.showLimit(w, r, p, m, id, st, http.StatusOK, limitTyped{}, nil)
	}
}

// limitBarred is the page of a person who may not set credit limits.
func (s *Server) limitBarred(w http.ResponseWriter, r *http.Request, p *person, m me) {
	s.render(w, r, http.StatusForbidden, ui.CustomerLimitDocument(s.page(i18n.CustomerLimitTitle, ui.CustomersPath, p, m), ui.CustomerLimitPage{Barred: true}))
}

// limitCompany is the company the query names; with none, the one
// company the person sees, else the page that asks which (chosen false,
// the answer written).
func (s *Server) limitCompany(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, asked string) (uuid.UUID, bool) {
	if company, err := uuid.Parse(asked); err == nil {
		return company, true
	}
	companies := s.companies(r.Context(), m)
	if len(companies) == 1 {
		for company := range companies {
			return company, true
		}
	}
	lp := ui.CustomerLimitPage{Customer: customerPath(id), Choose: companyOptions(companies, "")}
	if lp.Choose == nil {
		lp.Choose = []ui.Option{}
	}
	s.render(w, r, http.StatusOK, ui.CustomerLimitDocument(s.page(i18n.CustomerLimitTitle, ui.CustomersPath, p, m), lp))
	return uuid.Nil, false
}

// readLimit reads the customer's exposure in the company and its limit
// there. ok is false when the answer is already written: a customer or a
// company the API does not find, or a read it refused or failed; a
// refused exposure is kept to be shown in its place.
func (s *Server) readLimit(w http.ResponseWriter, r *http.Request, p *person, m me, id, company uuid.UUID) (limitState, bool) {
	st := limitState{company: company}
	res, err := s.API.GetCreditExposure(r.Context(), gen.GetCreditExposureParams{LegalEntityID: company, CustomerID: id})
	if e, ok := res.(*gen.CreditExposure); ok {
		st.exposure = e
	} else if prob, show := s.refusal(w, r, p, "getCreditExposure", res, err); !show {
		return st, false
	} else if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return st, false
	} else {
		st.refused = explainIn(i18n.CustomerProblems, i18n.CustomerRefusedTitle, prob, m)
		st.refused.ID = "exposure-refusal"
	}
	lres, err := s.API.ListCreditLimits(r.Context(), gen.ListCreditLimitsParams{LegalEntityID: gen.NewOptUUID(company), CustomerID: gen.NewOptUUID(id),
		PageSize: gen.NewOptInt32(1)})
	page, ok := lres.(*gen.CustomerCreditLimitPage)
	if !ok {
		if prob, show := s.refusal(w, r, p, "listCreditLimits", lres, err); show {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.CustomerLimitTitle, ui.CustomersPath, p, m), i18n.CustomerRefusedTitle,
				customerPath(id), i18n.CustomerBack, *explainIn(i18n.CustomerProblems, i18n.CustomerRefusedTitle, prob, m)))
		}
		return st, false
	}
	if len(page.Items) > 0 {
		st.limit = &page.Items[0]
	}
	return st, true
}

// showLimit renders the page with status from what was read: the
// exposure, the limit and its changes, and the form, fresh (the limit's
// current ETag, a new idempotency key) holding what the person typed, or
// the limit's own values; none while a change waits for approval or
// when the company's currency is not known.
func (s *Server) showLimit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, st limitState, status int, t limitTyped,
	refused *ui.Refusal) {
	lp := ui.CustomerLimitPage{Customer: customerPath(id), Done: limitDone[r.URL.Query().Get("done")], Refusal: refused}
	if e := st.exposure; e != nil {
		lp.Number, lp.Name, lp.Company, lp.Exposure = e.CustomerNumber, e.CustomerName, e.CompanyCode+" "+e.CompanyName, exposureView(*e)
	} else if refused == nil {
		lp.Refusal = st.refused
	}
	if l := st.limit; l != nil {
		v := limitView(*l, m)
		lp.Limit, lp.Waiting = &v, l.PendingChangeID.Set
		lp.Number, lp.Name, lp.Company = l.CustomerNumber, l.CustomerName, l.CompanyCode+" "+l.CompanyName
		if !s.limitChanges(w, r, p, m, id, *l, &lp) {
			return
		}
	}
	if code, _, known := st.currency(); known && !lp.Waiting {
		lp.Form = limitFormOf(r, p, id, st, code, t)
	}
	s.render(w, r, status, ui.CustomerLimitDocument(s.page(i18n.CustomerLimitTitle, ui.CustomersPath, p, m), lp))
}

// limitFormOf is the form: the values the person typed, or the limit's
// own in their locale.
func limitFormOf(r *http.Request, p *person, id uuid.UUID, st limitState, currency string, t limitTyped) *ui.CustomerLimitForm {
	f := &ui.CustomerLimitForm{Action: ui.CustomerCreditLimitPath(id.String()), CSRF: p.CSRF, Key: uuid.NewString(), Company: st.company.String(),
		Currency: currency, Values: t.values, Errors: t.errs}
	if l := st.limit; l != nil {
		f.Update, f.ETag = true, etag.Format(l.Version)
		if f.Values != nil { // typed and refused: the version it was opened at
			f.ETag = t.etag
		} else {
			loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
			f.Values = map[string]string{ui.FieldLimitAmount: loc.AmountInput(l.Limit.Amount), ui.FieldLimitFrom: dayText(l.ValidFrom),
				ui.FieldLimitTo: dayText(l.ValidTo), ui.FieldLimitReview: dayText(l.NextReviewOn)}
		}
	}
	return f
}

// dayText is an optional day as a date field holds it.
func dayText(d gen.OptDate) string {
	if t, ok := d.Get(); ok {
		return t.Format(time.DateOnly)
	}
	return ""
}

// limitChanges reads a page of the limit's changes, the newest first,
// and who asked for each. ok is false when the answer is already
// written; a refusal is shown in their place.
func (s *Server) limitChanges(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, l gen.CustomerCreditLimit,
	lp *ui.CustomerLimitPage) bool {
	q := r.URL.Query()
	params := gen.ListCreditLimitChangesParams{CreditLimitID: gen.NewOptUUID(l.ID), PageSize: gen.NewOptInt32(limitChangeSize),
		OrderBy: gen.NewOptString("created_at desc")}
	if v := q.Get("changes_page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListCreditLimitChanges(r.Context(), params)
	page, ok := res.(*gen.CreditLimitChangePage)
	if !ok {
		lp.ChangesError, ok = s.inPlace(w, r, p, m, i18n.CustomerProblems, "listCreditLimitChanges", res, err, i18n.CustomerRefusedTitle, "changes-refusal")
		return ok
	}
	ids := make([]uuid.UUID, 0, len(page.Items))
	for _, c := range page.Items {
		ids = append(ids, c.RequestedBy)
	}
	names := s.names(r.Context(), p, ids)
	for _, c := range page.Items {
		v := limitChangeView(c, names, m)
		if c.ID == l.PendingChangeID.Value {
			lp.WaitingRequest = v.Request
		}
		lp.Changes = append(lp.Changes, v)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		lp.ChangesMore = ui.CustomerCreditLimitPath(id.String()) + "?" + with(without(q, "done"), "changes_page", next).Encode()
	}
	return true
}

// limitChangeView is a limit's change as the API answers it, with who
// asked by name and its approval request for a person who may read one.
func limitChangeView(c gen.CreditLimitChange, names map[uuid.UUID]ui.Name, m me) ui.CustomerLimitChange {
	v := ui.CustomerLimitChange{Kind: labelOf(limitChangeKinds, c.Kind), Status: labelOf(limitChangeStatuses, c.Status), Limit: moneyOf(c.Limit),
		From: optionalDay(c.ValidFrom), To: optionalDay(c.ValidTo), Review: optionalDay(c.NextReviewOn), By: names[c.RequestedBy], Created: c.CreatedAt,
		Decided: instantOf(c.DecidedAt)}
	if b, ok := c.LimitBefore.Get(); ok {
		before := moneyOf(b)
		v.Before = &before
	}
	if req, ok := c.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		v.Request = ui.ApprovalsPath + "/" + req.String()
	}
	return v
}

// readLimitTyped reads the posted form: the amount as the API takes it,
// in the currency's digits, and the days. What is wrong is said on its
// field.
func readLimitTyped(r *http.Request, digits int, known bool) (limitTyped, string, map[string]gen.OptDate) {
	f := r.PostForm
	t := limitTyped{values: map[string]string{}, errs: map[string]i18n.Key{}, etag: f.Get(ui.FieldIfMatch)}
	for _, name := range append([]string{ui.FieldLimitAmount}, limitDates...) {
		t.values[name] = strings.TrimSpace(f.Get(name))
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	var amount string
	switch typed := t.values[ui.FieldLimitAmount]; {
	case typed == "":
		t.errs[ui.FieldLimitAmount] = i18n.EntryAmountNeeded
	case known:
		a, wrong := amountBound(loc, typed, digits)
		amount, t.errs[ui.FieldLimitAmount] = a.Value, wrong
	default:
		amount, t.errs[ui.FieldLimitAmount] = typedAmount(loc, typed)
	}
	days := map[string]gen.OptDate{}
	for _, name := range limitDates {
		days[name], t.errs[name] = dateParam(t.values[name])
	}
	for name, err := range t.errs {
		if err == "" {
			delete(t.errs, name)
		}
	}
	return t, amount, days
}

// setCustomerLimit sets the customer's credit limit in the form's company
// (createCreditLimit), or changes the one there is (updateCreditLimit,
// with the ETag the person saw). Done, the page says whether it holds or
// waits for approval; not valid or refused, it is rendered again, fresh
// from the API, with the refusal and what was typed.
func (s *Server) setCustomerLimit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.CustomerCreditLimitPath(id.String())
	key, ok := s.formKey(w, r, back, i18n.CustomerBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permWriteCredit) {
		s.limitBarred(w, r, p, m)
		return
	}
	company, err := uuid.Parse(r.PostForm.Get(ui.FieldCompany))
	if err != nil {
		// Not the page's form: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, back, i18n.CustomerBack))
		return
	}
	st, ok := s.readLimit(w, r, p, m, id, company)
	if !ok {
		return
	}
	code, digits, known := st.currency()
	t, amount, days := readLimitTyped(r, digits, known)
	if len(t.errs) > 0 {
		s.showLimit(w, r, p, m, id, st, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, op, err := s.sendLimit(r, id, st, gen.Money{Amount: amount, Currency: code}, days, key)
	if done := limitDoneOf(res); done != "" {
		http.Redirect(w, r, ui.CustomerCreditLimitIn(id.String(), company.String())+"&done="+done, http.StatusSeeOther) // #nosec G710 -- a fixed path, two UUIDs and a fixed word
		return
	}
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if st, ok = s.readLimit(w, r, p, m, id, company); ok {
		s.showLimit(w, r, p, m, id, st, int(prob.Status), t, explainIn(i18n.CustomerProblems, i18n.CustomerLimitRefusedTitle, prob, m))
	}
}

// sendLimit creates the first limit, or changes the one read with the
// ETag the form holds; a day left empty that the limit has is cleared.
// It answers the operation it called besides its answer.
func (s *Server) sendLimit(r *http.Request, id uuid.UUID, st limitState, limit gen.Money, days map[string]gen.OptDate, key string) (res any, op string, err error) {
	ctx := r.Context()
	if st.limit == nil {
		res, err = s.API.CreateCreditLimit(ctx, &gen.CustomerCreditLimitCreate{LegalEntityID: st.company, CustomerID: id, Limit: limit,
			ValidFrom: days[ui.FieldLimitFrom], ValidTo: days[ui.FieldLimitTo], NextReviewOn: days[ui.FieldLimitReview]},
			gen.CreateCreditLimitParams{IdempotencyKey: key})
		return res, "createCreditLimit", err
	}
	l := st.limit
	body := &gen.CustomerCreditLimitUpdate{Limit: gen.NewOptMoney(limit), ValidFrom: patchDay(days[ui.FieldLimitFrom], l.ValidFrom),
		ValidTo: patchDay(days[ui.FieldLimitTo], l.ValidTo), NextReviewOn: patchDay(days[ui.FieldLimitReview], l.NextReviewOn)}
	// A form drawn when there was no limit yet holds no ETag: the API
	// refuses the change as made on another version than the one there is.
	ifMatch := r.PostForm.Get(ui.FieldIfMatch)
	res, err = s.API.UpdateCreditLimit(ctx, body, gen.UpdateCreditLimitParams{ID: l.ID, IfMatch: ifMatch, IdempotencyKey: key})
	return res, "updateCreditLimit", err
}

// patchDay is a day as the merge patch sends it: the day typed, null when
// none is typed and the limit has one, absent when neither has.
func patchDay(typed, was gen.OptDate) gen.OptNilDate {
	switch {
	case typed.Set:
		return gen.NewOptNilDate(typed.Value)
	case was.Set:
		return gen.OptNilDate{Set: true, Null: true}
	}
	return gen.OptNilDate{}
}

// limitDoneOf is the notice of a limit set: requested when it waits for
// approval, changed when it holds at once; "" for a refusal.
func limitDoneOf(res any) string {
	switch got := res.(type) {
	case *gen.CustomerCreditLimitHeaders:
		return "requested"
	case *gen.UpdateCreditLimitOKHeaders:
		if got.Response.PendingChangeID.Set {
			return "requested"
		}
		return "changed"
	}
	return ""
}
