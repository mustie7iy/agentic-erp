package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a change to a released order (createPurchaseOrderChange)
// and of a drafted change (updatePurchaseOrderChange, at the change's
// ETag), each with its own idempotency key (batch 118, lane
// orderchanges). The API takes the order's complete items as they are to
// read and numbers them by their place, 1 to n: an item of the order
// keeps its place, its account, assignment, unit, material, contract
// item and stock location, which the form therefore never asks for and
// takes from the order as it reads when the form is sent; items are
// added after the last, and only the last are taken out. The form
// checks shapes before the API is called, so what was typed stays on the
// page; every rule is the API's, and its refusal is said on the form
// with what was typed kept. No amount is added up here: the change's
// totals are the API's, on the change's page.

const (
	maxChangeReason     = 2000    // PurchaseOrderChangeCreate.reason
	blankAddedLines     = 2       // empty lines for items to add, after those typed
	maxAddedLines       = 20      // lines for items to add the form takes at once
	changeItemsListName = "items" // the list a problem's field errors name items by
)

// changeLine is one line as typed: an item's, or an added item's, its
// values by the item's field names (ui.POChangeItemFields; an added
// item's unit, account and cost center besides), whether it is taken
// out, what is wrong with each field, and what the API refused of it.
type changeLine struct {
	values  map[string]string
	remove  bool
	errs    map[string]i18n.Key
	refused []ui.POChangeRefused
}

// fail records what is wrong with the line's field.
func (l *changeLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// blank reports whether the line holds nothing: an added line left out.
func (l changeLine) blank() bool {
	for _, v := range l.values {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// changeTyped is the form as typed: the header, the items by their place
// and the lines of items to add, and what is wrong with the header's
// fields and with the items as a whole.
type changeTyped struct {
	reason, orderDate, term string
	items, added            []changeLine
	errs                    map[string]i18n.Key
	itemsErr                i18n.Key
}

// typedChange is the form filled from the order as it reads, and for a
// draft from the change: the change's header and items, an item of the
// order the draft leaves out shown as taken out.
func typedChange(loc i18n.Locale, po gen.PurchaseOrder, ch *gen.PurchaseOrderChange) changeTyped {
	t := changeTyped{orderDate: po.OrderDate.Format(time.DateOnly), term: po.PaymentTermCode}
	shown := po.Items
	if ch != nil {
		t.reason, t.orderDate, t.term = ch.Reason, ch.OrderDate.Format(time.DateOnly), ch.PaymentTermCode
		shown = slices.Concat(ch.Items, po.Items[min(len(ch.Items), len(po.Items)):])
	}
	for i, it := range shown {
		l := changeLine{remove: ch != nil && i >= len(ch.Items), values: map[string]string{
			ui.FieldPOChangeDescription: it.Description, ui.FieldPOChangeQuantity: loc.AmountInput(it.Quantity.Value),
			ui.FieldPOChangePrice: loc.AmountInput(it.UnitPrice.Amount), ui.FieldPOChangeTaxCode: it.TaxCode.Or("")}}
		if per, ok := it.PriceUnit.Get(); ok {
			l.values[ui.FieldPOChangePer] = strconv.Itoa(int(per))
		}
		if d, ok := it.DeliveryDate.Get(); ok {
			l.values[ui.FieldPOChangeDelivery] = d.Format(time.DateOnly)
		}
		t.items = append(t.items, l)
	}
	return t
}

// readChangeForm is the form as sent, of an order or a draft that has n
// items; ok is false when it does not hold n of each of an item's
// fields, so it is not the page's form.
func readChangeForm(f url.Values, n int) (changeTyped, bool) {
	t := changeTyped{reason: strings.TrimSpace(f.Get(ui.FieldPOChangeReason)), orderDate: strings.TrimSpace(f.Get(ui.FieldPOChangeOrderDate)),
		term: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldPOChangeTerm)))}
	added := len(f[ui.POChangeAddFields[0]])
	if added > maxAddedLines {
		return t, false
	}
	for _, name := range ui.POChangeItemFields {
		if len(f[name]) != n {
			return t, false
		}
	}
	for _, name := range ui.POChangeAddFields {
		if len(f[name]) != added {
			return t, false
		}
	}
	for i := range n {
		l := changeLine{remove: slices.Contains(f[ui.FieldPOChangeRemove], strconv.Itoa(i+1)), values: map[string]string{}}
		for _, name := range ui.POChangeItemFields {
			l.values[name] = f[name][i]
		}
		t.items = append(t.items, l)
	}
	for i := range added {
		l := changeLine{values: map[string]string{}}
		for _, name := range ui.POChangeAddFields {
			l.values[name] = f[name][i]
		}
		if !l.blank() {
			t.added = append(t.added, l)
		}
	}
	return t, true
}

