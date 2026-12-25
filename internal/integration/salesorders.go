package integration

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// The open sales orders' migration (V258; ADR-0067 As built V258; product
// owner 2026-12-21): SAP's sales orders (VBAK-VBTYP C) of the scope's
// sales organizations with an open item become confirmed orders of the
// company the sales organization belongs to (TVKO), for the customer's
// migrated partner, each keeping its SAP number. Only what is open is
// taken over: an item rejected (ABGRU) or completely processed (VBUP-GBSTA
// C) is not, and an item's open quantity is what it ordered (KWMENG) less
// what its deliveries delivered (LIPS-LFIMG). Its price is the one SAP
// agreed, its net price per pricing unit (NETPR, KPEIN), no pricing
// applied again; its tax code its active tax condition's (KONV, class D);
// its revenue account the one the run's scope names for the company, SAP
// naming none on an order. What the platform cannot hold of an order
// holds the whole order back, a warning naming every reason, never a
// guess: a delivery not yet goods-issued or billed in full, which the
// cutover would lose; an item billed by order; a bill of material's
// sub-item; a price per another unit than the sales unit; a material,
// customer, plant, currency, unit, payment term or tax code the platform
// lacks; items delivering from several plants. A document the extract
// does not describe whole (listed twice, a sales organization TVKO does
// not assign, a day that is no date) refuses the run.

// SalesOrders takes SAP's open sales orders over as confirmed sales
// orders (sales.OrderMigration, wired in the composition root:
// integration does not import sales), and reads the orders runs took
// over back, by id, for the reconciliation: each as MigratedOrder holds
// it, its items those not removed, PlantID uuid.Nil for none and
// MaterialID for an item without a material, the unit price a plain
// amount of the order's currency. An id of no order is left out.
type SalesOrders interface {
	TakeOver(ctx context.Context, order MigratedOrder) (uuid.UUID, error)
	Orders(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]MigratedOrder, error)
}

// MigratedOrder is an open order as a run takes it over: its company,
// customer and currency, its payment term (nil: the customer's), its
// requested delivery date (nil: none), the plant it delivers from, its
// SAP number and its open items.
type MigratedOrder struct {
	LegalEntityID   uuid.UUID
	CustomerID      uuid.UUID
	Currency        string
	PaymentTermCode *string
	DeliveryDate    *time.Time
	PlantID         uuid.UUID
	SourceNumber    string
	Items           []MigratedOrderItem
}

// MigratedOrderItem is an open item: its material by id and number, its
// text, its open quantity in its unit, SAP's unit price per its price
// unit as a plain amount of the order's currency, its revenue account
// and its output tax code.
type MigratedOrderItem struct {
	MaterialID  uuid.UUID
	ItemKey     string
	Description string
	Quantity    string
	Unit        string
	UnitPrice   string
	PriceUnit   int32
	AccountID   uuid.UUID
	TaxCode     string
}

// sapOrder is an open order the load takes over, planned from the
// extract (ordersOf): its number, company code, customer, currency,
// payment term ("" for the customer's), requested delivery date (nil for
// none), plant and open items in item order.
type sapOrder struct {
	vbeln, company, kunnr, currency, zterm, werks string
	delivery                                      *time.Time
	items                                         []sapOrderItem
}

// sapOrderItem is an open item: its item number, material and text, its
// open quantity and unit, its price in minor units per pricing unit and
// its tax code.
type sapOrderItem struct {
	posnr, matnr, text, open, unit, tax string
	price                               money.Minor
	priceUnit                           int32
}

// orderPlan carries the extract's sales documents indexed by document
// and item, and collects the orders the load takes over and the issues in
// the order the report shows them.
type orderPlan struct {
	t         target
	sales     map[string]string            // sales organization -> company code (TVKO)
	items     map[string][]sap.VBAP        // items by document, in item order
	status    map[string]sap.VBUP          // VBELN/POSNR -> statuses, of orders' and deliveries' items
	delivered map[string][]sap.LIPS        // order item (VGBEL/VGPOS) -> its delivery items
	terms     map[string]string            // document -> its header's payment terms (VBKD)
	blocked   map[string][]string          // VBELN/POSNR -> its schedule lines' delivery blocks (VBEP-LIFSP)
	pricing   map[string][]sap.KONV        // KNUMV/KPOSN -> pricing elements
	materials map[string]bool              // MATNRs the run or an earlier one takes over
	plants    map[string]string            // WERKS -> company code, of the plants the run takes over
	customers map[string]map[string]string // KUNNR -> company code -> why it cannot be sold to there, "" when it can
	orders    []sapOrder
	issues    []Issue
}

