package config

// GoodsTypes returns PINT AE's codes of the goods a UAE supplier supplies
// under the domestic reverse charge (BTAE-09; code list AE-GoodsType of
// PINT AE Billing 1.0.4, PDK 1.4.4, read 2026-12-05; IBR-006-AE): crude or
// refined oil, natural gas and pure hydrocarbons (Federal Decree-Law No. 8
// of 2017 Art. 48(3)), gold and diamonds, and electronic devices (Art.
// 48(8) with Cabinet Decisions No. 127 of 2024 and No. 91 of 2023). A
// customer invoice item under a reverse-charge supply code names one, and
// its e-invoice states it (ADR-0061 As built A004). The list names no code
// for metal scrap (Cabinet Decision No. 153 of 2025) nor for the precious
// metals and stones beyond gold and diamonds: a question for the tax
// adviser (packs/ae/TAX-PENDING-A004.md). A new slice each call, so no
// caller can change the list.
func GoodsTypes() []string {
	return []string{"DL8.48.3.1", "DL8.48.3.2", "DL8.48.3.3", "DL8.48.8.1", "DL8.48.8.2"}
}
