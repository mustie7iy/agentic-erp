package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The dunning e-mail addresses (lane scrdun; V071, ADR-0052 §2, ADR-0065
// As built V071): their list by company (listDunningRecipients), the form
// that adds one (createDunningRecipient) and the form that changes one
// (updateDunningRecipient). The API reads an address only in its list, so
// a change's form names the address by its company and customer, reads
// it from the list, and posts the version the list gave as If-Match: a
// change sent again never overwrites one it did not show. The forms check
// what they can read (a field left out, an address of a length the
// contract does not take) and leave every other rule to the API, whose
// refusal they show with what was typed kept.

// The contract's lengths of an address (DunningRecipientCreate.email).
const (
	minRecipientEmail = 3
	maxRecipientEmail = 254
)

// dunningRecipientDone are the notices of what was just done to an
// address.
var dunningRecipientDone = map[string]i18n.Key{"added": i18n.DunMailRecipientDoneAdded, "changed": i18n.DunMailRecipientDoneChanged}

// recipientFields are the forms' fields by the API's name of each (a
// FieldError names it so).
var recipientFields = map[string]string{"legal_entity_id": ui.FieldCompany, "customer_id": ui.FieldCollCustomer, "email": ui.FieldDunMailEmail}

// dunningRecipients is the addresses' list: a company's, or every
// company's the person may act in, by customer number as the API orders
// them.
func (s *Server) dunningRecipients(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	names := s.companies(ctx, m)
	l := ui.DunningRecipientList{Companies: companyOptions(names, q.Get(ui.FieldCompany)), Done: dunningRecipientDone[q.Get("done")]}
	write := m.may(permRunDunning)
	if write {
		l.New = ui.DunningRecipientNewFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
	}
	status := http.StatusOK
	company, token, valid := companyAndPage(q)
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.DunningRecipients(s.page(i18n.DunMailRecipientsTitle, ui.DunningPath, p, m), l))
		return
	}
	res, err := s.API.ListDunningRecipients(ctx, gen.ListDunningRecipientsParams{LegalEntityID: company, PageSize: gen.NewOptInt32(collectionPageSize),
		PageToken: token})
	if page, ok := res.(*gen.DunningRecipientPage); ok {
		for _, rc := range page.Items {
			row := ui.DunningRecipientRow{Customer: rc.CustomerNumber, Company: cmp.Or(names[rc.LegalEntityID], rc.LegalEntityID.String()),
				Email: rc.Email, Changed: rc.UpdatedAt}
			if write {
				row.Change = ui.DunningRecipientChangeFor(rc.ID.String(), rc.LegalEntityID.String(), rc.CustomerID.String())
			}
			l.Rows = append(l.Rows, row)
		}
		l.More = nextList(ui.DunningRecipientsFor, without(q, "done"), page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listDunningRecipients", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.DunMailRecipientProblems, i18n.DunMailRecipientsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.DunningRecipients(s.page(i18n.DunMailRecipientsTitle, ui.DunningPath, p, m), l))
}

// recipientTyped is what a form's address names or the form sent, by
// field, what is wrong with each, a change's If-Match and the API's
// refusal.
type recipientTyped struct {
	v       map[string]string
	errs    map[string]ui.FormSaid
	ifMatch string
	refusal *ui.Refusal
}

// recipientTypedFrom is what the values name: a new address's company and
// customer, a change's company and customer by id, and the address.
func recipientTypedFrom(v url.Values) recipientTyped {
	t := recipientTyped{v: map[string]string{}, ifMatch: v.Get(ui.FieldIfMatch)}
	for _, name := range []string{ui.FieldCompany, ui.FieldCollCustomer, ui.FieldCollCustomerID, ui.FieldDunMailEmail} {
		t.v[name] = strings.TrimSpace(v.Get(name))
	}
	return t
}

// say records what the form says of a field.
func (t *recipientTyped) say(field string, said ui.FormSaid) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = said
}

