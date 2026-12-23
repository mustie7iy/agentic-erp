// Package sap reads data out of SAP ECC / S/4HANA, which stays read-only
// during migration (01-requirements §1.4; tables mapped as in 03-data-model
// §3.17). Structs mirror SAP tables (field names unchanged) so mapping specs
// can be reviewed by SAP functional consultants. Amounts and quantities are
// decimal strings, dates YYYYMMDD; amounts become money.Minor only on
// loading (ADR-0005), through the integration context's runs (ADR-0012).
package sap

// T001 - company codes.
type T001 struct {
	BUKRS string `json:"BUKRS"`
	BUTXT string `json:"BUTXT"`
	WAERS string `json:"WAERS"`
	LAND1 string `json:"LAND1,omitempty"`
	// RCOMP is the company the company code is assigned to: the company ID
	// a trading partner (LFA1-VBUND, ACDOCA-RASSC) names, which is not a
	// company code. The migration reads it to tell which company code, and
	// so which legal entity, a vendor's trading partner is (ADR-0059 As
	// built, A2). The SAP specialist's answer names the trading partner as
	// a "company ID" and not where a company code gets its own: that it is
	// T001-RCOMP (check table T880), and that several company codes may
	// share one, is stated from memory and to be confirmed
	// (docs/migration.md, "What to check on a real SAP system"). Optional:
	// an extract without it, as an OData one is, links no supplier.
	RCOMP string `json:"RCOMP,omitempty"`
	// KKBER is the company code's credit control area (A008): the area
	// whose customer credit limits (KNKK) the company code's customers
	// are checked against. Several company codes may share one (SAP Help,
	// "Credit control area"; that the company code holds it in
	// T001-KKBER is stated from memory, to confirm on the pilot's system).
	// Optional: an extract without it takes over no credit limits.
	KKBER string `json:"KKBER,omitempty"`
}

// SKB1 - G/L account master per company code, flattened with SKA1/SKAT.
type SKB1 struct {
	BUKRS string `json:"BUKRS"`
	SAKNR string `json:"SAKNR"`
	TXT50 string `json:"TXT50"`
	// XBILK "X" = balance sheet account, "" = P&L account.
	XBILK string `json:"XBILK"`
	// MITKZ reconciliation account type: "K" = vendors, "D" = customers.
	MITKZ string `json:"MITKZ"`
	// WAERS is the account's currency. Read only by the configuration
	// draft, for a house bank account whose T012K WAERS is empty: SAP then
	// does not restrict the account, and the binding currency is its G/L
	// account's (T012K-HKONT, SKB1-WAERS), as the SAP specialist answered
	// (po:2026-11-09, A5 [M], to verify on the pilot system).
	WAERS string `json:"WAERS,omitempty"`
	// GLACCOUNT_TYPE is SKA1's G/L account type in S/4HANA: N
	// non-operating (no cost element), P primary costs or revenue, S
	// secondary costs, X balance sheet (the SAP specialist, po:2026-11-09,
	// A12(c) [H]). The configuration draft reads it as a cross-check of a
	// profit and loss account without a cost element (CSKB). Optional: an
	// extract without it (an OData one) is not cross-checked.
	GLACCOUNT_TYPE string `json:"GLACCOUNT_TYPE,omitempty"`
}

// LFA1 - vendor general data.
type LFA1 struct {
	LIFNR string `json:"LIFNR"`
	NAME1 string `json:"NAME1"`
	LAND1 string `json:"LAND1"`
	STCD1 string `json:"STCD1"`
	// SPERR "X" = central posting block.
	SPERR string `json:"SPERR"`
	// ADRNR is the number of the vendor's central address (ADRC
	// ADDRNUMBER), which the load gives the supplier as its legal address
	// (product owner 2026-11-04, ADR-0054 As built). LFA1's own STRAS,
	// ORT01, PSTLZ and REGIO are not read: the SAP specialist answered that
	// they are a redundant copy of the central address, and that STRAS (35
	// characters) holds street and house number together (po:2026-11-09,
	// A1 [H]). Optional: an extract without it, as an OData one is, loads
	// its suppliers without an address.
	ADRNR string `json:"ADRNR,omitempty"`
	// VBUND is the company ID of the vendor's trading partner: set on a
	// vendor that is a company of the group, as the SAP specialist named
	// the field (po:2026-11-09, A2(a) [H]). The load links the supplier to
	// the legal entity of that company (T001-RCOMP), from which the ledger
	// derives the trading partner of its documents' lines (ADR-0059 §4).
	// Optional: an extract without it, as an OData one is, links none.
	VBUND string `json:"VBUND,omitempty"`
}

// ADRC - central addresses (business address services), the authoritative
// address of a vendor through LFA1-ADRNR = ADRC-ADDRNUMBER in the
// extract's client, as the SAP specialist named the table and fields
// (po:2026-11-09, A1 [H]). An address has a row per version (NATION blank
// the international one, other values other scripts, which the load
// leaves out) and per validity, DATE_FROM to DATE_TO (YYYYMMDD, normally
// one row 00010101-99991231); the load takes the international row valid
// on the day it migrates the vendor. STREET is the street, HOUSE_NUM1 the
// house number and HOUSE_NUM2 its supplement; many systems hold the house
// number in STREET with HOUSE_NUM1 blank, which is normal. STR_SUPPL1-3
// and LOCATION are further lines of the street.
type ADRC struct {
	ADDRNUMBER string `json:"ADDRNUMBER"`
	DATE_FROM  string `json:"DATE_FROM,omitempty"`
	DATE_TO    string `json:"DATE_TO,omitempty"`
	NATION     string `json:"NATION,omitempty"`
	STREET     string `json:"STREET,omitempty"`
	HOUSE_NUM1 string `json:"HOUSE_NUM1,omitempty"`
	HOUSE_NUM2 string `json:"HOUSE_NUM2,omitempty"`
	STR_SUPPL1 string `json:"STR_SUPPL1,omitempty"`
	STR_SUPPL2 string `json:"STR_SUPPL2,omitempty"`
	STR_SUPPL3 string `json:"STR_SUPPL3,omitempty"`
	LOCATION   string `json:"LOCATION,omitempty"`
	CITY1      string `json:"CITY1,omitempty"`
	POST_CODE1 string `json:"POST_CODE1,omitempty"`
	REGION     string `json:"REGION,omitempty"`
	COUNTRY    string `json:"COUNTRY,omitempty"`
}

// LFB1 - vendor company code data.
type LFB1 struct {
	LIFNR string `json:"LIFNR"`
	BUKRS string `json:"BUKRS"`
	AKONT string `json:"AKONT"` // reconciliation account
	ZTERM string `json:"ZTERM"` // payment terms key
	// ZWELS is the list of the payment methods to be considered (data
	// element DZWELS, CHAR 10): one character per method (ZLSCH). The
	// partner migration loads it as the supplier's methods in the company
	// (ADR-0038). The field and its data element are the ABAP dictionary's
	// as a published mirror shows them
	// (https://leanx.eu/en/sap/table/lfb1.html). The order of its
	// characters is not an order of preference: the payment run tries the
	// methods in the order of its own parameters per company code,
	// restricted to those ZWELS allows (SAP specialist, po:2026-11-09,
	// A4(c), [M], to verify on the pilot system).
	ZWELS string `json:"ZWELS,omitempty"`
}

