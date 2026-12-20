package web

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the order form holds as the person typed it, and its checks
// before the API is called, so a typed value stays on the page: the
// shapes the contract gives (PurchaseOrderCreate, PurchaseOrderItem).
// Whether a code is known, a quantity or a price above zero, a date
// allowed, is the API's to say.

// blankOrderLines is how many empty lines a new order starts with.
const blankOrderLines = 3

// maxItemDescription is PurchaseOrderItem.description's length.
const maxItemDescription = 200

// keptShape is what a line keeps of its item: its over- and
// under-delivery tolerances, percents as the API gave them. The payment
// terms' shape is the suppliers' form's (paymentTerm).
var keptShape = regexp.MustCompile(`^([0-9.]{0,12})\|([0-9.]{0,12})$`)

// orderLine is one line as typed: its number in the form, its fields by
// name, what it keeps of its item, what is wrong with each field, what
// the API refused of it, the ids its codes were looked up to and, checked
// and looked up, the item that is sent.
type orderLine struct {
	no      int
	v       map[string]string
	kept    string
	errs    map[string]i18n.Key
	refused []ui.LineRefusal
	focus   bool
	ids     map[string]uuid.UUID
	item    gen.PurchaseOrderItem
}

// blank reports whether the line holds nothing: it is left out.
func (l orderLine) blank() bool {
	for _, v := range l.v {
		if v != "" {
			return false
		}
	}
	return true
}