func (op *orderPlan) add(sev, table, key, format string, args ...any) {
	op.issues = append(op.issues, Issue{Severity: sev, Table: table, Key: key, Message: fmt.Sprintf(format, args...)})
}

// ordersOf are the extract's open sales orders the load takes over, by
// SAP number, and the issues they raise, given the plants, materials and
// customers the run plans.
func ordersOf(e *sap.Extract, t target, plants []sapPlant, mats []sapMaterial, customers []sapCustomer) ([]sapOrder, []Issue) {
	op := &orderPlan{t: t, sales: map[string]string{}, items: map[string][]sap.VBAP{}, status: map[string]sap.VBUP{}, delivered: map[string][]sap.LIPS{},
		terms: map[string]string{}, blocked: map[string][]string{}, pricing: map[string][]sap.KONV{}, materials: map[string]bool{}, plants: map[string]string{},
		customers: sellable(customers)}
	for _, r := range e.TVKO {
		op.sales[r.VKORG] = r.BUKRS
	}
	for _, p := range plants {
		op.plants[p.werks] = p.company
	}
	for _, m := range mats {
		op.materials[m.number] = true
	}
	for matnr := range t.migrated {
		op.materials[matnr] = true
	}
	op.index(e)
	heads := slices.SortedFunc(slices.Values(e.VBAK), func(a, b sap.VBAK) int { return cmp.Compare(a.VBELN, b.VBELN) })
	for i, h := range heads {
		if i > 0 && heads[i-1].VBELN == h.VBELN {
			op.add(SevError, "VBAK", h.VBELN, "the sales document is listed twice")
			continue
		}
		if h.VBTYP == sap.CategoryOrder {
			op.order(h)
		}
	}
	return op.orders, op.issues
}

// sellable is why each customer the run plans cannot be sold to in each
// company code it is taken over into, "" when it can: blocked for
// posting, or without sales data there.
func sellable(customers []sapCustomer) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, c := range customers {
		out[c.kunnr] = map[string]string{}
		for i, code := range c.codes {
			why := ""
			switch _, sells := c.sales[code]; {
			case c.companies[i].IsPostingBlocked:
				why = "is blocked for posting in company " + code + " (KNB1-SPERR, KNA1-SPERR)"
			case !sells:
				why = "has no sales data in company " + code
			}
			out[c.kunnr][code] = why
		}
	}
	return out
}

// customerReason is why a document cannot name the customer in the
// company, "" when it can: the customer is taken over by this run's plan
// into the company, with sales data there and not blocked for posting. A
// customer an earlier run took over is planned again while the extract
// carries it (customersOf), so one the plan lacks is held back.
func customerReason(customers map[string]map[string]string, kunnr, company string) string {
	codes, planned := customers[kunnr]
	if !planned {
		return "is not taken over"
	}
	why, ok := codes[company]
	if !ok {
		return "is not taken over into company " + company
	}
	return why
}

// index indexes the documents' items, refusing an item listed twice, and
// their statuses, deliveries, payment terms, schedule lines' delivery
// blocks and pricing elements.
func (op *orderPlan) index(e *sap.Extract) {
	rows := slices.SortedFunc(slices.Values(e.VBAP), func(a, b sap.VBAP) int {
		return cmp.Or(cmp.Compare(a.VBELN, b.VBELN), cmp.Compare(a.POSNR, b.POSNR))
	})
	for i, r := range rows {
		if i > 0 && rows[i-1].VBELN == r.VBELN && rows[i-1].POSNR == r.POSNR {
			op.add(SevError, "VBAP", r.VBELN+"/"+r.POSNR, "the sales document item is listed twice")
			continue
		}
		op.items[r.VBELN] = append(op.items[r.VBELN], r)
	}
	for _, r := range e.VBUP {
		op.status[r.VBELN+"/"+r.POSNR] = r
	}
	for _, r := range e.LIPS {
		op.delivered[r.VGBEL+"/"+r.VGPOS] = append(op.delivered[r.VGBEL+"/"+r.VGPOS], r)
	}
	for _, r := range e.VBKD {
		if r.POSNR == sap.HeaderItem {
			op.terms[r.VBELN] = r.ZTERM
		}
	}
	for _, r := range e.VBEP {
		if v := strings.TrimSpace(r.LIFSP); v != "" && !slices.Contains(op.blocked[r.VBELN+"/"+r.POSNR], v) {
			op.blocked[r.VBELN+"/"+r.POSNR] = append(op.blocked[r.VBELN+"/"+r.POSNR], v)
		}
	}
	for _, r := range e.KONV {
		op.pricing[r.KNUMV+"/"+r.KPOSN] = append(op.pricing[r.KNUMV+"/"+r.KPOSN], r)
	}
}

