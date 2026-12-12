package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// materialForms is the stack of a configured tenant whose approver
// creates and changes materials of company 2000 (batch 120), all of it
// made through the API: plant P100 with its storage location P100S and
// the approved material "Bolt M8" kept there.
type materialForms struct {
	stack
	f    fixture.Env
	bolt string
}

func newMaterialForms(t *testing.T) materialForms {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.Inventory, append([]string{"tenancy.org.read"}, fixture.InventoryPermissions...)...)
	s := materialForms{f: f}
	plant, location := f.Plant(t, f.DE, "P100")
	s.bolt, _ = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

const newMaterial = "/materials/new"

func (s materialForms) editPath() string { return "/materials/" + s.bolt + "/edit" }

// checkMaterialForms checks the new material's form and a material's
// change, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkMaterialForms(t *testing.T, s materialForms, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{newMaterial + "?legal_entity_id=" + s.f.DE.String(), s.editPath()} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestMaterialFormsInTheBrowser: the material's forms in English and
// French.
func TestMaterialFormsInTheBrowser(t *testing.T) {
	checkMaterialForms(t, newMaterialForms(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMaterialFormsInPseudoLocalesInTheBrowser: the same forms in both
// pseudo-locales.
func TestMaterialFormsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMaterialForms(t, newMaterialForms(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// leftForm waits until the browser has left the form at path for the
// material's page or its change waiting for approval.
func leftForm(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	var at string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname`))
		at = got
		return err == nil && strings.HasPrefix(got, "/material") && got != path // a material's page or its change's (ui.MaterialChangesPath)
	}, "the browser did not leave %s: at %s", path, at)
}

// TestMaterialFormJobsInTheBrowser: the material clerk's job as they do it,
// each state checked by axe. At a desktop's width they type a new
// material with a weight that is no number, save, and are told beside
// it, what they typed kept; they correct it, tick the storage location
// and save, landing on the change that creates it, which says it was saved. At a phone's width, in French, they
// add a unit to the bolt and request the change; its form then says the
// change waits for approval.
func TestMaterialFormJobsInTheBrowser(t *testing.T) {
	s := newMaterialForms(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newMaterial+"?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#materialform-description")),
		chromedp.SendKeys(chromedp.CSS("#materialform-description"), "Hex nut M6"),
		chromedp.SendKeys(chromedp.CSS("#materialform-base-unit"), "EA"),
		chromedp.SendKeys(chromedp.CSS("#materialform-group"), "nuts"),
		chromedp.SendKeys(chromedp.CSS("#materialform-base_gross_weight"), "heavy"),
		chromedp.SendKeys(chromedp.CSS("#materialform-base_weight_unit"), "KG"),
		chromedp.Click(chromedp.CSS("#materialform-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, newMaterial, "Enter a number of up to ten digits")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "materialform-refused-1280")
	if kept, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#materialform-description').value`)); err != nil || kept != "Hex nut M6" {
		t.Errorf("the form after the refusal: got %q (%v), want what was typed", kept, err)
	}
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#materialform-base_gross_weight"), "0.01"),
		chromedp.Click(chromedp.CSS("#materialform-plant-0-0")),
		chromedp.Click(chromedp.CSS("#materialform-save")),
	); err != nil {
		t.Fatal(err)
	}
	leftForm(t, desk, newMaterial)
	waitForText(t, desk, "done=saved", "The material was saved as this change")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.editPath()), chromedp.WaitVisible(chromedp.CSS("#line-1-unit_code")),
		chromedp.SetValue(chromedp.CSS("#line-1-unit_code"), "BOX"),
		chromedp.SetValue(chromedp.CSS("#line-1-unit_numerator"), "50"),
		chromedp.SetValue(chromedp.CSS("#line-1-unit_denominator"), "1"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#materialform-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#materialform-save")),
	); err != nil {
		t.Fatal(err)
	}
	leftForm(t, phone, s.editPath())
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.editPath())); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, s.editPath(), "En attente d’approbation")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "materialform-waiting-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		// The refused form is the browser's to log (422); the change's page the
		// form lands on is built, so a 404 is a failure.
		if !strings.Contains(e, "status of 422") {
			t.Errorf("browser: %s", e)
		}
	}
}
