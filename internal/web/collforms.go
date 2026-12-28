package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forms that record a collector's records (lane scrcoll): an
// assignment of a customer to a collector, a contact, a promise to pay and
// a dunning block. The person names the customer by number or the start
// of its name (typedCustomerOf), or picks it from the customers' list
// (pickedCustomerOf, ADR-0087), the collector among the tenant's people.
// A promise and a block choose the company and the customer first (a GET
// of the form's own address), which lists the customer's open items
// (listOpenItems) beside the form; the form posts that customer's id. A
// contact's time is typed in the company's time zone, as the API's
// company date is. The forms check what they can read (a field left out,
// a date or an amount that is none) and leave every other rule to the
// API, whose refusal they show with what was typed kept.

// The longest texts the API takes (CustomerContactCreate, DunningBlockCreate).
const (
	maxContactName = 200
	maxContactNote = 2000
	maxBlockReason = 500
	// maxCollPeople is how many of the tenant's people the collector's
	// choice reads: the API's largest page.
	maxCollPeople = 500
)

// contactOutcomes are the outcomes the API knows while a tenant configures
// none, suggested on the contact's form; a tenant's own are typed.
var contactOutcomes = []ui.Option{{Value: "reached", Text: "reached"}, {Value: "not_reached", Text: "not_reached"},
	{Value: "left_message", Text: "left_message"}}

// collFormReads are the reads of a kind's form's page: the companies and,
// by kind, the people a collector is chosen among, the company's date and
// time zone a contact is dated in, or the customer and its open items a
// promise or a block is for; with them the pick lists a form's drop-downs
// are read from (opPickList) and, where the customer is chosen first, the
// lookup that finds the one picked (opPickList).
func collFormReads(kind string) []Operation {
	reads := []Operation{opMe, opCompanies}
	switch kind {
	case ui.CollCollectors:
		return append(reads, Operation{ID: "listPrincipals", HiddenBy: permReadAccess}, opNames)
	case ui.CollContacts:
		return append(reads, opToday, opPickList)
	case ui.CollDisputes:
		return append(reads, Operation{ID: "listPrincipals", HiddenBy: permReadAccess}, opNames, opSupplier, opListItems, opPickList)
	case ui.CollDownPayments, ui.CollRequestRefund:
		return append(reads, opPickList)
	case ui.CollRefunds:
		return append(reads, opSupplier, opListItems, opPickList)
	default:
		return append(reads, opToday, opSupplier, opListItems, opPickList)
	}
}

// collFormLookups are what sending a kind's form looks up besides its
// page's reads: the customer typed or picked (a form that chose its
// customer first sends the id it found), or the request by its number.
func collFormLookups(kind string) []Operation {
	switch {
	case kind == ui.CollRequestRefund:
		return []Operation{{ID: "listCreditMemoRequests", Lookup: true}}
	case ui.CollChooses(kind):
		return []Operation{{ID: "listBusinessPartners", Lookup: true}}
	}
	return []Operation{{ID: "listBusinessPartners", Lookup: true}, opPickList}
}

// collTyped is what a form's address or the form sent, and what is wrong
// with it by field.
type collTyped struct {
	values map[string]string
	errs   map[string]ui.FormSaid
	items  []string // a promise's items chosen
	page   string   // the page of open items shown
}

// collTypedFrom is what the values name.
func collTypedFrom(v url.Values) collTyped {
	t := collTyped{values: map[string]string{}, items: v[ui.FieldClearingItem], page: v.Get(ui.FieldPage)}
	for _, name := range []string{ui.FieldCompany, ui.FieldCollCustomer, ui.FieldCollCustomerID, ui.FieldCollCollector, ui.FieldCollContactName,
		ui.FieldCollContactDate, ui.FieldCollContactTime, ui.FieldOutcome, ui.FieldCollNote, ui.FieldCollResubmission, ui.FieldCollAmount, ui.FieldDate,
		ui.FieldCollReason, ui.FieldValidTo, ui.FieldCollItemChoice, ui.FieldCollAssignee, ui.FieldCurrency, ui.FieldCollTaxCode, ui.FieldCollJurisdiction,
		ui.FieldCollDueDate, ui.FieldCollReference, ui.FieldCollPaymentMethod, ui.FieldCollRequest} {
		t.values[name] = strings.TrimSpace(v.Get(name))
	}
	for _, item := range t.items {
		t.values[ui.FieldCollDisputed+item] = strings.TrimSpace(v.Get(ui.FieldCollDisputed + item))
		t.values[ui.FieldCollCurrencyOf+item] = v.Get(ui.FieldCollCurrencyOf + item)
	}
	return t
}

