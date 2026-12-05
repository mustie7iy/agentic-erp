package receivables_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// statement reads the customer's account statement in company 2000 over
// the period, with the query's further parameters, and checks that it
// adds up (balanced).
func (e env) statement(t *testing.T, customer uuid.UUID, from, to, query string) map[string]any {
	t.Helper()
	got, _ := e.Must(200, "GET", "/v1/customer-account-statement?legal_entity_id="+e.DE.String()+"&customer_id="+customer.String()+
		"&from="+from+"&to="+to+query, "", "")
	balanced(t, got)
	return got
}

// minor is an amount of a response in minor units of its two-digit
// currency, and the currency.
func minor(t *testing.T, m map[string]any, field string) (money.Minor, string) {
	t.Helper()
	a, _ := m[field].(map[string]any)
	v, err := money.ParseDecimal(fmt.Sprint(a["amount"]), 2)
	if err != nil {
		t.Fatalf("%s: got %v (%v), want an amount", field, a, err)
	}
	return v, fmt.Sprint(a["currency"])
}

// balanced checks every currency's balances: the opening balance plus the
// debits and the credits is the closing balance, in the document
// currency and in the company's, and the debits are not negative nor the
// credits positive.
func balanced(t *testing.T, got map[string]any) {
	t.Helper()
	raw, _ := got["balances"].([]any)
	for _, r := range raw {
		b, _ := r.(map[string]any)
		for _, suffix := range []string{"", "_lc"} {
			opening, _ := minor(t, b, "opening"+suffix)
			debits, _ := minor(t, b, "debits"+suffix)
			credits, _ := minor(t, b, "credits"+suffix)
			closing, _ := minor(t, b, "closing"+suffix)
			if opening+debits+credits != closing {
				t.Errorf("%v%s: opening %d + debits %d + credits %d, got %d, want the closing balance %d", b["currency"], suffix, opening, debits, credits,
					opening+debits+credits, closing)
			}
			if debits < 0 || credits > 0 {
				t.Errorf("%v%s: debits %d and credits %d, want debits not negative and credits not positive", b["currency"], suffix, debits, credits)
			}
		}
	}
}

// statementBalances shows a statement's balances as "currency opening
// debits credits closing (lc: …) lines; …".
func statementBalances(t *testing.T, got map[string]any) string {
	t.Helper()
	raw, _ := got["balances"].([]any)
	var b strings.Builder
	for _, r := range raw {
		m, _ := r.(map[string]any)
		show := func(f string) string { a, _ := m[f].(map[string]any); return fmt.Sprint(a["amount"]) }
		fmt.Fprintf(&b, "%v %s %s %s %s (lc %s %s %s %s) %v; ", m["currency"], show("opening"), show("debits"), show("credits"), show("closing"),
			show("opening_lc"), show("debits_lc"), show("credits_lc"), show("closing_lc"), m["line_count"])
	}
	return b.String()
}

// statementLines shows a page's lines as "date kind type amount, open due
// <date> | cleared <date> by <entry number>; …".
func statementLines(t *testing.T, got map[string]any) string {
	t.Helper()
	var b strings.Builder
	for _, l := range items(t, got) {
		fmt.Fprintf(&b, "%v %v %v %s (%s)", l["posting_date"], l["kind"], l["document_type"], amount(t, l, "amount"), amount(t, l, "amount_lc"))
		switch {
		case l["open"] == true:
			fmt.Fprintf(&b, " open due %v", l["net_due_date"])
		case l["cleared_on"] != nil:
			fmt.Fprintf(&b, " cleared %v", l["cleared_on"])
		}
		b.WriteString("; ")
	}
	return b.String()
}

