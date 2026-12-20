package sap

import (
	"slices"
	"strconv"
)

// mockMaterial is a material of the mock: its MARA row, its descriptions
// by language, its alternative units (MEINH, UMREZ, UMREN) beside the
// base unit's own 1/1 row, its storage locations by plant, its
// unrestricted stock by WERKS/LGORT (MARD LABST) and its valuations
// (MBEW, S2p), MATNR left to the material's.
type mockMaterial struct {
	mara       MARA
	texts      [][2]string
	units      [][3]string
	locations  map[string][]string
	stock      map[string]string
	valuations []MBEW
}

// mockMaterials are company 3000's materials (S2o) with their stock and
// valuations (S2p), all of valuation class 3100: steel sheet bought by
// the kilogram and the tonne, with a German description beside its
// English one; a shelving unit the company makes, kept at both plants
// and sold by the box of 4; a hex bolt it trades by the piece, kept in
// Laval's main and raw materials stores; a washer
// whose base unit is SAP's internal key for a piece (ST), which is no
// unit of the platform, and a spacer sold by the carton (CAR), no unit
// of the platform either, both held back with their reason; and a gasket
// flagged for deletion, which is not migrated. Steel sheet and hex bolts
// are valued at a moving price (1,200 KG worth 3,000.00 at Mississauga;
// 6,500 PC at 12.00 per 100 at Laval's two stores), shelving at a
// standard price of 85.00 at both plants; the washer's 300 pieces are
// valued too, but it is held back, so its stock is not taken over.
var mockMaterials = []mockMaterial{
	{MARA{MATNR: "000000000000100001", MTART: MaterialTypeRaw, MATKL: "STEEL", MEINS: "KG"},
		[][2]string{{"D", "Stahlblech 2 mm"}, {"E", "Steel sheet 2 mm"}}, [][3]string{{"T", "1000", "1"}}, map[string][]string{"3100": {"0001"}},
		map[string]string{"3100/0001": "1200.000"},
		[]MBEW{{BWKEY: "3100", VPRSV: PriceControlMoving, VERPR: "2.50", STPRS: "0.00", PEINH: "1", BKLAS: "3100", LBKUM: "1200.000", SALK3: "3000.00"}}},
	{MARA{MATNR: "000000000000200001", MTART: MaterialTypeFinished, MATKL: "SHELVING", MEINS: "EA"},
		[][2]string{{"E", "Shelving unit, 5 tiers"}}, [][3]string{{"BOX", "4", "1"}}, map[string][]string{"3100": {"0002"}, "3200": {"0003"}},
		map[string]string{"3100/0002": "40.000", "3200/0003": "12.000"},
		[]MBEW{{BWKEY: "3100", VPRSV: PriceControlStandard, VERPR: "84.10", STPRS: "85.00", PEINH: "1", BKLAS: "3100", LBKUM: "40.000", SALK3: "3400.00"},
			{BWKEY: "3200", VPRSV: PriceControlStandard, VERPR: "85.00", STPRS: "85.00", PEINH: "1", BKLAS: "3100", LBKUM: "12.000", SALK3: "1020.00"}}},
	{MARA{MATNR: "000000000000300001", MTART: MaterialTypeTrading, MATKL: "FASTENERS", MEINS: "PC"},
		[][2]string{{"E", "Hex bolt M8"}}, nil, map[string][]string{"3200": {"0001", "0003"}},
		map[string]string{"3200/0001": "1500.000", "3200/0003": "5000.000"},
		[]MBEW{{BWKEY: "3200", VPRSV: PriceControlMoving, VERPR: "12.00", STPRS: "0.00", PEINH: "100", BKLAS: "3100", LBKUM: "6500.000", SALK3: "780.00"}}},
	{MARA{MATNR: "000000000000300002", MTART: MaterialTypeTrading, MATKL: "FASTENERS", MEINS: "ST"},
		[][2]string{{"E", "Washer M8"}}, nil, map[string][]string{"3200": {"0003"}}, map[string]string{"3200/0003": "300.000"},
		[]MBEW{{BWKEY: "3200", VPRSV: PriceControlMoving, VERPR: "0.05", STPRS: "0.00", PEINH: "1", BKLAS: "3100", LBKUM: "300.000", SALK3: "15.00"}}},
	{MARA{MATNR: "000000000000300003", MTART: MaterialTypeTrading, MATKL: "FASTENERS", MEINS: "EA"},
		[][2]string{{"E", "Spacer M8"}}, [][3]string{{"CAR", "500", "1"}}, map[string][]string{"3200": {"0003"}}, nil, nil},
	{MARA{MATNR: "000000000000900001", MTART: MaterialTypeRaw, MATKL: "RUBBER", MEINS: "EA", LVORM: Deleted},
		[][2]string{{"E", "Gasket, discontinued"}}, nil, map[string][]string{"3100": {"0001"}}, nil, nil},
}

