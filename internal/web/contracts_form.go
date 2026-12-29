package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new contract or scheduling agreement (createContract,
// batch 118): its kind, company, supplier by number, currency, validity
// and target value, then its items as lines, as the journal entry's form
// has them. The server draws it: an item is added by a submit that
// renders the form again with one more, an item left empty or ticked is
// left out. The supplier's and the accounts' numbers are looked up
// before the write; every rule is the API's (a positive target and
// price, the validity's order, a known currency and unit, a postable
// account), said by the problem's code with what was typed kept. A
// person without procurement.contract.manage gets 403 and no form, and
// nothing more is read for them.

// The form's limits: how many items it takes (a longer contract is the
// API's), how many it starts with, how many suppliers it suggests, and
// the API's lengths of an item's texts.
const (
	maxContractItems       = 50
	freshContractItems     = 3
	maxSupplierSuggestions = 50
	maxMaterialKey         = 40
)

// contractHeaderFields are the form's header fields by name.
var contractHeaderFields = []string{ui.FieldContractKind, ui.FieldCompany, ui.FieldSupplier, ui.FieldCurrency, ui.FieldValidFrom, ui.FieldValidTo,
	ui.FieldTargetValue}

// contractItem is an item of the form as typed, by its fields' names,
// what is wrong with each, and the item as it is sent.
type contractItem struct {
	values map[string]string
	errs   map[string]i18n.Key
	sent   gen.ContractItem
}

// fail records what is wrong with the item's field.
func (it *contractItem) fail(field string, k i18n.Key) {
	if it.errs == nil {
		it.errs = map[string]i18n.Key{}
	}
	it.errs[field] = k
}

// contractTyped is the form as the person sent it: its header by its
// fields' names, its items and what is wrong with them.
type contractTyped struct {
	values   map[string]string
	errs     map[string]i18n.Key
	items    []contractItem
	itemsErr i18n.Key
	// ifMatch is the version a change's form was read at, as posted; ""
	// for a new contract and for a change's form opened fresh.
	ifMatch string
	// heldKeys are the material keys the draft a change's form changes
	// already holds, which the picker's rule leaves as they are.
	heldKeys []string
}

// newContract is the form, fresh: a contract in the company its address
// names, else the default (defaultCompany), with empty items.
func (s *Server) newContract(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := contractTyped{values: map[string]string{ui.FieldContractKind: kindContract, ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)},
		items: make([]contractItem, freshContractItems)}
	s.showContractForm(w, r, p, m, http.StatusOK, t, nil)
}

// showContractForm renders the form with status: what was typed, what is
// wrong with it, a fresh idempotency key, the pick lists of its fields
// (contractPicks), and the API's refusal. A person who may not
// manage contracts gets no form and nothing is read, and the page says
// so.
func (s *Server) showContractForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t contractTyped, refused *ui.Refusal) {
	if !m.may(permManageContracts) {
		s.render(w, r, http.StatusForbidden, ui.NewContract(s.page(i18n.ContractNewTitle, ui.ContractsPath, p, m), ui.ContractForm{Barred: true}))
		return
	}
	ctx := r.Context()
	f := ui.ContractForm{Kinds: choices(contractKinds, t.values[ui.FieldContractKind]),
		Companies: companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany]), Values: t.values, Errors: t.errs,
		Picks: s.contractPicks(ctx, m, uuid.Nil), LinesError: t.itemsErr, CanAdd: len(t.items) < maxContractItems, CSRF: p.CSRF, Key: uuid.NewString(),
		Refusal: refused}
	defaultCompany(t.values[ui.FieldCompany], recentCompany(r), f.Companies)
	if len(t.items) == 0 {
		t.items = make([]contractItem, 1)
	}
	for i, it := range t.items {
		f.Lines = append(f.Lines, ui.ContractLine{No: i + 1, Values: it.values, Errors: it.errs})
	}
	s.render(w, r, status, ui.NewContract(s.page(i18n.ContractNewTitle, ui.ContractsPath, p, m), f))
}

