package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// writeDowns is the stack of a configured tenant whose approver writes
// stock down to its net realisable value (V373): plant P100 of company
// 2000 holding 10 EA of Bracket at 2.50 EUR in valuation class 3000,
// whose write-down and allowance accounts the company sets, and a run
// computed as at today, before any value was entered.
type writeDowns struct {
	stack
	f                                fixture.Env
	company, valuation, run, keyDate string
}

func newWriteDowns(t *testing.T) writeDowns {
	t.Helper()
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		co := c.Company("2000")
		co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "159000", Name: "Inventory write-down allowance", Type: config.Asset},
			config.Account{Number: "545000", Name: "Inventory write-downs", Type: config.Expense})
		for i := range co.AccountDetermination.Inventory {
			co.AccountDetermination.Inventory[i].WriteDown, co.AccountDetermination.Inventory[i].WriteDownAllowance = "545000", "159000"
		}
	}, slices.Concat([]string{"tenancy.org.read", "inventory.stock.read", "ledger.entry.read"}, fixture.InventoryPermissions)...)
	plant, location := f.Plant(t, f.DE, "P100")
	material, _ := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	page, _ := f.Must(200, "GET", "/v1/material-valuations?material_id="+material, "", "")
	// Today: the fixture's companies keep no time zone, so their day is
	// UTC's, and the stock was received today.
	keyDate := time.Now().UTC().Format(time.DateOnly)
	run, _ := f.Must(201, "POST", "/v1/net-realizable-value-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": %q}`, f.DE, keyDate), "")
	return writeDowns{stack: stackFor(t, f.Tenant, f.Approver), f: f, company: f.DE.String(), keyDate: keyDate,
		valuation: page["items"].([]any)[0].(map[string]any)["id"].(string), run: run["id"].(string)}
}

// checkWriteDownPages checks the values' list, the form entering one,
// the runs' list and a run's page, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkWriteDownPages(t *testing.T, w writeDowns, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, w.stack)
	paths := []string{"/net-realizable-values", "/net-realizable-values/new?valuation_id=" + w.valuation, "/write-downs", "/write-downs/" + w.run}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, w.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestWriteDownsInTheBrowser: the write-down pages in English and French.
func TestWriteDownsInTheBrowser(t *testing.T) {
	checkWriteDownPages(t, newWriteDowns(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestWriteDownsInPseudoLocalesInTheBrowser: the write-down pages in both
// pseudo-locales.
func TestWriteDownsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkWriteDownPages(t, newWriteDowns(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRoundTripsOfWriteDowns: Bracket's net realisable value entered
// (refused first for a value that is no amount), a run computed with it
// (refused first as at a day after the company's today) and posted (a
// button).
func TestRoundTripsOfWriteDowns(t *testing.T) {
	endToEnd(t)
	w := newWriteDowns(t)
	v := visiting(t, w.stack)
	who := w.ten.Human
	values := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, n := range apiItems(t, w.stack, who, "/v1/net-realizable-values?legal_entity_id="+w.company) {
			out = append(out, fmt.Sprintf("%v %v", n["key_date"], n["price"].(map[string]any)["amount"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /net-realizable-values/new", page: "/net-realizable-values/new?valuation_id=" + w.valuation, form: "nrv-form",
		wrong: map[string]string{"key_date": w.keyDate, "price": "cheap"}, field: "price", right: map[string]string{"price": "1.00"},
		read: values, want: w.keyDate + " 1.00", done: "The net realisable value was entered.", shown: []string{"Bracket", "1.00"},
		list: "/net-realizable-values"})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, w.stack, who, "/v1/net-realizable-value-runs?legal_entity_id="+w.company) {
			out = append(out, fmt.Sprintf("%v %v", r["status"], r["write_down"].(map[string]any)["amount"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	tomorrow := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	roundTrip(t, v, trip{route: "POST /write-downs/new", page: "/write-downs", form: "write-down-compute",
		wrong: map[string]string{"legal_entity_id": w.company, "key_date": tomorrow}, field: "key_date", right: map[string]string{"key_date": w.keyDate},
		read: runs, want: "computed 0.00,computed 15.00", done: "The run was computed.", shown: []string{"15.00", "Bracket"},
		list: "/write-downs", listed: []string{"15.00"}})

	var computed string
	for _, r := range apiItems(t, w.stack, who, "/v1/net-realizable-value-runs?legal_entity_id="+w.company) {
		if r["status"] == "computed" && r["write_down"].(map[string]any)["amount"] == "15.00" {
			computed = fmt.Sprint(r["id"])
		}
	}
	roundTrip(t, v, trip{route: "POST /write-downs/{id}/post", page: "/write-downs/" + computed, form: "write-down-post",
		read: runs, want: "computed 0.00,posted 15.00", done: "The write-down was posted.", shown: []string{"Posted"},
		list: "/write-downs", listed: []string{"Posted", "15.00"}})
}
