package taxfiling

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/csvcell"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// The FTA VAT Audit File's format (ADR-0061 As built T65g): the FTA's
// "Requirements Document for Tax Accounting Software" (October 2017),
// section 4 (p. 10) and Appendix 5 (pp. 28-33), every page cited below by
// the number printed on it. One CSV file (p. 10, p. 14) holding the
// appendix's four tables in its order, each listing table followed by its
// totals row (pp. 29, 31, 32), each table and totals row headed by a row
// of its field names as the appendix writes them (decided by default:
// the document shows the field names, not whether a header row is
// written). UTF-8 without a byte order mark and CRLF line ends (decided
// by default: the document names neither; RFC 4180's line end).

// FAFVersion is the FAF's version (Appendix 5, FAFVersion's default, p. 28).
const FAFVersion = "FAFv1.0.0"

// fafKind is how a field is written and checked (Appendix 5's data types
// and the notes on them, p. 33).
type fafKind int

const (
	// fafText is a name or a description, String[N]: cut to its maximum
	// length in characters (decided by default: the notes give [N] as the
	// maximum length, not what to do with a longer value).
	fafText fafKind = iota
	// fafIdent is a number, a code or a reference, String[N]: refused
	// when longer (tax.audit_file_value_too_long), since a cut one would
	// name another document.
	fafIdent
	// fafDecimal is Decimal[14,2]: at most 14 digits, 2 of them after the
	// point ("1.23 will satisfy [3,2] while 123.12 will not", p. 33).
	fafDecimal
	// fafLong is Long, a whole number.
	fafLong
	// fafDate is Date, DD-MM-YYYY (the notes' default, p. 33).
	fafDate
)

type fafField struct {
	name   string
	kind   fafKind
	length int // String[N]'s N
}

func text(name string, n int) fafField  { return fafField{name: name, kind: fafText, length: n} }
func ident(name string, n int) fafField { return fafField{name: name, kind: fafIdent, length: n} }
func amount(name string) fafField       { return fafField{name: name, kind: fafDecimal} }
func long(name string) fafField         { return fafField{name: name, kind: fafLong} }
func date(name string) fafField         { return fafField{name: name, kind: fafDate} }

// The tables' fields in Appendix 5's order, names and types.
var (
	// 1. Company Information Table, one row (p. 28).
	fafCompanyTable = []fafField{text("TaxablePersonNameEn", 100), text("TaxablePersonNameAr", 100), ident("TRN", 15),
		text("TaxAgencyName", 100), ident("TAN", 20), text("TaxAgentName", 100), ident("TAAN", 20), date("PeriodStart"), date("PeriodEnd"),
		date("FAFCreationDate"), text("ProductVersion", 100), ident("FAFVersion", 20)}
	// 2. Supplier (Purchase Listing) Table (pp. 28-29) and its totals row
	// (pp. 29-30).
	fafSupplierTable = []fafField{text("SupplierName", 100), text("SupplierCountry", 50), ident("SupplierTRN", 15), date("InvoiceDate"),
		ident("InvoiceNo", 50), ident("PermitNo", 20), ident("TransactionID", 20), long("LineNo"), text("ProductDescription", 250),
		amount("PurchaseValueAED"), amount("VATValueAED"), ident("TaxCode", 2), ident("FCYCode", 3), amount("PurchaseFCY"), amount("VATFCY")}
	fafSupplierTotals = []fafField{amount("PurchaseTotalAED"), amount("VATTotalAED"), long("TransactionCountTotal")}
	// 3. Customer (Supply Listing) Table (pp. 30-31) and its totals row
	// (p. 31). "Customer Name" is written as the appendix writes it, with
	// its space (p. 30), unlike every other field name.
	fafCustomerTable = []fafField{text("Customer Name", 100), text("CustomerCountry", 50), ident("CustomerTRN", 15), date("InvoiceDate"),
		ident("InvoiceNo", 50), ident("TransactionID", 20), long("LineNo"), text("ProductDescription", 250), amount("SupplyValueAED"),
		amount("VATValueAED"), ident("TaxCode", 20), text("Country", 50), ident("FCYCode", 3), amount("SupplyFCY"), amount("VATFCY")}
	fafCustomerTotals = []fafField{amount("SupplyTotalAED"), amount("VATTotalAED"), long("TransactionCountTotal")}
	// 4. General Ledger Table (pp. 31-32) and its totals row (p. 32).
	fafLedgerTable = []fafField{date("TransactionDate"), ident("AccountID", 20), text("AccountName", 100), text("TransactionDescription", 250),
		text("Name", 100), ident("TransactionID", 50), ident("SourceDocumentID", 50), ident("SourceType", 20), amount("Debit"),
		amount("Credit"), amount("Balance")}
	fafLedgerTotals = []fafField{amount("TotalDebit"), amount("TotalCredit"), long("TransactionCountTotal"), ident("GLTCurrency", 3)}
)

