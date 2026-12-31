package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A supplier's page (batch 117, lane suppliers) reads the supplier, a
// page of its bank accounts and of its changes, the companies' names and
// the principals': with getCurrentPrincipal six calls (ADR-0052 §10).
// The decisions on it are the block, which the API applies at once, and
// the request to unblock it, which waits for approval (ADR-0052 §7: the
// API decides each call); each is a real form with the supplier's ETag as
// If-Match and its own idempotency key.

// The page's lists show supplierListSize bank accounts and changes a
// page, each paged by its own token.
const supplierListSize = 25

// The values of the open enumerations of a supplier's page the catalog
// names, and the notices of what was just done.
var (
	supplierRoles   = map[string]i18n.Key{"supplier": i18n.SupplierRoleSupplier, "customer": i18n.SupplierRoleCustomer}
	addressPurposes = map[string]i18n.Key{"legal": i18n.SupplierAddressLegal, "remit_to": i18n.SupplierAddressRemitTo,
		"order_from": i18n.SupplierAddressOrderFrom, "ship_from": i18n.SupplierAddressShipFrom}
	accountPurposes  = map[string]i18n.Key{"payments": i18n.SupplierAccountPayments, "collections": i18n.SupplierAccountCollections}
	accountSchemes   = map[string]i18n.Key{"iban": i18n.SupplierSchemeIBAN, "domestic": i18n.SupplierSchemeDomestic, "ca": i18n.SupplierSchemeCA}
	registrationType = map[string]i18n.Key{"TL": i18n.SupplierRegistrationTL, "EID": i18n.SupplierRegistrationEID, "PAS": i18n.SupplierRegistrationPAS,
		"CD": i18n.SupplierRegistrationCD}
	changeKinds = map[string]i18n.Key{"create": i18n.SupplierChangeCreate, "update": i18n.SupplierChangeUpdate,
		"bank_change": i18n.SupplierChangeBank, "block": i18n.SupplierChangeBlock, "unblock": i18n.SupplierChangeUnblock}
	changeStatuses = map[string]i18n.Key{"pending": i18n.SupplierChangePending, "applied": i18n.SupplierChangeAppliedStatus,
		"rejected": i18n.SupplierChangeRejected, "cancelled": i18n.SupplierChangeCancelled}
	duplicateMatches = map[string]i18n.Key{"tax_registration_number": i18n.SupplierMatchTax, "name_and_country": i18n.SupplierMatchName}
	supplierDone     = map[string]i18n.Key{"created": i18n.SupplierDoneCreated, ui.SupplierBlock: i18n.SupplierDoneBlocked,
		ui.SupplierUnblock: i18n.SupplierDoneUnblock, "bank_change": i18n.BankChangeDone, "bank_end": i18n.BankEndDone, "change": i18n.PartnerChangeDone}
)

// supplierTyped is what the person sent in a decision's form that the API
// refused or that was not valid: the verb, the reason and its error.
type supplierTyped struct {
	verb, text string
	textErr    i18n.Key
}

// supplier is a supplier's page.
func (s *Server) supplier(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSupplier(w, r, p, m, id, http.StatusOK, supplierTyped{}, nil)
}

// supplierReading is a supplier's page's (readPartner,
// customers_document.go).
var supplierReading = partnerReading{one: i18n.SupplierOne, list: i18n.SupplierTitle, refused: i18n.SupplierRefusedTitle, path: ui.SuppliersPath,
	problems: i18n.SupplierProblems}

// showSupplier reads the supplier and renders its page with status: the
// decision's form fresh (the supplier's current ETag, a new idempotency
// key) holding what the person typed, and the API's refusal of what they
// asked.
func (s *Server) showSupplier(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t supplierTyped, refused *ui.Refusal) {
	bp, tag, ok := s.readPartner(w, r, p, m, id, supplierReading)
	if !ok {
		return
	}
	q := r.URL.Query()
	sp := supplierPage(bp, s.companies(r.Context(), m))
	sp.Done, sp.Refusal = supplierDone[q.Get("done")], refused
	if !s.supplierLists(w, r, p, m, id, q, &sp) {
		return
	}
	sp.Action = supplierAction(bp, m, p, tag, t)
	partnerPages(&sp, id, m)
	s.render(w, r, status, ui.SupplierDocument(s.page(i18n.SupplierOne, ui.SuppliersPath, p, m), sp))
}

