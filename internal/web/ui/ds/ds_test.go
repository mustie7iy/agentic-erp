package ds

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

var errWrite = errors.New("write refused")

// failAfter accepts n writes, then refuses every one.
type failAfter struct{ n int }

func (f *failAfter) Write(p []byte) (int, error) {
	if f.n == 0 {
		return 0, errWrite
	}
	f.n--
	return len(p), nil
}

// WriteString takes a template's string in one write and leaves its last
// byte to templ's buffer, which hands it over at the template's next write:
// every write of the generated code still reaches this writer, and a
// component is rendered twice for each of its writes rather than once for
// each of its bytes (internal/web/ui's failAfter has the reasoning).
func (f *failAfter) WriteString(s string) (int, error) {
	if f.n == 0 {
		return 0, errWrite
	}
	f.n--
	return len(s) - 1, nil
}

// locale is a request's context: the default locale and a nonce.
func locale(t *testing.T) context.Context {
	t.Helper()
	c, err := i18n.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	return templ.WithNonce(i18n.With(context.Background(), c.Default()), "nonce-value")
}

// html is the component's markup.
func html(t *testing.T, ctx context.Context, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(ctx, &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	return out.String()
}

// table is a navigation table: home, a module with two screens and, in
// a second group, one still planned, a module without any, and a public
// row.
var navTable = []NavRow{
	{Path: "/", Label: i18n.NavHome, Icon: "home", Public: true},
	{Module: i18n.ModuleFinance, Path: "/invoices", Label: i18n.NavInvoices, Icon: "receipt", Any: []string{"payables.invoice.read"}},
	{Module: i18n.ModuleFinance, Path: "/close", Label: i18n.NavBank, Icon: "calendar-month", Any: []string{"ledger.period.read", "ledger.entry.read"}},
	{Module: i18n.ModuleFinance, Group: i18n.NavGroupTreasury, Path: "/cash", Label: i18n.CashNav, Icon: "wallet", Any: []string{"cash.position.read"}, Planned: true},
	{Module: i18n.ModuleSales, Label: i18n.ModuleSales, Icon: "handshake"},
	{Module: i18n.ModuleAdministration, Path: "/health", Label: i18n.NavStatus, Icon: "server", Public: true},
}

// pages are the shell's variants around a page.
func pages() map[string]templ.Component {
	assets := Assets{Tokens: "/static/css/tokens.0.css", CSS: "/static/css/erpds.0.css", Script: "/static/js/erpds.0.js", Sheet: "/static/css/workspace.0.css", HTMX: "/static/vendor/htmx.0.js"}
	signedIn := Shell{Title: M(i18n.HomeTitle), Assets: assets, Nav: navTable, Current: "/close", CSRF: "token-1", Company: Raw("Acme GmbH")}
	return map[string]templ.Component{
		"shell signed in":  signedIn.Page(Value("content")),
		"shell signed out": Shell{Title: Raw("Sign in"), Assets: assets, Nav: NavFor(navTable, nil), Sheet: true}.Page(Value("content")),
		"shell continue":   Shell{Title: Raw("Continue"), Assets: assets, Refresh: "/health?x=1"}.Page(Value("content")),
		"gallery page":     GalleryPage([]Exhibit{{Name: "Tag", View: Tag{Label: Raw("Paid")}}}),
		"text":             Text(func(context.Context) string { return "<b>" }),
		"message":          T(i18n.HomeTitle),
	}
}

// parts are the templates a component is made of, each rendered alone:
// a template's own first and last steps run only where it is the
// outermost.
func parts() map[string]templ.Component {
	form, lines := sampleForm(), LineItems{Table: sampleLines(), Totals: []Total{{Label: Raw("Net"), Value: Number("1.00")}}}
	bars, line := sampleCharts()
	field := func(i, j int) Field { return form.Sections[i].Fields[j] }
	row := navTable[1]
	item := ListItem{Title: Raw("Invoice"), Sub: Raw("Gulf Star"), End: Number("1.00"), Href: "/x"}
	stat := Stat{Label: Raw("Cash"), Value: Raw("1.1M"), Unit: Raw("AED"), Exact: "1,130,000.00", Delta: Raw("6%"), Note: Raw("vs. November"), Tone: "good", Href: "/x"}
	approval := Approval{Title: Raw("Your approval"), Requester: Raw("Amira"), Subject: Raw("Invoice"), Note: &AgentNote{Agent: Raw("Agent:"), Text: Raw("check"), Basis: Raw("why")}}
	doc := DocumentPage{Header: PageHeader{Title: Raw("Invoice")}, Lines: &lines, Approval: &approval, Timeline: Timeline{{What: Raw("created")}}, History: Raw("History")}
	shell := Shell{}
	prefs := Shell{CSRF: "token", Quick: "/q", Pinned: []NavRow{row}, Recent: []NavRow{row}, Sidebar: "stone",
		Prefs: &PrefForms{PinAction: "/pin", Pinned: true, SidebarAction: "/colour", Path: row.Path}}
	removing := Shell{CSRF: "token", Recent: []NavRow{row, navTable[2]}, Prefs: &PrefForms{RecentAction: "/remove", Path: row.Path}}
	return map[string]templ.Component{
		"search form": searchForm("/screens"), "all screens link": allScreensLink("/screens"), "quick placeholder": quickPlaceholder(prefs),
		"slot": slotFor(PinID), "preferences": prefs.Preferences(), "quick rows": quickRows(prefs), "pin form": pinForm(prefs),
		"quick rows with removal": quickRows(removing), "recent form": recentForm(removing),
		"colour form": colourForm(prefs), "shell with preferences": prefs.Page(Raw("c")),
		"shell in an area": Shell{Title: Raw("x"), Nav: prunedTable, Current: "/asset-transfers", Search: "/screens"}.Page(Raw("c")),
		"side bar rows":    Shell{Nav: prunedTable, Current: "/asset-transfers"}.sideBarRows(), "area nav": areaNav(prunedTable[1:4], "/asset-transfers"),
		"button": Button{Label: Raw("Post")}, "button link": Button{Label: Raw("Open"), Href: "/x", Icon: "open", IconOnly: true}, "link": Link{Label: Raw("x"), Href: "/x"},
		"tag": Tag{Label: Raw("Paid")}, "status": Status{Label: Raw("Matched"), Tone: Success}, "message": Message{Tone: Danger, Title: Raw("No"), Body: Raw("why")},
		"empty": Empty{Icon: "document", Title: Raw("None"), Body: Raw("yet"), Actions: Button{Label: Raw("Add")}}, "card": Card{Title: Raw("Card"), Body: Raw("body"), Span: 3},
		"stat link": stat, "stat link part": stat.link(), "stat tile": stat.tile(), "stat content": stat.content(), "stat plain": Stat{Label: Raw("Open"), Value: Raw("3"), Span: 12},
		"breadcrumb": Breadcrumb{{Label: Raw("Finance"), Href: "/"}, {Label: Raw("Invoice")}}, "current crumb": currentCrumb(Raw("Invoice")),
		"crumb link": crumbLink(Link{Label: Raw("Finance"), Href: "/"}), "tabs": Tabs{Label: Raw("Sections"), Items: []Tab{{Label: Raw("Overview"), Href: "/x", Count: "2"}}},
		"badge": badge("2"), "toolbar": Toolbar{Start: Raw("start"), End: Raw("end")}, "pagination": Pagination{Range: Raw("1–2"), Prev: "/p", Next: "/n"},
		"page step": pageStep("/n", i18n.DSNextPage, "chevron-right"), "page step none": pageStep("", i18n.DSPreviousPage, "chevron-left"),
		"facts": Facts{Items: []Fact{{Label: Raw("Date"), Value: Raw("today")}}}, "timeline": Timeline{{Who: Raw("Amira"), What: Raw("created"), Note: Raw("n"), Quote: Raw("q")}},
		"approval": approval, "agent note": agentNote(*approval.Note), "dialog": Dialog{ID: "d", Title: Raw("Sure?"), Body: Raw("b"), Actions: Raw("a")},
		"page header": PageHeader{Title: Raw("Invoice"), Actions: Raw("a")}, "page actions": pageActions(Raw("a")), "small": small(Raw("s")), "span": span1(Raw("s")),
		"list": List{item, {Title: Raw("Entry")}}, "list link": listLink(item), "list text": listText(item), "list content": item.content(),
		"person": personName("Avery"), "agent": agentName("Matching agent"), "principal": Principal{Name: "Avery", Agent: true},
		"chart bars": bars, "chart line": line, "chart sub": chartSub(Raw("2026")),
		"field": field(0, 0), "checkbox": field(1, 1).checkbox(), "text input": field(0, 0).textInput(), "amount input": field(0, 2).amount(), "select": field(1, 0).selectBox(),
		"text area": field(1, 3).textArea(), "required": requiredMark(), "optional": optionalMark(), "help": fieldHelp("f", Raw("h")), "error": fieldError("f", Raw("e")),
		"paragraph": paragraph(Raw("p")), "form": form, "filter bar": FilterBar{Action: "/x", Fields: []Field{{ID: "q", Label: Raw("Search")}}},
		"filter chips": filterChips(FilterBar{Summary: Raw("3"), Chips: []Chip{{Label: Raw("Open"), Remove: "/x"}}}),
		"sheet link":   sheetLink("/static/css/workspace.0.css"), "refresh": refreshMeta("/x"), "sheet": sheet(Raw("c")), "nav group": navGroup(i18n.NavGroupLedger),
		"decision button": decisionButton(ActionForm{ID: "d", Help: Raw("h"), Submit: Button{Label: Raw("b")}}),
		"decision fold":   decisionFold(ActionForm{ID: "d", Submit: Button{Label: Raw("b"), Kind: DangerKind}}),
		"decisions":       Decisions{Forms: []ActionForm{{Submit: Button{Label: Raw("b")}}}}.view(),
		"nav link":        navLink(row, row.Path), "nav soon": navSoon(row), "account": accountMenu(Shell{CSRF: "token"}), "shell bare": shell.Page(nil),
		"list page": ListPage{Header: PageHeader{Title: Raw("Invoices")}, Table: sampleTable()}, "document page": doc, "document aside": documentAside(doc),
		"document bare": DocumentPage{Header: PageHeader{Title: Raw("Entry")}}, "form page": FormPage{Header: PageHeader{Title: Raw("New")}, Form: form},
		"dashboard": DashboardPage{Header: PageHeader{Title: Raw("Home")}, Tiles: []Stat{stat}, Cards: []templ.Component{Card{Body: Raw("c")}}},
		"table":     sampleTable(), "table part": sampleTable().table(), "table foot": sampleTable().footRow(), "sort link": sortLink(sampleTable().Columns[0]),
		"sr only": srOnly(Raw("Actions")), "row link": rowLink("/x", Raw("5100000482")), "line items": lines, "totals": totals(lines.Totals),
		"gallery":           GalleryPage(nil),
		"document timeline": DocumentPage{Header: PageHeader{Title: Raw("Entry")}, Timeline: Timeline{{What: Raw("posted")}}},
		"checkbox in error": Field{Kind: CheckboxField, ID: "c", Label: Raw("Agree"), Help: Raw("h"), Error: Raw("Tick the box.")},
		"table zebra":       Table{Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("1")}}}, Zebra: true, Density: "compact"},
		"table plain":       Table{Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("1")}}}},
		"table wide":        wideTable(),
	}
}

