package integration

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// The sales prices' migration (V277; ADR-0067 As built V277): SAP's
// condition records of sales (KAPPL V) by material (A004) and by customer
// and material (A005, A305) become price records of the company their
// sales organization belongs to (TVKO), of the condition type of the same
// code in the configuration (pricing.condition_types), whose kind says
// what the record is: a price per pricing unit of a unit (KONP-KRECH C), a
// discount as a percentage (A, a negative rate) or a fixed amount taken
// off (B, negative) or added (B, positive). The item key is the number the
// material was migrated as (ADR-0067 S1f1), the customer the partner its
// SAP customer was migrated as. Records SAP no longer applies (valid until
// a day before the run's, or flagged for deletion) are left out. What the
// platform cannot hold of a record (a condition type, calculation type,
// scale, unit or currency it cannot map, a release status other than
// released, a material or customer not taken over) holds the record back,
// a warning naming it and every reason; a record the extract does not
// describe whole (no item, a key or row listed twice, a sales
// organization TVKO does not assign, a day that is no date) refuses the
// run. Nothing is guessed: an SAP condition type is never mapped to
// another code.

// Prices takes SAP's condition records over as price records of a
// company, in batches, and reads them back (sales.PriceMigration, wired in
// the composition root: integration does not import sales).
type Prices interface {
	TakeOver(ctx context.Context, legalEntity uuid.UUID, reason string, records []MigratedPrice) ([]TakenOverBatch, error)
	Prices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]MigratedPrice, error)
}

// MigratedPrice is a price record as a run takes it over and reads it
// back: its company, item key, customer (nil: every customer), condition
// type and its kind (config.Condition*; a record read back says price or
// discount_percent, and "" for a fixed amount, whose condition type says
// whether it is taken off or added), and its rate: a price's
// UnitPrice per PriceUnit of Unit, a fixed amount's Amount, both plain
// amounts in Currency, or a discount's Percent; valid from ValidFrom until
// ValidTo, nil for open. Ref names the record in a refusal (KONP/<KNUMH>);
// a record read back has none.
type MigratedPrice struct {
	Ref           string
	LegalEntityID uuid.UUID
	ItemKey       string
	CustomerID    *uuid.UUID
	ConditionType string
	Kind          string
	Unit          string
	PriceUnit     int32
	Currency      string
	UnitPrice     string
	Amount        string
	Percent       string
	ValidFrom     time.Time
	ValidTo       *time.Time
}

// TakenOverBatch is a price batch a take-over recorded, with its records'
// ids in the order given.
type TakenOverBatch struct {
	ID      uuid.UUID
	Records []uuid.UUID
}

// openEnd is SAP's last day of a record valid without end (DATBI).
const openEnd = "99991231"

// sapPrice is a condition record the load takes over, planned from the
// extract (pricesOf): its record number, access table, company code, sales
// area (VKORG/VTWEG), material and customer ("" for every customer), and
// what it says, its rate read into minor units of its currency (a price's
// or a fixed amount's, the latter's sign dropped) or a percentage.
type sapPrice struct {
	knumh, table, company, area, matnr, kunnr string
	kschl, kind, unit, currency, percent      string
	rate                                      money.Minor
	priceUnit                                 int32
	validFrom                                 time.Time
	validTo                                   *time.Time
}

// key is what makes two records compete on the platform: the company, the
// material, the customer, the condition type, the unit and the currency.
func (p sapPrice) key() string {
	return strings.Join([]string{p.company, p.matnr, p.kunnr, p.kschl, p.unit, p.currency}, "/")
}

// pricePlan carries the extract's condition records indexed by record and
// what they may name, and collects the records the load takes over and
// the issues in the order the report shows them.
type pricePlan struct {
	t         target
	sales     map[string]string            // sales organization -> company code (TVKO)
	items     map[string][]sap.KONP        // condition items by record, flagged ones left out
	listed    map[string]bool              // records with any item, flagged or not
	scaled    map[string]bool              // records with scale lines (KONM, KONW)
	materials map[string]bool              // MATNRs the run or an earlier one takes over
	customers map[string]map[string]string // KUNNR -> company code -> why it cannot be priced there, "" when it can
	prices    []sapPrice
	issues    []Issue
}

func (pp *pricePlan) add(sev, table, key, format string, args ...any) {
	pp.issues = append(pp.issues, Issue{Severity: sev, Table: table, Key: key, Message: fmt.Sprintf(format, args...)})
}

