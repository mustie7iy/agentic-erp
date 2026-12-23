package integration

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// A customer's ship-to, bill-to and payer parties (V230; ADR-0067 As
// built V230): SAP's partner functions WE, RE and RG of the sales areas
// (KNVP) naming customers (KUNN2) are taken over with the customer's
// sales data in their company, once every customer of the run is loaded,
// since a function names another customer. The sold-to (AG) is the
// customer itself; a function naming the customer itself needs nothing,
// since a function the sales data does not name is the customer.

// functionOf is the platform's partner function of SAP's.
var functionOf = map[string]string{"WE": "ship_to", "RE": "bill_to", "RG": "payer"}

// plannedFunctions are the partner functions a customer's sales data in a
// company take over, by SAP number: its ship-to parties, the default
// first, and its bill-to party and payer, "" for the customer itself.
type plannedFunctions struct {
	shipTo        []string
	billTo, payer string
}

// functionKey is the key a partner function's issues are reported under.
func functionKey(f sap.KNVP) string {
	return f.KUNNR + "/" + f.VKORG + "/" + f.VTWEG + "/" + f.SPART + "/" + f.PARVW + "/" + f.PARZA
}

// planFunctions plans, for each customer of the plan, the partner
// functions of its sales data in each company it takes sales data in
// (functionsIn), from the functions of the sales areas those sales data
// keep (byCompany).
func (cp *customerPlan) planFunctions() {
	taken := map[string]*sapCustomer{}
	for i := range cp.customers {
		taken[cp.customers[i].kunnr] = &cp.customers[i]
	}
	rows := map[string][]sap.KNVP{}
	for _, f := range slices.SortedFunc(slices.Values(cp.e.KNVP), func(a, b sap.KNVP) int { return cmp.Compare(functionKey(a), functionKey(b)) }) {
		rows[f.KUNNR] = append(rows[f.KUNNR], f)
	}
	for i := range cp.customers {
		c := &cp.customers[i]
		byCompany := cp.byCompany(c, rows[c.kunnr])
		for _, cc := range sortedKeys(byCompany) {
			if f, ok := cp.functionsIn(c, cc, byCompany[cc], taken); ok {
				if c.functions == nil {
					c.functions = map[string]plannedFunctions{}
				}
				c.functions[cc] = f
			}
		}
	}
}

// namesACustomer reports whether the partner function is one the platform
// holds (functionOf) naming a customer and no vendor, employee or contact
// person.
func namesACustomer(f sap.KNVP) bool {
	_, held := functionOf[f.PARVW]
	return held && strings.TrimSpace(f.KUNN2) != "" && strings.TrimSpace(f.LIFNR+f.PERNR+f.PARNR) == ""
}

// byCompany are the customer's functions naming a customer
// (namesACustomer) by company, from the sales areas its sales data keep.
// One of another sales area is a warning, unless it names the customer
// itself, which needs no row, kept or not.
func (cp *customerPlan) byCompany(c *sapCustomer, rows []sap.KNVP) map[string][]sap.KNVP {
	out := map[string][]sap.KNVP{}
	for _, f := range rows {
		if !namesACustomer(f) {
			continue
		}
		cc, k := cp.sales[f.VKORG], strings.TrimSpace(f.KUNN2)
		_, planned := c.sales[cc]
		switch kept := planned && c.areas[f.VKORG+"/"+f.VTWEG+"/"+f.SPART]; {
		case kept:
			out[cc] = append(out[cc], f)
		case k != c.kunnr:
			cp.add(SevWarning, "KNVP", functionKey(f), "partner function %s names customer %s in a sales area whose sales data are not "+
				"taken over: not taken over", f.PARVW, k)
		}
	}
	return out
}

