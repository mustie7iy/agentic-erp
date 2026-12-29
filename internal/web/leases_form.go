package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forms of a lease contract (ADR-0073 §3-§4, §10; SAP RE-FX contract):
// a new contract (createLeaseContract) and the correction of one entered
// wrong (updateLeaseContract). The lessor is typed by its business
// partner number and the cost center by its code, both looked up in the
// company before the API is called; the payment is typed in the person's
// locale and sent as the API's decimal string in the company's currency;
// the annual discount rate is read as typed, its decimal sign the
// locale's or a point, and sent as the decimal string it is, never as a
// number. Every other rule is the API's (a lessor usable in the company,
// a frequency that divides the term, a rate above zero and at most 100),
// said by its problem's code on the field it names, with what was typed
// kept. A draft's correction takes every field; an active contract's
// only the lessor and the cost center, with a reason (its figures are
// fixed once posted).

// leaseNewFields are the new contract's fields as the form posts them;
// leaseDraftFields a draft's correction's, leaseActiveFields an active
// contract's.
var (
	leaseTermFields = []string{ui.FieldLeaseLessor, ui.FieldLeaseStart, ui.FieldLeaseTerm, ui.FieldLeaseAmount, ui.FieldLeaseFrequency,
		ui.FieldLeaseTiming, ui.FieldLeaseRate, ui.FieldLeaseCenter}
	leaseNewFields    = append([]string{ui.FieldCompany}, leaseTermFields...)
	leaseDraftFields  = append(slices.Clone(leaseTermFields), ui.FieldLeaseReason)
	leaseActiveFields = []string{ui.FieldLeaseLessor, ui.FieldLeaseCenter, ui.FieldLeaseReason}
)

// leaseAPIFields are the form's fields by the API's names of them, so a
// problem naming one is said on it.
var leaseAPIFields = map[string]string{"legal_entity_id": ui.FieldCompany, "lessor_id": ui.FieldLeaseLessor,
	"commencement_date": ui.FieldLeaseStart, "term_months": ui.FieldLeaseTerm, "payment_amount": ui.FieldLeaseAmount,
	"payment_amount.amount": ui.FieldLeaseAmount, "payment_amount.currency": ui.FieldLeaseAmount, "payment_frequency": ui.FieldLeaseFrequency,
	"payment_timing": ui.FieldLeaseTiming, "annual_discount_rate_percent": ui.FieldLeaseRate, "cost_center_id": ui.FieldLeaseCenter,
	"reason": ui.FieldLeaseReason}

// leaseFieldErrors are the fields a refusal names, each said with the
// refusal's code in the lane's words (or the code itself).
func leaseFieldErrors(prob gen.Problem) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	for _, fe := range prob.Errors {
		if name, ok := leaseAPIFields[fe.Field]; ok {
			errs[name] = ui.FormSaid{Key: i18n.LeaseProblems[prob.Code], Code: prob.Code}
		}
	}
	return errs
}

// leaseTyped is what a lease form sent, trimmed (the lessor's number and
// the cost center's code in capitals), and what is wrong with it by
// field.
type leaseTyped struct {
	loc    i18n.Locale
	values map[string]string
	errs   map[string]ui.FormSaid
}