// LFBK - vendor bank details: the bank country, the bank key ("this may
// be the bank number": a country-specific bank identification) and the
// bank account number (SAP Help, "Defining Business Partner Banks",
// https://help.sap.com/saphelp_46c/helpdata/en/9c/944bb81ca911d2954b00a0c9426c73/content.htm).
type LFBK struct {
	LIFNR string `json:"LIFNR"`
	BANKS string `json:"BANKS"`
	BANKN string `json:"BANKN"`
	// BANKL is the bank key. A Canadian account (BANKS "CA") is loaded
	// only with its bank key in the Canadian Payments Association's
	// electronic routing form, 0 + institution + transit (ADR-0038, T72d),
	// the usual form, or in the paper form transit-institution (12345-001),
	// which legacy data commonly holds (the SAP specialist, po:2026-11-09,
	// A6 [M]); which forms the pilot's system holds is to be profiled
	// before the load.
	BANKL string `json:"BANKL,omitempty"`
	// BKVID is the business partner's bank details ID (BUT0BK-BKVID), which
	// an OData extract reads as A_BusinessPartnerBank's BankIdentification,
	// the entity's key beside the partner; a file extract's LFBK has none.
	// It orders a vendor's accounts so that the one loaded is the same on
	// every run (LoadedBanks). The SAP specialist named the property
	// (po:2026-11-09, A7 [M], to verify in the pilot's $metadata).
	BKVID string `json:"BKVID,omitempty"`
}

// LoadedBanks is each vendor's bank account the load gives the supplier
// as its payments account: the lowest by bank details ID (BKVID) and then
// by LFBK's key (bank country, bank key, account number), never the first
// in extract order, which a paged extract does not fix (coordinator
// 2026-11-17, ERP practice; ADR-0034 As built). Count is the number of
// accounts each vendor has, so that the quality gate can warn of the
// others, which do not load.
func LoadedBanks(e *Extract) (banks map[string]LFBK, count map[string]int) {
	banks, count = map[string]LFBK{}, map[string]int{}
	for _, b := range e.LFBK {
		count[b.LIFNR]++
		if cur, ok := banks[b.LIFNR]; !ok || bankKey(b.BKVID, b.BANKS, b.BANKL, b.BANKN) < bankKey(cur.BKVID, cur.BANKS, cur.BANKL, cur.BANKN) {
			banks[b.LIFNR] = b
		}
	}
	return banks, count
}

// bankKey is the key LoadedBanks and LoadedCustomerBanks order a
// partner's accounts by; the fields are joined by a byte that sorts before
// any character they hold.
func bankKey(bkvid, banks, bankl, bankn string) string {
	return bkvid + "\x00" + banks + "\x00" + bankl + "\x00" + bankn
}

// EKKO - purchasing document header.
type EKKO struct {
	EBELN string `json:"EBELN"`
	BUKRS string `json:"BUKRS"`
	LIFNR string `json:"LIFNR"`
	WAERS string `json:"WAERS"`
	BEDAT string `json:"BEDAT"`
}

// EKPO - purchasing document item, with the G/L account from EKKN joined in as SAKTO.
type EKPO struct {
	EBELN string `json:"EBELN"`
	EBELP string `json:"EBELP"`
	MATNR string `json:"MATNR"`
	TXZ01 string `json:"TXZ01"`
	MENGE string `json:"MENGE"`
	NETPR string `json:"NETPR"`
	PEINH string `json:"PEINH"` // price unit
	SAKTO string `json:"SAKTO"`
}

// MSEG - goods movements (BWART 101 = goods receipt for PO, 102 = reversal).
type MSEG struct {
	MBLNR string `json:"MBLNR"`
	MJAHR string `json:"MJAHR"`
	ZEILE string `json:"ZEILE"`
	BWART string `json:"BWART"`
	EBELN string `json:"EBELN"`
	EBELP string `json:"EBELP"`
	MENGE string `json:"MENGE"`
	BUDAT string `json:"BUDAT"`
}

// RBKP - supplier invoice header (logistics invoice verification).
type RBKP struct {
	BELNR  string `json:"BELNR"`
	GJAHR  string `json:"GJAHR"`
	BUKRS  string `json:"BUKRS"`
	LIFNR  string `json:"LIFNR"`
	XBLNR  string `json:"XBLNR"` // vendor's invoice reference
	BLDAT  string `json:"BLDAT"`
	WAERS  string `json:"WAERS"`
	RMWWR  string `json:"RMWWR"`  // gross amount
	WMWST1 string `json:"WMWST1"` // tax amount
	// RBSTAT "A" = parked, "5" = posted.
	RBSTAT string `json:"RBSTAT"`
	// XRECH is the document's direction (data element XRECH, "Indicator:
	// post invoice"): "X" an invoice, "" a credit memo. It is a pointer
	// because an absent indicator and a credit memo's blank one differ: an
	// extract without it (the OData mapping does not yet carry it) cannot
	// tell an invoice from a credit memo, and the quality gate refuses its
	// parked documents rather than guess (T72b). The field and its values
	// are from the ABAP dictionary as published mirrors show it, still to be
	// confirmed by an SAP specialist on the pilot's release.
	XRECH *string `json:"XRECH,omitempty"`
}

// Indicator is an SAP one-character indicator as the extract holds an
// optional one: XRECH: sap.Indicator("X").
func Indicator(v string) *string { return &v }

// RSEG - supplier invoice item referencing a PO item.
type RSEG struct {
	BELNR string `json:"BELNR"`
	GJAHR string `json:"GJAHR"`
	BUZEI string `json:"BUZEI"`
	EBELN string `json:"EBELN"`
	EBELP string `json:"EBELP"`
	MENGE string `json:"MENGE"`
	WRBTR string `json:"WRBTR"`
	// TBTKZ "X" marks a subsequent debit/credit item: a revaluation of what
	// was invoiced that moves no quantity (SAP Help, "Subsequent
	// Debits/Credits"); "" an ordinary item. SAP keeps the indicator per
	// item, and a document whose items all carry it is a subsequent debit
	// (XRECH "X") or credit (XRECH ""), as SAP Help, "Posting Subsequent
	// Debit/Credits", describes entering one (T72b).
	TBTKZ string `json:"TBTKZ,omitempty"`
}

// StatusNoted is the document status (ACDOCA/BSEG-BSTAT) of a noted item,
// a statistical document such as a down payment request that posts
// nothing to the G/L (the SAP specialist, po:2026-11-09, A14 [H], A15
// [M]). The other values of BSTAT are not read: which of them ACDOCA
// carries on the pilot's release is a question for the specialist
// (docs/migration.md, "What to check on a real SAP system").
const StatusNoted = "S"

