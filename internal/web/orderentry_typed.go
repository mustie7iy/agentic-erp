package web

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the sales order form holds as the person typed it, and its checks
// before the API is called, so a typed value stays on the page: the
// shapes the contract gives (SalesOrderCreate, SalesItemCreate,
// SalesOrderChangeRequest). Whether a code is known, a quantity or a
// price above zero, a date allowed, is the API's to say.

// orderEntryBlankLines is how many empty lines a new order starts with.
const orderEntryBlankLines = 3

// The contract's lengths: an item's description and key, a tax code and
// a change's reason.
const (
	orderEntryMaxDescription = 200
	orderEntryMaxKey         = 40
	orderEntryMaxTaxCode     = 20
	orderEntryMaxReason      = 500
)

// deliveryBlock is a delivery block's code as the API takes it (V259).
var deliveryBlock = regexp.MustCompile(`^[A-Z0-9_]{1,10}$`)

// orderEntryLine is one line as typed: its number in the form, the
// order's item it is ("" for a new line), its fields by name, whether it
// is ticked to be removed, what is wrong with each field, what the API
// refused of it, the ids its codes were looked up to and, checked and
// looked up, the item that is sent (a new line) or its change (an item
// the order has, changed when its quantity or price was).
type orderEntryLine struct {
	no      int
	itemNo  string
	v       map[string]string
	removed bool
	errs    map[string]i18n.Key
	refused []ui.LineRefusal
	focus   bool
	ids     map[string]uuid.UUID
	item    gen.SalesItemCreate
	change  gen.SalesOrderItemChange
	changed bool
}

// blank reports whether a new line holds nothing: it is left out.
func (l orderEntryLine) blank() bool {
	if l.itemNo != "" {
		return false
	}
	for _, v := range l.v {
		if v != "" {
			return false
		}
	}
	return true
}