// checkEmail says what is wrong with the address before the API is
// called: left out, or of a length the contract does not take. Whether it
// is an address is the API's to say.
func (t *recipientTyped) checkEmail() {
	switch n := utf8.RuneCountInString(t.v[ui.FieldDunMailEmail]); {
	case n == 0:
		t.say(ui.FieldDunMailEmail, ui.FormSaid{Key: i18n.DunMailAddressNeeded})
	case n < minRecipientEmail || n > maxRecipientEmail:
		t.say(ui.FieldDunMailEmail, ui.FormSaid{Key: i18n.DunMailAddressLength})
	}
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name.
func (t *recipientTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.DunMailRecipientProblems, i18n.DunMailRecipientRefused, prob, m)
	why := ui.FormSaid{Key: i18n.DunMailRecipientProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if field, ok := recipientFields[fe.Field]; ok {
			t.say(field, why)
		}
	}
}

// recipientMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not write addresses,
// the page that says so with 403 and no form.
func (s *Server) recipientMay(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permRunDunning) {
		s.render(w, r, http.StatusForbidden, ui.DunningRecipientPage(s.page(i18n.DunMailRecipientsTitle, ui.DunningPath, p, m),
			ui.DunningRecipientForm{Barred: true, Edit: edit}))
		return m, false
	}
	return m, ok
}

// newDunningRecipient is the form that adds an address, filled with what
// its address names (a company, a customer's number).
func (s *Server) newDunningRecipient(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.recipientMay(w, r, p, false)
	if !ok {
		return
	}
	s.showNewRecipient(w, r, p, m, http.StatusOK, recipientTypedFrom(r.URL.Query()))
}

// showNewRecipient renders the form that adds an address with status, a
// fresh idempotency key and what was typed; its company is the one named,
// else the one of the page the person came from (defaultCompany).
func (s *Server) showNewRecipient(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t recipientTyped) {
	options := companyOptions(s.companies(r.Context(), m), t.v[ui.FieldCompany])
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), options)
	s.render(w, r, status, ui.DunningRecipientPage(s.page(i18n.DunMailRecipientsTitle, ui.DunningPath, p, m), ui.DunningRecipientForm{
		Action: ui.DunningRecipientNewPath, CSRF: p.CSRF, Key: uuid.NewString(), Values: t.v, Errors: t.errs, Companies: options,
		Customers: s.lookupOf(m, ui.LookupCustomer), Refusal: t.refusal}))
}