// fail says what is wrong with a field.
func (t *collTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: k}
}

// collNew is a kind's form, filled with what its address names.
func (s *Server) collNew(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := collTypedFrom(r.URL.Query())
		s.showCollForm(w, r, p, m, kind, http.StatusOK, t, nil, true)
	}
}

// showCollForm renders the kind's form with status, a fresh idempotency
// key and the API's refusal of what was sent; fresh, its dates are the
// company's today. A person who may not record one gets no form and
// nothing read, and the page says so.
func (s *Server) showCollForm(w http.ResponseWriter, r *http.Request, p *person, m me, kind string, status int, t collTyped, refused *ui.Refusal,
	fresh bool) {
	shell := s.page(collTitles(kind).title, ui.CollListPath(kind, nil), p, m)
	if !m.may(collKinds[kind].write) {
		s.render(w, r, http.StatusForbidden, ui.NewCollRecord(shell, ui.CollForm{Kind: kind, Barred: true}))
		return
	}
	ctx := r.Context()
	options := companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany])
	t.values[ui.FieldCompany] = datedCompany(t.values[ui.FieldCompany], options)
	f := ui.CollForm{Kind: kind, Action: ui.CollNewPath(kind, nil), CSRF: p.CSRF, Key: uuid.NewString(), Values: t.values, Errors: t.errs,
		Companies: options, Refusal: refused}
	f.Picks = s.collPicks(ctx, m, kind, uuidOr(t.values[ui.FieldCompany]))
	switch kind {
	case ui.CollCollectors:
		f.People = s.peopleChoices(ctx, p, m)
	case ui.CollContacts:
		if f.Picks.Outcomes.Unread {
			f.Outcomes = contactOutcomes
		}
		f.Zone = s.contactZone(ctx, m, t, fresh)
	case ui.CollDownPayments:
		if company, err := uuid.Parse(t.values[ui.FieldCompany]); err == nil && t.values[ui.FieldCurrency] == "" {
			t.values[ui.FieldCurrency] = s.entities(ctx, m)[company].LocalCurrency
		}
	case ui.CollRequestRefund:
	default:
		if kind == ui.CollDisputes {
			f.People = s.peopleChoices(ctx, p, m)
		}
		items := s.collCustomerItems(w, r, p, m, kind, &t, &f)
		if items < 0 {
			return
		}
		status = max(status, items)
		f.Errors, f.ChooseError = t.errs, t.errs[ui.FieldClearingItem].Key
	}
	s.render(w, r, status, ui.NewCollRecord(shell, f))
}

// collPicks are the pick lists of a kind's form: the customers searched
// by every form that names one, a contact's outcomes, a down payment's
// currencies with the company's output tax codes and their regions, and
// a refund's payment methods of the company (uuid.Nil: none chosen).
func (s *Server) collPicks(ctx context.Context, m me, kind string, company uuid.UUID) ui.CollPicks {
	picks := ui.CollPicks{Customers: s.lookupOf(m, ui.LookupCustomer)}
	switch kind {
	case ui.CollContacts:
		picks.Outcomes = s.lookupList(ctx, m, ui.LookupContactOutcome, uuid.Nil)
	case ui.CollDownPayments:
		picks.Currencies = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
		picks.TaxCodes = s.lookupList(ctx, m, ui.LookupOutputTaxCode, company)
		picks.Regions = s.lookupList(ctx, m, ui.LookupTaxJurisdiction, company)
	case ui.CollRefunds, ui.CollRequestRefund:
		picks.Methods = s.lookupList(ctx, m, ui.LookupPaymentMethod, company)
	}
	return picks
}