// TestComponentsRender renders every exhibit of the gallery and the
// shell as a page would, and then into a writer that refuses its first,
// second, … write until one succeeds, so every write's error path in the
// generated code runs and returns the error; and with a cancelled
// context, which a template refuses before writing.
func TestComponentsRender(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	// One byte: every write reaches the failing writer at once.
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	all := pages()
	for name, c := range parts() {
		all["part "+name] = c
	}
	for _, e := range Gallery() {
		all[e.Name] = e.View
	}
	for name, c := range all {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := c.Render(ctx, &out); err != nil || out.Len() == 0 {
				t.Fatalf("render: %v, %d bytes", err, out.Len())
			}
			// templ's generated code replaces nil children with none.
			if err := c.Render(templ.WithChildren(ctx, nil), &out); err != nil {
				t.Errorf("render with nil children: %v", err)
			}
			if err := c.Render(ctx, &failAfter{}); !errors.Is(err, errWrite) {
				t.Errorf("render into a refusing writer: got %v, want the write's error", err)
			}
			for n := 0; ; n++ {
				if n > 40000 {
					t.Fatal("no render succeeded within 40000 writes")
				}
				var b templruntime.Buffer
				b.Reset(&failAfter{n: n})
				err := c.Render(ctx, &b)
				if err == nil {
					err = b.Flush()
				}
				if err == nil {
					break
				}
				if !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
			}
		})
	}
}

