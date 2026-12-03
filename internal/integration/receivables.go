package integration

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Customers' open items (V007; ADR-0063 As built V007, docs/migration.md
// §Customers' open items). A journal line on a customer reconciliation
// account (SKB1-MITKZ D) is an item of the customer it names (ACDOCA-KUNNR),
// as a line on a vendor reconciliation account is an item of its vendor,
// and the load takes it over as it takes a vendor's: in documents mode
// each SAP document as a journal entry, the customer line on the partner
// the run took the customer over as (KNA1/<KUNNR>) and SAP's clearings
// recorded; in balances mode each open customer item as a line of the
// opening entry. No tax is posted again: SAP's document carries its tax
// lines as G/L lines, as a vendor invoice's do. What the platform cannot
// hold of an item is refused or reported per record, and the
// reconciliation compares the open receivables per customer, their
// number, and those in a foreign currency in it with SAP's.

// customerLine reports whether a journal line is on a customer
// reconciliation account of its legal entity.
func (t target) customerLine(l sap.ACDOCA) bool {
	return t.charts[l.RBUKRS][sap.Alpha(l.RACCT)].ReconciliationKind == "customer"
}

// partnerLine reports whether a journal line is on a supplier or a
// customer reconciliation account of its legal entity: an item of a
// partner, which the load posts on it, keeps open or clears.
func (t target) partnerLine(l sap.ACDOCA) bool { return t.supplierLine(l) || t.customerLine(l) }

// lineOwner names whose item a line on a reconciliation account of SAP's
// kind (SKB1-MITKZ K or D) is, as the gate's findings name it.
func lineOwner(mitkz string) string {
	if mitkz == "D" {
		return "customer"
	}
	return "vendor"
}

// partnerOf is the partner the load posts a line on: a vendor line's
// supplier, a customer line's customer (the partner its KNA1 reference
// names, its own or the supplier it joined); ok is false for a line on
// no reconciliation account. The quality gate refused a customer line
// whose customer the run does not take over (customerItems).
func (l *loader) partnerOf(line sap.ACDOCA) (id uuid.UUID, ok bool) {
	switch {
	case l.reconciliation(line.RBUKRS, line.RACCT):
		return l.vendors[line.LIFNR], true
	case l.t.customerLine(line):
		return l.refs["KNA1/"+line.KUNNR], true
	}
	return uuid.Nil, false
}

// customerItems checks the lines on customer reconciliation accounts
// (SKB1-MITKZ D): each names a customer (KUNNR) of the extract that the
// run takes over in the line's company, so the item loads on it; a
// special G/L item (a down payment received, a bill of exchange, a
// guarantee) is not migrated, and a line without an indicator on an
// alternative reconciliation account may be one (as specialGL refuses a
// vendor's). A payment method an open item fixes (ZLSCH) is reported: a
// customer item holds none. taken are the customers the run takes over,
// by KUNNR/BUKRS (takenCustomers).
func (q *qualityCheck) customerItems(taken map[string]bool) {
	accounts, special := map[string]bool{}, map[string]bool{}
	for _, c := range q.e.KNB1 {
		accounts[c.BUKRS+"/"+sap.Alpha(c.AKONT)] = true
	}
	for _, r := range q.e.T074 {
		if r.KOART == "D" {
			special[r.BUKRS+"/"+sap.Alpha(r.SKONT)] = true
		}
	}
	known := map[string]sap.KNA1{}
	for _, c := range q.e.KNA1 {
		known[c.KUNNR] = c
	}
	for _, l := range q.e.ACDOCA {
		if q.account[l.RBUKRS+"/"+l.RACCT].MITKZ != "D" {
			continue
		}
		key := documentKey(l) + "/" + l.DOCLN
		if why := customerItemRefusal(l, known, taken, accounts, special); why != "" {
			q.add(SevError, "ACDOCA", key, "%s", why)
		} else if l.AUGBL == "" {
			q.customerItemTerms(l, key)
		}
		if m := strings.TrimSpace(l.ZLSCH); m != "" && l.AUGBL == "" {
			q.add(SevWarning, "ACDOCA", key, "the payment method %q the open item of customer %s fixes (ZLSCH) is not taken over: a customer item "+
				"holds none", m, l.KUNNR)
		}
	}
}

