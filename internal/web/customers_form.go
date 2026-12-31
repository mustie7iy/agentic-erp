package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The new customer's form (batch 119, lane customers): it requests a
// business partner with the role customer (createBusinessPartner), which
// the API creates pending together with the change whose approval makes
// it active. The form is the new supplier's (suppliers_form.go) without
// the bank account: the customer itself and, each or none, its data in
// one company (the receivables reconciliation account by its number,
// looked up in the company's chart before the write, and the payment
// terms), its legal address and its tax numbers. A person who may
// not request partners is told so with no form, and nothing is read.

// customerFields are the form's fields: the supplier's, but the bank
// account, with the company's data sent as customer_companies.
var customerFields = func() []supplierField {
	var out []supplierField
	for _, f := range supplierFields {
		switch f.group {
		case groupBank:
			continue
		case groupCompanyData:
			f.api = strings.Replace(f.api, "supplier_companies", "customer_companies", 1)
		}
		out = append(out, f)
	}
	return out
}()

// customerBody is the request the checked draft makes: a customer, with
// each group that is sent; the reconciliation account is the one looked
// up.
func customerBody(d supplierDraft, account uuid.UUID) gen.BusinessPartnerCreate {
	b := d.partner("customer")
	if d.sent()[groupCompanyData] {
		b.CustomerCompanies = []gen.CustomerCompanyInput{{LegalEntityID: uuid.MustParse(d.values[ui.FieldCompany]), ReconciliationAccountID: account,
			PaymentTermCode: d.values[ui.FieldSupplierTerm]}}
	}
	return b
}

// newCustomer is the new customer's form, empty.
func (s *Server) newCustomer(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showNewCustomer(w, r, p, m, http.StatusOK, supplierDraft{fields: customerFields, values: map[string]string{}})
}

// showNewCustomer renders the form with status, fresh (a new idempotency
// key), holding what was sent and what is wrong with it; for a person who
// may not request partners, the notice alone with 403.
func (s *Server) showNewCustomer(w http.ResponseWriter, r *http.Request, p *person, m me, status int, d supplierDraft) {
	shell := s.page(i18n.CustomerNewTitle, ui.CustomersPath, p, m)
	if !m.may(permCreateSuppliers) {
		s.render(w, r, http.StatusForbidden, ui.NewCustomer(shell, ui.CustomerForm{Barred: true}))
		return
	}
	f := ui.SupplierForm{PartnerLists: s.partnerLists(r.Context(), m), CSRF: p.CSRF, Key: uuid.NewString(),
		Companies: companyOptions(s.companies(r.Context(), m), d.values[ui.FieldCompany]),
		Values:    d.values, Errors: d.errs, Confirm: d.confirm, Confirmed: d.confirmed, Refusal: d.refusal,
		TaxNumbers: s.taxNumbers(r.Context(), m, d, d.values[ui.FieldSupplierCountry], askedMore(r))}
	s.render(w, r, status, ui.NewCustomer(shell, ui.CustomerForm{SupplierForm: f}))
}

// createCustomer requests the new customer (createBusinessPartner): done,
// the person goes to the customer's page, which shows it pending; not
// valid or refused, the form says why and keeps what was sent, but the
// tax identifier, which it never writes back.
func (s *Server) createCustomer(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCustomerPath, i18n.CustomerBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, customerFields)
	if !m.may(permCreateSuppliers) {
		s.showNewCustomer(w, r, p, m, http.StatusForbidden, d)
		return
	}
	if askedMore(r) {
		s.showNewCustomer(w, r, p, m, http.StatusOK, d)
		return
	}
	d.check()
	var account uuid.UUID
	if d.valid() && d.sent()[groupCompanyData] {
		account = s.reconciliationAccount(r.Context(), m, &d)
	}
	if !d.valid() {
		s.showNewCustomer(w, r, p, m, http.StatusUnprocessableEntity, d)
		return
	}
	body := customerBody(d, account)
	res, err := s.API.CreateBusinessPartner(r.Context(), &body, gen.CreateBusinessPartnerParams{IdempotencyKey: key})
	if created, ok := res.(*gen.BusinessPartnerHeaders); ok {
		// The address is the workspace's own path with the id the API gave
		// the customer, a UUID: nothing the form sent is in it.
		http.Redirect(w, r, customerPath(created.Response.ID)+"?done="+s.customerCreated(r.Context(), created.Response), http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, "createBusinessPartner", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.CustomerProblems, i18n.CustomerNewRefusedTitle, prob, m)
		s.showNewCustomer(w, r, p, m, int(prob.Status), d)
	}
}

// customerCreated is what the new customer's page says was done:
// "created_warned" when the API recorded a tax number with a warning,
// which the customer's page has no list of changes to show (a supplier's
// has). A change that could not be read is "created" alone.
func (s *Server) customerCreated(ctx context.Context, bp gen.BusinessPartner) string {
	if len(bp.TaxIdentifiers) == 0 {
		return "created"
	}
	res, err := s.API.ListPartnerChanges(ctx, gen.ListPartnerChangesParams{PartnerID: gen.NewOptUUID(bp.ID), Kind: gen.NewOptString("create")})
	page, ok := res.(*gen.PartnerChangePage)
	if !ok {
		s.warnUnread(ctx, "web: a new customer's change could not be read", "listPartnerChanges", res, err)
		return "created"
	}
	for _, c := range page.Items {
		if slices.ContainsFunc(c.Warnings, func(w gen.PartnerChangeWarning) bool { return w.Code == "partner.tax_number_mismatch" }) {
			return "created_warned"
		}
	}
	return "created"
}