// TestAccountStatement (T75p acceptance): a customer's statement over a
// period is its balance brought forward (the items open the day before),
// the lines posted in the period by posting date, each still open marked
// with its net due date and each closed by then with its clearing, and
// its closing balance (the items open on the last day); the opening
// balance and the lines add up to it. asAtScene's Northwind: the invoice
// of 100.00 (12 March, NT30), its credit of 5.00 without terms (15
// March) and the memo of 30.00 (21 March); a debit of 25.00 on 1 April
// reversed on 10 April; the invoice of 50.00 (1 May, NT14) paid on 21 May.
// Contoso: an invoice of 40.00 cleared against its memo on 15 March by a
// clearing entry, and one of 60.00 paid on 6 April and the payment reset.
func TestAccountStatement(t *testing.T) {
	e, other := asAtScene(t)
	for _, c := range []struct {
		name, customer, from, to, balances, lines string
	}{
		{"March: nothing brought forward, three items open at its end", "northwind", "2026-03-01", "2026-03-31",
			"EUR 0.00 100.00 -35.00 65.00 (lc 0.00 100.00 -35.00 65.00) 3; ",
			"2026-03-12 item DR 100.00 EUR (100.00 EUR) open due 2026-04-09; 2026-03-15 item SA -5.00 EUR (-5.00 EUR) open due 2026-03-15; " +
				"2026-03-21 item DG -30.00 EUR (-30.00 EUR) open due 2026-04-09; "},
		{"April and May: March's items brought forward, a reversed debit and a paid invoice", "northwind", "2026-04-01", "2026-05-31",
			"EUR 65.00 75.00 -75.00 65.00 (lc 65.00 75.00 -75.00 65.00) 4; ",
			"2026-04-01 item SA 25.00 EUR (25.00 EUR) cleared 2026-04-10; 2026-04-10 item SA -25.00 EUR (-25.00 EUR) cleared 2026-04-10; " +
				"2026-05-01 item DR 50.00 EUR (50.00 EUR) cleared 2026-05-21; 2026-05-21 item DZ -50.00 EUR (-50.00 EUR) cleared 2026-05-21; "},
		{"a period ending before the payment: the invoice open at its end", "northwind", "2026-05-01", "2026-05-20",
			"EUR 65.00 50.00 0.00 115.00 (lc 65.00 50.00 0.00 115.00) 1; ",
			"2026-05-01 item DR 50.00 EUR (50.00 EUR) open due 2026-05-15; "},
		{"a period of one day, without lines", "northwind", "2026-06-15", "2026-06-15",
			"EUR 65.00 0.00 0.00 65.00 (lc 65.00 0.00 0.00 65.00) 0; ", ""},
		{"Contoso's March: an invoice cleared against its memo by a clearing entry", "contoso", "2026-03-01", "2026-03-31",
			"EUR 0.00 80.00 -80.00 0.00 (lc 0.00 80.00 -80.00 0.00) 4; ",
			"2026-03-12 item DR 40.00 EUR (40.00 EUR) cleared 2026-03-15; 2026-03-14 item DG -40.00 EUR (-40.00 EUR) cleared 2026-03-15; " +
				"2026-03-15 item AB -40.00 EUR (-40.00 EUR) cleared 2026-03-15; 2026-03-15 item AB 40.00 EUR (40.00 EUR) cleared 2026-03-15; "},
		{"Contoso's April: a payment reset leaves the invoice open", "contoso", "2026-04-01", "2026-04-30",
			"EUR 0.00 120.00 -60.00 60.00 (lc 0.00 120.00 -60.00 60.00) 3; ",
			"2026-04-02 item DR 60.00 EUR (60.00 EUR) open due 2026-05-02; 2026-04-06 item DZ -60.00 EUR (-60.00 EUR) cleared 2026-04-06; " +
				"2026-04-06 item DZ 60.00 EUR (60.00 EUR) cleared 2026-04-06; "},
	} {
		t.Run(c.name, func(t *testing.T) {
			customer := map[string]uuid.UUID{"northwind": e.customer, "contoso": other}[c.customer]
			got := e.statement(t, customer, c.from, c.to, "")
			if b := statementBalances(t, got); b != c.balances {
				t.Errorf("balances: got %s, want %s", b, c.balances)
			}
			if l := statementLines(t, got); l != c.lines {
				t.Errorf("lines: got %s, want %s", l, c.lines)
			}
		})
	}
	t.Run("the statement names the company, the customer and the period", func(t *testing.T) {
		got := e.statement(t, e.customer, "2026-03-01", "2026-03-31", "")
		fields(t, "the statement", got, map[string]any{"legal_entity_id": e.DE, "company_code": "2000", "company_name": "Acme GmbH",
			"customer_id": e.customer, "customer_number": "BP70000001", "customer_name": "Northwind Traders", "from": "2026-03-01", "to": "2026-03-31",
			"currency": "EUR"})
		if _, more := got["next_page_token"]; more {
			t.Errorf("next_page_token: got %v, want none on the only page", got["next_page_token"])
		}
		first := items(t, got)[0]
		fields(t, "the first line", first, map[string]any{"fiscal_year": 2026, "line_no": 1, "document_date": "2026-03-10"})
		if first["journal_entry_number"] == "" || first["journal_entry_id"] == nil {
			t.Errorf("the first line's entry: got %v %v, want its id and number", first["journal_entry_id"], first["journal_entry_number"])
		}
	})
	t.Run("a cleared line names the clearing's entry", func(t *testing.T) {
		got := e.statement(t, e.customer, "2026-05-21", "2026-05-21", "")
		line := items(t, got)[0]
		if line["clearing_journal_entry_id"] != line["journal_entry_id"] || line["clearing_journal_entry_number"] != line["journal_entry_number"] ||
			line["clearing_journal_entry_year"] != float64(2026) {
			t.Errorf("the payment's line: got clearing entry %v %v %v, want its own entry %v %v of 2026", line["clearing_journal_entry_id"],
				line["clearing_journal_entry_number"], line["clearing_journal_entry_year"], line["journal_entry_id"], line["journal_entry_number"])
		}
	})
}

