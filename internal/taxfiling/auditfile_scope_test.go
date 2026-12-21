package taxfiling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// csvTable is a table of a written file: the rows under the header row
// that begins with head, up to the next header row.
func csvTable(t *testing.T, file, head string) [][]string {
	t.Helper()
	var rows [][]string
	in := false
	for _, line := range strings.Split(strings.TrimSuffix(file, "\r\n"), "\r\n") {
		f := strings.Split(line, ",")
		switch {
		case strings.HasPrefix(line, head+","):
			in = true
		case in && fafHeader(f[0]):
			return rows
		case in:
			rows = append(rows, f)
		}
	}
	if !in {
		t.Fatalf("the file has no table headed %s", head)
	}
	return rows
}

// fafHeader is whether a first field names a table's or totals row's
// first field (Appendix 5, pp. 28-32).
func fafHeader(first string) bool {
	switch first {
	case "TaxablePersonNameEn", "SupplierName", "PurchaseTotalAED", "Customer Name", "SupplyTotalAED", "TransactionDate", "TotalDebit":
		return true
	}
	return false
}

// aed is a Decimal[14,2] cell's value in fils.
func aed(t *testing.T, cell string) money.Minor {
	t.Helper()
	v, err := money.ParseAmount(cell, 2)
	if err != nil {
		t.Fatalf("the cell %q: %v", cell, err)
	}
	return v
}

// TestAuditFileTaxCategories (ADR-0061 As built A003): a UAE company's
// March of a standard-rated, an exempt, a zero-rated and an out-of-scope
// line on one invoice, an out-of-scope export in USD and an out-of-scope
// credit memo gets its file. Each line is in the supply listing with its
// code (SR, EX, ZR, and OS, the product's own code for out of scope,
// Appendix 3 giving its codes as examples, pp. 20-25, read so), its value in AED and VAT 0.00 but the
// standard-rated line's; the totals row adds up every row, the
// out-of-scope ones included ("Sum of value of supplies in this table",
// p. 31), and counts the three documents; and the file reconciles with
// its own general ledger to the fils: the listing's values are the net
// credits of the revenue account, its VAT the VAT account's, and the
// ledger balances.
func TestAuditFileTaxCategories(t *testing.T) {
	s := aeSetup(t)
	invoice := s.sale(t, s.customer, "", "2026-03-10", "AED", "1000.00 Office_fit-out S5@AE-DU", "300.00 Bare_land E0",
		"400.00 Export_documents Z0", "500.00 Goods_within_a_designated_zone OS")
	s.sale(t, s.foreign, "", "2026-03-12", "USD", "200.00 Goods_between_designated_zones OS")
	s.sale(t, s.customer, fmt.Sprintf(`"kind": "credit_memo", "reference_invoice_id": %q, `, invoice), "2026-03-15", "AED",
		"100.00 Zone_goods_returned OS")
	_, id := s.generate(t)
	s.round(t)
	want(t, "the file", fileStatus(t, id), "ready")
	file := s.content(t, id)

	supplies := csvTable(t, file, "Customer Name")
	got := map[string]string{}
	var values, vat []money.Minor
	for _, r := range supplies {
		got[r[7]] = strings.Join([]string{r[10], r[8], r[9], r[12], r[13], r[14]}, " ")
		values, vat = append(values, aed(t, r[8])), append(vat, aed(t, r[9]))
	}
	for line, row := range map[string]string{
		"Office fit-out":                 "SR 1000.00 50.00 XXX 0.00 0.00",
		"Bare land":                      "EX 300.00 0.00 XXX 0.00 0.00",
		"Export documents":               "ZR 400.00 0.00 XXX 0.00 0.00",
		"Goods within a designated zone": "OS 500.00 0.00 XXX 0.00 0.00",
		"Goods between designated zones": "OS 734.50 0.00 USD 200.00 0.00",
		"Zone goods returned":            "OS -100.00 0.00 XXX 0.00 0.00",
	} {
		want(t, line+"'s row", got[line], row)
	}
	want(t, "the supply listing's rows", len(supplies), 6)

	totals := csvTable(t, file, "SupplyTotalAED")
	want(t, "the supply totals", strings.Join(totals[0], " "), "2834.50 50.00 3")
	sumValues, sumVAT := sum(t, values), sum(t, vat)
	want(t, "SupplyTotalAED against its rows", aed(t, totals[0][0]), sumValues)
	want(t, "VATTotalAED against its rows", aed(t, totals[0][1]), sumVAT)
	reconciled(t, file, sumValues, sumVAT)
}

// sum is the amounts' sum.
func sum(t *testing.T, amounts []money.Minor) money.Minor {
	t.Helper()
	s, err := money.Sum(amounts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// reconciled checks the file against its own general ledger to the fils:
// the supply listing's values are the revenue account's net credit, its
// VAT the VAT account's, and the ledger balances. It answers the general
// ledger table's net credit and lines by account.
func reconciled(t *testing.T, file string, values, vat money.Minor) (credits map[string]money.Minor, lines map[string]int) {
	t.Helper()
	credits, lines = map[string]money.Minor{}, map[string]int{}
	for _, r := range csvTable(t, file, "TransactionDate") {
		credits[r[1]] += aed(t, r[9]) - aed(t, r[8])
		lines[r[1]]++
	}
	want(t, "the revenue account's net credit, the listing's values", credits["400000"], values)
	want(t, "the VAT account's net credit, the listing's VAT", credits["240000"], vat)
	gl := csvTable(t, file, "TotalDebit")
	want(t, "the general ledger balanced", gl[0][0], gl[0][1])
	return credits, lines
}