// peopleChoices are the people a customer or a dispute case may be
// assigned to: the tenant's active people for a person who may read them
// (one page, the API's largest), and the person themselves always among
// them, by name (by id when they have none); the API checks whoever is
// chosen.
func (s *Server) peopleChoices(ctx context.Context, p *person, m me) []ui.Option {
	people := map[string]string{}
	if m.may(permReadAccess) {
		res, err := s.API.ListPrincipals(ctx, gen.ListPrincipalsParams{Kind: gen.NewOptString("human"), Status: gen.NewOptString("active"),
			PageSize: gen.NewOptInt32(maxCollPeople)})
		if page, ok := res.(*gen.PrincipalPage); ok {
			for _, pr := range page.Items {
				people[pr.ID.String()] = pr.DisplayName
			}
		} else {
			s.warnUnread(ctx, "web: the people could not be read", "listPrincipals", res, err)
		}
	}
	if _, listed := people[m.ID.String()]; !listed {
		people[m.ID.String()] = s.names(ctx, p, []uuid.UUID{m.ID})[m.ID].Text
	}
	out := make([]ui.Option, 0, len(people))
	for id, name := range people {
		out = append(out, ui.Option{Value: id, Text: cmp.Or(name, id)})
	}
	sortOptions(out)
	return out
}

// contactZone is the company's time zone a contact's time is typed in,
// and, fresh, the contact's date and time are now there; "" when the
// company's day cannot be read (its time is then UTC).
func (s *Server) contactZone(ctx context.Context, m me, t collTyped, fresh bool) string {
	day, loc := s.companyClock(ctx, m, t.values[ui.FieldCompany])
	if fresh && day != "" {
		now := s.now().In(loc)
		t.values[ui.FieldCollContactDate], t.values[ui.FieldCollContactTime] = day, now.Format("15:04")
	}
	return loc.String()
}

// companyClock is the company's date today and its time zone as the API
// gives them (getLegalEntityToday); "" and UTC when they cannot be read
// (logged), or the zone is one the server does not know.
func (s *Server) companyClock(ctx context.Context, m me, company string) (string, *time.Location) {
	id, err := uuid.Parse(company)
	if err != nil || !m.may(permReadCompanies) {
		return "", time.UTC
	}
	res, err := s.API.GetLegalEntityToday(ctx, gen.GetLegalEntityTodayParams{ID: id})
	day, ok := res.(*gen.LegalEntityToday)
	if !ok {
		s.warnUnread(ctx, "web: the company's date could not be read", "getLegalEntityToday", res, err)
		return "", time.UTC
	}
	loc, err := time.LoadLocation(day.TimeZone)
	if err != nil {
		return day.Date.Format(time.DateOnly), time.UTC
	}
	return day.Date.Format(time.DateOnly), loc
}