// leaseTypedOf reads the fields from the posted form.
func leaseTypedOf(r *http.Request, fields []string) leaseTyped {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	t := leaseTyped{loc: loc, values: map[string]string{}, errs: map[string]ui.FormSaid{}}
	for _, name := range fields {
		t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	t.values[ui.FieldLeaseLessor] = strings.ToUpper(t.values[ui.FieldLeaseLessor])
	t.values[ui.FieldLeaseCenter] = strings.ToUpper(t.values[ui.FieldLeaseCenter])
	return t
}

// wrong says k on the field.
func (t *leaseTyped) wrong(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }

// leaseTerms are a contract's terms as the API takes them.
type leaseTerms struct {
	start             time.Time
	term              int32
	amount            gen.Money
	frequency, timing string
	rate              string
}

// terms checks the terms typed: the commencement date, a term of whole
// months from 1 to 600, a payment in the currency, a frequency and a
// timing the form offers, and a discount rate that is a decimal number
// as typed (whether it is above zero and at most 100 is the API's to
// say).
func (t *leaseTyped) terms(currency string) leaseTerms {
	v := t.values
	out := leaseTerms{frequency: v[ui.FieldLeaseFrequency], timing: v[ui.FieldLeaseTiming]}
	if start, k := dateParam(v[ui.FieldLeaseStart]); k != "" || !start.Set {
		t.wrong(ui.FieldLeaseStart, i18n.LeaseStartNeeded)
	} else {
		out.start = start.Value
	}
	if v[ui.FieldLeaseTerm] == "" {
		t.wrong(ui.FieldLeaseTerm, i18n.LeaseTermNeeded)
	} else if n, k := numberIn(v[ui.FieldLeaseTerm], 1, 600, i18n.LeaseTermInvalid); k != "" {
		t.wrong(ui.FieldLeaseTerm, k)
	} else {
		out.term = n
	}
	if a, k := amountTyped(t.loc, v[ui.FieldLeaseAmount]); k != "" {
		t.wrong(ui.FieldLeaseAmount, k)
	} else {
		out.amount = gen.Money{Amount: a, Currency: currency}
	}
	if !slices.Contains(ui.LeaseFrequencies, out.frequency) {
		t.wrong(ui.FieldLeaseFrequency, i18n.LeaseFrequencyNeeded)
	}
	if !slices.Contains(ui.LeaseTimings, out.timing) {
		t.wrong(ui.FieldLeaseTiming, i18n.LeaseTimingNeeded)
	}
	out.rate = t.rate()
	return out
}

// rate is the discount rate as the API takes it: the decimal string
// typed, its decimal sign a point; "" with what is wrong said.
func (t *leaseTyped) rate() string {
	typed := t.values[ui.FieldLeaseRate]
	if typed == "" {
		t.wrong(ui.FieldLeaseRate, i18n.LeaseRateNeeded)
		return ""
	}
	rate, ok := t.loc.Quantity(typed)
	if !ok || strings.HasPrefix(rate, "-") {
		t.wrong(ui.FieldLeaseRate, i18n.LeaseRateInvalid)
		return ""
	}
	return rate
}

// leaseLessorNamed is the lessor a form or the list's filter names by
// its number, or why there is none: the one picked from the suppliers
// set up in the company (uuid.Nil: the tenant's), found there under the
// lookup's permissions by a person who reads that list (pickedBy: a
// form refuses a supplier no longer chosen anew, which a filter still
// finds); for a person who does not, the supplier with the number by
// the partners' own read (supplierOf), as before the lists.
func (s *Server) leaseLessorNamed(ctx context.Context, m me, company uuid.UUID, number string, filter bool) (uuid.UUID, i18n.Key) {
	if find, picks := s.pickedBy(ctx, m, ui.LookupSupplier, company, filter); picks {
		id, _, why := find(number)
		return id, why
	}
	id, _, why := s.supplierOf(ctx, number)
	return id, why
}

// leaseHeld is the contract a correction changes, as its form names its
// lessor and its cost center: what the form holds unchanged is sent
// back as the contract holds it, whatever its list says of it today (a
// lessor since blocked does not stop a correction of the cost center).
type leaseHeld struct {
	lessor, center     string
	lessorID, centerID uuid.UUID
}

// leaseLessor is the id of the lessor picked by its number in the
// company (leaseLessorNamed), the contract's own when unchanged; a
// number that is no entry of the list, or a lookup refused or failed,
// is said on the field.
func (s *Server) leaseLessor(ctx context.Context, m me, company uuid.UUID, t *leaseTyped, held leaseHeld) uuid.UUID {
	number := t.values[ui.FieldLeaseLessor]
	switch number {
	case "":
		t.wrong(ui.FieldLeaseLessor, i18n.LeaseLessorNeeded)
		return uuid.Nil
	case held.lessor:
		return held.lessorID
	}
	id, why := s.leaseLessorNamed(ctx, m, company, number, false)
	if why != "" {
		t.wrong(ui.FieldLeaseLessor, why)
	}
	return id
}

// leaseCenter is the id of the company's cost center picked by its code,
// the contract's own when unchanged: found in the company's pick list
// by a person who reads it (pickedFinder), else typed and looked up
// (the internal orders' lookup, intorders_new.go); a code that is no
// entry, or a lookup that failed, is said on the field.
func (s *Server) leaseCenter(ctx context.Context, m me, company uuid.UUID, t *leaseTyped, held leaseHeld) uuid.UUID {
	code := t.values[ui.FieldLeaseCenter]
	switch code {
	case "":
		t.wrong(ui.FieldLeaseCenter, i18n.LeaseCenterNeeded)
		return uuid.Nil
	case held.center:
		return held.centerID
	}
	if find, picks := s.pickedFinder(ctx, m, ui.LookupCostCenter, company); picks {
		id, _, why := find(code)
		if why != "" {
			t.wrong(ui.FieldLeaseCenter, why)
		}
		return id
	}
	errs := map[string]i18n.Key{}
	id := s.intOrderCenterOf(ctx, company, t.values[ui.FieldLeaseCenter], errs)
	if k := errs[ui.FieldIntOrderCenter]; k != "" {
		t.wrong(ui.FieldLeaseCenter, k)
	}
	return id
}

// leaseFormBarred answers a person who may not enter or correct
// contracts with the form's page that says so (403), reading nothing
// more; false when they may.
func (s *Server) leaseFormBarred(w http.ResponseWriter, r *http.Request, p *person, m me, edit bool) bool {
	if m.may(permLeaseWrite) {
		return false
	}
	s.renderLeaseForm(w, r, p, m, http.StatusForbidden, ui.LeaseForm{Edit: edit, Barred: true})
	return true
}

// renderLeaseForm renders a lease form's page with status, its lessor
// and its cost center searched in their pick lists.
func (s *Server) renderLeaseForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.LeaseForm) {
	title := i18n.LeaseNew
	if f.Edit {
		title = i18n.LeaseEditTitle
	}
	f.CSRF, f.Lessors, f.Centers = p.CSRF, s.lookupOf(m, ui.LookupSupplier), s.lookupOf(m, ui.LookupCostCenter)
	s.render(w, r, status, ui.LeaseFormPage(s.page(title, ui.LeasesPath, p, m), f))
}

