package integration

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Customers' credit limits and dunning blocks (A008; ADR-0063 As built
// A008): a customer the run takes over gets, in each company code it is
// set up in, SAP's credit limit of the company code's credit control area
// (KNKK, T001-KKBER) as its credit limit there, and SAP's dunning block
// (KNB5-MANSP) as a block from dunning there until a person releases it,
// with the reason the company configures for SAP's key
// (companies[].dunning.block_reasons). Its payment terms are its company
// data's (KNB1-ZTERM, V235). What the platform's credit and dunning data
// cannot hold is reported against its record and not taken over: a limit
// of an area spanning several company codes (the platform's limit is the
// customer's in one company), in another currency than the company's, or
// checked against another customer's (KNKLI); the risk category and the
// block by credit management; and a block of one dunning area alone.

// plannedLimit is the credit limit a customer takes over in a company
// code: SAP's credit control area (the record's key with the customer),
// the amount in minor units of the company's currency, and the next
// review date, nil for none.
type plannedLimit struct {
	area       string
	amount     money.Minor
	currency   string
	nextReview *time.Time
}

// indexCredit indexes the customers' credit data (KNKK, which the
// extract holds of its customers alone, sap.FilterScope) and dunning data
// (KNB5, which index checked) by customer, refusing a credit record listed
// twice or of a credit control area that no company code names
// (T001-KKBER) or T014 does not list with its currency, and a T014 row
// listed twice.
func (cp *customerPlan) indexCredit(known map[string]bool) {
	cp.knkk, cp.knb5, cp.areaCurrency = map[string][]sap.KNKK{}, map[string][]sap.KNB5{}, map[string]string{}
	for _, a := range cp.e.T014 {
		if _, twice := cp.areaCurrency[a.KKBER]; twice {
			cp.add(SevError, "T014", a.KKBER, "the credit control area is listed twice")
		}
		cp.areaCurrency[a.KKBER] = a.WAERS
	}
	seen := map[string]bool{}
	for _, r := range cp.e.KNKK {
		key := r.KUNNR + "/" + r.KKBER
		_, named := cp.e.CreditAreas[r.KKBER]
		_, listed := cp.areaCurrency[r.KKBER]
		switch {
		case seen[key]:
			cp.add(SevError, "KNKK", key, "the row is listed twice")
		case !named || !listed:
			cp.add(SevError, "KNKK", key, "credit control area %s is not one a company code names (T001-KKBER) with its currency in T014", r.KKBER)
		default:
			seen[key] = true
			cp.knkk[r.KUNNR] = append(cp.knkk[r.KUNNR], r)
		}
	}
	for _, r := range cp.e.KNB5 {
		if known[r.KUNNR] {
			cp.knb5[r.KUNNR] = append(cp.knb5[r.KUNNR], r)
		}
	}
	for _, rs := range cp.knb5 {
		slices.SortFunc(rs, func(a, b sap.KNB5) int { return cmp.Or(cmp.Compare(a.BUKRS, b.BUKRS), cmp.Compare(a.MABER, b.MABER)) })
	}
}

// creditLimits plans the credit limit the customer takes over in each
// company code it is set up in: SAP's of the area the company code alone
// makes up, in the company's currency, checked against the customer's own
// limit. A limit the platform cannot hold is a warning naming its
// record, as are the risk category and the block by credit management;
// an amount or date that does not read is an error, which refuses the
// run, as an open item's terms do (V007).
func (cp *customerPlan) creditLimits(r sap.KNA1, c *sapCustomer) {
	c.limits = map[string]plannedLimit{}
	for _, k := range cp.knkk[r.KUNNR] {
		key := r.KUNNR + "/" + k.KKBER
		if v := strings.TrimSpace(k.CTLPC); v != "" {
			cp.add(SevWarning, "KNKK", key, "risk category %q (KNKK-CTLPC) is not taken over: the platform checks every customer with a credit limit alike", v)
		}
		if k.CRBLB == sap.Yes {
			cp.add(SevWarning, "KNKK", key, "the block by credit management (KNKK-CRBLB) is not taken over: the platform blocks orders, not customers, for credit")
		}
		if cc, ok := cp.limitCompany(r, k, c); ok {
			cp.limit(k, key, cc, c)
		}
	}
}