// order plans one sales order: left out when nothing of it is open, refused
// when the extract does not describe an open one whole, held back with its
// reasons when the platform cannot hold it, else taken over. Only an open
// order's dates are read: SAP's closed orders are history the run leaves
// alone, whatever their dates.
func (op *orderPlan) order(h sap.VBAK) {
	company, ok := op.sales[h.VKORG]
	if !ok {
		op.add(SevError, "VBAK", h.VBELN, "sales organization %s is not assigned to a company code of the scope (TVKO)", h.VKORG)
		return
	}
	o := sapOrder{vbeln: h.VBELN, company: company, kunnr: h.KUNNR, currency: h.WAERK, zterm: op.terms[h.VBELN]}
	var reasons []string
	plants := map[string]bool{}
	for _, r := range op.items[h.VBELN] {
		it, why, open := op.item(h, company, r)
		if !open {
			continue
		}
		reasons = append(reasons, why...)
		plants[r.WERKS] = true
		o.werks, o.items = r.WERKS, append(o.items, it)
	}
	if len(o.items) == 0 {
		return // nothing of it open: SAP has done with it
	}
	past, ok := op.dates(h, &o)
	if !ok {
		return
	}
	if len(plants) > 1 {
		reasons = append(reasons, "its open items deliver from plants "+strings.Join(slices.Sorted(maps.Keys(plants)), ", ")+
			"; an order of the platform delivers from one")
	}
	reasons = append(reasons, op.headReasons(h, company)...)
	if len(reasons) > 0 {
		op.add(SevWarning, "VBAK", h.VBELN, "sales order %s of customer %s is held back: %s", sap.Alpha(h.VBELN), sap.Alpha(h.KUNNR), strings.Join(reasons, "; "))
		return
	}
	if past != nil {
		op.add(SevWarning, "VBAK", h.VBELN, "sales order %s's requested delivery date %s (VDATU) is before the cutover day: it is taken over without one",
			sap.Alpha(h.VBELN), past.Format(time.DateOnly))
	}
	op.orders = append(op.orders, o)
}

// dates reads an open order's date, refusing the run when it is no date,
// and its requested delivery date (VDATU; blank or SAP's initial 00000000
// for none). One before the run's day in the company is not kept, since an
// order of the platform is asked for no earlier than its own date: past
// is that day, for the warning of an order taken over.
func (op *orderPlan) dates(h sap.VBAK, o *sapOrder) (past *time.Time, ok bool) {
	if _, err := sapDate(h.AUDAT); err != nil {
		op.add(SevError, "VBAK", h.VBELN, "the document date %q (AUDAT) is not a date", h.AUDAT)
		return nil, false
	}
	if h.VDATU == "" || h.VDATU == sap.NoDate {
		return nil, true
	}
	day, err := sapDate(h.VDATU)
	if err != nil {
		op.add(SevError, "VBAK", h.VBELN, "the requested delivery date %q (VDATU) is not a date", h.VDATU)
		return nil, false
	}
	if day.Before(op.t.days[o.company]) {
		return &day, true
	}
	o.delivery = &day
	return nil, true
}