// fail records what is wrong with the line's field.
func (l *orderLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// check checks the line's shapes in the person's locale and the order's
// currency, and begins the item that is sent: a description or a
// material, a quantity and a price as decimals, the unit's and the tax
// code's shapes, whole numbers, a date. The unit, the tax code and the
// cost center are taken in capitals, as the API keeps them.
func (l *orderLine) check(loc i18n.Locale, currency string) {
	for _, name := range []string{ui.FieldPOUnit, ui.FieldPOTaxCode, ui.FieldPOCostCenter} {
		l.v[name] = strings.ToUpper(l.v[name])
	}
	it := gen.PurchaseOrderItem{Description: l.v[ui.FieldPODescription], PriceUnit: l.count(ui.FieldPOPriceUnit), ContractItemNo: l.count(ui.FieldPOContractItem)}
	if textError(it.Description, maxItemDescription) != "" {
		l.fail(ui.FieldPODescription, i18n.EntryTextTooLong)
	}
	l.named(l.v[ui.FieldPOMaterial] == "")
	quantity := l.decimal(ui.FieldPOQuantity, loc.Quantity, i18n.POFormQuantityNeeded, i18n.EntryQuantityInvalid)
	price := l.decimal(ui.FieldPOPrice, loc.Amount, i18n.POFormPriceNeeded, i18n.EntryAmountInvalid)
	it.Quantity, it.UnitPrice = gen.Quantity{Value: quantity, Unit: l.v[ui.FieldPOUnit]}, gen.Money{Amount: price, Currency: currency}
	if unit := it.Quantity.Unit; unit != "" && !unitCode.MatchString(unit) {
		l.fail(ui.FieldPOUnit, i18n.EntryUnitInvalid)
	}
	if l.v[ui.FieldPOAccount] == "" {
		l.fail(ui.FieldPOAccount, i18n.EntryAccountNeeded)
	}
	if code := l.v[ui.FieldPOTaxCode]; code != "" {
		if !taxCode.MatchString(code) {
			l.fail(ui.FieldPOTaxCode, i18n.EntryTaxCodeInvalid)
		}
		it.TaxCode = gen.NewOptString(code)
	}
	var wrong i18n.Key
	if it.DeliveryDate, wrong = dateParam(l.v[ui.FieldPODelivery]); wrong != "" {
		l.fail(ui.FieldPODelivery, i18n.ActionDateInvalid)
	}
	if m := keptShape.FindStringSubmatch(l.kept); m != nil {
		it.OverDeliveryPct, it.UnderDeliveryPct = percent(m[1]), percent(m[2])
	}
	l.item = it
}

// named says the description and the unit the line needs: at once on a
// line without a material (needed), and once its material was looked up
// on any line that still has none, a material giving both when they are
// left empty.
func (l *orderLine) named(needed bool) {
	if !needed {
		return
	}
	if l.v[ui.FieldPODescription] == "" {
		l.fail(ui.FieldPODescription, i18n.POFormDescriptionNeeded)
	}
	if l.v[ui.FieldPOUnit] == "" {
		l.fail(ui.FieldPOUnit, i18n.POFormUnitNeeded)
	}
}

// decimal reads the field's decimal as typed in the person's locale: it
// is needed, and one read can take.
func (l *orderLine) decimal(field string, read func(string) (string, bool), needed, invalid i18n.Key) string {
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
func (l *orderLine) count(field string) gen.OptInt32 {
	if l.v[field] == "" {
		return gen.OptInt32{}
	}
	n, err := strconv.ParseInt(l.v[field], 10, 32)
	if err != nil || n < 1 {
		l.fail(field, i18n.POFormNumberInvalid)
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(int32(n))
}

// percent is a tolerance a line kept, unset for none.
func percent(v string) gen.OptDecimal {
	if v == "" {
		return gen.OptDecimal{}
	}
	return gen.NewOptDecimal(gen.Decimal(v))
}

// orderTyped is what the person typed in the order form: its header's
// fields and its lines' defaults by name (v), what the form's button asks
// (op), a change's ETag, a new order's requisition and the company its
// currency and date were filled in for; what is wrong with each field,
// and the API's refusal.
type orderTyped struct {
	v                        map[string]string
	ifMatch, op, requisition string
	filledFor, filledOn      string
	errs                     map[string]ui.FormSaid
	linesErr                 i18n.Key
	lines                    []orderLine
	refusal                  *ui.Refusal
	changed                  bool
	date                     time.Time
	supplier                 uuid.UUID
	purchasingOrg, contract  gen.OptUUID
}

// fail records what is wrong with a header's field.
func (t *orderTyped) fail(field string, k i18n.Key) { t.say(field, ui.FormSaid{Key: k}) }

// say records what the form says of a header's field.
func (t *orderTyped) say(field string, said ui.FormSaid) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = said
}

// readOrderForm reads the posted form: its header and defaults, what it
// asks, and its lines in their order with what each keeps, those ticked
// to be left out dropped and the rest numbered again, at most
// ui.MaxFormLines.
func readOrderForm(r *http.Request) orderTyped {
	f := r.PostForm
	t := orderTyped{v: map[string]string{}, ifMatch: f.Get(ui.FieldIfMatch), op: f.Get(ui.FieldOp), requisition: f.Get(ui.FieldPORequisition),
		filledFor: f.Get(ui.FieldFilledFor), filledOn: f.Get(ui.FieldFilledOn)}
	for _, h := range ui.POFormHeaderFields {
		t.v[h.Name] = strings.TrimSpace(f.Get(h.Name))
	}
	left := map[string]bool{}
	for _, v := range f[ui.FieldLineRemove] {
		left[v] = true
	}
	for i := range min(len(f[ui.FieldPOMaterial]), ui.MaxFormLines) {
		if left[strconv.Itoa(i+1)] {
			continue
		}
		l := orderLine{no: len(t.lines) + 1, v: map[string]string{}, kept: nth(f[ui.FieldPOLineKept], i)}
		for _, fd := range ui.POFormLineFields {
			l.v[fd.Name] = strings.TrimSpace(nth(f[fd.Name], i))
		}
		t.lines = append(t.lines, l)
	}
	for _, fd := range ui.POFormLineFields {
		if fd.Default {
			t.v[ui.FieldPODefault+fd.Name] = strings.TrimSpace(f.Get(ui.FieldPODefault + fd.Name))
		}
	}
	return t
}

// nth is the i-th value, "" when the form sent fewer.
func nth(values []string, i int) string {
	if i < len(values) {
		return values[i]
	}
	return ""
}

// switched reports whether a new order's company is not the one its
// currency and date were filled in for: chosen in the browser without
// htmx, the form was not rendered for it, and sending it would send one
// company's currency and day for another.
func (t orderTyped) switched() bool {
	_, err := uuid.Parse(t.v[ui.FieldCompany])
	return err == nil && t.filledFor != "" && t.filledFor != t.v[ui.FieldCompany]
}

// pad gives the form at least n lines.
func (t *orderTyped) pad(n int) {
	for len(t.lines) < n {
		t.lines = append(t.lines, orderLine{no: len(t.lines) + 1, v: map[string]string{}})
	}
}

// added is the form with a line added, focused, while it takes another.
func (t *orderTyped) added() {
	if len(t.lines) < ui.MaxFormLines {
		t.lines = append(t.lines, orderLine{no: len(t.lines) + 1, v: map[string]string{}, focus: true})
	}
}

// checkHeader checks the header's shapes before the API is called: a
// supplier, an order date, a currency and, when typed, payment terms; the
// currency and the terms are taken in capitals.
func (t *orderTyped) checkHeader() {
	for _, name := range []string{ui.FieldCurrency, ui.FieldPOPaymentTerm} {
		t.v[name] = strings.ToUpper(t.v[name])
	}
	if t.v[ui.FieldSupplier] == "" {
		t.fail(ui.FieldSupplier, i18n.POFormSupplierNeeded)
	}
	var wrong i18n.Key
	if t.date, wrong = requiredDate(t.v[ui.FieldPOOrderDate]); wrong != "" {
		t.fail(ui.FieldPOOrderDate, wrong)
	}
	if !currencyCode.MatchString(t.v[ui.FieldCurrency]) {
		t.fail(ui.FieldCurrency, i18n.ProposeCurrencyInvalid)
	}
	if term := t.v[ui.FieldPOPaymentTerm]; term != "" && !paymentTerm.MatchString(term) {
		t.fail(ui.FieldPOPaymentTerm, i18n.POFormTermInvalid)
	}
}

// checkLines leaves the empty lines out, gives each other line the
// header's defaults for the fields it leaves empty, and checks its
// shapes; an order has at least one line.
func (t *orderTyped) checkLines(loc i18n.Locale) {
	lines := t.lines[:0]
	for _, l := range t.lines {
		if l.blank() {
			continue
		}
		l.no = len(lines) + 1
		for _, fd := range ui.POFormLineFields {
			if fd.Default && l.v[fd.Name] == "" {
				l.v[fd.Name] = t.v[ui.FieldPODefault+fd.Name]
			}
		}
		l.check(loc, t.v[ui.FieldCurrency])
		lines = append(lines, l)
	}
	t.lines = lines
	if len(lines) == 0 {
		t.linesErr = i18n.POFormLinesNeeded
	}
}

// sound reports whether nothing is wrong with the form.
func (t orderTyped) sound() bool {
	for _, l := range t.lines {
		if len(l.errs) > 0 {
			return false
		}
	}
	return len(t.errs) == 0 && t.linesErr == ""
}

// items are the checked lines as the API takes them.
func (t orderTyped) items() []gen.PurchaseOrderItem {
	out := make([]gen.PurchaseOrderItem, 0, len(t.lines))
	for _, l := range t.lines {
		out = append(out, l.item)
	}
	return out
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, a header's on its field and a
// line's (items[i].field) under its line, in the code's words where the
// form has them.
func (t *orderTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.POFormProblems, i18n.POFormRefusedTitle, prob, m)
	why := ui.FormSaid{Key: i18n.POFormProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		for _, h := range ui.POFormHeaderFields {
			if fe.Field == h.API {
				t.say(h.Name, why)
			}
		}
	}
	for i, fields := range refusedFields(prob, "items", len(t.lines)) {
		for _, rf := range fields {
			t.lines[i].refused = append(t.lines[i].refused, ui.LineRefusal{Field: ui.POFormLabel(rf.api), Why: why})
		}
	}
}

// after is where the person goes once the order is saved: to the order,
// or, asked to keep editing, to its form again, which shows the total the
// API computed; either says it is saved.
func (t orderTyped) after(id uuid.UUID) string {
	if t.op == ui.OpStay {
		return ui.PurchaseOrderEditPath(id.String()) + "?done=" + poSaved
	}
	return ui.PurchaseOrderPath(id.String()) + "?done=" + poSaved
}

// view is the form as the page shows it.
func (t orderTyped) view(action string, p *person, ch chart) ui.POForm {
	f := ui.POForm{Action: action, CSRF: p.CSRF, Key: uuid.NewString(), ETag: t.ifMatch, Values: t.v, Errors: t.errs, LinesError: t.linesErr,
		Accounts: ch.options(), Refusal: t.refusal, FilledFor: t.filledFor, FilledOn: t.filledOn, Requisition: t.requisition, Changed: t.changed}
	for _, l := range t.lines {
		f.Lines = append(f.Lines, ui.POFormLine{No: l.no, Values: l.v, Kept: l.kept, Errors: l.errs, Refused: l.refused, Focus: l.focus})
	}
	return f
}

// create is the new order as the API takes it.
func (t orderTyped) create(company uuid.UUID) *gen.PurchaseOrderCreate {
	body := &gen.PurchaseOrderCreate{LegalEntityID: company, SupplierID: t.supplier, Currency: t.v[ui.FieldCurrency], OrderDate: t.date,
		PurchasingOrgID: t.purchasingOrg, ContractID: t.contract, Items: t.items()}
	if term := t.v[ui.FieldPOPaymentTerm]; term != "" {
		body.PaymentTermCode = gen.NewOptString(term)
	}
	if id, err := uuid.Parse(t.requisition); err == nil {
		body.RequisitionID = gen.NewOptUUID(id)
	}
	return body
}

// change is a draft's change as a merge patch: its header as typed (an
// empty purchasing organization or contract cleared, empty payment terms
// left as they are) and its items replaced as a whole.
func (t orderTyped) change() *gen.PurchaseOrderUpdate {
	body := &gen.PurchaseOrderUpdate{SupplierID: gen.NewOptUUID(t.supplier), Currency: gen.NewOptString(t.v[ui.FieldCurrency]),
		OrderDate: gen.NewOptDate(t.date), PurchasingOrgID: orNull(t.purchasingOrg), ContractID: orNull(t.contract), Items: t.items()}
	if term := t.v[ui.FieldPOPaymentTerm]; term != "" {
		body.PaymentTermCode = gen.NewOptString(term)
	}
	return body
}

// orNull is the id in a merge patch, null when there is none.
func orNull(id gen.OptUUID) gen.OptNilUUID {
	if v, ok := id.Get(); ok {
		return gen.NewOptNilUUID(v)
	}
	return gen.OptNilUUID{Set: true, Null: true}
}
