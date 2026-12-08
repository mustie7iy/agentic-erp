package sap

import (
	"fmt"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// customerReconciliation is company 3000's customer reconciliation account
// (SKB1-MITKZ D), pilotSales its sales organization (TVKO) and pilotCredit
// its credit control area (T001-KKBER, T014), of company 3000 alone.
const (
	customerReconciliation = "0000120000"
	pilotSales             = "3000"
	pilotCredit            = "3000"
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
	g.customerCredit()
	g.e.KNBK = append(g.e.KNBK, KNBK{KUNNR: fundy, BANKS: "CA", BANKL: "000400021", BANKN: "6000111"},
		KNBK{KUNNR: fundy, BANKS: "CA", BANKL: "000400021", BANKN: "6000222"},
		KNBK{KUNNR: tremblay, BANKS: "CA", BANKL: "081500031", BANKN: "6000333"})
}

// customerCredit adds company 3000's credit control area, in CAD, and its
// customers' credit data and dunning blocks beyond Fundy Retail's (A008),
// each a case the takeover meets:
//   - Fundy Retail's limit of 1,500.00, reviewed next at the year's end;
//   - Laurentian Paper's of 5,000.00, in risk category 001, which the
//     platform does not hold;
//   - Élise Tremblay's of 2,000.00, and her dunning block R, which the
//     pilot's configuration gives no reason;
//   - Hudson Outfitters' credit checked against Fundy Retail's limit
//     (KNKLI), which the platform cannot hold.
//
// It draws nothing from the generator.
func (g *mockGen) customerCredit() {
	fundy, laurentian, tremblay, hudson := customerID(0), customerID(1), customerID(2), customerID(4)
	g.e.T014 = append(g.e.T014, T014{KKBER: pilotCredit, WAERS: "CAD"})
	g.e.KNKK = append(g.e.KNKK, KNKK{KUNNR: fundy, KKBER: pilotCredit, KLIMK: "1500.00", KNKLI: fundy, NXTRV: g.gj + "1231"},
		KNKK{KUNNR: laurentian, KKBER: pilotCredit, KLIMK: "5000.00", CTLPC: "001"},
		KNKK{KUNNR: tremblay, KKBER: pilotCredit, KLIMK: "2000.00"},
		KNKK{KUNNR: hudson, KKBER: pilotCredit, KLIMK: "0.00", KNKLI: fundy})
	g.e.KNB5 = append(g.e.KNB5, KNB5{KUNNR: tremblay, BUKRS: "3000", MANSP: "R"})
}

// customerID is the number of the mock's i-th customer.
func customerID(i int) string { return fmt.Sprintf("%010d", 400001+i) }

// customerItems adds company 3000's customer documents of June (V007),
// each a case the takeover of customers' open items meets:
//   - Fundy Retail's invoice FR-1001 of 1,130.00, open, and its invoice
//     FR-1000 of 500.00, paid on 12 June and cleared with the payment;
//   - Élise Tremblay's invoice ET-2001 of 800.00, paid 300.00 on 18 June
//     without clearing: both items open, 500.00 owed;
//   - Laurentian Paper's credit memo LP-CM-1 of 200.00, open, on the
//     partner it shares with its supplier;
//   - Fundy Retail's invoice FR-USD-1 of USD 400.00, worth CAD 540.00
//     at 1.35, open in its document currency.
//
// Each customer line carries SAP's payment terms (BSEG ZTERM, ZFBDT,
// ZBD1T): net 30 from the document date for Fundy's invoices but FR-1001,
// whose terms ZB01 grant 2% within 14 days and are net in 30 (ZBD2T);
// net 14 for Élise Tremblay's, whose invoice SAP dunned at level 1 on 25
// June (MANST, MADAT) and whose payment names it (REBZG); net 45 for
// Laurentian's credit memo, which names no invoice and so is due on its
// baseline date.
//
// The documents credit sales revenue (and debit it for the credit memo)
// and debit the bank for the payments: SAP's billing documents carry no
// output tax in the mock. Hudson Outfitters, blocked for posting, has
// none: the walkthrough's delta extract pays every open item, which SAP
// would refuse on a blocked customer (internal/integration tests the
// items of one). It draws nothing from the generator and comes
// after every other document, so the rest of the extract is the same as
// without it.
func (g *mockGen) customerItems(cc string) {
	fundy, laurentian, tremblay := customerID(0), customerID(1), customerID(2)
	net := func(zterm string, day int, days string, more ...func(*ACDOCA)) func(*ACDOCA) {
		return func(l *ACDOCA) {
			l.ZTERM, l.ZFBDT, l.ZBD1T = zterm, g.date(6, day), days
			for _, m := range more {
				m(l)
			}
		}
	}
	invoice := func(day int, xblnr, customer string, amount money.Minor, item func(*ACDOCA)) string {
		return g.fiDoc(cc, g.date(6, day), "DR", xblnr, []fiLine{
			{acct: customerReconciliation, amount: amount, customer: customer, item: item},
			{acct: mockRevenueAccount, amount: -amount},
		})
	}
	paid := invoice(5, "FR-1000", fundy, 50000, net("NT30", 5, "30"))
	pay := g.fiDoc(cc, g.date(6, 12), "DZ", "FR-1000", []fiLine{
		{acct: "0000100000", amount: 50000},
		{acct: customerReconciliation, amount: -50000, customer: fundy},
	})
	g.clearCustomer(cc, paid, pay)
	g.clearCustomer(cc, pay, pay)
	invoice(10, "FR-1001", fundy, 113000, net("ZB01", 10, "14", func(l *ACDOCA) { l.ZBD1P, l.ZBD2T = "2.000", "30" }))
	tremblayInvoice := invoice(8, "ET-2001", tremblay, 80000, net("NT14", 8, "14", func(l *ACDOCA) { l.MANST, l.MADAT = "1", g.date(6, 25) }))
	g.fiDoc(cc, g.date(6, 18), "DZ", "ET-2001", []fiLine{
		{acct: "0000100000", amount: 30000},
		{acct: customerReconciliation, amount: -30000, customer: tremblay, item: net("NT14", 18, "14", func(l *ACDOCA) { l.REBZG = tremblayInvoice })},
	})
	g.fiDoc(cc, g.date(6, 20), "DG", "LP-CM-1", []fiLine{
		{acct: mockRevenueAccount, amount: 20000},
		{acct: customerReconciliation, amount: -20000, customer: laurentian, item: net("NT45", 20, "45")},
	})
	g.fiDocIn(cc, "USD", g.date(6, 22), "DR", "FR-USD-1", []fiLine{
		{acct: customerReconciliation, amount: 54000, document: 40000, customer: fundy, item: net("NT30", 22, "30")},
		{acct: mockRevenueAccount, amount: -54000, document: -40000},
	})
	g.lineCenters(cc)
}

// clearCustomer marks the customer line of a company's document cleared
// by the clearing document, as SAP records it (AUGBL).
func (g *mockGen) clearCustomer(cc, belnr, clearingDoc string) {
	for i := range g.e.ACDOCA {
		if r := &g.e.ACDOCA[i]; r.RBUKRS == cc && r.BELNR == belnr && r.RACCT == customerReconciliation {
			r.AUGBL = clearingDoc
		}
	}
}
