package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// reportComponents are the reports' components (T73j), with the variants
// their branches need.
func reportComponents() map[string]templ.Component {
	r := refusal()
	m := Money{Amount: "-119.00", Currency: "EUR"}
	filters := LedgerFilters{Action: TrialBalancePath, Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		Ledgers: []Option{{Value: "l1", Text: "0L"}}, Compare: []Option{{Value: "l2", Text: "2L"}}, Year: "26", YearError: i18n.PeriodYearInvalid,
		Period: "17", PeriodError: i18n.ReportPeriodInvalid}
	items := ItemFilters{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Accounts: []Option{{Value: "a1", Text: "211000"}}, Supplier: "BP1",
		SupplierError: i18n.OpenItemsSupplierUnknown, Suppliers: true, KeyDate: "2026-04-15"}
	return map[string]templ.Component{
		"Reports":        Reports(signedIn(), ReportLinks{TrialBalance: "/t", OpenItems: "/o", GRIR: "/g", LedgerRecon: "/l", Banks: []HouseBank{{Code: "MAIN"}, {Code: "OLD", Inactive: true}}, Audit: true}),
		"reports unread": reportsPage(ReportLinks{BanksUnread: true}),
		"reports none":   reportsPage(ReportLinks{}),
		"TrialBalance": TrialBalance(signedIn(), TrialBalancePage{Filters: filters, Rows: []BalanceRow{{Account: "211000", Entries: "/e", Period: 3, Currency: "EUR",
			Debit: m, Credit: m, DebitLC: m, CreditLC: m}}, More: "/more", CSV: "/x.csv"}),
		"trial balance plain":   trialBalancePage(TrialBalancePage{Filters: LedgerFilters{Action: LedgerReconPath}, Rows: []BalanceRow{{Account: "a"}}}),
		"trial balance invalid": trialBalancePage(TrialBalancePage{Invalid: true}),
		"trial balance refused": trialBalancePage(TrialBalancePage{Refusal: &r}),
		"trial balance empty":   trialBalancePage(TrialBalancePage{}),
		"OpenItems": OpenItems(signedIn(), OpenItemsPage{Filters: items, Supplier: "BP1 Supplier", Aging: []AgingRow{
			{Bucket: Label{Key: i18n.AgingNotDue}, Currency: "EUR", Items: 1, Amount: m}, {Bucket: Label{Key: i18n.AgingOverdue}, From: 1, To: 30, Items: 2},
			{Bucket: Label{Key: i18n.AgingOverdue}, From: 91, Items: 3}, {Bucket: Label{Key: i18n.AgingNoDue}}, {Bucket: Label{Raw: "disputed"}}},
			Rows: []OpenItemRow{{Entry: "/journal/entries/1", Number: "5100000123", Partner: "BP1", Reference: "INV-1", Posting: day, Due: &day, Discount: &day,
				Overdue: 6, DownPay: true, Amount: m, AmountLC: m}, {Number: "2"}}, More: "/more", CSV: "/x.csv"}),
		"open items invalid": openItemsPage(OpenItemsPage{Invalid: true}),
		"open items refused": openItemsPage(OpenItemsPage{Filters: ItemFilters{Supplier: "BP1", SupplierError: i18n.EntryLookupRefused}, Refusal: &r}),
		"open items empty":   openItemsPage(OpenItemsPage{}),
		"open items plain":   openItemsPage(OpenItemsPage{Rows: []OpenItemRow{{Number: "1"}}}),
		"GRIRReport":         GRIRReport(signedIn(), GRIRPage{Companies: []Option{{Value: "c1"}}, All: true, Positions: []GRIRPosition{grirPosition()}, More: "/m", CSV: "/x.csv"}),
		"grir invalid":       grirPage(GRIRPage{Invalid: true}),
		"grir refused":       grirPage(GRIRPage{Refusal: &r}),
		"grir empty":         grirPage(GRIRPage{}),
		"grir plain":         grirPage(GRIRPage{Positions: []GRIRPosition{grirPosition()}}),
		"LedgerRecon": LedgerRecon(signedIn(), LedgerReconPage{Filters: filters, Ledger: "0L", Compare: "2L", Trials: []TrialView{{Ledger: "0L", Balanced: true}, {Ledger: "2L"}},
			Differences: []DifferenceView{difference()}, More: "/m", CSV: "/x.csv"}),
		"recon invalid":          ledgerReconPage(LedgerReconPage{Invalid: true}),
		"recon unknown":          ledgerReconPage(LedgerReconPage{Unknown: true}),
		"recon single":           ledgerReconPage(LedgerReconPage{Single: true}),
		"recon refused":          ledgerReconPage(LedgerReconPage{Refusal: &r}),
		"recon clean":            ledgerReconPage(LedgerReconPage{Ledger: "0L", Compare: "2L"}),
		"recon plain":            ledgerReconPage(LedgerReconPage{Differences: []DifferenceView{difference()}}),
		"recon same, no select":  ledgerReconPage(LedgerReconPage{Filters: LedgerFilters{CompareError: i18n.LedgerReconSameLedger}}),
		"recon same, the select": ledgerReconPage(LedgerReconPage{Filters: LedgerFilters{Compare: []Option{{Value: "l2"}}, CompareError: i18n.LedgerReconSameLedger}}),
		"AccountEntries": AccountEntries(signedIn(), AccountEntriesPage{Back: "/b", Account: "211000", Ledger: "0L", Year: "2026", Period: "3",
			Rows: []AccountEntryRow{{Entry: "/journal/entries/1", Number: "100042", Line: 1, Posting: day, Period: 3, Text: "freight", Amount: m, AmountLC: m}}, More: "/m"}),
		"account entries invalid": accountEntriesPage(AccountEntriesPage{Invalid: true}),
		"account entries refused": accountEntriesPage(AccountEntriesPage{Refusal: &r}),
		"account entries empty":   accountEntriesPage(AccountEntriesPage{Year: "2026"}),
		"ReconEntries": ReconEntries(signedIn(), ReconEntriesPage{Back: "/b", Account: "100000", Currency: "EUR", Ledger: "0L", Compare: "2L",
			Rows: []ReconEntryRow{{Ledger: "2L", Entry: "/journal/entries/1", Number: "100042", Line: 1, Posting: day, Period: 3, Amount: m, AmountLC: m}}, More: "/m"}),
		"recon entries invalid": reconEntriesPage(ReconEntriesPage{Invalid: true}),
		"recon entries refused": reconEntriesPage(ReconEntriesPage{Refusal: &r}),
		"recon entries empty":   reconEntriesPage(ReconEntriesPage{}),
		"Audit": Audit(signedIn(), AuditPage{Object: "1", Rows: []AuditRow{{Seq: 1, At: day, Actor: Name{Text: "Avery"}, Kind: Label{Key: i18n.AuditKindHuman},
			Action: "ledger.journal_entry.post", Outcome: "succeeded", Address: "203.0.113.24", Details: []AuditDetail{{Name: "lines", Value: "2"}, {Name: "text", Value: "freight"}}},
			{Action: "x.y"}}, More: "/m", CSV: "/x.csv"}),
		"audit refused":    auditPage(AuditPage{Object: "1", Refusal: &r}),
		"audit empty":      auditPage(AuditPage{Object: "1"}),
		"audit form alone": auditPage(AuditPage{}),
		"audit invalid":    auditPage(AuditPage{Object: "x", ObjectError: i18n.AuditObjectInvalid}),
		"AuditLinkView":    AuditLinkView("/reports/audit?object_id=1"),
		"checkReport":      checkReport("/reports/gr-ir"),
	}
}