// check checks a line's shapes in the person's locale and writes them
// into the item sent, in the order's currency: its description, its
// quantity and price as decimals that are not negative, the quantity its
// price is for, its tax code and its delivery date. prefix is "" for an
// item and ui.POChangeAdded for an added one, whose field names begin
// with it.
func (l *changeLine) check(loc i18n.Locale, prefix, currency string, it *gen.PurchaseOrderItem) {
	name := func(field string) string { return prefix + field }
	typed := func(field string) string { return strings.TrimSpace(l.values[name(field)]) }
	switch it.Description = typed(ui.FieldPOChangeDescription); {
	case it.Description == "":
		l.fail(name(ui.FieldPOChangeDescription), i18n.POChangeDescriptionNeeded)
	case utf8.RuneCountInString(it.Description) > maxItemDescription:
		l.fail(name(ui.FieldPOChangeDescription), i18n.EntryTextTooLong)
	}
	quantity, ok := loc.Quantity(typed(ui.FieldPOChangeQuantity))
	switch {
	case typed(ui.FieldPOChangeQuantity) == "":
		l.fail(name(ui.FieldPOChangeQuantity), i18n.POChangeQuantityNeeded)
	case !ok || strings.HasPrefix(quantity, "-") || strings.Trim(quantity, "0.") == "":
		l.fail(name(ui.FieldPOChangeQuantity), i18n.POChangeQuantityInvalid)
	}
	it.Quantity.Value = quantity
	price, ok := loc.Amount(typed(ui.FieldPOChangePrice))
	switch {
	case typed(ui.FieldPOChangePrice) == "":
		l.fail(name(ui.FieldPOChangePrice), i18n.POChangePriceNeeded)
	case !ok || strings.HasPrefix(price, "-"):
		l.fail(name(ui.FieldPOChangePrice), i18n.POChangePriceInvalid)
	}
	it.UnitPrice = gen.Money{Amount: price, Currency: currency}
	if per := typed(ui.FieldPOChangePer); per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 {
			l.fail(name(ui.FieldPOChangePer), i18n.POChangePerInvalid)
		}
		it.PriceUnit = gen.NewOptInt32(int32(n)) // #nosec G115 -- ParseInt's 32 bits bound it
	}
	if code := strings.ToUpper(typed(ui.FieldPOChangeTaxCode)); code != "" {
		if !taxCode.MatchString(code) {
			l.fail(name(ui.FieldPOChangeTaxCode), i18n.EntryTaxCodeInvalid)
		}
		it.TaxCode = gen.NewOptString(code)
	}
	if day, wrong := dateParam(typed(ui.FieldPOChangeDelivery)); wrong != "" {
		l.fail(name(ui.FieldPOChangeDelivery), i18n.ActionDateInvalid)
	} else if day.Set {
		it.DeliveryDate = day
	}
}

