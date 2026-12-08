package integration_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sap"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Batch 112 S's cross checks of the customers taken over from SAP (V235)
// with their open items (V007): a migrated item is a customer item as any
// other afterwards, and a customer joined to its supplier keeps both
// sides' items on the one partner, never netted.

// dunningAndBank gives company 2000 the dunning levels 1 from 5 days
// overdue, 2 from 20 and 3 from 40, as collections' tests do, and, as
// receivables' tests do, house bank MAIN's statements posted to 102000
// and its incoming payments to 103000 (ADR-0047), its clearing account
// 100000 open-item managed, an incoming payment and its entry (DZ)
// numbered.
func dunningAndBank(doc *config.Config) {
	de := doc.Company("2000")
	de.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}, {Level: 2, DaysOverdue: 20}, {Level: 3, DaysOverdue: 40}}
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "102000", Name: "Bank - Deutsche Bank", Type: config.Asset},
		config.Account{Number: "103000", Name: "Bank incoming - Deutsche Bank", Type: config.Asset, OpenItems: true})
	for i := range de.ChartOfAccounts {
		if de.ChartOfAccounts[i].Number == "100000" { // the house bank's clearing account
			de.ChartOfAccounts[i].OpenItems = true
		}
	}
	de.HouseBank.MainGLAccount, de.HouseBank.IncomingGLAccount = "102000", "103000"
	for _, y := range fixture.Years() {
		first := int64(100000)
		if y != 2026 { // a range may not repeat another year's numbers (config.RangeRepeats)
			first = 1000000
		}
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dz", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "incoming_payment", FiscalYear: y, Prefix: "IP", First: first, Last: first + 899999})
	}
}

// migratedItems loads withCustomerItems, with more applied to it first,
// in documents mode and answers the partners by name and the run.
func (e env) migratedItems(t *testing.T, more func(*sap.Extract)) (map[string]string, map[string]any) {
	t.Helper()
	x := withCustomerItems()
	more(x)
	write(t, e.dir, "items.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "items.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	ids := map[string]string{}
	for _, n := range []string{"Kunde Eins", "Tiny GmbH", "Gesperrt KG"} {
		ids[n] = e.partnerByName(t, n)["id"].(string)
	}
	return ids, got
}

// openItemOf is the reference the incoming payment names the partner's
// open item with SAP's reference by.
func (e env) openItemOf(t *testing.T, partnerID, reference string) string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/open-items?page_size=100&legal_entity_id="+e.DE.String()+"&partner_id="+partnerID, "", "")
	for _, it := range page["items"].([]any) {
		if m := it.(map[string]any); m["reference"] == reference {
			return fmt.Sprintf(`{"fiscal_year": %v, "journal_entry_id": %q, "line_no": %v}`, m["fiscal_year"], m["journal_entry_id"], m["line_no"])
		}
	}
	t.Fatalf("open item %s of %s: not in %v", reference, partnerID, page["items"])
	return ""
}

// bankReceipt posts a bank statement line of house bank MAIN of company
// 2000 as the payments context posts one matched as incoming: the amount
// on the bank account 102000 against the incoming payments account
// 103000. It returns the receipt's entry.
func (e env) bankReceipt(t *testing.T, amount money.Minor, day time.Time) uuid.UUID {
	t.Helper()
	return e.bankReceiptIn(t, "EUR", amount, day)
}

// bankReceiptIn is bankReceipt in the currency.
func (e env) bankReceiptIn(t *testing.T, currency string, amount money.Minor, day time.Time) uuid.UUID {
	t.Helper()
	post := ledger.Postings{LegalEntities: tenancy.Directory{}, Partners: partner.Postings{}, Numbers: configuration.Numbers{}, TaxReturns: taxfiling.Holds{},
		Settings: configuration.Settings{}}
	text := "Bank statement line 1"
	var entry ledger.Entry
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		entry, err = post.PostBank(ctx, ledger.BankPosting{LegalEntityID: e.DE, DocumentType: "SA", PostingDate: day, Currency: currency,
			BankAccountID: e.Account(t, "2000", "102000"), Amount: amount, CounterAccountID: e.Account(t, "2000", "103000"), HeaderText: &text,
			SourceContext: "payments", SourceDocumentID: uuid.New()})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return entry.ID
}

