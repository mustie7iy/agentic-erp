package e2e

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// massChanges is the stack of a configured tenant whose approver keeps
// materials (V342): plant P100 of company 2000 with the plant status NP
// configured, two stocked materials there, and a mass change requested
// that sets their group.
type massChanges struct {
	stack
	plant, bolt, nut string
}

func newMassChanges(t *testing.T) massChanges {
	t.Helper()
	permissions := append([]string{"tenancy.org.read"}, fixture.InventoryPermissions...)
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse}}
	}, permissions...)
	plant, location := f.Plant(t, f.DE, "P100")
	m := massChanges{plant: plant.String()}
	_, m.bolt = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	var nut string
	nut, m.nut = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Nut M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
		Price: "0.50", Currency: "EUR", Quantity: "10"})
	f.Must(201, "POST", "/v1/material-mass-changes", fmt.Sprintf(`{"material_ids": [%q], "material_group": "FASTEN", "reason": "Regrouped"}`, nut), "")
	m.stack = stackFor(t, f.Tenant, f.Approver)
	return m
}

// checkMassChanges checks the list and the form, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkMassChanges(t *testing.T, m massChanges, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, m.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/material-mass-changes", "/material-mass-changes/new"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, m.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestMassChangesInTheBrowser: the mass changes' pages in English and
// French.
func TestMassChangesInTheBrowser(t *testing.T) {
	checkMassChanges(t, newMassChanges(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMassChangesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestMassChangesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMassChanges(t, newMassChanges(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRoundTripsOfMassChanges: the bolt discontinued at P100 by a mass
// change, refused first for a number that names no material.
func TestRoundTripsOfMassChanges(t *testing.T) {
	endToEnd(t)
	m := newMassChanges(t)
	v := visiting(t, m.stack)
	read := func(t *testing.T) string {
		t.Helper()
		for _, c := range apiItems(t, m.stack, m.ten.Human, "/v1/material-mass-changes") {
			if ps, ok := c["plant_status"].(map[string]any); ok {
				return fmt.Sprintf("%v %v %v", c["materials_changed"], ps["plant_code"], ps["status"])
			}
		}
		return "none"
	}
	roundTrip(t, v, trip{route: "POST /material-mass-changes/new", page: "/material-mass-changes/new", form: "mass-change-form",
		wrong: map[string]string{"materials": m.bolt + " NO-SUCH", "plant_id": m.plant, "plant_status": "NP", "reason": "Discontinued at P100"},
		field: "materials", right: map[string]string{"materials": m.bolt}, read: read, want: "1 P100 NP",
		done: "The mass change was requested", shown: []string{"P100: NP"}, list: "/material-mass-changes"})
}
