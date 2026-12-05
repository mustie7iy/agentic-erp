package receivables

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/gtin"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// registeredRecipient refuses to post a document with an item under a
// reverse-charge supply code (ledger.TaxCode.ReverseChargeSupply) to a
// customer that holds no tax identifier of the company's country (a
// scheme named after it, AE_..., as payables' documentary check reads a
// supplier's): the reverse charge applies only between registrants, and
// a supply to anyone else bears the supplier's tax (UAE Federal
// Decree-Law No. 8 of 2017 Art. 48(3)-(4); Cabinet Decisions No. 91 of
// 2023, No. 127 of 2024 and No. 153 of 2025, Art. 2; ADR-0049 As built
// A004). 422 receivables.reverse_charge_recipient_unregistered. Whether the
// identifier is valid with the authority, and the recipient's written
// declarations, are the person's to verify (packs/ae/TAX-PENDING-A004.md).
func (e *Endpoints) registeredRecipient(ctx context.Context, le tenancy.Entity, v Invoice, customer partner.Customer) error {
	if slices.ContainsFunc(customer.TaxSchemes, func(s string) bool { return strings.HasPrefix(s, le.CountryCode+"_") }) {
		return nil
	}
	read := map[string]bool{}
	for _, it := range v.Items {
		if it.TaxCode == nil || read[*it.TaxCode] {
			continue
		}
		read[*it.TaxCode] = true
		code, ok, err := e.Accounts.TaxCode(ctx, le.ID, *it.TaxCode, v.InvoiceDate)
		if err != nil {
			return fmt.Errorf("receivables: tax code %s of customer invoice %s: %w", *it.TaxCode, v.DocumentNumber, err)
		}
		if ok && code.ReverseChargeSupply() {
			return problem.Unprocessable("receivables.reverse_charge_recipient_unregistered", fmt.Sprintf(
				"Item %d's tax code %s is a supply under the reverse charge, which the recipient accounts for only when registered: "+
					"customer %s holds no tax registration number of %s.", it.ItemNo, *it.TaxCode, customer.Number, le.CountryCode))
		}
	}
	return nil
}

// reverseChargeGoods holds item i's goods type and GTIN to its tax code,
// the zero code for an item without one (ADR-0061 As built A004): an item
// under a reverse-charge supply code names the type of goods its UAE
// e-invoice states (BTAE-09, one of config.GoodsTypes; 422
// receivables.reverse_charge_goods_type) and its GTIN with a valid check
// digit (IBT-157 of scheme 0160; 422 receivables.reverse_charge_gtin), so
// the e-invoice meets IBR-166-AE, IBR-006-AE and IBR-174-AE; an item of
// any other code, or of none, names neither (422
// receivables.not_reverse_charge). Each names the item's field.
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
	if it.GoodsType == nil || !slices.Contains(config.GoodsTypes, *it.GoodsType) {
		return problem.Invalid("receivables.reverse_charge_goods_type", field("goods_type"), fmt.Sprintf(
			"Tax code %s is a supply under the reverse charge: the item names the type of goods supplied, one of %s (BTAE-09).",
			code.Code, strings.Join(config.GoodsTypes, ", ")))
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