// pricesOf are the extract's condition records the load takes over, in
// record order, and the issues they raise, given the materials and
// customers the run plans (materialsOf, customersOf).
func pricesOf(e *sap.Extract, t target, mats []sapMaterial, customers []sapCustomer) ([]sapPrice, []Issue) {
	pp := &pricePlan{t: t, sales: map[string]string{}, items: map[string][]sap.KONP{}, listed: map[string]bool{}, scaled: map[string]bool{}, materials: map[string]bool{},
		customers: map[string]map[string]string{}}
	for _, r := range e.TVKO {
		pp.sales[r.VKORG] = r.BUKRS
	}
	pp.indexItems(e)
	for _, m := range mats {
		pp.materials[m.number] = true
	}
	for matnr := range t.migrated {
		pp.materials[matnr] = true
	}
	for _, c := range customers {
		pp.customers[c.kunnr] = map[string]string{}
		for i, code := range c.codes {
			why := ""
			switch _, sells := c.sales[code]; {
			case c.companies[i].IsPostingBlocked:
				why = "is blocked for posting in company " + code + " (KNB1-SPERR, KNA1-SPERR)"
			case !sells:
				why = "has no sales data in company " + code
			}
			pp.customers[c.kunnr][code] = why
		}
	}
	keys := slices.SortedFunc(slices.Values(sap.ConditionKeys(e)), func(a, b sap.ConditionKey) int {
		return cmp.Or(cmp.Compare(a.KNUMH, b.KNUMH), cmp.Compare(a.Table, b.Table))
	})
	for i, k := range keys {
		if i > 0 && keys[i-1].KNUMH == k.KNUMH {
			pp.add(SevError, k.Table, k.KNUMH, "condition record %s is named by two access table rows", k.KNUMH)
			continue
		}
		pp.record(k)
	}
	pp.competing()
	return pp.prices, pp.issues
}

// indexItems indexes the condition items by record, refusing an item
// listed twice and leaving out those flagged for deletion (LOEVM_KO), and
// marks the records that have scale lines.
func (pp *pricePlan) indexItems(e *sap.Extract) {
	rows := slices.SortedFunc(slices.Values(e.KONP), func(a, b sap.KONP) int {
		return cmp.Or(cmp.Compare(a.KNUMH, b.KNUMH), cmp.Compare(a.KOPOS, b.KOPOS))
	})
	for i, r := range rows {
		pp.listed[r.KNUMH] = true
		switch {
		case i > 0 && rows[i-1].KNUMH == r.KNUMH && rows[i-1].KOPOS == r.KOPOS:
			pp.add(SevError, "KONP", r.KNUMH+"/"+r.KOPOS, "the condition item is listed twice")
		case r.LOEVM_KO != sap.Yes:
			pp.items[r.KNUMH] = append(pp.items[r.KNUMH], r)
		}
	}
	for _, r := range e.KONM {
		pp.scaled[r.KNUMH] = true
	}
	for _, r := range e.KONW {
		pp.scaled[r.KNUMH] = true
	}
}

// record plans one condition record: refused when the extract does not
// describe it whole, left out when SAP no longer applies it, held back
// with its reasons when the platform cannot hold it, else taken over.
func (pp *pricePlan) record(k sap.ConditionKey) {
	company, ok := pp.sales[k.VKORG]
	if !ok {
		pp.add(SevError, k.Table, k.KNUMH, "sales organization %s is not assigned to a company code of the scope (TVKO)", k.VKORG)
		return
	}
	from, errFrom := sapDate(k.DATAB)
	to, errTo := sapDate(k.DATBI)
	if errFrom != nil || errTo != nil || to.Before(from) {
		pp.add(SevError, k.Table, k.KNUMH, "the validity %s to %s (DATAB, DATBI) is not two dates, the first not after the last", k.DATAB, k.DATBI)
		return
	}
	items := pp.items[k.KNUMH]
	switch {
	case !pp.listed[k.KNUMH]:
		pp.add(SevError, k.Table, k.KNUMH, "condition record %s has no item (KONP)", k.KNUMH)
		return
	case len(items) == 0 || to.Before(pp.t.days[company]):
		return // flagged for deletion, or no longer valid on the run's day: SAP no longer applies it
	}
	p := sapPrice{knumh: k.KNUMH, table: k.Table, company: company, area: k.VKORG + "/" + k.VTWEG, matnr: k.MATNR, kunnr: k.KUNNR, kschl: k.KSCHL,
		validFrom: from}
	if k.DATBI != openEnd {
		p.validTo = &to
	}
	reasons := pp.keyReasons(k, company, len(items))
	if len(items) == 1 {
		reasons = append(reasons, pp.rate(&p, items[0])...)
	}
	if len(reasons) > 0 {
		pp.add(SevWarning, k.Table, k.KNUMH, "the %s record of %s is held back: %s", k.KSCHL, pp.what(k), strings.Join(reasons, "; "))
		return
	}
	pp.prices = append(pp.prices, p)
}