// keptItem is what an item sent keeps of the item the order, or else the
// draft, has in its place: what the API lets no change move (its
// account, assignment, unit, material, contract item, stock location)
// and what the form does not ask for (its tolerances), and the values
// the form then overwrites. The API's derived fields are left out.
func keptItem(base gen.PurchaseOrderItem) gen.PurchaseOrderItem {
	return gen.PurchaseOrderItem{MaterialID: base.MaterialID, Quantity: gen.Quantity{Unit: base.Quantity.Unit}, PriceUnit: base.PriceUnit,
		AccountID: base.AccountID, AccountAssignment: base.AccountAssignment, CostCenterID: base.CostCenterID, OverDeliveryPct: base.OverDeliveryPct,
		UnderDeliveryPct: base.UnderDeliveryPct, ContractItemNo: base.ContractItemNo, PlantID: base.PlantID, StorageLocationID: base.StorageLocationID,
		DeliveryDate: base.DeliveryDate}
}

// changeSent is what a checked form sends: the header's fields, the
// items, and for each item sent the line it was typed on, so the API's
// refusal of items[i] is said on its line.
type changeSent struct {
	orderDate gen.OptDate
	term      gen.OptString
	items     []gen.PurchaseOrderItem
	lines     []*changeLine
}

// checkHeader checks the reason, the order date and the payment term's
// code, whose shape is a supplier's payment term's (paymentTerm,
// suppliers_form.go).
func (t *changeTyped) checkHeader(sent *changeSent) {
	t.errs = map[string]i18n.Key{}
	switch {
	case t.reason == "":
		t.errs[ui.FieldPOChangeReason] = i18n.POChangeReasonNeeded
	case utf8.RuneCountInString(t.reason) > maxChangeReason:
		t.errs[ui.FieldPOChangeReason] = i18n.POChangeReasonLong
	}
	var dateErr i18n.Key
	if sent.orderDate, dateErr = dateParam(t.orderDate); dateErr != "" {
		t.errs[ui.FieldPOChangeOrderDate] = i18n.ActionDateInvalid
	}
	if t.term != "" {
		if !paymentTerm.MatchString(t.term) {
			t.errs[ui.FieldPOChangeTerm] = i18n.POChangeTermInvalid
		}
		sent.term = gen.NewOptString(t.term)
	}
}

// check checks the form against the items in their places (base: the
// order's, then those a draft added) and builds what is sent; ok is
// false when anything is wrong, said on its field. The items taken out
// are the last, none is taken out where one is added (an added item
// would take the place, and so the number, account and unit, of the one
// taken out), and one item at least stays.
func (t *changeTyped) check(loc i18n.Locale, currency string, base []gen.PurchaseOrderItem) (changeSent, bool) {
	var sent changeSent
	t.checkHeader(&sent)
	staying := len(t.items)
	for staying > 0 && t.items[staying-1].remove {
		staying--
	}
	for i := range t.items[:staying] {
		l := &t.items[i]
		if l.remove {
			t.itemsErr = i18n.POChangeRemoveLast
			continue
		}
		it := keptItem(base[i])
		l.check(loc, "", currency, &it)
		sent.items, sent.lines = append(sent.items, it), append(sent.lines, l)
	}
	for i := range t.added {
		l := &t.added[i]
		it := gen.PurchaseOrderItem{Quantity: gen.Quantity{Unit: strings.ToUpper(strings.TrimSpace(l.values[ui.FieldPOChangeUnit]))}}
		l.check(loc, ui.POChangeAdded, currency, &it)
		switch {
		case it.Quantity.Unit == "":
			l.fail(ui.FieldPOChangeUnit, i18n.EntryUnitNeeded)
		case !unitCode.MatchString(it.Quantity.Unit):
			l.fail(ui.FieldPOChangeUnit, i18n.EntryUnitInvalid)
		}
		if strings.TrimSpace(l.values[ui.FieldPOChangeAccount]) == "" {
			l.fail(ui.FieldPOChangeAccount, i18n.EntryAccountNeeded)
		}
		if cc := strings.ToUpper(strings.TrimSpace(l.values[ui.FieldPOChangeCostCenter])); cc != "" && !centerCode.MatchString(cc) {
			l.fail(ui.FieldPOChangeCostCenter, i18n.EntryCodeInvalid)
		}
		sent.items, sent.lines = append(sent.items, it), append(sent.lines, l)
	}
	switch {
	case t.itemsErr != "":
	case staying < len(t.items) && len(t.added) > 0:
		t.itemsErr = i18n.POChangeRemoveOrAdd
	case len(sent.items) == 0:
		t.itemsErr = i18n.POChangeItemsNeeded
	}
	return sent, t.valid()
}