// ACDOCA - Universal Journal line item.
type ACDOCA struct {
	// RLDNR is the line's ledger. SAP holds a line once per ledger; a
	// scope migrates its leading ledger's (LeadingLedger, Scope.Ledger),
	// and the migration's quality gate refuses an extract holding lines
	// of others (Extract.OtherLedgers; review:T56h4).
	RLDNR  string `json:"RLDNR"`
	RBUKRS string `json:"RBUKRS"`
	GJAHR  string `json:"GJAHR"`
	BELNR  string `json:"BELNR"`
	DOCLN  string `json:"DOCLN"`
	RACCT  string `json:"RACCT"`
	HSL    string `json:"HSL"` // company code currency, signed: debit positive
	// RWCUR is the line's transaction (document) currency and WSL its
	// amount in it, signed as HSL. SAP names WSL "Amount in Transaction
	// Currency" (SAP KBA 3788925,
	// https://userapps.support.sap.com/sap/support/knowledge/en/3788925);
	// that RWCUR is its currency key, the original transaction currency, is
	// from the ABAP dictionary as published mirrors show it, still to be
	// confirmed by an SAP specialist on the pilot's release. A document
	// whose lines are all in one RWCUR other than the company's posts in
	// it, WSL as each line's amount and HSL kept as its local amount
	// (internal/integration foreignDocuments, ADR-0005 As built); the
	// quality gate refuses an open item without RWCUR (the OData mapping
	// does not carry it yet) rather than assume the company's currency.
	RWCUR string `json:"RWCUR,omitempty"`
	WSL   string `json:"WSL,omitempty"`
	BUDAT string `json:"BUDAT"`
	BLART string `json:"BLART"`
	LIFNR string `json:"LIFNR"`
	// KUNNR is the customer of a line on a customer reconciliation account
	// (SKB1-MITKZ D): an open customer item when SAP has not cleared it,
	// which the migration loads on the customer the run took over from KNA1
	// (V007, ADR-0063 As built V007). S/4HANA fills it on other lines of a
	// customer's document too (a revenue line names its customer), where
	// the load does not read it. That ACDOCA carries it under this name is
	// the ABAP dictionary's as published mirrors show it, still to be
	// confirmed by an SAP specialist on the pilot's release.
	KUNNR string `json:"KUNNR,omitempty"`
	XBLNR string `json:"XBLNR"`
	AUGBL string `json:"AUGBL"` // clearing document, empty if open
	// AUGDT is the clearing date (YYYYMMDD), initial (blank or 00000000)
	// on an open item, and BSTAT the document status, "S" a noted item
	// (such as a down payment request) with no G/L effect, as the SAP
	// specialist confirmed (po:2026-11-09, A3 [H], A15 [M]). Both are
	// optional: the migration's check of open vendor items against their
	// reconciliation account reads an item cleared after its key date as
	// open by AUGDT, and an extract without it as AUGBL says today.
	AUGDT string `json:"AUGDT,omitempty"`
	// AUGGJ is the clearing document's fiscal year, initial (blank or
	// 0000) on an open item (po:2026-11-09, A3 [H]). Optional: a scope
	// reads a line SAP cleared in a later fiscal year as open at its
	// year's end (FilterScope), and an extract without it as AUGBL says
	// today (ADR-0034 As built, items cleared in a later fiscal year).
	AUGGJ string `json:"AUGGJ,omitempty"`
	BSTAT string `json:"BSTAT,omitempty"`
	// UMSKZ is a vendor line's special G/L indicator, "" on an ordinary
	// line; in the standard system "A" marks a general down payment (SAP
	// Help, "Posting Keys and Special G/L Indicators",
	// https://help.sap.com/saphelp_470/helpdata/en/01/a9c6e6455711d182b40000e829fbfe/content.htm),
	// posted to the vendor's alternative reconciliation account
	// (T074). Only A is migrated (T72c, ADR-0037). That ACDOCA carries the
	// vendor line's indicator under this name, as BSEG and BSIK do, is from
	// the ABAP dictionary as published mirrors show it, still to be
	// confirmed by an SAP specialist on the pilot's release.
	UMSKZ string `json:"UMSKZ,omitempty"`
	// MWSKZ is the line's tax code. The load expects a down payment with
	// tax to carry it on its vendor line and on its tax line (T72c), which
	// an SAP specialist is still to confirm. With net display SAP posts
	// the down payment without the tax and the tax to the input tax
	// account; with gross display the down payment includes the tax and a
	// tax clearing account offsets it (SAP Help, "Net or Gross Display of
	// Down Payments",
	// https://help.sap.com/saphelp_46c/helpdata/en/01/a9c838455711d182b40000e829fbfe/content.htm).
	// The platform keeps a down payment net (ADR-0037), so only net
	// display is migrated (the quality gate). The field name is the
	// ABAP dictionary's as published mirrors show it, to be confirmed.
	MWSKZ string `json:"MWSKZ,omitempty"`
	// EBELN and EBELP are the purchase order and item a line belongs to.
	// Goods receipts and invoice receipts of an order valued through GR/IR
	// are offset to SAP's GR/IR clearing account (T030 WRX), which the
	// invoice clears (SAP Help, "Postings at Goods Receipt and Invoice
	// Receipt",
	// https://help.sap.com/saphelp_46C/helpdata/EN/47/60ff6f49f011d1894c0000e829fbbd/content.htm);
	// the load expects every line there to name its order item and takes
	// each item's open position over onto the platform's (T72f). That
	// ACDOCA carries them under these names, as MSEG and RSEG do, and on
	// every GR/IR line, is from the ABAP dictionary as published mirrors
	// show it, still to be confirmed by an SAP specialist on the pilot's
	// release.
	EBELN string `json:"EBELN,omitempty"`
	EBELP string `json:"EBELP,omitempty"`
	// RCNTR, PRCTR and SEGMENT are the line's cost center, profit center
	// and segment, in the master data's internal form (the SAP specialist,
	// po:2026-11-09, A9(a) [H]), and KOKRS its controlling area, blank in a
	// company code without CO active (A9(d) [H]). A documents-mode load
	// posts them on the line as the cost center (CSKS-KOSTL), profit center
	// (CEPC-PRCTR) and segment (FAGL_SEGM-SEGMENT) of the same code, each
	// center the one of the line's company code (RBUKRS) in its area.
	// PRCTR is the profit center SAP derived from the cost center on the
	// posting date, kept after a change of the cost center (A9(b) [M]).
	KOKRS   string `json:"KOKRS,omitempty"`
	RCNTR   string `json:"RCNTR,omitempty"`
	PRCTR   string `json:"PRCTR,omitempty"`
	SEGMENT string `json:"SEGMENT,omitempty"`
	// RASSC is the company ID of the line's trading partner, as the SAP
	// specialist named the field (po:2026-11-09, A2(b) [H]). SAP gives it
	// to a vendor line from the vendor's LFA1-VBUND and does not guarantee
	// it on a document's other lines (A2(c) [M]: lines from materials
	// management, tax, exchange and price difference and cash discount
	// lines, documents with several vendors and lines a user cleared often
	// lack it), so the load posts it on the lines it posts without a
	// supplier (po:2026-11-10), an intercompany document without a vendor
	// line carrying its partner; a vendor line takes its supplier's, and a
	// line SAP left without one its document's vendor line's (ADR-0059
	// §4). The quality gate reports where SAP's lines say something else
	// than the load gives them (internal/integration tradingpartner.go).
	RASSC string `json:"RASSC,omitempty"`
	// ZLSCH is the payment method the item fixes, one character (as
	// T042Z's), blank for none: an item can override its vendor's methods
	// (LFB1-ZWELS) with BSEG/ACDOCA-ZLSCH, which wins over the payment
	// run's order too (the SAP specialist, po:2026-11-09, A4 and A4(c)
	// [M]). The load keeps it with a vendor's open item, which a payment
	// run then pays by that method alone (ADR-0038 As built, a migrated
	// item's fixed payment method). The specialist names the field
	// "BSEG/ACDOCA-ZLSCH"; whether the pilot's ACDOCA carries it on the
	// vendor line, or the extract's converter must take it from BSEG, is
	// to confirm with the SAP specialist (docs/migration.md, "What to
	// check on a real SAP system").
	ZLSCH string `json:"ZLSCH,omitempty"`
	// ZFBDT, ZTERM, ZBD1T, ZBD2T, ZBD3T, ZBD1P and ZBD2P are an open
	// customer item's payment terms as SAP's document holds them (BSEG;
	// V007): the baseline date for the due date calculation, the terms
	// key, the cash discount days 1 and 2 and the net payment terms
	// period, and the cash discount percentages 1 and 2. REBZG is the
	// invoice a credit memo or payment belongs to, "V" for a credit memo
	// due as an invoice. MANST and MADAT are the item's dunning level and
	// last dunning date. The load gives a customer item SAP's net due
	// date from them (customerTerms) and reports the discount and the
	// dunning level it does not hold. The texts are the ABAP dictionary's
	// (BSEG, BSID; secondary source); SAP's DataSource of ACDOCA
	// (0FI_ACDOCA_10) names REBZG but none of the others, so the
	// extract's converter takes them from BSEG, as ZLSCH, to confirm with
	// the SAP specialist (docs/migration.md, "What to check on a real SAP
	// system").
	ZFBDT string `json:"ZFBDT,omitempty"`
	ZTERM string `json:"ZTERM,omitempty"`
	ZBD1T string `json:"ZBD1T,omitempty"`
	ZBD2T string `json:"ZBD2T,omitempty"`
	ZBD3T string `json:"ZBD3T,omitempty"`
	ZBD1P string `json:"ZBD1P,omitempty"`
	ZBD2P string `json:"ZBD2P,omitempty"`
	REBZG string `json:"REBZG,omitempty"`
	MANST string `json:"MANST,omitempty"`
	MADAT string `json:"MADAT,omitempty"`
}