// TestMigratedCustomerItemsAfterwards (batch 112 S, V235 × V007): the
// customers' items a run took over are customer items as any other: the
// AR aging holds them by SAP's due dates, the account statement (T75p,
// batch 107 F) closes on them per currency, a dunning run proposes them at
// the first level (SAP's dunning level 2 of AR-USD is not taken over, so
// its previous level is none), and an incoming payment
// clears one, which the next aging no longer holds.
func TestMigratedCustomerItemsAfterwards(t *testing.T) {
	e := customerSetupWith(t, dunningAndBank, "collections.dunning.run", "collections.dunning.read", "receivables.invoice.read",
		"receivables.payment.apply")
	// Without Kunde Eins's dunning block in SAP: since A008 a run takes it
	// over and the dunning run leaves the blocked customer's items out
	// (TestMigratedCreditAndDunning), where this test asks how the items
	// themselves are dunned.
	ids, _ := e.migratedItems(t, func(x *sap.Extract) { x.KNB5 = nil })
	aging := func() string {
		page, _ := e.Must(200, "GET", "/v1/receivables-aging?legal_entity_id="+e.DE.String()+"&key_date=2026-06-30", "", "")
		var out []string
		for _, it := range page["items"].([]any) {
			m := it.(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v", m["customer_name"], m["item_count"], m["amount"].(map[string]any)["amount"]))
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	if got, want := aging(), "Gesperrt KG 1 40.00, Kunde Eins 2 211.00, Tiny GmbH 1 -30.00"; got != want {
		t.Errorf("the aging: got %s, want %s", got, want)
	}
	statement, _ := e.Must(200, "GET", "/v1/customer-account-statement?legal_entity_id="+e.DE.String()+"&customer_id="+ids["Kunde Eins"]+
		"&from=2026-03-01&to=2026-06-30", "", "")
	var closing []string
	for _, b := range statement["balances"].([]any) {
		m := b.(map[string]any)
		closing = append(closing, fmt.Sprintf("%v %v", m["currency"], m["closing"].(map[string]any)["amount"]))
	}
	slices.Sort(closing)
	if got, want := strings.Join(closing, ", "), "EUR 119.00, USD 100.00"; got != want {
		t.Errorf("Kunde Eins's account statement's closing balances: got %s, want %s", got, want)
	}
	run, _ := e.Must(201, "POST", "/v1/dunning-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	notices, _ := e.Must(200, "GET", "/v1/dunning-runs/"+run["id"].(string)+"/notices", "", "")
	var proposed []string
	for _, n := range notices["items"].([]any) {
		for _, it := range n.(map[string]any)["items"].([]any) {
			m := it.(map[string]any)
			proposed = append(proposed, fmt.Sprintf("%v %v->%v", m["reference"], m["previous_level"], m["level"]))
		}
	}
	slices.Sort(proposed)
	for _, want := range []string{"AR-1 0->1", "AR-USD 0->1"} {
		if !slices.Contains(proposed, want) {
			t.Errorf("the dunning proposal: got %v, want it to hold %s", proposed, want)
		}
	}
	e.Must(201, "POST", "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "receipt_journal_entry_id": %q,
		"posting_date": "2026-07-01", "items": [%s]}`, e.DE, ids["Kunde Eins"], e.bankReceipt(t, 11900, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)),
		e.openItemOf(t, ids["Kunde Eins"], "AR-1")), "")
	names := map[string]string{ids["Kunde Eins"]: "Kunde Eins"}
	if got, want := e.openCustomerItems(t, names), []string{"Kunde Eins AR-USD 100.00 due 2026-04-04"}; !slices.Equal(got, want) {
		t.Errorf("Kunde Eins's open items after the payment: got %v, want %v", got, want)
	}
}

// TestJoinedCustomerItemsNotNetted (batch 112 S, V235 × V007): Tiny GmbH
// is vendor 0000000001 and customer 0000500002 in SAP, one partner on the
// platform; its open vendor invoice of 80.00 and its open credit memo of
// 30.00 as a customer both load on that partner, each on its own
// reconciliation account and open, neither netted against the other: the
// receivables aging holds the credit alone, the open payables and the
// open receivables each reconcile with SAP's.
func TestJoinedCustomerItemsNotNetted(t *testing.T) {
	e := customerSetupWith(t, func(*config.Config) {}, "receivables.invoice.read")
	ids, run := e.migratedItems(t, func(x *sap.Extract) {
		x.ACDOCA = append(x.ACDOCA,
			sap.ACDOCA{RLDNR: "0L", RBUKRS: "2000", RWCUR: "EUR", GJAHR: "2026", BELNR: "0100000040", DOCLN: "000001", RACCT: "0000520000", HSL: "80.00",
				BUDAT: "20260316", BLART: "RE", XBLNR: "P-2"},
			sap.ACDOCA{RLDNR: "0L", RBUKRS: "2000", RWCUR: "EUR", GJAHR: "2026", BELNR: "0100000040", DOCLN: "000002", RACCT: "0000211000", HSL: "-80.00",
				BUDAT: "20260316", BLART: "RE", LIFNR: "0000000001", XBLNR: "P-2"})
	})
	page, _ := e.Must(200, "GET", "/v1/open-items?page_size=100&legal_entity_id="+e.DE.String()+"&partner_id="+ids["Tiny GmbH"], "", "")
	number := map[string]string{e.Account(t, "2000", "120000").String(): "120000", e.Account(t, "2000", "211000").String(): "211000"}
	var open []string
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		open = append(open, fmt.Sprintf("%v %v on %v", m["reference"], m["amount"].(map[string]any)["amount"], number[m["account_id"].(string)]))
	}
	slices.Sort(open)
	if want := []string{"CM-1 -30.00 on 120000", "P-2 -80.00 on 211000"}; !slices.Equal(open, want) {
		t.Errorf("Tiny GmbH's open items: got %v, want %v", open, want)
	}
	aging, _ := e.Must(200, "GET", "/v1/receivables-aging?legal_entity_id="+e.DE.String()+"&key_date=2026-06-30&customer_id="+ids["Tiny GmbH"], "", "")
	if got := fmt.Sprint(aging["totals"].(map[string]any)["amount"].(map[string]any)["amount"]); got != "-30.00" {
		t.Errorf("Tiny GmbH in the receivables aging: got %s, want -30.00 (its credit alone)", got)
	}
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Open payables total": "-80.00 EUR", "Open receivables total": "221.00 EUR"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
}

// withAdvances is dunningAndBank with company 2000's customer down
// payments (V005, batch 112 F): received on 260000, a liability customer
// reconciliation account, as the customer's special G/L item A, numbered
// AD.
func withAdvances(doc *config.Config) {
	dunningAndBank(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability,
		CustomerReconciliation: true})
	de.AccountDetermination.CustomerDownPayment = "260000"
	for i, y := range fixture.Years() {
		first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
		doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "customer_down_payment", FiscalYear: y,
			Prefix: "AD", First: first, Last: first + 99999})
	}
}

// TestMigratedCustomerAdvance (batch 112 S, V235 x V007 x V005): a
// customer taken over from SAP with its items can be asked for a down
// payment and receive it in a foreign currency, as the customer's special
// G/L item A; the run's later reconciliation still agrees with SAP's,
// whose customer items hold no special G/L item (a run refuses them), so
// the platform's open receivables in USD leave the advance out as its
// local currency totals do. (The trial balance and the debits posted
// differ by the receipt and the advance, as for any posting on the
// platform after the load.)
func TestMigratedCustomerAdvance(t *testing.T) {
	e := customerSetupWith(t, withAdvances, "receivables.down_payment.request", "receivables.payment.apply", "receivables.invoice.read")
	write(t, e.dir, "items.json", withCustomerItems())
	conn := e.connector(t, "items.json")
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	customer := e.partnerByName(t, "Kunde Eins")["id"].(string)
	dp, _ := e.Must(201, "POST", "/v1/customer-down-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, `+
		`"amount": {"amount": "50.00", "currency": "USD"}, "due_date": "2026-04-15"}`, e.DE, customer), "")
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-04-01', 0.9, 'ECB', $2)`, e.Tenant.ID, e.Tenant.Human.ID)
	receipt := e.bankReceiptIn(t, "USD", 5000, time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC))
	received, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:receive", dp["id"]),
		fmt.Sprintf(`{"receipt_journal_entry_id": %q, "posting_date": "2026-04-10"}`, receipt), fmt.Sprintf(`"%v"`, dp["version"]))
	if received["status"] != "received" {
		t.Fatalf("the advance: got %v, want received", received["status"])
	}
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("the second run: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	_, got = e.act(t, got, "reconcile")
	for _, name := range []string{"Open receivables total", "Open receivable items", "Open receivables in USD total",
		"Open receivables in USD: customers with differences"} {
		if c := checkOf(t, got, "2000", name); c["pass"] != true {
			t.Errorf("check %s: got SAP %v, platform %v, want them equal", name, c["sap"], c["platform"])
		}
	}
}