// valid reports whether nothing is wrong with the form.
func (t *changeTyped) valid() bool {
	ok := len(t.errs) == 0 && t.itemsErr == ""
	for _, l := range slices.Concat(t.items, t.added) {
		ok = ok && len(l.errs) == 0
	}
	return ok
}

// resolveAdded looks up the account each added item names by its number
// and its cost center by its code, in the order's company (through
// their pick lists for a person who reads them, else listAccounts and
// listCostCenters: accountsAndCenters), and sets the ids on the items
// sent, or says on the line what is not known. The tax code of every
// item and the unit of an added one, picked from the lists drawn for
// their columns, are held to the picker's rule first (pickedOnce). It
// reports whether every item can be sent.
func (s *Server) resolveAdded(ctx context.Context, m me, company uuid.UUID, t *changeTyped, sent *changeSent) bool {
	lk := &lookups{left: maxCodeLookups}
	taxCode, unit := s.pickedOnce(ctx, m, ui.LookupInputTaxCode, company, &lk.left), s.pickedOnce(ctx, m, ui.LookupUnit, uuid.Nil, &lk.left)
	listed := func(l *changeLine, field string, rule func(string) i18n.Key) {
		if why := rule(strings.ToUpper(strings.TrimSpace(l.values[field]))); why != "" {
			l.fail(field, why)
		}
	}
	for i := range t.items {
		if !t.items[i].remove {
			listed(&t.items[i], ui.FieldPOChangeTaxCode, taxCode)
		}
	}
	for i := range t.added {
		listed(&t.added[i], ui.POChangeAdded+ui.FieldPOChangeTaxCode, taxCode)
		listed(&t.added[i], ui.FieldPOChangeUnit, unit)
	}
	if len(t.added) == 0 {
		return t.valid()
	}
	code := func(field string) func(changeLine) string {
		return func(l changeLine) string { return strings.ToUpper(strings.TrimSpace(l.values[field])) }
	}
	account, center := code(ui.FieldPOChangeAccount), code(ui.FieldPOChangeCostCenter)
	codes := func(of func(changeLine) string) []string {
		out := make([]string, len(t.added))
		for i, l := range t.added {
			out[i] = of(l)
		}
		return out
	}
	accounts, centers := s.accountsAndCenters(ctx, m, lk, company, book{more: true}, codes(account), codes(center))
	first := len(sent.items) - len(t.added)
	for i := range t.added {
		l, it := &t.added[i], &sent.items[first+i]
		if f := accounts[account(*l)]; f.err != "" {
			l.fail(ui.FieldPOChangeAccount, f.err)
		} else {
			it.AccountID = f.id
		}
		if c := center(*l); c != "" {
			if f := centers[c]; f.err != "" {
				l.fail(ui.FieldPOChangeCostCenter, f.err)
			} else {
				it.CostCenterID = gen.NewOptUUID(f.id)
			}
		}
	}
	return t.valid()
}

// markRefusedItems records, on the lines sent, the items' fields the
// API's problem names (items[i] or items[i].field) and why.
func markRefusedItems(prob gen.Problem, lines []*changeLine) {
	for i, fields := range refusedFields(prob, changeItemsListName, len(lines)) {
		for _, rf := range fields {
			lines[i].refused = append(lines[i].refused, ui.POChangeRefused{Field: rf.api, Reason: rf.reason})
		}
	}
}

