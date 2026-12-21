package taxfiling

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// What an audit file is built from (ADR-0061 §10: through the published
// APIs of the contexts that own it, which the composition root wires).

// TaxDocument is a posted purchase or supply document as the audit file
// lists it (Appendix 1's "Source Documents", pp. 14-15): its number as
// issued (InvoiceNo: the supplier's, or the ERP's on a supply), its
// number in the ERP, unique in its company (TransactionID, "any reference
// ID identifying the transaction", with its company's code), its date
// (InvoiceDate), business partner, currency, lines, and its journal
// entry's tax items, whose amounts in the company's currency the lines'
// values in AED are shared out of. Credit is true for a credit memo or a
// subsequent credit, whose values the file gives negative (decided by
// default: the appendix gives values, not their sign). A document
// reversed is listed by its own date as posted, whenever it was reversed,
// and its reversal as a document of its own: its lines with Credit
// turned, dated on the reversal's posting date, with the reversal entry's
// tax items (decided by default), so a period's file does not change
// with a later reversal.
type TaxDocument struct {
	ID             uuid.UUID
	Credit         bool
	Number         string
	DocumentNumber string
	Date           time.Time
	PartnerID      uuid.UUID
	Currency       string
	Exponent       int
	Entry          ledger.EntryRef
	Items          []ledger.TaxItem
	Lines          []TaxDocumentLine
}

// TaxDocumentLine is a line: its number, description, net amount, its tax
// when the document states it per line (nil when only the entry's tax
// items carry it, as a supplier invoice's) and its tax code ("" for none).
type TaxDocumentLine struct {
	No          int32
	Description string
	Net         money.Minor
	Tax         *money.Minor
	Code        string
}

// AuditParty is a business partner as the audit file names it: its name
// (masked when its personal data is blocked, ADR-0079), the ISO 3166-1
// code of its legal address's country ("" for none) and its UAE TRN (""
// for none).
type AuditParty struct {
	Name, CountryCode, TRN string
}

// LedgerLine is a leading ledger line with its source type (Appendix 1's
// "Source type", p. 15: AR, AR - Cancel, AP, AP - Cancel, Cash Book
// Entries or Journal Entries), which the composition root gives by the
// document types the posting contexts own.
type LedgerLine struct {
	ledger.AuditLine
	SourceType string
}

// The source types (Appendix 1, p. 15).
const (
	SourceAR        = "AR"
	SourceARCancel  = "AR - Cancel"
	SourceAP        = "AP"
	SourceAPCancel  = "AP - Cancel"
	SourceCashBook  = "Cash Book Entries"
	SourceJournal   = "Journal Entries"
	fafLedgerAED    = "AED"
	fafNoCurrency   = "XXX" // FCYCode's default (p. 29; "Xxx" on p. 31, decided by default as ISO 4217's code for no currency)
	fafOutOfScope   = "OS"  // the product's own code for out of scope, as the UAE pack names its own (Appendix 3 gives its codes as examples, pp. 20-25, read as leaving room for one on the FTA copy of 2026-12-20; A003 quotes an explicit permission from the product owner's copy)
	accountingInAED = "AED"
)

// AuditSources reads what an audit file lists, in the caller's
// transaction, each without company access (the caller checked it):
// Purchases and Supplies a company's posted supplier and customer
// documents dated in a period, by date and number, with their entries'
// tax items; Parties business partners on a day (an id of none left
// out); Ledger the
// companies' leading ledger lines posted in a period, in the general
// ledger table's order (ledger.Archive.LeadingLines).
type AuditSources interface {
	Purchases(ctx context.Context, company uuid.UUID, from, to time.Time) ([]TaxDocument, error)
	Supplies(ctx context.Context, company uuid.UUID, from, to time.Time) ([]TaxDocument, error)
	Parties(ctx context.Context, ids []uuid.UUID, day time.Time) (map[uuid.UUID]AuditParty, error)
	Ledger(ctx context.Context, companies []uuid.UUID, from, to time.Time, fn func(LedgerLine) error) error
}