// --- Controlling master data (ADR-0050 §10, T56h) ---
//
// The tables and the fields below are those ADR-0050 §10 lists for the
// migration of cost and profit centers and segments, which it states from
// memory; where a field is not in its list, its comment says so. Every
// name, and what each field is taken to mean here, is pending the SAP
// specialist's confirmation on the pilot's release (docs/migration.md,
// "What to check on a real SAP system").

// CSKS - cost center master data: a cost center (KOSTL) of a controlling
// area (KOKRS), one row per time slice valid from DATAB to DATBI, both
// days included, DATBI 99991231 open-ended. A slice gives the cost center's
// company code (BUKRS), category (KOSAR), person responsible (VERAK),
// profit center (PRCTR), place in the standard hierarchy (KHINR, loaded
// by T56h2) and currency (WAERS), and its locks: actual primary costs
// (BKZKP), actual revenues (BKZER) and plan primary costs (PKZKP), "X" set.
type CSKS struct {
	KOKRS string `json:"KOKRS"`
	KOSTL string `json:"KOSTL"`
	DATAB string `json:"DATAB"`
	DATBI string `json:"DATBI"`
	BUKRS string `json:"BUKRS"`
	KOSAR string `json:"KOSAR"`
	VERAK string `json:"VERAK"`
	PRCTR string `json:"PRCTR,omitempty"`
	KHINR string `json:"KHINR,omitempty"`
	BKZKP string `json:"BKZKP,omitempty"`
	BKZER string `json:"BKZER,omitempty"`
	PKZKP string `json:"PKZKP,omitempty"`
	WAERS string `json:"WAERS,omitempty"`
}

// CSKT - cost center texts: the name (KTEXT) and description (LTEXT) of a
// cost center's slice ending on DATBI, in language SPRAS. KOKRS, KOSTL
// and DATBI as its key are not in ADR-0050's list.
type CSKT struct {
	KOKRS string `json:"KOKRS"`
	KOSTL string `json:"KOSTL"`
	DATBI string `json:"DATBI"`
	SPRAS string `json:"SPRAS"`
	KTEXT string `json:"KTEXT"`
	LTEXT string `json:"LTEXT,omitempty"`
}

// CEPC - profit center master data, one row per time slice as CSKS: its
// segment (SEGMENT), place in the standard hierarchy (KHINR, T56h2) and
// lock (LOCK_IND, "X" locked). KOKRS and the person responsible VERAK are
// not in ADR-0050's list.
type CEPC struct {
	KOKRS    string `json:"KOKRS"`
	PRCTR    string `json:"PRCTR"`
	DATAB    string `json:"DATAB"`
	DATBI    string `json:"DATBI"`
	SEGMENT  string `json:"SEGMENT,omitempty"`
	KHINR    string `json:"KHINR,omitempty"`
	LOCK_IND string `json:"LOCK_IND,omitempty"`
	VERAK    string `json:"VERAK"`
}

// CEPCT - profit center texts, as CSKT. Its fields are not in ADR-0050's
// list.
type CEPCT struct {
	KOKRS string `json:"KOKRS"`
	PRCTR string `json:"PRCTR"`
	DATBI string `json:"DATBI"`
	SPRAS string `json:"SPRAS"`
	KTEXT string `json:"KTEXT"`
	LTEXT string `json:"LTEXT,omitempty"`
}

// CEPCBukrs - CEPC_BUKRS, a profit center's assignment to a company code.
// Its fields are not in ADR-0050's list.
type CEPCBukrs struct {
	KOKRS string `json:"KOKRS"`
	PRCTR string `json:"PRCTR"`
	BUKRS string `json:"BUKRS"`
}

// FAGLSegm - FAGL_SEGM, a segment.
type FAGLSegm struct {
	SEGMENT string `json:"SEGMENT"`
}

// FAGLSegmt - FAGL_SEGMT, a segment's name (NAME) in language LANGU. Its
// fields are not in ADR-0050's list.
type FAGLSegmt struct {
	SEGMENT string `json:"SEGMENT"`
	LANGU   string `json:"LANGU"`
	NAME    string `json:"NAME"`
}

// TKA01 - controlling areas: the standard hierarchy of an area's cost
// centers (KHINR), the set of class 0101 at its top (T56h2). ADR-0050 §10
// names TKA01-KHINR; the table and field are pending the SAP specialist.
type TKA01 struct {
	KOKRS string `json:"KOKRS"`
	KHINR string `json:"KHINR"`
}

// TKA02 - the controlling area KOKRS company code BUKRS is assigned to. A
// company code belongs to exactly one controlling area, and TKA02 names it
// (the SAP specialist, po:2026-11-09, A8 [H]). Read by the configuration
// draft (delivery/sapconfig), which takes a company code's area from it
// rather than from its centers, so a company code without centers has
// one, and by FilterScope, which keeps that area's cost elements. There
// is no released OData API for it (file extract only).
type TKA02 struct {
	BUKRS string `json:"BUKRS"`
	KOKRS string `json:"KOKRS"`
}

