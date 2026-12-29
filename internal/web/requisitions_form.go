package web

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The requisition form (batch 118): a new requisition's
// (createRequisition) and a draft's change (updateRequisition, its items
// replaced as a whole), each with a fresh idempotency key, a change with
// the requisition's ETag as If-Match. As the entry form's (entry_form.go)
// its lines name accounts by number and cost centers by code, which
// become the API's ids before the call (entry_lookup.go), and its
// supplier by number; a line is added by the form's button and left out
// by its box, the form sent and drawn again; a line left empty is left
// out. What is wrong is said on its field before the API is called, and
// what the API refuses of an item (items[i].field) on its line. The form
// sums nothing: the requisition's page shows the API's total. An item
// taken from the catalog or naming a material keeps both (ui.
// FieldRequisitionKept) and is sent as it was read, which the API takes
// while its description and price are the catalog's own. A change the
// API refuses is shown as typed at the version it was opened with.

// maxRequisitionText is RequisitionItemInput.description's length.
const maxRequisitionText = 200

// requisitionLine is one line as typed: its number in the form, its
// fields by their names, the catalog item and material it keeps, what is
// wrong with each field, what the API refused of it, and, checked and
// looked up, what is sent.
type requisitionLine struct {
	no      int
	values  map[string]string
	kept    string
	errs    map[string]i18n.Key
	refused []refusedField
	focus   bool
	sent    gen.RequisitionItemInput
}

// requisitionLineNames are a line's fields, in the order they are read.
var requisitionLineNames = []string{ui.FieldRequisitionText, ui.FieldRequisitionQuantity, ui.FieldRequisitionUnit, ui.FieldRequisitionPrice,
	ui.FieldRequisitionPriceUnit, ui.FieldRequisitionAccount, ui.FieldRequisitionCostCenter}

// get is the line's field as typed, without the space around it.
func (l requisitionLine) get(name string) string { return strings.TrimSpace(l.values[name]) }

// blank reports whether the line holds nothing: it is left out.
func (l requisitionLine) blank() bool {
	for _, name := range requisitionLineNames {
		if l.get(name) != "" {
			return false
		}
	}
	return true
}