// TaxCodes reads a company's tax code as it was on a day (ledger.Accounts).
type TaxCodes interface {
	TaxCode(ctx context.Context, legalEntity uuid.UUID, code string, date time.Time) (ledger.TaxCode, bool, error)
}

// fafScope is what one audit file covers: the registration's companies
// (registrant first), the registrant's name, its TRN in clear, the
// period and the file's creation day and product.
type fafScope struct {
	code                string // the registration's
	entities            []uuid.UUID
	companies           map[uuid.UUID]string // the entities' codes
	name, trn           string
	from, to, createdOn time.Time
	product             string
}

// fafCounts are the rows of the three listing tables.
type fafCounts struct{ purchases, supplies, ledger int }

// fafTables builds the file's tables.
func (e *Endpoints) fafTables(ctx context.Context, s fafScope) ([]fafTable, fafCounts, error) {
	var purchases, supplies []companyDocument
	for _, le := range s.entities {
		p, err := e.Sources.Purchases(ctx, le, s.from, s.to)
		if err != nil {
			return nil, fafCounts{}, fmt.Errorf("taxfiling: purchases of audit file of %s: %w", s.code, err)
		}
		su, err := e.Sources.Supplies(ctx, le, s.from, s.to)
		if err != nil {
			return nil, fafCounts{}, fmt.Errorf("taxfiling: supplies of audit file of %s: %w", s.code, err)
		}
		purchases, supplies = append(purchases, tagged(p, le)...), append(supplies, tagged(su, le)...)
	}
	l := &fafLister{e: e, s: s, codes: map[codeKey]string{}}
	if err := l.readings(ctx); err != nil {
		return nil, fafCounts{}, err
	}
	if err := l.parties(ctx, purchases, supplies); err != nil {
		return nil, fafCounts{}, err
	}
	bought, err := l.listing(ctx, purchases, "input", false)
	if err != nil {
		return nil, fafCounts{}, err
	}
	sold, err := l.listing(ctx, supplies, "output", true)
	if err != nil {
		return nil, fafCounts{}, err
	}
	gl, err := l.ledger(ctx)
	if err != nil {
		return nil, fafCounts{}, err
	}
	boughtTotals, err := totals("the purchase listing's totals", bought)
	if err != nil {
		return nil, fafCounts{}, err
	}
	soldTotals, err := totals("the supply listing's totals", sold)
	if err != nil {
		return nil, fafCounts{}, err
	}
	glTotals, err := ledgerTotals(gl)
	if err != nil {
		return nil, fafCounts{}, err
	}
	tables := []fafTable{{fields: fafCompanyTable, rows: []fafRow{s.companyRow()}},
		{fields: fafSupplierTable, rows: bought}, {fields: fafSupplierTotals, rows: []fafRow{boughtTotals}},
		{fields: fafCustomerTable, rows: sold}, {fields: fafCustomerTotals, rows: []fafRow{soldTotals}},
		{fields: fafLedgerTable, rows: gl}, {fields: fafLedgerTotals, rows: []fafRow{glTotals}}}
	return tables, fafCounts{purchases: len(bought), supplies: len(sold), ledger: len(gl)}, nil
}

// companyDocument is a document with the company it is of.
type companyDocument struct {
	TaxDocument
	company uuid.UUID
}

func tagged(docs []TaxDocument, le uuid.UUID) []companyDocument {
	out := make([]companyDocument, len(docs))
	for i, d := range docs {
		out[i] = companyDocument{TaxDocument: d, company: le}
	}
	return out
}

// companyRow is the Company Information Table's one row (p. 28): the
// registrant's name in English; no name in Arabic, tax agency or tax
// agent, which the ERP does not hold (the notes' empty default, p. 33;
// decided by default, a tracker leaf); the TRN; the period; the day the
// file was built on the registrant's date; the product; FAFv1.0.0.
func (s fafScope) companyRow() fafRow {
	return fafRow{what: "the company information", values: []any{s.name, "", s.trn, "", "", "", "", s.from, s.to, s.createdOn, s.product, FAFVersion}}
}