// createDunningRecipient adds the address (createDunningRecipient): the
// customer typed is looked up once everything else is right, so a send
// that cannot go makes no call. Added, the person goes to the company's
// list, which shows it; refused, the form says why and keeps what was
// typed.
func (s *Server) createDunningRecipient(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.DunningRecipientsPath, i18n.DunMailRecipientsBack)
	if !ok {
		return
	}
	m, ok := s.recipientMay(w, r, p, false)
	if !ok {
		return
	}
	t := recipientTypedFrom(r.PostForm)
	company, err := uuid.Parse(t.v[ui.FieldCompany])
	if err != nil {
		t.say(ui.FieldCompany, ui.FormSaid{Key: i18n.CollectionCompanyNeeded})
	}
	if t.v[ui.FieldCollCustomer] == "" {
		t.say(ui.FieldCollCustomer, ui.FormSaid{Key: i18n.CollRecCustomerNeeded})
	}
	t.checkEmail()
	var customer uuid.UUID
	if len(t.errs) == 0 {
		var why i18n.Key
		if customer, why = s.customerID(r.Context(), m, t.v[ui.FieldCollCustomer]); why != "" {
			t.say(ui.FieldCollCustomer, ui.FormSaid{Key: why})
		}
	}
	if len(t.errs) > 0 {
		s.showNewRecipient(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CreateDunningRecipient(r.Context(), &gen.DunningRecipientCreate{LegalEntityID: company, CustomerID: customer,
		Email: t.v[ui.FieldDunMailEmail]}, gen.CreateDunningRecipientParams{IdempotencyKey: key})
	if _, ok := res.(*gen.DunningRecipientHeaders); ok {
		http.Redirect(w, r, ui.DunningRecipientsFor(url.Values{ui.FieldCompany: {company.String()}, "done": {"added"}}), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createDunningRecipient", res, err); show {
		t.refuse(prob, m)
		s.showNewRecipient(w, r, p, m, int(prob.Status), t)
	}
}

// recipientOf reads the address the path names from the addresses' list
// of the customer in the company, the only read the API has of one. ok is
// false when the answer is written: not found for ids that are none, a
// customer without an address there or an address that is not the one
// the path names, or the API's refusal on a page of its own.
func (s *Server) recipientOf(w http.ResponseWriter, r *http.Request, p *person, m me, company, customer string) (gen.DunningRecipient, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	c, companyOK := idParam(company)
	cu, customerOK := idParam(customer)
	if err != nil || !companyOK || !customerOK || !c.Set || !cu.Set {
		s.notFound(w, r)
		return gen.DunningRecipient{}, false
	}
	res, err := s.API.ListDunningRecipients(r.Context(), gen.ListDunningRecipientsParams{LegalEntityID: c, CustomerID: cu})
	page, ok := res.(*gen.DunningRecipientPage)
	if !ok {
		s.noCollectionDocument(w, r, p, m, "listDunningRecipients", res, err, i18n.DunMailRecipientChangeTitle, ui.DunningRecipientsPath)
		return gen.DunningRecipient{}, false
	}
	if len(page.Items) == 0 || page.Items[0].ID != id {
		s.notFound(w, r)
		return gen.DunningRecipient{}, false
	}
	return page.Items[0], true
}

// dunningRecipientChange is the form that changes the address its
// address names, holding the address and the version the list gave.
func (s *Server) dunningRecipientChange(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.recipientMay(w, r, p, true)
	if !ok {
		return
	}
	t := recipientTypedFrom(r.URL.Query())
	rc, ok := s.recipientOf(w, r, p, m, t.v[ui.FieldCompany], t.v[ui.FieldCollCustomerID])
	if !ok {
		return
	}
	t.v[ui.FieldDunMailEmail], t.ifMatch = rc.Email, etag.Format(rc.Version)
	s.showRecipientChange(w, r, p, m, http.StatusOK, rc, t)
}

// showRecipientChange renders an address's change with status: under its
// customer's number and its company's name (its id when the name cannot
// be read), with what was typed and the If-Match the form was opened
// with.
func (s *Server) showRecipientChange(w http.ResponseWriter, r *http.Request, p *person, m me, status int, rc gen.DunningRecipient, t recipientTyped) {
	company := cmp.Or(s.companies(r.Context(), m)[rc.LegalEntityID], rc.LegalEntityID.String())
	s.render(w, r, status, ui.DunningRecipientPage(s.page(i18n.DunMailRecipientsTitle, ui.DunningPath, p, m), ui.DunningRecipientForm{
		Edit: true, Action: ui.DunningRecipientSavePath(rc.ID.String()), CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.ifMatch, Values: t.v,
		Errors: t.errs, Refusal: t.refusal, Customer: rc.CustomerNumber, Company: company}))
}

// updateDunningRecipient changes the address (updateDunningRecipient) at
// the version its form was opened with. The address is read again by the
// company and customer the form names (recipientOf), and one that is not
// the address posted to is not found. Changed, the person goes to the company's list,
// which shows it; refused, the form says why and keeps what was typed.
func (s *Server) updateDunningRecipient(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.DunningRecipientsPath, i18n.DunMailRecipientsBack)
	if !ok {
		return
	}
	m, ok := s.recipientMay(w, r, p, true)
	if !ok {
		return
	}
	t := recipientTypedFrom(r.PostForm)
	rc, ok := s.recipientOf(w, r, p, m, t.v[ui.FieldCompany], t.v[ui.FieldCollCustomerID])
	if !ok {
		return
	}
	if t.checkEmail(); len(t.errs) > 0 {
		s.showRecipientChange(w, r, p, m, http.StatusUnprocessableEntity, rc, t)
		return
	}
	res, err := s.API.UpdateDunningRecipient(r.Context(), &gen.DunningRecipientUpdate{Email: t.v[ui.FieldDunMailEmail]},
		gen.UpdateDunningRecipientParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateDunningRecipientOKHeaders); ok {
		http.Redirect(w, r, ui.DunningRecipientsFor(url.Values{ui.FieldCompany: {rc.LegalEntityID.String()}, "done": {"changed"}}),
			http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateDunningRecipient", res, err); show {
		t.refuse(prob, m)
		s.showRecipientChange(w, r, p, m, int(prob.Status), rc, t)
	}
}
