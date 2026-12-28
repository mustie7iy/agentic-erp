package ui

import (
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// receivableComponents are the lane receivables's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func receivableComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{
		"ReceivablesAging":               ReceivablesAging(signedIn(), receivableAgingPage(ReceivableGroupCustomer)),
		"aging by profit center":         ReceivablesAging(signedIn(), receivableAgingPage(ReceivableGroupProfitCenter)),
		"aging by segment":               ReceivablesAging(signedIn(), receivableAgingPage(ReceivableGroupSegment)),
		"aging empty":                    ReceivablesAging(signedIn(), ReceivableAgingPage{Aging: &ReceivableAging{GroupBy: "region"}}),
		"aging refused":                  ReceivablesAging(signedIn(), ReceivableAgingPage{Refusal: &r}),
		"aging invalid":                  ReceivablesAging(signedIn(), ReceivableAgingPage{Invalid: true}),
		"aging no company":               ReceivablesAging(signedIn(), ReceivableAgingPage{NoCompany: true}),
		"aging filter error":             ReceivablesAging(signedIn(), ReceivableAgingPage{Filters: ReceivableAgingFilters{KeyDateError: i18n.FilterDateInvalid}}),
		"ReceivablesStatement":           ReceivablesStatement(signedIn(), receivableStatementPage(true)),
		"statement plain":                ReceivablesStatement(signedIn(), receivableStatementPage(false)),
		"statement no customer":          ReceivablesStatement(signedIn(), ReceivableStatementPage{NoCustomer: true}),
		"statement refused":              ReceivablesStatement(signedIn(), ReceivableStatementPage{Refusal: &r}),
		"statement filter error":         ReceivablesStatement(signedIn(), ReceivableStatementPage{Filters: ReceivableStatementFilters{CustomerError: i18n.CustomerTypedUnknown}}),
		"statement without any balances": receivableBalances(ReceivableStatement{}),
	}
	maps.Copy(out, customerPickComponents()) // with their pick lists
	return out
}

// receivableAgingPage is an aging of two rows grouped as asked, with a
// bucket of credits below zero and one the workspace does not know.
func receivableAgingPage(groupBy string) ReceivableAgingPage {
	buckets := func(amounts ...string) []ReceivableBucket {
		kinds := []ReceivableBucket{{Kind: Label{Key: i18n.AgingNotDue, Raw: "not_due"}}, {Kind: Label{Key: i18n.AgingOverdue, Raw: "overdue"}, From: 1, To: 30},
			{Kind: Label{Key: i18n.AgingOverdue, Raw: "overdue"}, From: 31}, {Kind: Label{Raw: "disputed"}}}
		for i := range kinds {
			kinds[i].Amount, kinds[i].Items = Money{Amount: amounts[i], Currency: "EUR"}, 1
		}
		return kinds
	}
	key := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	a := &ReceivableAging{CompanyCode: "2000", CompanyName: "Acme GmbH", Currency: "EUR", KeyDate: key, GroupBy: groupBy,
		Totals: ReceivableAgingRow{Customers: 2, Items: 4, Amount: Money{"130.00", "EUR"}, Buckets: buckets("100.00", "-20.00", "50.00", "0.00")},
		Rows: []ReceivableAgingRow{
			{Statement: "/receivables/statement?customer=1", Code: "BP1", Name: "Northwind", Customers: 1, Items: 3, Amount: Money{"150.00", "EUR"},
				Buckets: buckets("100.00", "0.00", "50.00", "0.00")},
			{Items: 1, Customers: 1, Amount: Money{"-20.00", "EUR"}, Buckets: buckets("0.00", "-20.00", "0.00", "0.00")},
		}}
	return ReceivableAgingPage{Filters: ReceivableAgingFilters{Companies: []Option{{Value: "c", Text: "Acme", Selected: true}}, KeyDate: "2026-12-10",
		GroupBy: groupBy}, Aging: a, More: "/receivables/aging?page=2", CSV: "/receivables/aging.csv?key_date=2026-12-10"}
}