// leaseNewForm is a new contract's form with what was typed: the
// companies, the chosen one's currency.
func leaseNewForm(entities map[uuid.UUID]gen.LegalEntity, key string, values map[string]string) ui.LeaseForm {
	f := ui.LeaseForm{Action: ui.NewLeasePath, Back: ui.LeasesPath, Key: key, Values: values,
		Companies: companyOptions(companyNames(entities), values[ui.FieldCompany])}
	if id, err := uuid.Parse(values[ui.FieldCompany]); err == nil {
		f.Currency = entities[id].LocalCurrency
	}
	return f
}

// leaseNew is the new contract's form: its company the one the address
// names, else the only one the person sees; the commencement date the
// company's today, paid monthly in advance until changed.
func (s *Server) leaseNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseFormBarred(w, r, p, m, false) {
		return
	}
	ctx := r.Context()
	entities := s.entities(ctx, m)
	company := datedCompany(r.URL.Query().Get(ui.FieldCompany), companyOptions(companyNames(entities), ""))
	values := map[string]string{ui.FieldCompany: company, ui.FieldLeaseFrequency: "monthly", ui.FieldLeaseTiming: "advance"}
	if company != "" {
		values[ui.FieldLeaseStart] = s.today(ctx, m, company)
	}
	s.renderLeaseForm(w, r, p, m, http.StatusOK, leaseNewForm(entities, uuid.NewString(), values))
}

