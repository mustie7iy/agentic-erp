package einvoicing

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// finalSale is an AED invoice of AED 10,000.00 of S5 over two lines and
// 4,000.00 of Z0, against which an advance of 3,150.00 (3,000.00 and
// 150.00 of VAT, S5) was cleared in two parts, under rule.
func finalSale(rule string) Sale {
	s := sale()
	s.Currency, s.Rate, s.LocalCodes, s.LocalTax = "AED", "", nil, 0
	s.Net, s.Tax, s.Gross = 1400000, 50000, 1450000
	s.Lines = []SaleLine{{No: 1, Description: "Product A", Net: 600000, Tax: 30000, TaxCode: "S5", Category: "S", Percent: "5.000000"},
		{No: 2, Description: "Product B", Net: 400000, Tax: 20000, TaxCode: "S5", Category: "S", Percent: "5.000000"},
		{No: 3, Description: "Export freight", Net: 400000, TaxCode: "Z0", Category: "Z", Percent: "0.000000"}}
	received := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	s.AdvanceRule = rule
	s.Advances = []Advance{{Number: "AD0000001", Date: received, TaxCode: "S5", Amount: 105000, Tax: 5000},
		{Number: "AD0000001", Date: received, TaxCode: "S5", Amount: 210000, Tax: 10000}}
	return s
}