// receivableStatementPage is a statement in two currencies with an open
// line, a cleared one, one closed by a reversal and a clearing's line;
// full links the customer and the entries.
func receivableStatementPage(full bool) ReceivableStatementPage {
	day := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	m := func(a, c string) Money { return Money{a, c} }
	st := &ReceivableStatement{CompanyCode: "2000", CompanyName: "Acme GmbH", Currency: "EUR", CustomerNumber: "BP1", CustomerName: "Northwind",
		From: day, To: day.AddDate(0, 9, 0),
		Balances: []ReceivableBalance{{Currency: "EUR", Opening: m("0.00", "EUR"), OpeningLC: m("0.00", "EUR"), Debits: m("100.00", "EUR"),
			DebitsLC: m("100.00", "EUR"), Credits: m("-35.00", "EUR"), CreditsLC: m("-35.00", "EUR"), Closing: m("65.00", "EUR"),
			ClosingLC: m("65.00", "EUR"), Lines: 3}, {Currency: "USD", Opening: m("10.00", "USD"), OpeningLC: m("9.00", "EUR"), Debits: m("0.00", "USD"),
			DebitsLC: m("0.00", "EUR"), Credits: m("0.00", "USD"), CreditsLC: m("0.00", "EUR"), Closing: m("10.00", "USD"), ClosingLC: m("9.00", "EUR")}},
		Lines: []ReceivableLine{
			{Kind: Label{Key: i18n.ReceivableKindItem}, Item: true, Posting: day, Type: "DR", Number: "100000", Reference: "INV-1", Amount: m("100.00", "EUR"),
				AmountLC: m("100.00", "EUR"), Open: true, Due: &day},
			{Kind: Label{Key: i18n.ReceivableKindItem}, Item: true, Posting: day, Type: "DZ", Number: "100001", SpecialGL: "A", Amount: m("-35.00", "EUR"),
				AmountLC: m("-35.00", "EUR"), ClearedOn: &day, ClearingNumber: "100001"},
			{Kind: Label{Key: i18n.ReceivableKindItem}, Item: true, Posting: day, Type: "SA", Number: "100002", Amount: m("25.00", "EUR"),
				AmountLC: m("25.00", "EUR")},
			{Kind: Label{Key: i18n.ReceivableKindItem}, Item: true, Posting: day, Type: "SA", Number: "100003", Amount: m("5.00", "EUR"),
				AmountLC: m("5.00", "EUR"), Open: true},
			{Kind: Label{Key: i18n.ReceivableKindClearing}, Posting: day, Type: "DZ", Number: "100004", Amount: m("-10.00", "USD"),
				AmountLC: m("-9.00", "EUR")},
		}}
	sp := ReceivableStatementPage{Filters: ReceivableStatementFilters{Companies: []Option{{Value: "c", Text: "Acme"}}, Customer: "BP1",
		From: "2026-03-12", To: "2026-12-12"}, Statement: st}
	if full {
		st.CustomerPage = CustomerPath("1")
		for i := range st.Lines {
			st.Lines[i].Entry = "/journal/entries/" + st.Lines[i].Number
		}
		st.Lines[1].ClearingEntry = "/journal/entries/100001"
		sp.More = "/receivables/statement?page=2"
	}
	return sp
}

// TestReceivableViews: the aging names a bucket by its days, says the row
// of the items without a center, links a customer to its statement and
// totals every page in its foot; the statement says where each line
// stands and links its entries only when it may.
func TestReceivableViews(t *testing.T) {
	ctx := locale(t)
	render := func(c templ.Component) string {
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	aging := render(ReceivablesAging(signedIn(), receivableAgingPage(ReceivableGroupProfitCenter)))
	for _, want := range []string{"1 to 30 days", "Over 30 days", "disputed", "Without a profit center", "Open amount by bucket in EUR",
		`href="/receivables/aging.csv?key_date=2026-12-10"`, "Total"} {
		if !strings.Contains(aging, want) {
			t.Errorf("the aging by profit center: no %q", want)
		}
	}
	customers := render(ReceivablesAging(signedIn(), receivableAgingPage(ReceivableGroupCustomer)))
	if !strings.Contains(customers, `href="/receivables/statement?customer=1"`) || !strings.Contains(customers, "2 customers") {
		t.Errorf("the aging by customer: got no statement link or no customer count")
	}
	full, plain := render(ReceivablesStatement(signedIn(), receivableStatementPage(true))), render(ReceivablesStatement(signedIn(), receivableStatementPage(false)))
	for _, want := range []string{"Clearing across currencies", "Closed without a clearing", "Special G/L A", `href="/customers/1"`, `href="/journal/entries/100001"`} {
		if !strings.Contains(full, want) {
			t.Errorf("the statement: no %q", want)
		}
	}
	if strings.Contains(plain, `href="/journal/entries/`) || strings.Contains(plain, `href="/customers/`) {
		t.Errorf("the statement for a person who may read neither entries nor customers: got a link to one")
	}
}

// TestReceivablePaths: the lane's addresses keep the query, its empty
// values left out.
func TestReceivablePaths(t *testing.T) {
	q := url.Values{FieldCompany: {"c"}, FieldPage: {"p2"}, FieldGroupBy: {""}}
	for got, want := range map[string]string{
		ReceivablesAgingFor(q): "/receivables/aging?legal_entity_id=c&page=p2",
		ReceivablesStatementWith(url.Values{FieldCompany: {"c"}}):    "/receivables/statement?legal_entity_id=c",
		ReceivablesFor(ReceivablesAgingPath+CSVSuffix, url.Values{}): "/receivables/aging.csv",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
