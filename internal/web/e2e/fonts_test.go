package e2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// fontReading is what readFonts reads once the page's fonts have
// settled: the body's font stack, whether the browser holds IBM Plex
// Sans ready for its text, and every face it loaded, by family and weight.
type fontReading struct {
	Family string   `json:"family"`
	Ready  bool     `json:"ready"`
	Loaded []string `json:"loaded"`
}

const readFonts = `(async () => {
	await document.fonts.ready;
	return {
		family: getComputedStyle(document.body).fontFamily,
		ready: document.fonts.check('400 14px "IBM Plex Sans"', document.body.innerText),
		loaded: [...document.fonts].filter(f => f.status === "loaded").map(f => f.family.replaceAll('"', "") + " " + f.weight),
	};
})()`

// TestFontsInTheBrowser: a page of the workspace is drawn in IBM Plex
// Sans, loaded from this origin (ADR-0085, PO 2026-12-22): the body's
// stack names it first, the browser loaded its regular face, and a page
// with no Arabic text loaded no Arabic face (unicode-range). The Content
// Security Policy refused nothing on the way (the console holds no error).
func TestFontsInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s := newStack(t)
	ctx, c := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/health"), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[fontReading](readFonts, chromedp.EvalAwaitPromise))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Family, `"IBM Plex Sans", "IBM Plex Sans Arabic"`) {
		t.Errorf("body's font stack: got %s, want IBM Plex Sans first", got.Family)
	}
	if !got.Ready {
		t.Error("document.fonts.check: got false, want IBM Plex Sans loaded for the page's text")
	}
	if !slices.Contains(got.Loaded, "IBM Plex Sans 400") {
		t.Errorf("faces loaded: got %v, want IBM Plex Sans 400 among them", got.Loaded)
	}
	if slices.ContainsFunc(got.Loaded, func(f string) bool { return strings.HasPrefix(f, "IBM Plex Sans Arabic") }) {
		t.Errorf("faces loaded: got %v, want no Arabic face on a page without Arabic text", got.Loaded)
	}
	if errs := c.errors(); len(errs) > 0 {
		t.Errorf("browser errors: got %v, want none", errs)
	}
}