// customerItemRefusal is why a line on a customer reconciliation account
// cannot load, or "".
func customerItemRefusal(l sap.ACDOCA, known map[string]sap.KNA1, taken, accounts, special map[string]bool) string {
	account := l.RBUKRS + "/" + sap.Alpha(l.RACCT)
	c, ok := known[l.KUNNR]
	switch {
	case l.KUNNR == "":
		return "posting to customer reconciliation account " + l.RACCT + " without customer"
	case !ok:
		return "customer " + l.KUNNR + " not in extract"
	case !taken[l.KUNNR+"/"+l.RBUKRS]:
		return "customer " + l.KUNNR + " " + strconv.Quote(c.NAME1) + " is not taken over in company " + l.RBUKRS + " (the customer master's " +
			"findings say why): its items load only on it; correct the customer in SAP, or clear the item there"
	case l.UMSKZ != "":
		return "special G/L indicator " + strconv.Quote(l.UMSKZ) + " on a customer line is not migrated: down payments received, bills of exchange " +
			"and guarantees are not taken over, only a customer's ordinary items (invoices, credit memos, payments)"
	case special[account] || !accounts[account]:
		why := "no customer of the company has as its reconciliation account (KNB1-AKONT)"
		if special[account] {
			why = "T074 names as a special G/L account"
		}
		return "customer line without a special G/L indicator (UMSKZ) on account " + sap.Alpha(l.RACCT) + ", which " + why + ": it may be a " +
			"special G/L item such as a down payment received, which is not loaded as an ordinary receivable; extract UMSKZ, or have an SAP " +
			"specialist confirm the account"
	}
	return ""
}

// takenCustomers are the customers a run takes over, by KUNNR/BUKRS: the
// customer plan's customers in each company code they are set up in.
func takenCustomers(plan []sapCustomer) map[string]bool {
	out := map[string]bool{}
	for _, c := range plan {
		for _, code := range c.codes {
			out[c.kunnr+"/"+code] = true
		}
	}
	return out
}

// receivableLines are the SAP side of the receivables controls of a
// company code as reconciler.journal adds them up: the open ordinary
// customer items per "customer <KUNNR>", their number (not of amount 0),
// and those in a foreign document currency in it, by currency and
// customer. Special G/L items are left out: the quality gate refuses them.
type receivableLines struct {
	open    map[string][]money.Minor
	items   map[string]int
	foreign map[string]map[string][]money.Minor
}

// add adds an open customer line of amount amt in company currency cur.
// A document amount that does not parse is left out: the quality gate
// refused it, and its company code amount shows the difference.
func (r receivableLines) add(t target, l sap.ACDOCA, amt money.Minor, cur string) {
	customer := "customer " + sap.Alpha(l.KUNNR)
	r.open[customer] = append(r.open[customer], amt)
	if amt != 0 {
		r.items[customer]++
	}
	if l.RWCUR == "" || l.RWCUR == cur {
		return
	}
	if doc, err := t.amount(l.WSL, l.RWCUR); err == nil {
		if r.foreign[l.RWCUR] == nil {
			r.foreign[l.RWCUR] = map[string][]money.Minor{}
		}
		r.foreign[l.RWCUR][customer] = append(r.foreign[l.RWCUR][customer], doc)
	}
}