// Set classes of the center groups (SETHEADER-SETCLASS): cost center
// groups and profit center groups, whose subclass (SUBCLASS) is the
// controlling area (ADR-0050 §10, pending the SAP specialist).
const (
	SetClassCostCenters   = "0101"
	SetClassProfitCenters = "0106"
)

// SETHEADER - a set: a group of cost centers (class 0101) or profit
// centers (0106) of controlling area SUBCLASS, named SETNAME. ADR-0050 §10
// names the table; its fields are pending the SAP specialist.
type SETHEADER struct {
	SETCLASS string `json:"SETCLASS"`
	SUBCLASS string `json:"SUBCLASS"`
	SETNAME  string `json:"SETNAME"`
}

// SETHEADERT - a set's text (DESCRIPT) in language LANGU. The table is not
// in ADR-0050's list; its fields are pending the SAP specialist.
type SETHEADERT struct {
	SETCLASS string `json:"SETCLASS"`
	SUBCLASS string `json:"SUBCLASS"`
	SETNAME  string `json:"SETNAME"`
	LANGU    string `json:"LANGU"`
	DESCRIPT string `json:"DESCRIPT"`
}

// SETNODE - a set's subset (SUBSETNAME, of class SUBSETCLS and subclass
// SUBSETSCLS) at line LINEID, the lines in order. Its fields are pending
// the SAP specialist.
type SETNODE struct {
	SETCLASS   string `json:"SETCLASS"`
	SUBCLASS   string `json:"SUBCLASS"`
	SETNAME    string `json:"SETNAME"`
	LINEID     string `json:"LINEID"`
	SUBSETCLS  string `json:"SUBSETCLS"`
	SUBSETSCLS string `json:"SUBSETSCLS"`
	SUBSETNAME string `json:"SUBSETNAME"`
}

// SETLEAF - a set's values at line LINEID: centers included (VALSIGN I) or
// excluded (E), one (VALOPTION EQ, VALFROM) or a range (BT, VALFROM to
// VALTO, both included). ADR-0050 §10 names these fields; they are pending
// the SAP specialist.
type SETLEAF struct {
	SETCLASS  string `json:"SETCLASS"`
	SUBCLASS  string `json:"SUBCLASS"`
	SETNAME   string `json:"SETNAME"`
	LINEID    string `json:"LINEID"`
	VALSIGN   string `json:"VALSIGN"`
	VALOPTION string `json:"VALOPTION"`
	VALFROM   string `json:"VALFROM"`
	VALTO     string `json:"VALTO,omitempty"`
}

// CSKB - cost elements of controlling area KOKRS: the G/L account KSTAR's
// cost element category (KATYP: 01 primary costs, 11 and 12 revenues and
// sales deductions, others secondary or statistical, such as 22, 41-43
// and 90; ADR-0050) in its slice valid from DATAB to DATBI (the SAP
// specialist, po:2026-11-09, A12(a), (b) [H]). In S/4HANA it is maintained
// with the G/L account (FS00, from memory). Read only by the configuration
// draft (delivery/sapconfig), which sets the accounts' cost_element from
// the slice valid at the cutover date (A12(d) [M]). DATAB is optional: a
// slice without it is taken to run from the start.
type CSKB struct {
	KOKRS string `json:"KOKRS"`
	KSTAR string `json:"KSTAR"`
	DATAB string `json:"DATAB,omitempty"`
	DATBI string `json:"DATBI"`
	KATYP string `json:"KATYP"`
}

// --- Default account assignments (OKB9; ADR-0050 §10, T56h3) ---
//
// The tables and fields below are those the SAP specialist named
// (PO, 2026-11-09), to be validated in SE11 on the pilot's release: TKA3A
// holds the general automatic account assignment per company code and
// cost element, TKA3C and TKA3P its details by valuation or business area
// and by profit center. SAP keeps no validity dates: a change overwrites
// the row. There is no released OData API for them, so only a file
// extract carries them. Read only by the configuration draft
// (delivery/sapconfig), which notes from them the default_assignments to
// propose once the migration has loaded the cost centers (T56h3).

// TKA3A - automatic account assignment of company code BUKRS and cost
// element (in S/4HANA the G/L account) KSTAR in client MANDT: its
// controlling area KOKRS and the default cost center KOSTL, internal order
// AUFNR or profit center PRCTR. REGEL is the detail indicator (data
// element CO_MASCHK): blank the general assignment of this row; 1 the
// valuation area mandatory (TKA3C by BWKEY); 2 the business area
// mandatory (TKA3C by GSBER); 3 the profit center mandatory (TKA3P by
// PRCTR). With REGEL set, this row's KOSTL, AUFNR and PRCTR are not to be
// taken as a fallback. XGSBER is the business-area assignment priority and
// BSSUBST set finds the profitability segment by substitution.
type TKA3A struct {
	MANDT   string `json:"MANDT"`
	BUKRS   string `json:"BUKRS"`
	KSTAR   string `json:"KSTAR"`
	KOKRS   string `json:"KOKRS"`
	KOSTL   string `json:"KOSTL,omitempty"`
	AUFNR   string `json:"AUFNR,omitempty"`
	PRCTR   string `json:"PRCTR,omitempty"`
	REGEL   string `json:"REGEL,omitempty"`
	XGSBER  string `json:"XGSBER,omitempty"`
	BSSUBST string `json:"BSSUBST,omitempty"`
}

// TKA3C - automatic account assignment by valuation area (BWKEY) and
// business area (GSBER), both keys, a blank one kept as blank: the cost
// center, order or profit center of the posting's areas.
type TKA3C struct {
	MANDT string `json:"MANDT"`
	BUKRS string `json:"BUKRS"`
	KSTAR string `json:"KSTAR"`
	BWKEY string `json:"BWKEY"`
	GSBER string `json:"GSBER"`
	KOKRS string `json:"KOKRS"`
	KOSTL string `json:"KOSTL,omitempty"`
	AUFNR string `json:"AUFNR,omitempty"`
	PRCTR string `json:"PRCTR,omitempty"`
}

// TKA3P - automatic account assignment by profit center (PRCTR, a key):
// the cost center or order of a posting to the profit center. Its fields
// are to be confirmed in SE11.
type TKA3P struct {
	MANDT string `json:"MANDT"`
	BUKRS string `json:"BUKRS"`
	KSTAR string `json:"KSTAR"`
	PRCTR string `json:"PRCTR"`
	KOKRS string `json:"KOKRS"`
	KOSTL string `json:"KOSTL,omitempty"`
	AUFNR string `json:"AUFNR,omitempty"`
}

// --- Customizing (configuration) tables, read by the configuration agent ---

