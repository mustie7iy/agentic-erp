package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// materialComponents are the lane materials's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func materialComponents() map[string]templ.Component {
	r := refusal()
	full := materialPage(true)
	parts := map[string]templ.Component{
		"Materials":                Materials(signedIn(), materialList(true)),
		"materials plain":          materialsPage(materialList(false)),
		"materials invalid":        materialsPage(MaterialList{Invalid: true}),
		"materials refused":        materialsPage(MaterialList{Refusal: &r}),
		"MaterialDocument":         MaterialDocument(signedIn(), full),
		"material plain":           materialDocument(materialPage(false)),
		"material saved":           materialDocument(MaterialPage{Done: i18n.MaterialDoneSaved}),
		"material refused":         materialDocument(MaterialPage{Header: MaterialHeader{Tab: MaterialTabStock}, Refusal: &r}),
		"MaterialChanges":          MaterialChanges(signedIn(), changeList(true)),
		"material changes plain":   materialChangesPage(changeList(false)),
		"material changes invalid": materialChangesPage(MaterialChangeList{Invalid: true}),
		"material changes refused": materialChangesPage(MaterialChangeList{Refusal: &r}),
		"MaterialChangeDocument":   MaterialChangeDocument(signedIn(), changePage(true)),
		"material change plain":    materialChangeDocument(changePage(false)),
		"material change refused":  materialChangeDocument(MaterialChangePage{Change: changeRow("pending"), Refusal: &r}),
		"material change rejected": materialChangeDocument(MaterialChangePage{Change: changeRow("rejected"), Decided: &day, DecidedBy: Name{Text: "Avery"}}),
		"material change applied":  materialChangeDocument(MaterialChangePage{Change: changeRow("applied")}),
	}
	for _, tab := range []string{MaterialTabUnits, MaterialTabStock, MaterialTabValuation, MaterialTabPlanning, MaterialTabChanges} {
		mp := full
		mp.Header.Tab = tab
		parts["material "+tab] = materialDocument(mp)
	}
	return parts
}

// materialList is the materials' list: a page of materials with every
// filter, or none to show.
func materialList(full bool) MaterialList {
	l := MaterialList{Tabs: []StatusTab{{Label: i18n.MaterialStatusAll, Path: MaterialsPath, Current: true}}}
	if !full {
		return l
	}
	l.New, l.More = true, "/materials?page=p2"
	l.Filters = MaterialFilters{Status: "active", Number: "MA1", Group: "BOLTS", Gtin: "4006381333931", Plants: []Option{{Value: "p1", Text: "P100 Plant", Selected: true}},
		Types: []LabelOption{{Value: "trading_good", Label: Label{Key: i18n.MaterialTypeTrading}, Selected: true}}}
	l.Rows = []MaterialRow{{Path: "/materials/1", Number: "MA1", Description: "Bolt M8", Group: "BOLTS", Unit: "EA", Plants: "P100", Type: Label{Key: i18n.MaterialTypeTrading},
		Status: Label{Key: i18n.MaterialStatusActive}, Pending: true}, {Path: "/materials/2", Number: "MA2", Type: Label{Raw: "kit"}, Status: Label{Raw: "frozen"}}}
	return l
}

// materialPage is a material: with every part filled, or plain.
func materialPage(full bool) MaterialPage {
	mp := MaterialPage{Header: MaterialHeader{ID: "1", Number: "MA1", Description: "Bolt M8", Unit: "EA", Type: Label{Key: i18n.MaterialTypeTrading},
		Status: Label{Key: i18n.MaterialStatusPending}}, Units: []MaterialUnitRow{{Unit: "EA", Base: true}}}
	if !full {
		return mp
	}
	days := int32(5)
	mp.Header = MaterialHeader{ID: "1", Number: "MA1", Description: "Bolt M8", Group: "BOLTS", Unit: "EA", UnitName: "Each", Company: "2000",
		Type: Label{Key: i18n.MaterialTypeTrading}, Status: Label{Key: i18n.MaterialStatusActive}, Batch: true, Pending: "MC00000002",
		PendingPath: "/material-changes/2", Edit: "/materials/1/edit", Stock: true, Valuation: true, Planning: true}
	mp.Plants = []MaterialPlantRow{{Plant: "P100 Plant", Company: "2000", Locations: "P100S Store", Status: "Z1 Phase-out", StatusFrom: &day,
		Blocks: []Label{{Key: i18n.MaterialBlocksSales}}, DeliveryDays: &days, Inspection: true, Stock: "/stock?material=MA1", Movements: "/stock-movements?material=MA1",
		Value: "/valuations/new?material=MA1"}, {Plant: "P200 Plant"}, {Plant: "P300 Plant", Status: "Z2"}}
	mp.Texts = []MaterialText{{Language: "en", Text: "Bolt M8"}, {Language: "ar", Text: "مسمار"}}
	mp.Units = []MaterialUnitRow{{Unit: "EA", Name: "Each", Base: true, Measures: MaterialMeasures{Gtin: "4006381333931", Gross: "0.12", Net: "0.11", WeightUnit: "KG"}},
		{Unit: "BOX", Name: "Box", Numerator: 20, Denominator: 1, Measures: MaterialMeasures{Volume: "0.012", VolumeUnit: "M3", Length: "0.3", Height: "0.2",
			DimensionUnit: "M"}}}
	q := MaterialQuantity{Value: "10", Unit: "EA"}
	mp.Stock = []MaterialStockRow{{Plant: "P100 Plant", Location: "P100S Store", Company: "2000", Unrestricted: q, Inspection: q,
		Movements: "/stock-movements?material=MA1"}, {Plant: "P200 Plant", Location: "S", Unrestricted: q}}
	mp.Valuations = []MaterialValuationRow{{Path: "/valuations/1", Plant: "P100 Plant", Company: "2000", Class: "3000", Control: Label{Key: i18n.MaterialControlMoving},
		Price: Money{"1.50", "EUR"}, PriceUnit: 1, Quantity: q, Value: Money{"15.00", "EUR"}}}
	mp.Plans = []MaterialPlanRow{{Path: "/planning/plans/1", Plant: "P100 Plant", Company: "2000", MrpType: "reorder_point", LotSize: "lot_for_lot", Reorder: q}}
	mp.Changes = []MaterialChangeRow{changeRow("pending"), changeRow("applied")}
	mp.More = "/materials/1?tab=stock&page=p2"
	return mp
}