// changeLines are lines as the form shows them, numbered from 1.
func changeLines(lines []changeLine, units []string) []ui.POChangeLine {
	out := make([]ui.POChangeLine, 0, len(lines))
	for i, l := range lines {
		line := ui.POChangeLine{No: i + 1, Values: l.values, Errors: l.errs, Remove: l.remove, Refused: l.refused}
		if i < len(units) {
			line.Unit = units[i]
		}
		out = append(out, line)
	}
	return out
}

// changeTarget is the change a form is for: its order as it reads, the
// draft it edits (nil for a new change) with its ETag, and the items in
// their places that an item sent keeps its fixed fields from: the
// order's, then those the draft added.
type changeTarget struct {
	po   gen.PurchaseOrder
	ch   *gen.PurchaseOrderChange
	etag string
	base []gen.PurchaseOrderItem
}

// action is the form's address, back the page it leads back to.
func (c changeTarget) action() string {
	if c.ch == nil {
		return ui.NewPurchaseOrderChangePath(c.po.ID.String())
	}
	return ui.POChangeEditPath(c.po.ID.String(), c.ch.ID.String())
}

func (c changeTarget) back() string {
	if c.ch == nil {
		return ui.PurchaseOrderChangesPath(c.po.ID.String())
	}
	return ui.PurchaseOrderChangePath(c.po.ID.String(), c.ch.ID.String())
}

// title is the form's page's title.
func (c changeTarget) title() i18n.Key {
	if c.ch == nil {
		return i18n.POChangeNewTitle
	}
	return i18n.POChangeEditTitle
}

// closed is why the target takes no form: an order that is not released
// for a new change, a change that is no longer a draft.
func (c changeTarget) closed() i18n.Key {
	switch {
	case c.ch != nil && c.ch.Status != "draft":
		return i18n.POChangeNotDraft
	case c.ch == nil && c.po.Status != "released":
		return i18n.POChangeNotReleased
	}
	return ""
}

// changeBarred answers a person who may not write changes: 403 and a
// notice, no form, nothing read (hiding the form's link is not enough).
// It reports whether it answered.
func (s *Server) changeBarred(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permCreateOrders) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.POChangeFormPage(s.page(title, ui.PurchaseOrdersPath, p, m), ui.POChangeForm{Barred: true, Edit: title == i18n.POChangeEditTitle}))
	return true
}

// changeTargetOf reads what the form of the address is for: the order,
// and the draft when the address names a change. ok is false when the
// answer is already written.
func (s *Server) changeTargetOf(w http.ResponseWriter, r *http.Request, p *person, m me, order uuid.UUID, change *uuid.UUID) (changeTarget, bool) {
	var c changeTarget
	if change != nil {
		ch, tag, ok := s.readOrderChange(w, r, p, m, order, *change)
		if !ok {
			return c, false
		}
		c.ch, c.etag = &ch, tag
	}
	po, ok := s.changedOrder(w, r, p, m, order, i18n.POChangeRefusedTitle)
	if !ok {
		return c, false
	}
	c.po, c.base = po, po.Items
	if c.ch != nil && len(c.ch.Items) > len(po.Items) {
		c.base = slices.Concat(po.Items, c.ch.Items[len(po.Items):])
	}
	return c, true
}

