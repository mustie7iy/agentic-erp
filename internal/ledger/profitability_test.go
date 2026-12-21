package ledger_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Profitability segments on journal lines (V158, ADR-0075 As built V158):
// derived at posting on the accounts the configuration names, from what a
// line enters, what a posting context gives and the entry's customer;
// shown with the customer's number and name, carried by
// JournalEntryPosted, copied by reversals, one row per combination.

// segmented is setup with company 2000's customer reconciliation account
// 120000 and its revenue 400000 and raw materials 510000 carrying a
// profitability segment.
func segmented(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(c *config.Config) {
		de := &c.Companies[1]
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
		c.Controlling.ProfitabilitySegments = []config.SegmentChart{{Chart: "2000", SegmentAccounts: []config.AccountRange{{From: "400000"}, {From: "510000"}}}}
	})
}

// segmentLine is a line of an entry body; segment is its
// profitability_segment object as JSON ("": none).
type segmentLine struct {
	account, amount, partner, segment string
}

func segmentEntry(le uuid.UUID, lines ...segmentLine) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15", "currency": "EUR", "lines": %s}`,
		le, segmentLines(lines...))
}

// segmentLines are the lines as an entry body's JSON array.
func segmentLines(lines ...segmentLine) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		p := fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}`, l.account, l.amount)
		if l.partner != "" {
			p += fmt.Sprintf(`, "partner_id": %q`, l.partner)
		}
		if l.segment != "" {
			p += `, "profitability_segment": ` + l.segment
		}
		parts[i] = p + "}"
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// segmentsOf is each line's segment as "customer_number customer_name
// item_key" ("-" for a missing part, "none" for no segment), joined by
// " | ".
func segmentsOf(tb testing.TB, rep map[string]any) string {
	tb.Helper()
	var out []string
	for _, l := range apitest.List(tb, rep, "lines") {
		s, ok := l.(map[string]any)["profitability_segment"].(map[string]any)
		if !ok {
			out = append(out, "none")
			continue
		}
		part := func(k string) string {
			if v, ok := s[k].(string); ok {
				return v
			}
			return "-"
		}
		out = append(out, part("customer_number")+" "+part("customer_name")+" "+part("item_key"))
	}
	return strings.Join(out, " | ")
}

// segmentRows is the number of the tenant's profitability segments.
func segmentRows(t *testing.T, e env) int {
	t.Helper()
	var n int
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT count(*) FROM ledger.profitability_segment WHERE tenant_id = $1`, e.ten.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProfitabilitySegmentsOnManualEntries(t *testing.T) {
	e := segmented(t)
	ar, revenue, materials, bank := e.account(t, "2000", "120000"), e.account(t, "2000", "400000"), e.account(t, "2000", "510000"), e.account(t, "2000", "100000")
	northwind, contoso := e.newCustomer(t, "C-1001", true), e.newCustomer(t, "C-1002", true)
	e.ten.Grant(t, "partner.supplier.read", e.ten.Human)
	body := segmentEntry(e.de, segmentLine{account: ar, amount: "100.00", partner: northwind.String()},
		segmentLine{account: revenue, amount: "-60.00", segment: `{"item_key": "BRACKET-M8"}`},
		segmentLine{account: revenue, amount: "-40.00", segment: fmt.Sprintf(`{"customer_id": %q}`, contoso)},
		segmentLine{account: materials, amount: "30.00"}, segmentLine{account: bank, amount: "-30.00"})
	je, tag := e.Must(201, "POST", "/v1/journal-entries", body, "")
	id := je["id"].(string)
	want := "none | C-1001 C-1001 BRACKET-M8 | C-1002 C-1002 - | C-1001 C-1001 - | none"
	t.Run("each characteristic as entered, else the entry's customer; lines on other accounts carry none", func(t *testing.T) {
		if got := segmentsOf(t, je); got != want {
			t.Errorf("posted: got %q, want %q", got, want)
		}
	})
	t.Run("a read names the customer as it is now, and renaming it changes no ETag", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'Northwind Traders', version = version + 1 WHERE id = $1`, northwind)
		got, gotTag := e.in(t).Must(200, "GET", "/v1/journal-entries/"+id, "", "")
		if want := "none | C-1001 Northwind Traders BRACKET-M8 | C-1002 C-1002 - | C-1001 Northwind Traders - | none"; segmentsOf(t, got) != want {
			t.Errorf("read: got %q, want %q", segmentsOf(t, got), want)
		}
		if gotTag != tag {
			t.Errorf("ETag after the rename: got %s, want %s", gotTag, tag)
		}
		pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'C-1001', version = version + 1 WHERE id = $1`, northwind)
	})
	t.Run("JournalEntryPosted carries the segments by id", func(t *testing.T) {
		var got []string
		for _, ev := range events(t, e.ten, "journal_entry_posted") {
			if ev["journal_entry_id"] != id {
				continue
			}
			for _, l := range ev["lines"].([]any) {
				s, _ := l.(map[string]any)["profitability_segment"].(map[string]any)
				got = append(got, fmt.Sprintf("%v/%v", s["customer_id"], s["item_key"]))
			}
		}
		want := []string{"<nil>/<nil>", northwind.String() + "/BRACKET-M8", contoso.String() + "/<nil>", northwind.String() + "/<nil>", "<nil>/<nil>"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("event lines: got %v, want %v", got, want)
		}
	})
	t.Run("the reversal copies each line's", func(t *testing.T) {
		rev, _ := e.in(t).Must(200, "POST", "/v1/journal-entries/"+id+":reverse", "", tag)
		if got := segmentsOf(t, rev); got != want {
			t.Errorf("reversal: got %q, want %q", got, want)
		}
	})
	t.Run("a combination posted again takes its segment", func(t *testing.T) {
		before := segmentRows(t, e)
		again, _ := e.in(t).Must(201, "POST", "/v1/journal-entries", body, "")
		if got := segmentsOf(t, again); got != want {
			t.Errorf("posted again: got %q, want %q", got, want)
		}
		if got := segmentRows(t, e); got != before || got != 3 {
			t.Errorf("segments: got %d, want %d, 3", got, before)
		}
	})
	t.Run("a caller who may not read business partners reads the customer's id alone", func(t *testing.T) {
		e.ten.Revoke(t, "partner.supplier.read", e.ten.Human)
		got, _ := e.in(t).Must(200, "GET", "/v1/journal-entries/"+id, "", "")
		if want := "none | - - BRACKET-M8 | - - - | - - - | none"; segmentsOf(t, got) != want {
			t.Errorf("read: got %q, want %q", segmentsOf(t, got), want)
		}
	})
}

