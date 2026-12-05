package ledger_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// advances is company 2000 with the incoming account 103000, receivables
// 120000, output tax 240000, the UAE's S5, S2, a code of two components,
// and Z0, zero-rated, and, with key, the customer down payment account 260000
// (a liability customer reconciliation account, ADR-0037 As built V005).
func advances(t *testing.T, e env, key bool) *config.Config {
	t.Helper()
	doc := withIncoming(document(t))
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts,
		config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true},
		config.Account{Number: "240000", Name: "Output tax", Type: config.Liability},
		config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability, CustomerReconciliation: true})
	if key {
		de.AccountDetermination.CustomerDownPayment = "260000"
	}
	rate := []config.TaxRate{{RatePercent: "5", ValidFrom: "2026-01-01"}}
	vat := config.TaxComponent{Key: "vat", AccountKey: config.KeyOutput, Account: "240000", Jurisdiction: "AE", JurisdictionOnLine: true, Rates: rate}
	second := vat
	second.Key = "levy"
	fixture.TaxCodes(t, e.ten, doc, config.TaxCode{Code: "S5", Description: "S5", Direction: config.TaxOutput, Kind: config.TaxStandard,
		Components: []config.TaxComponent{vat}}, config.TaxCode{Code: "S2", Description: "S2", Direction: config.TaxOutput, Kind: config.TaxStandard,
		Components: []config.TaxComponent{vat, second}}, config.TaxCode{Code: "Z0", Description: "Z0", Direction: config.TaxOutput, Kind: config.TaxZero,
		Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput, Account: "240000", Rates: []config.TaxRate{{RatePercent: "0",
			ValidFrom: "2026-01-01"}}}}})
	return doc
}

// advance is the down payment of the receipt, AED 105.00 with its tax.
func (r receipts) advance(receipt ledger.ItemRef, customer uuid.UUID, currency, day string) ledger.CustomerDownPayment {
	s5, du, text := "S5", "AE-DU", "Down payment"
	return ledger.CustomerDownPayment{LegalEntityID: r.de, CustomerID: customer, ReceiptAccountID: r.incoming, Receipt: receipt, Currency: currency,
		DocumentType: "SA", PostingDate: date(day), TaxCode: &s5, TaxJurisdiction: &du, Tax: 500, HeaderText: &text, SourceContext: "receivables",
		SourceDocumentID: uuid.New()}
}

// TestReceiveDownPayment: a receipt applied as a customer's down payment
// posts one entry that offsets the receipt and clears it, credits the
// customer's special G/L item A on the customer down payment account net
// of tax, and the output tax with its code and emirate, which a tax item
// records; without a tax code, the item takes the whole receipt. Its
// receipt in another currency posts every line at the receipt's rate.
func TestReceiveDownPayment(t *testing.T) {
	e := setup(t)
	advances(t, e, true)
	r := receipts{env: e, bank: settleAccount(t, e, "2000", "100000"), incoming: settleAccount(t, e, "2000", "103000")}
	north := r.newCustomer(t, "BP00000031", true)
	in := r.advance(r.received(t, 10500, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	entry := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, in) })
	if got, want := posted(t, e, entry.ID), "103000 10500/10500/10500; 260000 -10000/-10000/-10000; 240000 -500/-500/-500"; got != want {
		t.Errorf("the entry: got %s, want %s", got, want)
	}
	if got := special(entry.Lines[1]); got != "A" {
		t.Errorf("line 2's special G/L: got %q, want A", got)
	}
	if got, want := salesItems(t, entry.ID.String()), "S5/AE-DU -10000 -500 at 5"; got != want {
		t.Errorf("the tax items: got %s, want %s", got, want)
	}
	wantCleared(t, map[string]string{in.Receipt.EntryID.String(): "2", entry.ID.String(): "1"},
		map[string]string{in.Receipt.EntryID.String(): "the receipt", entry.ID.String(): "the down payment's entry"})

	untaxed := r.advance(r.received(t, 7000, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	untaxed.TaxCode, untaxed.TaxJurisdiction, untaxed.Tax = nil, nil, 0
	plain := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, untaxed) })
	if got, want := posted(t, e, plain.ID), "103000 7000/7000/7000; 260000 -7000/-7000/-7000"; got != want {
		t.Errorf("without tax: got %s, want %s", got, want)
	}

	settleRate(t, e, "USD", "2026-03-01", "0.90")
	dollars := r.advance(r.received(t, 10500, "USD", "2026-03-20"), north, "USD", "2026-03-21")
	foreign := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, dollars) })
	if got, want := posted(t, e, foreign.ID), "103000 10500/9450/9450; 260000 -10000/-9000/-9000; 240000 -500/-450/-450"; got != want {
		t.Errorf("in USD: got %s, want %s", got, want)
	}
}