// TestFinalInvoiceBalance (A005, balance): the final invoice states what
// the advance left, each S5 line reduced by its share of the 3,000.00 and
// 150.00 by net amount (1,800.00 and 90.00, 1,200.00 and 60.00), the Z0
// line unchanged, no paid amount, and cites the advance's tax invoice
// once with its date.
func TestFinalInvoiceBalance(t *testing.T) {
	d, found := buildDocument(finalSale(config.AdvanceBalance), seller(), buyer(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	var lines []string
	for _, l := range d.Lines {
		lines = append(lines, words(l.ID, int64(l.Net), int64(*l.AccountingTax)))
	}
	if got, want := strings.Join(lines, ", "), "1 420000 21000, 2 280000 14000, 3 400000 0"; got != want {
		t.Errorf("lines (id, net, VAT in AED): got %s, want %s", got, want)
	}
	if got, want := words(int64(d.LineTotal), int64(d.Tax), int64(d.TaxInclusive), int64(d.Prepaid), int64(d.Payable)),
		"1100000 35000 1135000 0 1135000"; got != want {
		t.Errorf("totals (net, VAT, gross, paid, payable): got %s, want %s", got, want)
	}
	if got, want := words(len(d.Cited), d.Cited[0].Number, d.Cited[0].Date.Format(time.DateOnly)), "1 AD0000001 2026-03-01"; got != want {
		t.Errorf("cited: got %s, want %s", got, want)
	}
	roundTrip(t, d)
	if !strings.Contains(string(RenderPINTAE(d)), "<cac:BillingReference><cac:InvoiceDocumentReference><cbc:ID>AD0000001</cbc:ID><cbc:IssueDate>2026-03-01</cbc:IssueDate>") {
		t.Errorf("rendered: got no billing reference to AD0000001 of 2026-03-01")
	}
}

// TestFinalInvoicePaidAmount (A005, paid_amount): the whole supply, the
// advance's 3,150.00 as the paid amount (IBT-113), payable the gross less
// it, the advance cited.
func TestFinalInvoicePaidAmount(t *testing.T) {
	d, found := buildDocument(finalSale(config.AdvancePaidAmount), seller(), buyer(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	if got, want := words(int64(d.LineTotal), int64(d.Tax), int64(d.TaxInclusive), int64(d.Prepaid), int64(d.Payable), len(d.Cited)),
		"1400000 50000 1450000 315000 1135000 1"; got != want {
		t.Errorf("totals (net, VAT, gross, paid, payable, cited): got %s, want %s", got, want)
	}
	roundTrip(t, d)
	if !strings.Contains(string(RenderPINTAE(d)), `<cbc:PrepaidAmount currencyID="AED">3150.00</cbc:PrepaidAmount><cbc:PayableAmount currencyID="AED">11350.00</cbc:PayableAmount>`) {
		t.Errorf("rendered: got no paid amount of 3150.00 before the payable 11350.00")
	}
}

// TestFinalInvoiceInUSD (A005, balance): in USD, the lines' VAT and
// amounts in AED are the invoice's local amounts less the clearings', so
// they add up to the VAT in AED the ledger keeps.
func TestFinalInvoiceInUSD(t *testing.T) {
	s := sale() // 2,000.00 of S5 (100.00 VAT) and 1,000.00 of Z0, at 3.6725
	s.AdvanceRule = config.AdvanceBalance
	s.Advances = []Advance{{Number: "AD0000002", Date: s.IssueDate, TaxCode: "S5", Amount: 52500, Tax: 2500, LocalBase: 183625, LocalTax: 9181}}
	d, found := buildDocument(s, seller(), buyer(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	if got, want := words(int64(d.Lines[0].Net), int64(*d.Lines[0].AccountingTax), int64(*d.Lines[0].AccountingAmount), int64(*d.AccountingTax)),
		"150000 27544 578419 27544"; got != want {
		t.Errorf("S5 line (net, VAT in AED, amount in AED) and VAT in AED: got %s, want %s", got, want)
	}
	roundTrip(t, d)
}

// TestFinalInvoiceAdvanceRefused (A005): an advance the invoice's lines
// cannot take, under a code it has no line of or beyond what its lines of
// the code hold, makes the final invoice invalid and leaves it whole.
func TestFinalInvoiceAdvanceRefused(t *testing.T) {
	for name, change := range map[string]func(*Sale){
		"a code without lines":  func(s *Sale) { s.Advances[0].TaxCode = "E0" },
		"more than the lines":   func(s *Sale) { s.Advances[1].Amount, s.Advances[1].Tax = 1260000, 60000 },
		"VAT on zero-rated":     func(s *Sale) { s.Advances[0].TaxCode, s.Advances[1].TaxCode = "Z0", "Z0" },
		"more VAT than charged": func(s *Sale) { s.Advances[1].Tax = 50000 },
	} {
		t.Run(name, func(t *testing.T) {
			s := finalSale(config.AdvanceBalance)
			change(&s)
			d, found := buildDocument(s, seller(), buyer(), nil)
			if len(found) != 1 || found[0].Rule != "einvoicing.pint_ae.advance" {
				t.Fatalf("findings: got %v, want einvoicing.pint_ae.advance", found)
			}
			if got := words(int64(d.LineTotal), int64(d.Payable)); got != "1400000 1450000" {
				t.Errorf("totals (net, payable): got %s, want the whole invoice's, 1400000 1450000", got)
			}
		})
	}
}

// TestAdvanceTaxInvoice (A005): a received advance is a tax invoice 380 of
// one line, its gross payable, and an invoice without a rule or without
// advances, or a credit memo, is as it was.
func TestAdvanceTaxInvoice(t *testing.T) {
	received := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	s := Sale{ID: sale().ID, Number: "AD0000001", Kind: SaleDownPayment, Status: salePosted, IssueDate: received, DueDate: &received, Currency: "AED",
		Exponent: 2, Net: 300000, Tax: 15000, Gross: 315000, LocalCurrency: "AED", Location: "AE", AdvanceRule: config.AdvanceBalance,
		Lines: []SaleLine{{No: 1, Description: "Advance payment AD0000001, Fit-out", Net: 300000, Tax: 15000, TaxCode: "S5", Category: "S", Percent: "5.000000"}}}
	d, found := buildDocument(s, seller(), buyer(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	if got, want := words(d.Kind, d.TypeCode, d.Number, int64(d.Payable), int64(d.Prepaid), len(d.Cited)), "invoice 380 AD0000001 315000 0 0"; got != want {
		t.Errorf("the advance's tax invoice: got %s, want %s", got, want)
	}
	roundTrip(t, d)
	for name, s := range map[string]Sale{
		"no rule": func() Sale { s := finalSale(""); return s }(),
		"no advances": func() Sale {
			s := finalSale(config.AdvanceBalance)
			s.Advances = nil
			return s
		}(),
		"a credit memo": func() Sale {
			s := finalSale(config.AdvanceBalance)
			s.Kind, s.ReferenceNumber = saleCreditMemo, ptr("CI099999")
			return s
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := buildDocument(s, seller(), buyer(), nil)
			if got := words(int64(d.LineTotal), int64(d.Payable), len(d.Cited)); got != "1400000 1450000 0" {
				t.Errorf("totals and cited: got %s, want 1400000 1450000 0", got)
			}
		})
	}
}

// TestPaidAmountRules: a paid amount below zero, or one the payable
// amount does not take off the gross, is named.
func TestPaidAmountRules(t *testing.T) {
	for name, c := range map[string]struct {
		prepaid, payable money.Minor
		want             string
	}{
		"below zero":      {-1, 310001, "the paid amount (IBT-113) is below zero"},
		"not taken off":   {1000, 310000, "the gross total less the paid amount (IBT-113) is not the amount payable"},
		"taken off":       {1000, 309000, ""},
		"none, the gross": {0, 310000, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := valid(t)
			d.Prepaid, d.Payable = c.prepaid, c.payable
			got := strings.Join(totals(d), "; ")
			if got != c.want {
				t.Errorf("totals: got %q, want %q", got, c.want)
			}
		})
	}
}

// heldSales answers Advances with its advances or its error.
type heldSales struct {
	Sales
	advances []Advance
	err      error
}

func (h heldSales) Advances(context.Context, uuid.UUID) ([]Advance, error) { return h.advances, h.err }

// TestAdvancesHeld (A005): the advances read again under the invoice's
// row lock must be those the document was built from, by number, amount
// and tax (the local amounts the second read leaves out); one cleared or
// reversed meanwhile is a conflict (409 einvoicing.advances_changed). A
// credit memo, or an invoice under no rule, reads nothing again.
func TestAdvancesHeld(t *testing.T) {
	s := finalSale(config.AdvanceBalance)
	s.Advances[0].LocalBase, s.Advances[0].LocalTax = 100000, 5000
	same := []Advance{{Number: "AD0000001", Amount: 105000, Tax: 5000}, {Number: "AD0000001", Amount: 210000, Tax: 10000}}
	failed := errors.New("read failed")
	for name, c := range map[string]struct {
		sale Sale
		read heldSales
		want string
	}{
		"the same":       {s, heldSales{advances: same}, ""},
		"one more":       {s, heldSales{advances: append(slices.Clone(same), Advance{Number: "AD0000002", Amount: 1})}, "einvoicing.advances_changed"},
		"one reversed":   {s, heldSales{advances: same[:1]}, "einvoicing.advances_changed"},
		"another amount": {s, heldSales{advances: []Advance{same[0], {Number: "AD0000001", Amount: 210000, Tax: 9999}}}, "einvoicing.advances_changed"},
		"a failed read":  {s, heldSales{err: failed}, "read failed"},
		"no rule":        {finalSale(""), heldSales{err: failed}, ""},
		"a credit memo": {func() Sale {
			c := finalSale(config.AdvanceBalance)
			c.Kind = saleCreditMemo
			return c
		}(), heldSales{err: failed}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := (&Endpoints{Sales: c.read}).advancesHeld(context.Background(), c.sale)
			got := ""
			if err != nil {
				got = err.Error()
				var p *problem.Problem
				if errors.As(err, &p) {
					got = p.Code
				}
			}
			if !strings.Contains(got, c.want) || (c.want == "") != (got == "") {
				t.Errorf("advancesHeld: got %q, want %q", got, c.want)
			}
		})
	}
}

// TestFinalOutsideARequest: Final reads in the request's transaction and
// fails without one.
func TestFinalOutsideARequest(t *testing.T) {
	if _, err := Final(context.Background(), uuid.New()); err == nil {
		t.Error("Final outside a request: got no error, want one")
	}
}