// TestCancelled: a template refuses a cancelled request before writing.
func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(locale(t))
	cancel()
	for name, c := range parts() {
		var out bytes.Buffer
		if err := c.Render(ctx, &out); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: got %v, want context.Canceled", name, err)
		}
	}
}

// TestIcons: every icon of the set draws, in both weights where it has
// them; a name the set does not hold is refused, so a screen cannot ship
// a missing icon; and the set's licence travels with it.
func TestIcons(t *testing.T) {
	ctx := locale(t)
	names := IconNames()
	if len(names) != len(regular) || len(names) < 200 {
		t.Fatalf("icons: got %d names, want the set's %d", len(names), len(regular))
	}
	for _, name := range names {
		if !HasIcon(name) {
			t.Errorf("%s: listed and not held", name)
		}
		for _, filled := range []bool{false, true} {
			if got := html(t, ctx, Glyph{Name: name, Filled: filled}); !strings.HasPrefix(got, `<span class="erp-icon" aria-hidden="true"><svg `) || !strings.HasSuffix(got, "</svg></span>") {
				t.Errorf("%s (filled %v): got %.80q…, want a decorative svg", name, filled, got)
			}
		}
	}
	for name := range filled {
		if !HasIcon(name) {
			t.Errorf("%s: a solid icon without its outline", name)
		}
	}
	var out bytes.Buffer
	if err := Icon("no-such-icon").Render(ctx, &out); err == nil || !strings.Contains(err.Error(), `ds: unknown icon "no-such-icon"`) || out.Len() != 0 {
		t.Errorf("an unknown icon: got %v and %q, want it refused and nothing written", err, out.String())
	}
	if HasIcon("no-such-icon") {
		t.Error("an unknown icon is held")
	}
	if got := html(t, ctx, Glyph{Name: "bot", Label: Raw("Automated")}); !strings.Contains(got, `role="img"`) || !strings.Contains(got, `aria-label="Automated"`) || strings.Contains(got, `<span class="erp-icon" aria-hidden`) {
		t.Errorf("a labelled icon: got %.120q…, want an image with its name", got)
	}
	licence, err := os.ReadFile("fluent-icons.LICENSE")
	if err != nil || !strings.Contains(string(licence), "MIT License") || !strings.Contains(string(licence), "Microsoft Corporation") {
		t.Errorf("the icons' licence: %v, %d bytes; want the MIT licence of Fluent UI System Icons", err, len(licence))
	}
}

