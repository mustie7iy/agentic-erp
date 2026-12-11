package e2e

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// filterRow is one line of a filter bar as the browser drew it: the top
// of each input of the fields on the line, the inputs' top and foot, and
// whether the bar's submit button stands on it.
type filterRow struct {
	Tops   []float64 `json:"tops"`
	Top    float64   `json:"top"`
	Bottom float64   `json:"bottom"`
	Button bool      `json:"button"`
}

// filterRows reads the page's filter bar (the gallery's first, the one
// as wide as the page) as its lines. The fields of one line are those
// whose boxes (label, input, help) overlap vertically; on each, the
// input's top, a checkbox left out (it stands centred on the inputs'
// line). A bar without a line holding its submit button is one whose
// button stands on no line of inputs.
const filterRows = `[...document.querySelectorAll(".erp-filterbar")].slice(0, 1).map(bar => {
	const fields = [...bar.querySelectorAll(".erp-field")].map(f => ({box: f.getBoundingClientRect(),
		input: f.querySelector("input:not([type=hidden]):not([type=checkbox]), select, textarea")})).filter(f => f.input);
	const lines = [];
	for (const f of fields) {
		const line = lines.find(l => l.some(o => o.box.top < f.box.bottom && f.box.top < o.box.bottom));
		line ? line.push(f) : lines.push([f]);
	}
	const button = bar.querySelector("button[type=submit]").getBoundingClientRect();
	return lines.map(l => {
		const tops = l.map(f => f.input.getBoundingClientRect().top), bottoms = l.map(f => f.input.getBoundingClientRect().bottom);
		const top = Math.min(...tops), bottom = Math.max(...bottoms);
		return {tops, top, bottom, button: button.top >= top - 1 && button.bottom <= bottom + 1};
	});
})`

// TestFilterBarsInTheBrowser: on the lists with a filter bar, in English
// and French at a desktop's width, the inputs of one line of the bar
// stand on one line (their tops within a pixel), whatever help one has
// under it or however many lines its label takes, and the bar's submit
// button stands on a line of inputs (the product owner's try-out, 10 Dec
// 2026: a field without help stood lower than one with it).
func TestFilterBarsInTheBrowser(t *testing.T) {
	perms := append([]string{"tenancy.org.read", "partner.supplier.read", "payments.statement.read", "tax.registration.read", "ledger.rate.read",
		"closing.close.read", "cash.position.read"}, fixture.ClosePermissions...)
	for _, p := range fixture.PaymentPermissions {
		if !slices.Contains(perms, p) {
			perms = append(perms, p)
		}
	}
	f := fixture.New(t, perms...)
	s := stackFor(t, f.Tenant, f.Tenant.Human)
	company := url.Values{"legal_entity_id": {f.DE.String()}}.Encode()
	paths := []string{"/suppliers", "/invoices", "/journal/entries?" + company, "/accounts", "/exchange-rates", "/payments", "/bank", "/tax",
		"/templates", "/close?" + company, "/closing", "/reports/trial-balance?" + company + "&fiscal_year=2026",
		"/reports/open-items?" + company + "&key_date=2026-04-15", ui.GalleryPath}
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}} {
		ctx, c := tab(t, browserCtx, l.header, 1280)
		for _, path := range paths {
			t.Run(fmt.Sprintf("%s %s", l.lang, path), func(t *testing.T) {
				if err := chromedp.Do(ctx, chromedp.Navigate(s.url+path), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
					t.Fatal(err)
				}
				bars, err := chromedp.Run(ctx, chromedp.Evaluate[[][]filterRow](filterRows))
				if err != nil {
					t.Fatal(err)
				}
				if len(bars) == 0 {
					t.Fatal("no filter bar on the page")
				}
				for i, bar := range bars {
					checkFilterBar(t, i, bar)
				}
				for _, e := range c.errors() {
					// The gallery's Frame exhibit frames the page itself, which
					// frame-ancestors 'none' refuses, as it should.
					if path == ui.GalleryPath && strings.Contains(e, "frame-ancestors") {
						continue
					}
					t.Errorf("browser: %s", e)
				}
			})
		}
	}
}