// TestAccountStatementAcrossCurrencies (T75p): a receipt of GBP 100.00
// paid the customer's invoice of EUR 120.00 (T75n, at 1.20): each
// currency has its own balances, never added together; in EUR the
// invoice is a debit and the clearing takes it out, in GBP the payment's
// line is a credit and the clearing takes it out; both close at nothing,
// and in the company's currency each balance adds up as well.
func TestAccountStatementAcrossCurrencies(t *testing.T) {
	e := setupTolerance(t)
	e.rate(t, "GBP", "2026-03-01", "1.20")
	invoice := e.invoiced(t, e.customer, "120.00", "2026-03-10")
	receipt := e.foreignReceipt(t, 10000, "GBP", "2026-03-20")
	e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, receipt.ID, "2026-03-21", invoice), "")
	got := e.statement(t, e.customer, "2026-03-01", "2026-03-31", "")
	if b, want := statementBalances(t, got), "EUR 0.00 120.00 -120.00 0.00 (lc 0.00 120.00 -120.00 0.00) 2; "+
		"GBP 0.00 100.00 -100.00 0.00 (lc 0.00 120.00 -120.00 0.00) 2; "; b != want {
		t.Errorf("balances: got %s, want %s", b, want)
	}
	if l, want := statementLines(t, got), "2026-03-10 item DR 120.00 EUR (120.00 EUR) cleared 2026-03-21; "+
		"2026-03-21 clearing DZ -120.00 EUR (-120.00 EUR); 2026-03-21 clearing DZ 100.00 GBP (120.00 EUR); "+
		"2026-03-21 item DZ -100.00 GBP (-120.00 EUR) cleared 2026-03-21; "; l != want {
		t.Errorf("lines: got %s, want %s", l, want)
	}
	for _, l := range items(t, got) {
		if l["kind"] == "clearing" && (l["line_no"] != nil || l["document_date"] != nil || l["cleared_on"] != nil || l["open"] != false) {
			t.Errorf("a clearing's line: got line %v, document date %v, cleared %v, open %v; want none of them, not open", l["line_no"], l["document_date"],
				l["cleared_on"], l["open"])
		}
	}
	t.Run("a period after the payment brings nothing forward", func(t *testing.T) {
		if b := statementBalances(t, e.statement(t, e.customer, "2026-04-01", "2026-04-30", "")); b != "" {
			t.Errorf("balances: got %s, want none", b)
		}
	})
}