// collCustomerItems fills a promise's or a block's form with the customer
// chosen and a page of its open items in the company; fresh, a promise's
// currency is the company's and its date the company's today. It returns
// the status what was named calls for (0 when all is well, -1 when the
// answer is already written).
func (s *Server) collCustomerItems(w http.ResponseWriter, r *http.Request, p *person, m me, kind string, t *collTyped, f *ui.CollForm) int {
	ctx := r.Context()
	company, err := uuid.Parse(t.values[ui.FieldCompany])
	typed, chosen := t.values[ui.FieldCollCustomer], t.values[ui.FieldCollCustomerID]
	if err != nil || (typed == "" && chosen == "") {
		return 0
	}
	if kind == ui.CollPromises {
		if t.values[ui.FieldCurrency] = s.entities(ctx, m)[company].LocalCurrency; t.values[ui.FieldDate] == "" {
			t.values[ui.FieldDate] = s.today(ctx, m, company.String())
		}
	}
	customer, why := s.collCustomer(ctx, m, typed, chosen)
	if why != "" {
		t.fail(ui.FieldCollCustomer, why)
		return http.StatusUnprocessableEntity
	}
	f.Customer, f.CustomerID = &ui.PartyName{Number: customer.Number, Name: customer.Name}, customer.ID.String()
	res, err := s.API.ListOpenItems(ctx, itemQuery{company: company, supplier: customer.ID}.params(maxClearingItems, t.page, false))
	page, ok := res.(*gen.OpenItemPage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, i18n.CollRecProblems, "listOpenItems", res, err, i18n.CollRecItemsRefused, "coll-items-refusal")
		if !shown {
			return -1
		}
		f.ItemsRefusal = refused
		return refusalStatus(res)
	}
	rows := itemRows(page.Items, itemQuery{supplier: customer.ID}, customer.Number+" "+customer.Name, nil)
	for i, it := range page.Items {
		value := downPaymentValue(it)
		f.Items = append(f.Items, ui.ClearingChoice{Value: value, Item: rows[i], Chosen: slices.Contains(t.items, value)})
	}
	if next, ok := page.NextPageToken.Get(); ok {
		q := url.Values{ui.FieldCompany: {company.String()}, ui.FieldCollCustomer: {customer.Number}, ui.FieldPage: {next}}
		f.More = ui.CollNewPath(kind, q)
	}
	return 0
}

// collCustomer is the customer a form names: the one chosen by its id
// (read again by it, for its number and name), else the one picked from
// the customers' list, else the one typed; or why there is none.
func (s *Server) collCustomer(ctx context.Context, m me, typed, chosen string) (gen.BusinessPartner, i18n.Key) {
	if id, err := uuid.Parse(chosen); err == nil {
		if b, ok := s.partnersByID(ctx, m, "the form's customer", []gen.OptUUID{gen.NewOptUUID(id)})[id]; ok {
			return b, ""
		}
		// A person who reads the customers' pick list and not the partners
		// is shown the customer by its number and name from the list.
		if e, listed := s.pickedNames(ctx, m, ui.LookupCustomer, uuid.Nil)[id]; listed {
			return gen.BusinessPartner{ID: id, Number: e.Code, Name: e.Name}, ""
		}
		return gen.BusinessPartner{ID: id, Number: id.String()}, ""
	}
	if typed == "" {
		return gen.BusinessPartner{}, i18n.CollRecCustomerNeeded
	}
	if picked, picks, why := s.pickedCustomerOf(ctx, m, typed, false); picks {
		return picked, why
	}
	return s.typedCustomerOf(ctx, typed)
}

// collCreate records the kind's record: done, the person goes to its page,
// which says so; refused, the form says why with what was typed kept.
func (s *Server) collCreate(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		key, ok := s.formKey(w, r, ui.CollNewPath(kind, nil), i18n.CollRecBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := collTypedFrom(r.PostForm)
		if !m.may(collKinds[kind].write) {
			s.showCollForm(w, r, p, m, kind, http.StatusForbidden, t, nil, false)
			return
		}
		res, err, checked := s.collSend(r, m, kind, &t, key)
		if !checked {
			s.showCollForm(w, r, p, m, kind, http.StatusUnprocessableEntity, t, nil, false)
			return
		}
		if id, done := collCreated(res); done {
			http.Redirect(w, r, collCreatedPath(kind, id)+"?done="+collKinds[kind].created, http.StatusSeeOther) // #nosec G710 -- a fixed path, a UUID and a fixed word
			return
		}
		if prob, show := s.refusal(w, r, p, collKinds[kind].create, res, err); show {
			collRefusedFields(&t, prob)
			s.showCollForm(w, r, p, m, kind, int(prob.Status), t, explainIn(i18n.CollRecProblems, i18n.CollRecRefused, prob, m), false)
		}
	}
}