type codeKey struct {
	company   uuid.UUID
	code      string
	day       time.Time
	direction string
}

// fafLister builds the listing and ledger tables, reading each partner,
// country and code once.
type fafLister struct {
	e         *Endpoints
	s         fafScope
	partners  map[uuid.UUID]AuditParty
	countries map[string]string
	codes     map[codeKey]string
	untaxed   map[uuid.UUID]config.UntaxedPurchases // by company: its pack's reading, none when absent
}

// readings reads each company's reading of a purchase line without a tax
// code (config.AuditFileSettings, its country pack's; ADR-0061 As built
// A013) from the active configuration.
func (l *fafLister) readings(ctx context.Context) error {
	doc, _, err := l.e.Settings.Document(ctx)
	if err != nil {
		return fmt.Errorf("taxfiling: configuration of audit file of %s: %w", l.s.code, err)
	}
	l.untaxed = map[uuid.UUID]config.UntaxedPurchases{}
	for le, code := range l.s.companies {
		if co := doc.Company(code); co != nil && co.TaxSettings.AuditFile != nil && co.TaxSettings.AuditFile.UntaxedPurchases != nil {
			l.untaxed[le] = *co.TaxSettings.AuditFile.UntaxedPurchases
		}
	}
	return nil
}

// omitted is the document without its lines that name no tax code when
// its company's reading omits them from the purchase listing (A013).
func (l *fafLister) omitted(d companyDocument, direction string) companyDocument {
	if u, ok := l.untaxed[d.company]; !ok || u.Treatment != config.UntaxedOmit || direction != "input" {
		return d
	}
	d.Lines = slices.DeleteFunc(slices.Clone(d.Lines), func(line TaxDocumentLine) bool { return line.Code == "" })
	return d
}

// parties reads the documents' partners on the period's last day and the
// names of their countries.
func (l *fafLister) parties(ctx context.Context, docs ...[]companyDocument) error {
	var ids []uuid.UUID
	for _, list := range docs {
		for _, d := range list {
			ids = append(ids, d.PartnerID)
		}
	}
	return l.named(ctx, ids)
}

// named reads the partners not read yet and the names of their countries.
func (l *fafLister) named(ctx context.Context, ids []uuid.UUID) error {
	if l.partners == nil {
		l.partners, l.countries = map[uuid.UUID]AuditParty{}, map[string]string{}
	}
	var missing []uuid.UUID
	for _, id := range ids {
		if _, ok := l.partners[id]; !ok && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := l.e.Sources.Parties(ctx, missing, l.s.to)
	if err != nil {
		return fmt.Errorf("taxfiling: business partners of audit file of %s: %w", l.s.code, err)
	}
	var codes []string
	for _, id := range missing {
		p, ok := found[id]
		if !ok { // a posted document's or entry's partner is never deleted
			return fmt.Errorf("taxfiling: business partner %s of audit file of %s not found", id, l.s.code)
		}
		l.partners[id] = p
		if _, ok := l.countries[p.CountryCode]; !ok && p.CountryCode != "" && !slices.Contains(codes, p.CountryCode) {
			codes = append(codes, p.CountryCode)
		}
	}
	return l.countryNames(ctx, codes)
}

// countryNames reads the names of the countries (ref.country): "the
// standard list of countries" (pp. 29, 30), decided by default as the
// ISO 3166-1 list the ERP keeps, by its English short name.
func (l *fafLister) countryNames(ctx context.Context, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `SELECT code, name FROM ref.country WHERE code = ANY($1)`, codes)
	var code, name string
	if _, err := pgx.ForEachRow(rows, []any{&code, &name}, func() error {
		l.countries[code] = name
		return nil
	}); err != nil {
		return fmt.Errorf("taxfiling: country names of audit file of %s: %w", l.s.code, err)
	}
	return nil
}