// TestAccountStatementReversalBeforeItsOriginal (T75p): a reversal the
// ledger dated before its original nets to nothing on any day
// (ReceivableOn leaves the pair open on no day), so neither line is on
// the statement, whichever period it covers.
func TestAccountStatementReversalBeforeItsOriginal(t *testing.T) {
	e := setup(t)
	e.invoiced(t, e.customer, "10.00", "2026-04-01")
	debit := e.committed(t, func(ctx context.Context) (ledger.Entry, error) {
		return postings().Post(ctx, ledger.Posting{LegalEntityID: e.DE, DocumentType: "SA", DocumentDate: date(t, "2026-04-20"),
			PostingDate: date(t, "2026-04-20"), Currency: "EUR", SourceContext: "ledger", Lines: []ledger.PostingLine{
				{AccountID: e.receivable, Amount: 2500, PartnerID: &e.customer}, {AccountID: e.revenue, Amount: -2500}}})
	})
	on := date(t, "2026-04-05")
	e.committed(t, func(ctx context.Context) (ledger.Entry, error) { return postings().Reverse(ctx, debit.ID, &on, nil) })
	for _, period := range [][2]string{{"2026-04-01", "2026-04-30"}, {"2026-04-05", "2026-04-10"}, {"2026-04-15", "2026-05-31"}} {
		t.Run(period[0]+" to "+period[1], func(t *testing.T) {
			got := e.statement(t, e.customer, period[0], period[1], "")
			for _, l := range items(t, got) {
				if l["journal_entry_id"] == debit.ID.String() || l["document_type"] == "SA" {
					t.Errorf("lines: got %s, want neither the debit nor its reversal", statementLines(t, got))
				}
			}
		})
	}
}

// TestAccountStatementPages: the lines come in cursor pages in posting
// date order, the balances on every page those of the whole period; a
// token is good only for the statement it was given for.
func TestAccountStatementPages(t *testing.T) {
	e, _ := asAtScene(t)
	whole := e.statement(t, e.customer, "2026-03-01", "2026-05-31", "")
	var lines []string
	next := ""
	for page := 1; ; page++ {
		got := e.statement(t, e.customer, "2026-03-01", "2026-05-31", "&page_size=2"+next)
		if b, want := statementBalances(t, got), statementBalances(t, whole); b != want {
			t.Errorf("page %d's balances: got %s, want the period's %s", page, b, want)
		}
		lines = append(lines, statementLines(t, got))
		token, _ := got["next_page_token"].(string)
		if token == "" {
			break
		}
		next = "&page_token=" + token
	}
	if got, want := strings.Join(lines, ""), statementLines(t, whole); got != want || len(lines) != 4 {
		t.Errorf("the pages' lines: got %s over %d pages, want %s over 4", got, len(lines), want)
	}
	first, _ := e.Must(200, "GET", "/v1/customer-account-statement?legal_entity_id="+e.DE.String()+"&customer_id="+e.customer.String()+
		"&from=2026-03-01&to=2026-05-31&page_size=2", "", "")
	token, _ := first["next_page_token"].(string)
	e.Problem(400, "request.invalid_page_token", "GET", "/v1/customer-account-statement?legal_entity_id="+e.DE.String()+"&customer_id="+
		e.customer.String()+"&from=2026-03-01&to=2026-05-30&page_size=2&page_token="+token, "", "")
}