// what names a record's key in a message: its material, its customer
// and its sales area.
func (pp *pricePlan) what(k sap.ConditionKey) string {
	out := "material " + sap.Alpha(k.MATNR)
	if k.KUNNR != "" {
		out += " for customer " + sap.Alpha(k.KUNNR)
	}
	return out + " in sales area " + k.VKORG + "/" + k.VTWEG
}

// keyReasons are why the platform cannot hold a record by its key: not a
// sales condition, not released (A305-KFRST), not one item, scaled, a
// condition type the configuration lacks or whose records a document is
// given (a header type), a material not taken over, or a customer not
// taken over or without sales data in the company.
func (pp *pricePlan) keyReasons(k sap.ConditionKey, company string, items int) []string {
	var reasons []string
	why := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	if k.KAPPL != sap.ApplicationSales {
		why("application %q is not sales (V)", k.KAPPL)
	}
	if k.KFRST != "" {
		why("its release status %q (A305-KFRST) is not released", k.KFRST)
	}
	if items > 1 {
		why("it has %d condition items (KONP); a price record has one rate", items)
	}
	if pp.scaled[k.KNUMH] {
		why("it has a scale (KONM, KONW), which is not taken over: record its levels on the platform")
	}
	switch t, ok := pp.t.pricing.ConditionType(k.KSCHL); {
	case !ok:
		why("condition type %s is not one of the configuration's (pricing.condition_types)", k.KSCHL)
	case t.Header:
		why("condition type %s is a header condition type, whose rate a document is given", k.KSCHL)
	}
	if !pp.materials[k.MATNR] {
		why("material %s is not taken over", sap.Alpha(k.MATNR))
	}
	if k.KUNNR != "" {
		if why := pp.customerReason(k.KUNNR, company); why != "" {
			reasons = append(reasons, "customer "+sap.Alpha(k.KUNNR)+" "+why)
		}
	}
	return reasons
}

// customerReason is why a record cannot name the customer in the
// company, "" when it can: the customer is taken over by this run's plan
// into the company, with sales data there and not blocked for posting. A
// customer an earlier run took over is planned again while the extract
// carries it (customersOf), so one the plan lacks is held back, never
// priced on the strength of an earlier run alone.
func (pp *pricePlan) customerReason(kunnr, company string) string {
	codes, planned := pp.customers[kunnr]
	if !planned {
		return "is not taken over"
	}
	why, ok := codes[company]
	if !ok {
		return "is not taken over into company " + company
	}
	return why
}

// rate reads a record's item by the kind of its condition type, giving
// the reasons it cannot: a price is an amount above zero per quantity
// (KRECH C) in a currency per a whole pricing unit (KPEIN, 1 when blank)
// of a unit the platform has (KMEIN); a discount a negative percentage
// (KRECH A) of less than 100 percent; a fixed amount an amount (KRECH B)
// below zero for a discount, above for a surcharge. Amounts are read in
// the extract's form (target.amount). A condition type the configuration lacks has no
// kind, and its reason is keyReasons'.
func (pp *pricePlan) rate(p *sapPrice, item sap.KONP) []string {
	t, ok := pp.t.pricing.ConditionType(p.kschl)
	if !ok || t.Header {
		return nil
	}
	p.kind = t.Kind
	want := map[string]string{config.ConditionPrice: sap.CalcQuantity, config.ConditionDiscountPercent: sap.CalcPercentage,
		config.ConditionDiscountAmount: sap.CalcFixed, config.ConditionSurchargeAmount: sap.CalcFixed}[t.Kind]
	if item.KRECH != want {
		return []string{fmt.Sprintf("its calculation type %q (KONP-KRECH) is not %s, which a condition of kind %s is", item.KRECH, want, t.Kind)}
	}
	switch t.Kind {
	case config.ConditionPrice:
		return pp.priceRate(p, item)
	case config.ConditionDiscountPercent:
		return pp.percentRate(p, item)
	}
	return pp.fixedRate(p, item, t.Kind == config.ConditionSurchargeAmount)
}

