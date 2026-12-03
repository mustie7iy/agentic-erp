package sap

// The customer master (V235; ADR-0063 As built V235): the general data
// (KNA1), the company code data (KNB1) with its dunning data (KNB5), the
// sales area data (KNVV) with its partner functions (KNVP), the contact
// persons (KNVK), the bank details (KNBK), the sales organizations' company
// codes (TVKO), and the e-mail addresses of the central addresses (ADR6).
// The fields, their data elements and lengths are the ABAP dictionary's as
// a published mirror of it shows them (https://leanx.eu/en/sap/table/kna1.html,
// knb1.html, knb5.html, knvv.html, knvp.html, knvk.html, knbk.html,
// tvko.html), to verify on the pilot system. Only the fields the migration
// maps or reports are carried; an extract file may hold more, which are not
// read. A contact person's and an e-mail address's own values (names,
// addresses) are never read: the platform holds neither, so the migration
// only reports that the customer has them.

// Yes is SAP's value of a flag that is set, as in KNA1-SPERR and STKZN
// ("X"; blank is no).
const Yes = "X"

// KNA1 - customer general data.
type KNA1 struct {
	KUNNR string `json:"KUNNR"`
	NAME1 string `json:"NAME1"`
	// NAME2 continues the name (NAME2_GP, "Name 2").
	NAME2 string `json:"NAME2,omitempty"`
	LAND1 string `json:"LAND1"`
	// STCD1 is tax number 1, STCEG the VAT registration number.
	STCD1 string `json:"STCD1,omitempty"`
	STCEG string `json:"STCEG,omitempty"`
	// SPERR "X" is the central posting block, LOEVM "X" the central
	// deletion flag.
	SPERR string `json:"SPERR,omitempty"`
	LOEVM string `json:"LOEVM,omitempty"`
	// ADRNR is the customer's central address (ADRC ADDRNUMBER), as a
	// vendor's is.
	ADRNR string `json:"ADRNR,omitempty"`
	// LIFNR is the vendor the customer is too ("Account Number of Vendor or
	// Creditor").
	LIFNR string `json:"LIFNR,omitempty"`
	// STKZN "X" says the customer is a natural person.
	STKZN string `json:"STKZN,omitempty"`
	// SPRAS is the language key, one character (data type LANG).
	SPRAS string `json:"SPRAS,omitempty"`
	// VBUND is the company ID of the customer's trading partner, as
	// LFA1-VBUND is a vendor's (data element RASSC).
	VBUND string `json:"VBUND,omitempty"`
	// AUFSD, LIFSD and FAKSD are the central order, delivery and billing
	// blocks.
	AUFSD string `json:"AUFSD,omitempty"`
	LIFSD string `json:"LIFSD,omitempty"`
	FAKSD string `json:"FAKSD,omitempty"`
}

// KNB1 - customer company code data.
type KNB1 struct {
	KUNNR string `json:"KUNNR"`
	BUKRS string `json:"BUKRS"`
	AKONT string `json:"AKONT"` // reconciliation account
	ZTERM string `json:"ZTERM"` // payment terms key
	// ZWELS lists the payment methods to be considered, one character each.
	ZWELS string `json:"ZWELS,omitempty"`
	// SPERR "X" is the company code's posting block, LOEVM "X" its deletion
	// flag.
	SPERR string `json:"SPERR,omitempty"`
	LOEVM string `json:"LOEVM,omitempty"`
}

// KNB5 - customer dunning data per company code and dunning area (MABER).
type KNB5 struct {
	KUNNR string `json:"KUNNR"`
	BUKRS string `json:"BUKRS"`
	MABER string `json:"MABER,omitempty"`
	MANSP string `json:"MANSP,omitempty"` // dunning block
}

// KNVV - customer sales area data: sales organization, distribution
// channel and division.
type KNVV struct {
	KUNNR string `json:"KUNNR"`
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	SPART string `json:"SPART"`
	KONDA string `json:"KONDA,omitempty"` // price group (customer)
	ZTERM string `json:"ZTERM,omitempty"` // terms of payment key
	WAERS string `json:"WAERS,omitempty"` // currency
	INCO1 string `json:"INCO1,omitempty"` // Incoterms part 1
	INCO2 string `json:"INCO2,omitempty"` // Incoterms part 2
	// LOEVM "X" flags the sales area data for deletion; AUFSD, LIFSD and
	// FAKSD are its order, delivery and billing blocks.
	LOEVM string `json:"LOEVM,omitempty"`
	AUFSD string `json:"AUFSD,omitempty"`
	LIFSD string `json:"LIFSD,omitempty"`
	FAKSD string `json:"FAKSD,omitempty"`
}

