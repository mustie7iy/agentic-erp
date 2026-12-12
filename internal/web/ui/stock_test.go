package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// stockComponents are the lane stock's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func stockComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"StockOverview":    StockOverview(signedIn(), stockList(true)),
		"stock plain":      stockListPage(stockList(false)),
		"stock invalid":    stockListPage(StockList{Invalid: true}),
		"stock refused":    stockListPage(StockList{Refusal: &r}),
		"stock as of":      stockListPage(StockList{Filters: StockFilters{AsOf: "2026-13-01", AsOfError: i18n.FilterDateInvalid}}),
		"stock material":   stockListPage(StockList{Filters: StockFilters{StockWhere: StockWhere{Material: "X", MaterialError: i18n.StockMaterialUnknown}}}),
		"BatchStock":       BatchStock(signedIn(), batchList(true)),
		"batches plain":    batchStockPage(batchList(false)),
		"batches invalid":  batchStockPage(BatchStockList{Invalid: true}),
		"batches refused":  batchStockPage(BatchStockList{Refusal: &r}),
		"batches batch":    batchStockPage(BatchStockList{Filters: BatchStockFilters{Batch: "L1", BatchError: i18n.StockBatchSeveral}}),
		"Batch":            Batch(signedIn(), batchPage(true)),
		"batch plain":      Batch(signedIn(), batchPage(false)),
		"batch refused":    Batch(signedIn(), BatchPage{Number: "L1", Refusal: &r}),
		"SerialNumbers":    SerialNumbers(signedIn(), serialList(true)),
		"serials plain":    serialListPage(serialList(false)),
		"serials invalid":  serialListPage(SerialList{Invalid: true}),
		"serials refused":  serialListPage(SerialList{Refusal: &r}),
		"serials number":   serialListPage(SerialList{Filters: SerialFilters{Serial: "X", SerialError: i18n.StockSerialTooLong}}),
		"SerialNumber":     SerialNumber(signedIn(), serialPage(true)),
		"serial plain":     SerialNumber(signedIn(), serialPage(false)),
		"serial direction": serialDirection(Label{Raw: "moved"}),
	}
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

// stockPlant and stockStore are a plant and its storage location.
var (
	stockPlant = StockPlace{Code: "P100", Name: "Main plant"}
	stockStore = StockPlace{Code: "P100S", Name: "Main store"}
)

// stockList is the overview: every filter and two rows with a next page,
// or one row with no material's page and no filter offered.
func stockList(full bool) StockList {
	row := StockRow{Material: "MA1", Description: "Bracket", Plant: stockPlant, Location: stockStore, Company: "2000",
		Stock: StockQuantities{Unrestricted: "10", Quality: "0", Blocked: "1.5", Unit: "EA"}, Movements: "/stock-movements?material=MA1"}
	if !full {
		return StockList{Rows: []StockRow{row}}
	}
	linked := row
	linked.Path = "/materials/1"
	return StockList{Filters: StockFilters{StockWhere: StockWhere{Plants: []Option{{Value: "p1", Text: "P100 Main plant", Selected: true}},
		Locations: []Option{{Value: "l1", Text: "P100S Main store"}}, Material: "MA1"},
		Types: []LabelOption{{Value: "blocked", Label: Label{Key: i18n.GRStockBlocked}, Selected: true}}, AsOf: "2026-11-30"},
		Rows: []StockRow{linked, row}, More: "/stock?page=t"}
}

// batchList is the stock of batches: in transit with every filter and a
// batch that expires, or one held that does not.
func batchList(full bool) BatchStockList {
	row := BatchStockRow{Batch: "L1", Path: "/stock/batches/b1", Material: "MA1", Description: "Sealant", Made: day, Plant: stockPlant, Location: stockStore,
		Company: "2000", Stock: StockQuantities{Unrestricted: "4", Quality: "0", Blocked: "0", Unit: "EA"}}
	if !full {
		return BatchStockList{Rows: []BatchStockRow{row}}
	}
	row.Owner, row.Expires = "/materials/1", &day
	return BatchStockList{Filters: BatchStockFilters{StockWhere: StockWhere{Plants: []Option{{Value: "p1", Text: "P100 Main plant"}}}, Batch: "L1", Transit: true},
		Rows: []BatchStockRow{row}, More: "/stock/batches?page=t"}
}

// batchPage is a batch: at a location, with more than a page of them, or
// in stock nowhere.
func batchPage(full bool) BatchPage {
	b := BatchPage{Number: "L1", Material: "MA1", Description: "Sealant", Made: day, Created: day, CreatedBy: Name{Text: "Wade"}}
	if full {
		b.MaterialPath, b.Expires, b.More = "/materials/1", &day, true
		b.Rows = []BatchStockRow{{Plant: stockPlant, Location: stockStore, Company: "2000", Stock: StockQuantities{Unrestricted: "4", Quality: "1", Blocked: "0",
			Unit: "EA"}}}
	}
	return b
}