// TestReceiveDownPaymentRefusals: a company without a customer down
// payment account, a tax code that is not an output code, one of several
// components, a tax of the whole receipt or without a code, a receipt in
// another currency, a date before the receipt, a receipt applied already,
// a line that is no receipt and a code without its emirate are refused;
// so is a request outside a unit of work, and every database failure
// fails the posting.
func TestReceiveDownPaymentRefusals(t *testing.T) {
	e := setup(t)
	advances(t, e, false)
	r := receipts{env: e, bank: settleAccount(t, e, "2000", "100000"), incoming: settleAccount(t, e, "2000", "103000")}
	north := r.newCustomer(t, "BP00000031", true)
	receipt := r.received(t, 10500, "EUR", "2026-03-20")
	receive := func(in ledger.CustomerDownPayment) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := postings().ReceiveDownPayment(ctx, in)
			return err
		}
	}
	pgtest.WantErr(t, apitest.InRequest(t, e.ten, e.ten.Human, receive(r.advance(receipt, north, "EUR", "2026-03-21"))),
		"ledger.no_customer_down_payment_account")
	advances(t, e, true)
	other := r.owed(t, north, 10500, "EUR", "2026-03-01")
	unknown, parts := "ZZ", "S2"
	for name, c := range map[string]struct {
		mutate func(*ledger.CustomerDownPayment)
		code   string
	}{
		"unknown tax code":          {func(p *ledger.CustomerDownPayment) { p.TaxCode = &unknown }, "ledger.unknown_tax_code"},
		"a code with components":    {func(p *ledger.CustomerDownPayment) { p.TaxCode = &parts }, "ledger.tax_code_components"},
		"tax of the whole receipt":  {func(p *ledger.CustomerDownPayment) { p.Tax = 10500 }, "ledger.invalid_down_payment"},
		"tax without a code":        {func(p *ledger.CustomerDownPayment) { p.TaxCode = nil }, "ledger.invalid_down_payment"},
		"an emirate without a code": {func(p *ledger.CustomerDownPayment) { p.TaxCode, p.Tax = nil, 0 }, "ledger.invalid_down_payment"},
		"another currency":          {func(p *ledger.CustomerDownPayment) { p.Currency = "USD" }, "ledger.mixed_items"},
		"before the receipt":        {func(p *ledger.CustomerDownPayment) { p.PostingDate = date("2026-03-19") }, "ledger.clearing_before_item"},
		"no receipt":                {func(p *ledger.CustomerDownPayment) { p.Receipt = other }, "ledger.not_an_open_item"},
		"no emirate":                {func(p *ledger.CustomerDownPayment) { p.TaxJurisdiction = nil }, "ledger.jurisdiction_required"},
	} {
		t.Run(name, func(t *testing.T) {
			in := r.advance(receipt, north, "EUR", "2026-03-21")
			c.mutate(&in)
			pgtest.WantErr(t, apitest.InRequest(t, e.ten, e.ten.Human, receive(in)), c.code)
		})
	}
	twice := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		if err := receive(r.advance(receipt, north, "EUR", "2026-03-21"))(ctx); err != nil {
			return err
		}
		return receive(r.advance(receipt, north, "EUR", "2026-03-21"))(ctx)
	})
	pgtest.WantErr(t, twice, "ledger.item_already_cleared")
	if err := receive(r.advance(receipt, north, "EUR", "2026-03-21"))(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.ten, e.ten.Human, "receive down payment", receive(r.advance(receipt, north, "EUR", "2026-03-21")))
}

