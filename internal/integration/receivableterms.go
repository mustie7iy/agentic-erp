package integration

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// A customer item's due date (V007; ADR-0063 As built V007). SAP keeps an
// item's payment terms with it (BSEG ZFBDT, ZTERM, ZBD1T to ZBD3T) and
// derives its net due date from them (function module NET_DUE_DATE_GET):
// the baseline date plus the net payment period, the last of the three
// periods the terms give; a credit memo that names no invoice (REBZG
// blank) is due on its baseline date (SAP KBA 3683110). The load posts a
// customer item with that date as terms of its own (ledger.PostingLine
// Terms), so the AR aging, dunning and the collection worklist age it as
// SAP does; an item SAP gives no baseline date is due on its document
// date, the ledger's rule for an item without terms (ADR-0063 "Items
// without payment terms"). A cash discount the terms still grant and the
// item's dunning level (MANST, MADAT) are not taken over, and reported.

// maxNetDays is the longest net payment period an item's terms hold
// (ledger.open_item_terms).
const maxNetDays = 365

// customerTerms are the terms SAP gives a customer item, nil when it
// gives no baseline date (ZFBDT); credit says the item is a credit (SAP
// SHKZG H). An error names the field SAP's value is not one of.
func customerTerms(l sap.ACDOCA, credit bool) (*ledger.ItemTerms, error) {
	if initialDate(l.ZFBDT) {
		return nil, nil
	}
	baseline, err := sapDate(l.ZFBDT)
	if err != nil {
		return nil, fmt.Errorf("baseline date (ZFBDT): %w", err)
	}
	terms := &ledger.ItemTerms{PaymentTermCode: strings.TrimSpace(l.ZTERM), BaselineDate: baseline}
	if credit && strings.TrimSpace(l.REBZG) == "" {
		return terms, nil
	}
	for _, f := range []struct{ name, value string }{{"ZBD3T", l.ZBD3T}, {"ZBD2T", l.ZBD2T}, {"ZBD1T", l.ZBD1T}} {
		days, err := termDays(f.value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		if days > 0 {
			terms.NetDays = days
			return terms, nil
		}
	}
	return terms, nil
}

// termDays reads a number of days of SAP's terms, blank for none.
func termDays(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 0 {
		return 0, fmt.Errorf("%q is not a number of days", raw)
	}
	return days, nil
}

// initialDate reports whether an SAP date is blank or SAP's initial
// value, 00000000: no date.
func initialDate(raw string) bool { return strings.Trim(raw, "0 ") == "" }

// loadableTerms are the terms the load posts a customer item with: SAP's,
// unless it gives none, their period is longer than an item's terms hold,
// their key is no payment terms key or a value does not parse (which the
// quality gate reported), when the item is due on its document date.
func loadableTerms(l sap.ACDOCA, credit bool) *ledger.ItemTerms {
	terms, err := customerTerms(l, credit)
	if err != nil || terms == nil || terms.NetDays > maxNetDays || !config.ValidPaymentTermKey(terms.PaymentTermCode) {
		return nil
	}
	return terms
}

// itemTerms gives a customer line the terms SAP gave its item.
func (l *loader) itemTerms(pl *ledger.PostingLine, line sap.ACDOCA) {
	if l.t.customerLine(line) {
		pl.Terms = loadableTerms(line, pl.Amount < 0)
	}
}

// customerItemTerms checks an open customer item's terms: a value that
// does not parse refuses the run; an item without a baseline date, with a
// net payment period longer than an item's terms hold, with a cash
// discount, or dunned in SAP is reported, as it loads without what the
// platform does not hold.
func (q *qualityCheck) customerItemTerms(l sap.ACDOCA, key string) {
	amt, _ := q.t.amount(l.HSL, q.currency[l.RBUKRS]) // journalLine refused one that does not parse
	terms, err := customerTerms(l, amt < 0)
	switch {
	case err != nil:
		q.add(SevError, "ACDOCA", key, "payment terms of the open item of customer %s: %v", l.KUNNR, err)
		return
	case terms == nil:
		q.add(SevWarning, "ACDOCA", key, "the open item of customer %s has no baseline date (ZFBDT): it is due on its document date", l.KUNNR)
	case terms.NetDays > maxNetDays:
		q.add(SevWarning, "ACDOCA", key, "the net payment period of %d days of the open item of customer %s is longer than the %d an item's terms "+
			"hold: it is due on its document date", terms.NetDays, l.KUNNR, maxNetDays)
	case !config.ValidPaymentTermKey(terms.PaymentTermCode):
		q.add(SevWarning, "ACDOCA", key, "the open item of customer %s has terms key %q (ZTERM), which is no payment terms key: it is due on its "+
			"document date", l.KUNNR, terms.PaymentTermCode)
	case grantsDiscount(l):
		q.add(SevWarning, "ACDOCA", key, "the cash discount of the open item of customer %s (ZBD1P %q, ZBD2P %q) is not taken over: it is due net "+
			"on %s", l.KUNNR, strings.TrimSpace(l.ZBD1P), strings.TrimSpace(l.ZBD2P), terms.NetDueDate().Format("2006-01-02"))
	}
	if level := strings.TrimLeft(strings.TrimSpace(l.MANST), "0"); level != "" {
		dunned := "never"
		if !initialDate(l.MADAT) {
			dunned = strings.TrimSpace(l.MADAT)
		}
		q.add(SevWarning, "ACDOCA", key, "dunning level %s (MANST) of the open item of customer %s, last dunned on %s (MADAT), is not taken over: "+
			"the platform's dunning runs give an item its level", level, l.KUNNR, dunned)
	}
}

// grantsDiscount reports whether SAP's terms of an item give a cash
// discount percentage other than zero.
func grantsDiscount(l sap.ACDOCA) bool {
	for _, p := range []string{l.ZBD1P, l.ZBD2P} {
		if strings.Trim(p, " 0.") != "" {
			return true
		}
	}
	return false
}