// contractPicks are the form's pick lists (ADR-0087): the suppliers and
// the accounts asked for as the person types, in the company the form
// names (a draft's change: the draft's, draft), the currencies read for
// their drop-down and the units for the items' column.
func (s *Server) contractPicks(ctx context.Context, m me, draft uuid.UUID) ui.ContractPicks {
	p := ui.ContractPicks{Supplier: s.lookupOf(m, ui.LookupSupplier), Accounts: s.lookupOf(m, ui.LookupAccount), Keys: s.lookupOf(m, ui.LookupItemKey),
		Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil)}
	if draft != uuid.Nil {
		p.Company = draft.String()
	}
	return p
}

// supplierSuggestions are the first suppliers by number, which the
// supplier's field suggests; any other number may be typed. None without
// the permission to read suppliers or when they could not be read, which
// is no reason to refuse the form: logged by the operation, the status
// and the problem's code, never the answer.
func (s *Server) supplierSuggestions(ctx context.Context, m me) []ui.Option {
	if !m.may(permReadSuppliers) {
		return nil
	}
	res, err := s.API.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Role: gen.NewOptString("supplier"), PageSize: gen.NewOptInt32(maxSupplierSuggestions)})
	page, ok := res.(*gen.BusinessPartnerPage)
	if !ok {
		s.warnUnread(ctx, "web: the suppliers a contract's form suggests could not be read", "listBusinessPartners", res, err)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, b := range page.Items {
		out = append(out, ui.Option{Value: b.Number, Text: b.Number + " " + b.Name})
	}
	sortOptions(out)
	return out
}

// contractRead is the form as posted: its header trimmed, and its items
// by their place, those left empty or ticked to leave out left out.
func contractRead(f url.Values) contractTyped {
	t := contractTyped{values: map[string]string{}}
	for _, name := range contractHeaderFields {
		t.values[name] = strings.TrimSpace(f.Get(name))
	}
	removed := f[ui.FieldItemRemove]
	for i := range f[ui.FieldItemKey] {
		it := contractItem{values: map[string]string{}}
		typed := ""
		for _, name := range ui.ContractItemFields {
			if vs := f[name]; i < len(vs) {
				it.values[name] = strings.TrimSpace(vs[i])
				typed += it.values[name]
			}
		}
		if typed != "" && !slices.Contains(removed, strconv.Itoa(i+1)) {
			t.items = append(t.items, it)
		}
	}
	return t
}

