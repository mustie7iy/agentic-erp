package sap

// --- Batches in stock (ADR-0082 As built S2f5) ---
//
// The batch master and the batch stock the stock take-over reads beside
// MARD and MBEW. Field names and their meanings are from leanx.eu's table
// reference (third-party: MCH1, MCHA, MCHB, MARA, MARC), and batch levels
// and batch status from SAP Help ("Specify Batch Level and Activate Status
// Management", R/3 4.6C; "Batch Status Management", R/3 4.70); the
// relation of MCHB to MARD is from memory, pending the SAP specialist
// (docs/migration.md, "What to check on a real SAP system").

// MCH1 - batches where a batch number is unique for the material (batch
// level material or client): batch CHARG of material MATNR, made on HSDAT,
// to be used by VFDAT (the shelf life expiration or best-before date),
// both YYYYMMDD and empty or "00000000" for none, and ZUSTD "X" when the
// batch is restricted (batch status management: its stock is
// restricted-use stock).
type MCH1 struct {
	MATNR string `json:"MATNR"`
	CHARG string `json:"CHARG"`
	HSDAT string `json:"HSDAT,omitempty"`
	VFDAT string `json:"VFDAT,omitempty"`
	ZUSTD string `json:"ZUSTD,omitempty"`
}

// MCHA - batches at plant level, SAP's standard batch level: MCH1's
// fields for batch CHARG of material MATNR at plant WERKS. Where an
// extract holds both, a plant's MCHA row is the batch's master there.
type MCHA struct {
	MATNR string `json:"MATNR"`
	WERKS string `json:"WERKS"`
	CHARG string `json:"CHARG"`
	HSDAT string `json:"HSDAT,omitempty"`
	VFDAT string `json:"VFDAT,omitempty"`
	ZUSTD string `json:"ZUSTD,omitempty"`
}

// MCHB - batch stocks: the stock of batch CHARG of material MATNR at
// storage location LGORT of plant WERKS, CLABS its valuated
// unrestricted-use stock in the base unit, CINSM its stock in quality
// inspection and CSPEM its blocked stock (V358, from memory), each a
// plain decimal. Its other stock types (CEINM restricted, CUMLM in
// transfer, CRETM blocked returns) are not extracted, as MARD's are not:
// the batches at a storage location add up to its stock of each type
// (MARD LABST, INSME, SPEME) or the material is held back.
type MCHB struct {
	MATNR string `json:"MATNR"`
	WERKS string `json:"WERKS"`
	LGORT string `json:"LGORT"`
	CHARG string `json:"CHARG"`
	CLABS string `json:"CLABS,omitempty"`
	CINSM string `json:"CINSM,omitempty"`
	CSPEM string `json:"CSPEM,omitempty"`
}

// filterBatches keeps the batch master and stock of the scope's materials
// (out.MARA, filterMaterials) at the scope's plants (out.T001W).
func filterBatches(all, out *Extract) {
	plants, materials := map[string]bool{}, map[string]bool{}
	for _, r := range out.T001W {
		plants[r.WERKS] = true
	}
	for _, r := range out.MARA {
		materials[r.MATNR] = true
	}
	out.MCH1 = keep(all.MCH1, func(r MCH1) bool { return materials[r.MATNR] })
	out.MCHA = keep(all.MCHA, func(r MCHA) bool { return materials[r.MATNR] && plants[r.WERKS] })
	out.MCHB = keep(all.MCHB, func(r MCHB) bool { return materials[r.MATNR] && plants[r.WERKS] })
}
