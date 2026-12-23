package receivables

import (
	"math/big"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// CreditedItems are an invoice's items credited in proportion to an
// amount of its gross amount, as a credit memo crediting that much of it
// enters them (collections' accepted dispute case, T86d; an incoming
// payment's difference its reason credits, V012): the amount shared out
// over the items by their gross amounts, and each item's share over its
// net amount and its tax by theirs (money.Allocate, so each level adds up
// exactly), the tax given as the share of what the item bore, rounded
// once per memo (ADR-0049 §8; ADR-0065 As built T86d), with its account,
// tax code, jurisdiction, centers and, under the reverse charge, its goods
// type and GTIN (ADR-0061 As built A004). An item whose share is zero is
// left out. The amount is at most the invoice's gross amount, which is
// above zero.
func CreditedItems(inv Invoice, amount money.Minor) []ItemInput {
	grosses := make([]*big.Rat, len(inv.Items))
	for i, it := range inv.Items {
		grosses[i] = money.Fraction(it.Net+it.Tax, amount, inv.Gross)
	}
	shares, _ := money.Allocate(grosses) // the shares add up to the amount, at most the invoice's gross: in range
	var out []ItemInput
	for i, it := range inv.Items {
		if shares[i] == 0 {
			continue
		}
		// The parts add up to the item's share: in range.
		parts, _ := money.Allocate([]*big.Rat{money.Fraction(it.Net, shares[i], it.Net+it.Tax), money.Fraction(it.Tax, shares[i], it.Net+it.Tax)})
		tax := parts[1]
		out = append(out, ItemInput{Description: it.Description, AccountID: it.AccountID,
			Net: Amount{Value: parts[0].Plain(inv.Exponent), Currency: inv.Currency}, TaxCode: it.TaxCode, TaxJurisdiction: it.TaxJurisdiction,
			GoodsType: it.GoodsType, GTIN: it.GTIN, CostCenterID: it.CostCenterID, ProfitCenterID: it.ProfitCenterID, Tax: &tax})
	}
	return out
}