// fail records what is wrong with the line's field.
func (l *requisitionLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// requisitionTyped is what the person typed in the requisition form,
// what the form asks (its op), what is wrong with it, and the API's
// refusal of it.
type requisitionTyped struct {
	company, currency, neededBy, supplier string
	ifMatch, op                           string
	errs                                  map[string]i18n.Key
	linesErr                              i18n.Key
	lines                                 []requisitionLine
	refusal                               *ui.Refusal
}

// fail records what is wrong with a header's field.
func (t *requisitionTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// readRequisitionForm reads the posted form: its header, what it asks,
// and its lines in their order, those left out dropped and the rest
// numbered again, at most ui.MaxFormLines.
func readRequisitionForm(r *http.Request) requisitionTyped {
	f := r.PostForm
	t := requisitionTyped{company: f.Get(ui.FieldCompany), currency: f.Get(ui.FieldCurrency), neededBy: f.Get(ui.FieldRequisitionNeededBy),
		supplier: f.Get(ui.FieldRequisitionSupplier), ifMatch: f.Get(ui.FieldIfMatch), op: f.Get(ui.FieldOp)}
	left := map[string]bool{}
	for _, v := range f[ui.FieldLineRemove] {
		left[v] = true
	}
	for i := range min(len(f[ui.FieldRequisitionText]), ui.MaxFormLines) {
		if left[strconv.Itoa(i+1)] {
			continue
		}
		l := requisitionLine{no: len(t.lines) + 1, values: map[string]string{}}
		for _, name := range requisitionLineNames {
			if v := f[name]; i < len(v) {
				l.values[name] = v[i]
			}
		}
		if v := f[ui.FieldRequisitionKept]; i < len(v) {
			l.kept = v[i]
		}
		t.lines = append(t.lines, l)
	}
	return t
}

// edited is the form after a line was asked for: one more, focused,
// while the form takes another; never without a line.
func (t *requisitionTyped) edited() {
	if t.op == ui.OpAdd && len(t.lines) < ui.MaxFormLines {
		t.lines = append(t.lines, requisitionLine{no: len(t.lines) + 1, focus: true})
	}
	t.pad()
}

// pad gives the form at least one line.
func (t *requisitionTyped) pad() {
	if len(t.lines) == 0 {
		t.lines = []requisitionLine{{no: 1}}
	}
}

// keptIDs are the catalog item and the material a line keeps, as the
// form carries them: unset for none, or for a value that is no id.
func keptIDs(kept string) (catalog, material gen.OptUUID) {
	c, m, _ := strings.Cut(kept, "|")
	if id, err := uuid.Parse(c); err == nil {
		catalog = gen.NewOptUUID(id)
	}
	if id, err := uuid.Parse(m); err == nil {
		material = gen.NewOptUUID(id)
	}
	return catalog, material
}

// check checks the line's shapes in the person's locale and the
// currency before the API is called, so what was typed stays on the
// page: what is needed in at most 200 characters, a quantity with its
// unit, a price, the quantity the price is for (a whole number, 1 when
// left empty), an account, and a cost center's code or its id. The codes
// are taken in capitals, as the API keeps them.
func (l *requisitionLine) check(loc i18n.Locale, currency string) {
	text, unit, center := l.get(ui.FieldRequisitionText), strings.ToUpper(l.get(ui.FieldRequisitionUnit)), strings.ToUpper(l.get(ui.FieldRequisitionCostCenter))
	l.values[ui.FieldRequisitionUnit], l.values[ui.FieldRequisitionCostCenter] = unit, center
	if text == "" || utf8.RuneCountInString(text) > maxRequisitionText {
		l.fail(ui.FieldRequisitionText, i18n.RequisitionTextNeeded)
	}
	quantity, ok := loc.Quantity(l.get(ui.FieldRequisitionQuantity))
	switch {
	case l.get(ui.FieldRequisitionQuantity) == "":
		l.fail(ui.FieldRequisitionQuantity, i18n.RequisitionQuantityNeeded)
	case !ok:
		l.fail(ui.FieldRequisitionQuantity, i18n.EntryQuantityInvalid)
	}
	switch {
	case unit == "":
		l.fail(ui.FieldRequisitionUnit, i18n.RequisitionUnitNeeded)
	case !unitCode.MatchString(unit):
		l.fail(ui.FieldRequisitionUnit, i18n.EntryUnitInvalid)
	}
	price, ok := loc.Amount(l.get(ui.FieldRequisitionPrice))
	switch {
	case l.get(ui.FieldRequisitionPrice) == "":
		l.fail(ui.FieldRequisitionPrice, i18n.RequisitionPriceNeeded)
	case !ok:
		l.fail(ui.FieldRequisitionPrice, i18n.EntryAmountInvalid)
	}
	l.sent = gen.RequisitionItemInput{Description: gen.NewOptString(text), Quantity: gen.Quantity{Value: quantity, Unit: unit},
		UnitPrice: gen.NewOptMoney(gen.Money{Amount: price, Currency: currency})}
	l.sent.CatalogItemID, l.sent.MaterialID = keptIDs(l.kept)
	if per := l.get(ui.FieldRequisitionPriceUnit); per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 {
			l.fail(ui.FieldRequisitionPriceUnit, i18n.RequisitionPriceUnitInvalid)
			n = 1 // refused: not sent
		}
		l.sent.PriceUnit = gen.NewOptInt32(int32(n))
	}
	if l.get(ui.FieldRequisitionAccount) == "" {
		l.fail(ui.FieldRequisitionAccount, i18n.RequisitionAccountNeeded)
	}
	if _, err := uuid.Parse(center); center != "" && err != nil && !centerCode.MatchString(center) {
		l.fail(ui.FieldRequisitionCostCenter, i18n.EntryCodeInvalid)
	}
}

// requisitionSent is a checked form's header as the API takes it.
type requisitionSent struct {
	company  uuid.UUID
	neededBy gen.OptDate
	supplier gen.OptUUID
	items    []gen.RequisitionItemInput
}

// checkRequisition checks the form before the API is called and looks
// its codes up: the header (a new requisition's company, the currency,
// the date), at least one line that is not empty, each line, then, once
// all of that is right, so a send that cannot go makes no call, the
// supplier's number and the lines' accounts and cost centers in the
// company. ok is false when anything is wrong; the lines left are those
// not empty.
func (s *Server) checkRequisition(ctx context.Context, m me, t *requisitionTyped, company uuid.UUID, ch chart) (requisitionSent, bool) {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	sent := requisitionSent{company: company}
	if company == uuid.Nil {
		t.fail(ui.FieldCompany, i18n.ProposeCompanyNeeded)
	}
	if t.currency = strings.ToUpper(strings.TrimSpace(t.currency)); !currencyCode.MatchString(t.currency) {
		t.fail(ui.FieldCurrency, i18n.ProposeCurrencyInvalid)
	}
	var dateErr i18n.Key
	if sent.neededBy, dateErr = dateParam(strings.TrimSpace(t.neededBy)); dateErr != "" {
		t.fail(ui.FieldRequisitionNeededBy, i18n.ActionDateInvalid)
	}
	lines := t.lines[:0]
	shaped := true
	for _, l := range t.lines {
		if l.blank() && l.kept == "" {
			continue
		}
		l.no = len(lines) + 1
		l.check(loc, t.currency)
		shaped = shaped && len(l.errs) == 0
		lines = append(lines, l)
	}
	if t.lines = lines; len(lines) == 0 {
		t.linesErr = i18n.RequisitionLinesNeeded
	}
	if len(t.errs) > 0 || t.linesErr != "" || !shaped {
		return sent, false
	}
	sent.supplier = s.requisitionSupplier(ctx, m, company, t)
	ok := s.resolveRequisition(ctx, m, company, ch, t.lines) && len(t.errs) == 0
	for _, l := range t.lines {
		sent.items = append(sent.items, l.sent)
	}
	return sent, ok
}

// requisitionSupplier is the supplier the form names: the one picked
// from the list of the company's suppliers, or typed by its number or
// the beginning of its name by a person who may not read that list
// (supplierIn), or by its id as a change's form shows it to a person who
// reads neither; unset for none. A number that is not known, or that
// cannot be looked up, is said on its field.
func (s *Server) requisitionSupplier(ctx context.Context, m me, company uuid.UUID, t *requisitionTyped) gen.OptUUID {
	t.supplier = strings.TrimSpace(t.supplier)
	if t.supplier == "" {
		return gen.OptUUID{}
	}
	if id, err := uuid.Parse(t.supplier); err == nil && !lookupSources[ui.LookupSupplier].readable(m) {
		return gen.NewOptUUID(id) // a person who picks sends an id the list or the draft holds (supplierIn, pickedID)
	}
	if !mayNameSupplier(m) {
		t.fail(ui.FieldRequisitionSupplier, i18n.EntryLookupRefused)
		return gen.OptUUID{}
	}
	id, failed := s.supplierIn(ctx, m, company, t.supplier)
	if failed == "" {
		return gen.NewOptUUID(id)
	}
	t.fail(ui.FieldRequisitionSupplier, failed)
	return gen.OptUUID{}
}

// resolveRequisition looks up the accounts and cost centers the lines
// name in the company (lookUp: from the chart's page read, an id as it
// is, else one call a code within maxCodeLookups; the cost centers' page
// read only when a line names one) and sets each line's ids, or says on
// it what is not known. A person who may not list accounts has no chart:
// each account is then looked up, and the API's refusal said on its
// line. A person who reads the pick lists the form offers is found what
// they picked through those lists (accountsAndCenters), and each line's
// unit, picked from the column's list, is held to the picker's rule
// (pickedOnce). It reports whether every line can be sent.
func (s *Server) resolveRequisition(ctx context.Context, m me, company uuid.UUID, ch chart, lines []requisitionLine) bool {
	lk := &lookups{left: maxCodeLookups}
	var accounts, centers []string
	for _, l := range lines {
		accounts, centers = append(accounts, l.get(ui.FieldRequisitionAccount)), append(centers, l.get(ui.FieldRequisitionCostCenter))
	}
	gotAccounts, gotCenters := s.accountsAndCenters(ctx, m, lk, company, book{ids: ch.byNumber, more: ch.more || !m.may(permReadAccounts)}, accounts, centers)
	unit := s.pickedOnce(ctx, m, ui.LookupUnit, uuid.Nil, &lk.left)
	ok := true
	for i := range lines {
		l := &lines[i]
		if why := unit(l.sent.Quantity.Unit); why != "" {
			l.fail(ui.FieldRequisitionUnit, why)
		}
		if f := gotAccounts[l.get(ui.FieldRequisitionAccount)]; f.err != "" {
			l.fail(ui.FieldRequisitionAccount, f.err)
		} else {
			l.sent.AccountID = f.id
		}
		if c := l.get(ui.FieldRequisitionCostCenter); c != "" {
			if f := gotCenters[c]; f.err != "" {
				l.fail(ui.FieldRequisitionCostCenter, f.err)
			} else {
				l.sent.CostCenterID = gen.NewOptUUID(f.id)
			}
		}
		ok = ok && len(l.errs) == 0
	}
	return ok
}

// view is the form as the page shows it, the lines' errors and the API's
// refusals on their lines.
func (t requisitionTyped) view(action, back string, p *person) ui.RequisitionForm {
	f := ui.RequisitionForm{Action: action, Back: back, CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.ifMatch, Currency: t.currency, NeededBy: t.neededBy,
		Supplier: t.supplier, Errors: t.errs, LinesError: t.linesErr, Refusal: t.refusal}
	for _, l := range t.lines {
		in := ui.RequisitionLine{No: l.no, Values: l.values, Kept: l.kept, Errors: l.errs, Focus: l.focus}
		for _, rf := range l.refused {
			in.Refused = append(in.Refused, ui.FieldRefusal{Field: ui.RequisitionFieldLabel(rf.api), Reason: rf.reason})
		}
		f.Lines = append(f.Lines, in)
	}
	return f
}

// requisitionPicks are the form's pick lists (ADR-0087): the suppliers,
// the accounts and the cost centers asked for as the person types, in
// the company the form names (a draft's change: the requisition's,
// draft), the currencies read for their drop-down and the units for the
// lines' column.
func (s *Server) requisitionPicks(ctx context.Context, m me, draft uuid.UUID) ui.RequisitionPicks {
	p := ui.RequisitionPicks{Supplier: s.lookupOf(m, ui.LookupSupplier), Accounts: s.lookupOf(m, ui.LookupAccount),
		Centers: s.lookupOf(m, ui.LookupCostCenter), Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil),
		Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil)}
	if draft != uuid.Nil {
		p.Company = draft.String()
	}
	return p
}