// TestReportFor: a report's address holds the query's values, those
// left empty out.
func TestReportFor(t *testing.T) {
	if got := ReportFor(GRIRPath, url.Values{FieldCompany: {"c1"}, FieldAllGRIR: {""}}); got != "/reports/gr-ir?legal_entity_id=c1" {
		t.Errorf("got %q", got)
	}
}

// TestAgingTone: each bucket's tone, none for one the catalog does not
// name.
func TestAgingTone(t *testing.T) {
	for k, want := range map[i18n.Key]string{i18n.AgingNotDue: ds.Success, i18n.AgingOverdue: ds.Warning, i18n.AgingNoDue: ds.Neutral, "": ds.Neutral} {
		if got := agingTone(Label{Key: k}); got != want {
			t.Errorf("agingTone(%q): got %q, want %q", k, got, want)
		}
	}
}

// reportText is a report's page as its text.
func reportText(t *testing.T, c templ.Component) string {
	t.Helper()
	var out strings.Builder
	if err := c.Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestReportsKeepTheirForms: each report's parameters are a GET form to
// the report's own address with the fields the handlers read, under the
// ids the browser tests use, and the download is a link that downloads.
func TestReportsKeepTheirForms(t *testing.T) {
	companies := []Option{{Value: "c1", Text: "Acme GmbH"}}
	ledgers := LedgerFilters{Action: LedgerReconPath, Companies: companies, Ledgers: companies, Compare: companies}
	for name, tc := range map[string]struct {
		page templ.Component
		want []string
	}{
		"trial balance": {trialBalancePage(TrialBalancePage{Filters: ledgers, Rows: []BalanceRow{{Account: "a"}}, CSV: "/x.csv"}), []string{
			`method="get"`, `action="/reports/ledger-reconciliation"`, `id="report-company" name="legal_entity_id"`, `id="report-ledger" name="ledger_id"`,
			`id="report-compare" name="compare_ledger_id"`, `id="report-year"`, `name="fiscal_year"`, `id="report-period"`, `name="period"`, `download href="/x.csv"`}},
		"open items": {openItemsPage(OpenItemsPage{Filters: ItemFilters{Companies: companies, Accounts: companies, Suppliers: true}}), []string{
			`action="/reports/open-items"`, `id="items-company" name="legal_entity_id"`, `id="items-account" name="account_id"`, `name="supplier"`,
			`name="posting_date_to"`, `name="due_date_to"`, `name="key_date"`, `name="aging_days"`, `type="date"`}},
		"gr/ir": {grirPage(GRIRPage{Companies: companies, All: true}), []string{`action="/reports/gr-ir"`, `id="grir-company" name="legal_entity_id"`,
			`type="checkbox"`, `id="grir-all" name="all"`, ` checked`}},
		"audit": {auditPage(AuditPage{}), []string{`action="/reports/audit"`, `id="audit-object"`, `name="object_id"`}},
	} {
		t.Run(name, func(t *testing.T) {
			got := reportText(t, tc.page)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("got %s, want %s in it", got, want)
				}
			}
		})
	}
}

// TestReportAmountsAsTheAPIGivesThem: a report's amounts keep every digit
// and their currency, a negative one in parentheses, and a quantity its
// unit.
func TestReportAmountsAsTheAPIGivesThem(t *testing.T) {
	m := Money{Amount: "-1234567.89", Currency: "EUR"}
	got := reportText(t, trialBalancePage(TrialBalancePage{Rows: []BalanceRow{{Account: "a", Debit: m, CreditLC: Money{Amount: "0.10", Currency: "USD"}}}}))
	for _, want := range []string{`(1,234,567.89)<small translate="no">EUR</small>`, `0.10<small translate="no">USD</small>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the trial balance: got %s, want %s in it", got, want)
		}
	}
	got = reportText(t, grirPage(GRIRPage{Positions: []GRIRPosition{{Order: "4500000001", Received: "10.500", Invoiced: "4.000", Unit: "KG"}}}))
	for _, want := range []string{`10.500<small translate="no">KG</small>`, `4.000<small translate="no">KG</small>`} {
		if !strings.Contains(got, want) {
			t.Errorf("the GR/IR positions: got %s, want %s in it", got, want)
		}
	}
}