func TestProfitabilitySegmentRefused(t *testing.T) {
	e := segmented(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	northwind := e.newCustomer(t, "C-1001", true)
	blocked := e.newCustomer(t, "C-1003", true)
	pgtest.Exec(t, `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1 WHERE partner_id = $1`, blocked)
	for name, c := range map[string]struct {
		account, segment, field string
	}{
		"on an account that carries none": {bank, `{"item_key": "X"}`, "lines[0].profitability_segment:not_on_account"},
		"without a characteristic":        {revenue, `{}`, "lines[0].profitability_segment:empty"},
		"an unknown customer":             {revenue, fmt.Sprintf(`{"customer_id": %q}`, uuid.New()), "lines[0].profitability_segment.customer_id:customer"},
		"a supplier":                      {revenue, fmt.Sprintf(`{"customer_id": %q}`, e.supplier), "lines[0].profitability_segment.customer_id:customer"},
		"a customer blocked for posting":  {revenue, fmt.Sprintf(`{"customer_id": %q}`, blocked), "lines[0].profitability_segment.customer_id:customer"},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.in(t).Problem(422, "ledger.profitability_segment_invalid", "POST", "/v1/journal-entries",
				segmentEntry(e.de, segmentLine{account: c.account, amount: "-1.00", segment: c.segment}, segmentLine{account: bank, amount: "1.00"}), "")
			if got := fieldErrors(t, p); got != c.field {
				t.Errorf("field errors: got %q, want %q", got, c.field)
			}
		})
	}
	t.Run("an item key the contract refuses", func(t *testing.T) {
		e.in(t).Problem(400, "request.invalid_body", "POST", "/v1/journal-entries",
			segmentEntry(e.de, segmentLine{account: revenue, amount: "-1.00", segment: `{"item_key": " X"}`}, segmentLine{account: bank, amount: "1.00"}), "")
	})
	for name, key := range map[string]string{"blank": "   ", "longer than 40 characters": strings.Repeat("é", 41)} {
		t.Run("an item key "+name+" past the contract", func(t *testing.T) {
			_, err := postSegment(t, e, endpoints(), e.ten.Human, revenue, bank, gen.ProfitabilitySegmentInput{ItemKey: gen.NewOptString(key)})
			if got := problem.From(err); got == nil || got.Code != "ledger.profitability_segment_invalid" {
				t.Errorf("error: got %v, want ledger.profitability_segment_invalid", err)
			}
		})
	}
	segment := fmt.Sprintf(`{"customer_id": %q}`, northwind)
	lines := []segmentLine{{account: revenue, amount: "-1.00", segment: segment}, {account: bank, amount: "1.00"}}
	t.Run("a parked entry", func(t *testing.T) {
		e.in(t).Problem(422, "ledger.profitability_segment_not_parkable", "POST", "/v1/parked-journal-entries", segmentEntry(e.de, lines...), "")
	})
	t.Run("an entry template", func(t *testing.T) {
		body := fmt.Sprintf(`{"name": "Revenue", "legal_entity_id": %q, "currency": "EUR", "lines": %s}`, e.de, segmentLines(lines...))
		e.in(t).Problem(422, "ledger.profitability_segment_not_parkable", "POST", "/v1/entry-templates", body, "")
	})
	t.Run("an integration's entry parked above its limit", func(t *testing.T) {
		h := endpoints()
		h.Settings = settingsOf{doc: &config.Config{}}
		e.ten.AllCompanies(t, e.ten.Service)
		_, err := postSegment(t, e, h, e.ten.Service, revenue, bank, gen.ProfitabilitySegmentInput{CustomerID: gen.NewOptUUID(northwind)})
		if got := problem.From(err); got == nil || got.Code != "ledger.profitability_segment_not_parkable" {
			t.Errorf("error: got %v, want ledger.profitability_segment_not_parkable", err)
		}
	})
	if got := segmentRows(t, e); got != 0 {
		t.Errorf("segments after the refusals: got %d, want 0", got)
	}
}

