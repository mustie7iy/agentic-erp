package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A new legal hold (createLegalHold; ADR-0079 §13): of a company's fiscal
// year (archiving runs of it are refused while it holds) or of a
// business partner typed by its number (a personal data deletion run
// skips it), with the reason the API records. Human-only, for a person
// who may manage holds; the API decides the rest: a partner's hold needs
// access to every company (records.all_companies_required), a year must
// be set up for the company. Only the chosen scope's fields are sent.

// recordsHoldFields are the API's names of the form's fields, by the
// form's, which a refusal naming the API's field marks.
var recordsHoldFields = map[string]string{"scope": ui.FieldRecordsScope, "legal_entity_id": ui.FieldCompany, "fiscal_year": ui.FieldYear,
	"partner_id": ui.FieldRecordsPartner, "reason": ui.FieldRecordsReason}

// recordsTyped is a form as typed: its values, what is wrong with each,
// and the API's refusal.
type recordsTyped struct {
	values  map[string]string
	errs    map[string]i18n.Key
	refusal *ui.Refusal
}

// readRecordsForm reads the posted fields named, trimmed.
func readRecordsForm(r *http.Request, names ...string) recordsTyped {
	t := recordsTyped{values: map[string]string{}, errs: map[string]i18n.Key{}}
	for _, n := range names {
		t.values[n] = strings.TrimSpace(r.PostForm.Get(n))
	}
	return t
}

// checkCompanyYear says what is wrong with a company and a fiscal year:
// none chosen, none typed, or no year.
func (t *recordsTyped) checkCompanyYear() (uuid.UUID, int32) {
	company, err := uuid.Parse(t.values[ui.FieldCompany])
	if err != nil {
		t.errs[ui.FieldCompany] = i18n.RecordsCompanyNeeded
	}
	year, wrong := fiscalYear(t.values[ui.FieldYear])
	switch {
	case t.values[ui.FieldYear] == "":
		t.errs[ui.FieldYear] = i18n.RecordsYearNeeded
	case wrong != "":
		t.errs[ui.FieldYear] = i18n.RecordsYearInvalid
	}
	return company, year
}

// refused marks the fields the API's refusal names, by fields' names.
func (t *recordsTyped) refused(prob gen.Problem, fields map[string]string) {
	for _, fe := range prob.Errors {
		if name, ok := fields[fe.Field]; ok {
			t.errs[name] = i18n.RecordsFieldRefused
		}
	}
}

// recordsForm is the typed form as its page draws it, with its lists
// (ADR-0087): the fiscal years of the company chosen (none before one
// is: the list is asked for again when the company changes; a company
// chosen that has no fiscal year leaves the year typed) and the
// business partners a hold's partner is searched in.
func (s *Server) recordsForm(ctx context.Context, m me, p *person, t recordsTyped, key string, companies []ui.Option) ui.RecordsForm {
	years := s.lookupList(ctx, m, ui.LookupFiscalYear, uuidOr(t.values[ui.FieldCompany]))
	if uuidOr(t.values[ui.FieldCompany]) != uuid.Nil {
		years = listedOrTyped(years)
	}
	return ui.RecordsForm{CSRF: p.CSRF, Key: key, Companies: companies, Values: t.values, Errors: t.errs, Refusal: t.refusal,
		Years: years, Partners: s.lookupOf(m, ui.LookupPartner)}
}

// recordsPartnerKept is the partner the pick list leaves out, by its
// number as the partners' own read has it (ADR-0087 As built, batch
// 154, an agreed exception to the picker's rule). The API's list of
// business partners holds no partner whose personal data is blocked,
// and marks one blocked for posting as no longer chosen anew; a legal
// hold is placed on exactly such partners (it keeps their records from
// the deletion run), and the form resolved them by number before the
// lists. Only the whole number of a partner the person may read is
// taken: anything else stays "Choose an entry from the list.". A read
// refused or failed finds none (logged).
func (s *Server) recordsPartnerKept(ctx context.Context, number string) (uuid.UUID, bool) {
	res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Number: gen.NewOptString(number)})
	page, ok := res.(*gen.BusinessPartnerPage)
	if !ok {
		s.warnUnread(ctx, "web: a legal hold's partner outside the pick list could not be looked up", "listBusinessPartners", res, err)
		return uuid.Nil, false
	}
	for _, b := range page.Items {
		if b.Number == number {
			return b.ID, true
		}
	}
	return uuid.Nil, false
}

