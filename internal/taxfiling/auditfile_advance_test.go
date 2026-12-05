package taxfiling_test

import (
	"context"
	"fmt"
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
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// advances gives 5000 customer down payments as the UAE pack 2026.11
// brings them (V005): a liability that reconciles customers as
// customer_down_payment, the rule that an advance bears its VAT when
// received, and the ranges of down payments and of the entries receiving
// them (DZ); and house bank MAIN's statements on 102000 and incoming
// payments on 103000, open-item managed, as receivables' tests set them.
func advances(co *config.Company, doc *config.Config) {
	co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability,
		CustomerReconciliation: true}, config.Account{Number: "102000", Name: "Bank", Type: config.Asset},
		config.Account{Number: "103000", Name: "Bank incoming", Type: config.Asset, OpenItems: true})
	for i := range co.ChartOfAccounts {
		if co.ChartOfAccounts[i].Number == "100000" {
			co.ChartOfAccounts[i].OpenItems = true
		}
	}
	co.HouseBank.MainGLAccount, co.HouseBank.IncomingGLAccount = "102000", "103000"
	co.AccountDetermination.CustomerDownPayment = "260000"
	co.TaxSettings.DownPayments = &config.DownPaymentTax{TaxAtReceipt: true, Source: "UAE Decree-Law No. 8 of 2017 Art. 25(7); Executive Regulation Art. 19"}
	for i, y := range fixture.Years() {
		first := int64(1 + i*100000)
		doc.NumberRanges = append(doc.NumberRanges,
			config.NumberRange{Company: "5000", DocumentType: "customer_down_payment", FiscalYear: y, Prefix: "AD", First: first, Last: first + 99999},
			config.NumberRange{Company: "5000", DocumentType: "journal_dz", FiscalYear: y, First: 100000, Last: 999999})
	}
}

// advance requests a down payment of AED 10,500.00 (S5 in Dubai) of the
// customer, receives it with a receipt of the house bank on 20 March and
// clears it whole against the invoice on 25 March.
func (s *ae) advance(t *testing.T, invoice string) {
	t.Helper()
	for _, p := range []string{"receivables.down_payment.request", "receivables.payment.apply"} {
		s.f.Tenant.Grant(t, p, s.f.Tenant.Human)
	}
	day, err := time.Parse(time.DateOnly, "2026-03-20")
	if err != nil {
		t.Fatal(err)
	}
	var receipt ledger.Entry
	if err := apitest.Committed(t, s.f.Tenant, s.f.Tenant.Human, func(ctx context.Context) (err error) {
		receipt, err = ledger.Postings{LegalEntities: tenancy.Directory{}, Partners: partner.Postings{}, Numbers: configuration.Numbers{},
			TaxReturns: taxfiling.Holds{}, Settings: configuration.Settings{}}.PostBank(ctx, ledger.BankPosting{LegalEntityID: s.le, DocumentType: "SA",
			PostingDate: day, Currency: "AED", BankAccountID: s.f.Account(t, "5000", "102000"), Amount: 1050000,
			CounterAccountID: s.f.Account(t, "5000", "103000"), SourceContext: "payments", SourceDocumentID: uuid.New()})
		return err
	}); err != nil {
		t.Fatalf("the receipt: %v", err)
	}
	dp, tag := s.f.Must(201, "POST", "/v1/customer-down-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"amount": {"amount": "10500.00", "currency": "AED"}, "due_date": "2026-03-15", "tax_code": "S5", "tax_jurisdiction": "AE-DU"}`, s.le, s.customer), "")
	path := "/v1/customer-down-payments/" + dp["id"].(string)
	_, tag = s.f.Must(200, "POST", path+":receive", fmt.Sprintf(`{"receipt_journal_entry_id": %q, "posting_date": "2026-03-20"}`, receipt.ID), tag)
	cleared, _ := s.f.Must(200, "POST", path+":clear", fmt.Sprintf(`{"customer_invoice_id": %q, "posting_date": "2026-03-25"}`, invoice), tag)
	if cleared["status"] != "cleared" {
		t.Fatalf("the advance: got %v, want cleared", cleared["status"])
	}
}

// TestAuditFileOfAPeriodWithAnAdvance (batch 113F's integration, A003 ×
// V005 and V022): March of a UAE company holds an advance received and
// cleared whole against its final invoice, a standard-rated, an exempt
// and an out-of-scope line, and an export. The supply listing holds the
// invoices' lines alone (the advance is no supply document, ADR-0063 As
// built V005's gaps: no tax invoice is issued for it) with their codes,
// and the file reconciles with its own general ledger to the fils: the
// VAT the advance's receipt charged and its clearing took back nets to
// nothing on the VAT account, so the listing's VAT is its net credit, the
// listing's values the revenue account's, and the ledger balances, the
// advance's lines on the down payment account included.
func TestAuditFileOfAPeriodWithAnAdvance(t *testing.T) {
	s := aeSetup(t, advances)
	invoice := s.sale(t, s.customer, "", "2026-03-24", "AED", "20000.00 Office_fit-out S5@AE-DU", "300.00 Bare_land E0",
		"500.00 Goods_within_a_designated_zone OS")
	s.sale(t, s.foreign, "", "2026-03-12", "AED", "400.00 Export_of_chairs Z0")
	s.advance(t, invoice)
	_, id := s.generate(t)
	s.round(t)
	want(t, "the file", fileStatus(t, id), "ready")
	file := s.content(t, id)

	got := map[string]string{}
	var values, vat []money.Minor
	for _, r := range csvTable(t, file, "Customer Name") {
		got[r[7]] = strings.Join([]string{r[10], r[8], r[9]}, " ")
		values, vat = append(values, aed(t, r[8])), append(vat, aed(t, r[9]))
	}
	want(t, "the supply listing", fmt.Sprint(got),
		"map[Bare land:EX 300.00 0.00 Export of chairs:ZR 400.00 0.00 Goods within a designated zone:OS 500.00 0.00 Office fit-out:SR 20000.00 1000.00]")
	sumValues, err := money.Sum(values...)
	if err != nil {
		t.Fatal(err)
	}
	sumVAT, err := money.Sum(vat...)
	if err != nil {
		t.Fatal(err)
	}
	credits, lines := map[string]money.Minor{}, map[string]int{} // net credit and lines by account
	for _, r := range csvTable(t, file, "TransactionDate") {
		credits[r[1]] += aed(t, r[9]) - aed(t, r[8])
		lines[r[1]]++
	}
	want(t, "the revenue account's net credit, the listing's values", credits["400000"], sumValues)
	want(t, "the VAT account's net credit, the listing's VAT", credits["240000"], sumVAT)
	want(t, "the down payment account's lines, the receipt's and the clearing's", lines["260000"], 2)
	want(t, "the down payment account's net credit, cleared", credits["260000"], money.Minor(0))
	gl := csvTable(t, file, "TotalDebit")
	want(t, "the general ledger balanced", gl[0][0], gl[0][1])
}
