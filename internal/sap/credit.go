package sap

import "slices"

// Customers' credit data (A008; ADR-0063 As built A008): classic FI-AR
// credit management's credit limits per customer and credit control area
// (KNKK) and the credit control areas with their currency (T014), each
// company code naming its area (T001-KKBER). The fields, their data
// elements and lengths are the ABAP dictionary's as a published mirror of
// it shows them (https://leanx.eu/en/sap/table/knkk.html, t014.html), to
// verify on the pilot's system. On S/4HANA with SAP Credit Management
// (FIN-FSCM-CR) the limits are the business partner's per credit segment
// (UKMBP_CMS_SGM: PARTNER, CREDIT_SGMNT, CREDIT_LIMIT, LIMIT_VALID_DATE,
// XBLOCKED; UKMBP_CMS: RISK_CLASS): an extract's converter carries them in
// this same shape, the customer the partner is for as KUNNR, the segment
// as KKBER (and in T014 with the segment's currency and in T001-KKBER for
// the company codes assigned to it), CREDIT_LIMIT as KLIMK, RISK_CLASS as
// CTLPC and XBLOCKED as CRBLB; LIMIT_VALID_DATE has no field here.

// KNKK - a customer's credit management data in a credit control area.
type KNKK struct {
	KUNNR string `json:"KUNNR"`
	KKBER string `json:"KKBER"`
	// KLIMK is the customer's credit limit (data element KLIMK, CURR 15,2)
	// in the credit control area's currency (T014-WAERS).
	KLIMK string `json:"KLIMK"`
	// KNKLI is the customer whose limit the customer's credit is checked
	// against ("Customer's account number with credit limit reference"),
	// itself or blank as a rule.
	KNKLI string `json:"KNKLI,omitempty"`
	// CTLPC is the risk category (CTLPC_CM, check table T691A), CRBLB "X"
	// the block by credit management (CRBLB_CM) and NXTRV the next internal
	// review date (NXTRV_CM, YYYYMMDD).
	CTLPC string `json:"CTLPC,omitempty"`
	CRBLB string `json:"CRBLB,omitempty"`
	NXTRV string `json:"NXTRV,omitempty"`
}

// T014 - a credit control area and its currency (WAERS), which the
// customers' credit limits there are in.
type T014 struct {
	KKBER string `json:"KKBER"`
	WAERS string `json:"WAERS"`
}

// creditAreas are the company codes of each credit control area
// (T001-KKBER), by area: nil when no company code names one.
func creditAreas(companies []T001) map[string][]string {
	var out map[string][]string
	for _, c := range companies {
		if c.KKBER == "" {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		if !slices.Contains(out[c.KKBER], c.BUKRS) {
			out[c.KKBER] = append(out[c.KKBER], c.BUKRS)
			slices.Sort(out[c.KKBER])
		}
	}
	return out
}

// filterCredit keeps every company code's credit control area
// (CreditAreas), the areas of the scope's company codes (T014) and the
// credit data of the customers the scope keeps there, and in areas no
// company code names, which the quality gate refuses.
func filterCredit(all, out *Extract, inCC func(string) bool) {
	out.CreditAreas = creditAreas(all.T001)
	areas := map[string]bool{}
	for _, c := range all.T001 {
		if c.KKBER != "" && inCC(c.BUKRS) {
			areas[c.KKBER] = true
		}
	}
	customers := map[string]bool{}
	for _, r := range out.KNA1 {
		customers[r.KUNNR] = true
	}
	out.T014 = keep(all.T014, func(r T014) bool { return areas[r.KKBER] })
	out.KNKK = keep(all.KNKK, func(r KNKK) bool {
		_, named := out.CreditAreas[r.KKBER]
		return customers[r.KUNNR] && (areas[r.KKBER] || !named)
	})
}