// priceRate reads a price: its amount, pricing unit and unit.
func (pp *pricePlan) priceRate(p *sapPrice, item sap.KONP) []string {
	var reasons []string
	amount, err := pp.t.amount(item.KBETR, item.KONWA)
	if err != nil || amount <= 0 {
		reasons = append(reasons, fmt.Sprintf("its rate %q %s (KONP-KBETR, KONWA) is not an amount above zero in a known currency", item.KBETR, item.KONWA))
	}
	unit, err := strconv.ParseInt(cmp.Or(strings.TrimSpace(item.KPEIN), "1"), 10, 32)
	if err != nil || unit < 1 {
		reasons = append(reasons, fmt.Sprintf("its pricing unit %q (KONP-KPEIN) is not a whole number of at least 1", item.KPEIN))
	}
	if u, ok := pp.t.units[item.KMEIN]; !ok || u.Retired {
		reasons = append(reasons, fmt.Sprintf("its unit %q (KONP-KMEIN) is no unit of measure the company may name", item.KMEIN))
	}
	p.rate, p.currency, p.unit, p.priceUnit = amount, item.KONWA, item.KMEIN, int32(unit) // #nosec G115 -- ParseInt held it to 32 bits
	return reasons
}

// thousand is the tenths of a percent SAP keeps a percentage rate in, a
// thousand of which are one hundred percent.
var thousand = big.NewRat(1000, 1)

// percentRate reads a discount as SAP's tables keep it, the extract's
// internal form: a negative rate in tenths of a percent (KBETR -50.00 is
// 5 percent; SAP knowledge base article 2131049) of at most two decimals,
// as KBETR has, less than one hundred percent. An extract in external
// form shows a percentage as SAP displays it, which is not confirmed
// (ADR-0067 As built V277, for the SAP specialist): its percentages are
// held back rather than read one way or the other.
func (pp *pricePlan) percentRate(p *sapPrice, item sap.KONP) []string {
	if !pp.t.internal {
		return []string{"the extract's amounts are in external form, in which a percentage is not read (KONP-KBETR): record the discount on the platform"}
	}
	r := money.ParseRat(strings.TrimSpace(item.KBETR))
	if r == nil || r.Sign() >= 0 || !money.HasDecimals(r, 2) || new(big.Rat).Neg(r).Cmp(thousand) >= 0 {
		return []string{fmt.Sprintf("its rate %q (KONP-KBETR) is not a discount, a negative percentage of less than 100 percent kept in tenths", item.KBETR)}
	}
	p.percent = money.PlainQuantity(new(big.Rat).Quo(new(big.Rat).Neg(r), big.NewRat(10, 1)))
	return nil
}

// fixedRate reads a fixed amount: an amount in a known currency, below
// zero for a discount and above for a surcharge, kept without its sign.
func (pp *pricePlan) fixedRate(p *sapPrice, item sap.KONP, surcharge bool) []string {
	amount, err := pp.t.amount(item.KBETR, item.KONWA)
	if err != nil || amount == 0 || (amount > 0) != surcharge {
		sign := map[bool]string{true: "above", false: "below"}[surcharge]
		return []string{fmt.Sprintf("its rate %q %s (KONP-KBETR, KONWA) is not an amount %s zero in a known currency", item.KBETR, item.KONWA, sign)}
	}
	p.rate, p.currency = max(amount, -amount), item.KONWA
	return nil
}

// competing holds back records the platform would hold as one: records of
// one key (sapPrice.key) from more than one sales area of the company,
// since a platform price is the company's, not a sales area's, or valid
// from the same day. Each is a warning naming the others.
func (pp *pricePlan) competing() {
	byKey := map[string][]sapPrice{}
	for _, p := range pp.prices {
		byKey[p.key()] = append(byKey[p.key()], p)
	}
	held := map[string]string{}
	for _, group := range byKey {
		areas, days := map[string]bool{}, map[time.Time]int{}
		for _, p := range group {
			areas[p.area], days[p.validFrom] = true, days[p.validFrom]+1
		}
		for _, p := range group {
			if len(areas) > 1 || days[p.validFrom] > 1 {
				held[p.knumh] = otherRecords(group, p.knumh)
			}
		}
	}
	kept := pp.prices[:0]
	for _, p := range pp.prices {
		if others, ok := held[p.knumh]; ok {
			pp.add(SevWarning, p.table, p.knumh, "the %s record of material %s is held back: condition records %s price it too for company %s, "+
				"from other sales areas or the same day, and the platform holds one price of a company", p.kschl, sap.Alpha(p.matnr), others, p.company)
			continue
		}
		kept = append(kept, p)
	}
	pp.prices = kept
}

// otherRecords are the record numbers of a group but one, in order.
func otherRecords(group []sapPrice, but string) string {
	var out []string
	for _, p := range group {
		if p.knumh != but {
			out = append(out, p.knumh)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}