// barred answers a person who may not request with no form, and says so;
// it reports whether it did. Nothing but the person is read.
func (s *Server) requisitionBarred(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permWriteRequisitions) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.RequisitionFormPage(s.page(title, ui.RequisitionsPath, p, m), ui.RequisitionForm{Barred: true}))
	return true
}

// newRequisition is the form of a new requisition, in the company the
// address names (else the default, defaultCompany), its currency the company's.
func (s *Server) newRequisition(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.requisitionBarred(w, r, p, m, i18n.RequisitionNewTitle) {
		return
	}
	t := requisitionTyped{company: r.URL.Query().Get(ui.FieldCompany)}
	t.pad()
	s.showNewRequisition(w, r, p, m, http.StatusOK, t, true)
}

// showNewRequisition renders the new requisition's form with status and
// its pick lists (requisitionPicks); fresh, its currency is the
// company's.
func (s *Server) showNewRequisition(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t requisitionTyped, fresh bool) {
	ctx := r.Context()
	entities := s.entities(ctx, m)
	var names map[uuid.UUID]string
	if entities != nil {
		names = make(map[uuid.UUID]string, len(entities))
		for id, e := range entities {
			names[id] = e.Name
		}
	}
	options := companyOptions(names, t.company)
	t.company = defaultCompany(t.company, recentCompany(r), options)
	company, _ := uuid.Parse(t.company) // uuid.Nil when none: it has no currency
	if fresh {
		t.currency = entities[company].LocalCurrency
	}
	f := t.view(ui.NewRequisitionPath, ui.RequisitionsPath, p)
	f.Companies, f.Picks = options, s.requisitionPicks(ctx, m, uuid.Nil)
	s.render(w, r, status, ui.RequisitionFormPage(s.page(i18n.RequisitionNewTitle, ui.RequisitionsPath, p, m), f))
}