// headReasons are why the platform cannot hold the order by its header:
// SAP's delivery or billing block on it, which a confirmed order of the
// platform would not keep, its customer, currency, payment terms or the
// company's revenue account.
func (op *orderPlan) headReasons(h sap.VBAK, company string) []string {
	var reasons []string
	if why := customerReason(op.customers, h.KUNNR, company); why != "" {
		reasons = append(reasons, "customer "+sap.Alpha(h.KUNNR)+" "+why)
	}
	if _, ok := op.t.exponents[h.WAERK]; !ok {
		reasons = append(reasons, fmt.Sprintf("its currency %q (WAERK) is not known", h.WAERK))
	}
	for _, b := range []struct{ field, value, what string }{{"LIFSK", h.LIFSK, "delivery"}, {"FAKSK", h.FAKSK, "billing"}} {
		if v := strings.TrimSpace(b.value); v != "" {
			reasons = append(reasons, fmt.Sprintf("SAP blocks it for %s (VBAK-%s %q): release or reject it in SAP before the cutover", b.what, b.field, v))
		}
	}
	if zterm := op.terms[h.VBELN]; zterm != "" && !op.t.terms[zterm] {
		reasons = append(reasons, fmt.Sprintf("its payment terms %s (VBKD-ZTERM) are not configured", zterm))
	}
	account, named := op.t.revenue[company]
	if !named {
		return append(reasons, "the run's scope names no revenue account of company "+company+" (scope.revenue_accounts)")
	}
	if !revenueAccount(op.t.charts[company], account) {
		reasons = append(reasons, "the revenue account the run's scope names for company "+company+" is not a revenue account of its chart")
	}
	return reasons
}

// revenueAccount says whether the account is a revenue account of the
// chart.
func revenueAccount(chart map[string]ledger.ChartAccount, id uuid.UUID) bool {
	for _, a := range chart {
		if a.ID == id {
			return a.Type == string(config.Revenue)
		}
	}
	return false
}

// item plans an item: open says whether anything of it is open, why the
// reasons the platform cannot hold it.
func (op *orderPlan) item(h sap.VBAK, company string, r sap.VBAP) (sapOrderItem, []string, bool) {
	if r.ABGRU != "" || op.status[r.VBELN+"/"+r.POSNR].GBSTA == sap.StatusComplete {
		return sapOrderItem{}, nil, false
	}
	at := "item " + strings.TrimLeft(r.POSNR, "0") + " "
	ordered := money.ParseRat(r.KWMENG)
	if ordered == nil || ordered.Sign() <= 0 {
		return sapOrderItem{}, []string{at + fmt.Sprintf("orders %q (KWMENG), which is not a quantity above zero", r.KWMENG)}, true
	}
	delivered, why := op.deliveredOf(r)
	open := new(big.Rat).Sub(ordered, delivered)
	if open.Sign() <= 0 && len(why) == 0 {
		return sapOrderItem{}, nil, false
	}
	it := sapOrderItem{posnr: r.POSNR, matnr: r.MATNR, text: r.ARKTX, open: money.PlainQuantity(open), unit: r.VRKME}
	why = append(why, op.itemReasons(company, r)...)
	why = append(why, op.itemPrice(h, r, &it)...)
	why = append(why, op.itemTax(h, company, r, &it)...)
	for i := range why {
		why[i] = at + why[i]
	}
	return it, why, true
}

// deliveredOf is what the item's deliveries delivered, in its sales unit,
// and why the cutover cannot take its rest: a delivery in another unit,
// or not goods-issued or billed in full (VBUP-WBSTA, FKSTA), which the
// cutover would lose.
func (op *orderPlan) deliveredOf(r sap.VBAP) (*big.Rat, []string) {
	sum, why := new(big.Rat), []string(nil)
	for _, d := range op.delivered[r.VBELN+"/"+r.POSNR] {
		q := money.ParseRat(d.LFIMG)
		at := "delivery " + sap.Alpha(d.VBELN) + " item " + strings.TrimLeft(d.POSNR, "0")
		switch s := op.status[d.VBELN+"/"+d.POSNR]; {
		case q == nil || d.VRKME != r.VRKME:
			why = append(why, fmt.Sprintf("%s delivers %q %s (LIPS-LFIMG, VRKME), not a quantity in the sales unit %s", at, d.LFIMG, d.VRKME, r.VRKME))
			continue
		case s.WBSTA != sap.StatusComplete:
			why = append(why, at+" is not goods-issued in full (VBUP-WBSTA): post its goods issue in SAP before the cutover")
		case s.FKSTA != sap.StatusComplete:
			why = append(why, at+" is not billed in full (VBUP-FKSTA): bill it in SAP before the cutover")
		}
		sum.Add(sum, q)
	}
	return sum, why
}