// collCreatedPath is the page of the record a kind's form created: a
// credit memo request's refund is a refund.
func collCreatedPath(kind string, id uuid.UUID) string {
	if kind == ui.CollRequestRefund {
		return ui.CustomerRefundPath(id.String())
	}
	return ui.CollRecordPath(kind, id.String())
}

// collCreated is the id of the record an answer created.
func collCreated(res any) (uuid.UUID, bool) {
	switch got := res.(type) {
	case *gen.CollectorAssignmentHeaders:
		return got.Response.ID, true
	case *gen.CustomerContactHeaders:
		return got.Response.ID, true
	case *gen.PromiseToPayHeaders:
		return got.Response.ID, true
	case *gen.DunningBlockHeaders:
		return got.Response.ID, true
	case *gen.DisputeCaseHeaders:
		return got.Response.ID, true
	case *gen.CustomerDownPaymentHeaders:
		return got.Response.ID, true
	case *gen.CustomerRefundHeaders:
		return got.Response.ID, true
	}
	return uuid.Nil, false
}

// collAPIFields are the API's names of the fields a refusal names, as the
// forms name them.
var collAPIFields = map[string]string{"customer_id": ui.FieldCollCustomer, "collector_id": ui.FieldCollCollector, "contacted_at": ui.FieldCollContactTime,
	"outcome": ui.FieldOutcome, "note": ui.FieldCollNote, "contact_name": ui.FieldCollContactName, "resubmission_date": ui.FieldCollResubmission,
	"promised_amount": ui.FieldCollAmount, "promised_amount.currency": ui.FieldCollAmount, "promised_date": ui.FieldDate, "reason": ui.FieldCollReason,
	"valid_to": ui.FieldValidTo, "assignee_id": ui.FieldCollAssignee, "amount": ui.FieldCollAmount, "amount.currency": ui.FieldCurrency,
	"tax_code": ui.FieldCollTaxCode, "tax_jurisdiction": ui.FieldCollJurisdiction, "due_date": ui.FieldCollDueDate, "reference": ui.FieldCollReference,
	"payment_method": ui.FieldCollPaymentMethod}

// collRefusedFields puts the API's refusal at the fields it names, in the
// catalog's words or by its code.
func collRefusedFields(t *collTyped, prob gen.Problem) {
	for _, fe := range prob.Errors {
		if field, known := collAPIFields[fe.Field]; known {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[field] = ui.FormSaid{Key: i18n.CollRecProblems[prob.Code], Code: prob.Code}
		}
	}
}

// collParties are the company and the customer a form names; what is
// wrong with them is said at their fields. A form that chose its customer
// first (a promise, a block, a dispute case) names it by the id it chose.
func (s *Server) collParties(ctx context.Context, m me, kind string, t *collTyped) (uuid.UUID, gen.BusinessPartner) {
	company, err := uuid.Parse(t.values[ui.FieldCompany])
	if err != nil {
		t.fail(ui.FieldCompany, i18n.CollRecCompanyNeeded)
	}
	if kind == ui.CollRequestRefund {
		return company, gen.BusinessPartner{}
	}
	if ui.CollChooses(kind) && t.values[ui.FieldCollCustomerID] == "" {
		t.fail(ui.FieldCollCustomer, i18n.CollRecCustomerNeeded)
		return company, gen.BusinessPartner{}
	}
	customer, why := s.collCustomer(ctx, m, t.values[ui.FieldCollCustomer], t.values[ui.FieldCollCustomerID])
	if why != "" {
		t.fail(ui.FieldCollCustomer, why)
	}
	return company, customer
}