// supplierPage is the supplier's master data as the API answers it to
// the person: its data per company with the company by name (by its id
// when the person may not read the name), its addresses, its tax
// identifiers and its legal registration, masked as the API masks them.
func supplierPage(bp gen.BusinessPartner, companies map[uuid.UUID]string) ui.SupplierPage {
	sp := ui.SupplierPage{Number: bp.Number, Name: bp.Name, LegalName: bp.LegalName.Or(""), Country: bp.CountryCode, Language: bp.Language.Or(""),
		Kind: labelOf(supplierKinds, bp.Kind), Status: labelOf(supplierStatuses, bp.Status), Group: groupCompany(bp)}
	for _, role := range bp.Roles {
		sp.Roles = append(sp.Roles, labelOf(supplierRoles, role))
	}
	if at, ok := bp.PersonalDataBlockedAt.Get(); ok {
		sp.DataBlocked = &at
	}
	if at, ok := bp.PersonalDataDeletedAt.Get(); ok {
		sp.DataDeleted = &at
	}
	if reg, ok := bp.LegalRegistration.Get(); ok {
		sp.Registration = &ui.SupplierRegistration{Type: labelOf(registrationType, reg.Type), Last4: reg.IdentifierLast4, Authority: reg.Authority.Or(""),
			PassportCountry: reg.PassportCountry.Or("")}
	}
	for _, c := range bp.SupplierCompanies {
		name, named := companies[c.LegalEntityID]
		if !named {
			name = c.LegalEntityID.String()
		}
		sp.Companies = append(sp.Companies, ui.SupplierCompany{Company: name, Named: named, Term: c.PaymentTermCode, PlanningGroup: c.PlanningGroup.Or(""),
			PostingBlocked: c.IsPostingBlocked, PaymentBlocked: c.IsPaymentBlocked, Methods: c.PaymentMethods, Withholding: c.WithholdingTaxCodes})
	}
	for _, a := range bp.Addresses {
		v := ui.SupplierAddress{Purpose: labelOf(addressPurposes, a.Purpose), Line1: a.Line1, Line2: a.Line2.Or(""), City: a.City,
			PostalCode: a.PostalCode.Or(""), Region: a.Region.Or(""), Country: a.CountryCode, From: a.ValidFrom}
		if to, ok := a.ValidTo.Get(); ok {
			v.To = &to
		}
		sp.Addresses = append(sp.Addresses, v)
	}
	for _, id := range bp.TaxIdentifiers {
		sp.TaxIDs = append(sp.TaxIDs, ui.SupplierTaxID{Scheme: id.Scheme, Last4: id.ValueLast4, NonResident: id.NonResidentRegistration.Or(false)})
	}
	return sp
}

// groupCompany is the company of the group the supplier is, by its code
// and name as the API gives them to the person, by its id when it gives
// neither; "" when the supplier is none.
func groupCompany(bp gen.BusinessPartner) string {
	if g, ok := bp.GroupCompany.Get(); ok {
		if named := strings.TrimSpace(g.Code.Or("") + " " + g.Name.Or("")); named != "" {
			return named
		}
	}
	return idText(bp.GroupCompanyID)
}

