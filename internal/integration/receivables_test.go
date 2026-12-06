package integration_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// customerLine is a journal line of company 2000 in EUR of a document of
// 2026 posted on the date, on the account, of the customer when one is
// given.
func customerLine(belnr, docln, date, account, amount, kunnr, xblnr string) sap.ACDOCA {
	return sap.ACDOCA{RLDNR: "0L", RBUKRS: "2000", RWCUR: "EUR", GJAHR: "2026", BELNR: belnr, DOCLN: docln, RACCT: account, HSL: amount, WSL: amount,
		BUDAT: date, BLART: "SA", KUNNR: kunnr, XBLNR: xblnr}
}

// withCustomerItems is withCustomers with customers' documents (V007):
// Kunde Eins's open invoice AR-1 of 119.00 and its invoice AR-2 of 50.00
// paid and cleared; Tiny GmbH's open credit memo CM-1 of 30.00, on the
// partner it shares with its supplier; Gesperrt KG's open invoice AR-3 of
// 40.00, though it is blocked for posting; Kunde Eins's open invoice
// AR-USD of USD 100.00, worth EUR 92.00. SAP's terms (BSEG): AR-1 net 30
// from 10 March; CM-1, a credit memo naming no invoice, due on its
// baseline date 13 March; AR-USD 3% within 10 days, net in 20 from 15
// March, dunned at level 2 on 20 March; AR-3 none.
func withCustomerItems() *sap.Extract {
	x := withCustomers()
	const ar, revenue, bank = "0000120000", "0000520000", "0000100000"
	paid := customerLine("0100000012", "000001", "20260312", ar, "-50.00", kundeEins, "AR-2")
	paid.AUGBL = "0100000012"
	invoice := customerLine("0100000011", "000001", "20260311", ar, "50.00", kundeEins, "AR-2")
	invoice.AUGBL = "0100000012"
	x.ACDOCA = append(x.ACDOCA,
		customerLine("0100000010", "000001", "20260310", ar, "119.00", kundeEins, "AR-1"),
		customerLine("0100000010", "000002", "20260310", revenue, "-119.00", "", "AR-1"),
		invoice, customerLine("0100000011", "000002", "20260311", revenue, "-50.00", "", "AR-2"),
		paid, customerLine("0100000012", "000002", "20260312", bank, "50.00", "", "AR-2"),
		customerLine("0100000013", "000001", "20260313", revenue, "30.00", "", "CM-1"),
		customerLine("0100000013", "000002", "20260313", ar, "-30.00", tinyKunde, "CM-1"),
		customerLine("0100000014", "000001", "20260314", ar, "40.00", gesperrt, "AR-3"),
		customerLine("0100000014", "000002", "20260314", revenue, "-40.00", "", "AR-3"))
	usd := []sap.ACDOCA{customerLine("0100000015", "000001", "20260315", ar, "92.00", kundeEins, "AR-USD"),
		customerLine("0100000015", "000002", "20260315", revenue, "-92.00", "", "AR-USD")}
	usd[0].RWCUR, usd[0].WSL, usd[1].RWCUR, usd[1].WSL = "USD", "100.00", "USD", "-100.00"
	usd[0].ZTERM, usd[0].ZFBDT, usd[0].ZBD1T, usd[0].ZBD1P, usd[0].ZBD2T, usd[0].MANST, usd[0].MADAT = "ZB03", "20260315", "10", "3.000", "20", "2", "20260320"
	x.ACDOCA = append(x.ACDOCA, usd...)
	for i, l := range x.ACDOCA {
		switch {
		case l.KUNNR == "" || l.AUGBL != "":
		case l.XBLNR == "AR-1":
			x.ACDOCA[i].ZTERM, x.ACDOCA[i].ZFBDT, x.ACDOCA[i].ZBD1T = "NT30", "20260310", "30"
		case l.XBLNR == "CM-1":
			x.ACDOCA[i].ZTERM, x.ACDOCA[i].ZFBDT, x.ACDOCA[i].ZBD1T = "NT30", "20260313", "30"
		}
	}
	return x
}