// collSend checks what was typed, looks the customer up and sends the
// kind's write; checked is false, nothing sent, when something typed is
// wrong (said at its field).
func (s *Server) collSend(r *http.Request, m me, kind string, t *collTyped, key string) (any, error, bool) {
	ctx := r.Context()
	company, customer := s.collParties(ctx, m, kind, t)
	switch kind {
	case ui.CollCollectors:
		body, ok := collectorBody(t, company, customer.ID)
		if !ok || t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateCollectorAssignment(ctx, &body, gen.CreateCollectorAssignmentParams{IdempotencyKey: key})
		return res, err, true
	case ui.CollContacts:
		_, loc := s.companyClock(ctx, m, t.values[ui.FieldCompany])
		body := contactBody(t, company, customer.ID, loc)
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateCustomerContact(ctx, &body, gen.CreateCustomerContactParams{IdempotencyKey: key})
		return res, err, true
	case ui.CollPromises:
		body := promiseBody(r, t, company, customer.ID)
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreatePromiseToPay(ctx, &body, gen.CreatePromiseToPayParams{IdempotencyKey: key})
		return res, err, true
	case ui.CollDownPayments, ui.CollRefunds, ui.CollRequestRefund:
		return s.arRequestSend(r, m, kind, t, key, company, customer.ID)
	case ui.CollDisputes:
		body := disputeBody(r, t, company)
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateDisputeCase(ctx, &body, gen.CreateDisputeCaseParams{IdempotencyKey: key})
		return res, err, true
	default:
		body := blockBody(t, company, customer.ID)
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.CreateDunningBlock(ctx, &body, gen.CreateDunningBlockParams{IdempotencyKey: key})
		return res, err, true
	}
}

// collectorBody is the assignment to send; ok is false when no collector
// is chosen.
func collectorBody(t *collTyped, company, customer uuid.UUID) (gen.CollectorAssignmentCreate, bool) {
	collector, err := uuid.Parse(t.values[ui.FieldCollCollector])
	if err != nil {
		t.fail(ui.FieldCollCollector, i18n.CollRecCollectorNeeded)
		return gen.CollectorAssignmentCreate{}, false
	}
	return gen.CollectorAssignmentCreate{LegalEntityID: company, CustomerID: customer, CollectorID: collector}, true
}