// listing is the Supplier or Customer Table's rows: one per document line,
// by InvoiceDate and, within a document, by line number (pp. 28, 30),
// documents of one date by their number and id.
func (l *fafLister) listing(ctx context.Context, docs []companyDocument, direction string, supplies bool) ([]fafRow, error) {
	slices.SortStableFunc(docs, func(a, b companyDocument) int {
		return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.Number, b.Number), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	var rows []fafRow
	for _, d := range docs {
		d = l.omitted(d, direction)
		values, err := documentValues(d.TaxDocument)
		if err != nil {
			return nil, err
		}
		for i, line := range d.Lines {
			code, err := l.appendixCode(ctx, d, line, direction)
			if err != nil {
				return nil, err
			}
			rows = append(rows, l.listingRow(d, line, code, values[i], supplies))
		}
	}
	return rows, nil
}

// listingRow is a document line's row: Supplier Table's fields (p. 29) or
// Customer Table's (pp. 30-31). PermitNo (the cargo clearance import
// permit) and Country (the destination of exported goods) are empty, the
// notes' default (p. 33): the ERP holds neither (decided by default, a
// tracker leaf). FCYCode and the foreign currency values are the
// document's own when it is not in AED, the defaults otherwise.
func (l *fafLister) listingRow(d companyDocument, line TaxDocumentLine, code string, v lineValues, supplies bool) fafRow {
	p := l.partners[d.PartnerID]
	fcy, value, tax := fafNoCurrency, fafAmount{exp: 2}, fafAmount{exp: 2}
	if d.Currency != accountingInAED {
		fcy, value, tax = d.Currency, fafAmount{v: v.net, exp: d.Exponent}, fafAmount{v: v.tax, exp: d.Exponent}
	}
	aed, vat := fafAmount{v: v.netAED, exp: 2}, fafAmount{v: v.taxAED, exp: 2}
	what, txn := fmt.Sprintf("document %s line %d", d.named(), line.No), l.s.companies[d.company]+"-"+d.DocumentNumber
	row := fafRow{what: what, txn: txn, sums: [2]money.Minor{v.netAED, v.taxAED}}
	if supplies {
		row.values = []any{p.Name, l.countries[p.CountryCode], p.TRN, d.Date, d.Number, txn, int64(line.No), line.Description, aed, vat, code, "",
			fcy, value, tax}
		return row
	}
	row.values = []any{p.Name, l.countries[p.CountryCode], p.TRN, d.Date, d.Number, "", txn, int64(line.No), line.Description, aed, vat, code,
		fcy, value, tax}
	return row
}

// named is how a refusal names a document: by its ERP number, and the
// number it was issued under when that is another (a supplier's).
func (d TaxDocument) named() string {
	if d.Number == d.DocumentNumber {
		return d.DocumentNumber
	}
	return d.DocumentNumber + " (" + d.Number + ")"
}

// appendixCode is the Appendix 3 code of a line's tax code (appendix3),
// each company's code on each day read once; a purchase line without one
// is listed under the code its company's pack names for it (A013); any
// other line without one, or with one Appendix 3 does not cover, refuses
// the file.
func (l *fafLister) appendixCode(ctx context.Context, d companyDocument, line TaxDocumentLine, direction string) (string, error) {
	if u, ok := l.untaxed[d.company]; ok && line.Code == "" && direction == "input" && u.Treatment == config.UntaxedList {
		return u.Code, nil
	}
	k := codeKey{company: d.company, code: line.Code, day: d.Date, direction: direction}
	if code, ok := l.codes[k]; ok {
		return code, nil
	}
	var code string
	if line.Code != "" {
		c, found, err := l.e.Codes.TaxCode(ctx, d.company, line.Code, d.Date)
		if err != nil {
			return "", fmt.Errorf("taxfiling: tax code %s of audit file of %s: %w", line.Code, l.s.code, err)
		}
		if found && c.Direction == direction {
			code = appendix3(c)
		}
	}
	if code == "" {
		return "", codeUnmapped(line.Code, d.named(), line.No)
	}
	l.codes[k] = code
	return code, nil
}

// appendix3 is a tax code's code in Appendix 3, "Types of VAT Supplies and
// Purchases" (pp. 20-25), by what the code is: a standard-rated supply at
// 5% SR (p. 20), a supply subject to reverse charge at 5% RC (p. 21), a
// zero-rated supply ZR (p. 21), an exempt supply EX (pp. 21-22); a
// standard-rated purchase at 5% SR, a blocked one included (p. 24), and a
// purchase subject to reverse charge at 5%, an import included ("Import
// of goods and services by registered recipient") RC (p. 24), and a
// supply under the domestic reverse charge, its supplier charging none, RC
// as p. 21 lists it, whatever its rate (ADR-0049 As built A004; pending
// the tax specialist, packs/ae/TAX-PENDING-A004.md). An out-of-scope
// code, supply or purchase, is fafOutOfScope: Appendix 3 has no type for
// what falls outside the scope of VAT (p. 20 names it beside zero rating
// and exemption, as a supply that is not standard-rated) and gives its
// codes as examples (pp. 20-25), read as leaving room for a code of the
// product's own, described in the contract (ADR-0061 As built A003). "" for any other: an adjustment, another rate,
// a zero-rated or exempt purchase (Appendix 3's purchase types are SR, RC
// and IA alone, p. 24) and the Intra GCC (IG) and amendment (OA, IA)
// types (pp. 22, 23, 25), which no ERP code is, so nothing is guessed
// (decided by default).
func appendix3(c ledger.TaxCode) string {
	five := len(c.Components) > 0
	for _, k := range c.Components {
		r, ok := new(big.Rat).SetString(k.RatePct)
		five = five && ok && r.Cmp(big.NewRat(5, 1)) == 0
	}
	switch {
	case c.Kind == "standard" && five:
		return "SR"
	case (c.Kind == "reverse_charge" || c.Kind == "import" && c.Direction == "input") && five, c.ReverseChargeSupply():
		return "RC"
	case c.Kind == "zero" && c.Direction == "output":
		return "ZR"
	case c.Kind == "exempt" && c.Direction == "output":
		return "EX"
	case c.Kind == "out_of_scope":
		return fafOutOfScope
	}
	return ""
}

func codeUnmapped(code, document string, line int32) error {
	what := "no tax code (a purchase line's is listed under the reading its company's country pack names, tax_settings.audit_file.untaxed_purchases, where it names one)"
	if code != "" {
		what = "tax code " + code + ", which Appendix 3 does not cover"
	}
	return problem.New(http.StatusUnprocessableEntity, "tax.audit_file_tax_code_unmapped", "Tax code not in Appendix 3",
		fmt.Sprintf("Document %s line %d has %s: the FTA VAT Audit File gives each line a code of Appendix 3 (SR, RC, ZR, EX) or OS for out of scope, and none is guessed.",
			document, line, what))
}

// lineValues are a line's net and VAT in the document's currency and in
// AED.
type lineValues struct{ net, tax, netAED, taxAED money.Minor }

// codeTotals are a code's base and VAT in the entry's tax items, in the
// document's and the company's currency, as magnitudes.
type codeTotals struct{ base, tax, baseLC, taxLC money.Minor }

// documentValues are the document's lines' values: the net as the line
// states it; the VAT as the line states it, else the share by net of its
// code's VAT in the entry; in AED, the same for a document in AED, else
// its code's base and VAT in the company's currency as the posting
// converted them, shared out among the code's lines by their net and
// their VAT (money.ShareOut), so they add up to the entry's exactly and
// nothing is converted again (ADR-0061 As built batch 88: an e-invoice's
// VAT in AED as stated is what its posting keeps). A code's VAT is its
// components' but the owed half of a self-assessed code (self_output),
// which mirrors the recovered half; its base is its first component's,
// over all the items of that component (one per jurisdiction: S5 levies
// the emirate each line names). Negative for a credit.
func documentValues(d TaxDocument) ([]lineValues, error) {
	totals := map[string]codeTotals{}
	first := map[string]string{} // each code's first component, by item order
	for _, t := range d.Items {
		c := totals[t.Code]
		if _, seen := first[t.Code]; !seen {
			first[t.Code] = t.Component
		}
		if t.Component == first[t.Code] {
			c.base, c.baseLC = c.base+t.Base.Abs(), c.baseLC+t.BaseLC.Abs() // parts of the entry's bigint lines, as the tax below
		}
		if t.AccountKey != "self_output" {
			c.tax, c.taxLC = c.tax+t.Tax.Abs(), c.taxLC+t.TaxLC.Abs() // a part of the entry's tax lines, which are bigint
		}
		totals[t.Code] = c
	}
	out := make([]lineValues, len(d.Lines))
	byCode := map[string][]int{}
	var order []string
	for i, line := range d.Lines {
		if _, ok := byCode[line.Code]; !ok {
			order = append(order, line.Code)
		}
		byCode[line.Code] = append(byCode[line.Code], i)
	}
	for _, code := range order {
		if err := shareCode(d, totals, code, byCode[code], out); err != nil {
			return nil, err
		}
	}
	if d.Credit {
		for i := range out {
			out[i] = lineValues{net: -out[i].net, tax: -out[i].tax, netAED: -out[i].netAED, taxAED: -out[i].taxAED}
		}
	}
	return out, nil
}

// shareCode gives the lines of one code their values (documentValues).
func shareCode(d TaxDocument, totals map[string]codeTotals, code string, at []int, out []lineValues) error {
	c, posted := totals[code]
	nets, taxes := make([]money.Minor, len(at)), make([]money.Minor, len(at))
	for k, i := range at {
		nets[k] = d.Lines[i].Net
		if t := d.Lines[i].Tax; t != nil {
			taxes[k] = *t
		}
	}
	if d.Lines[at[0]].Tax == nil {
		taxes = sharedOut(c.tax, nets)
	}
	netAED, taxAED := nets, taxes
	if d.Currency != accountingInAED {
		if !posted {
			return aedUnknown(fmt.Sprintf("Document %s in %s has no tax items of code %q in its journal entry, so its lines' values in AED are not known.",
				d.named(), d.Currency, code))
		}
		netAED, taxAED = sharedOut(c.baseLC, nets), sharedOut(c.taxLC, weightsOr(taxes, nets))
	}
	for k, i := range at {
		out[i] = lineValues{net: nets[k], tax: taxes[k], netAED: netAED[k], taxAED: taxAED[k]}
	}
	return nil
}

// sharedOut is total shared out by the weights, all zero when they weigh
// nothing.
func sharedOut(total money.Minor, weights []money.Minor) []money.Minor {
	if out := money.ShareOut(total, weights); out != nil {
		return out
	}
	return make([]money.Minor, len(weights))
}

// weightsOr is w, or else when w weighs nothing.
func weightsOr(w, other []money.Minor) []money.Minor {
	for _, v := range w {
		if v != 0 {
			return w
		}
	}
	return other
}

func aedUnknown(detail string) error {
	return problem.New(http.StatusUnprocessableEntity, "tax.audit_file_aed_unknown", "Values in AED not known", detail)
}

// totals is a table's totals row (pp. 29-30, 31, 32): the sums of its
// rows' values and VAT in AED, or debits and credits, and its count of
// transactions, each TransactionID counted once (decided by default: a
// row is a line, and a transaction the entry its TransactionID names); a
// sum out of range refuses the file, as Decimal[14,2] would refuse it.
func totals(what string, rows []fafRow) (fafRow, error) {
	first, second := make([]money.Minor, len(rows)), make([]money.Minor, len(rows))
	seen := map[string]bool{}
	for i, r := range rows {
		first[i], second[i] = r.sums[0], r.sums[1]
		seen[r.txn] = true
	}
	a, errA := money.Sum(first...)
	b, errB := money.Sum(second...)
	if errA != nil || errB != nil {
		return fafRow{}, notRepresentable(fafField{name: "total"}, what)
	}
	return fafRow{what: what, values: []any{fafAmount{v: a, exp: 2}, fafAmount{v: b, exp: 2}, int64(len(seen))}}, nil
}

// ledger is the General Ledger Table's rows (pp. 31-32): each leading
// ledger line of the registration's companies posted in the period, by
// TransactionDate (the posting date; the appendix's "Date of Payment" read
// as the date the line is booked on, decided by default), AccountID and
// TransactionID (entryKey). TransactionDescription is the line's text,
// else its entry's header text; Name the line's business partner's;
// SourceDocumentID the entry's reference, else its number. Amounts are
// the company's, AED: Debit and Credit by the line's sign, Balance the
// running balance of the company's account over the table's rows from the
// period's first day (decided by default: the appendix names a "Balance
// Amount" per row, not from when).
func (l *fafLister) ledger(ctx context.Context) ([]fafRow, error) {
	var lines []LedgerLine
	var partners []uuid.UUID
	err := l.e.Sources.Ledger(ctx, l.s.entities, l.s.from, l.s.to, func(line LedgerLine) error {
		lines = append(lines, line)
		if line.PartnerID != nil {
			partners = append(partners, *line.PartnerID)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("taxfiling: general ledger of audit file of %s: %w", l.s.code, err)
	}
	if err := l.named(ctx, partners); err != nil {
		return nil, err
	}
	balances := map[[2]string]money.Minor{} // by company and account: a tax group's companies may share a chart
	rows := make([]fafRow, len(lines))
	for i, line := range lines {
		account := [2]string{l.s.companies[line.LegalEntityID], line.AccountNumber}
		balance, err := money.Sum(balances[account], line.AmountLocal)
		if err != nil {
			return nil, notRepresentable(fafField{name: "Balance"}, "account "+line.AccountNumber)
		}
		balances[account] = balance
		rows[i] = l.ledgerRow(line, balance)
	}
	return rows, nil
}

func (l *fafLister) ledgerRow(line LedgerLine, balance money.Minor) fafRow {
	description, source, name := "", line.DocumentNumber, ""
	switch {
	case line.LineText != nil:
		description = *line.LineText
	case line.HeaderText != nil:
		description = *line.HeaderText
	}
	if line.Reference != nil {
		source = *line.Reference
	}
	if line.PartnerID != nil {
		name = l.partners[*line.PartnerID].Name
	}
	var debit, credit money.Minor
	if line.AmountLocal > 0 {
		debit = line.AmountLocal
	} else {
		credit = -line.AmountLocal // a journal line's bigint amount: its negation is in range
	}
	txn := entryKey(l.s.companies[line.LegalEntityID], line)
	return fafRow{what: fmt.Sprintf("entry %s's line on account %s", txn, line.AccountNumber), txn: txn, sums: [2]money.Minor{debit, credit},
		values: []any{line.PostingDate, line.AccountNumber, line.AccountName, description, name, txn, source, line.SourceType,
			fafAmount{v: debit, exp: 2}, fafAmount{v: credit, exp: 2}, fafAmount{v: balance, exp: 2}}}
}

// entryKey is a ledger line's TransactionID, "a unique number that can
// group related double entries together" (p. 32): its entry's company
// code, fiscal year, document type and number (5000-2026-DR-100000),
// which name an entry of the leading ledger once (a document number alone
// is unique only within its company, year and document type).
func entryKey(company string, line LedgerLine) string {
	return fmt.Sprintf("%s-%d-%s-%s", company, line.FiscalYear, line.DocType, line.DocumentNumber)
}

// ledgerTotals is the General Ledger Table's totals row (p. 32): its
// debits, its credits, its count of transactions and GLTCurrency, AED
// (the table's amounts are the companies', which an audit file requires
// to be AED).
func ledgerTotals(rows []fafRow) (fafRow, error) {
	t, err := totals("the general ledger's totals", rows)
	t.values = append(t.values, fafLedgerAED)
	return t, err
}