// functionsIn are the partner functions the customer's sales data in the
// company take over from its sales areas' functions there, false when
// each is the customer itself. A party is a customer this run or an
// earlier one takes over, and a payer one this run sets up in the
// company; a bill-to party or payer is one in all the sales areas. Each
// party left out is a warning, and so is a default ship-to party SAP's
// extract does not mark: the customer itself when it is one, else the
// first.
func (cp *customerPlan) functionsIn(c *sapCustomer, cc string, rows []sap.KNVP, taken map[string]*sapCustomer) (plannedFunctions, bool) {
	parties := map[string][]string{}
	for _, f := range rows {
		k := strings.TrimSpace(f.KUNN2)
		if slices.Contains(parties[f.PARVW], k) || !cp.functionParty(c, cc, f, k, taken) {
			continue
		}
		parties[f.PARVW] = append(parties[f.PARVW], k)
	}
	var out plannedFunctions
	out.billTo = cp.singleParty(c, cc, "RE", parties["RE"])
	out.payer = cp.singleParty(c, cc, "RG", parties["RG"])
	if ship := parties["WE"]; len(ship) > 0 && !slices.Equal(ship, []string{c.kunnr}) {
		if i := slices.Index(ship, c.kunnr); i > 0 {
			ship = append([]string{c.kunnr}, slices.Delete(slices.Clone(ship), i, i+1)...)
		} else if i < 0 {
			cp.add(SevWarning, "KNVP", c.kunnr+"/"+cc, "the ship-to parties (WE) of company %s do not include the customer itself: the first, "+
				"customer %s, is taken over as the default", cc, ship[0])
		}
		out.shipTo = ship
	}
	return out, len(out.shipTo) > 0 || out.billTo != "" || out.payer != ""
}

// functionParty reports whether the customer k a partner function names
// can be taken over, warning when not: the customer itself always; else
// a customer this run takes over, a payer only one it sets up in the
// company, or one an earlier run took over.
func (cp *customerPlan) functionParty(c *sapCustomer, cc string, f sap.KNVP, k string, taken map[string]*sapCustomer) bool {
	other, inRun := taken[k]
	_, earlier := cp.t.customers[k]
	switch {
	case k == c.kunnr:
		return true
	case !inRun && !earlier:
		cp.add(SevWarning, "KNVP", functionKey(f), "partner function %s names customer %s, which neither this run nor an earlier one takes over: "+
			"not taken over", f.PARVW, k)
		return false
	case inRun && f.PARVW == "RG" && !slices.Contains(other.codes, cc):
		cp.add(SevWarning, "KNVP", functionKey(f), "payer %s has no company data in company %s (KNB1), which a payer needs: not taken over, "+
			"and the customer pays its own invoices", k, cc)
		return false
	}
	return true
}

// singleParty is the bill-to party or payer of the customer's sales data
// in the company: the one its sales areas name, "" for the customer
// itself, and "" with a warning when they name several.
func (cp *customerPlan) singleParty(c *sapCustomer, cc, parvw string, parties []string) string {
	switch {
	case len(parties) > 1:
		cp.add(SevWarning, "KNVP", c.kunnr+"/"+cc, "the sales areas of company %s name different %s parties (KNVP-%s %s): none is taken over, "+
			"and the function is the customer itself", cc, functionOf[parvw], parvw, strings.Join(parties, ", "))
		return ""
	case len(parties) == 1 && parties[0] != c.kunnr:
		return parties[0]
	}
	return ""
}

// customerFunctions gives the customers' sales data the partner functions
// the plan takes over (planFunctions), once every customer is loaded.
// One whose customer or party did not load, refused, is left out; a
// refusal of the functions (a party an earlier run took over and that is
// no longer active, or a payer blocked for posting) is a KNVP warning,
// and the customer loads without them. Sales data whose partner
// functions were set before keep them (TakeOverFunctions), so a later
// run changes none.
func (l *loader) customerFunctions(ctx context.Context) error {
	for _, c := range l.customerPlan {
		self, loaded := l.refs["KNA1/"+c.kunnr]
		for i, code := range c.codes {
			f, planned := c.functions[code]
			if !loaded || !planned {
				continue
			}
			shipTo, billTo, payer, ok := l.functionParties(f)
			if !ok {
				continue
			}
			le := c.companies[i].LegalEntityID
			if err := l.warnStep(ctx, "KNVP", c.kunnr+"/"+code, "the partner functions are not taken over", func() error {
				return l.e.Sales.TakeOverFunctions(ctx, le, self, shipTo, billTo, payer)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// functionParties are the planned functions' parties as the run loaded
// them, false when one did not load.
func (l *loader) functionParties(f plannedFunctions) (shipTo []uuid.UUID, billTo, payer *uuid.UUID, ok bool) {
	for _, k := range f.shipTo {
		id, loaded := l.refs["KNA1/"+k]
		if !loaded {
			return nil, nil, nil, false
		}
		shipTo = append(shipTo, id)
	}
	one := func(k string) (*uuid.UUID, bool) {
		if k == "" {
			return nil, true
		}
		id, loaded := l.refs["KNA1/"+k]
		return &id, loaded
	}
	billTo, okBill := one(f.billTo)
	payer, okPayer := one(f.payer)
	return shipTo, billTo, payer, okBill && okPayer
}