// materials adds the company's plants and storage locations (T001W,
// T001L) and its material master (MARA, MAKT, MARM, MARC, MARD; S2o): the
// Mississauga plant 3100 with its raw materials and finished goods
// stores, the Laval plant 3200 with its main store and a raw materials
// store of the same code as Mississauga's, 0001 (SAP keys a storage
// location by its plant), and mockMaterials.
// It draws nothing from the generator, so the rest of the extract is the
// same as without it.
func (g *mockGen) materials(cc string) {
	g.e.T001W = append(g.e.T001W, T001W{WERKS: "3100", NAME1: "Mississauga plant", BWKEY: "3100", BUKRS: cc},
		T001W{WERKS: "3200", NAME1: "Laval plant", BWKEY: "3200", BUKRS: cc})
	g.e.T001L = append(g.e.T001L, T001L{WERKS: "3100", LGORT: "0001", LGOBE: "Raw materials"},
		T001L{WERKS: "3100", LGORT: "0002", LGOBE: "Finished goods"}, T001L{WERKS: "3200", LGORT: "0001", LGOBE: "Raw materials"},
		T001L{WERKS: "3200", LGORT: "0003", LGOBE: "Main store"})
	all := append(slices.Clone(mockMaterials), mockBatchMaterial.mockMaterial)
	for _, m := range mockSerialMaterials {
		all = append(all, m.mockMaterial)
	}
	for _, m := range all {
		g.e.MARA = append(g.e.MARA, m.mara)
		for _, t := range m.texts {
			g.e.MAKT = append(g.e.MAKT, MAKT{MATNR: m.mara.MATNR, SPRAS: t[0], MAKTX: t[1]})
		}
		g.e.MARM = append(g.e.MARM, MARM{MATNR: m.mara.MATNR, MEINH: m.mara.MEINS, UMREZ: "1", UMREN: "1"})
		for _, u := range m.units {
			g.e.MARM = append(g.e.MARM, MARM{MATNR: m.mara.MATNR, MEINH: u[0], UMREZ: u[1], UMREN: u[2]})
		}
		for _, plant := range []string{"3100", "3200"} {
			locations, ok := m.locations[plant]
			if !ok {
				continue
			}
			g.e.MARC = append(g.e.MARC, MARC{MATNR: m.mara.MATNR, WERKS: plant, LVORM: m.mara.LVORM, XCHPF: m.mara.XCHPF})
			for _, l := range locations {
				g.e.MARD = append(g.e.MARD, MARD{MATNR: m.mara.MATNR, WERKS: plant, LGORT: l, LVORM: m.mara.LVORM, LABST: m.stock[plant+"/"+l]})
			}
		}
		for _, v := range m.valuations {
			v.MATNR = m.mara.MATNR
			g.e.MBEW = append(g.e.MBEW, v)
		}
	}
	g.batches()
	g.serials()
}

// mockBatches is a material of the mock managed in batches (S2f5): its
// material, its batches (MCH1, batch level material) and their
// unrestricted stock by storage location (MCHB).
type mockBatches struct {
	mockMaterial
	batches []MCH1
	stock   []MCHB
}

// mockBatchMaterial is company 3000's threadlocker, a trading good
// managed in batches (MARA and MARC XCHPF) and kept in Laval's two
// stores: batch L25091 (made 15 September of the extract's year, to be
// used by 14 September two years on) 120 pieces in the main store and 40
// in the raw materials store, batch L25110 (made 1 November, to be used by
// 31 October two years on) 80 in the main store; 240 pieces at a moving
// price of 4.50, worth 1,080.00. Its dates are the year's (batches), so
// the stock taken over is never expired whatever year the extract is of.
var mockBatchMaterial = mockBatches{
	mockMaterial{MARA{MATNR: "000000000000400001", MTART: MaterialTypeTrading, MATKL: "FASTENERS", MEINS: "PC", XCHPF: "X"},
		[][2]string{{"E", "Threadlocker 50 ml"}}, nil, map[string][]string{"3200": {"0001", "0003"}},
		map[string]string{"3200/0001": "40.000", "3200/0003": "200.000"},
		[]MBEW{{BWKEY: "3200", VPRSV: PriceControlMoving, VERPR: "4.50", STPRS: "0.00", PEINH: "1", BKLAS: "3100", LBKUM: "240.000", SALK3: "1080.00"}}},
	[]MCH1{{CHARG: "L25091", HSDAT: "0915", VFDAT: "0914"}, {CHARG: "L25110", HSDAT: "1101", VFDAT: "1031"}},
	[]MCHB{{WERKS: "3200", LGORT: "0001", CHARG: "L25091", CLABS: "40.000"}, {WERKS: "3200", LGORT: "0003", CHARG: "L25091", CLABS: "120.000"},
		{WERKS: "3200", LGORT: "0003", CHARG: "L25110", CLABS: "80.000"}},
}

