package taxfiling

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func code(err error) string { return problem.From(err).Code }

// TestFAFCells (Appendix 5 and its notes, pp. 28-33): each kind of field
// as the file writes it, and what it refuses.
func TestFAFCells(t *testing.T) {
	tooLong := strings.Repeat("é", 101)
	for name, c := range map[string]struct {
		f        fafField
		v        any
		want, no string
	}{
		"a name with a comma and a line break": {text("SupplierName", 100), "Acme, Inc.\r\nDubai", "Acme  Inc.  Dubai", ""},
		"a name cut to its length":             {text("SupplierName", 100), tooLong, strings.Repeat("é", 100), ""},
		"a formula kept as text":               {text("ProductDescription", 250), "@SUM(A1)", "'@SUM(A1)", ""},
		"a number as it is":                    {ident("InvoiceNo", 50), "-15", "-15", ""},
		"a reference too long":                 {ident("TransactionID", 20), strings.Repeat("9", 21), "", "tax.audit_file_value_too_long"},
		"a reference at its length":            {ident("TransactionID", 20), strings.Repeat("9", 20), strings.Repeat("9", 20), ""},
		"an empty string, the default":         {ident("PermitNo", 20), "", "", ""},
		"a long":                               {long("LineNo"), int64(12), "12", ""},
		"a date":                               {date("InvoiceDate"), time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), "05-03-2026", ""},
		"no date, the default":                 {date("InvoiceDate"), time.Time{}, "31-12-9999", ""},
		"an amount":                            {amount("VATFCY"), fafAmount{v: -123456, exp: 2}, "-1234.56", ""},
		"zero, the default":                    {amount("VATFCY"), fafAmount{exp: 2}, "0.00", ""},
		"a currency without decimals":          {amount("PurchaseFCY"), fafAmount{v: 1234, exp: 0}, "1234.00", ""},
		"three decimals ending in 0":           {amount("PurchaseFCY"), fafAmount{v: 12340, exp: 3}, "12.34", ""},
		"three decimals":                       {amount("PurchaseFCY"), fafAmount{v: 12345, exp: 3}, "", "tax.audit_file_amount_not_representable"},
		"the largest":                          {amount("Debit"), fafAmount{v: 99_999_999_999_999, exp: 2}, "999999999999.99", ""},
		"the smallest":                         {amount("Debit"), fafAmount{v: -99_999_999_999_999, exp: 2}, "-999999999999.99", ""},
		"13 digits before the point":           {amount("Debit"), fafAmount{v: 100_000_000_000_000, exp: 2}, "", "tax.audit_file_amount_not_representable"},
		"too large to scale":                   {amount("Debit"), fafAmount{v: 2_000_000_000_000_000, exp: 0}, "", "tax.audit_file_amount_not_representable"},
		"too small to scale":                   {amount("Debit"), fafAmount{v: -2_000_000_000_000_000, exp: 0}, "", "tax.audit_file_amount_not_representable"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := c.f.cell(c.v, "document X line 1")
			if c.no != "" {
				if code(err) != c.no {
					t.Fatalf("got %q, %v, want %s", got, err, c.no)
				}
				if !strings.Contains(problem.From(err).Detail, c.f.name) || !strings.Contains(problem.From(err).Detail, "document X line 1") {
					t.Errorf("detail: got %q, want the field and the row named", problem.From(err).Detail)
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

// TestFAFWrite: a value a field refuses refuses the file.
func TestFAFWrite(t *testing.T) {
	_, err := fafWrite([]fafTable{{fields: []fafField{ident("TaxCode", 2)}, rows: []fafRow{{what: "a line", values: []any{"SRX"}}}}})
	if code(err) != "tax.audit_file_value_too_long" {
		t.Errorf("got %v, want tax.audit_file_value_too_long", err)
	}
}

func rated(direction, kind string, rates ...string) ledger.TaxCode {
	c := ledger.TaxCode{Code: "X", Direction: direction, Kind: kind}
	for _, r := range rates {
		c.Components = append(c.Components, ledger.TaxComponent{RatePct: r})
	}
	return c
}

// TestAppendix3 (pp. 20-25): what each kind of code is in Appendix 3, an
// out-of-scope code the product's own OS (p. 20; ADR-0061 As built A003),
// and that nothing else is guessed.
func TestAppendix3(t *testing.T) {
	for name, c := range map[string]struct {
		code ledger.TaxCode
		want string
	}{
		"a standard-rated supply":              {rated("output", "standard", "5.000000"), "SR"},
		"a standard-rated purchase":            {rated("input", "standard", "5"), "SR"},
		"a reverse-charge purchase":            {rated("input", "reverse_charge", "5", "5"), "RC"},
		"a reverse-charge supply":              {rated("output", "reverse_charge", "5"), "RC"},
		"a reverse-charge supply at 0 (DRS)":   {rated("output", "reverse_charge", "0"), "RC"},
		"an import":                            {rated("input", "import", "5", "5"), "RC"},
		"a zero-rated supply":                  {rated("output", "zero", "0"), "ZR"},
		"an exempt supply":                     {rated("output", "exempt", "0"), "EX"},
		"standard at another rate":             {rated("output", "standard", "10"), ""},
		"standard at no rate":                  {rated("output", "standard"), ""},
		"a rate not a number":                  {rated("output", "standard", "five"), ""},
		"a reverse charge of a component at 0": {rated("input", "reverse_charge", "5", "0"), ""},
		"an import supply":                     {rated("output", "import", "5"), ""},
		"a zero-rated purchase":                {rated("input", "zero", "0"), ""},
		"an exempt purchase":                   {rated("input", "exempt", "0"), ""},
		"an out-of-scope supply":               {rated("output", "out_of_scope", "0"), "OS"},
		"an out-of-scope purchase":             {rated("input", "out_of_scope"), "OS"},
		"an adjustment":                        {rated("output", "adjustment", "0"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := appendix3(c.code); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func minor(v money.Minor) *money.Minor { return &v }

// TestDocumentValues: a document's lines' values in its currency and in
// AED: an AED document's as stated, a supplier invoice's VAT shared by
// net, a USD document's AED shares of its entry's local amounts (the
// owed half of a self-assessed code left out), a credit's negative; a USD
// document whose entry lacks a code's items is refused.
func TestDocumentValues(t *testing.T) {
	entry := uuid.New()
	item := func(code, key string, base, tax, baseLC, taxLC money.Minor) ledger.TaxItem {
		component := map[string]string{"self_output": "vat_due"}[key]
		if component == "" {
			component = "vat"
		}
		return ledger.TaxItem{EntryID: entry, Code: code, Component: component, AccountKey: key, Base: base, Tax: tax, BaseLC: baseLC, TaxLC: taxLC}
	}
	usd := TaxDocument{Number: "X1", Currency: "USD", Exponent: 2, Credit: true,
		Lines: []TaxDocumentLine{{No: 1, Net: 10000, Code: "RC5"}, {No: 2, Net: 30000, Code: "RC5"}, {No: 3, Net: 5000, Code: "Z0"}},
		Items: []ledger.TaxItem{item("RC5", "self_output", -40000, -2000, -146900, -7345), item("RC5", "self_input", 40000, 2000, 146900, 7345),
			item("Z0", "output", -5000, 0, -18363, 0)}}
	got, err := documentValues(usd)
	if err != nil {
		t.Fatal(err)
	}
	want := []lineValues{{net: -10000, tax: -500, netAED: -36725, taxAED: -1836}, {net: -30000, tax: -1500, netAED: -110175, taxAED: -5509},
		{net: -5000, tax: 0, netAED: -18363, taxAED: 0}}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: got %+v, want %+v", i+1, got[i], want[i])
		}
	}
	aed := TaxDocument{Number: "X2", Currency: "AED", Exponent: 2, Lines: []TaxDocumentLine{{No: 1, Net: 100, Tax: minor(5), Code: "S5"}}}
	if got, err := documentValues(aed); err != nil || got[0] != (lineValues{net: 100, tax: 5, netAED: 100, taxAED: 5}) {
		t.Errorf("an AED line: got %+v, %v, want its own values", got, err)
	}
	usd.Items = usd.Items[:2]
	if _, err := documentValues(usd); code(err) != "tax.audit_file_aed_unknown" {
		t.Errorf("a code without items: got %v, want tax.audit_file_aed_unknown", err)
	}
	if got := sharedOut(5, []money.Minor{0, 0}); len(got) != 2 || got[0] != 0 || got[1] != 0 {
		t.Errorf("shared over no weight: got %v, want zeros", got)
	}
}

// TestTotalsOutOfRange: totals that overflow refuse the file.
func TestTotalsOutOfRange(t *testing.T) {
	huge := fafRow{sums: [2]money.Minor{1 << 62, 0}}
	if _, err := totals("the totals", []fafRow{huge, huge}); code(err) != "tax.audit_file_amount_not_representable" {
		t.Errorf("got %v, want tax.audit_file_amount_not_representable", err)
	}
	if _, err := ledgerTotals([]fafRow{huge, huge}); !errors.As(err, new(*problem.Problem)) {
		t.Errorf("the ledger's: got %v, want the problem", err)
	}
}

// TestDocumentValuesByEmirate: a code levied per emirate has an item per
// emirate, and its lines share the whole base in AED, not the first
// emirate's.
func TestDocumentValuesByEmirate(t *testing.T) {
	du, az := "AE-DU", "AE-AZ"
	d := TaxDocument{Number: "X3", Currency: "USD", Exponent: 2, Lines: []TaxDocumentLine{{No: 1, Net: 100000, Tax: minor(5000), Code: "S5"},
		{No: 2, Net: 100000, Tax: minor(5000), Code: "S5"}},
		Items: []ledger.TaxItem{{Code: "S5", Component: "vat", Jurisdiction: &az, AccountKey: "output", Base: -100000, Tax: -5000, BaseLC: -367250, TaxLC: -18363},
			{Code: "S5", Component: "vat", Jurisdiction: &du, AccountKey: "output", Base: -100000, Tax: -5000, BaseLC: -367250, TaxLC: -18362}}}
	got, err := documentValues(d)
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		if got[i].netAED != 367250 {
			t.Errorf("line %d's value in AED: got %v, want 367250", i+1, got[i].netAED)
		}
	}
	if sum := got[0].taxAED + got[1].taxAED; sum != 36725 {
		t.Errorf("the lines' VAT in AED: got %v, want 36725", sum)
	}
}

// ledgerOnly is the sources of a general ledger alone.
type ledgerOnly struct {
	AuditSources
	lines []LedgerLine
}

func (s ledgerOnly) Ledger(_ context.Context, _ []uuid.UUID, _, _ time.Time, fn func(LedgerLine) error) error {
	for _, l := range s.lines {
		if err := fn(l); err != nil {
			return err
		}
	}
	return nil
}

// TestLedgerOfAGroup: a tax group's companies' accounts of one number keep
// running balances of their own, and their entries of one number are two
// transactions.
func TestLedgerOfAGroup(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	line := func(le uuid.UUID, amount money.Minor) LedgerLine {
		return LedgerLine{AuditLine: ledger.AuditLine{LegalEntityID: le, FiscalYear: 2026, DocType: "SA", DocumentNumber: "100000",
			AccountNumber: "1000", AccountName: "Bank", AmountLocal: amount}, SourceType: SourceJournal}
	}
	l := &fafLister{e: &Endpoints{Sources: ledgerOnly{lines: []LedgerLine{line(a, 500), line(b, 700), line(a, -200)}}},
		s: fafScope{companies: map[uuid.UUID]string{a: "5000", b: "5100"}}}
	rows, err := l.ledger(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var balances, keys []string
	for _, r := range rows {
		balances = append(balances, fmt.Sprint(int64(r.values[10].(fafAmount).v)))
		keys = append(keys, r.txn)
	}
	if got := strings.Join(balances, " "); got != "500 700 300" {
		t.Errorf("balances: got %s, want 500 700 300", got)
	}
	totals, err := ledgerTotals(rows)
	if err != nil || totals.values[2] != int64(2) {
		t.Errorf("transactions: got %v (%v) of %v, want 2", totals.values, err, keys)
	}
}

// TestAuditReadsNeedARequest: the audit file's own reads, which its
// handlers and writer call inside a unit of work, refuse to run outside
// one.
func TestAuditReadsNeedARequest(t *testing.T) {
	ctx, e := context.Background(), &Endpoints{}
	for name, read := range map[string]func() error{
		"the registration": func() error {
			_, err := e.auditRegistration(ctx, uuid.New())
			return err
		},
		"the file's scope": func() error {
			_, err := e.auditScope(ctx, AuditFile{})
			return err
		},
		"the countries' names": func() error {
			return (&fafLister{e: e}).countryNames(ctx, []string{"AE"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := read(); !errors.Is(err, reqctx.ErrOutsideRequest) {
				t.Errorf("got %v, want reqctx.ErrOutsideRequest", err)
			}
		})
	}
}
