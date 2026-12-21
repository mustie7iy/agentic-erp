package einvoicing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// sale is a posted USD invoice of a UAE company: a standard-rated and a
// zero-rated item.
func sale() Sale {
	due := time.Date(2026, 4, 9, 0, 0, 0, 0, time.UTC)
	return Sale{ID: uuid.New(), Number: "CI100001", Kind: saleInvoice, Status: salePosted, IssueDate: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC),
		DueDate: &due, Currency: "USD", Exponent: 2, Net: 300000, Tax: 10000, Gross: 310000, LocalTax: 36725, LocalCurrency: "AED", Location: "AE",
		Lines: []SaleLine{{No: 1, Description: "Chairs", Net: 200000, Tax: 10000, TaxCode: "S5", Category: "S", Percent: "5.000000"},
			{No: 2, Description: "Export freight", Net: 100000, TaxCode: "Z0", Category: "Z", Percent: "0.000000"}},
		LocalCodes: map[string]LocalAmounts{"S5": {Base: 734500, Tax: 36725}, "Z0": {Base: 367250}}, Rate: "3.672500000000"}
}

func seller() Seller {
	return Seller{Company: Company{Code: "5000", Name: "Maple Gulf Trading"}, TRN: "100234567800003",
		Address: &Address{Line1: "Gulf Tower", City: "Dubai", Subentity: "AE-DU", Country: "AE"},
		Legal:   &Legal{ID: "DED-123456", Type: "TL", Agency: "Dubai Department of Economy and Tourism"}, Account: "AE070331234567890123456"}
}

func buyer() Buyer {
	return Buyer{Number: "BP1", Name: "Desert Rose", TRN: "100987654300003", Address: &Address{Line1: "Al Wasl Road", City: "Dubai", Subentity: "dxb", Country: "AE"}}
}

// valid is sale's document, which passes every rule and has no finding:
// its lines state their VAT and amount in AED (BTAE-08, BTAE-10) from the
// entry's local amounts per code.
func valid(t *testing.T) Document {
	t.Helper()
	d, found := buildDocument(sale(), seller(), buyer(), nil)
	if f := Check(d); len(f) > 0 {
		t.Fatalf("Check of the valid document: got %v, want none", f)
	}
	if len(found) > 0 {
		t.Fatalf("its findings: got %v, want none", found)
	}
	if got := words(int64(*d.Lines[0].AccountingTax), int64(*d.Lines[0].AccountingAmount), int64(*d.Lines[1].AccountingTax), int64(*d.Lines[1].AccountingAmount)); got != "36725 771225 0 367250" {
		t.Fatalf("its lines in AED: got %s, want 36725 771225 0 367250", got)
	}
	if d.AccountingTax == nil {
		t.Fatal("its VAT in AED: got none, want 36725")
	}
	if got := words(d.TaxCurrency, int64(*d.AccountingTax)); got != "AED 36725" {
		t.Fatalf("its VAT in AED: got %s, want AED 36725", got)
	}
	return d
}

func words(v ...any) string { return strings.TrimSpace(fmt.Sprintln(v...)) }