// limitCompany is the company code whose limit SAP's record becomes: the
// one its credit control area is made up of, where the customer is set up
// in the scope. Any other record is a warning.
func (cp *customerPlan) limitCompany(r sap.KNA1, k sap.KNKK, c *sapCustomer) (string, bool) {
	key := r.KUNNR + "/" + k.KKBER
	codes := cp.e.CreditAreas[k.KKBER]
	if other := strings.TrimSpace(k.KNKLI); other != "" && other != r.KUNNR {
		cp.add(SevWarning, "KNKK", key, "the customer's credit is checked against customer %s's limit (KNKK-KNKLI), which the platform cannot do: "+
			"its credit limit is not taken over", other)
		return "", false
	}
	if len(codes) > 1 {
		cp.add(SevWarning, "KNKK", key, "credit control area %s spans company codes %s: its limit covers what the customer owes in all of them, "+
			"and the platform's limit is the customer's in one company, so it is not taken over; set one per company (createCreditLimit)",
			k.KKBER, strings.Join(codes, ", "))
		return "", false
	}
	cc := codes[0]
	if !slices.Contains(c.codes, cc) {
		cp.add(SevWarning, "KNKK", key, "the customer is not set up in company %s, credit control area %s's: its credit limit is not taken over", cc, k.KKBER)
		return "", false
	}
	if want, got := cp.t.entities[cc].LocalCurrency, cp.areaCurrency[k.KKBER]; got != want {
		cp.add(SevWarning, "KNKK", key, "the credit limit is in %s (T014-WAERS), and a credit limit on the platform is in the company's currency, %s, "+
			"converting nothing: it is not taken over", got, want)
		return "", false
	}
	return cc, true
}

// limit plans the limit of SAP's record in the company code, refusing
// an amount or a review date that does not read.
func (cp *customerPlan) limit(k sap.KNKK, key, cc string, c *sapCustomer) {
	currency := cp.t.entities[cc].LocalCurrency
	amount, err := cp.t.amount(k.KLIMK, currency)
	switch {
	case err != nil:
		cp.add(SevError, "KNKK", key, "the credit limit %q (KNKK-KLIMK) does not read: %v", k.KLIMK, err)
		return
	case amount < 0:
		cp.add(SevError, "KNKK", key, "the credit limit %q (KNKK-KLIMK) is negative", k.KLIMK)
		return
	}
	var next *time.Time
	if !initialDate(k.NXTRV) {
		d, err := sapDate(k.NXTRV)
		if err != nil {
			cp.add(SevError, "KNKK", key, "the next review date (KNKK-NXTRV): %v", err)
			return
		}
		next = &d
	}
	c.limits[cc] = plannedLimit{area: k.KKBER, amount: amount, currency: currency, nextReview: next}
}

// dunningBlocks plans the dunning block the customer takes over in each
// company code it is set up in: SAP's when every dunning area of the
// company's dunning data blocks it (KNB5-MANSP), with the reason the
// company configures for the key of the first, or the key itself, a
// warning; another key of a later area is a warning too. A block of some
// of its dunning areas alone is a warning naming each.
func (cp *customerPlan) dunningBlocks(r sap.KNA1, c *sapCustomer) {
	c.blocks = map[string]string{}
	for _, cc := range c.codes {
		var rows, blocked []sap.KNB5
		for _, d := range cp.knb5[r.KUNNR] {
			if d.BUKRS == cc {
				rows = append(rows, d)
				if strings.TrimSpace(d.MANSP) != "" {
					blocked = append(blocked, d)
				}
			}
		}
		switch {
		case len(blocked) == 0:
		case len(blocked) < len(rows):
			for _, d := range blocked {
				cp.add(SevWarning, "KNB5", d.KUNNR+"/"+d.BUKRS+"/"+d.MABER, "dunning block %q (KNB5-MANSP) of dunning area %q is not taken over: "+
					"the customer is dunned in its other dunning areas of company %s, and the platform blocks a customer in a company as a whole",
					strings.TrimSpace(d.MANSP), d.MABER, cc)
			}
		default:
			c.blocks[cc] = cp.blockReason(blocked)
		}
	}
}

// blockReason is the reason a customer blocked in each of its dunning
// areas of a company is blocked with: the company's for the first area's
// key (companies[].dunning.block_reasons), else the key as SAP gives it,
// a warning; a later area's other key is a warning.
func (cp *customerPlan) blockReason(blocked []sap.KNB5) string {
	first := blocked[0]
	code, key := strings.TrimSpace(first.MANSP), first.KUNNR+"/"+first.BUKRS+"/"+first.MABER
	for _, d := range blocked[1:] {
		if other := strings.TrimSpace(d.MANSP); other != code {
			cp.add(SevWarning, "KNB5", d.KUNNR+"/"+d.BUKRS+"/"+d.MABER, "dunning block %q (KNB5-MANSP) differs from dunning area %q's, %q, "+
				"which the customer's block in company %s takes its reason from", other, first.MABER, code, first.BUKRS)
		}
	}
	if reason, ok := cp.t.blockReasons[first.BUKRS].BlockReason(code); ok {
		return reason
	}
	cp.add(SevWarning, "KNB5", key, "dunning block %q (KNB5-MANSP) has no reason in company %s's configuration (dunning.block_reasons): "+
		"the customer is blocked with SAP's key as its reason", code, first.BUKRS)
	return fmt.Sprintf("Dunning block %s taken over from SAP (KNB5-MANSP)", code)
}