// contactBody is the contact to send, its time read in the company's
// zone; what is wrong is said at its field.
func contactBody(t *collTyped, company, customer uuid.UUID, loc *time.Location) gen.CustomerContactCreate {
	v := t.values
	body := gen.CustomerContactCreate{LegalEntityID: company, CustomerID: customer, Outcome: v[ui.FieldOutcome]}
	day, dayErr := dateParam(v[ui.FieldCollContactDate])
	switch {
	case v[ui.FieldCollContactDate] == "":
		t.fail(ui.FieldCollContactDate, i18n.CollRecDateNeeded)
	case dayErr != "":
		t.fail(ui.FieldCollContactDate, dayErr)
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", v[ui.FieldCollContactDate]+" "+v[ui.FieldCollContactTime], loc)
	if dayErr == "" && day.Set && err != nil {
		t.fail(ui.FieldCollContactTime, i18n.CollRecTimeInvalid)
	}
	body.ContactedAt = at
	if body.Outcome == "" {
		t.fail(ui.FieldOutcome, i18n.CollRecOutcomeNeeded)
	}
	collOptional(t, ui.FieldCollContactName, maxContactName, &body.ContactName)
	collOptional(t, ui.FieldCollNote, maxContactNote, &body.Note)
	resubmit, why := dateParam(v[ui.FieldCollResubmission])
	if why != "" {
		t.fail(ui.FieldCollResubmission, why)
	}
	body.ResubmissionDate = resubmit
	return body
}

// collOptional sets an optional text typed, said too long past longest.
func collOptional(t *collTyped, field string, longest int, to *gen.OptString) {
	v := t.values[field]
	if v == "" {
		return
	}
	if utf8.RuneCountInString(v) > longest {
		t.fail(field, i18n.CollRecTooLong)
	}
	*to = gen.NewOptString(v)
}

// promiseBody is the promise to send: its amount in the company's
// currency typed in the person's locale, its date, and the items chosen.
func promiseBody(r *http.Request, t *collTyped, company, customer uuid.UUID) gen.PromiseToPayCreate {
	v := t.values
	body := gen.PromiseToPayCreate{LegalEntityID: company, CustomerID: customer}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	amount, valid := loc.Amount(v[ui.FieldCollAmount])
	switch {
	case v[ui.FieldCollAmount] == "":
		t.fail(ui.FieldCollAmount, i18n.CollRecAmountNeeded)
	case !valid:
		t.fail(ui.FieldCollAmount, i18n.CollectionAmountInvalid)
	}
	body.PromisedAmount = gen.Money{Amount: amount, Currency: r.PostForm.Get(ui.FieldCurrency)}
	day, why := dateParam(v[ui.FieldDate])
	switch {
	case v[ui.FieldDate] == "":
		t.fail(ui.FieldDate, i18n.CollRecDateNeeded)
	case why != "":
		t.fail(ui.FieldDate, why)
	}
	body.PromisedDate = day.Value
	for _, c := range t.items {
		if ref, ok := downPaymentRef(c); ok {
			body.Items = append(body.Items, gen.PromiseToPayItemRef(ref))
		}
	}
	if len(body.Items) == 0 {
		t.fail(ui.FieldClearingItem, i18n.CollRecItemsNeeded)
	}
	return body
}

// blockBody is the block to send: its reason, its end date and the item
// chosen, none for the whole customer.
func blockBody(t *collTyped, company, customer uuid.UUID) gen.DunningBlockCreate {
	v := t.values
	body := gen.DunningBlockCreate{LegalEntityID: company, CustomerID: customer, Reason: v[ui.FieldCollReason]}
	if why := collectionReason(v[ui.FieldCollReason], maxBlockReason); why != "" {
		t.fail(ui.FieldCollReason, why)
	}
	day, why := dateParam(v[ui.FieldValidTo])
	switch {
	case v[ui.FieldValidTo] == "":
		t.fail(ui.FieldValidTo, i18n.CollRecDateNeeded)
	case why != "":
		t.fail(ui.FieldValidTo, why)
	}
	body.ValidTo = day.Value
	if c := v[ui.FieldCollItemChoice]; c != "" {
		ref, ok := downPaymentRef(c)
		if !ok {
			t.fail(ui.FieldCollItemChoice, i18n.CollRecItemsNeeded)
		}
		body.FiscalYear, body.JournalEntryID, body.LineNo = gen.NewOptInt32(ref.FiscalYear), gen.NewOptUUID(ref.JournalEntryID), gen.NewOptInt32(ref.LineNo)
	}
	return body
}

// disputeBody is the case to open: the reason, the assignee and the note
// typed, and each item listed with an amount typed, in the item's own
// currency (the form's hidden one), in the order the form listed them.
func disputeBody(r *http.Request, t *collTyped, company uuid.UUID) gen.DisputeCaseCreate {
	v := t.values
	body := gen.DisputeCaseCreate{LegalEntityID: company, Reason: v[ui.FieldCollReason]}
	if why := collectionReason(v[ui.FieldCollReason], maxBlockReason); why != "" {
		t.fail(ui.FieldCollReason, why)
	}
	if id, err := uuid.Parse(v[ui.FieldCollAssignee]); err == nil {
		body.AssigneeID = gen.NewOptUUID(id)
	}
	collOptional(t, ui.FieldCollNote, maxContactNote, &body.Note)
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	for _, item := range t.items {
		field, typed := ui.FieldCollDisputed+item, v[ui.FieldCollDisputed+item]
		ref, ok := downPaymentRef(item)
		if typed == "" || !ok {
			continue
		}
		amount, valid := loc.Amount(typed)
		if !valid {
			t.fail(field, i18n.CollectionAmountInvalid)
		}
		body.Items = append(body.Items, gen.DisputeCaseItemCreate{FiscalYear: ref.FiscalYear, JournalEntryID: ref.JournalEntryID, LineNo: ref.LineNo,
			DisputedAmount: gen.Money{Amount: amount, Currency: v[ui.FieldCollCurrencyOf+item]}})
	}
	if len(body.Items) == 0 {
		t.fail(ui.FieldClearingItem, i18n.CollRecDisputeAmountsNeeded)
	}
	return body
}