// T052 - payment terms.
type T052 struct {
	ZTERM string `json:"ZTERM"`
	// ZTAG1/ZPRZ1 and ZTAG2/ZPRZ2 are the cash discount tiers (days,
	// percent) and ZTAG3 the net days; a position without a percent holds
	// the net days, so a net-only term has them in ZTAG1.
	ZTAG1 string `json:"ZTAG1"`
	ZPRZ1 string `json:"ZPRZ1,omitempty"`
	ZTAG2 string `json:"ZTAG2,omitempty"`
	ZPRZ2 string `json:"ZPRZ2,omitempty"`
	ZTAG3 string `json:"ZTAG3,omitempty"`
	// ZMONA1-3 and ZFAEL1-3 are additional months and a fixed day of each
	// position ("2% by the 15th of next month"), which the configuration's
	// days cannot hold.
	ZMONA1 string `json:"ZMONA1,omitempty"`
	ZFAEL1 string `json:"ZFAEL1,omitempty"`
	ZMONA2 string `json:"ZMONA2,omitempty"`
	ZFAEL2 string `json:"ZFAEL2,omitempty"`
	ZMONA3 string `json:"ZMONA3,omitempty"`
	ZFAEL3 string `json:"ZFAEL3,omitempty"`
	TEXT1  string `json:"TEXT1"`
}

// T007A - tax codes (flattened with the condition rate and G/L account).
type T007A struct {
	BUKRS string `json:"BUKRS"`
	MWSKZ string `json:"MWSKZ"`
	TEXT1 string `json:"TEXT1"`
	KBETR string `json:"KBETR"` // rate in percent
	KONTS string `json:"KONTS"` // tax account
}

// T030 - automatic account determination (KTOSL transaction key, e.g. VST input tax).
type T030 struct {
	BUKRS string `json:"BUKRS"`
	KTOSL string `json:"KTOSL"`
	KONTS string `json:"KONTS"`
}

// T169G - invoice verification tolerance limits (TOLSL PP = price variance).
type T169G struct {
	BUKRS string `json:"BUKRS"`
	TOLSL string `json:"TOLSL"`
	PROZ  string `json:"PROZ"`  // percent
	WERTO string `json:"WERTO"` // absolute upper limit, company currency
}

// T012K - house bank accounts.
type T012K struct {
	BUKRS string `json:"BUKRS"`
	HBKID string `json:"HBKID"`
	HKONT string `json:"HKONT"` // G/L account of the bank
	IBAN  string `json:"IBAN"`
	SWIFT string `json:"SWIFT"`
	// BANKS and BANKL are the house bank's bank country and bank key and
	// BANKN the account's bank account number, flattened in here as IBAN
	// and SWIFT are. That SAP keeps the first two with the house bank (T012)
	// rather than its account is an assumption to confirm. A house bank has a
	// bank country, a bank key (for Germany the bank number), an account ID
	// and a bank account number, which is the company's account with the
	// bank (SAP Help, "Necessary Customizing for the Electronic Bank
	// Statement",
	// https://help.sap.com/saphelp_46c/helpdata/en/64/20b8398a9111d2bc970060087d1bfc/content.htm).
	// A Canadian account has no IBAN and is taken from these (T72d); the
	// table and field names are the ABAP dictionary's as published mirrors
	// show them, still to be confirmed by an SAP specialist.
	BANKS string `json:"BANKS,omitempty"`
	BANKL string `json:"BANKL,omitempty"`
	BANKN string `json:"BANKN,omitempty"`
	// WAERS is the account's currency key (check table TCURC), which the
	// house bank is generated in: a foreign-currency account in its own
	// currency, not the company's (ADR-0038, T53a). The field, its data
	// element and check table are the ABAP dictionary's as a published
	// mirror shows them (https://leanx.eu/en/sap/table/t012k.html), which
	// the SAP specialist confirmed (po:2026-11-09, A5 [H]). An empty WAERS
	// means no currency was maintained: the configuration draft takes the
	// G/L account's (SKB1 WAERS of HKONT; A5 [M]) and refuses an account
	// neither gives one rather than guess the company's currency.
	WAERS string `json:"WAERS,omitempty"`
	// HKTID is the account's ID under its house bank, which T042I names
	// per payment method and currency: the account a payment run pays
	// from (SAP specialist, po:2026-11-09, A4 [H]: T042I gives "HBKID →
	// HKTID, i.e. which T012K account is used"). An extract without it
	// leaves the configuration draft one account per house bank (ADR-0038
	// As built, a house bank's account by payment method).
	HKTID string `json:"HKTID,omitempty"`
}

// T042Z - payment methods for automatic payment, per country: the
// country key LAND1, the payment method ZLSCH (data element DZLSCH, CHAR 1)
// and its name TEXT1. The methods are set up per country (SAP Help, "Set
// Up Payment Methods per Country for Payment Transactions",
// https://help.sap.com/saphelp_46c/helpdata/en/51/ca2d28e4ded31184080004aca6e0d1/content.htm);
// the configuration draft names a company's method by the T042Z row of the
// company's country (T001 LAND1), which an SAP specialist is to confirm is
// the paying company code's. Fields as the ABAP dictionary's published
// mirror shows them (https://leanx.eu/en/sap/table/t042z.html).
type T042Z struct {
	LAND1 string `json:"LAND1"`
	ZLSCH string `json:"ZLSCH"`
	TEXT1 string `json:"TEXT1"`
}

// T042E - company code-specific specifications for payment methods: the
// methods the paying company code ZBUKR pays by, with the minimum and
// maximum amount of a payment by the method (VONBT, BISBT; CURR), which
// the configuration has no counterpart for. Fields as the ABAP
// dictionary's published mirror shows them
// (https://leanx.eu/en/sap/table/t042e.html).
type T042E struct {
	ZBUKR string `json:"ZBUKR"`
	ZLSCH string `json:"ZLSCH"`
	VONBT string `json:"VONBT,omitempty"`
	BISBT string `json:"BISBT,omitempty"`
}

// T042A - bank selection for the payment program: for paying company code
// ZBUKR, payment method ZLSCH and currency WAERS, the house bank HBKID at
// ranking order RANGF (NUMC 5, "number that sets the ranking order of the
// entries"). The payment program takes the bank by method and currency,
// and an entry without a currency when there is none for the currency; it
// pays from the house bank of the highest priority in the ranking (SAP
// Help, "Selecting the House Bank",
// https://help.sap.com/saphelp_globext607_10/helpdata/en/01/a9bf27455711d182b40000e829fbfe/content.htm).
// Fields as the ABAP dictionary's published mirror shows them
// (https://leanx.eu/en/sap/table/t042a.html), to be confirmed by an SAP
// specialist, as is that a lower RANGF ranks first.
type T042A struct {
	ZBUKR string `json:"ZBUKR"`
	ZLSCH string `json:"ZLSCH"`
	WAERS string `json:"WAERS,omitempty"`
	RANGF string `json:"RANGF"`
	HBKID string `json:"HBKID"`
}

// T042I - account determination for the payment program: for company code
// ZBUKR, house bank HBKID, payment method ZLSCH and currency WAERS, the
// house bank's account (HKTID) and the G/L account posted to, the bank
// subaccount UKONT. The platform credits a house bank's one clearing
// account for every method, so the draft notes a subaccount that differs.
// Fields as the ABAP dictionary's published mirror shows them
// (https://leanx.eu/en/sap/table/t042i.html), to be confirmed by an SAP
// specialist.
type T042I struct {
	ZBUKR string `json:"ZBUKR"`
	HBKID string `json:"HBKID"`
	ZLSCH string `json:"ZLSCH"`
	WAERS string `json:"WAERS,omitempty"`
	HKTID string `json:"HKTID,omitempty"`
	UKONT string `json:"UKONT"`
}