// createRequisition saves the new requisition as a draft
// (createRequisition), or, asked for another line, renders the form
// again: done, the person goes to the requisition's page, which says so;
// refused, the form says why with what was typed.
func (s *Server) createRequisition(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRequisitionPath, i18n.RequisitionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.requisitionBarred(w, r, p, m, i18n.RequisitionNewTitle) {
		return
	}
	t := readRequisitionForm(r)
	if t.op == ui.OpAdd {
		t.edited()
		s.showNewRequisition(w, r, p, m, http.StatusOK, t, false)
		return
	}
	ctx := r.Context()
	company, err := uuid.Parse(t.company)
	if err != nil {
		company = uuid.Nil // no company chosen: said on its field
	}
	sent, valid := s.checkRequisition(ctx, m, &t, company, s.chartOf(ctx, m, company))
	if !valid {
		t.pad()
		s.showNewRequisition(w, r, p, m, http.StatusUnprocessableEntity, t, false)
		return
	}
	res, err := s.API.CreateRequisition(ctx, &gen.RequisitionCreate{LegalEntityID: sent.company, SupplierID: sent.supplier, Currency: t.currency,
		NeededBy: sent.neededBy, Items: sent.items}, gen.CreateRequisitionParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RequisitionHeaders); ok {
		http.Redirect(w, r, requisitionPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createRequisition", res, err); show {
		t.refused(prob, m)
		s.showNewRequisition(w, r, p, m, int(prob.Status), t, false)
	}
}

// refused records the API's refusal of the form: why, and on the lines
// sent the fields its problem names (items[i] or items[i].field).
func (t *requisitionTyped) refused(prob gen.Problem, m me) {
	for i, rf := range refusedFields(prob, "items", len(t.lines)) {
		t.lines[i].refused = append(t.lines[i].refused, rf...)
	}
	t.refusal = explainIn(i18n.RequisitionProblems, i18n.RequisitionFormRefusedTitle, prob, m)
}

// requisitionTypedOf is the change's form as the requisition is at the
// version tag: its supplier by number (by id for a person who may not
// read suppliers), its quantities and prices as a person of the locale
// types them, its accounts by number and its cost centers by code, as
// the pages read or the pick lists hold them (by id where neither does:
// sent so, they are taken as they are).
func requisitionTypedOf(req gen.Requisition, tag string, loc i18n.Locale, number func(uuid.UUID) string, centers book) requisitionTyped {
	t := requisitionTyped{currency: req.Currency, ifMatch: tag, supplier: idText(req.SupplierID)}
	if sup, ok := req.Expanded.Value.Supplier.Get(); ok && req.Expanded.Set {
		t.supplier = sup.Number
	}
	if d, ok := req.NeededBy.Get(); ok {
		t.neededBy = d.Format(time.DateOnly)
	}
	for i, it := range req.Items {
		account := cmp.Or(number(it.AccountID), it.AccountID.String())
		l := requisitionLine{no: i + 1, kept: idText(it.CatalogItemID) + "|" + idText(it.MaterialID), values: map[string]string{
			ui.FieldRequisitionText: it.Description, ui.FieldRequisitionQuantity: loc.AmountInput(it.Quantity.Value), ui.FieldRequisitionUnit: it.Quantity.Unit,
			ui.FieldRequisitionPrice: loc.AmountInput(it.UnitPrice.Amount), ui.FieldRequisitionAccount: account,
			ui.FieldRequisitionCostCenter: codeIn(centers, it.CostCenterID)}}
		if per, ok := it.PriceUnit.Get(); ok {
			l.values[ui.FieldRequisitionPriceUnit] = strconv.Itoa(int(per))
		}
		if l.kept == "|" {
			l.kept = ""
		}
		t.lines = append(t.lines, l)
	}
	return t
}

// editRequisition is the form of a draft's change, as the requisition
// is. Only its requester changes a draft: anything else goes to the
// requisition's page, which says what it is now.
func (s *Server) editRequisition(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.requisitionBarred(w, r, p, m, i18n.RequisitionEditTitle) {
		return
	}
	req, tag, ok := s.readRequisition(w, r, p, m, id)
	if !ok {
		return
	}
	if req.Status != "draft" || req.RequesterID != m.ID {
		http.Redirect(w, r, requisitionPath(id), http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	centers := s.formCenters(ctx, m, req.LegalEntityID)
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	number := s.accountNumbers(ctx, m, req.LegalEntityID, s.chartOf(ctx, m, req.LegalEntityID))
	t := requisitionTypedOf(req, tag, loc, number, centers)
	if supplier, named := req.SupplierID.Get(); named {
		t.supplier = s.supplierNumber(ctx, m, req.LegalEntityID, supplier, req.Expanded.Value.Supplier.Value.Number)
	}
	s.showEditRequisition(w, r, p, m, req, http.StatusOK, t)
}

// showEditRequisition renders a draft's change with status; a draft with
// more items than the form takes is not changed here, since sending the
// form would drop the rest.
func (s *Server) showEditRequisition(w http.ResponseWriter, r *http.Request, p *person, m me, req gen.Requisition, status int, t requisitionTyped) {
	f := t.view(ui.RequisitionEditPath(req.ID.String()), requisitionPath(req.ID), p)
	f.Edit, f.Number, f.Company = true, req.DocumentNumber, s.companies(r.Context(), m)[req.LegalEntityID]
	f.Picks = s.requisitionPicks(r.Context(), m, req.LegalEntityID)
	f.TooLong = len(req.Items) > ui.MaxFormLines
	s.render(w, r, status, ui.RequisitionFormPage(s.page(i18n.RequisitionEditTitle, ui.RequisitionsPath, p, m), f))
}

// saveRequisition sends a draft's change (updateRequisition, at the ETag
// the form was opened with), or, asked for another line, renders the
// form again at that ETag: done, the person goes to the requisition's
// page; refused by the checks or by the API (a change meanwhile, a
// requisition no longer a draft, another person's), the form says why as
// typed.
func (s *Server) saveRequisition(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	_, key, ok := s.formFields(w, r, requisitionPath(id), i18n.RequisitionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.requisitionBarred(w, r, p, m, i18n.RequisitionEditTitle) {
		return
	}
	req, _, ok := s.readRequisition(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := withHeld(r.Context(), &req) // an id the draft names is sent back as it is (pickedID)
	t := readRequisitionForm(r)
	if t.op == ui.OpAdd || len(req.Items) > ui.MaxFormLines {
		t.edited()
		s.showEditRequisition(w, r, p, m, req, http.StatusOK, t)
		return
	}
	sent, valid := s.checkRequisition(ctx, m, &t, req.LegalEntityID, s.chartOf(ctx, m, req.LegalEntityID))
	if !valid {
		t.pad()
		s.showEditRequisition(w, r, p, m, req, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.UpdateRequisition(ctx, requisitionChange(t, sent), gen.UpdateRequisitionParams{ID: id, IfMatch: t.ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateRequisitionOKHeaders); ok {
		http.Redirect(w, r, requisitionPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateRequisition", res, err); show {
		t.refused(prob, m)
		s.showEditRequisition(w, r, p, m, req, int(prob.Status), t)
	}
}

// requisitionChange is a draft's change as a merge patch: its currency,
// its date and its supplier as typed (an empty one cleared) and its items
// replaced as a whole. The contract, which the form does not show, is
// left as it is.
func requisitionChange(t requisitionTyped, sent requisitionSent) *gen.RequisitionUpdate {
	body := &gen.RequisitionUpdate{Currency: gen.NewOptString(t.currency), Items: sent.items, SupplierID: gen.OptNilUUID{Set: true, Null: true},
		NeededBy: gen.OptNilDate{Set: true, Null: true}}
	if id, ok := sent.supplier.Get(); ok {
		body.SupplierID = gen.NewOptNilUUID(id)
	}
	if d, ok := sent.neededBy.Get(); ok {
		body.NeededBy = gen.NewOptNilDate(d)
	}
	return body
}
