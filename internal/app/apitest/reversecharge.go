package apitest

import "github.com/mustie7iy/agentic-erp/internal/config"

// ReverseChargeSupply is the UAE pack's DRS for a test's own company: an
// output code of kind reverse_charge whose one component posts no tax to
// the account (ADR-0049 As built A004), in force from 2026-01-01.
func ReverseChargeSupply(account string) config.TaxCode {
	return config.TaxCode{Code: "DRS", Description: "Reverse charge supply", Direction: config.TaxOutput, Kind: config.TaxReverseCharge,
		Category: "AE", Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput, Account: account,
			Rates: []config.TaxRate{{RatePercent: "0", ValidFrom: "2026-01-01"}}}}}
}