// showChangeForm renders the form with status: what was typed, or the
// order's and the draft's values, with fresh empty lines for items to
// add, a new idempotency key, and the API's refusal of what was sent.
func (s *Server) showChangeForm(w http.ResponseWriter, r *http.Request, p *person, m me, c changeTarget, status int, t changeTyped, refused *ui.Refusal) {
	f := ui.POChangeForm{Order: orderOf(c.po), Edit: c.ch != nil, Back: c.back(), Closed: c.closed()}
	if f.Closed != "" {
		s.render(w, r, max(status, http.StatusConflict), ui.POChangeFormPage(s.page(c.title(), ui.PurchaseOrdersPath, p, m), f))
		return
	}
	units := make([]string, 0, len(c.base))
	for _, it := range c.base {
		units = append(units, it.Quantity.Unit)
	}
	added := slices.Clone(t.added)
	for range min(blankAddedLines, maxAddedLines-len(added)) {
		added = append(added, changeLine{})
	}
	f.Action, f.CSRF, f.Key, f.ETag, f.Currency = c.action(), p.CSRF, uuid.NewString(), c.etag, c.po.Currency
	f.Reason, f.OrderDate, f.Term, f.Errors, f.ItemsError, f.Refusal = t.reason, t.orderDate, t.term, t.errs, t.itemsErr, refused
	f.Items, f.Added = changeLines(t.items, units), changeLines(added, nil)
	f.Picks = s.changePicks(r.Context(), m, c.po.LegalEntityID)
	s.render(w, r, status, ui.POChangeFormPage(s.page(c.title(), ui.PurchaseOrdersPath, p, m), f))
}

// changePicks are the form's pick lists (ADR-0087), all of the order's
// company: the payment terms, the company's tax codes of purchases and
// the units read for their lists, its accounts and cost centers asked
// for as the person types.
func (s *Server) changePicks(ctx context.Context, m me, company uuid.UUID) ui.POChangePicks {
	return ui.POChangePicks{Company: company.String(), Terms: s.lookupList(ctx, m, ui.LookupPaymentTerm, uuid.Nil),
		TaxCodes: s.lookupList(ctx, m, ui.LookupInputTaxCode, company), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
		Accounts: s.lookupOf(m, ui.LookupAccount), Centers: s.lookupOf(m, ui.LookupCostCenter)}
}

// changeFormIDs are the order's id and, for a draft's form, the
// change's; ok is false, the answer written, when either is none.
func (s *Server) changeFormIDs(w http.ResponseWriter, r *http.Request, edit bool) (uuid.UUID, *uuid.UUID, bool) {
	if edit {
		order, change, ok := s.orderChangeIDs(w, r)
		return order, &change, ok
	}
	order, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return order, nil, false
	}
	return order, nil, true
}

// newOrderChange is the form of a new change, filled from the order.
func (s *Server) newOrderChange(w http.ResponseWriter, r *http.Request, p *person) {
	s.openChangeForm(w, r, p, false)
}

// editOrderChange is a draft's form, filled from the draft.
func (s *Server) editOrderChange(w http.ResponseWriter, r *http.Request, p *person) {
	s.openChangeForm(w, r, p, true)
}

// openChangeForm is the form as it is opened.
func (s *Server) openChangeForm(w http.ResponseWriter, r *http.Request, p *person, edit bool) {
	order, change, ok := s.changeFormIDs(w, r, edit)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	title := i18n.POChangeNewTitle
	if edit {
		title = i18n.POChangeEditTitle
	}
	if s.changeBarred(w, r, p, m, title) {
		return
	}
	c, ok := s.changeTargetOf(w, r, p, m, order, change)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	s.showChangeForm(w, r, p, m, c, http.StatusOK, typedChange(loc, c.po, c.ch), nil)
}

// createOrderChange drafts the change (createPurchaseOrderChange): done,
// the person goes to the change's page, which shows the totals the API
// computed and offers its submission.
func (s *Server) createOrderChange(w http.ResponseWriter, r *http.Request, p *person) {
	s.sendChangeForm(w, r, p, false)
}

// saveOrderChange changes the draft (updatePurchaseOrderChange) at the
// version its form was opened at.
func (s *Server) saveOrderChange(w http.ResponseWriter, r *http.Request, p *person) {
	s.sendChangeForm(w, r, p, true)
}