// postSegment posts, through h as the principal, a revenue line of EUR 1.00
// entering the segment against the bank.
func postSegment(t *testing.T, e env, h *ledger.Endpoints, as pgtest.Actor, revenue, bank string, s gen.ProfitabilitySegmentInput) (gen.PostJournalEntryRes, error) {
	t.Helper()
	body := &gen.JournalEntryCreate{LegalEntityID: e.de, DocumentDate: date("2026-03-15"), PostingDate: date("2026-03-15"), Currency: "EUR",
		Lines: []gen.JournalLineInput{{AccountID: uuid.MustParse(revenue), Amount: gen.Money{Amount: "-1.00", Currency: "EUR"}, ProfitabilitySegment: gen.NewOptProfitabilitySegmentInput(s)},
			{AccountID: uuid.MustParse(bank), Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}}}
	var res gen.PostJournalEntryRes
	err := apitest.InRequest(t, e.ten, as, func(ctx context.Context) error {
		var err error
		res, err = h.PostJournalEntry(ctx, body, gen.PostJournalEntryParams{})
		return err
	})
	return res, err
}

func TestProfitabilitySegmentsThroughThePostingPort(t *testing.T) {
	e := segmented(t)
	ar, revenue, materials, bank := uuid.MustParse(e.account(t, "2000", "120000")), uuid.MustParse(e.account(t, "2000", "400000")),
		uuid.MustParse(e.account(t, "2000", "510000")), uuid.MustParse(e.account(t, "2000", "100000"))
	northwind, contoso := e.newCustomer(t, "C-1001", true), e.newCustomer(t, "C-1002", true)
	key := "BRACKET-M8"
	post := func(t *testing.T, lines ...ledger.PostingLine) string {
		t.Helper()
		var got string
		err := apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			entry, err := postings().Post(ctx, ledger.Posting{LegalEntityID: e.de, DocumentType: "SA", DocumentDate: date("2026-03-15"),
				PostingDate: date("2026-03-15"), Currency: "EUR", SourceContext: "receivables", SourceDocumentID: uuid.New(), Lines: lines})
			if err != nil {
				return err
			}
			var out []string
			for _, l := range entry.Lines {
				out = append(out, segmentText(l.ProfitabilitySegment, northwind, contoso))
			}
			got = strings.Join(out, " | ")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	t.Run("what the document gives, a missing customer the entry's; none kept on an account that carries none", func(t *testing.T) {
		got := post(t, ledger.PostingLine{AccountID: ar, Amount: 1000, PartnerID: &northwind},
			ledger.PostingLine{AccountID: revenue, Amount: -600, Profitability: &ledger.Characteristics{ItemKey: &key}},
			ledger.PostingLine{AccountID: revenue, Amount: -400, Profitability: &ledger.Characteristics{CustomerID: &contoso, ItemKey: &key}},
			ledger.PostingLine{AccountID: bank, Amount: -200, Profitability: &ledger.Characteristics{CustomerID: &contoso}},
			ledger.PostingLine{AccountID: materials, Amount: 200})
		if want := "none | northwind BRACKET-M8 | contoso BRACKET-M8 | none | northwind -"; got != want {
			t.Errorf("lines: got %q, want %q", got, want)
		}
	})
	t.Run("an entry with two customers derives none", func(t *testing.T) {
		got := post(t, ledger.PostingLine{AccountID: ar, Amount: 500, PartnerID: &northwind}, ledger.PostingLine{AccountID: ar, Amount: 500, PartnerID: &contoso},
			ledger.PostingLine{AccountID: revenue, Amount: -1000})
		if want := "none | none | none"; got != want {
			t.Errorf("lines: got %q, want %q", got, want)
		}
	})
}

// segmentText is a segment as "customer item_key" with the customers
// named by the test's names, "-" for a missing part, or "none".
func segmentText(s *ledger.ProfitabilitySegment, northwind, contoso uuid.UUID) string {
	if s == nil {
		return "none"
	}
	customer, key := "-", "-"
	switch {
	case s.CustomerID == nil:
	case *s.CustomerID == northwind:
		customer = "northwind"
	case *s.CustomerID == contoso:
		customer = "contoso"
	}
	if s.ItemKey != nil {
		key = *s.ItemKey
	}
	return customer + " " + key
}

// TestProfitabilitySegmentsNotConfigured: without the configuration's
// section no line carries a segment, and none is written.
func TestProfitabilitySegmentsNotConfigured(t *testing.T) {
	e := setup(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de, segmentLine{account: revenue, amount: "-1.00"}, segmentLine{account: bank, amount: "1.00"}), "")
	if got := segmentsOf(t, je); got != "none | none" {
		t.Errorf("lines: got %q, want none | none", got)
	}
	e.Problem(422, "ledger.profitability_segment_invalid", "POST", "/v1/journal-entries",
		segmentEntry(e.de, segmentLine{account: revenue, amount: "-1.00", segment: `{"item_key": "X"}`}, segmentLine{account: bank, amount: "1.00"}), "")
	if got := segmentRows(t, e); got != 0 {
		t.Errorf("segments: got %d, want 0", got)
	}
}