// changeRow is a change in the status given: a waiting one whose new
// material is still to be confirmed no duplicate.
func changeRow(status string) MaterialChangeRow {
	c := MaterialChangeRow{Path: "/material-changes/2", Number: "MC00000002", Reason: "New supplier part", Material: PartyName{Number: "MA1", Name: "Bolt M8"},
		MaterialPath: "/materials/1", Kind: Label{Key: i18n.MaterialKindCreate, Raw: "create"}, By: Name{Text: "Avery"}, Created: day}
	switch status {
	case "pending":
		c.Status, c.Unconfirmed = Label{Key: i18n.MaterialChangePending}, true
	case "applied":
		c.Status, c.Applied, c.Kind = Label{Key: i18n.MaterialChangeAppliedStatus}, &day, Label{Raw: "merge"}
	default:
		c.Status = Label{Key: i18n.MaterialChangeRejected}
	}
	return c
}

// changeList is the changes' list: a page with a kind chosen, or none.
func changeList(full bool) MaterialChangeList {
	l := MaterialChangeList{Tabs: []StatusTab{{Label: i18n.MaterialChangePending, Path: MaterialChangesPath, Current: true}},
		Kinds: []LabelOption{{Value: "create", Label: Label{Key: i18n.MaterialKindCreate}}}}
	if !full {
		return l
	}
	l.Kinds[0].Selected, l.More = true, "/material-changes?page=p2"
	l.Rows = []MaterialChangeRow{changeRow("pending"), changeRow("applied"), changeRow("rejected")}
	return l
}

// changePage is a change's page: a creation waiting to be confirmed no
// duplicate, with everything it asks for, or an update of no field of
// the material's own.
func changePage(full bool) MaterialChangePage {
	if !full {
		c := changeRow("pending")
		c.Kind, c.Reason, c.Unconfirmed = Label{Key: i18n.MaterialKindUpdate}, "", false
		return MaterialChangePage{Change: c}
	}
	yes, no, days := true, false, int32(3)
	return MaterialChangePage{Change: changeRow("pending"), Required: true, Confirmed: &day, ConfirmedBy: Name{Text: "Avery"}, Request: "/approvals/9",
		Done: i18n.MaterialDoneConfirmed, Confirm: &MaterialConfirm{Action: "/material-changes/2/confirm-not-duplicate", CSRF: "c", ETag: `"2"`, Key: "k"},
		Requested: MaterialRequested{Description: "Bolt M8", Language: "en", Unit: "EA", Group: "BOLTS", Type: Label{Key: i18n.MaterialTypeTrading},
			Status: Label{Key: i18n.MaterialStatusActive}, Batch: &yes, Serial: &no, Texts: []MaterialText{{Language: "ar", Text: "مسمار"}},
			Plants: []MaterialPlantRow{{Plant: "P100", Company: "2000", Status: "Z1", DeliveryDays: &days}},
			Units:  []MaterialUnitRow{{Unit: "EA", Base: true, Measures: MaterialMeasures{Gtin: "4006381333931"}}, {Unit: "BOX", Numerator: 20, Denominator: 1}}},
		Duplicates: []MaterialDuplicate{{Path: "/materials/3", Number: "MA3", Description: "Bolt M8 zinc", Matched: "Bolt M8 zinc",
			Reason: Label{Key: i18n.MaterialDuplicateSimilar}, Score: 72}}}
}

// TestMaterialConfirmForm: the confirmation posts the token, the change's
// ETag and its own key to the change's address, with nothing else.
func TestMaterialConfirmForm(t *testing.T) {
	form := find(parse(t, locale(t), confirmForm(MaterialConfirm{Action: "/material-changes/2/confirm-not-duplicate", CSRF: "c", ETag: `"2"`, Key: "k"})), "form")
	if got, _ := attr(form, "action"); got != "/material-changes/2/confirm-not-duplicate" {
		t.Errorf("action: got %q, want the change's confirmation", got)
	}
	names, values := formFields(form)
	if got := strings.Join(names, " "); got != "csrf_token if_match idempotency_key" {
		t.Errorf("fields: got %q, want the token, the ETag and the key", got)
	}
	if values[FieldIfMatch] != `"2"` || values[FieldIdempotency] != "k" || values[CSRFField] != "c" {
		t.Errorf("hidden fields: got %v, want the change's ETag, the key and the token", values)
	}
}

// TestMaterialPaths: a part of a material's page and the confirmation of
// a change are where the routes take them.
func TestMaterialPaths(t *testing.T) {
	for got, want := range map[string]string{
		MaterialTabPath("1", MaterialTabStock): "/materials/1?tab=stock",
		MaterialTabPath("1", ""):               "/materials/1",
		MaterialChangeConfirmPath("2"):         "/material-changes/2/confirm-not-duplicate",
		MaterialEditPath("1"):                  "/materials/1/edit",
		MaterialPartPath("1", url.Values{FieldMaterialTab: {MaterialTabStock}, FieldPage: {"p2"}}): "/materials/1?page=p2&tab=stock",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
