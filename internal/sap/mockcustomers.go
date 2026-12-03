package sap

import "fmt"

// customerReconciliation is company 3000's customer reconciliation account
// (SKB1-MITKZ D), and pilotSales its sales organization (TVKO).
const (
	customerReconciliation = "0000120000"
	pilotSales             = "3000"
)

// mockCustomers are company 3000's customers (V235), numbered from
// 0000400001, each a case the migration of the customer master meets:
//   - Fundy Retail carries what the platform does not hold, which
//     the quality gate reports: a second sales area in USD with
//     Incoterms, a ship-to partner that is another customer, a contact
//     person, an e-mail address, a second bank account and a dunning
//     block;
//   - Laurentian Paper is vendor 0000300001 too (KNA1-LIFNR): one
//     partner with both roles;
//   - Élise Tremblay is a natural person (KNA1-STKZN), in French;
//   - Bluenose Marine's company data names the vendor reconciliation
//     account, so it is held back with its reason;
//   - Hudson Outfitters is blocked for posting in the company (KNB1-SPERR)
//     and centrally for orders (KNA1-AUFSD), and its sales area names
//     other payment terms than its company data;
//   - Klondike Traders is flagged for deletion (KNA1-LOEVM), not migrated.
//
// Their central addresses are numbered as the customers. It draws nothing
// from the generator.
func (g *mockGen) customers() {
	g.e.SKB1 = append(g.e.SKB1, SKB1{BUKRS: "3000", SAKNR: customerReconciliation, TXT50: "Trade receivables", XBILK: "X", MITKZ: "D"})
	g.e.TVKO = append(g.e.TVKO, TVKO{VKORG: pilotSales, BUKRS: "3000"})
	type mock struct {
		kna1  KNA1
		knb1  KNB1
		adrc  *ADRC
		areas []KNVV
	}
	area := func(vtweg string) KNVV { return KNVV{VKORG: pilotSales, VTWEG: vtweg, SPART: "00"} }
	usd := area("20")
	usd.WAERS, usd.INCO1, usd.INCO2 = "USD", "FCA", "Toronto"
	hudson := area("10")
	hudson.ZTERM = "NT60"
	for _, c := range []mock{
		{KNA1{NAME1: "Fundy Retail", LAND1: "CA", STCD1: "812345678"}, KNB1{AKONT: customerReconciliation, ZTERM: "NT30"},
			&ADRC{STREET: "220 King Street West", CITY1: "Toronto", POST_CODE1: "M5H 1K4", REGION: "ON", COUNTRY: "CA"}, []KNVV{area("10"), usd}},
		{KNA1{NAME1: "Laurentian Paper", LAND1: "CA", STCD1: "800000000", LIFNR: "0000300001"}, KNB1{AKONT: customerReconciliation, ZTERM: "NT45"},
			nil, []KNVV{area("10")}},
		{KNA1{NAME1: "Élise Tremblay", LAND1: "CA", STKZN: "X", SPRAS: "F"}, KNB1{AKONT: customerReconciliation, ZTERM: "NT14"},
			&ADRC{STREET: "12 Rue Saint-Paul", CITY1: "Québec", POST_CODE1: "G1K 3V8", REGION: "QC", COUNTRY: "CA"}, []KNVV{area("10")}},
		{KNA1{NAME1: "Bluenose Marine", LAND1: "CA", STCD1: "823456789"}, KNB1{AKONT: "0000211000", ZTERM: "NT30"}, nil, []KNVV{area("10")}},
		{KNA1{NAME1: "Hudson Outfitters", LAND1: "CA", STCD1: "834567890", AUFSD: "01"}, KNB1{AKONT: customerReconciliation, ZTERM: "NT30", SPERR: "X"},
			nil, []KNVV{hudson}},
		{KNA1{NAME1: "Klondike Traders", LAND1: "CA", LOEVM: "X"}, KNB1{AKONT: customerReconciliation, ZTERM: "NT30"}, nil, nil},
	} {
		id := customerID(len(g.e.KNA1))
		c.kna1.KUNNR, c.knb1.KUNNR, c.knb1.BUKRS = id, id, "3000"
		if c.adrc != nil {
			c.kna1.ADRNR, c.adrc.ADDRNUMBER, c.adrc.DATE_FROM, c.adrc.DATE_TO = id, id, "00010101", "99991231"
			g.e.ADRC = append(g.e.ADRC, *c.adrc)
		}
		g.e.KNA1, g.e.KNB1 = append(g.e.KNA1, c.kna1), append(g.e.KNB1, c.knb1)
		for _, a := range c.areas {
			a.KUNNR = id
			g.e.KNVV = append(g.e.KNVV, a)
		}
	}
	fundy, tremblay := customerID(0), customerID(2)
	g.e.KNVP = append(g.e.KNVP, KNVP{KUNNR: fundy, VKORG: pilotSales, VTWEG: "10", SPART: "00", PARVW: "AG", KUNN2: fundy},
		KNVP{KUNNR: fundy, VKORG: pilotSales, VTWEG: "10", SPART: "00", PARVW: "WE", KUNN2: customerID(4)})
	g.e.KNVK = append(g.e.KNVK, KNVK{PARNR: "0000000101", KUNNR: fundy})
	g.e.ADR6 = append(g.e.ADR6, ADR6{ADDRNUMBER: fundy, CONSNUMBER: "001"})
	g.e.KNB5 = append(g.e.KNB5, KNB5{KUNNR: fundy, BUKRS: "3000", MANSP: "A"})
	g.e.KNBK = append(g.e.KNBK, KNBK{KUNNR: fundy, BANKS: "CA", BANKL: "000400021", BANKN: "6000111"},
		KNBK{KUNNR: fundy, BANKS: "CA", BANKL: "000400021", BANKN: "6000222"},
		KNBK{KUNNR: tremblay, BANKS: "CA", BANKL: "081500031", BANKN: "6000333"})
}

// customerID is the number of the mock's i-th customer.
func customerID(i int) string { return fmt.Sprintf("%010d", 400001+i) }