// recordsHoldMay is who the person is, and whether they may place a hold:
// a person who may not gets the page saying so (403).
func (s *Server) recordsHoldMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permRecordsHold) {
		s.render(w, r, http.StatusForbidden, ui.LegalHoldFormPage(s.page(i18n.RecordsBarredTitle, ui.LegalHoldsPath, p, m), ui.RecordsForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// recordsHoldNew is a new hold's form, of the scope, company and year
// the address names (a year of the retention status), a year of the
// company the person last looked at otherwise.
func (s *Server) recordsHoldNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.recordsHoldMay(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))
	t := recordsTyped{values: map[string]string{ui.FieldRecordsScope: q.Get(ui.FieldRecordsScope), ui.FieldYear: q.Get(ui.FieldYear),
		ui.FieldCompany: defaultCompany(q.Get(ui.FieldCompany), recentCompany(r), companies)}}
	if t.values[ui.FieldRecordsScope] == "" {
		t.values[ui.FieldRecordsScope] = "fiscal_year"
	}
	s.render(w, r, http.StatusOK, ui.LegalHoldFormPage(s.page(i18n.RecordsHoldNewTitle, ui.LegalHoldsPath, p, m), s.recordsForm(r.Context(), m, p, t, uuid.NewString(), companies)))
}

// recordsHoldCreate places the hold: done, the person goes to its page;
// not valid or refused, the form says why and keeps what was typed (its
// key too when the screen refused it, a new one after the API's).
func (s *Server) recordsHoldCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewLegalHoldPath, i18n.RecordsHoldBack)
	if !ok {
		return
	}
	m, ok := s.recordsHoldMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readRecordsForm(r, ui.FieldRecordsScope, ui.FieldCompany, ui.FieldYear, ui.FieldRecordsPartner)
	t.values[ui.FieldRecordsReason] = r.PostForm.Get(ui.FieldRecordsReason)
	companies := companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany])
	body, status := t.holdBody()
	if status == 0 && body.Scope == "business_partner" {
		var partner uuid.UUID
		if partner, status, ok = s.recordsPartner(w, r, p, m, &t); !ok {
			return
		}
		body.PartnerID = gen.NewOptUUID(partner)
	}
	if status != 0 {
		// Nothing was sent under the key (a lookup is a read): it is kept.
		s.render(w, r, status, ui.LegalHoldFormPage(s.page(i18n.RecordsHoldNewTitle, ui.LegalHoldsPath, p, m), s.recordsForm(ctx, m, p, t, keptOrNew(key), companies)))
		return
	}
	res, err := s.API.CreateLegalHold(ctx, &body, gen.CreateLegalHoldParams{IdempotencyKey: key})
	if got, ok := res.(*gen.LegalHoldHeaders); ok {
		http.Redirect(w, r, ui.LegalHoldPath(got.Response.ID.String())+"?done=placed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createLegalHold", res, err); show {
		t.refused(prob, recordsHoldFields)
		t.refusal = explainIn(i18n.RecordsProblems, i18n.RecordsHoldNewRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.LegalHoldFormPage(s.page(i18n.RecordsHoldNewTitle, ui.LegalHoldsPath, p, m),
			s.recordsForm(ctx, m, p, t, keptOrNew(""), companies)))
	}
}

// holdBody is the hold to place as typed, and 0; or 422 when the screen
// finds it wrong (nothing is sent; t says why).
func (t *recordsTyped) holdBody() (gen.LegalHoldCreate, int) {
	v := t.values
	body := gen.LegalHoldCreate{Scope: v[ui.FieldRecordsScope], Reason: v[ui.FieldRecordsReason]}
	if why := reasonError(body.Reason, true); why != "" {
		t.errs[ui.FieldRecordsReason] = why
	}
	switch body.Scope {
	case "fiscal_year":
		company, year := t.checkCompanyYear()
		body.LegalEntityID, body.FiscalYear = gen.NewOptUUID(company), gen.NewOptInt32(year)
	case "business_partner":
		if v[ui.FieldRecordsPartner] == "" {
			t.errs[ui.FieldRecordsPartner] = i18n.RecordsPartnerNeeded
		}
	default:
		t.errs[ui.FieldRecordsScope] = i18n.RecordsScopeNeeded
	}
	if len(t.errs) > 0 {
		return body, http.StatusUnprocessableEntity
	}
	return body, 0
}

// recordsPartner is the business partner of the number, and 0: the one
// picked from the partners' list, found there under the lookup's
// permissions by a person who reads it (pickedFinder), or, for a number
// that is no entry of the list, the partner the partners' own read has
// under exactly that number (recordsPartnerKept); a number neither
// finds says so, 422, and nothing is sent. For a person who does not
// read the list, the partner of the number typed by the partners' own
// read; or the status the form is drawn again with: 422 for no partner
// of that number among those the person may read, the lookup's
// refusal's otherwise (t says why). ok is false when the answer was written
// instead (the API down).
func (s *Server) recordsPartner(w http.ResponseWriter, r *http.Request, p *person, m me, t *recordsTyped) (uuid.UUID, int, bool) {
	number := t.values[ui.FieldRecordsPartner]
	if find, picks := s.pickedFinder(r.Context(), m, ui.LookupPartner, uuid.Nil); picks {
		id, found, why := find(number)
		if !found && why == i18n.DSPickNotListed {
			id, found = s.recordsPartnerKept(r.Context(), number)
		}
		if !found {
			t.errs[ui.FieldRecordsPartner] = why
			return uuid.Nil, http.StatusUnprocessableEntity, true
		}
		return id, 0, true
	}
	res, err := s.API.ListBusinessPartners(r.Context(), gen.ListBusinessPartnersParams{Number: gen.NewOptString(number)})
	page, ok := res.(*gen.BusinessPartnerPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listBusinessPartners", res, err)
		if !show {
			return uuid.Nil, 0, false
		}
		t.refusal = explainIn(i18n.RecordsProblems, i18n.RecordsPartnerRefused, prob, m)
		return uuid.Nil, int(prob.Status), true
	}
	for _, b := range page.Items {
		if b.Number == number {
			return b.ID, 0, true
		}
	}
	t.errs[ui.FieldRecordsPartner] = i18n.RecordsPartnerUnknown
	return uuid.Nil, http.StatusUnprocessableEntity, true
}
