package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that clears open items (createClearing, batch 117): the person
// narrows a company's open items to a reconciliation account and a
// partner, ticks those that settle each other and gives the clearing's
// date. It lists a page of listOpenItems (the API's own filters, a page
// at a time, ADR-0052 §8) and sends the items ticked as ClearingItemRefs
// with the form's own idempotency key. Every rule is the API's: that the
// items net to zero per partner and currency, that they share a ledger
// and a currency, that the date is not before an item's. The form adds
// and compares no amounts; refused, it says why by the problem's code and
// keeps the choice.

// maxClearingItems is how many open items the form lists at a time.
const maxClearingItems = 100

// partnerErrors are the partner lookup's errors in the form's words: it
// looks up any business partner, where the open items' report looks up a
// supplier.
var partnerErrors = map[i18n.Key]i18n.Key{i18n.OpenItemsSupplierUnknown: i18n.ClearingPartnerUnknown, i18n.OpenItemsSupplierUnread: i18n.ClearingPartnerUnread}

// clearingSent is what the form's address or the form sent: the company,
// the account and the partner's number its items are listed by, the page
// of them, the clearing's date and the items chosen, and what is wrong
// with it. fresh is a form not sent yet, dated its company's today.
type clearingSent struct {
	company, account, partner, page, date string
	chosen                                []string
	dateErr, chooseErr                    i18n.Key
	fresh                                 bool
}

// newClearing is the form, listing the open items its address names.
func (s *Server) newClearing(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := clearingSent{company: q.Get(ui.FieldCompany), account: q.Get(ui.FieldAccount), partner: strings.TrimSpace(q.Get(ui.FieldPartner)),
		page: q.Get(ui.FieldPage), fresh: true}
	s.showClearingForm(w, r, p, m, http.StatusOK, t, nil)
}

// showClearingForm renders the form with status: the choice of items, the
// page of them with those chosen ticked, a fresh idempotency key, and the
// API's refusal of what was sent. A person who may not post clearings
// gets no form and no items, and the page says so.
func (s *Server) showClearingForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t clearingSent, refused *ui.Refusal) {
	ctx := r.Context()
	if !m.may(permPostClearings) {
		s.render(w, r, http.StatusForbidden, ui.NewClearing(s.page(i18n.ClearingNewTitle, ui.ClearingsPath, p, m), ui.ClearingForm{Barred: true}))
		return
	}
	f := ui.ClearingForm{Companies: companyOptions(s.companies(ctx, m), t.company), Partner: t.partner, CSRF: p.CSRF, Key: uuid.NewString(),
		Page: t.page, Date: t.date, DateError: t.dateErr, ChooseError: t.chooseErr, Refusal: refused}
	iq, partner, valid := s.clearingQuery(ctx, m, t, recentCompany(r), &f)
	switch {
	case !valid:
		f.Invalid, status = true, max(status, http.StatusBadRequest)
	case f.PartnerError != "":
		status = max(status, http.StatusUnprocessableEntity)
	default:
		if t.fresh {
			f.Date = s.today(ctx, m, f.Company)
		}
		listed, ok := s.clearingChoices(w, r, p, m, iq, partner, t, &f)
		if !ok {
			return
		}
		status = max(status, listed)
	}
	s.render(w, r, status, ui.NewClearing(s.page(i18n.ClearingNewTitle, ui.ClearingsPath, p, m), f))
}

// clearingQuery reads what the items are listed by into the form: the
// company (the default, defaultCompany, until chosen), the company's supplier and customer
// reconciliation accounts to choose from (every one until chosen; an
// account the company does not hold, every one), and the partner looked
// up by its number, with its number and name. valid is false when the
// company or the account is no id; a partner that cannot be told is its
// field's error.
func (s *Server) clearingQuery(ctx context.Context, m me, t clearingSent, recent string, f *ui.ClearingForm) (itemQuery, string, bool) {
	var iq itemQuery
	var err error
	if iq.company, err = uuid.Parse(defaultCompany(t.company, recent, f.Companies)); err != nil {
		return iq, "", false
	}
	f.Company = iq.company.String()
	f.Accounts = s.reconciliationAccounts(ctx, m, iq.company, t.account)
	asked := t.account
	if f.Accounts != nil && !slices.ContainsFunc(f.Accounts, func(o ui.Option) bool { return o.Value == asked }) {
		asked = "" // another company's, kept by the form when the company changed
	}
	if asked != "" {
		if iq.account, err = uuid.Parse(asked); err != nil {
			return iq, "", false
		}
		f.Account = asked
	}
	partner := ""
	switch {
	case t.partner == "":
	case m.may(permReadSuppliers):
		var failed i18n.Key
		iq.supplier, partner, failed = s.supplierOf(ctx, t.partner)
		if in, ok := partnerErrors[failed]; ok {
			failed = in
		}
		f.PartnerError = failed
	default:
		// A partner named by a person who may not look partners up: said,
		// rather than every partner's items listed under a filter dropped.
		f.PartnerError = i18n.EntryLookupRefused
	}
	return iq, partner, true
}