// TestAccountStatementRefusals: a period ending before it starts, or a
// date outside the years 1900 to 2999, is refused naming the field; a
// customer that is no business partner and a company the caller may not
// act in are refused naming theirs; reading needs receivables'
// permission; a partner without items in the company has a statement
// without balances or lines.
func TestAccountStatementRefusals(t *testing.T) {
	e := setup(t)
	path := func(le, customer uuid.UUID, from, to string) string {
		return "/v1/customer-account-statement?legal_entity_id=" + le.String() + "&customer_id=" + customer.String() + "&from=" + from + "&to=" + to
	}
	for _, c := range []struct {
		name, from, to, code, field string
		le, customer                uuid.UUID
	}{
		{"an end before the start", "2026-03-02", "2026-03-01", "request.validation_failed", "to", e.DE, e.customer},
		{"a start before 1900", "1899-12-31", "2026-03-01", "request.validation_failed", "from", e.DE, e.customer},
		{"an end after 2999", "2026-03-01", "3000-01-01", "request.validation_failed", "to", e.DE, e.customer},
		{"no business partner", "2026-03-01", "2026-03-31", "request.reference_not_found", "customer_id", e.DE, uuid.New()},
		{"a company that is none", "2026-03-01", "2026-03-31", "request.reference_not_found", "legal_entity_id", uuid.New(), e.customer},
	} {
		t.Run(c.name, func(t *testing.T) {
			if p := e.Problem(422, c.code, "GET", path(c.le, c.customer, c.from, c.to), "", ""); field(p) != c.field {
				t.Errorf("the field refused: got %v, want %s", field(p), c.field)
			}
		})
	}
	t.Run("a company the caller may not act in", func(t *testing.T) {
		elsewhere := e.As(e.Reader(t, "us-only", e.US))
		if p := elsewhere.Problem(422, "request.reference_not_found", "GET", path(e.DE, e.customer, "2026-03-01", "2026-03-31"), "", ""); field(p) != "legal_entity_id" {
			t.Errorf("the field refused: got %v, want legal_entity_id", field(p))
		}
	})
	t.Run("without the permission", func(t *testing.T) {
		fixture.New(t).Problem(403, "identity.permission_missing", "GET", path(e.DE, e.customer, "2026-03-01", "2026-03-31"), "", "")
	})
	t.Run("a partner without items", func(t *testing.T) {
		got := e.statement(t, e.customer, "2026-03-01", "2026-03-31", "")
		if b, l := statementBalances(t, got), statementLines(t, got); b != "" || l != "" {
			t.Errorf("got balances %q and lines %q, want none", b, l)
		}
	})
}

// TestAccountStatementOfABlockedCustomer: a customer whose personal data
// is blocked is named by its number, its name masked to a caller who may
// not read it, as the aging names it (partner.Payees.Names).
func TestAccountStatementOfABlockedCustomer(t *testing.T) {
	e := setup(t)
	pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', personal_data_blocked_at = now(), version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.customer)
	got := e.statement(t, e.customer, "2026-03-01", "2026-03-31", "")
	fields(t, "the statement", got, map[string]any{"customer_number": "BP70000001", "customer_name": partner.MaskedText})
}

// hugeStatement is a ledger whose customer lines do not add up in range
// in the part of the statement place names: "opening", "closing", "lines"
// or "cleared" (by a clearing in the period, March 2026).
type hugeStatement struct {
	ledger.OpenItems
	place string
}

func (h hugeStatement) ReceivableHistory(context.Context, uuid.UUID, uuid.UUID, time.Time) ([]ledger.ReceivableLine, error) {
	day := func(s string) *time.Time { d, _ := time.Parse(time.DateOnly, s); return &d } // the tests' own dates
	posted, closed := day("2026-03-05"), day("2026-03-06")
	var clearing *ledger.ItemClearing
	switch h.place {
	case "opening":
		posted, closed = day("2026-02-01"), nil
	case "closing":
		closed = nil
	case "cleared":
		clearing = &ledger.ItemClearing{Date: *closed}
	}
	line := func(amount money.Minor) ledger.ReceivableLine {
		return ledger.ReceivableLine{ReceivableItem: ledger.ReceivableItem{PostingDate: *posted, Currency: "EUR", Exponent: 2, Amount: amount},
			ClosedOn: closed, Clearing: clearing}
	}
	return []ledger.ReceivableLine{line(math.MaxInt64), line(1)}, nil
}

// TestAccountStatementThroughThePort: amounts that do not add up in range,
// in any of the statement's reads, are refused rather than wrapped around.
func TestAccountStatementThroughThePort(t *testing.T) {
	e := setup(t)
	from := date(t, "2026-03-01")
	for _, place := range []string{"opening", "closing", "lines", "cleared"} {
		t.Run(place, func(t *testing.T) {
			h := endpoints(t)
			h.OpenItems = hugeStatement{place: place}
			err := e.inRequest(t, func(ctx context.Context) error {
				_, err := h.GetCustomerAccountStatement(ctx, gen.GetCustomerAccountStatementParams{LegalEntityID: e.DE, CustomerID: e.customer, From: from,
					To: date(t, "2026-03-31")})
				return err
			})
			if p := problem.From(err); p.Status != 422 || p.Code != "receivables.amount_too_large" {
				t.Errorf("got %v, want 422 receivables.amount_too_large", p)
			}
		})
	}
}
