package ui

import (
	"testing"

	"github.com/a-h/templ"
)

// stockComponents are the lane stock's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func stockComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}

// TestStockPaths: the addresses the Stock and supply lanes link to each
// other and the sales order by (an outbound delivery and the form that
// delivers an order, the stock of a material, a batch, a serial number, a
// material and its form, a material change, a material document and the
// form of a movement, a count document, a valuation and its form, a
// material plan, a planning run, an S&OP plan) are the ones their routes
// are registered at.
func TestStockPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"outbound deliveries":  {OutboundDeliveriesPath, "/outbound-deliveries"},
		"outbound delivery":    {OutboundDeliveryPath("d1"), "/outbound-deliveries/d1"},
		"deliver an order":     {NewOutboundDeliveryFor("o 1"), "/outbound-deliveries/new?order=o+1"},
		"partial goods issue":  {OutboundDeliveryPath("d1") + "/" + OutboundPartial, "/outbound-deliveries/d1/partial"},
		"stock":                {StockPath, "/stock"},
		"stock of a material":  {StockFor("M 1", "p1"), "/stock?material=M+1&plant_id=p1"},
		"stock of a plant":     {StockFor("", "p1"), "/stock?plant_id=p1"},
		"every stock":          {StockFor("", ""), "/stock"},
		"batch stock":          {BatchStockPath, "/stock/batches"},
		"batch":                {BatchPath("b1"), "/stock/batches/b1"},
		"serial numbers":       {SerialNumbersPath, "/stock/serial-numbers"},
		"serial number":        {SerialNumberPath("s1"), "/stock/serial-numbers/s1"},
		"materials":            {MaterialsPath, "/materials"},
		"material":             {MaterialPath("m1"), "/materials/m1"},
		"new material":         {NewMaterialPath, "/materials/new"},
		"material's form":      {MaterialEditPath("m1"), "/materials/m1/edit"},
		"material changes":     {MaterialChangesPath, "/materials/changes"},
		"material change":      {MaterialChangePath("c1"), "/materials/changes/c1"},
		"movements":            {MovementsPath, "/stock-movements"},
		"movement":             {MovementPath("d1"), "/stock-movements/d1"},
		"new movement":         {NewMovementFor("561"), "/stock-movements/new?type=561"},
		"movements of":         {MovementsFor("M1", "p1"), "/stock-movements?material=M1&plant_id=p1"},
		"counts":               {CountsPath, "/counts"},
		"counts due":           {CountsDuePath, "/counts/due"},
		"new count":            {NewCountPath, "/counts/new"},
		"count":                {CountPath("c1"), "/counts/c1"},
		"valuations":           {ValuationsPath, "/valuations"},
		"valuation":            {ValuationPath("v1"), "/valuations/v1"},
		"new valuation":        {NewValuationFor("M1", "p1"), "/valuations/new?material=M1&plant_id=p1"},
		"material plans":       {MaterialPlansPath, "/planning/plans"},
		"material plan":        {MaterialPlanPath("p1"), "/planning/plans/p1"},
		"new material plan":    {NewMaterialPlanPath, "/planning/plans/new"},
		"material plan's form": {MaterialPlanEditPath("p1"), "/planning/plans/p1/edit"},
		"planning runs":        {PlanningRunsPath, "/planning/runs"},
		"new planning run":     {NewPlanningRunPath, "/planning/runs/new"},
		"planning run":         {PlanningRunPath("r1"), "/planning/runs/r1"},
		"S&OP plans":           {SopPlansPath, "/planning/sop"},
		"new S&OP plan":        {NewSopPlanPath, "/planning/sop/new"},
		"S&OP plan":            {SopPlanPath("s1"), "/planning/sop/s1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