// reconciliationAccounts are the company's supplier and customer
// reconciliation accounts by number, the accounts open items are on, the
// chosen one marked; nil when the chart cannot be read or holds none.
func (s *Server) reconciliationAccounts(ctx context.Context, m me, company uuid.UUID, chosen string) []ui.Option {
	var out []ui.Option
	for _, a := range s.chartOf(ctx, m, company).byID {
		if a.ReconciliationKind == "supplier" || a.ReconciliationKind == "customer" {
			out = append(out, ui.Option{Value: a.ID.String(), Text: a.Number + " " + a.Name, Selected: a.ID.String() == chosen})
		}
	}
	sortOptions(out)
	return out
}

// clearingChoices reads the page of open items into the form, those
// chosen ticked, the next page's path in More; a refusal is shown in
// their place, its status returned. ok is false when the answer is
// already written.
func (s *Server) clearingChoices(w http.ResponseWriter, r *http.Request, p *person, m me, iq itemQuery, partner string, t clearingSent,
	f *ui.ClearingForm) (int, bool) {
	ctx := r.Context()
	res, err := s.API.ListOpenItems(ctx, iq.params(maxClearingItems, t.page, false))
	page, ok := res.(*gen.OpenItemPage)
	if !ok {
		refusal, shown := s.inPlace(w, r, p, m, clearingProblems, "listOpenItems", res, err, i18n.ClearingItemsRefusedTitle, "clearing-items-refusal")
		if !shown {
			return 0, false
		}
		f.ItemsRefusal = refusal
		return refusalStatus(res), true
	}
	rows := itemRows(page.Items, iq, partner, s.itemSuppliers(ctx, m, iq, page.Items))
	for i, it := range page.Items {
		value := downPaymentValue(it)
		f.Items = append(f.Items, ui.ClearingChoice{Value: value, Item: rows[i], Chosen: slices.Contains(t.chosen, value)})
	}
	if next, ok := page.NextPageToken.Get(); ok {
		f.More = ui.NewClearingFor(url.Values{ui.FieldCompany: {f.Company}, ui.FieldAccount: {f.Account}, ui.FieldPartner: {f.Partner}, ui.FieldPage: {next}})
	}
	return 0, true
}

// check checks what was sent before the API is called, so it stays on the
// form: a clearing date, and at least one item, each one the form offers.
// body is nil when anything is wrong; ok is false, with neither error
// set, when the company or an item is not one the form offers.
func (t *clearingSent) check() (body *gen.ClearingCreate, ok bool) {
	company, err := uuid.Parse(t.company)
	if err != nil {
		return nil, false
	}
	var items []gen.ClearingItemRef
	for _, c := range t.chosen {
		ref, valid := downPaymentRef(c)
		if !valid {
			return nil, false
		}
		items = append(items, ref)
	}
	if len(items) == 0 {
		t.chooseErr = i18n.ClearingChooseNeeded
	}
	day, dateErr := dateParam(t.date)
	if dateErr != "" || !day.Set {
		t.dateErr = i18n.ClearingDateNeeded
	}
	if t.dateErr != "" || t.chooseErr != "" {
		return nil, false
	}
	return &gen.ClearingCreate{LegalEntityID: company, ClearingDate: day.Value, Items: items}, true
}

// createClearing clears the items the person chose (createClearing):
// done, the person goes to the clearing's page, which says so; refused
// (items that do not balance, a date before an item's, an item cleared
// meanwhile), the form says why with the choice and the date kept.
func (s *Server) createClearing(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewClearingPath, i18n.ClearingBack)
	if !ok {
		return
	}
	f := r.PostForm
	t := clearingSent{company: f.Get(ui.FieldCompany), account: f.Get(ui.FieldAccount), partner: strings.TrimSpace(f.Get(ui.FieldPartner)),
		page: f.Get(ui.FieldPage), date: strings.TrimSpace(f.Get(ui.FieldDate)), chosen: f[ui.FieldClearingItem]}
	body, ok := t.check()
	if !ok && t.dateErr == "" && t.chooseErr == "" {
		// A company or an item the form does not offer: not the page's form.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.NewClearingPath, i18n.ClearingBack))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if body == nil {
		s.showClearingForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateClearing(r.Context(), body, gen.CreateClearingParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ClearingHeaders); ok {
		http.Redirect(w, r, clearingPath(got.Response.ID)+"?done=cleared", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createClearing", res, err); show {
		s.showClearingForm(w, r, p, m, int(prob.Status), t, explainIn(clearingProblems, i18n.ClearingCreateRefusedTitle, prob, m))
	}
}