// T074 - alternative reconciliation accounts of special G/L transactions:
// for account type KOART ("K" vendors) and special G/L indicator UMSKZ,
// the special G/L account SKONT that replaces the reconciliation account
// HKONT, flattened per company code as T030 is. SAP "requires a special
// G/L account for each special G/L transaction per chart of accounts",
// defined by account type, special G/L indicator and reconciliation
// account (SAP Help, "Special G/L Accounts",
// https://help.sap.com/saphelp_470/helpdata/en/01/a9c70d455711d182b40000e829fbfe/content.htm).
// It gives the configuration its down_payment
// account (UMSKZ "A"; ADR-0037, T72c). SAP keeps T074 per chart of
// accounts; the table and field names are the ABAP dictionary's as
// published mirrors show them, still to be confirmed by an SAP specialist.
type T074 struct {
	BUKRS string `json:"BUKRS"`
	KOART string `json:"KOART"`
	UMSKZ string `json:"UMSKZ"`
	HKONT string `json:"HKONT"`
	SKONT string `json:"SKONT"`
}

// TCURX - the decimal places of currencies (CURRKEY, CURRDEC), client-wide.
// SAP stores every amount with two decimals and shifts the amount of a
// currency TCURX lists by 2 - CURRDEC: JPY 1,000 (CURRDEC 0) is stored as
// 10.00 and KWD 1.234 (CURRDEC 3) as 12.34. Table exports (SE16N, SE16H,
// raw dumps) write that internal form, which the migration converts with
// this table (the pilot customer questionnaire's D10 planning default,
// po:2026-11-09). CURRDEC is the number as the export writes it ("0",
// "3"). The table and field names are SAP's as the questionnaire names
// the table; the fields, and that a currency TCURX does not list has two
// decimals, are stated from memory and wait for the SAP specialist
// (docs/migration.md).
type TCURX struct {
	CURRKEY string `json:"CURRKEY"`
	CURRDEC string `json:"CURRDEC"`
}

// AGR_DEFINE - roles.
type AGRDefine struct {
	AGR_NAME string `json:"AGR_NAME"`
	TEXT     string `json:"TEXT"`
}

// AGR_TCODES - transactions in a role.
type AGRTcode struct {
	AGR_NAME string `json:"AGR_NAME"`
	TCODE    string `json:"TCODE"`
}

// AGR_USERS - role assignments.
type AGRUser struct {
	AGR_NAME string `json:"AGR_NAME"`
	UNAME    string `json:"UNAME"`
}

// Extract is one consistent snapshot of the tables needed for migration.
type Extract struct {
	T001   []T001   `json:"T001"`
	SKB1   []SKB1   `json:"SKB1"`
	LFA1   []LFA1   `json:"LFA1"`
	ADRC   []ADRC   `json:"ADRC,omitempty"`
	LFB1   []LFB1   `json:"LFB1"`
	LFBK   []LFBK   `json:"LFBK"`
	EKKO   []EKKO   `json:"EKKO"`
	EKPO   []EKPO   `json:"EKPO"`
	MSEG   []MSEG   `json:"MSEG"`
	RBKP   []RBKP   `json:"RBKP"`
	RSEG   []RSEG   `json:"RSEG"`
	ACDOCA []ACDOCA `json:"ACDOCA"`

	CSKS       []CSKS       `json:"CSKS,omitempty"`
	CSKT       []CSKT       `json:"CSKT,omitempty"`
	CEPC       []CEPC       `json:"CEPC,omitempty"`
	CEPCT      []CEPCT      `json:"CEPCT,omitempty"`
	CEPC_BUKRS []CEPCBukrs  `json:"CEPC_BUKRS,omitempty"`
	FAGL_SEGM  []FAGLSegm   `json:"FAGL_SEGM,omitempty"`
	FAGL_SEGMT []FAGLSegmt  `json:"FAGL_SEGMT,omitempty"`
	TKA01      []TKA01      `json:"TKA01,omitempty"`
	TKA02      []TKA02      `json:"TKA02,omitempty"`
	SETHEADER  []SETHEADER  `json:"SETHEADER,omitempty"`
	SETHEADERT []SETHEADERT `json:"SETHEADERT,omitempty"`
	SETNODE    []SETNODE    `json:"SETNODE,omitempty"`
	SETLEAF    []SETLEAF    `json:"SETLEAF,omitempty"`
	CSKB       []CSKB       `json:"CSKB,omitempty"`
	TKA3A      []TKA3A      `json:"TKA3A,omitempty"`
	TKA3C      []TKA3C      `json:"TKA3C,omitempty"`
	TKA3P      []TKA3P      `json:"TKA3P,omitempty"`

	MARA  []MARA  `json:"MARA,omitempty"`
	MAKT  []MAKT  `json:"MAKT,omitempty"`
	MARM  []MARM  `json:"MARM,omitempty"`
	MARC  []MARC  `json:"MARC,omitempty"`
	MARD  []MARD  `json:"MARD,omitempty"`
	MBEW  []MBEW  `json:"MBEW,omitempty"`
	T001W []T001W `json:"T001W,omitempty"`
	T001L []T001L `json:"T001L,omitempty"`

	KNA1 []KNA1 `json:"KNA1,omitempty"`
	KNB1 []KNB1 `json:"KNB1,omitempty"`
	KNB5 []KNB5 `json:"KNB5,omitempty"`
	KNKK []KNKK `json:"KNKK,omitempty"`
	T014 []T014 `json:"T014,omitempty"`
	KNVV []KNVV `json:"KNVV,omitempty"`
	KNVP []KNVP `json:"KNVP,omitempty"`
	KNVK []KNVK `json:"KNVK,omitempty"`
	KNBK []KNBK `json:"KNBK,omitempty"`
	TVKO []TVKO `json:"TVKO,omitempty"`
	ADR6 []ADR6 `json:"ADR6,omitempty"`

	MCH1 []MCH1 `json:"MCH1,omitempty"`
	MCHA []MCHA `json:"MCHA,omitempty"`
	MCHB []MCHB `json:"MCHB,omitempty"`
	EQUI []EQUI `json:"EQUI,omitempty"`
	EQBS []EQBS `json:"EQBS,omitempty"`

	A004 []A004 `json:"A004,omitempty"`
	A005 []A005 `json:"A005,omitempty"`
	A305 []A305 `json:"A305,omitempty"`
	KONP []KONP `json:"KONP,omitempty"`
	KONM []KONM `json:"KONM,omitempty"`
	KONW []KONW `json:"KONW,omitempty"`

	VBAK []VBAK `json:"VBAK,omitempty"`
	VBAP []VBAP `json:"VBAP,omitempty"`
	VBUP []VBUP `json:"VBUP,omitempty"`
	LIPS []LIPS `json:"LIPS,omitempty"`
	VBKD []VBKD `json:"VBKD,omitempty"`
	VBEP []VBEP `json:"VBEP,omitempty"`
	KONV []KONV `json:"KONV,omitempty"`

	T052       []T052      `json:"T052,omitempty"`
	T007A      []T007A     `json:"T007A,omitempty"`
	T030       []T030      `json:"T030,omitempty"`
	T169G      []T169G     `json:"T169G,omitempty"`
	T012K      []T012K     `json:"T012K,omitempty"`
	T074       []T074      `json:"T074,omitempty"`
	T042Z      []T042Z     `json:"T042Z,omitempty"`
	T042E      []T042E     `json:"T042E,omitempty"`
	T042A      []T042A     `json:"T042A,omitempty"`
	T042I      []T042I     `json:"T042I,omitempty"`
	TCURX      []TCURX     `json:"TCURX,omitempty"`
	AGR_DEFINE []AGRDefine `json:"AGR_DEFINE,omitempty"`
	AGR_TCODES []AGRTcode  `json:"AGR_TCODES,omitempty"`
	AGR_USERS  []AGRUser   `json:"AGR_USERS,omitempty"`

	// Ledger is the ledger whose journal lines ACDOCA holds, and
	// OtherLedgers the number of the scope's lines of each other ledger
	// FilterScope left out, by RLDNR (review:T56h4). FilterScope derives
	// both, so an extract file holds neither.
	Ledger       string         `json:"-"`
	OtherLedgers map[string]int `json:"-"`

	// Noted are the scope's noted items (ACDOCA lines with BSTAT S, such
	// as down payment requests), which FilterScope takes out of ACDOCA:
	// SAP posts nothing to the G/L for one (the SAP specialist,
	// po:2026-11-09, A14 [H], A15 [M]), so a migration run neither posts
	// nor counts them and its quality gate reports them (review:batch63).
	// An extract file holds them in ACDOCA, as SAP does.
	Noted []ACDOCA `json:"-"`

	// ClearedEarlier are the documents of earlier fiscal years (every
	// leading ledger line of each, noted items aside) a vendor line of
	// which SAP cleared in the scope's fiscal year (AUGGJ), which
	// FilterScope sets apart: no journal lines of the scope, which an
	// earlier year's run posted, but the counter-items the scope's
	// clearings clear (ADR-0034 As built, items cleared in a later fiscal
	// year). An extract file holds them in ACDOCA, as SAP does.
	ClearedEarlier []ACDOCA `json:"-"`

	// CompanyCodes are the company codes assigned to each company ID
	// (T001-RCOMP, by CompanyID), in company code order, over
	// every company code of the source, the scope's or not: a vendor's
	// trading partner (LFA1-VBUND) is usually a company outside the scope.
	// FilterScope derives it, so an extract file does not hold it.
	CompanyCodes map[string][]string `json:"-"`

	// CreditAreas are the company codes of each credit control area
	// (T001-KKBER), in company code order, over every company code of the
	// source, the scope's or not: a credit limit of an area that spans
	// several company codes covers what the customer owes in all of them
	// (A008). FilterScope derives it, so an extract file does not hold it.
	CreditAreas map[string][]string `json:"-"`

	// NoTradingPartners says the source cannot carry trading partners: an
	// OData extract's mapping has neither LFA1-VBUND nor ACDOCA-RASSC
	// (ODataSource), which the quality gate reports once instead of the
	// run loading intercompany suppliers unlinked without a word.
	NoTradingPartners bool `json:"-"`

	// VendorsWithoutPartner are the vendors (LFA1-LIFNR) of an OData
	// extract that no business partner links to as its supplier, so whose
	// bank accounts it could not read (ODataSource, review:T72d). A file
	// extract's LFBK names its vendor itself and has none.
	VendorsWithoutPartner []string `json:"vendorsWithoutPartner,omitempty"`
}