// TestCustomerDownPaymentAccountKept: the customer down payment account
// takes special G/L items A alone, a manual line without the indicator is
// refused; it is no customer's own reconciliation account, and once
// activated it cannot change or be removed (ADR-0037 As built V005).
func TestCustomerDownPaymentAccountKept(t *testing.T) {
	e := setup(t)
	doc := advances(t, e, true)
	north := e.newCustomer(t, "BP00000031", true)
	entry := fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-10", "posting_date": "2026-03-10", "currency": "EUR", "lines": [
		{"account_id": %q, "amount": {"amount": "10.00", "currency": "EUR"}},
		{"account_id": %q, "partner_id": %q, "amount": {"amount": "-10.00", "currency": "EUR"}}]}`, e.de, e.account(t, "2000", "100000"),
		e.account(t, "2000", "260000"), north)
	e.in(t).Problem(422, "ledger.special_gl_required", "POST", "/v1/journal-entries", entry, "")
	changed := advances(t, e, true)
	changed.Company("2000").AccountDetermination.CustomerDownPayment = ""
	err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		ok, err := ledger.Accounts{}.IsReconciliationAccount(ctx, e.de, uuid.MustParse(e.account(t, "2000", "260000")), "customer")
		if err != nil || ok {
			t.Errorf("as a customer's reconciliation account: got %v (%v), want false", ok, err)
		}
		fs, err := ledger.Setup{LegalEntities: tenancy.Directory{}}.Check(ctx, doc, changed)
		if !slices.ContainsFunc(fs, func(f config.Finding) bool {
			return f.Path == "companies[2000].account_determination.customer_down_payment"
		}) {
			t.Errorf("removing the customer down payment account: got findings %v, want one on its key", fs)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// termed is the customer's invoice of EUR 210.00 of 24 March, due net in
// 30 days.
func (r receipts) termed(t *testing.T, customer uuid.UUID) ledger.ItemRef {
	t.Helper()
	in := customerPosting(t, r.env, customer, 21000, "2026-03-24", &ledger.ItemTerms{PaymentTermCode: "NT30", BaselineDate: date("2026-03-24"), NetDays: 30})
	entry := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().Post(ctx, in) })
	return ledger.ItemRef{FiscalYear: entry.FiscalYear, EntryID: entry.ID, LineNo: 1}
}

// clearing clears gross amount with tax of the down payment item against
// the invoice's item on 25 March, after the clearings earlier.
func (r receipts) clearing(dp, received, invoice ledger.ItemRef, customer uuid.UUID, currency string, amount, tax money.Minor,
	earlier ...ledger.ItemRef) ledger.CustomerDownPaymentClearing {
	text := "Down payment clearing"
	return ledger.CustomerDownPaymentClearing{LegalEntityID: r.de, CustomerID: customer, DownPayment: dp, Received: received, Cleared: earlier,
		Invoice: invoice, Amount: amount, Tax: tax, Currency: currency, DocumentType: "SA", PostingDate: date("2026-03-25"), HeaderText: &text,
		SourceContext: "receivables", SourceDocumentID: uuid.New()}
}

// clear posts the clearing in a committed request.
func (r receipts) clear(t *testing.T, in ledger.CustomerDownPaymentClearing) ledger.ClearedDownPayment {
	t.Helper()
	var out ledger.ClearedDownPayment
	if err := apitest.Committed(t, r.ten, r.ten.Human, func(ctx context.Context) (err error) {
		out, err = postings().ClearCustomerDownPayment(ctx, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestClearCustomerDownPayment: a down payment of EUR 105.00 with 5.00 of
// VAT is cleared against an invoice in two parts. The first, 42.00, takes
// back 2.00 of VAT (5.00 × 42.00 / 105.00): the transfer debits the
// special item 100.00, which it clears, credits 60.00 back as a new
// special item, debits the output tax 2.00 with its code and emirate, a
// tax item of base 40.00, and credits the customer 42.00 with the
// invoice's terms. The second takes the rest, 63.00, and exactly the
// VAT left, 3.00. Reset, the last clearing's special item is open again.
// In US dollars every amount is at the down payment's rate. At each step
// DownPaymentTaxLeft gives the VAT not taken back, in the company's
// currency as booked, which the credit exposure adds to the special item
// (ADR-0063 As built A011).
func TestClearCustomerDownPayment(t *testing.T) {
	e := setup(t)
	advances(t, e, true)
	r := receipts{env: e, bank: settleAccount(t, e, "2000", "100000"), incoming: settleAccount(t, e, "2000", "103000")}
	north := r.newCustomer(t, "BP00000031", true)
	in := r.advance(r.received(t, 10500, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	received := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, in) })
	dp, receivedRef := ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID, LineNo: 2}, ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID}
	invoice := r.termed(t, north)
	r.taxLeft(t, "received", 500, receivedRef)
	first := r.clear(t, r.clearing(dp, receivedRef, invoice, north, "EUR", 4200, 200))
	firstRef := ledger.ItemRef{FiscalYear: first.Entry.FiscalYear, EntryID: first.Entry.ID}
	r.taxLeft(t, "a part cleared", 300, receivedRef, firstRef)
	var terms string
	pgtest.Scan(t, `SELECT payment_term_code || ' ' || baseline_date || ' ' || net_days FROM ledger.open_item_terms
		WHERE tenant_id = $1 AND journal_entry_id = $2 AND line_no = 4`, []any{e.ten.ID, first.Entry.ID}, &terms)
	if want := "NT30 2026-03-24 30"; terms != want {
		t.Errorf("the credit's terms: got %q, want %q, the invoice's", terms, want)
	}
	if got, want := posted(t, e, first.Entry.ID), "260000 10000/10000/10000; 260000 -6000/-6000/-6000; 240000 200/200/200; 120000 -4200/-4200/-4200"; got != want {
		t.Errorf("the first clearing: got %s, want %s", got, want)
	}
	if got, want := salesItems(t, first.Entry.ID.String()), "S5/AE-DU 4000 200 at 5"; got != want {
		t.Errorf("the first clearing's tax items: got %s, want %s", got, want)
	}
	if first.Residual == nil || first.Residual.LineNo != 2 {
		t.Fatalf("the first clearing's residual: got %v, want line 2", first.Residual)
	}
	rest := r.clearing(*first.Residual, receivedRef, invoice, north, "EUR", 6300, 300, firstRef)
	last := r.clear(t, rest)
	r.taxLeft(t, "cleared whole", 0, receivedRef, firstRef, ledger.ItemRef{FiscalYear: last.Entry.FiscalYear, EntryID: last.Entry.ID})
	if got, want := posted(t, e, last.Entry.ID), "260000 6000/6000/6000; 240000 300/300/300; 120000 -6300/-6300/-6300"; got != want {
		t.Errorf("the last clearing: got %s, want %s", got, want)
	}
	if last.Residual != nil {
		t.Errorf("the last clearing's residual: got %v, want none", last.Residual)
	}
	r.committed(t, func(ctx context.Context) (ledger.Entry, error) {
		return postings().ResetClearing(ctx, ledger.ClearingReset{Entry: ledger.ItemRef{FiscalYear: last.Entry.FiscalYear, EntryID: last.Entry.ID},
			SourceContext: "receivables", SourceDocumentID: rest.SourceDocumentID})
	})

	settleRate(t, e, "USD", "2026-03-01", "0.90")
	dollars := r.advance(r.received(t, 10500, "USD", "2026-03-20"), north, "USD", "2026-03-21")
	usd := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, dollars) })
	owed := r.owed(t, north, 21000, "USD", "2026-03-24")
	part := r.clear(t, r.clearing(ledger.ItemRef{FiscalYear: usd.FiscalYear, EntryID: usd.ID, LineNo: 2}, ledger.ItemRef{FiscalYear: usd.FiscalYear, EntryID: usd.ID},
		owed, north, "USD", 4200, 200))
	if got, want := posted(t, e, part.Entry.ID), "260000 10000/9000/9000; 260000 -6000/-5400/-5400; 240000 200/180/180; 120000 -4200/-3780/-3780"; got != want {
		t.Errorf("in USD: got %s, want %s", got, want)
	}
	usdRef := ledger.ItemRef{FiscalYear: usd.FiscalYear, EntryID: usd.ID}
	r.taxLeft(t, "in USD, received", 450, usdRef)
	r.taxLeft(t, "in USD, a part cleared", 270, usdRef, ledger.ItemRef{FiscalYear: part.Entry.FiscalYear, EntryID: part.Entry.ID})
	if _, err := (ledger.TaxItems{}).DownPaymentTaxLeft(context.Background(), usdRef, nil); err == nil {
		t.Error("the tax left outside a unit of work: got nil error, want an error")
	}
}

// taxLeft checks what DownPaymentTaxLeft gives of the down payment
// received by the entry, with the clearings in force cleared.
func (r receipts) taxLeft(t *testing.T, step string, want money.Minor, received ledger.ItemRef, cleared ...ledger.ItemRef) {
	t.Helper()
	var got money.Minor
	if err := apitest.InRequest(t, r.ten, r.ten.Human, func(ctx context.Context) (err error) {
		got, err = ledger.TaxItems{}.DownPaymentTaxLeft(ctx, received, cleared)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("the tax left, %s: got %d, want %d minor units", step, got, want)
	}
}

// TestClearCustomerDownPaymentRefusals: an item that is no down payment of
// the customer, an invoice item that is not the customer's own, another
// currency, nothing or more than is open cleared, tax beyond what is left
// or not all of it with the rest, a date before the down payment and a
// down payment cleared already are refused; a down payment without tax
// clears with none, in parts. A request outside a unit of work and every database
// failure fail the clearing.
func TestClearCustomerDownPaymentRefusals(t *testing.T) {
	e := setup(t)
	advances(t, e, true)
	r := receipts{env: e, bank: settleAccount(t, e, "2000", "100000"), incoming: settleAccount(t, e, "2000", "103000")}
	north, south := r.newCustomer(t, "BP00000031", true), r.newCustomer(t, "BP00000032", true)
	in := r.advance(r.received(t, 10500, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	received := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, in) })
	dp, receivedRef := ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID, LineNo: 2}, ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID}
	invoice, theirs := r.termed(t, north), r.owed(t, south, 21000, "EUR", "2026-03-24")
	clear := func(c ledger.CustomerDownPaymentClearing) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := postings().ClearCustomerDownPayment(ctx, c)
			return err
		}
	}
	for name, c := range map[string]struct {
		mutate func(*ledger.CustomerDownPaymentClearing)
		code   string
	}{
		"no down payment":          {func(c *ledger.CustomerDownPaymentClearing) { c.DownPayment = invoice }, "ledger.not_a_down_payment"},
		"another customer's":       {func(c *ledger.CustomerDownPaymentClearing) { c.CustomerID, c.Invoice = south, theirs }, "ledger.not_a_down_payment"},
		"no line":                  {func(c *ledger.CustomerDownPaymentClearing) { c.DownPayment.LineNo = 9 }, "ledger.not_an_open_item"},
		"another customer's item":  {func(c *ledger.CustomerDownPaymentClearing) { c.Invoice = theirs }, "ledger.not_the_customers_item"},
		"the down payment as item": {func(c *ledger.CustomerDownPaymentClearing) { c.Invoice = dp }, "ledger.not_the_customers_item"},
		"another company":          {func(c *ledger.CustomerDownPaymentClearing) { c.LegalEntityID = r.us }, "ledger.not_an_open_item"},
		"another currency":         {func(c *ledger.CustomerDownPaymentClearing) { c.Currency = "USD" }, "ledger.mixed_items"},
		"nothing":                  {func(c *ledger.CustomerDownPaymentClearing) { c.Amount, c.Tax = 0, 0 }, "ledger.invalid_down_payment"},
		"no net":                   {func(c *ledger.CustomerDownPaymentClearing) { c.Amount, c.Tax = 200, 200 }, "ledger.invalid_down_payment"},
		"negative tax":             {func(c *ledger.CustomerDownPaymentClearing) { c.Tax = -1 }, "ledger.invalid_down_payment"},
		"more than is open":        {func(c *ledger.CustomerDownPaymentClearing) { c.Amount, c.Tax = 10600, 500 }, "ledger.invalid_down_payment"},
		"more tax than is left":    {func(c *ledger.CustomerDownPaymentClearing) { c.Amount, c.Tax = 10600, 600 }, "ledger.invalid_down_payment"},
		"all without all its tax":  {func(c *ledger.CustomerDownPaymentClearing) { c.Amount, c.Tax = 10400, 400 }, "ledger.invalid_down_payment"},
		"before the down payment":  {func(c *ledger.CustomerDownPaymentClearing) { c.PostingDate = date("2026-03-20") }, "ledger.clearing_before_item"},
	} {
		t.Run(name, func(t *testing.T) {
			in := r.clearing(dp, receivedRef, invoice, north, "EUR", 4200, 200)
			c.mutate(&in)
			pgtest.WantErr(t, apitest.InRequest(t, e.ten, e.ten.Human, clear(in)), c.code)
		})
	}
	twice := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		whole := r.clearing(dp, receivedRef, invoice, north, "EUR", 10500, 500)
		if err := clear(whole)(ctx); err != nil {
			return err
		}
		return clear(whole)(ctx)
	})
	pgtest.WantErr(t, twice, "ledger.item_already_cleared")
	if err := clear(r.clearing(dp, receivedRef, invoice, north, "EUR", 4200, 200))(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.ten, e.ten.Human, "clear down payment", clear(r.clearing(dp, receivedRef, invoice, north, "EUR", 4200, 200)))

	untaxed := r.advance(r.received(t, 10000, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	untaxed.TaxCode, untaxed.TaxJurisdiction, untaxed.Tax = nil, nil, 0
	plain := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, untaxed) })
	plainRef := ledger.ItemRef{FiscalYear: plain.FiscalYear, EntryID: plain.ID}
	r.taxLeft(t, "without tax", 0, plainRef)
	part := r.clear(t, r.clearing(ledger.ItemRef{FiscalYear: plain.FiscalYear, EntryID: plain.ID, LineNo: 2}, plainRef, invoice, north, "EUR", 4000, 0))
	if got, want := posted(t, e, part.Entry.ID), "260000 10000/10000/10000; 260000 -6000/-6000/-6000; 120000 -4000/-4000/-4000"; got != want {
		t.Errorf("a part without tax: got %s, want %s", got, want)
	}
	out := r.clear(t, r.clearing(*part.Residual, plainRef, invoice, north, "EUR", 6000, 0, ledger.ItemRef{FiscalYear: part.Entry.FiscalYear, EntryID: part.Entry.ID}))
	if got, want := posted(t, e, out.Entry.ID), "260000 6000/6000/6000; 120000 -6000/-6000/-6000"; got != want {
		t.Errorf("the rest without tax: got %s, want %s", got, want)
	}
}

// TestClearZeroRatedDownPayment: a zero-rated down payment has a tax item
// with its base and no tax line; each part of its clearing takes back its
// share of the base, the last the rest, so the item's base comes to
// nothing. A taxed part whose share of the tax rounds to all that is left
// leaves a rest that takes none.
func TestClearZeroRatedDownPayment(t *testing.T) {
	e := setup(t)
	advances(t, e, true)
	r := receipts{env: e, bank: settleAccount(t, e, "2000", "100000"), incoming: settleAccount(t, e, "2000", "103000")}
	north := r.newCustomer(t, "BP00000031", true)
	zero := r.advance(r.received(t, 10000, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	z0 := "Z0"
	zero.TaxCode, zero.TaxJurisdiction, zero.Tax = &z0, nil, 0
	received := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, zero) })
	receivedRef := ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID}
	invoice := r.termed(t, north)
	part := r.clear(t, r.clearing(ledger.ItemRef{FiscalYear: received.FiscalYear, EntryID: received.ID, LineNo: 2}, receivedRef, invoice, north, "EUR", 4000, 0))
	if got, want := salesItems(t, part.Entry.ID.String()), "Z0/- 4000 0 at 0"; got != want {
		t.Errorf("the part's tax items: got %s, want %s", got, want)
	}
	rest := r.clear(t, r.clearing(*part.Residual, receivedRef, invoice, north, "EUR", 6000, 0, ledger.ItemRef{FiscalYear: part.Entry.FiscalYear, EntryID: part.Entry.ID}))
	if got, want := salesItems(t, rest.Entry.ID.String()), "Z0/- 6000 0 at 0"; got != want {
		t.Errorf("the rest's tax items: got %s, want %s", got, want)
	}

	taxed := r.advance(r.received(t, 10500, "EUR", "2026-03-20"), north, "EUR", "2026-03-21")
	entry := r.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().ReceiveDownPayment(ctx, taxed) })
	ref := ledger.ItemRef{FiscalYear: entry.FiscalYear, EntryID: entry.ID}
	near := r.clear(t, r.clearing(ledger.ItemRef{FiscalYear: entry.FiscalYear, EntryID: entry.ID, LineNo: 2}, ref, invoice, north, "EUR", 10499, 500))
	last := r.clear(t, r.clearing(*near.Residual, ref, invoice, north, "EUR", 1, 0, ledger.ItemRef{FiscalYear: near.Entry.FiscalYear, EntryID: near.Entry.ID}))
	if got, want := posted(t, e, last.Entry.ID), "260000 1/1/1; 120000 -1/-1/-1"; got != want {
		t.Errorf("the rest after all the tax: got %s, want %s", got, want)
	}
	if got, want := salesItems(t, last.Entry.ID.String()), "S5/AE-DU 1 0 at 5"; got != want {
		t.Errorf("the rest's tax item: got %s, want %s", got, want)
	}
}