// TestNavFor: before sign-in the public rows alone; signed in, the rows
// one of whose permissions the person holds, and those that ask for none,
// when the person holds each of a row's All too.
func TestNavFor(t *testing.T) {
	paths := func(rows []NavRow) string {
		var out []string
		for _, r := range rows {
			out = append(out, string(r.Label))
		}
		return strings.Join(out, " ")
	}
	for name, tc := range map[string]struct {
		may  func(string) bool
		want string
	}{
		"signed out":      {nil, "nav.home nav.status"},
		"no permission":   {func(string) bool { return false }, "nav.home module.sales nav.status"},
		"second of two":   {func(p string) bool { return p == "ledger.entry.read" }, "nav.home nav.bank module.sales nav.status"},
		"all":             {func(string) bool { return true }, "nav.home nav.invoices nav.bank cash.nav spend.nav module.sales nav.status"},
		"invoices alone":  {func(p string) bool { return p == "payables.invoice.read" }, "nav.home nav.invoices module.sales nav.status"},
		"one of all":      {func(p string) bool { return p != "procurement.order.read" }, "nav.home nav.invoices nav.bank cash.nav module.sales nav.status"},
		"all without any": {func(p string) bool { return p != "analytics.query.run" }, "nav.home nav.invoices nav.bank cash.nav module.sales nav.status"},
	} {
		t.Run(name, func(t *testing.T) {
			// A row of the analytics: one of Any and each of All.
			table := slices.Insert(slices.Clone(navTable), 4, NavRow{Module: i18n.ModuleFinance, Path: "/spend", Label: i18n.SpendNav, Icon: "data-pie",
				Any: []string{"analytics.query.run"}, All: []string{"payables.invoice.read", "procurement.order.read"}})
			if got := paths(NavFor(table, tc.may)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestShell: the page names its language and direction, marks the
// current row alone, heads each module once, offers sign-out to a
// signed-in person alone, links no row of a module without screens nor a
// screen still planned, and heads each group of a module the person
// sees.
func TestShell(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, pages()["shell signed in"])
	for _, want := range []string{`lang="en"`, `dir="ltr"`, `action="/logout"`, `name="csrf_token"`, `value="token-1"`, `aria-current="page"`,
		`id="main"`, `hx-headers`, "Acme GmbH", `data-erp-theme`} {
		if !strings.Contains(got, want) {
			t.Errorf("signed in: want %q in the page", want)
		}
	}
	for what, n := range map[string]int{`aria-current="page"`: 1, `class="erp-sidenav-head"`: 2, `<a href=`: 3, `<a aria-current="page" href=`: 1, "workspace.0.css": 0, `class="ws"`: 0,
		`class="erp-sidenav-item erp-sidenav-item--soon"`: 2, `href="/cash"`: 0, `<p>Treasury</p>`: 1, "Treasury": 1, `class="erp-sidenav-item"`: 0, `<svg class=`: 0} {
		if c := strings.Count(got, what); c != n {
			t.Errorf("signed in: %s: got %d, want %d", what, c, n)
		}
	}
	one := Shell{Title: Raw("x"), Nav: NavFor(navTable, func(p string) bool { return p == "cash.position.read" })}
	if got := html(t, ctx, one.Page(Value("c"))); !strings.Contains(got, `<span>Finance</span>`) || !strings.Contains(got, `</summary> <p>Treasury</p>`) {
		t.Errorf("one group seen: got %s, want the module's heading, then the group's", got)
	}
	out := html(t, ctx, pages()["shell signed out"])
	for what, n := range map[string]int{`action="/logout"`: 0, "hx-headers": 0, "workspace.0.css": 1, `class="ws"`: 1, `<a href=`: 2} {
		if c := strings.Count(out, what); c != n {
			t.Errorf("signed out: %s: got %d, want %d", what, c, n)
		}
	}
	if next := html(t, ctx, pages()["shell continue"]); !strings.Contains(next, `http-equiv="refresh"`) || !strings.Contains(next, "0;url=/health?x=1") {
		t.Errorf("a continue page: want its refresh, got %q", next[:min(len(next), 600)])
	}
	if bare := html(t, context.Background(), Shell{Title: Raw("x")}.Page(Value("c"))); !strings.Contains(bare, `lang="en"`) || !strings.Contains(bare, `dir="ltr"`) {
		t.Error("without a locale: want en, ltr")
	}
}

// TestEscaped: texts and values are escaped, never markup, and a link
// templ cannot trust is replaced.
func TestEscaped(t *testing.T) {
	ctx := locale(t)
	for name, c := range map[string]templ.Component{
		"value": Value(`<script>alert("x")</script>`), "text": pages()["text"], "raw": Raw("<b>"), "principal": Principal{Name: "<b>"},
		"tag": Tag{Label: Raw("<b>")}, "code": Code("<b>"), "amount": Money("<b>", "<b>"), "data": Data("<b>"),
	} {
		if got := html(t, ctx, c); strings.Contains(got, "<b>") || strings.Contains(got, "<script>") {
			t.Errorf("%s: got %q, want it escaped", name, got)
		}
	}
	if got := html(t, ctx, Link{Label: Raw("x"), Href: "javascript:alert(1)"}); strings.Contains(got, "javascript:") {
		t.Errorf("a javascript link: got %q, want templ's replacement", got)
	}
}

// TestCompact: a whole number in the short form, truncated, by integer
// arithmetic; the smallest int64 too.
func TestCompact(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 950: "950", 1_000: "1K", 84_310: "84.3K", 1_130_000: "1.1M", 1_999_999: "1.9M", 2_000_000_000: "2B",
		-1_250: "−1.2K", -7: "−7", 9_223_372_036_854_775_807: "9223372036.8B", -9_223_372_036_854_775_808: "−9223372036.8B"} {
		if got := Compact(n); got != want {
			t.Errorf("%d: got %q, want %q", n, got, want)
		}
	}
}

// TestAxisTop: the value axis ends at the smallest round figure that
// holds every point, in four steps; values no round figure of an int64
// holds end it at the largest.
func TestAxisTop(t *testing.T) {
	for most, want := range map[int64]int64{0: 4, 3: 4, 4: 4, 5: 8, 521_000: 800_000, 800_000: 800_000, 800_001: 2_000_000,
		2_000_000_000_000_000_000: 2_000_000_000_000_000_000, 9_223_372_036_854_775_807: 9_223_372_036_854_775_807} {
		if got := axisTop([]Point{{Value: most}, {Value: -5}}); got != want {
			t.Errorf("%d: got %d, want %d", most, got, want)
		}
	}
}

// TestCharts: a chart draws its points with integers alone, whatever
// their size: no bar or point leaves the plot.
func TestCharts(t *testing.T) {
	ctx := locale(t)
	for name, points := range map[string][]Point{
		"none": nil, "one": {{Label: "Jan", Value: 7}}, "zero": {{Label: "Jan"}, {Label: "Feb"}},
		"huge":     {{Label: "Jan", Value: 9_223_372_036_854_775_807}, {Label: "Feb", Value: 1}},
		"negative": {{Label: "Jan", Value: -40}, {Label: "Feb", Value: 40}},
	} {
		for _, kind := range []string{BarChart, LineChart} {
			got := html(t, ctx, Chart{Kind: kind, Title: Raw("Revenue"), Category: Raw("Month"), Series: Raw("AED"), Points: points})
			if strings.Contains(got, "NaN") || strings.Contains(got, `="-`) || strings.Contains(got, "e+") {
				t.Errorf("%s %s: a coordinate outside the plot or not a whole number in %q", name, kind, got[max(0, strings.Index(got, `="-`)-80):])
			}
			if len(points) > 0 && !strings.Contains(got, "<svg") {
				t.Errorf("%s %s: want a drawing", name, kind)
			}
		}
	}
}

// TestAmount: an amount is the API's decimal string in the person's
// locale, its currency after it, a negative one in parentheses; it never
// passes through a floating-point number, so every digit survives.
func TestAmount(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		a    Amount
		want string
	}{
		"money":     {Money("1284330.00", "AED"), `<bdi class="erp-amount" translate="no">1,284,330.00<small>AED</small></bdi>`},
		"negative":  {Money("-1200.00", "AED"), `<bdi class="erp-amount erp-neg" translate="no">(1,200.00)<small>AED</small></bdi>`},
		"number":    {Number("12480.00"), `<bdi class="erp-amount" translate="no">12,480.00</bdi>`},
		"long":      {Number("123456789012345678901234.56"), `<bdi class="erp-amount" translate="no">123456789012345678901234.56</bdi>`},
		"no digits": {Money("0", "JPY"), `<bdi class="erp-amount" translate="no">0<small>JPY</small></bdi>`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, ctx, tc.a); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := html(t, context.Background(), Money("-1200.00", "AED")); !strings.Contains(got, "1200.00") {
		t.Errorf("without a locale: got %q, want the API's digits", got)
	}
}

// TestTableFrame: a table with rows scrolls sideways in its frame, which
// takes the keyboard's focus and is a region named as the table is; an
// empty table's frame is neither.
func TestTableFrame(t *testing.T) {
	ctx := locale(t)
	table := Table{Caption: Raw("Open items"), Columns: []Column{{Label: Raw("A")}}, Rows: []Row{{Cells: []templ.Component{Raw("1")}}}}
	if got, want := html(t, ctx, table), `<div aria-label="Open items" class="erp-table-wrap" role="region" tabindex="0">`; !strings.HasPrefix(got, want) {
		t.Errorf("a table with rows: got %q, want it to begin %q", got, want)
	}
	table.Caption = Msg{}
	if got, want := html(t, ctx, table), `<div class="erp-table-wrap" tabindex="0">`; !strings.HasPrefix(got, want) {
		t.Errorf("a table without a caption: got %q, want it to begin %q", got, want)
	}
	table.Rows = nil
	if got, want := html(t, ctx, table), `<div class="erp-table-wrap">`; !strings.HasPrefix(got, want) {
		t.Errorf("an empty table: got %q, want it to begin %q", got, want)
	}
}
