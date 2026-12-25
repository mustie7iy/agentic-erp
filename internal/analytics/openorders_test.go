package analytics

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestSourceReadsOpenOrders: what is not yet delivered of a confirmed
// order's item is a fact of open_orders, valued as billing values the
// part delivered (30.00 less a third: 20.00), dated the item's own
// requested delivery date (V253: s2's bolt), else its order's, else its
// order date (s1), and past due when that day is
// before the company's date at the facts' as_of, in its own time zone;
// an item delivered in full and an item removed from its order are none.
// Only the confirmed orders and the company's date are read; a due date
// does not advance data_through (ADR-0044 As built, open orders).
func TestSourceReadsOpenOrders(t *testing.T) {
	m, _ := DefaultModel()
	asked := map[string]string{}
	pages := validPages()
	pages["/v1/legal-entities/le/today"] = []string{`{"date": "2026-03-04", "time_zone": "Asia/Dubai"}`}
	api := fakeAPI(t, pages)
	api.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Path] = r.URL.Query().Get("status")
		return http.DefaultTransport.RoundTrip(r)
	})}
	// 22:00 UTC on 3 March is 4 March in Dubai: s1, ordered on 3 March for
	// no date, is past due there.
	asOf := time.Date(2026, 3, 3, 22, 0, 0, 0, time.UTC)
	f, err := Source{API: api, Datasets: []string{openOrders}}.Facts(context.Background(), m, asOf)
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(func(yield func(string) bool) {
		for p := range asked {
			if !yield(p + "?" + asked[p]) {
				return
			}
		}
	}); !slices.Equal(got, []string{"/v1/business-partners?", "/v1/legal-entities/le/today?", "/v1/legal-entities?", "/v1/sales-orders?confirmed"}) {
		t.Errorf("reads: got %v, want the companies, the partners, the confirmed orders and the company's date alone", got)
	}
	var got []string
	for _, l := range f.Tables[openOrders] {
		d := l.Dims
		got = append(got, strings.Join([]string{l.ID, d["company"], d["due_date"], d["fiscal_year"], d["fiscal_month"], d["past_due"], d["customer"],
			d["customer_name"], d["item_key"], d["currency"], l.Amount.Plain(2), l.Currency}, " "))
	}
	want := []string{"s1 1000 2026-03-03 2026 3 true BP2 Beta BRACKET USD 20.00 USD", "s2 1000 2026-04-20 2026 4 false BP2 Beta BOLT USD 8.00 USD"}
	if !slices.Equal(got, want) {
		t.Errorf("open orders:\n got %q\nwant %q", got, want)
	}
	if f.DataThrough != "" {
		t.Errorf("data through: got %q, want none: a due date is no posting's", f.DataThrough)
	}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"the open value by customer":   {Query{Measures: []string{"open_order_value"}, By: []string{"customer_name"}}, "[[Beta 28.00]]"},
		"the backlog by customer":      {Query{Measures: []string{"order_backlog"}, By: []string{"customer_name"}}, "[[Beta 20.00]]"},
		"the open value by past due":   {Query{Measures: []string{"open_order_value"}, By: []string{"past_due"}}, "[[false 8.00] [true 20.00]]"},
		"the open value by month due":  {Query{Measures: []string{"open_order_value"}, By: []string{"fiscal_month"}}, "[[3 20.00] [4 8.00]]"},
		"both by item key":             {Query{Measures: []string{"open_order_value", "order_backlog"}, By: []string{"item_key"}}, "[[BOLT 8.00 <nil>] [BRACKET 20.00 20.00]]"},
		"the backlog of an April item": {Query{Measures: []string{"order_backlog"}, Where: []Filter{{Dim: "item_key", Op: "in", Values: []string{"BOLT"}}}}, "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, Principal{}, c.q)
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestOpenOrdersAreDueByTheCompanysDay: an item is past due when its due
// day is before the company's date in the company's time zone, not
// UTC's, and an item due today is not yet past due.
func TestOpenOrdersAreDueByTheCompanysDay(t *testing.T) {
	m, _ := DefaultModel()
	asOf := time.Date(2026, 3, 3, 22, 0, 0, 0, time.UTC)
	for zone, want := range map[string]string{
		"Asia/Dubai":      "[[BOLT false] [BRACKET true]]",  // 4 March: s1's 3 March is past
		"America/Toronto": "[[BOLT false] [BRACKET false]]", // 3 March, 17:00: s1 is due today
	} {
		t.Run(zone, func(t *testing.T) {
			pages := validPages()
			pages["/v1/legal-entities/le/today"] = []string{`{"date": "2026-03-03", "time_zone": "` + zone + `"}`}
			f, err := Source{API: fakeAPI(t, pages), Datasets: []string{openOrders}}.Facts(context.Background(), m, asOf)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, l := range f.Tables[openOrders] {
				got = append(got, "["+l.Dims["item_key"]+" "+l.Dims["past_due"]+"]")
			}
			slices.Sort(got)
			if s := "[" + strings.Join(got, " ") + "]"; s != want {
				t.Errorf("past due: got %s, want %s", s, want)
			}
		})
	}
}

// TestSourceOpenOrderErrors: an order item or a company's date the API
// gives in a form the source cannot read fails the facts, naming it,
// rather than being left out or guessed.
func TestSourceOpenOrderErrors(t *testing.T) {
	m, _ := DefaultModel()
	t.Run("a company without orders needs no date", func(t *testing.T) {
		pages := validPages()
		pages["/v1/sales-orders"] = []string{`{"items": []}`}
		delete(pages, "/v1/legal-entities/le/today")
		f, err := Source{API: fakeAPI(t, pages), Datasets: []string{openOrders}}.Facts(context.Background(), m, time.Now())
		if err != nil || len(f.Tables[openOrders]) != 0 {
			t.Errorf("got %v, %v; want no open order and no date asked for", f, err)
		}
	})
	t.Run("without the company's date", func(t *testing.T) {
		pages := validPages()
		delete(pages, "/v1/legal-entities/le/today")
		_, err := Source{API: fakeAPI(t, pages), Datasets: []string{openOrders}}.Facts(context.Background(), m, time.Now())
		pgtest.CheckErr(t, err, "today of legal entity le")
	})
	for name, c := range map[string]struct {
		path, from, to, want string
	}{
		"a quantity":           {"/v1/sales-orders", `"value":"3"`, `"value":"x"`, `open sales order s1: quantity "x"`},
		"a delivered quantity": {"/v1/sales-orders", `"value":"1"`, `"value":"x"`, `open sales order s1: delivered quantity "x"`},
		"a net amount":         {"/v1/sales-orders", "30.00", "x", "open sales order s1"},
		"a due date":           {"/v1/sales-orders", "2026-04-20", "2026-13-01", `open sales order s2: invalid date "2026-13-01"`},
		"a part not in range": {"/v1/sales-orders", `"value":"1"},"item_key":"BRACKET","net_amount":{"amount":"30.00","currency":"USD"},"quantity":{"unit":"EA","value":"3"`,
			`"value":"-1"},"item_key":"BRACKET","net_amount":{"amount":"30.00","currency":"USD"},"quantity":{"unit":"EA","value":"0"`, "the whole must be positive"},
		"a time zone": {"/v1/legal-entities/le/today", "UTC", "Mars/Olympus", "time zone"},
	} {
		t.Run(name, func(t *testing.T) {
			pages := validPages()
			if !strings.Contains(pages[c.path][0], c.from) {
				t.Fatalf("%s holds no %s", c.path, c.from)
			}
			pages[c.path][0] = strings.Replace(pages[c.path][0], c.from, c.to, 1)
			_, err := Source{API: fakeAPI(t, pages), Datasets: []string{openOrders}}.Facts(context.Background(), m, time.Now())
			pgtest.CheckErr(t, err, c.want)
		})
	}
}