// fail records what is wrong with a header's field.
func (t *contractTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// check checks the header's shapes before the API is called, so what is
// wrong stays on the form: a company, a supplier's number, a currency of
// three letters, the two dates, the target as an amount in the person's
// locale; then its items (checkItems). The body is nil when anything is
// wrong; its supplier and accounts are looked up after (lookUp).
func (t *contractTyped) check(loc i18n.Locale) *gen.ContractCreate {
	body := &gen.ContractCreate{Currency: strings.ToUpper(t.values[ui.FieldCurrency])}
	t.values[ui.FieldCurrency] = body.Currency
	if kind := t.values[ui.FieldContractKind]; kind != "" {
		body.Kind = gen.NewOptString(kind)
	}
	var err error
	if body.LegalEntityID, err = uuid.Parse(t.values[ui.FieldCompany]); err != nil {
		t.fail(ui.FieldCompany, i18n.ContractCompanyNeeded)
	}
	if t.values[ui.FieldSupplier] == "" {
		t.fail(ui.FieldSupplier, i18n.ContractSupplierNeeded)
	}
	if !currencyCode.MatchString(body.Currency) {
		t.fail(ui.FieldCurrency, i18n.ContractCurrencyInvalid)
	}
	var wrong i18n.Key
	if body.ValidFrom, wrong = requiredDate(t.values[ui.FieldValidFrom]); wrong != "" {
		t.fail(ui.FieldValidFrom, wrong)
	}
	if body.ValidTo, wrong = requiredDate(t.values[ui.FieldValidTo]); wrong != "" {
		t.fail(ui.FieldValidTo, wrong)
	}
	var amount string
	if amount, wrong = amountTyped(loc, t.values[ui.FieldTargetValue]); wrong != "" {
		t.fail(ui.FieldTargetValue, wrong)
	}
	body.TargetValue = gen.Money{Amount: amount, Currency: body.Currency}
	if !t.checkItems(loc, body.Currency) || len(t.errs) > 0 {
		return nil
	}
	return body
}

// amountTyped is an amount as typed in the locale, as the API's decimal
// string, or what is wrong with it. Whether it is positive and has the
// currency's digits is the API's to say.
func amountTyped(loc i18n.Locale, typed string) (string, i18n.Key) {
	amount, ok := loc.Amount(typed)
	switch {
	case typed == "":
		return "", i18n.EntryAmountNeeded
	case !ok:
		return "", i18n.EntryAmountInvalid
	}
	return amount, ""
}

// checkItems checks the items' shapes: at least one and at most the
// form's limit, each as its own check says. It reports whether all are
// well.
func (t *contractTyped) checkItems(loc i18n.Locale, currency string) bool {
	switch {
	case len(t.items) == 0:
		t.itemsErr = i18n.ContractItemsNeeded
	case len(t.items) > maxContractItems:
		t.itemsErr = i18n.ContractItemsTooMany
	}
	well := t.itemsErr == ""
	for i := range t.items {
		t.items[i].check(loc, currency)
		well = well && len(t.items[i].errs) == 0
	}
	return well
}

// check checks the item's shapes into the item as it is sent: its
// material key and description within the API's lengths, its price an
// amount in the currency, the quantity the price is for a whole number
// of 1 or more (the API's 1 when left empty), its unit a code, taken in
// capitals as the API keeps it, and its account's number.
func (it *contractItem) check(loc i18n.Locale, currency string) {
	v := it.values
	v[ui.FieldItemUnit] = strings.ToUpper(v[ui.FieldItemUnit])
	it.sent = gen.ContractItem{MaterialKey: v[ui.FieldItemKey], Description: v[ui.FieldItemDescription], UomCode: v[ui.FieldItemUnit]}
	if n := utf8.RuneCountInString(it.sent.MaterialKey); n == 0 || n > maxMaterialKey {
		it.fail(ui.FieldItemKey, i18n.ContractItemKeyNeeded)
	}
	if n := utf8.RuneCountInString(it.sent.Description); n == 0 || n > maxItemDescription {
		it.fail(ui.FieldItemDescription, i18n.ContractItemDescriptionNeeded)
	}
	price, wrong := amountTyped(loc, v[ui.FieldItemPrice])
	if wrong != "" {
		it.fail(ui.FieldItemPrice, wrong)
	}
	it.sent.UnitPrice = gen.Money{Amount: price, Currency: currency}
	if per := v[ui.FieldItemPer]; per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 {
			it.fail(ui.FieldItemPer, i18n.ContractItemPerInvalid)
		}
		it.sent.PriceUnit = gen.NewOptInt32(int32(n))
	}
	if !unitCode.MatchString(it.sent.UomCode) {
		it.fail(ui.FieldItemUnit, i18n.EntryUnitInvalid)
	}
	if v[ui.FieldItemAccount] == "" {
		it.fail(ui.FieldItemAccount, i18n.EntryAccountNeeded)
	}
}