// fail records what is wrong with the line's field.
func (l *orderEntryLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// check checks a new line's shapes in the person's locale and the
// order's currency, and begins the item that is sent: a material or a
// description, a key, a quantity, a price when one is typed (else the
// API takes the one recorded for its key), a price unit only with a
// price, an account, and the unit's and the tax code's shapes, taken in
// capitals as the API keeps them.
func (l *orderEntryLine) check(loc i18n.Locale, currency string) {
	for _, name := range []string{ui.FieldOrderEntryUnit, ui.FieldOrderEntryTaxCode} {
		l.v[name] = strings.ToUpper(l.v[name])
	}
	it := gen.SalesItemCreate{}
	if text := l.v[ui.FieldOrderEntryDescription]; textError(text, orderEntryMaxDescription) != "" {
		l.fail(ui.FieldOrderEntryDescription, i18n.EntryTextTooLong)
	}
	if key := l.v[ui.FieldOrderEntryKey]; key != "" {
		if utf8.RuneCountInString(key) > orderEntryMaxKey {
			l.fail(ui.FieldOrderEntryKey, i18n.OrderEntryKeyTooLong)
		}
		it.ItemKey = gen.NewOptString(key)
	}
	l.named(l.v[ui.FieldOrderEntryMaterial] == "")
	quantity := l.decimal(ui.FieldOrderEntryQuantity, loc.Quantity, i18n.OrderEntryQuantityNeeded, i18n.EntryQuantityInvalid)
	it.Quantity = gen.Quantity{Value: quantity, Unit: l.v[ui.FieldOrderEntryUnit]}
	if unit := it.Quantity.Unit; unit != "" && !unitCode.MatchString(unit) {
		l.fail(ui.FieldOrderEntryUnit, i18n.EntryUnitInvalid)
	}
	it.UnitPrice, it.PriceUnit = l.price(loc, currency)
	if l.v[ui.FieldOrderEntryAccount] == "" {
		l.fail(ui.FieldOrderEntryAccount, i18n.EntryAccountNeeded)
	}
	if code := l.v[ui.FieldOrderEntryTaxCode]; code != "" {
		if utf8.RuneCountInString(code) > orderEntryMaxTaxCode {
			l.fail(ui.FieldOrderEntryTaxCode, i18n.OrderEntryTaxCodeTooLong)
		}
		it.TaxCode = gen.NewOptString(code)
	}
	l.item = it
}

// price is the line's price as typed, with its price unit: none when no
// price is typed, so the API takes the one recorded; a price unit is
// sent only with a price.
func (l *orderEntryLine) price(loc i18n.Locale, currency string) (gen.OptMoney, gen.OptInt32) {
	per := l.count(ui.FieldOrderEntryPriceUnit)
	if l.v[ui.FieldOrderEntryPrice] == "" {
		if per.Set {
			l.fail(ui.FieldOrderEntryPriceUnit, i18n.OrderEntryPriceUnitAlone)
		}
		return gen.OptMoney{}, gen.OptInt32{}
	}
	amount, ok := loc.Amount(l.v[ui.FieldOrderEntryPrice])
	if !ok {
		l.fail(ui.FieldOrderEntryPrice, i18n.EntryAmountInvalid)
	}
	return gen.NewOptMoney(gen.Money{Amount: amount, Currency: currency}), per
}

// named says the description and the unit a line without a material
// needs: at once (needed), and again once its material was looked up.
func (l *orderEntryLine) named(needed bool) {
	if !needed {
		return
	}
	if l.v[ui.FieldOrderEntryDescription] == "" {
		l.fail(ui.FieldOrderEntryDescription, i18n.OrderEntryDescriptionNeeded)
	}
	if l.v[ui.FieldOrderEntryUnit] == "" {
		l.fail(ui.FieldOrderEntryUnit, i18n.OrderEntryUnitNeeded)
	}
}

// decimal reads the field's decimal as typed in the person's locale: it
// is needed, and one read can take.
func (l *orderEntryLine) decimal(field string, read func(string) (string, bool), needed, invalid i18n.Key) string {
	value, ok := read(l.v[field])
	switch {
	case l.v[field] == "":
		l.fail(field, needed)
	case !ok:
		l.fail(field, invalid)
	}
	return value
}

// count reads the field's whole number of at least one, unset when the
// field is empty.
func (l *orderEntryLine) count(field string) gen.OptInt32 {
	if l.v[field] == "" {
		return gen.OptInt32{}
	}
	n, err := strconv.ParseInt(l.v[field], 10, 32)
	if err != nil || n < 1 {
		l.fail(field, i18n.OrderEntryNumberInvalid)
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(int32(n))
}

// orderEntryShown are an order's item's fields as the form shows them: its
// material's number or its key, its description, its quantity and price
// in the person's locale, its price unit, its account by number and its
// tax code. A change compares what was typed with these, so an item
// changes only where the person changed it.
func orderEntryShown(loc i18n.Locale, it gen.SalesOrderItem) map[string]string {
	v := map[string]string{ui.FieldOrderEntryDescription: it.Description, ui.FieldOrderEntryQuantity: loc.AmountInput(it.Quantity.Value),
		ui.FieldOrderEntryUnit: it.Quantity.Unit, ui.FieldOrderEntryPrice: loc.AmountInput(it.UnitPrice.Amount),
		ui.FieldOrderEntryPriceUnit: strconv.Itoa(int(it.PriceUnit)), ui.FieldOrderEntryAccount: it.AccountNumber, ui.FieldOrderEntryTaxCode: it.TaxCode.Or("")}
	key := ui.FieldOrderEntryKey
	if it.MaterialID.Set {
		key = ui.FieldOrderEntryMaterial
	}
	v[key] = it.ItemKey.Or("")
	return v
}

// checkChange checks the change of an item the order has: its quantity
// in its own unit and its price with its price unit, each sent only when
// typed otherwise than shown. A price is changed, never cleared: the API
// keeps an item's price when none is sent.
func (l *orderEntryLine) checkChange(loc i18n.Locale, it gen.SalesOrderItem, currency string) {
	shown := orderEntryShown(loc, it)
	if l.v[ui.FieldOrderEntryQuantity] != shown[ui.FieldOrderEntryQuantity] {
		quantity := l.decimal(ui.FieldOrderEntryQuantity, loc.Quantity, i18n.OrderEntryQuantityNeeded, i18n.EntryQuantityInvalid)
		l.change.Quantity, l.changed = gen.NewOptQuantity(gen.Quantity{Value: quantity, Unit: it.Quantity.Unit}), true
	}
	if l.v[ui.FieldOrderEntryPrice] == shown[ui.FieldOrderEntryPrice] && l.v[ui.FieldOrderEntryPriceUnit] == shown[ui.FieldOrderEntryPriceUnit] {
		return
	}
	if l.v[ui.FieldOrderEntryPrice] == "" {
		l.fail(ui.FieldOrderEntryPrice, i18n.OrderEntryPriceKept)
		return
	}
	l.change.UnitPrice, l.change.PriceUnit = l.price(loc, currency)
	l.changed = true
}

// orderEntryTyped is what the person typed in the order form: its
// header's fields and its lines' defaults by name (v), what the form's
// button asks (op), a change's ETag and the company a new order's
// currency was filled in for; what is wrong with each field, the API's
// refusal, and what was looked up and is sent.
type orderEntryTyped struct {
	v                 map[string]string
	ifMatch, op       string
	filledFor         string
	errs              map[string]ui.FormSaid
	linesErr          i18n.Key
	lines             []orderEntryLine
	refusal           *ui.Refusal
	changed           bool
	customer          uuid.UUID
	billTo, payer     gen.OptUUID // unset when left empty: the API names the party (V251)
	plant             gen.OptUUID
	requested         gen.OptDate
	sentNew, sentKept []int // the lines sent as new items and as changed ones, by index
}

// fail records what is wrong with a header's field.
func (t *orderEntryTyped) fail(field string, k i18n.Key) { t.say(field, ui.FormSaid{Key: k}) }

// say records what the form says of a header's field.
func (t *orderEntryTyped) say(field string, said ui.FormSaid) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = said
}

// readOrderEntryForm reads the posted form: its header and defaults, what
// it asks, and its lines in their order with the order's item each is,
// at most ui.MaxFormLines; a new line ticked to be left out is dropped
// and the rest numbered again, an item the order has ticked to be removed
// is kept, ticked.
func readOrderEntryForm(r *http.Request) orderEntryTyped {
	f := r.PostForm
	t := orderEntryTyped{v: map[string]string{}, ifMatch: f.Get(ui.FieldIfMatch), op: f.Get(ui.FieldOp), filledFor: f.Get(ui.FieldFilledFor)}
	for _, h := range ui.OrderEntryHeaderFields {
		t.v[h.Name] = strings.TrimSpace(f.Get(h.Name))
	}
	for _, fd := range ui.OrderEntryLineFields {
		if fd.Default {
			t.v[ui.FieldOrderEntryDefault+fd.Name] = strings.TrimSpace(f.Get(ui.FieldOrderEntryDefault + fd.Name))
		}
	}
	ticked := map[string]bool{}
	for _, v := range f[ui.FieldLineRemove] {
		ticked[v] = true
	}
	for i := range min(len(f[ui.FieldOrderEntryQuantity]), ui.MaxFormLines) {
		l := orderEntryLine{v: map[string]string{}, itemNo: orderEntryNth(f[ui.FieldOrderEntryItemNo], i), removed: ticked[strconv.Itoa(i+1)]}
		if l.removed && l.itemNo == "" {
			continue
		}
		l.no = len(t.lines) + 1
		for _, fd := range ui.OrderEntryLineFields {
			l.v[fd.Name] = strings.TrimSpace(orderEntryNth(f[fd.Name], i))
		}
		t.lines = append(t.lines, l)
	}
	return t
}

// orderEntryNth is the i-th value, "" when the form sent fewer.
func orderEntryNth(values []string, i int) string {
	if i < len(values) {
		return values[i]
	}
	return ""
}

// switched reports whether a new order's company is not the one its
// currency was filled in for: chosen in the browser without htmx, the
// form was not rendered for it, and sending it would send one company's
// currency for another.
func (t orderEntryTyped) switched() bool {
	return uuid.Validate(t.v[ui.FieldCompany]) == nil && t.filledFor != "" && t.filledFor != t.v[ui.FieldCompany]
}

// pad gives the form at least n lines.
func (t *orderEntryTyped) pad(n int) {
	for len(t.lines) < n {
		t.lines = append(t.lines, orderEntryLine{no: len(t.lines) + 1, v: map[string]string{}})
	}
}

// added is the form with a line added, focused, while it takes another.
func (t *orderEntryTyped) added() {
	if len(t.lines) < ui.MaxFormLines {
		t.lines = append(t.lines, orderEntryLine{no: len(t.lines) + 1, v: map[string]string{}, focus: true})
	}
}

// checkHeader checks the header's shapes before the API is called: a new
// order's customer and currency, and, when typed, the payment terms, the
// requested delivery date and a change's reason; the currency and the
// terms are taken in capitals.
func (t *orderEntryTyped) checkHeader(edit bool) {
	for _, name := range []string{ui.FieldCurrency, ui.FieldOrderEntryTerm, ui.FieldOrderEntryBlock} {
		t.v[name] = strings.ToUpper(t.v[name])
	}
	if !edit && t.v[ui.FieldOrderEntryCustomer] == "" {
		t.fail(ui.FieldOrderEntryCustomer, i18n.OrderEntryCustomerNeeded)
	}
	if !edit && !currencyCode.MatchString(t.v[ui.FieldCurrency]) {
		t.fail(ui.FieldCurrency, i18n.ProposeCurrencyInvalid)
	}
	if term := t.v[ui.FieldOrderEntryTerm]; term != "" && !paymentTerm.MatchString(term) {
		t.fail(ui.FieldOrderEntryTerm, i18n.OrderEntryTermInvalid)
	}
	if block := t.v[ui.FieldOrderEntryBlock]; block != "" && !deliveryBlock.MatchString(block) {
		t.fail(ui.FieldOrderEntryBlock, i18n.OrderEntryBlockInvalid)
	}
	var wrong i18n.Key
	if t.requested, wrong = dateParam(t.v[ui.FieldOrderEntryRequested]); wrong != "" {
		t.fail(ui.FieldOrderEntryRequested, i18n.ActionDateInvalid)
	}
	if utf8.RuneCountInString(t.v[ui.FieldOrderEntryReason]) > orderEntryMaxReason {
		t.fail(ui.FieldOrderEntryReason, i18n.OrderEntryReasonTooLong)
	}
}

// checkLines leaves the empty new lines out, gives each other new line
// the header's defaults for the fields it leaves empty and checks it, and
// checks the change of each item the order has (items, by number) that
// is not removed. A new order has at least one line.
func (t *orderEntryTyped) checkLines(loc i18n.Locale, currency string, items map[string]gen.SalesOrderItem) {
	lines := t.lines[:0]
	for _, l := range t.lines {
		if l.blank() {
			continue
		}
		l.no = len(lines) + 1
		it, kept := items[l.itemNo]
		l.change.ItemNo = it.ItemNo
		switch {
		case l.itemNo == "":
			for _, fd := range ui.OrderEntryLineFields {
				if fd.Default && l.v[fd.Name] == "" {
					l.v[fd.Name] = t.v[ui.FieldOrderEntryDefault+fd.Name]
				}
			}
			l.check(loc, currency)
		case !kept:
			l.fail(ui.FieldOrderEntryQuantity, i18n.OrderEntryItemGone)
		case !l.removed:
			l.checkChange(loc, it, currency)
		}
		lines = append(lines, l)
	}
	t.lines = lines
	if len(lines) == 0 && items == nil {
		t.linesErr = i18n.OrderEntryLinesNeeded
	}
}

// sound reports whether nothing is wrong with the form.
func (t orderEntryTyped) sound() bool {
	for _, l := range t.lines {
		if len(l.errs) > 0 {
			return false
		}
	}
	return len(t.errs) == 0 && t.linesErr == ""
}

// newItems are the new lines as the API takes them, noted by index for
// the API's refusal to name them.
func (t *orderEntryTyped) newItems() []gen.SalesItemCreate {
	var out []gen.SalesItemCreate
	t.sentNew = nil
	for i, l := range t.lines {
		if l.itemNo == "" {
			out = append(out, l.item)
			t.sentNew = append(t.sentNew, i)
		}
	}
	return out
}

// create is the new order as the API takes it.
func (t *orderEntryTyped) create(company uuid.UUID) *gen.SalesOrderCreate {
	body := &gen.SalesOrderCreate{LegalEntityID: gen.NewOptUUID(company), CustomerID: gen.NewOptUUID(t.customer),
		Currency: gen.NewOptString(t.v[ui.FieldCurrency]), RequestedDeliveryDate: t.requested, PlantID: t.plant, Items: t.newItems(),
		BillToID: t.billTo, PayerID: t.payer}
	if term := t.v[ui.FieldOrderEntryTerm]; term != "" {
		body.PaymentTermCode = gen.NewOptString(term)
	}
	if block := t.v[ui.FieldOrderEntryBlock]; block != "" {
		body.DeliveryBlockCode = gen.NewOptString(block)
	}
	return body
}

// changeOf is the change of the order as the API takes it: what the
// person changed of it and nothing else. Its requested delivery date
// typed otherwise than the order has it (cleared: null), payment terms
// typed otherwise, the reason when one is given, the items changed, the
// lines added and the items removed. A form that changes nothing sends
// nothing to change, which the API refuses in its words.
func (t *orderEntryTyped) changeOf(so gen.SalesOrder) *gen.SalesOrderChangeRequest {
	body := &gen.SalesOrderChangeRequest{NewItems: t.newItems()}
	was := ""
	if d, ok := so.RequestedDeliveryDate.Get(); ok {
		was = d.Format(time.DateOnly)
	}
	if t.v[ui.FieldOrderEntryRequested] != was {
		body.RequestedDeliveryDate = gen.OptNilDate{Set: true, Null: !t.requested.Set, Value: t.requested.Value}
	}
	if term := t.v[ui.FieldOrderEntryTerm]; term != "" && term != so.PaymentTermCode {
		body.PaymentTermCode = gen.NewOptString(term)
	}
	if block := t.v[ui.FieldOrderEntryBlock]; block != so.DeliveryBlockCode.Or("") {
		body.DeliveryBlockCode = gen.OptNilString{Set: true, Null: block == "", Value: block}
	}
	if reason := t.v[ui.FieldOrderEntryReason]; reason != "" {
		body.Reason = gen.NewOptString(reason)
	}
	t.sentKept = nil
	for i, l := range t.lines {
		switch {
		case l.itemNo == "":
		case l.removed:
			body.RemovedItems = append(body.RemovedItems, l.change.ItemNo)
		case l.changed:
			body.Items = append(body.Items, l.change)
			t.sentKept = append(t.sentKept, i)
		}
	}
	return body
}

// partyNotOne is the field error's code of a bill-to party or payer the
// customer's sales data do not name (createSalesOrder, V230), and
// orderPartyProblems what the form says above itself of it.
const partyNotOne = "not_a_party"

var orderPartyProblems = map[string]i18n.Key{"request.validation_failed": i18n.OrderEntryPartyFix}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, a header's on its field and a
// line's under its line, in the code's words where the form has them: a
// new order's lines are its items (items[i].field), a change's new lines
// its new_items and the items it changes its items.
func (t *orderEntryTyped) refuse(prob gen.Problem, m me, edit bool) {
	t.refusal = explainIn(i18n.OrderEntryProblems, i18n.OrderEntryRefusedTitle, prob, m)
	why := ui.FormSaid{Key: i18n.OrderEntryProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		for _, h := range ui.OrderEntryHeaderFields {
			switch {
			case fe.Field != h.API:
			case fe.Code == partyNotOne:
				// The API's own reason, in the field error's code: the
				// problem's code says only that a field is not valid.
				t.say(h.Name, ui.FormSaid{Key: i18n.OrderEntryPartyNot, Code: prob.Code})
				t.refusal = explainIn(orderPartyProblems, i18n.OrderEntryRefusedTitle, prob, m)
			default:
				t.say(h.Name, why)
			}
		}
	}
	if !edit {
		t.refusedLines(prob, "items", t.sentNew, why)
		return
	}
	t.refusedLines(prob, "new_items", t.sentNew, why)
	t.refusedLines(prob, "items", t.sentKept, why)
}

// refusedLines records under each line sent in the list (sent, by the
// line's index) the fields of it the API's refusal names.
func (t *orderEntryTyped) refusedLines(prob gen.Problem, list string, sent []int, why ui.FormSaid) {
	for i, fields := range refusedFields(prob, list, len(sent)) {
		l := &t.lines[sent[i]]
		for _, rf := range fields {
			l.refused = append(l.refused, ui.LineRefusal{Field: ui.OrderEntryLabel(rf.api), Why: why})
		}
	}
}

// after is where the person goes once the order is saved: to the order,
// or, asked to see its prices, to its change's form, which shows them as
// the API computed them.
func (t orderEntryTyped) after(id uuid.UUID) string {
	if t.op == ui.OpStay {
		return ui.SalesOrderEditPath(id.String()) + "?" + ui.FieldOrderEntryDone + "=" + ui.OrderEntrySaved
	}
	return ui.SalesOrderPath(id.String())
}

// view is the form as the page shows it, with its pick lists; the
// chart's accounts are suggested only to a person who may not read the
// accounts' list.
func (t orderEntryTyped) view(action string, p *person, ch chart, picks ui.OrderEntryPicks) ui.OrderEntryForm {
	f := ui.OrderEntryForm{Action: action, CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.ifMatch, Values: t.v, Errors: t.errs, LinesError: t.linesErr,
		Refusal: t.refusal, FilledFor: t.filledFor, Changed: t.changed, Picks: picks}
	if picks.Accounts.Unread {
		f.Accounts = ch.options()
	}
	for _, l := range t.lines {
		f.Lines = append(f.Lines, ui.OrderEntryLine{No: l.no, ItemNo: l.itemNo, Values: l.v, Errors: l.errs, Refused: l.refused, Focus: l.focus,
			Removed: l.removed})
	}
	return f
}
