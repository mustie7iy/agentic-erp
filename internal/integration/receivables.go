package integration

import (
	"context"
	"fmt"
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
	held := heldCustomerItems{}
	for _, l := range q.e.ACDOCA {
		if q.account[l.RBUKRS+"/"+l.RACCT].MITKZ != "D" {
			continue
		}
		key := documentKey(l) + "/" + l.DOCLN
		if c, ok := known[l.KUNNR]; ok && !taken[l.KUNNR+"/"+l.RBUKRS] {
			held.add(l.RBUKRS, c)
			continue
		}
		if why := customerItemRefusal(l, known, accounts, special); why != "" {
			q.add(SevError, "ACDOCA", key, "%s", why)
		} else if l.AUGBL == "" {
			q.customerItemTerms(l, key)
		}
		if m := strings.TrimSpace(l.ZLSCH); m != "" && l.AUGBL == "" {
			q.add(SevWarning, "ACDOCA", key, "the payment method %q the open item of customer %s fixes (ZLSCH) is not taken over: a customer item "+
				"holds none", m, l.KUNNR)
		}
	}
	if len(held) > 0 {
		q.add(SevError, "ACDOCA", strings.Join(slices.Sorted(maps.Keys(held)), ","), "%s", held)
	}
}

// heldCustomerItems counts the lines of customers the run does not take
// over (held back or left out of the customer master), by company code
// and customer, so that one finding, keyed by the company codes, names
// them all: the run loads none
// of them, since holding their items back alone would leave the
// receivables reconciliation account short of SAP's balance without a
// person deciding (coordinator, 3 Dec 2026; ADR-0063 As built V007).
type heldCustomerItems map[string]map[string]*heldCustomer

type heldCustomer struct {
	name  string
	lines int
}

func (h heldCustomerItems) add(company string, c sap.KNA1) {
	if h[company] == nil {
		h[company] = map[string]*heldCustomer{}
	}
	if h[company][c.KUNNR] == nil {
		h[company][c.KUNNR] = &heldCustomer{name: c.NAME1}
	}
	h[company][c.KUNNR].lines++
}

// String is the finding: every customer with its number of lines, by
// company code and customer number, and what the person does next.
func (h heldCustomerItems) String() string {
	var b strings.Builder
	b.WriteString("the items of customers the run does not take over (the customer master's findings say why) load only on " +
		"their customer, so the run loads nothing: ")
	for i, cc := range slices.Sorted(maps.Keys(h)) {
		for j, kunnr := range slices.Sorted(maps.Keys(h[cc])) {
			if i+j > 0 {
				b.WriteString("; ")
			}
			c := h[cc][kunnr]
			fmt.Fprintf(&b, "customer %s %s in company %s, %d line", kunnr, strconv.Quote(c.name), cc, c.lines)
			if c.lines != 1 {
				b.WriteString("s")
			}
		}
	}
	b.WriteString(". Correct each customer in SAP, or the configuration its findings name (its payment terms, price group), and run again")
	return b.String()
}

// customerItemRefusal is why a line on a customer reconciliation account
// of a customer the run takes over, or of none, cannot load, or "".
func customerItemRefusal(l sap.ACDOCA, known map[string]sap.KNA1, accounts, special map[string]bool) string {
	account := l.RBUKRS + "/" + sap.Alpha(l.RACCT)
	_, ok := known[l.KUNNR]
	switch {
	case l.KUNNR == "":
		return "posting to customer reconciliation account " + l.RACCT + " without customer"
	case !ok:
		return "customer " + l.KUNNR + " not in extract"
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
// any says the company's journal has customer items, open or cleared.
type receivableLines struct {
	any     bool
	open    map[string][]money.Minor
	items   map[string]int
	foreign map[string]map[string][]money.Minor
}

// add adds a journal line of the company of amount amt in its currency
// when it is an open ordinary item on a customer reconciliation account,
// and marks any for every ordinary customer item, open or cleared.
// A document amount that does not parse is left out: the quality gate
// refused it, and its company code amount shows the difference.
func (r *receivableLines) add(rc *reconciler, s companyScope, l sap.ACDOCA, amt money.Minor) {
	if l.KUNNR == "" || l.UMSKZ != "" || !rc.customerAccounts[s.cc+"/"+l.RACCT] {
		return
	}
	r.any = true
	if l.AUGBL != "" {
		return
	}
	customer := "customer " + sap.Alpha(l.KUNNR)
	r.open[customer] = append(r.open[customer], amt)
	if amt != 0 {
		r.items[customer]++
	}
	if l.RWCUR == "" || l.RWCUR == s.cur {
		return
	}
	if doc, err := rc.t.amount(l.WSL, l.RWCUR); err == nil {
		if r.foreign[l.RWCUR] == nil {
			r.foreign[l.RWCUR] = map[string][]money.Minor{}
		}
		r.foreign[l.RWCUR][customer] = append(r.foreign[l.RWCUR][customer], doc)
	}
}

// receivableControls compares the company's open receivables with SAP's
// (V007) as the open payables are compared: per customer in company
// currency, their number per customer, and per foreign document currency
// in it. Shown when SAP's journal or the platform has customer items, so
// a scope without any reports as before, and one whose items were all
// cleared (a delta run's payments) shows them at zero.
func (rc *reconciler) receivableControls(ctx context.Context, s companyScope, sapSide receivableLines) error {
	sums, counts, err := rc.e.Reports.OpenReceivables(ctx, s.le, int16(rc.t.year))
	if err != nil {
		return err
	}
	foreign, err := rc.e.Reports.OpenForeignReceivables(ctx, s.le, int16(rc.t.year))
	if err != nil {
		return err
	}
	if !sapSide.any && len(sums) == 0 {
		return nil
	}
	p := rc.customerParty()
	sapOpen := rc.totals("ACDOCA", s.cc, sapSide.open, func(c string) string { return "the open items of " + c })
	if err := rc.openItems(ctx, s, p, "Open receivables", "", sapOpen, sums); err != nil {
		return err
	}
	if err := rc.countItems(ctx, s, p, "Open receivable items", sapSide.items, counts); err != nil {
		return err
	}
	return rc.foreignByParty(ctx, s, p, "Open receivables", sapSide.foreign, foreign)
}