// contractLookUp turns the supplier's number and the items' account
// numbers into their ids in the body: the supplier picked from the
// company's list (supplierIn; a person who reads neither that list nor
// the suppliers names none), the accounts from the company's chart,
// those its page does not hold looked up one by one (at most
// maxCodeLookups codes a send). What cannot be told is its field's
// error; it reports whether all could.
func (s *Server) contractLookUp(ctx context.Context, m me, t *contractTyped, body *gen.ContractCreate) bool {
	failed := i18n.EntryLookupRefused
	if mayNameSupplier(m) {
		body.SupplierID, failed = s.supplierIn(ctx, m, body.LegalEntityID, t.values[ui.FieldSupplier])
	}
	if failed != "" {
		t.fail(ui.FieldSupplier, failed)
	}
	items, well := s.contractAccounts(ctx, m, t, body.LegalEntityID, maxCodeLookups-1) // the supplier's is one
	body.Items = items
	return well && failed == ""
}

// contractAccounts turns the items' account numbers into their ids: from
// the company's chart, those its page does not hold looked up one by one
// (at most left codes a send), through the accounts' pick list for a
// person who reads it (pickedFinder, ADR-0087: what the form offered is
// found under the lookup's permissions, whatever read of the accounts
// the person lacks). Each item's unit, picked from the column's list, is
// held to the picker's rule (pickedOnce), as is its material key, searched
// among the item keys in use (keysPicked: one the draft changed holds
// already is sent back as it is). It answers the items as they
// are sent and whether every one could be told; what could not is its
// field's error.
func (s *Server) contractAccounts(ctx context.Context, m me, t *contractTyped, company uuid.UUID, left int) ([]gen.ContractItem, bool) {
	ch := s.chartOf(ctx, m, company)
	known, find := s.pickedAccounts(ctx, m, company, book{ids: ch.byNumber, more: ch.more})
	refused := !m.may(permReadAccounts) && !lookupSources[ui.LookupAccount].readable(m)
	numbers := make([]string, len(t.items))
	for i, it := range t.items {
		numbers[i] = it.values[ui.FieldItemAccount]
	}
	lk := lookups{left: left}
	found := lk.lookUp(numbers, known, i18n.EntryAccountUnknown, find)
	unit := s.pickedOnce(ctx, m, ui.LookupUnit, uuid.Nil, &lk.left)
	key := s.keysPicked(ctx, m, company, &lk.left, t.heldKeys...)
	well := true
	items := make([]gen.ContractItem, 0, len(t.items))
	for i := range t.items {
		it := &t.items[i]
		switch f := found[numbers[i]]; {
		case refused:
			it.fail(ui.FieldItemAccount, i18n.EntryLookupRefused)
		case f.err != "":
			it.fail(ui.FieldItemAccount, f.err)
		}
		if why := unit(it.sent.UomCode); why != "" {
			it.fail(ui.FieldItemUnit, why)
		}
		spelled, why := key(it.sent.MaterialKey)
		if why != "" {
			it.fail(ui.FieldItemKey, why)
		}
		it.sent.MaterialKey = spelled
		it.sent.AccountID = found[numbers[i]].id
		items = append(items, it.sent)
		well = well && len(it.errs) == 0
	}
	return items, well
}

// createContract creates the draft contract the form describes
// (createContract), or, asked for another item, renders the form again
// with one more: done, the person goes to the contract's page, which
// says so and offers its release; not valid or refused, the form says
// why and keeps what was typed.
func (s *Server) createContract(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewContractPath, i18n.ContractBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permManageContracts) {
		s.showContractForm(w, r, p, m, http.StatusForbidden, contractTyped{}, nil)
		return
	}
	ctx := r.Context()
	t := contractRead(r.PostForm)
	if r.PostForm.Get(ui.FieldOp) == ui.OpAdd {
		if len(t.items) < maxContractItems {
			t.items = append(t.items, contractItem{})
		}
		s.showContractForm(w, r, p, m, http.StatusOK, t, nil)
		return
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	body := t.check(loc)
	if body == nil || !s.contractLookUp(ctx, m, &t, body) {
		s.showContractForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateContract(ctx, body, gen.CreateContractParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ContractHeaders); ok {
		http.Redirect(w, r, contractPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createContract", res, err); show {
		s.showContractForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.ContractProblems, i18n.ContractCreateRefusedTitle, prob, m))
	}
}
