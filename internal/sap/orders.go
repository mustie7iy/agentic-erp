package sap

// Open sales orders (V258; ADR-0067 As built V258): an order's header
// (VBAK) and items (VBAP), the items' status (VBUP), the deliveries made
// of them (LIPS, with the deliveries' own status in VBUP), the order's
// business data (VBKD) for its payment terms, and its pricing elements
// (KONV) for each item's tax code. The fields, their data elements and
// meanings are the ABAP dictionary's as a published mirror of it shows
// them (https://leanx.eu/en/sap/table/vbak.html, vbap.html, vbup.html,
// lips.html, vbfa.html, konv.html; read 2026-12-21), to verify on the
// pilot system. Stated from memory and listed for the SAP specialist
// (docs/migration.md, "What to check on a real SAP system"): that VBTYP C
// is a sales order, that VBKD's header row is item 000000, that a tax
// condition is of condition class (KOAID) D, VBUP's WBSTA (goods
// movement status) and FKSAA (order-related billing status), and that an
// S/4HANA extract fills VBUP from VBAP's own status fields and KONV from
// PRCD_ELEMENTS; and the blocks: VBAK-LIFSK (delivery block), VBAK-FAKSK
// (billing block), VBAP-FAKSP (an item's billing block) and VBEP-LIFSP
// (a schedule line's delivery block). Only the fields the migration maps
// or reports are carried.

// NoDate is SAP's initial date, a date field left empty.
const NoDate = "00000000"

// CategoryOrder is a sales order's SD document category (VBAK-VBTYP).
const CategoryOrder = "C"

// Processing statuses (VBUP-GBSTA, LFSTA, FKSTA, WBSTA, FKSAA): not yet
// processed, partly, completely; blank is not relevant.
const (
	StatusOpen     = "A"
	StatusPartly   = "B"
	StatusComplete = "C"
)

// ConditionClassTax is the condition class (KONV-KOAID) of a tax
// condition.
const ConditionClassTax = "D"

// VBAK - a sales document's header: its number, category and type, its
// date, its sales area, its sold-to party, its currency, the requested
// delivery date, its pricing document (KNUMV) and its delivery and
// billing blocks (LIFSK, FAKSK).
type VBAK struct {
	VBELN string `json:"VBELN"`
	VBTYP string `json:"VBTYP"`
	AUART string `json:"AUART,omitempty"`
	AUDAT string `json:"AUDAT"`
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	KUNNR string `json:"KUNNR"`
	WAERK string `json:"WAERK"`
	VDATU string `json:"VDATU,omitempty"`
	KNUMV string `json:"KNUMV,omitempty"`
	LIFSK string `json:"LIFSK,omitempty"`
	FAKSK string `json:"FAKSK,omitempty"`
}

// VBAP - a sales document's item: the material and its text, the
// quantity ordered in the sales unit, the net price per pricing unit
// (KPEIN) of the condition unit (KMEIN), the plant, a rejection reason
// the higher-level item of a bill of material's sub-item and its billing
// block (FAKSP).
type VBAP struct {
	VBELN  string `json:"VBELN"`
	POSNR  string `json:"POSNR"`
	MATNR  string `json:"MATNR"`
	ARKTX  string `json:"ARKTX,omitempty"`
	KWMENG string `json:"KWMENG"`
	VRKME  string `json:"VRKME"`
	NETPR  string `json:"NETPR"`
	KPEIN  string `json:"KPEIN,omitempty"`
	KMEIN  string `json:"KMEIN,omitempty"`
	WERKS  string `json:"WERKS"`
	ABGRU  string `json:"ABGRU,omitempty"`
	UEPOS  string `json:"UEPOS,omitempty"`
	FAKSP  string `json:"FAKSP,omitempty"`
}

// VBUP - an SD document item's statuses: overall processing (GBSTA),
// goods movement (WBSTA, of a delivery item), billing of a delivery item
// (FKSTA) and order-related billing (FKSAA).
type VBUP struct {
	VBELN string `json:"VBELN"`
	POSNR string `json:"POSNR"`
	GBSTA string `json:"GBSTA,omitempty"`
	WBSTA string `json:"WBSTA,omitempty"`
	FKSTA string `json:"FKSTA,omitempty"`
	FKSAA string `json:"FKSAA,omitempty"`
}

// LIPS - an outbound delivery's item: the order item it delivers
// (VGBEL, VGPOS) and the quantity delivered in the sales unit.
type LIPS struct {
	VBELN string `json:"VBELN"`
	POSNR string `json:"POSNR"`
	VGBEL string `json:"VGBEL"`
	VGPOS string `json:"VGPOS"`
	LFIMG string `json:"LFIMG"`
	VRKME string `json:"VRKME"`
}

// VBKD - a sales document's business data, the header's (POSNR 000000)
// or an item's: its payment terms.
type VBKD struct {
	VBELN string `json:"VBELN"`
	POSNR string `json:"POSNR"`
	ZTERM string `json:"ZTERM,omitempty"`
}

// VBEP - a sales document item's schedule line: its delivery block
// (LIFSP), SAP's block of an item's delivery.
type VBEP struct {
	VBELN string `json:"VBELN"`
	POSNR string `json:"POSNR"`
	ETENR string `json:"ETENR"`
	LIFSP string `json:"LIFSP,omitempty"`
}

// KONV - a pricing element of a document's pricing (KNUMV) for an item
// (KPOSN): its condition type and class, its tax code and whether it is
// inactive (KINAK not blank).
type KONV struct {
	KNUMV string `json:"KNUMV"`
	KPOSN string `json:"KPOSN"`
	KSCHL string `json:"KSCHL"`
	KOAID string `json:"KOAID,omitempty"`
	MWSK1 string `json:"MWSK1,omitempty"`
	KINAK string `json:"KINAK,omitempty"`
}

// HeaderItem is the item number of a document's header row (VBKD).
const HeaderItem = "000000"

// filterOrders keeps the sales documents of the scope's sales
// organizations, and of those TVKO does not assign to a company code,
// which the quality gate refuses, with their items, statuses, deliveries,
// business data and pricing elements.
func filterOrders(all, out *Extract, inCC func(string) bool) {
	organization := map[string]string{}
	for _, r := range all.TVKO {
		organization[r.VKORG] = r.BUKRS
	}
	out.VBAK = keep(all.VBAK, func(r VBAK) bool { cc, ok := organization[r.VKORG]; return !ok || inCC(cc) })
	docs, pricing := map[string]bool{}, map[string]bool{}
	for _, r := range out.VBAK {
		docs[r.VBELN], pricing[r.KNUMV] = true, r.KNUMV != ""
	}
	out.VBAP = keep(all.VBAP, func(r VBAP) bool { return docs[r.VBELN] })
	out.VBKD = keep(all.VBKD, func(r VBKD) bool { return docs[r.VBELN] })
	out.VBEP = keep(all.VBEP, func(r VBEP) bool { return docs[r.VBELN] })
	out.KONV = keep(all.KONV, func(r KONV) bool { return pricing[r.KNUMV] })
	out.LIPS = keep(all.LIPS, func(r LIPS) bool { return docs[r.VGBEL] })
	deliveries := map[string]bool{}
	for _, r := range out.LIPS {
		deliveries[r.VBELN] = true
	}
	out.VBUP = keep(all.VBUP, func(r VBUP) bool { return docs[r.VBELN] || deliveries[r.VBELN] })
}
