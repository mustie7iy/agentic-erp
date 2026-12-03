package sap

// --- Serial numbers in stock (ADR-0082 As built S2g4) ---
//
// The serial numbers the stock take-over reads beside MARD and MBEW. In
// SAP a serial number is a piece of equipment of a material (EQUI) with a
// stock segment (EQBS) saying where the unit is in stock. Field names and
// their meanings are from leanx.eu's table reference (third-party: EQUI,
// EQBS, MARC); a material with a serial number profile at a plant (MARC
// SERNP) and the stock data kept per serial number (plant, storage
// location, batch, stock type, special stock) are from SAP Help ("Serial
// Number Profile" and "Serial Numbers in Inventory Management", R/3 4.6C).

// EQUI - equipment master data: equipment EQUNR is serial number SERNR
// of material MATNR.
type EQUI struct {
	EQUNR string `json:"EQUNR"`
	MATNR string `json:"MATNR"`
	SERNR string `json:"SERNR"`
}

// EQBS - serial number stock segment: equipment EQUNR is in stock at
// storage location B_LAGER of plant B_WERK, of batch B_CHARGE for a
// material managed in batches, and in special stock SOBKZ when that is
// not empty (consignment and the like, which the take-over leaves out).
type EQBS struct {
	EQUNR    string `json:"EQUNR"`
	B_WERK   string `json:"B_WERK"`
	B_LAGER  string `json:"B_LAGER"`
	B_CHARGE string `json:"B_CHARGE,omitempty"`
	SOBKZ    string `json:"SOBKZ,omitempty"`
}

// filterSerials keeps the equipment of the scope's materials (out.MARA,
// filterMaterials) and, of their stock segments, those at the scope's
// plants (out.T001W).
func filterSerials(all, out *Extract) {
	plants, materials := map[string]bool{}, map[string]bool{}
	for _, r := range out.T001W {
		plants[r.WERKS] = true
	}
	for _, r := range out.MARA {
		materials[r.MATNR] = true
	}
	out.EQUI = keep(all.EQUI, func(r EQUI) bool { return materials[r.MATNR] })
	units := map[string]bool{}
	for _, r := range out.EQUI {
		units[r.EQUNR] = true
	}
	out.EQBS = keep(all.EQBS, func(r EQBS) bool { return units[r.EQUNR] && plants[r.B_WERK] })
}