// receivableControls compares the company's open receivables with SAP's
// (V007): per customer in company currency, their number per customer,
// and per foreign document currency in it. Shown when either side has
// any, so a scope without customer items reports as before.
func (rc *reconciler) receivableControls(ctx context.Context, s companyScope, sapSide receivableLines) error {
	sums, counts, err := rc.e.Reports.OpenReceivables(ctx, s.le, int16(rc.t.year))
	if err != nil {
		return err
	}
	foreign, err := rc.e.Reports.OpenForeignReceivables(ctx, s.le, int16(rc.t.year))
	if err != nil {
		return err
	}
	if len(sapSide.open) == 0 && len(sums) == 0 {
		return nil
	}
	platform, items, platformForeign := map[string][]money.Minor{}, map[string]int{}, map[string]map[string][]money.Minor{}
	for id, amt := range sums {
		key, err := rc.customerKey(ctx, s, id)
		if err != nil {
			return err
		}
		platform[key], items[key] = append(platform[key], amt), items[key]+counts[id]
		for cur, v := range foreign[id] {
			if platformForeign[cur] == nil {
				platformForeign[cur] = map[string][]money.Minor{}
			}
			platformForeign[cur][key] = append(platformForeign[cur][key], v)
		}
	}
	rc.compareReceivables(s, "Open receivables", "", s.format,
		rc.totals("ACDOCA", s.cc, sapSide.open, func(c string) string { return "the open items of " + c }),
		rc.totals("platform", s.cc, platform, func(c string) string { return "the platform's open receivables of " + c }))
	rc.receivableItems(s, sapSide.items, items)
	for _, cur := range sortedKeys(unionKeys(sapSide.foreign, platformForeign)) {
		exp := rc.t.exponents[cur]
		rc.compareReceivables(s, "Open receivables in "+cur, cur+" items of ", func(v money.Minor) string { return v.Plain(exp) + " " + cur },
			rc.totals("ACDOCA", s.cc, sapSide.foreign[cur], func(c string) string { return "the open " + cur + " items of " + c }),
			rc.totals("platform", s.cc, platformForeign[cur], func(c string) string { return "the platform's open " + cur + " items of " + c }))
	}
	return nil
}

// compareReceivables records the checks name's total and customers with
// differences, each difference keyed prefix + the customer's key.
func (rc *reconciler) compareReceivables(s companyScope, name, prefix string, format func(money.Minor) string, sapSide, platform map[string]money.Minor) {
	d := diffs(s.cc, sapSide, platform, format)
	for i := range d {
		d[i].Key = prefix + d[i].Key
	}
	rc.rec.Diffs = append(rc.rec.Diffs, d...)
	what := strings.ToLower(name)
	sapTotal := rc.total("ACDOCA", s.cc, "the "+what+" of company "+s.cc, slices.Collect(maps.Values(sapSide)))
	platformTotal := rc.total("platform", s.cc, "the platform's "+what+" of company "+s.cc, slices.Collect(maps.Values(platform)))
	rc.add(s.cc, name+" total", format(sapTotal), format(platformTotal), sapTotal == platformTotal)
	rc.add(s.cc, name+": customers with differences", "0", strconv.Itoa(len(d)), len(d) == 0)
}

// receivableItems compares the number of open customer items per
// customer: a clearing SAP recorded and the platform did not leaves both
// items open, which nets away in the open receivables (as
// openPayableItems counts the vendors').
func (rc *reconciler) receivableItems(s companyScope, sapItems, platform map[string]int) {
	var sapTotal, platformTotal, differ int
	for _, key := range sortedKeys(unionKeys(sapItems, platform)) {
		sapTotal, platformTotal = sapTotal+sapItems[key], platformTotal+platform[key]
		if sapItems[key] != platform[key] {
			differ++
			rc.rec.Diffs = append(rc.rec.Diffs, Diff{CompanyCode: s.cc, Key: "open items of " + key, SAP: strconv.Itoa(sapItems[key]),
				Platform: strconv.Itoa(platform[key])})
		}
	}
	rc.add(s.cc, "Open receivable items", strconv.Itoa(sapTotal), strconv.Itoa(platformTotal), sapTotal == platformTotal)
	rc.add(s.cc, "Open receivable items: customers with differences", "0", strconv.Itoa(differ), differ == 0)
}

// customerKey names a partner with open customer items as the report
// does: by its SAP customer number when a run took the customer over as
// it, else by its id and name.
func (rc *reconciler) customerKey(ctx context.Context, s companyScope, id uuid.UUID) (string, error) {
	if kunnr, ok := rc.customerOf[id]; ok {
		return "customer " + kunnr, nil
	}
	// A partner is never deleted and this one holds open items, so it is
	// found: ok is always true.
	c, _, err := rc.e.Customers.Customer(ctx, id, s.le)
	if err != nil {
		return "", err
	}
	return "partner " + id.String() + " (" + c.Name + ")", nil
}
