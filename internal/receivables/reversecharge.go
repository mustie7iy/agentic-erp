package receivables

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/gtin"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// registeredRecipient refuses a document with an item under a
// reverse-charge supply code (codes, as calculate read them) to a customer
// without a UAE TRN: the reverse charge applies only between registrants,
// a supply to anyone else bears the supplier's tax (Decree-Law No. 8 of
// 2017 Art. 48(3)-(4); ADR-0049 As built A004), and the TRN is the one
// identifier the e-invoice names as the buyer's (IBT-048), so a customer
// holding only another scheme is refused. 422
// receivables.reverse_charge_recipient_unregistered.
func registeredRecipient(v Invoice, customer partner.Customer, codes map[string]ledger.TaxCode) error {
	if slices.Contains(customer.TaxSchemes, partner.UAETaxRegistration) {
		return nil
	}
	for _, it := range v.Items {
		if it.TaxCode != nil && codes[*it.TaxCode].ReverseChargeSupply() {
			what := fmt.Sprintf("Item %d's tax code %s is a supply under the reverse charge, which the recipient accounts for only when registered", it.ItemNo, *it.TaxCode)
			why := fmt.Sprintf("customer %s holds no UAE tax registration number (%s)", customer.Number, partner.UAETaxRegistration)
			return problem.Unprocessable("receivables.reverse_charge_recipient_unregistered", what+": "+why+".")
		}
	}
	return nil
}

// reverseChargeGoods holds item i's goods type and GTIN to its tax code
// (the zero code for none): the e-invoice of a reverse-charge supply
// states both (BTAE-09, IBT-157; ADR-0061 As built A004), so its item
// names one of config.GoodsTypes and a GTIN with a valid check digit,
// and an item of any other code names neither. Each refusal names the
// item's field.
func reverseChargeGoods(i int, it Item, code ledger.TaxCode) error {
	field := func(name string) string { return fmt.Sprintf("items[%d].%s", i, name) }
	if !code.ReverseChargeSupply() {
		switch {
		case it.GoodsType != nil:
			return notReverseCharge(field("goods_type"), code.Code)
		case it.GTIN != nil:
			return notReverseCharge(field("gtin"), code.Code)
		}
		return nil
	}
	if types := config.GoodsTypes(); it.GoodsType == nil || !slices.Contains(types, *it.GoodsType) {
		return problem.Invalid("receivables.reverse_charge_goods_type", field("goods_type"), fmt.Sprintf(
			"Tax code %s is a supply under the reverse charge: the item names the type of goods supplied, one of %s (BTAE-09).",
			code.Code, strings.Join(types, ", ")))
	}
	if it.GTIN == nil || !gtin.Valid(*it.GTIN) {
		return problem.Invalid("receivables.reverse_charge_gtin", field("gtin"), fmt.Sprintf(
			"Tax code %s is a supply under the reverse charge: the item names its GTIN of 8, 12, 13 or 14 digits with a valid check digit (IBT-157).",
			code.Code))
	}
	return nil
}

func notReverseCharge(field, code string) error {
	why := "The item has no tax code"
	if code != "" {
		why = "Tax code " + code + " is no supply under the reverse charge"
	}
	return problem.Invalid("receivables.not_reverse_charge", field, why+": only a reverse-charge supply names its type of goods and GTIN.")
}
