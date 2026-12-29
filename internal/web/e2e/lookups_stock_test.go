package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The Stock and supply forms' pick lists (lookup roll-out, wave 2, lane
// lst; ADR-0087) in a browser against the real API: a movement posted
// and a material requested without typing a code, by a person who holds
// the lookup's permissions beside the warehouse's own.

// pickStock is company 2000 with plant P100, its storage location
// P100S and the material "Bolt M8" kept there, an initial entry's
// reason FOUND, for a warehouse clerk who reads the pick lists.
func pickStock(t *testing.T) (fixture.Env, string) {
	t.Helper()
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		c.Inventory.MovementTypes = append(c.Inventory.MovementTypes,
			config.MovementTypeReasons{MovementType: "561", Reasons: []config.MovementReason{{Code: "FOUND", Description: "Found in stock"}}})
	}, append([]string{"tenancy.org.read", "inventory.stock.read", "lookup.code.read", "lookup.party.read"}, fixture.InventoryPermissions...)...)
	plant, location := f.Plant(t, f.DE, "P100")
	_, number := f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "100"})
	return f, number
}

// typedIn types the text in the field with the id.
func typedIn(t *testing.T, ctx context.Context, id, text string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.SendKeys(chromedp.CSS("#"+id), text)); err != nil {
		t.Fatal(err)
	}
}

// TestMovementPickListsInTheBrowser: the warehouse clerk enters an
// initial entry of stock for company 2000: the company taken first, its
// plant and the plant's storage location from the drop-downs of the
// company's, which hold what the API's lookup answers, the material
// found by the start of its number, the unit and the reason taken from
// their lists; the movement is posted, and the API holds it with the
// material, the plant and the reason picked. The form passes axe with
// its lists.
func TestMovementPickListsInTheBrowser(t *testing.T) {
	f, number := pickStock(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/stock-movements/new?type=561"), chromedp.WaitVisible(chromedp.CSS("#movement-company"))); err != nil {
		t.Fatal(err)
	}
	de := "legal_entity_id=" + f.DE.String()
	take(t, desk, "movement-company", f.DE.String())
	sameAsTheOperation(t, desk, s, f, "#line-1-item_plant option", "/v1/lookups/plant?page_size=500&"+de)
	sameAsTheOperation(t, desk, s, f, "#line-1-item_location option", "/v1/lookups/storage_location?page_size=500&"+de)
	sameAsTheOperation(t, desk, s, f, "#line-1-item_unit option", "/v1/lookups/unit_of_measure?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#movement-reason option", "/v1/lookups/movement_reason?page_size=500")
	audit(t, desk, src, "en", "ltr", 1280)
	start := number[:len(number)-1]
	pick(t, desk, "line-1-item_material", "line-1-item_material-list", start, number,
		wordsOf(t, s, f, "/v1/lookups/material?page_size=20&q="+start, number))
	take(t, desk, "line-1-item_plant", "P100")
	take(t, desk, "line-1-item_location", "P100/P100S")
	take(t, desk, "line-1-item_unit", "EA")
	take(t, desk, "movement-reason", "FOUND")
	typedIn(t, desk, "line-1-item_quantity", "7")
	picksOnly(t, desk, "line-1-item_material", "line-1-item_plant", "line-1-item_location", "line-1-item_unit", "movement-reason")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector("#movement-post").scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#movement-post"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=posted", "The movement is posted.")
	var held string
	for _, d := range apiItems(t, s, f.Tenant.Human, "/v1/material-documents?page_size=100") {
		if fmt.Sprint(d["reason_code"]) == "FOUND" || strings.Contains(fmt.Sprint(d["lines"]), "reason_code:FOUND") {
			held = fmt.Sprintf("%v %v", d["movement_type"], d["lines"])
		}
	}
	for _, want := range []string{"561", "material_number:" + number, "plant_code:P100", "storage_location_code:P100S", "value:7"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestMaterialPickListsInTheBrowser: the clerk requests a material of
// company 2000: its base unit, a weight's unit and an alternative unit
// taken from the drop-downs of the units, which hold what the API's
// lookup answers; the material is saved as its change. The form passes
// axe with its lists.
func TestMaterialPickListsInTheBrowser(t *testing.T) {
	f, _ := pickStock(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newMaterial+"?legal_entity_id="+f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#materialform-description"))); err != nil {
		t.Fatal(err)
	}
	sameAsTheOperation(t, desk, s, f, "#materialform-base-unit option", "/v1/lookups/unit_of_measure?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#line-1-unit_code option", "/v1/lookups/unit_of_measure?page_size=500")
	audit(t, desk, src, "en", "ltr", 1280)
	typedIn(t, desk, "materialform-description", "Hex nut M6")
	typedIn(t, desk, "materialform-group", "NUTS")
	take(t, desk, "materialform-base-unit", "EA")
	typedIn(t, desk, "materialform-base_gross_weight", "0.01")
	take(t, desk, "materialform-base_weight_unit", "KG")
	take(t, desk, "line-1-unit_code", "BOX")
	typedIn(t, desk, "line-1-unit_numerator", "50")
	typedIn(t, desk, "line-1-unit_denominator", "1")
	picksOnly(t, desk, "materialform-base-unit", "materialform-base_weight_unit", "line-1-unit_code")
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#materialform-plant-0-0")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#materialform-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#materialform-save"))); err != nil {
		t.Fatal(err)
	}
	leftForm(t, desk, newMaterial)
	waitForText(t, desk, "done=saved", "The material was saved as this change")
	var held string
	for _, c := range apiItems(t, s, f.Tenant.Human, "/v1/material-changes?page_size=100") {
		held += fmt.Sprint(c) + " "
	}
	for _, want := range []string{"Hex nut M6", "base_unit:EA", "BOX"} {
		if !strings.Contains(held, want) {
			t.Errorf("the API holds %q, want %q in it", held, want)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