// Area is the sales area a sales area row is keyed by, VKORG/VTWEG/SPART.
func (r KNVV) Area() string { return r.VKORG + "/" + r.VTWEG + "/" + r.SPART }

// KNVP - customer partner functions per sales area: the partner a function
// (PARVW) names is a customer (KUNN2), a vendor (LIFNR), an employee
// (PERNR) or a contact person (PARNR).
type KNVP struct {
	KUNNR string `json:"KUNNR"`
	VKORG string `json:"VKORG"`
	VTWEG string `json:"VTWEG"`
	SPART string `json:"SPART"`
	PARVW string `json:"PARVW"`
	PARZA string `json:"PARZA,omitempty"`
	KUNN2 string `json:"KUNN2,omitempty"`
	LIFNR string `json:"LIFNR,omitempty"`
	PERNR string `json:"PERNR,omitempty"`
	PARNR string `json:"PARNR,omitempty"`
}

// KNVK - a customer's contact person, by number: the person's name and
// function are not read.
type KNVK struct {
	PARNR string `json:"PARNR"`
	KUNNR string `json:"KUNNR"`
}

// KNBK - customer bank details, as LFBK holds a vendor's.
type KNBK struct {
	KUNNR string `json:"KUNNR"`
	BANKS string `json:"BANKS"`
	BANKN string `json:"BANKN"`
	BANKL string `json:"BANKL,omitempty"`
	BKVID string `json:"BKVID,omitempty"`
}

// TVKO - a sales organization and the company code it belongs to
// (data element VKBUK, "Company code of the sales organization").
type TVKO struct {
	VKORG string `json:"VKORG"`
	BUKRS string `json:"BUKRS"`
}

// ADR6 - an e-mail address of a central address, by its number: the
// address itself is not read.
type ADR6 struct {
	ADDRNUMBER string `json:"ADDRNUMBER"`
	CONSNUMBER string `json:"CONSNUMBER,omitempty"`
}

// LoadedCustomerBanks is each customer's bank account the load gives the
// customer, picked as LoadedBanks picks a vendor's, and the number of
// accounts each customer has.
func LoadedCustomerBanks(e *Extract) (banks map[string]KNBK, count map[string]int) {
	banks, count = map[string]KNBK{}, map[string]int{}
	for _, b := range e.KNBK {
		count[b.KUNNR]++
		if cur, ok := banks[b.KUNNR]; !ok || bankKey(b.BKVID, b.BANKS, b.BANKL, b.BANKN) < bankKey(cur.BKVID, cur.BANKS, cur.BANKL, cur.BANKN) {
			banks[b.KUNNR] = b
		}
	}
	return banks, count
}

// filterCustomers keeps the customers set up in the scope's company codes
// (KNB1) with their general data, dunning data and bank details, the
// scope's sales organizations (TVKO), and those customers' sales area data
// and partner functions in them or in a sales organization TVKO does not
// list, which the quality gate refuses; their contact persons, and the
// e-mail addresses of their central addresses. It returns the customers'
// central addresses, which FilterScope keeps of ADRC beside the vendors'.
func filterCustomers(all, out *Extract, inCC func(string) bool) map[string]bool {
	out.KNB1 = keep(all.KNB1, func(r KNB1) bool { return inCC(r.BUKRS) })
	customers := map[string]bool{}
	for _, r := range out.KNB1 {
		customers[r.KUNNR] = true
	}
	out.KNA1 = keep(all.KNA1, func(r KNA1) bool { return customers[r.KUNNR] })
	out.KNB5 = keep(all.KNB5, func(r KNB5) bool { return inCC(r.BUKRS) && customers[r.KUNNR] })
	out.KNBK = keep(all.KNBK, func(r KNBK) bool { return customers[r.KUNNR] })
	out.KNVK = keep(all.KNVK, func(r KNVK) bool { return customers[r.KUNNR] })
	out.TVKO = keep(all.TVKO, func(r TVKO) bool { return inCC(r.BUKRS) })
	organization := map[string]string{}
	for _, r := range all.TVKO {
		organization[r.VKORG] = r.BUKRS
	}
	inScope := func(vkorg string) bool { cc, ok := organization[vkorg]; return !ok || inCC(cc) }
	out.KNVV = keep(all.KNVV, func(r KNVV) bool { return customers[r.KUNNR] && inScope(r.VKORG) })
	out.KNVP = keep(all.KNVP, func(r KNVP) bool { return customers[r.KUNNR] && inScope(r.VKORG) })
	addresses := map[string]bool{}
	for _, r := range out.KNA1 {
		addresses[r.ADRNR] = r.ADRNR != ""
	}
	out.ADR6 = keep(all.ADR6, func(r ADR6) bool { return addresses[r.ADDRNUMBER] })
	return addresses
}