// sendChangeForm checks the form sent, looks up what its added items
// name and sends it; what is wrong, and what the API refuses, is said on
// the form with what was typed kept.
func (s *Server) sendChangeForm(w http.ResponseWriter, r *http.Request, p *person, edit bool) {
	order, change, ok := s.changeFormIDs(w, r, edit)
	if !ok {
		return
	}
	back := ui.PurchaseOrderChangesPath(order.String())
	key, ok := s.formKey(w, r, back, i18n.POChangeBack)
	if !ok {
		return
	}
	ifMatch := r.PostForm.Get(ui.FieldIfMatch)
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	title := i18n.POChangeNewTitle
	if edit {
		title = i18n.POChangeEditTitle
	}
	if s.changeBarred(w, r, p, m, title) {
		return
	}
	c, ok := s.changeTargetOf(w, r, p, m, order, change)
	if !ok {
		return
	}
	t, isForm := readChangeForm(r.PostForm, len(c.base))
	if !isForm || (edit && ifMatch == "") {
		// Not the page's form, or one of an order whose items changed
		// since: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, back, i18n.POChangeBack))
		return
	}
	if edit {
		// The form keeps the version it was opened with, not the one just
		// read: its next send meets the 412 of a change meanwhile rather
		// than overwrite it unseen.
		c.etag = ifMatch
	}
	if c.closed() != "" {
		s.showChangeForm(w, r, p, m, c, http.StatusConflict, t, nil)
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	sent, valid := t.check(loc, c.po.Currency, c.base)
	if !valid || !s.resolveAdded(r.Context(), m, c.po.LegalEntityID, &t, &sent) {
		s.showChangeForm(w, r, p, m, c, http.StatusUnprocessableEntity, t, nil)
		return
	}
	s.writeChange(w, r, p, m, c, t, sent, ifMatch, key)
}

// writeChange sends the checked form: a new change created, a draft
// patched with its items replaced as a whole.
func (s *Server) writeChange(w http.ResponseWriter, r *http.Request, p *person, m me, c changeTarget, t changeTyped, sent changeSent, ifMatch, key string) {
	var res any
	var err error
	operation, title, done := "createPurchaseOrderChange", i18n.POChangeCreateRefused, "created"
	if c.ch == nil {
		res, err = s.API.CreatePurchaseOrderChange(r.Context(), &gen.PurchaseOrderChangeCreate{Reason: t.reason, OrderDate: sent.orderDate,
			PaymentTermCode: sent.term, Items: sent.items}, gen.CreatePurchaseOrderChangeParams{ID: c.po.ID, IdempotencyKey: key})
	} else {
		operation, title, done = "updatePurchaseOrderChange", i18n.POChangeSaveRefused, "saved"
		res, err = s.API.UpdatePurchaseOrderChange(r.Context(), &gen.PurchaseOrderChangeUpdate{Reason: gen.NewOptString(t.reason), OrderDate: sent.orderDate,
			PaymentTermCode: sent.term, Items: sent.items}, gen.UpdatePurchaseOrderChangeParams{ID: c.po.ID, ChangeID: c.ch.ID, IfMatch: ifMatch, IdempotencyKey: key})
	}
	var id uuid.UUID
	switch got := res.(type) {
	case *gen.PurchaseOrderChangeHeaders:
		id = got.Response.ID
	case *gen.UpdatePurchaseOrderChangeOKHeaders:
		id = got.Response.ID
	default:
		prob, show := s.refusal(w, r, p, operation, res, err)
		if !show {
			return
		}
		markRefusedItems(prob, sent.lines)
		s.showChangeForm(w, r, p, m, c, int(prob.Status), t, explainIn(i18n.POChangeProblems, title, prob, m))
		return
	}
	http.Redirect(w, r, ui.PurchaseOrderChangePath(c.po.ID.String(), id.String())+"?done="+done, http.StatusSeeOther)
}