// fafAmount is an amount in minor units of a currency with exp digits.
type fafAmount struct {
	v   money.Minor
	exp int
}

// fafRow is a row's values in its table's field order (string, time.Time,
// int64 or fafAmount by the field's kind) and what it is, for a refusal
// (an invoice's line, an account's line).
type fafRow struct {
	what   string
	txn    string         // a listing or ledger row's TransactionID, which its totals row counts
	sums   [2]money.Minor // what its totals row adds up: a listing's value and VAT in AED, the ledger's debit and credit
	values []any
}

// fafTable is a table with its rows.
type fafTable struct {
	fields []fafField
	rows   []fafRow
}

// fafWrite writes the tables in their order, each headed by its field
// names: the file's bytes, or the problem that refuses a value.
func fafWrite(tables []fafTable) ([]byte, error) {
	var b bytes.Buffer
	for _, t := range tables {
		names := make([]string, len(t.fields))
		for i, f := range t.fields {
			names[i] = f.name
		}
		b.WriteString(strings.Join(names, ","))
		b.WriteString("\r\n")
		for _, r := range t.rows {
			cells := make([]string, len(t.fields))
			for i, f := range t.fields {
				cell, err := f.cell(r.values[i], r.what)
				if err != nil {
					return nil, err
				}
				cells[i] = cell
			}
			b.WriteString(strings.Join(cells, ","))
			b.WriteString("\r\n")
		}
	}
	return b.Bytes(), nil
}

// cell is a value as the field writes it. Every text loses its commas and
// line breaks, each replaced by a space: "As ',' is used as a separator,
// please ensure that this character is not used in any of the fields"
// (p. 33), so the literal reading is that no field holds one and nothing
// is quoted (decided by default: replacing rather than refusing, which
// would refuse every file of a company with a supplier named "Acme, LLC");
// and a text that begins as a formula does is kept as text by a leading
// apostrophe (csvcell.Neutral, OWASP's advice, decided by default). An
// empty string, 0.00, 0 and 31-12-9999 are the notes' defaults (p. 33).
func (f fafField) cell(v any, what string) (string, error) {
	switch f.kind {
	case fafText:
		s := csvcell.Neutral(fafClean(v.(string)))
		if utf8.RuneCountInString(s) > f.length {
			s = string([]rune(s)[:f.length])
		}
		return s, nil
	case fafIdent:
		s := csvcell.Neutral(fafClean(v.(string)))
		if n := utf8.RuneCountInString(s); n > f.length {
			return "", valueTooLong(f, what, n)
		}
		return s, nil
	case fafDecimal:
		return f.decimal(v.(fafAmount), what)
	case fafLong:
		return strconv.FormatInt(v.(int64), 10), nil
	default:
		t := v.(time.Time)
		if t.IsZero() {
			return "31-12-9999", nil
		}
		return t.Format("02-01-2006"), nil
	}
}

// fafClean replaces commas and line breaks with spaces (cell).
func fafClean(s string) string {
	return strings.NewReplacer(",", " ", "\r", " ", "\n", " ").Replace(s)
}

// decimal writes an amount with two decimals, refusing one that
// Decimal[14,2] cannot hold: more than 12 digits before the point, or a
// third decimal of a currency with three that is not 0 (decided by
// default: never rounded, as no rule says how).
func (f fafField) decimal(a fafAmount, what string) (string, error) {
	cents := a.v
	switch {
	case a.exp < 2:
		for i := a.exp; i < 2; i++ {
			if cents > 1e15 || cents < -1e15 {
				return "", notRepresentable(f, what)
			}
			cents *= 10
		}
	case a.exp > 2:
		div := money.Minor(1)
		for i := 2; i < a.exp; i++ {
			div *= 10
		}
		if cents%div != 0 {
			return "", notRepresentable(f, what)
		}
		cents /= div
	}
	const most = 99_999_999_999_999 // 14 digits
	if cents > most || cents < -most {
		return "", notRepresentable(f, what)
	}
	sign, abs := "", cents
	if cents < 0 {
		sign, abs = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, abs/100, abs%100), nil
}

func valueTooLong(f fafField, what string, n int) error {
	return problem.New(http.StatusUnprocessableEntity, "tax.audit_file_value_too_long", "Value too long",
		fmt.Sprintf("The FTA VAT Audit File's %s holds at most %d characters (String[%d], Appendix 5); %s's has %d.", f.name, f.length, f.length, what, n))
}

func notRepresentable(f fafField, what string) error {
	return problem.New(http.StatusUnprocessableEntity, "tax.audit_file_amount_not_representable", "Amount not representable",
		fmt.Sprintf("The FTA VAT Audit File's %s holds at most 12 digits before the point and 2 after (Decimal[14,2], Appendix 5); %s's does not.",
			f.name, what))
}