// leaseCreate enters the contract: done, the person goes to its page,
// which says so; refused, the form says why with what was typed kept.
func (s *Server) leaseCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewLeasePath, i18n.LeaseBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseFormBarred(w, r, p, m, false) {
		return
	}
	ctx := r.Context()
	entities := s.entities(ctx, m)
	t := leaseTypedOf(r, leaseNewFields)
	f := leaseNewForm(entities, key, t.values)
	body := s.leaseCreateBody(ctx, m, &t, entities)
	if body == nil {
		f.Errors = t.errs
		s.renderLeaseForm(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateLeaseContract(ctx, body, gen.CreateLeaseContractParams{IdempotencyKey: key})
	if got, ok := res.(*gen.LeaseContractHeaders); ok {
		http.Redirect(w, r, ui.LeasePath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createLeaseContract", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Errors, f.Refusal, f.Key = leaseFieldErrors(prob), explainIn(i18n.LeaseProblems, i18n.LeaseCreateRefused, prob, m), keptOrNew("")
		s.renderLeaseForm(w, r, p, m, int(prob.Status), f)
	}
}

// leaseCreateBody checks what was sent and looks the lessor and the cost
// center up in the company: the contract to create, or nil with what is
// wrong said.
func (s *Server) leaseCreateBody(ctx context.Context, m me, t *leaseTyped, entities map[uuid.UUID]gen.LegalEntity) *gen.LeaseContractCreate {
	company, err := uuid.Parse(t.values[ui.FieldCompany])
	e, known := entities[company]
	switch {
	case t.values[ui.FieldCompany] == "":
		t.wrong(ui.FieldCompany, i18n.LeaseCompanyNeeded)
	case err != nil || !known:
		t.wrong(ui.FieldCompany, i18n.LeaseCompanyUnknown)
	}
	terms := t.terms(e.LocalCurrency)
	body := gen.LeaseContractCreate{LegalEntityID: company, LessorID: s.leaseLessor(ctx, m, company, t, leaseHeld{}), CommencementDate: terms.start, TermMonths: terms.term,
		PaymentAmount: terms.amount, PaymentFrequency: terms.frequency, PaymentTiming: terms.timing, AnnualDiscountRatePercent: terms.rate}
	if known {
		body.CostCenterID = s.leaseCenter(ctx, m, company, t, leaseHeld{})
	} else if t.values[ui.FieldLeaseCenter] == "" {
		t.wrong(ui.FieldLeaseCenter, i18n.LeaseCenterNeeded)
	}
	if len(t.errs) > 0 {
		return nil
	}
	return &body
}

// leaseRead reads the contract and its ETag; ok is false when the answer
// is already written: not found, or the refusal on a page of its own.
func (s *Server) leaseRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.LeaseContract, string, bool) {
	res, err := s.API.GetLeaseContract(r.Context(), gen.GetLeaseContractParams{ID: id})
	return readTagged(s, w, r, p, m, docRead{op: "getLeaseContract", list: ui.LeasesPath, title: i18n.LeaseDocTitle, heading: i18n.LeaseDocRefused,
		back: i18n.LeaseBack}, res, err, func(got *gen.GetLeaseContractOKHeaders) (gen.LeaseContract, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
}

// leaseEditFormOf is the correction's form of the contract at the ETag:
// a draft's every field, an active contract's lessor and cost center.
func leaseEditFormOf(c gen.LeaseContract, tag, key string, values map[string]string) ui.LeaseForm {
	id := c.ID.String()
	return ui.LeaseForm{Edit: true, Active: c.Status != "draft", Number: c.DocumentNumber, Back: ui.LeasePath(id), Action: ui.LeasePart(id, ui.LeaseEdit),
		ETag: tag, Key: key, Currency: c.Currency, Values: values, Company: c.LegalEntityID.String()}
}

// leaseValuesOf are the contract's fields as the form holds them, in the
// person's locale.
func leaseValuesOf(loc i18n.Locale, c gen.LeaseContract) map[string]string {
	return map[string]string{ui.FieldLeaseLessor: c.LessorNumber, ui.FieldLeaseStart: c.CommencementDate.Format(time.DateOnly),
		ui.FieldLeaseTerm: strconv.Itoa(int(c.TermMonths)), ui.FieldLeaseAmount: loc.AmountInput(c.PaymentAmount.Amount),
		ui.FieldLeaseFrequency: c.PaymentFrequency, ui.FieldLeaseTiming: c.PaymentTiming,
		ui.FieldLeaseRate: loc.AmountInput(c.AnnualDiscountRatePercent), ui.FieldLeaseCenter: c.CostCenterCode}
}

// leaseEditForm is the correction's form, holding the contract as it is.
func (s *Server) leaseEditForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseFormBarred(w, r, p, m, true) {
		return
	}
	c, tag, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	s.renderLeaseForm(w, r, p, m, http.StatusOK, leaseEditFormOf(c, tag, uuid.NewString(), leaseValuesOf(loc, c)))
}

// leaseCorrect corrects the contract at the version the form was opened
// at: done, its page says so; refused, the form says why with what was
// typed kept, at the contract's version now.
func (s *Server) leaseCorrect(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.LeasePath(id.String()), i18n.LeaseBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseFormBarred(w, r, p, m, true) {
		return
	}
	c, tag, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	fields := leaseDraftFields
	if c.Status != "draft" {
		fields = leaseActiveFields
	}
	t := leaseTypedOf(r, fields)
	f := leaseEditFormOf(c, ifMatch, key, t.values)
	body := s.leaseUpdateBody(ctx, m, &t, c)
	if body == nil {
		f.Errors = t.errs
		s.renderLeaseForm(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.UpdateLeaseContract(ctx, body, gen.UpdateLeaseContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateLeaseContractOKHeaders); ok {
		http.Redirect(w, r, ui.LeasePath(id.String())+"?done=corrected", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateLeaseContract", res, err); show {
		f.Errors, f.Refusal = leaseFieldErrors(prob), explainIn(i18n.LeaseProblems, i18n.LeaseEditRefused, prob, m)
		f.ETag, f.Key = tag, keptOrNew("")
		s.renderLeaseForm(w, r, p, m, int(prob.Status), f)
	}
}

// leaseUpdateBody checks what was sent: a draft's every field, an active
// contract's lessor and cost center with the reason it needs; the
// correction, or nil with what is wrong said.
func (s *Server) leaseUpdateBody(ctx context.Context, m me, t *leaseTyped, c gen.LeaseContract) *gen.LeaseContractUpdate {
	held := leaseHeld{lessor: c.LessorNumber, center: c.CostCenterCode, lessorID: c.LessorID, centerID: c.CostCenterID}
	body := gen.LeaseContractUpdate{LessorID: gen.NewOptUUID(s.leaseLessor(ctx, m, c.LegalEntityID, t, held)), Reason: optional(t.values[ui.FieldLeaseReason])}
	if c.Status == "draft" {
		terms := t.terms(c.Currency)
		body.CommencementDate, body.TermMonths = gen.NewOptDate(terms.start), gen.NewOptInt32(terms.term)
		body.PaymentAmount, body.PaymentFrequency = gen.NewOptMoney(terms.amount), gen.NewOptString(terms.frequency)
		body.PaymentTiming, body.AnnualDiscountRatePercent = gen.NewOptString(terms.timing), gen.NewOptString(terms.rate)
	} else if t.values[ui.FieldLeaseReason] == "" {
		t.wrong(ui.FieldLeaseReason, i18n.LeaseReasonNeeded)
	}
	body.CostCenterID = gen.NewOptUUID(s.leaseCenter(ctx, m, c.LegalEntityID, t, held))
	if len(t.errs) > 0 {
		return nil
	}
	return &body
}