// supplierLists reads a page of the supplier's bank accounts and one of
// its changes, the newest first, each at its own token. ok is false when
// the answer is already written; a refusal is shown in the list's place.
func (s *Server) supplierLists(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, sp *ui.SupplierPage) bool {
	ap := gen.ListBankAccountsParams{ID: id, PageSize: gen.NewOptInt32(supplierListSize)}
	if v := q.Get("accounts_page"); v != "" {
		ap.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListBankAccounts(r.Context(), ap)
	if page, ok := res.(*gen.BankAccountPage); ok {
		sp.Accounts = accountViews(page.Items, id)
		if next := page.NextPageToken.Or(""); next != "" {
			sp.AccountsMore = supplierPath(id) + "?" + with(without(q, "done"), "accounts_page", next).Encode()
		}
	} else if sp.AccountsError, ok = s.inPlace(w, r, p, m, i18n.SupplierProblems, "listBankAccounts", res, err, i18n.SupplierRefusedTitle, "accounts-refusal"); !ok {
		return false
	}
	cp := gen.ListPartnerChangesParams{PartnerID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(supplierListSize), OrderBy: gen.NewOptString("created_at desc")}
	if v := q.Get("changes_page"); v != "" {
		cp.PageToken = gen.NewOptString(v)
	}
	cres, err := s.API.ListPartnerChanges(r.Context(), cp)
	if page, ok := cres.(*gen.PartnerChangePage); ok {
		sp.Changes = s.changeViews(r, p, m, page.Items)
		if next := page.NextPageToken.Or(""); next != "" {
			sp.ChangesMore = supplierPath(id) + "?" + with(without(q, "done"), "changes_page", next).Encode()
		}
		return true
	}
	var ok bool
	sp.ChangesError, ok = s.inPlace(w, r, p, m, i18n.SupplierProblems, "listPartnerChanges", cres, err, i18n.SupplierRefusedTitle, "changes-refusal")
	return ok
}

// accountViews are a page of the supplier's bank accounts as the API
// answers them: the account number's last characters alone.
func accountViews(items []gen.BankAccount, partner uuid.UUID) []ui.SupplierAccount {
	out := make([]ui.SupplierAccount, 0, len(items))
	for _, a := range items {
		v := ui.SupplierAccount{Purpose: labelOf(accountPurposes, a.Purpose), Scheme: labelOf(accountSchemes, a.AccountScheme), Last4: a.AccountLast4,
			BIC: a.Bic.Or(""), Institution: a.InstitutionNumber.Or(""), Transit: a.TransitNumber.Or(""), Country: a.BankCountryCode, Holder: a.HolderName,
			From: a.ValidFrom, Path: ui.BankAccountPath(partner.String(), a.ID.String())}
		if to, ok := a.ValidTo.Get(); ok {
			v.To = &to
		}
		out = append(out, v)
	}
	return out
}

// changeViews are a page of the supplier's changes, each with who asked
// for it by name, the fields its payload names (their values, which the
// API masks, are not shown), what the API warned of, and its approval
// request for a person who may read one.
func (s *Server) changeViews(r *http.Request, p *person, m me, items []gen.PartnerChange) []ui.SupplierChange {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.RequestedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.SupplierChange, 0, len(items))
	for _, c := range items {
		v := ui.SupplierChange{Number: c.Number, Reason: c.Reason, Kind: labelOf(changeKinds, c.Kind), Status: labelOf(changeStatuses, c.Status),
			Fields: slices.Sorted(maps.Keys(c.Payload)), RequestedBy: names[c.RequestedBy], Created: c.CreatedAt}
		if at, ok := c.AppliedAt.Get(); ok {
			v.Applied = &at
		}
		if req, ok := c.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
			v.Request = ui.ApprovalsPath + "/" + req.String()
		}
		for _, w := range c.Warnings {
			v.Warnings = append(v.Warnings, ui.SupplierWarning{Code: w.Code, Message: w.Message})
		}
		for _, d := range c.PossibleDuplicates {
			dup := ui.SupplierDuplicate{Path: supplierPath(d.PartnerID), Number: d.Number, Name: d.Name}
			for _, match := range d.Matched {
				dup.Matched = append(dup.Matched, labelOf(duplicateMatches, match))
			}
			v.Duplicates = append(v.Duplicates, dup)
		}
		out = append(out, v)
	}
	return out
}

// supplierAction is the decision the page offers a person who may change
// suppliers (advisory, ADR-0052 §7: the API decides each call): the block
// of an active supplier, the request to unblock a blocked one; nil for
// none. The form holds what the person typed when it is the one they
// sent.
func supplierAction(bp gen.BusinessPartner, m me, p *person, tag string, t supplierTyped) *ui.SupplierAction {
	verb := map[string]string{"active": ui.SupplierBlock, "blocked": ui.SupplierUnblock}[bp.Status]
	if verb == "" || !m.may(permChangeSuppliers) {
		return nil
	}
	a := &ui.SupplierAction{Verb: verb, Action: supplierPath(bp.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if t.verb == verb {
		a.Text, a.TextError = t.text, t.textErr
	}
	return a
}

// decideSupplier takes the decision verb on the supplier: its block
// (blockBusinessPartner) or the request to unblock it
// (unblockBusinessPartner), each with a reason. Done, the supplier's page
// says so; refused, it is rendered again, fresh from the API, with the
// refusal and what was typed.
func (s *Server) decideSupplier(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, supplierPath(id), i18n.SupplierBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := supplierTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment)}
		if t.textErr = reasonError(t.text, true); t.textErr != "" {
			s.showSupplier(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		var res any
		body := &gen.ReasonInput{Reason: t.text}
		if verb == ui.SupplierBlock {
			res, err = s.API.BlockBusinessPartner(r.Context(), body, gen.BlockBusinessPartnerParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else { // ui.SupplierUnblock: the routes are the verbs of supplierOps
			res, err = s.API.UnblockBusinessPartner(r.Context(), body, gen.UnblockBusinessPartnerParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, done := res.(*gen.RequestBankAccountEndOKHeaders); done {
			http.Redirect(w, r, supplierPath(id)+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, supplierOps[verb].ID, res, err); show {
			s.showSupplier(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.SupplierProblems, i18n.SupplierDecisionRefusedTitle, prob, m))
		}
	}
}

// partnerPages are the partner's other pages (lane scrsales), each where
// the person may use it: its personal data (read by whoever reads the
// partner), a new bank account's request and a change of its master
// data.
func partnerPages(sp *ui.SupplierPage, id uuid.UUID, m me) {
	sp.Privacy = ui.PersonalDataPath(ui.SuppliersPath, id.String())
	if m.may(permChangeBank) {
		sp.NewAccount = ui.NewBankAccountPath(id.String())
	}
	if m.may(permChangeSuppliers) {
		sp.Change = ui.PartnerChangePath(id.String())
	}
}