// checkFilterBar checks one bar's lines as TestFilterBarsInTheBrowser
// says.
func checkFilterBar(t *testing.T, i int, lines []filterRow) {
	t.Helper()
	button := false
	for n, line := range lines {
		for _, top := range line.Tops {
			if top-line.Top > 1 {
				t.Errorf("bar %d, line %d: an input's top at %.1f, want the line's %.1f (tops %v)", i, n, top, line.Top, line.Tops)
			}
		}
		button = button || line.Button
	}
	if !button {
		t.Errorf("bar %d: the submit button stands on no line of inputs (lines %+v)", i, lines)
	}
}

// wideList is the gallery's wide list (ds: "List page, wide") as the
// browser drew it: the tops of its filter bar's inputs and of its submit
// button, the values of its table that took more than one line, the
// excerpts taller than two lines, its table's headers, and whether the
// list reaches past the page's edge.
type wideList struct {
	Tops     []float64 `json:"tops"`
	Button   float64   `json:"button"`
	Wrapped  []string  `json:"wrapped"`
	Tall     []string  `json:"tall"`
	Headers  []string  `json:"headers"`
	Scrolled bool      `json:"scrolled"`
}

const readWideList = `(() => {
	const bar = document.querySelector("#gallery-wide-company").closest("form");
	const table = document.querySelector('table[aria-label="Supplier invoices, wide"]');
	const lines = e => e.getClientRects().length > 1 || (e.matches(".erp-tag") && e.getBoundingClientRect().height > 26);
	return {
		tops: [...bar.querySelectorAll("input:not([type=hidden]), select")].map(e => e.getBoundingClientRect().top),
		button: bar.querySelector("button[type=submit]").getBoundingClientRect().top,
		wrapped: [...table.querySelectorAll("td :is(.erp-code, time, .erp-amount, .erp-tag), td > a.erp-link > .erp-data, td > bdi:not(.erp-excerpt)")].filter(lines).map(e => e.textContent),
		tall: [...table.querySelectorAll(".erp-excerpt")].filter(e => e.getBoundingClientRect().height > 2 * 18 + 1).map(e => e.textContent),
		headers: [...table.querySelectorAll("th")].map(h => h.textContent.trim()),
		scrolled: table.closest(".erp-page-list").getBoundingClientRect().right > document.documentElement.clientWidth + 1,
	};
})()`

// TestWideListInTheBrowser: on a laptop's page (1200px and 1512px wide,
// the navigation open, the product owner's try-out of 11 Dec 2026) a
// list's four filters and its button stand on one line; in its table an
// identifier, a date, an amount, a status and a name keep to one line,
// a long text to two, the columns empty on every row are left out, and
// a table wider than the page scrolls in its frame, not the page.
func TestWideListInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s := newStack(t)
	signIn(t, browserCtx, s)
	for _, width := range []int64{1200, 1512} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			ctx, c := tab(t, browserCtx, "", width)
			if err := chromedp.Do(ctx, chromedp.Navigate(s.url+ui.GalleryPath), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
				t.Fatal(err)
			}
			l, err := chromedp.Run(ctx, chromedp.Evaluate[wideList](readWideList))
			if err != nil {
				t.Fatal(err)
			}
			for _, top := range l.Tops {
				if top-l.Tops[0] > 1 || l.Tops[0]-top > 1 {
					t.Errorf("an input's top at %.1f, want the first's %.1f: the filters on one line (tops %v)", top, l.Tops[0], l.Tops)
				}
			}
			if l.Button-l.Tops[0] > 1 || l.Tops[0]-l.Button > 1 {
				t.Errorf("the button's top at %.1f, want the inputs' %.1f", l.Button, l.Tops[0])
			}
			if len(l.Wrapped) > 0 {
				t.Errorf("got %q on more than one line, want each on one", l.Wrapped)
			}
			if len(l.Tall) > 0 {
				t.Errorf("got %q taller than two lines, want it cut after the second", l.Tall)
			}
			for _, empty := range []string{"Why it is on hold", "Entered by"} {
				if slices.Contains(l.Headers, empty) {
					t.Errorf("got the column %q, empty on every row, want it left out (headers %q)", empty, l.Headers)
				}
			}
			if l.Scrolled {
				t.Error("the list reaches past the page's edge, want its table to scroll in its frame")
			}
			for _, e := range c.errors() {
				if !strings.Contains(e, "frame-ancestors") {
					t.Errorf("browser: %s", e)
				}
			}
		})
	}
}