// batches adds the batch master and stock of mockBatchMaterial, each
// batch made in the extract's year on its month and day and to be used by
// its month and day two years on.
func (g *mockGen) batches() {
	m := mockBatchMaterial
	for _, b := range m.batches {
		b.MATNR = m.mara.MATNR
		b.HSDAT = g.gj + b.HSDAT
		b.VFDAT = strconv.Itoa(g.year()+2) + b.VFDAT
		g.e.MCH1 = append(g.e.MCH1, b)
	}
	for _, s := range m.stock {
		s.MATNR = m.mara.MATNR
		g.e.MCHB = append(g.e.MCHB, s)
	}
}

// mockSerials is a material of the mock with a serial number profile
// (S2g4): its material, its profile (MARC SERNP) and its units in stock,
// each equipment EQUNR with serial number SERNR at a storage location of
// a plant (EQUI, EQBS).
type mockSerials struct {
	mockMaterial
	profile string
	units   []mockUnit
}

// mockUnit is a unit in stock: its equipment, serial number, plant and
// storage location.
type mockUnit struct{ equnr, sernr, werks, lgort string }

// mockSerialMaterials are company 3000's digital multimeter, with serial
// number profile 0001, whose three units MM1001 to MM1003 are in
// Mississauga's finished goods store at a moving price of 120.00, and its
// laser distance meter, of the same profile, of which SAP holds five in
// that store but lists the serial numbers of four: the platform cannot
// take its stock over, so it is held back with its reason.
var mockSerialMaterials = []mockSerials{
	{mockMaterial{MARA{MATNR: "000000000000500001", MTART: MaterialTypeTrading, MATKL: "TOOLS", MEINS: "EA"},
		[][2]string{{"E", "Digital multimeter"}}, nil, map[string][]string{"3100": {"0002"}}, map[string]string{"3100/0002": "3.000"},
		[]MBEW{{BWKEY: "3100", VPRSV: PriceControlMoving, VERPR: "120.00", STPRS: "0.00", PEINH: "1", BKLAS: "3100", LBKUM: "3.000", SALK3: "360.00"}}},
		"0001", []mockUnit{{"000000010000001", "MM1001", "3100", "0002"}, {"000000010000002", "MM1002", "3100", "0002"}, {"000000010000003", "MM1003", "3100", "0002"}}},
	{mockMaterial{MARA{MATNR: "000000000000500002", MTART: MaterialTypeTrading, MATKL: "GAUGES", MEINS: "EA"},
		[][2]string{{"E", "Laser distance meter"}}, nil, map[string][]string{"3100": {"0002"}}, map[string]string{"3100/0002": "5.000"},
		[]MBEW{{BWKEY: "3100", VPRSV: PriceControlMoving, VERPR: "45.00", STPRS: "0.00", PEINH: "1", BKLAS: "3100", LBKUM: "5.000", SALK3: "225.00"}}},
		"0001", []mockUnit{{"000000010000011", "LD2001", "3100", "0002"}, {"000000010000012", "LD2002", "3100", "0002"}, {"000000010000013", "LD2003", "3100", "0002"},
			{"000000010000014", "LD2004", "3100", "0002"}}},
}

// serials sets the profile of mockSerialMaterials at their plants and
// adds their units in stock, in the order mockSerialMaterials lists them.
func (g *mockGen) serials() {
	for _, m := range mockSerialMaterials {
		for i := range g.e.MARC {
			if g.e.MARC[i].MATNR == m.mara.MATNR {
				g.e.MARC[i].SERNP = m.profile
			}
		}
		for _, u := range m.units {
			g.e.EQUI = append(g.e.EQUI, EQUI{EQUNR: u.equnr, MATNR: m.mara.MATNR, SERNR: u.sernr})
			g.e.EQBS = append(g.e.EQBS, EQBS{EQUNR: u.equnr, B_WERK: u.werks, B_LAGER: u.lgort})
		}
	}
}
