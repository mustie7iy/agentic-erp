package e2e

import (
	"context"
	"fmt"
	"testing"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// shellContrast sets the shell's palette, fill and theme as the page's
// attributes would (design system 2.2: data-erp-sidebar, absent for
// Indigo; data-erp-sidebar-fill="solid"; data-theme on the document),
// then reads, for the side navigation and the header, the lowest contrast
// of their text on the colours behind it, as the design system checks
// it: the primary text on both stops of a gradient (or the flat fill)
// and on each with the hover's and the current item's layer over it, the
// secondary text (a group's heading, a module not yet built, which no
// hover or current item shows) on the stops. It also says whether the
// side navigation is drawn as a gradient.
const shellContrast = `((palette, fill, theme) => {
	const shell = document.querySelector(".erp-shell"), root = document.documentElement;
	palette ? shell.setAttribute("data-erp-sidebar", palette) : shell.removeAttribute("data-erp-sidebar");
	fill ? shell.setAttribute("data-erp-sidebar-fill", fill) : shell.removeAttribute("data-erp-sidebar-fill");
	root.setAttribute("data-theme", theme);
	const probe = document.createElement("i");
	document.body.append(probe);
	const rgba = c => {
		probe.style.color = "";
		probe.style.color = c.trim();
		const v = getComputedStyle(probe).color.match(/[\d.]+/g).map(Number);
		return {r: v[0], g: v[1], b: v[2], a: v.length > 3 ? v[3] : 1};
	};
	const over = (top, under) => ({r: top.r * top.a + under.r * (1 - top.a), g: top.g * top.a + under.g * (1 - top.a), b: top.b * top.a + under.b * (1 - top.a), a: 1});
	const lum = c => [c.r, c.g, c.b].map(x => x / 255).map(x => x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4).reduce((s, x, i) => s + x * [0.2126, 0.7152, 0.0722][i], 0);
	const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
	const read = el => {
		const st = getComputedStyle(el), v = n => st.getPropertyValue(n), image = st.backgroundImage;
		const stops = image !== "none" ? (image.match(/rgba?\([^)]*\)/g) || []).map(rgba) : [rgba(st.backgroundColor)];
		const backs = stops.flatMap(s => [s, over(rgba(v("--shell-hover")), s), over(rgba(v("--shell-selected")), s)]);
		const text = rgba(v("--shell-text")), second = rgba(v("--shell-text-secondary"));
		const min = Math.min(...backs.map(b => ratio(text, b)), ...stops.map(s => ratio(second, s)));
		return {gradient: image.startsWith("linear-gradient"), stops: stops.length, min};
	};
	const nav = read(document.querySelector(".erp-sidenav")), head = read(document.querySelector(".erp-shell-header"));
	probe.remove();
	return {gradient: nav.gradient, stops: nav.stops, nav: nav.min, header: head.min};
})`

// shellReading is what shellContrast reads.
type shellReading struct {
	Gradient bool    `json:"gradient"`
	Stops    int     `json:"stops"`
	Nav      float64 `json:"nav"`
	Header   float64 `json:"header"`
}

// TestShellPalettesInTheBrowser: the shell's three palettes (Indigo, the
// default with no attribute, Graphite and Stone) in both themes, with
// the side navigation's gradient (the default) and solid fill: the
// navigation is a two-stop gradient unless solid, and its text and the
// header's read at 4.5:1 or more on the colours behind them, the hover's
// and the current item's layers included (design system 2.2, its own
// contrast check; WCAG 2.2 1.4.3). A person who asks for more contrast
// gets the solid fill whatever the page says.
func TestShellPalettesInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s := newStack(t)
	signIn(t, browserCtx, s)
	ctx, _ := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/"), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, palette := range []string{"", "graphite", "stone", "indigo"} {
			for _, fill := range []string{"", "solid"} {
				t.Run(fmt.Sprintf("%q %q %s", palette, fill, theme), func(t *testing.T) {
					checkShell(t, ctx, fmt.Sprintf("%s(%q, %q, %q)", shellContrast, palette, fill, theme), fill == "")
				})
			}
		}
	}
	more := emulation.SetEmulatedMediaParams{Features: []*emulation.MediaFeature{{Name: "prefers-contrast", Value: "more"}}}
	if _, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, more); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, palette := range []string{"", "graphite", "stone", "indigo"} {
			t.Run(fmt.Sprintf("%q more contrast %s", palette, theme), func(t *testing.T) {
				checkShell(t, ctx, fmt.Sprintf("%s(%q, %q, %q)", shellContrast, palette, "", theme), false)
			})
		}
	}
}

// checkShell runs read, a call of shellContrast, and checks what it
// read: a gradient or not as gradient says, and the text's contrast.
func checkShell(t *testing.T, ctx context.Context, read string, gradient bool) {
	t.Helper()
	got, err := chromedp.Run(ctx, chromedp.Evaluate[shellReading](read))
	if err != nil {
		t.Fatal(err)
	}
	if got.Gradient != gradient {
		t.Errorf("navigation drawn as a gradient: got %v, want %v", got.Gradient, gradient)
	}
	if want := map[bool]int{true: 2, false: 1}[gradient]; got.Stops != want {
		t.Errorf("colours behind the navigation: got %d, want %d", got.Stops, want)
	}
	if got.Nav < 4.5 {
		t.Errorf("navigation's lowest text contrast: got %.2f, want at least 4.5", got.Nav)
	}
	if got.Header < 4.5 {
		t.Errorf("header's lowest text contrast: got %.2f, want at least 4.5", got.Header)
	}
	t.Logf("lowest contrast: navigation %.2f, header %.2f", got.Nav, got.Header)
}