// Counts returns row counts per table, for logs and reconciliation: the
// tables a migration run reads and the customizing its report has always
// counted. The payment method tables (T042*) are read only by the
// configuration draft (delivery/sapconfig), so a run's report does not
// count them, nor CSKB, TKA02, the default account assignments (TKA3A, TKA3C,
// TKA3P) and the currencies' decimals (TCURX), which the quality gate
// reads to convert amounts. The material master's tables and the plants
// and storage locations (MARA, MAKT, MARM, MARC, MARD, T001W, T001L) are
// counted as the run reads them (S2o), and the valuations (MBEW, S2p);
// so are the customer master's (KNA1, KNB1, KNB5, KNVV, KNVP, KNVK, KNBK,
// TVKO, ADR6; V235), the batches and their stock (MCH1, MCHA, MCHB, S2f5),
// the serial numbers in stock (EQUI, EQBS, S2g4), the credit data
// (KNKK, T014; A008), the sales prices (A004, A005, A305, KONP, KONM,
// KONW; V277) and the open sales orders (VBAK, VBAP, VBUP, LIPS, VBKD,
// VBEP, KONV; V258).
func (e *Extract) Counts() map[string]int {
	return map[string]int{
		"T001": len(e.T001), "SKB1": len(e.SKB1), "LFA1": len(e.LFA1), "ADRC": len(e.ADRC), "LFB1": len(e.LFB1),
		"LFBK": len(e.LFBK), "EKKO": len(e.EKKO), "EKPO": len(e.EKPO), "MSEG": len(e.MSEG),
		"RBKP": len(e.RBKP), "RSEG": len(e.RSEG), "ACDOCA": len(e.ACDOCA),
		"T052": len(e.T052), "T007A": len(e.T007A), "T030": len(e.T030), "T169G": len(e.T169G),
		"T012K": len(e.T012K), "T074": len(e.T074), "AGR_DEFINE": len(e.AGR_DEFINE), "AGR_TCODES": len(e.AGR_TCODES), "AGR_USERS": len(e.AGR_USERS),
		"CSKS": len(e.CSKS), "CSKT": len(e.CSKT), "CEPC": len(e.CEPC), "CEPCT": len(e.CEPCT), "CEPC_BUKRS": len(e.CEPC_BUKRS),
		"FAGL_SEGM": len(e.FAGL_SEGM), "FAGL_SEGMT": len(e.FAGL_SEGMT), "TKA01": len(e.TKA01), "SETHEADER": len(e.SETHEADER),
		"SETHEADERT": len(e.SETHEADERT), "SETNODE": len(e.SETNODE), "SETLEAF": len(e.SETLEAF),
		"MARA": len(e.MARA), "MAKT": len(e.MAKT), "MARM": len(e.MARM), "MARC": len(e.MARC), "MARD": len(e.MARD), "MBEW": len(e.MBEW), "T001W": len(e.T001W), "T001L": len(e.T001L),
		"KNA1": len(e.KNA1), "KNB1": len(e.KNB1), "KNB5": len(e.KNB5), "KNVV": len(e.KNVV), "KNVP": len(e.KNVP), "KNVK": len(e.KNVK),
		"KNBK": len(e.KNBK), "TVKO": len(e.TVKO), "ADR6": len(e.ADR6),
		"MCH1": len(e.MCH1), "MCHA": len(e.MCHA), "MCHB": len(e.MCHB), "EQUI": len(e.EQUI), "EQBS": len(e.EQBS),
		"KNKK": len(e.KNKK), "T014": len(e.T014),
		"A004": len(e.A004), "A005": len(e.A005), "A305": len(e.A305), "KONP": len(e.KONP), "KONM": len(e.KONM), "KONW": len(e.KONW),
		"VBAK": len(e.VBAK), "VBAP": len(e.VBAP), "VBUP": len(e.VBUP), "LIPS": len(e.LIPS), "VBKD": len(e.VBKD), "VBEP": len(e.VBEP), "KONV": len(e.KONV),
	}
}