// itemReasons are why the platform cannot hold an item by what it is:
// blocked for billing or its schedule lines for delivery, billed by order, a bill of material's sub-item, a material or a plant
// of the company not taken over, or a unit the company may not name.
func (op *orderPlan) itemReasons(company string, r sap.VBAP) []string {
	var why []string
	if s := op.status[r.VBELN+"/"+r.POSNR].FKSAA; s == sap.StatusPartly || s == sap.StatusComplete {
		why = append(why, fmt.Sprintf("is billed by order (VBUP-FKSAA %s), which the take-over does not read", s))
	}
	if v := strings.TrimSpace(r.FAKSP); v != "" {
		why = append(why, fmt.Sprintf("SAP blocks it for billing (VBAP-FAKSP %q): release or reject it in SAP before the cutover", v))
	}
	if b := op.blocked[r.VBELN+"/"+r.POSNR]; len(b) > 0 {
		why = append(why, fmt.Sprintf("SAP blocks its schedule lines for delivery (VBEP-LIFSP %s): release or reject it in SAP before the cutover",
			strings.Join(slices.Sorted(slices.Values(b)), ", ")))
	}
	if r.UEPOS != "" {
		why = append(why, "is a sub-item of item "+strings.TrimLeft(r.UEPOS, "0")+" (UEPOS), which the platform does not hold")
	}
	if !op.materials[r.MATNR] {
		why = append(why, "material "+sap.Alpha(r.MATNR)+" is not taken over")
	}
	if u, ok := op.t.units[r.VRKME]; !ok || u.Retired {
		why = append(why, fmt.Sprintf("its sales unit %q (VRKME) is no unit of measure the company may name", r.VRKME))
	}
	if op.plants[r.WERKS] != company {
		why = append(why, "plant "+r.WERKS+" is not taken over into company "+company)
	}
	return why
}

// itemPrice reads SAP's agreed price: a net price above zero in the
// order's currency per a whole pricing unit (KPEIN, 1 when blank) of the
// sales unit (KMEIN, the sales unit when blank).
func (op *orderPlan) itemPrice(h sap.VBAK, r sap.VBAP, it *sapOrderItem) []string {
	var why []string
	price, err := op.t.amount(r.NETPR, h.WAERK)
	if err != nil || price <= 0 {
		why = append(why, fmt.Sprintf("its net price %q %s (NETPR) is not an amount above zero in a known currency", r.NETPR, h.WAERK))
	}
	unit, err := strconv.ParseInt(cmp.Or(strings.TrimSpace(r.KPEIN), "1"), 10, 32)
	if err != nil || unit < 1 {
		why = append(why, fmt.Sprintf("its pricing unit %q (KPEIN) is not a whole number of at least 1", r.KPEIN))
	}
	if r.KMEIN != "" && r.KMEIN != r.VRKME {
		why = append(why, fmt.Sprintf("its price is per %s (KMEIN), not per its sales unit %s, and is not converted", r.KMEIN, r.VRKME))
	}
	it.price, it.priceUnit = price, int32(unit) // #nosec G115 -- ParseInt held it to 32 bits
	return why
}

// itemTax reads the item's tax code: the one code of its active tax
// conditions (KONV-KOAID D, KINAK blank), an output tax code of the
// company's configuration.
func (op *orderPlan) itemTax(h sap.VBAK, company string, r sap.VBAP, it *sapOrderItem) []string {
	codes := map[string]bool{}
	for _, k := range op.pricing[h.KNUMV+"/"+r.POSNR] {
		if k.KOAID == sap.ConditionClassTax && k.KINAK == "" && k.MWSK1 != "" {
			codes[k.MWSK1] = true
		}
	}
	switch len(codes) {
	case 0:
		return []string{"has no active tax condition with a tax code (KONV-KOAID D, MWSK1)"}
	case 1:
	default:
		return []string{"has tax conditions of several tax codes " + strings.Join(slices.Sorted(maps.Keys(codes)), ", ") + " (KONV-MWSK1)"}
	}
	for code := range codes {
		it.tax = code
	}
	if c, ok := op.t.taxes[company][it.tax]; !ok || c.Direction != config.TaxOutput {
		return []string{"its tax code " + it.tax + " (KONV-MWSK1) is not an output tax code of company " + company}
	}
	return nil
}
