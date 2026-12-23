package sap

// Sales prices (V277; ADR-0067 As built V277): SAP's condition records of
// application V (sales) as three access tables key them, the material's
// price per sales organization and distribution channel (A004, "Material"),
// the customer's per material (A005, "Customer/Material") and S/4HANA's
// customer/material with a release status (A305), each row naming its
// condition record (KNUMH) valid from DATAB to DATBI; the record's item
// (KONP) with its rate; and, read to hold scaled records back, the lines of
// a quantity scale (KONM) or a value scale (KONW). The fields, their data
// elements and lengths are the ABAP dictionary's as a published mirror of
// it shows them (https://leanx.eu/en/sap/table/a004.html, a005.html,
// a305.html, konp.html, konm.html; read 2026-12-21), to verify on the
// pilot system. Only the fields the migration maps or reports are carried.

// ApplicationSales is the application (KAPPL) of sales conditions.
const ApplicationSales = "V"

// Calculation types of a condition item (KONP-KRECH, data element KRECH):
// a percentage, a fixed amount, or an amount per quantity.
const (
	CalcPercentage = "A"
	CalcFixed      = "B"
	CalcQuantity   = "C"
)

// A004 - condition records by material: sales organization, distribution
// channel and material.
type A004 struct {
	KAPPL string `json:"KAPPL"`
	KSCHL string `json:"KSCHL"` // condition type
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	MATNR string `json:"MATNR"`
	DATBI string `json:"DATBI"` // valid to, YYYYMMDD
	DATAB string `json:"DATAB"` // valid from, YYYYMMDD
	KNUMH string `json:"KNUMH"` // condition record number
}

// A005 - condition records by customer and material.
type A005 struct {
	KAPPL string `json:"KAPPL"`
	KSCHL string `json:"KSCHL"`
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	KUNNR string `json:"KUNNR"`
	MATNR string `json:"MATNR"`
	DATBI string `json:"DATBI"`
	DATAB string `json:"DATAB"`
	KNUMH string `json:"KNUMH"`
}

// A305 - condition records by customer and material with a release
// status: KFRST blank is released, A blocked, B and C released for a
// pricing simulation (and planning) only.
type A305 struct {
	KAPPL string `json:"KAPPL"`
	KSCHL string `json:"KSCHL"`
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	KUNNR string `json:"KUNNR"`
	MATNR string `json:"MATNR"`
	KFRST string `json:"KFRST,omitempty"`
	DATBI string `json:"DATBI"`
	DATAB string `json:"DATAB"`
	KNUMH string `json:"KNUMH"`
}

// KONP - a condition record's item: the rate (KBETR, an amount in the
// rate unit KONWA, or a percentage when KONWA is "%") per pricing unit
// (KPEIN) of the condition unit (KMEIN), by calculation type (KRECH).
type KONP struct {
	KNUMH string `json:"KNUMH"`
	KOPOS string `json:"KOPOS"`
	KAPPL string `json:"KAPPL"`
	KSCHL string `json:"KSCHL"`
	KRECH string `json:"KRECH"`
	KBETR string `json:"KBETR"`
	KONWA string `json:"KONWA"`
	KPEIN string `json:"KPEIN,omitempty"`
	KMEIN string `json:"KMEIN,omitempty"`
	// LOEVM_KO "X" flags the condition item for deletion.
	LOEVM_KO string `json:"LOEVM_KO,omitempty"`
}

// KONM - a line of a condition item's quantity scale; KONW a line of its
// value scale. Their rates are not read: a scaled record is held back.
type KONM struct {
	KNUMH string `json:"KNUMH"`
	KOPOS string `json:"KOPOS"`
}

// KONW - a line of a condition item's value scale (KONM's for values).
type KONW struct {
	KNUMH string `json:"KNUMH"`
	KOPOS string `json:"KOPOS"`
}

// ConditionKey is an access table row of any of the three tables as the
// migration reads it: the table's name, the row's keys (KUNNR "" for
// A004, KFRST "" but for A305) and its record.
type ConditionKey struct {
	Table, KAPPL, KSCHL, VKORG, VTWEG, KUNNR, MATNR, KFRST, DATAB, DATBI, KNUMH string
}

// ConditionKeys are the extract's access table rows, A004's, A005's, then
// A305's, each table in the extract's order.
func ConditionKeys(e *Extract) []ConditionKey {
	out := make([]ConditionKey, 0, len(e.A004)+len(e.A005)+len(e.A305))
	for _, r := range e.A004 {
		out = append(out, ConditionKey{Table: "A004", KAPPL: r.KAPPL, KSCHL: r.KSCHL, VKORG: r.VKORG, VTWEG: r.VTWEG, MATNR: r.MATNR, DATAB: r.DATAB,
			DATBI: r.DATBI, KNUMH: r.KNUMH})
	}
	for _, r := range e.A005 {
		out = append(out, ConditionKey{Table: "A005", KAPPL: r.KAPPL, KSCHL: r.KSCHL, VKORG: r.VKORG, VTWEG: r.VTWEG, KUNNR: r.KUNNR, MATNR: r.MATNR,
			DATAB: r.DATAB, DATBI: r.DATBI, KNUMH: r.KNUMH})
	}
	for _, r := range e.A305 {
		out = append(out, ConditionKey{Table: "A305", KAPPL: r.KAPPL, KSCHL: r.KSCHL, VKORG: r.VKORG, VTWEG: r.VTWEG, KUNNR: r.KUNNR, MATNR: r.MATNR,
			KFRST: r.KFRST, DATAB: r.DATAB, DATBI: r.DATBI, KNUMH: r.KNUMH})
	}
	return out
}

// filterPrices keeps the condition records of the scope's sales
// organizations, and of those TVKO does not assign to a company code,
// which the quality gate refuses, with their items and scales.
func filterPrices(all, out *Extract, inCC func(string) bool) {
	organization := map[string]string{}
	for _, r := range all.TVKO {
		organization[r.VKORG] = r.BUKRS
	}
	inScope := func(vkorg string) bool { cc, ok := organization[vkorg]; return !ok || inCC(cc) }
	out.A004 = keep(all.A004, func(r A004) bool { return inScope(r.VKORG) })
	out.A005 = keep(all.A005, func(r A005) bool { return inScope(r.VKORG) })
	out.A305 = keep(all.A305, func(r A305) bool { return inScope(r.VKORG) })
	records := map[string]bool{}
	for _, k := range ConditionKeys(out) {
		records[k.KNUMH] = true
	}
	out.KONP = keep(all.KONP, func(r KONP) bool { return records[r.KNUMH] })
	out.KONM = keep(all.KONM, func(r KONM) bool { return records[r.KNUMH] })
	out.KONW = keep(all.KONW, func(r KONW) bool { return records[r.KNUMH] })
}