// serialList is the serial numbers: one in stock, one in transit and one
// in none, or one with no material's page.
func serialList(full bool) SerialList {
	row := SerialRow{Number: "SN1", Path: "/stock/serial-numbers/s1", Material: "MA2", Description: "Gauge", Where: StockInStock, Plant: stockPlant,
		Location: stockStore, Company: "2000", Moved: day}
	if !full {
		return SerialList{Rows: []SerialRow{row}}
	}
	row.Owner = "/materials/2"
	transit, gone := row, row
	transit.Where, transit.Plant, transit.Location = StockInTransit, StockPlace{}, StockPlace{}
	gone.Where = StockInNone
	return SerialList{Filters: SerialFilters{Serial: "SN1", Where: StockInStock}, Rows: []SerialRow{row, transit, gone}, More: "/stock/serial-numbers?page=t"}
}

// serialPage is a serial number: received and issued in transit, or
// with no movement in the person's companies.
func serialPage(full bool) SerialPage {
	sp := SerialPage{SerialRow: SerialRow{Number: "SN1", Material: "MA2", Description: "Gauge", Where: StockInNone, Company: "2000", Moved: day}, Created: day}
	if full {
		sp.Where, sp.Plant, sp.Location, sp.Owner = StockInStock, stockPlant, stockStore, "/materials/2"
		sp.History = []SerialMove{{Document: "4900000012", Path: "/stock-movements/d1", Type: "501", TypeName: "Receipt without purchase order", Year: 2026,
			Line: 1, Posted: day, Direction: Label{Key: i18n.StockSerialDirReceived}, Plant: "P100", Location: "P100S", By: "Wade"},
			{Document: "4900000013", Path: "/stock-movements/d2", Type: "351", TypeName: "Transport", Year: 2026, Line: 2, Posted: day,
				Direction: Label{Key: i18n.StockSerialDirIssued}, Transit: true, Plant: "P100", Location: "P100S", By: "Wade"}}
	}
	return sp
}

// TestStockViews: the overview's rows lead to the material and to its
// movements, with the quantities and their unit; the stock of batches
// says when a batch does not expire; a serial number's history leads to
// its material documents and says what each did; where a serial number
// is is said in words.
func TestStockViews(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"overview": {StockOverview(signedIn(), stockList(true)), []string{`href="/materials/1"`, `href="/stock-movements?material=MA1"`, "Its movements",
			"1.5", "EA", "Main plant", "P100S", `href="/stock?page=t"`, `aria-current="page"`, `value="2026-11-30"`}},
		"as of":      {stockListPage(StockList{Filters: StockFilters{AsOf: "x", AsOfError: i18n.FilterDateInvalid}}), []string{"Enter a date"}},
		"batches":    {BatchStock(signedIn(), batchList(false)), []string{"Does not expire", `href="/stock/batches/b1"`, "Held at the location"}},
		"in transit": {BatchStock(signedIn(), BatchStockList{Filters: BatchStockFilters{Transit: true}}), []string{"No batch in transit", `selected value="true"`}},
		"batch":      {Batch(signedIn(), batchPage(true)), []string{"Batch", "L1", "Wade", "The batch is at more locations", `href="/materials/1"`}},
		"serials":    {SerialNumbers(signedIn(), serialList(true)), []string{"In stock", "In transit", "In no stock", `href="/stock/serial-numbers/s1"`}},
		"serial":     {SerialNumber(signedIn(), serialPage(true)), []string{`href="/stock-movements/d1"`, "Received", "Issued", "4900000013", "501"}},
		"no moves":   {SerialNumber(signedIn(), serialPage(false)), []string{"No goods movement", "In no stock"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q", want)
				}
			}
		})
	}
}

// TestStockListPaths: a list's next page keeps its filters and leaves
// out those not set.
func TestStockListPaths(t *testing.T) {
	q := url.Values{FieldPlant: {"p1"}, FieldMaterial: {""}, FieldPage: {"n2"}}
	for name, tc := range map[string]struct{ got, want string }{
		"stock":          {StockListFor(q), "/stock?page=n2&plant_id=p1"},
		"batches":        {BatchStockFor(url.Values{FieldStockTransit: {"true"}}), "/stock/batches?in_transit=true"},
		"serial numbers": {SerialNumbersFor(url.Values{}), "/stock/serial-numbers"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