// TestRoundTrip: what RenderPINTAE writes, ParsePINTAE reads back as the
// same document, and the rules accept it (ADR-0061 As built E2), an
// invoice and a credit note, in AED and in another currency.
func TestRoundTrip(t *testing.T) {
	credit := sale()
	credit.Kind, credit.Currency, credit.ReferenceNumber = saleCreditMemo, "AED", ptr("CI099999")
	for name, d := range map[string]Document{
		"a tax invoice in USD": valid(t),
		"a tax credit note in AED": func() Document {
			d, _ := buildDocument(credit, seller(), buyer(), &Reason{Code: "DL8.61.1.C", Text: "Price reduced & <corrected>"})
			return d
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			back, err := ParsePINTAE(RenderPINTAE(d), currency.SeededExponent)
			if err != nil {
				t.Fatalf("ParsePINTAE: %v", err)
			}
			if f := Check(back); len(f) > 0 {
				t.Errorf("Check of the parsed document: got %v, want none", f)
			}
			if got, want := RenderPINTAE(back), RenderPINTAE(d); string(got) != string(want) {
				t.Errorf("rendered again after parsing: got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// mixed is an AED invoice of a standard-rated, a zero-rated, two exempt
// (bare land and local passenger transport) and an out-of-scope item.
func mixed() Sale {
	s := sale()
	s.Currency, s.LocalCodes, s.Net, s.Gross = "AED", nil, 360000, 370000
	s.Lines = append(s.Lines, SaleLine{No: 3, Description: "Plot 7", Net: 30000, TaxCode: "E0", Category: "E", Percent: "0.000000", Exemption: "DL8.46.3"},
		SaleLine{No: 4, Description: "Staff bus", Net: 20000, TaxCode: "E1", Category: "E", Percent: "0.000000", Exemption: "DL8.46.4"},
		SaleLine{No: 5, Description: "Free zone transfer", Net: 10000, TaxCode: "OS", Category: "O", Percent: "0.000000"})
	return s
}

// TestCategories (V029): exempt and out-of-scope lines state no rate, an
// exempt one its exemption reason code; one subtotal per category, the
// exempt and out-of-scope ones without a rate; the document renders,
// parses back and passes the rules.
func TestCategories(t *testing.T) {
	d, found := buildDocument(mixed(), seller(), buyer(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	if f := Check(d); len(f) > 0 {
		t.Fatalf("Check: got %v, want none", f)
	}
	var subtotals []string
	for _, st := range d.Subtotals {
		subtotals = append(subtotals, fmt.Sprintf("%s/%s/%d/%d", st.Category, st.Percent, st.Taxable, st.Tax))
	}
	if got, want := strings.Join(subtotals, " "), "S/5/200000/10000 Z/0/100000/0 E//50000/0 O//10000/0"; got != want {
		t.Errorf("subtotals: got %s, want %s", got, want)
	}
	if got := words(d.Lines[2].ExemptionCode, d.Lines[3].ExemptionCode, d.Lines[4].ExemptionCode == "", d.Lines[4].Percent == ""); got != "DL8.46.3 DL8.46.4 true true" {
		t.Errorf("the exempt and out-of-scope lines: got %s, want DL8.46.3 DL8.46.4 true true", got)
	}
	content := RenderPINTAE(d)
	for _, want := range []string{
		`<cac:ClassifiedTaxCategory><cbc:ID>E</cbc:ID><cbc:TaxExemptionReasonCode>DL8.46.3</cbc:TaxExemptionReasonCode><cac:TaxScheme>`,
		`<cac:ClassifiedTaxCategory><cbc:ID>O</cbc:ID><cac:TaxScheme>`,
		`<cbc:TaxAmount currencyID="AED">0.00</cbc:TaxAmount><cac:TaxCategory><cbc:ID>E</cbc:ID><cac:TaxScheme>`,
		`<cac:TaxCategory><cbc:ID>O</cbc:ID><cac:TaxScheme>`,
	} {
		if !strings.Contains(string(content), want) {
			t.Errorf("the XML lacks %s", want)
		}
	}
	back, err := ParsePINTAE(content, currency.SeededExponent)
	if err != nil {
		t.Fatalf("ParsePINTAE: %v", err)
	}
	if f := Check(back); len(f) > 0 {
		t.Errorf("Check of the parsed document: got %v, want none", f)
	}
	if got := RenderPINTAE(back); string(got) != string(content) {
		t.Errorf("rendered again after parsing: got\n%s\nwant\n%s", got, content)
	}
	if _, r := Received(content, currency.SeededExponent); r != nil {
		t.Errorf("received: got %v, want it read", r)
	}
	if !fits("AE", "5") || fits("AE", "-5") {
		t.Error("a reverse-charge line's rate: got it refused or a negative one taken, want 5 taken (ALIGNED-IBRP-AE-05-AE)")
	}
}

// exported makes valid's document an export (V022): its buyer in Oman,
// named by the predefined address and no TRN, the goods delivered there.
func exported(d *Document) {
	d.TransactionType = exportFlags
	d.Buyer.EndpointScheme, d.Buyer.Endpoint, d.Buyer.TRN = EndpointScheme, exportEndpoint, ""
	d.Buyer.Address = Address{Line1: "Way 3109", City: "Muscat", Subentity: "MA", Country: "OM"}
	delivery := d.Buyer.Address
	d.Delivery = &delivery
}

// TestRules: each mandatory field missing or malformed is named by its
// rule and business term.
func TestRules(t *testing.T) {
	cases := []struct {
		name, rule string
		change     func(d *Document)
	}{
		{"another specification", "IBT-024", func(d *Document) { d.Customization = "urn:other" }},
		{"another profile", "IBT-023", func(d *Document) { d.Profile = "" }},
		{"another kind", "IBT-003", func(d *Document) { d.Kind = "debit_note" }},
		{"a credit note's type code on an invoice", "IBT-003", func(d *Document) { d.TypeCode = TypeTaxCreditNote }},
		{"no number", "IBT-001", func(d *Document) { d.Number = "" }},
		{"seven transaction flags", "BTAE-02", func(d *Document) { d.TransactionType = "0000000" }},
		{"no VAT in AED", "IBT-006", func(d *Document) { d.AccountingTax = nil }},
		{"an AED document with a tax currency", "IBT-006", func(d *Document) { d.Currency = "AED" }},
		{"a credit note naming no invoice", "IBT-025", func(d *Document) {
			d.Kind, d.TypeCode, d.Reason = KindTaxCreditNote, TypeTaxCreditNote, &Reason{Code: "C", Text: "T"}
		}},
		{"a credit note without its reason", "BTAE-03", func(d *Document) { d.Kind, d.TypeCode, d.Reference = KindTaxCreditNote, TypeTaxCreditNote, "CI1" }},
		{"an invoice with a reason", "BTAE-03", func(d *Document) { d.Reason = &Reason{Code: "C", Text: "T"} }},
		{"a seller without TRN", "IBG-04", func(d *Document) { d.Seller.TRN = "" }},
		{"a seller's endpoint not its TRN's", "IBG-04", func(d *Document) { d.Seller.Endpoint = "1111111111" }},
		{"a buyer's endpoint of another scheme", "IBG-07", func(d *Document) { d.Buyer.EndpointScheme = "0088" }},
		{"a buyer without name, line 1 or city", "IBG-07", func(d *Document) { d.Buyer.Name, d.Buyer.Address.Line1, d.Buyer.Address.City = "", "", "" }},
		{"a buyer abroad", "IBG-07", func(d *Document) { d.Buyer.Address.Country = "" }},
		{"a seller's emirate unknown", "IBG-04", func(d *Document) { d.Seller.Address.Subentity = "DUBAI" }},
		{"no payment means", "IBT-081", func(d *Document) { d.PaymentMeans = "" }},
		{"no line", "IBG-25", func(d *Document) { d.Lines = nil }},
		{"a line without quantity", "IBG-25", func(d *Document) { d.Lines[0].Quantity = "0" }},
		{"a line without name", "IBG-25", func(d *Document) { d.Lines[0].Name = "" }},
		{"a line of an unknown category", "IBG-25", func(d *Document) { d.Lines[0].Category = "K" }},
		{"a standard line at zero", "IBG-25", func(d *Document) { d.Lines[0].Percent = "0" }},
		{"a zero-rated line at a rate", "IBG-25", func(d *Document) { d.Lines[1].Percent = "5" }},
		{"a line below zero", "IBG-25", func(d *Document) { d.Lines[1].Price = -1 }},
		{"lines not the net", "IBG-22", func(d *Document) { d.LineTotal++ }},
		{"net and VAT not the gross", "IBG-22", func(d *Document) { d.Payable++ }},
		{"a subtotal not its lines'", "IBG-23", func(d *Document) { d.Subtotals[0].Taxable++ }},
		{"a category without subtotal", "IBG-23", func(d *Document) { d.Subtotals = d.Subtotals[:1] }},
		{"subtotals not the VAT", "IBG-23", func(d *Document) { d.Subtotals[0].Tax++ }},
		{"a zero-rated subtotal with VAT", "IBG-23", func(d *Document) { d.Subtotals[0].Tax--; d.Subtotals[1].Tax++ }},
		{"an exempt line at a rate", "IBG-25", func(d *Document) { d.Lines[1].Category = "E"; d.Lines[1].ExemptionCode = "DL8.46.1" }},
		{"an out-of-scope line at a rate", "IBG-25", func(d *Document) { d.Lines[1].Category, d.Lines[1].Percent = "O", "-1" }},
		{"an exempt line without its reason", "IBT-186", func(d *Document) { d.Lines[1].Category, d.Lines[1].Percent = "E", "" }},
		{"an exempt line of another reason", "IBT-186", func(d *Document) {
			d.Lines[1].Category, d.Lines[1].Percent, d.Lines[1].ExemptionCode = "E", "", "VATEX-EU-79-C"
		}},
		{"a standard line with an exemption reason", "IBT-186", func(d *Document) { d.Lines[0].ExemptionCode = "DL8.46.1" }},
		{"a tax invoice of out-of-scope lines only", "IBT-151", func(d *Document) {
			for i := range d.Lines {
				d.Lines[i].Category, d.Lines[i].Percent = "O", ""
			}
		}},
		{"a line's rate not a number", "IBG-25", func(d *Document) { d.Lines[0].Percent = "five" }},
		{"a commercial credit note's type code on an invoice", "IBT-003", func(d *Document) { d.TypeCode = TypeCommercialCreditNote }},
		{"a commercial invoice with a standard-rated line", "IBT-151", func(d *Document) { d.TypeCode = TypeCommercialInvoice }},
		{"a commercial invoice that is a summary invoice", "BTAE-02", func(d *Document) {
			d.TypeCode, d.TransactionType = TypeCommercialInvoice, "00010000"
		}},
		{"an export's buyer in the UAE", "IBG-07", func(d *Document) { exported(d); d.Buyer.Address.Country = "AE" }},
		{"an export's buyer without its subdivision", "IBG-07", func(d *Document) { exported(d); d.Buyer.Address.Subentity = "" }},
		{"an export's buyer without its electronic address", "IBG-07", func(d *Document) { exported(d); d.Buyer.Endpoint = "" }},
		{"an export without its deliver-to address", "IBG-13", func(d *Document) { exported(d); d.Delivery = nil }},
		{"an export delivered abroad without a city", "IBG-13", func(d *Document) { exported(d); d.Delivery.City = "" }},
		{"an export delivered abroad without its subdivision", "IBG-13", func(d *Document) { exported(d); d.Delivery.Subentity = "" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := valid(t)
			d.Lines = append([]Line(nil), d.Lines...)
			d.Subtotals = append([]Subtotal(nil), d.Subtotals...)
			c.change(&d)
			var terms []string
			for _, f := range Check(d) {
				terms = append(terms, f.Term)
			}
			if len(terms) == 0 || !strings.Contains(strings.Join(terms, " "), c.rule) {
				t.Errorf("got %v, want %s among them", terms, c.rule)
			}
		})
	}
}

// TestBuildFindings: a seller whose TRN is its tax group's and a blocked
// buyer are named; a party without an address or TRN renders empty
// fields for the rules to name.
func TestBuildFindings(t *testing.T) {
	member := seller()
	member.Member = true
	blocked := Buyer{Name: "*****", Blocked: true}
	d, found := buildDocument(sale(), member, blocked, nil)
	var got []string
	for _, f := range found {
		got = append(got, f.Term)
	}
	if strings.Join(got, " ") != "IBT-034 IBG-07" {
		t.Errorf("findings: got %v, want IBT-034 IBG-07", got)
	}
	unposted := sale()
	unposted.LocalCodes, unposted.Rate = nil, ""
	var terms []string
	u, _ := buildDocument(unposted, seller(), buyer(), nil)
	for _, f := range Check(u) {
		terms = append(terms, f.Rule+" "+f.Term)
	}
	if got, want := strings.Join(terms, ", "), "einvoicing.pint_ae.exchange_rate BTAE-04, einvoicing.pint_ae.aed_total BTAE-20, "+
		"einvoicing.pint_ae.line_aed BTAE-08, einvoicing.pint_ae.line_aed BTAE-08, einvoicing.pint_ae.line_aed BTAE-10, "+
		"einvoicing.pint_ae.line_aed BTAE-10"; got != want {
		t.Errorf("a document not in AED not posted: got %s, want %s", got, want)
	}
	exempt := sale()
	exempt.Currency = "AED"
	exempt.Lines = append(exempt.Lines, SaleLine{No: 3, Description: "Bare land", Net: 1, TaxCode: "E0", Category: "E", Percent: "0"},
		SaleLine{No: 4, Description: "Gold", Net: 1, TaxCode: "RC", Category: "AE", Percent: "5"})
	ex, found := buildDocument(exempt, seller(), buyer(), nil)
	var rc []string
	for _, f := range Check(ex) {
		if f.Rule == "einvoicing.pint_ae.reverse_charge" && strings.HasPrefix(f.Message, "line 4:") {
			rc = append(rc, f.Term)
		}
	}
	if got := words(len(found), rc); got != "0 [BTAE-09 IBT-157]" {
		t.Errorf("a reverse-charge line without its goods type and GTIN: got %s findings and %s, want none and BTAE-09 IBT-157 from the rules", got, rc)
	}
	if l := ex.Lines[2]; l.AccountingTax != nil || l.AccountingAmount == nil || *l.AccountingAmount != 1 {
		t.Errorf("an exempt line in AED: got BTAE-08 %v BTAE-10 %v, want no VAT in AED (IBR-163-AE) and its amount", l.AccountingTax, l.AccountingAmount)
	}
	if got := words(d.Seller.Endpoint == "", d.Buyer.Endpoint == "", d.Buyer.Address.Country == ""); got != "true true true" {
		t.Errorf("no seller endpoint, no buyer endpoint, no buyer address: got %s, want true true true", got)
	}
	if got := plainPercent("12"); got != "12" {
		t.Errorf("plainPercent(12): got %q, want 12", got)
	}
}

// TestParseRefusals: a document with a DTD, malformed XML, an empty one,
// unknown currencies, an amount of another currency, more decimals than
// its currency's or not a decimal, and dates that are not dates are not
// read; an amount of fewer decimals is (an XML Schema decimal, T65c).
func TestParseRefusals(t *testing.T) {
	good := string(RenderPINTAE(valid(t)))
	cases := map[string]string{
		"a DTD":                       strings.Replace(good, "<Invoice", `<!DOCTYPE Invoice [<!ENTITY x "y">]><Invoice`, 1),
		"malformed XML":               good[:len(good)-5],
		"nothing":                     "",
		"an unknown currency":         strings.ReplaceAll(good, "USD", "XXX"),
		"an amount in another":        strings.Replace(good, `<cbc:LineExtensionAmount currencyID="USD">`, `<cbc:LineExtensionAmount currencyID="EUR">`, 1),
		"an amount of three decimals": strings.Replace(good, `>3000.00<`, `>3000.000<`, 1),
		"an issue date":               strings.Replace(good, "<cbc:IssueDate>2026-03-10", "<cbc:IssueDate>10.03.2026", 1),
		"a due date":                  strings.Replace(good, "<cbc:DueDate>2026-04-09", "<cbc:DueDate>soon", 1),
		"an unknown tax currency":     strings.Replace(good, `currencyID="AED"`, `currencyID="ZZZ"`, 1),
		"a tax amount in AED of three decimals": strings.Replace(good, `<cbc:TaxAmount currencyID="AED">367.25`,
			`<cbc:TaxAmount currencyID="AED">367.250`, 1),
		"an amount not a decimal": strings.Replace(good, `>3000.00<`, `>3,000<`, 1),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if content == good {
				t.Fatal("the case changed nothing")
			}
			if _, err := ParsePINTAE([]byte(content), currency.SeededExponent); err == nil {
				t.Error("got nil error, want a refusal")
			}
		})
	}
	d, err := ParsePINTAE([]byte(strings.Replace(good, `<cbc:TaxAmount currencyID="AED">367.25`, `<cbc:TaxAmount currencyID="AED">367.2`, 1)),
		currency.SeededExponent)
	if err != nil || d.AccountingTax == nil || *d.AccountingTax != 36720 {
		t.Errorf("a tax amount in AED of one decimal: got %v (%v), want 36720", d.AccountingTax, err)
	}
	if _, err := ParsePINTAE([]byte(strings.Replace(good, "<cbc:DueDate>2026-04-09</cbc:DueDate>", "", 1)), currency.SeededExponent); err != nil {
		t.Errorf("without a due date: got %v, want none", err)
	}
	if _, err := ParsePINTAE([]byte(cases["an amount of three decimals"]), currency.SeededExponent); !errors.Is(err, errPrecision) {
		t.Errorf("three decimals: got %v, want errPrecision", err)
	}
	if !errors.Is(noDirectives([]byte(cases["a DTD"])), errDTD) {
		t.Error("a DTD: got another error, want errDTD")
	}
}

// failingStore refuses every write.
type failingStore struct{ blobstore.Dir }

func (failingStore) Put(context.Context, string, []byte, blobstore.PutOptions) error {
	return errors.New("store down")
}

// TestKeepRefusesADefect: a render whose XML does not parse back, or
// fails the rules once parsed back, is a defect and is never kept; a
// store that does not take the XML is the machinery's failure (503).
func TestKeepRefusesADefect(t *testing.T) {
	unknown := valid(t)
	unknown.Currency = "XXX"
	failing := valid(t)
	failing.Number = ""
	for name, d := range map[string]Document{"does not parse back": unknown, "fails the rules": failing} {
		t.Run(name, func(t *testing.T) {
			e := &Endpoints{Objects: blobstore.Dir{Root: t.TempDir()}}
			o := OutgoingEInvoice{CustomerInvoiceNumber: "CI1"}
			err := e.keep(context.Background(), uuid.New(), d, &o)
			if err == nil {
				t.Error("got nil error, want the defect named")
			}
			if o.Status == StatusValid {
				t.Errorf("status: got %s, want not valid", o.Status)
			}
		})
	}
	e := &Endpoints{Objects: failingStore{}}
	o := OutgoingEInvoice{}
	if err := e.keep(context.Background(), uuid.New(), valid(t), &o); problem.From(err).Code != "platform.unavailable" {
		t.Errorf("a store down: got %v, want platform.unavailable", err)
	}
}

// TestWriteFindsItValid: a render that finds the row made valid by
// another request since it read it answers that row, unchanged and not
// new (the upsert's guard).
func TestWriteFindsItValid(t *testing.T) {
	ctx := context.Background()
	tenant, actor := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test's transaction is never committed; rolling it back cannot lose anything
	d := valid(t)
	o := OutgoingEInvoice{ID: uuid.Must(uuid.NewV7()), LegalEntityID: uuid.New(), CustomerInvoiceID: uuid.New(), CustomerInvoiceNumber: "CI1",
		CustomerID: uuid.New(), Kind: d.Kind, TypeCode: d.TypeCode, TransactionType: d.TransactionType, IssueDate: d.IssueDate, Currency: "AED", Exponent: 2,
		Specification: PINTAECustomization, Status: StatusValid, SHA256: make([]byte, 32), Size: ptr(int64(10)), ContentRef: ptr("k"),
		CustomerDocument: DocumentCustomerInvoice}
	p := reqctx.Principal{ID: actor, TenantID: tenant}
	if _, err := tx.Exec(ctx, `INSERT INTO einvoicing.outgoing_einvoice (tenant_id, id, legal_entity_id, customer_invoice_id, customer_invoice_number,
			customer_id, kind, type_code, issue_date, currency, net_amount, tax_amount, gross_amount, specification, status, sha256, size, content_ref,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'CI1', $5, 'invoice', '380', '2026-03-10', 'AED', 0, 0, 0, $6, 'valid', $7, 10, 'k', $8, $8)`,
		tenant, o.ID, o.LegalEntityID, o.CustomerInvoiceID, o.CustomerID, PINTAECustomization, o.SHA256, actor); err != nil {
		t.Fatal(err)
	}
	again := o
	again.ID, again.Status, again.Problems, again.SHA256, again.Size, again.ContentRef = uuid.Must(uuid.NewV7()), StatusInvalid,
		[]Finding{{Rule: "r"}}, nil, nil, nil
	got, created, err := (&Endpoints{}).write(ctx, tx, p, again, Company{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if w := words(got.ID, created, got.Status); w != words(o.ID, false, StatusValid) {
		t.Errorf("got %s, want the valid row %v, not new", w, o.ID)
	}
}