// openCustomerItems are the open items on customer reconciliation
// accounts of the legal entity as "<partner name> <reference> <amount>
// due <net due date>" ("no terms" for an item without), sorted.
func (e env) openCustomerItems(t *testing.T, names map[string]string) []string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/open-items?page_size=100&legal_entity_id="+e.DE.String(), "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		if name, ok := names[fmt.Sprint(m["partner_id"])]; ok {
			due := "no terms"
			if terms, ok := m["payment_terms"].(map[string]any); ok {
				due = fmt.Sprintf("due %v", terms["net_due_date"])
			}
			out = append(out, fmt.Sprintf("%s %v %v %s", name, m["reference"], m["amount"].(map[string]any)["amount"], due))
		}
	}
	slices.Sort(out)
	return out
}

// TestMigratedCustomerItems: a run takes the customers' open items over on
// the customers it took over, the joined customer's on its supplier's
// partner and the blocked customer's before its block is set, each due
// by SAP's terms, its cash discount and dunning level reported; the
// items SAP cleared are cleared; the reconciliation agrees per customer; a
// re-run loads nothing again (V007).
func TestMigratedCustomerItems(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "items.json", withCustomerItems())
	conn := e.connector(t, "items.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	q := quality(got)
	for _, want := range []string{
		"warning ACDOCA 2000/2026/0100000014/000001: the open item of customer " + gesperrt + " has no baseline date (ZFBDT): it is due on its document date",
		"warning ACDOCA 2000/2026/0100000015/000001: the cash discount of the open item of customer " + kundeEins + ` (ZBD1P "3.000", ZBD2P "") is not ` +
			"taken over: it is due net on 2026-04-04",
		"warning ACDOCA 2000/2026/0100000015/000001: dunning level 2 (MANST) of the open item of customer " + kundeEins + `, last dunned on 20260320`,
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	names := map[string]string{}
	for _, n := range []string{"Kunde Eins", "Tiny GmbH", "Gesperrt KG"} {
		names[e.partnerByName(t, n)["id"].(string)] = n
	}
	want := []string{"Gesperrt KG AR-3 40.00 no terms", "Kunde Eins AR-1 119.00 due 2026-04-09", "Kunde Eins AR-USD 100.00 due 2026-04-04",
		"Tiny GmbH CM-1 -30.00 due 2026-03-13"}
	if items := e.openCustomerItems(t, names); !slices.Equal(items, want) {
		t.Errorf("open customer items: got %v, want %v", items, want)
	}
	if blocked := e.partnerByName(t, "Gesperrt KG"); !strings.Contains(fmt.Sprint(blocked), "is_posting_blocked:true") {
		t.Errorf("Gesperrt KG: got %v, want blocked for posting after its items loaded", blocked)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Open receivables total": "221.00 EUR", "Open receivables: customers with differences": "0",
		"Open receivable items": "4", "Open receivable items: customers with differences": "0", "Open receivables in USD total": "100.00 USD",
		"Open receivables in USD: customers with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
	_, again := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if again["status"] != "loaded" {
		t.Fatalf("again: got %v (%v %v), want loaded", again["status"], quality(again), loadIssues(again))
	}
	if items := e.openCustomerItems(t, names); !slices.Equal(items, want) {
		t.Errorf("open customer items after a re-run: got %v, want %v", items, want)
	}
	// An item posted outside the migration is a difference, its customer
	// named by id and name.
	stranger := e.Customer(t, "BP90000098", "Stranger AG")
	e.As(e.Approver).Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-01", "posting_date": "2026-03-01",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "9.00", "currency": "EUR"}, "partner_id": %q},
		{"account_id": %q, "amount": {"amount": "-9.00", "currency": "EUR"}}]}`, e.DE, e.Account(t, "2000", "120000"), stranger, e.Account(t, "2000", "520000")), "")
	_, got = e.act(t, again, "reconcile")
	if diffs := fmt.Sprint(report(got)["diffs"]); got["status"] != "failed" || !strings.Contains(diffs, "partner "+stranger.String()+" (Stranger AG)") {
		t.Errorf("an item posted outside the migration: got %v %s, want failed naming partner %s (Stranger AG)", got["status"], diffs, stranger)
	}
}

// TestMigratedCustomerItemsInBalances: in balances mode the open customer
// items are lines of the opening entry, each on its customer (its
// reference in the line's text, the entry's being the opening's), the
// one in USD a document of its own in its currency as a vendor's is, and
// the cleared ones net away (V007).
func TestMigratedCustomerItemsInBalances(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "items.json", withCustomerItems())
	_, got := e.act(t, e.run(t, e.connector(t, "items.json"), "balances", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	names := map[string]string{}
	for _, n := range []string{"Kunde Eins", "Tiny GmbH", "Gesperrt KG"} {
		names[e.partnerByName(t, n)["id"].(string)] = n
	}
	want := []string{"Gesperrt KG <nil> 40.00 no terms", "Kunde Eins <nil> 119.00 due 2026-04-09", "Kunde Eins AR-USD 100.00 due 2026-04-04",
		"Tiny GmbH <nil> -30.00 due 2026-03-13"}
	if items := e.openCustomerItems(t, names); !slices.Equal(items, want) {
		t.Errorf("open customer items: got %v, want %v", items, want)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
}

// TestCustomerItemQualityGate: a customer line without a customer, of a
// customer not in KNA1, with a special G/L indicator, without one on an
// account no customer names or T074 names, or in a foreign currency without its amount there refuses the run
// naming the line, and so does a customer reconciliation account the
// chart does not hold as one, and so do payment terms that do not parse;
// a payment method an open item fixes, a customer's noted item and a net
// period longer than an item's terms hold are warnings (V007). The lines
// of customers held back or left out refuse it in one finding naming each
// customer with its company and number of lines, cleared ones counted,
// and the run loads nothing (coordinator, 3 Dec 2026).
func TestCustomerItemQualityGate(t *testing.T) {
	e := customerSetup(t)
	x := withCustomerItems()
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "2000", SAKNR: "0000121000", TXT50: "Other receivables", XBILK: "X", MITKZ: "D"})
	line := func(belnr, account, kunnr string) {
		x.ACDOCA = append(x.ACDOCA, customerLine(belnr, "000001", "20260315", account, "10.00", kunnr, "Q"),
			customerLine(belnr, "000002", "20260315", "0000520000", "-10.00", "", "Q"))
	}
	line("0100000020", "0000120000", "")
	line("0100000021", "0000120000", "0000509999")
	line("0100000022", "0000120000", heldBack)
	line("0100000023", "0000120000", geloescht)
	line("0100000033", "0000120000", heldBack)
	line("0100000034", "0000120000", heldBack)
	x.ACDOCA[len(x.ACDOCA)-2].AUGBL = "0100000033" // a cleared line of it counts too
	line("0100000024", "0000120000", kundeEins)
	x.ACDOCA[len(x.ACDOCA)-2].UMSKZ = "W"
	line("0100000025", "0000121000", kundeEins)
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "2000", SAKNR: "0000122000", TXT50: "Bills of exchange", XBILK: "X", MITKZ: "D"})
	x.T074 = append(x.T074, sap.T074{BUKRS: "2000", KOART: "D", UMSKZ: "W", HKONT: "0000120000", SKONT: "0000122000"})
	line("0100000026", "0000122000", kundeEins)
	line("0100000029", "0000120000", kundeEins)
	x.ACDOCA[len(x.ACDOCA)-2].ZFBDT, x.ACDOCA[len(x.ACDOCA)-2].ZBD1T = "20260315", "x"
	line("0100000031", "0000120000", kundeEins)
	x.ACDOCA[len(x.ACDOCA)-2].ZFBDT, x.ACDOCA[len(x.ACDOCA)-2].ZBD1T = "20260315", "400"
	line("0100000032", "0000120000", kundeEins)
	x.ACDOCA[len(x.ACDOCA)-2].ZFBDT, x.ACDOCA[len(x.ACDOCA)-2].ZBD1T = "20260315", "30"
	line("0100000027", "0000120000", kundeEins)
	x.ACDOCA[len(x.ACDOCA)-2].RWCUR, x.ACDOCA[len(x.ACDOCA)-2].WSL, x.ACDOCA[len(x.ACDOCA)-1].RWCUR = "USD", "0.00", "USD"
	request := customerLine("0100000028", "000001", "20260316", "0000120000", "25.00", kundeEins, "REQ-1")
	request.UMSKZ, request.BSTAT = "F", sap.StatusNoted
	x.ACDOCA = append(x.ACDOCA, request)
	x.SKB1[slices.IndexFunc(x.SKB1, func(a sap.SKB1) bool { return a.SAKNR == "0000100000" })].MITKZ = "D"
	x.ACDOCA[slices.IndexFunc(x.ACDOCA, func(l sap.ACDOCA) bool { return l.XBLNR == "AR-1" && l.KUNNR != "" })].ZLSCH = "E"
	write(t, e.dir, "bad.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "bad.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	if loaded, ok := report(got)["loaded"]; ok { // the gate refused the run before its load: nothing changed
		t.Errorf("loaded: got %v, want none", loaded)
	}
	q := quality(got)
	for _, want := range []string{
		"error ACDOCA 2000/2026/0100000020/000001: posting to customer reconciliation account 0000120000 without customer",
		"error ACDOCA 2000/2026/0100000021/000001: customer 0000509999 not in extract",
		"error ACDOCA 2000: the items of customers the run does not take over (the customer master's findings say why) load only on their " +
			"customer, so the run loads nothing: customer " + heldBack + ` "Held Back AG" in company 2000, 3 lines; customer ` + geloescht +
			` "Gelöscht GmbH" in company 2000, 1 line. Correct each customer in SAP`,
		`error ACDOCA 2000/2026/0100000024/000001: special G/L indicator "W" on a customer line is not migrated`,
		"error ACDOCA 2000/2026/0100000025/000001: customer line without a special G/L indicator (UMSKZ) on account 121000, which no customer " +
			"of the company has as its reconciliation account (KNB1-AKONT)",
		"error ACDOCA 2000/2026/0100000026/000001: customer line without a special G/L indicator (UMSKZ) on account 122000, which T074 names " +
			"as a special G/L account",
		"error ACDOCA 2000/2026/0100000027/000001: customer line has no amount in its document currency USD (WSL)",
		`error ACDOCA 2000/2026/0100000029/000001: payment terms of the open item of customer ` + kundeEins + `: ZBD1T: "x" is not a number of days`,
		"warning ACDOCA 2000/2026/0100000032/000001: the open item of customer " + kundeEins + ` has terms key "" (ZTERM), which is no payment terms ` +
			"key: it is due on its document date",
		"warning ACDOCA 2000/2026/0100000031/000001: the net payment period of 400 days of the open item of customer " + kundeEins + " is longer than " +
			"the 365 an item's terms hold: it is due on its document date",
		"warning ACDOCA 2000/2026/0100000028/000001: open noted item (BSTAT S) of customer " + kundeEins + ` with special G/L indicator "F"`,
		"error SKB1 2000/0000100000: account 100000 is a customer reconciliation account on one side only",
		"warning ACDOCA 2000/2026/0100000010/000001: the payment method \"E\" the open item of customer " + kundeEins + " fixes (ZLSCH) is not taken over",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
}

// TestCustomerItemDatabaseFailures loads customers' open items and
// reconciles them, an item posted outside the migration among them, with
// each database statement failing in turn, each call rolled back (V007).
func TestCustomerItemDatabaseFailures(t *testing.T) {
	e := customerSetup(t)
	h := endpoints(e.dir)
	yes := func(int32) error { return nil }
	write(t, e.dir, "items.json", withCustomerItems())
	run := e.run(t, e.connector(t, "items.json"), "documents", false, e.DE.String())
	id := uuid.MustParse(run["id"].(string))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "load", func(ctx context.Context) error {
		_, err := h.StartRun(ctx, id, yes)
		return err
	})
	e.act(t, run, "start")
	stranger := e.Customer(t, "BP90000097", "Stranger AG")
	e.As(e.Approver).Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-01", "posting_date": "2026-03-01",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "9.00", "currency": "EUR"}, "partner_id": %q},
		{"account_id": %q, "amount": {"amount": "-9.00", "currency": "EUR"}}]}`, e.DE, e.Account(t, "2000", "120000"), stranger, e.Account(t, "2000", "520000")), "")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reconcile", func(ctx context.Context) error {
		_, err := h.ReconcileRun(ctx, id, yes)
		return err
	})
}