// TestProfitabilitySegmentWrittenOnce: postings deriving the same new
// segment at once take one row, the second waiting for the first.
func TestProfitabilitySegmentWrittenOnce(t *testing.T) {
	e := segmented(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	body := segmentEntry(e.de, segmentLine{account: revenue, amount: "-1.00", segment: `{"item_key": "SAME"}`}, segmentLine{account: bank, amount: "1.00"})
	var wg sync.WaitGroup
	codes, bodies := make([]int, 4), make([]map[string]any, 4)
	for i := range codes {
		wg.Go(func() { codes[i], bodies[i], _ = e.Do("POST", "/v1/journal-entries", body, "") })
	}
	wg.Wait()
	if fmt.Sprint(codes) != "[201 201 201 201]" {
		t.Errorf("statuses: got %v, want four 201 (%v)", codes, bodies)
	}
	if got := segmentRows(t, e); got != 1 {
		t.Errorf("segments: got %d, want 1", got)
	}
}

func TestProfitabilitySegmentDatabaseFailures(t *testing.T) {
	e := segmented(t)
	h := endpoints()
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	northwind := e.newCustomer(t, "C-1001", true)
	je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de, segmentLine{account: revenue, amount: "-1.00", segment: fmt.Sprintf(`{"customer_id": %q}`, northwind)},
		segmentLine{account: bank, amount: "1.00"}), "")
	jid := uuid.MustParse(je["id"].(string))
	segment := gen.ProfitabilitySegmentInput{CustomerID: gen.NewOptUUID(northwind), ItemKey: gen.NewOptString("NEW")}
	for name, call := range map[string]func(ctx context.Context) error{
		"post": func(ctx context.Context) error {
			body := &gen.JournalEntryCreate{LegalEntityID: e.de, DocumentDate: date("2026-03-15"), PostingDate: date("2026-03-15"), Currency: "EUR",
				Lines: []gen.JournalLineInput{{AccountID: uuid.MustParse(revenue), Amount: gen.Money{Amount: "-1.00", Currency: "EUR"},
					ProfitabilitySegment: gen.NewOptProfitabilitySegmentInput(segment)}, {AccountID: uuid.MustParse(bank), Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}}}
			_, err := h.PostJournalEntry(ctx, body, gen.PostJournalEntryParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetJournalEntry(ctx, gen.GetJournalEntryParams{ID: jid})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.ten, e.ten.Human, name, call) })
	}
}
