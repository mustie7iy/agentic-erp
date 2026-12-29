package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The Stock and supply screens' pick lists (lookup roll-out, wave 2,
// lane lst; ADR-0087): each screen drawn for a person who reads the
// lists, which the guard counts (TestFixedFieldsArePickLists), and what
// each field then is.

// stockLists are the lists the samples draw.
func stockLists() (materials, units, reasons, groups, classes Lookup) {
	return listedOf(LookupMaterial), listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "BOX", Name: "Box"}),
		listedOf(LookupMovementReason, ds.Entry{Code: "0010", Name: "Damaged"}),
		listedOf(LookupMaterialGroup, ds.Entry{Code: "BOLTS", Name: "Bolts"}), listedOf(LookupValuationClass, ds.Entry{Code: "3000", Name: "Raw"})
}

// movementFormPicked is the movement's form of a person who picks: a
// transfer between plants (every header field asked) or a consumption.
func movementFormPicked(kind string) MovementForm {
	materials, units, reasons, _, _ := stockLists()
	f := movementFormFor(kind, true)
	f.Lists = MovementLists{}
	f.Companies = []Option{{Value: "c1", Text: "2000 Acme", Selected: true}}
	f.Errors[FieldCompany] = i18n.ScrCompanyNeeded
	f.Picks = MovementPicks{On: true, Materials: materials, Units: units, Reasons: reasons, Centers: listedOf(LookupCostCenter),
		Plants:    listedOf(LookupPlant, ds.Entry{Code: "P100", Name: "Toronto"}),
		Locations: listedOf(LookupStorageLocation, ds.Entry{Code: "P100/FG01", Name: "Finished goods"})}
	return f
}

// stockPickComponents are the lane's screens with their pick lists.
func stockPickComponents() map[string]templ.Component {
	materials, units, reasons, groups, classes := stockLists()
	stock, batches, serials := stockList(true), batchList(true), serialList(true)
	stock.Filters.Materials, batches.Filters.Materials, serials.Filters.Materials = materials, materials, materials
	movements := movementListOf(true)
	movements.Filters.Materials, movements.Filters.Reasons = materials, reasons
	reversed := movementPageOf(true)
	reversed.Reverse.Reasons = reasons
	counts := invCountListOf(true)
	counts.Filters.Materials, counts.Filters.Reasons = materials, reasons
	count := invCountPageOf(true)
	count.Enter.Reasons = reasons
	list := materialList(true)
	list.Filters.Materials, list.Filters.Groups = materials, groups
	unlisted := materialList(true)
	unlisted.Filters.Materials, unlisted.Filters.NumberError = materials, i18n.DSPickNotListed
	form := materialFormNew(true)
	form.Picks = MaterialFormPicks{Units: units, Groups: groups}
	values := valuationList(true)
	values.Materials = materials
	valued := valuationFormOf(true)
	valued.Materials, valued.Classes = materials, classes
	nowhere := valuationFormOf(false)
	nowhere.Plant, nowhere.Materials = "", materials
	valuation := valuationPage(true)
	valuation.ClassForm.Classes = classes
	plans := MrpPlanList{Material: "MA000009", MaterialList: materials}
	plan, change := mrpFormSample(false), mrpFormSample(true)
	plan.MaterialList, plan.AccountList, plan.Company = materials, listedOf(LookupAccount), "c1"
	change.AccountList, change.Company = listedOf(LookupAccount), "c1"
	short := outboundAction(OutboundCloseShort, true)
	short.Reasons = listedOf(LookupShortfallReason, ds.Entry{Code: "DMG", Name: "Damaged"})
	return map[string]templ.Component{
		"stock picks":             stockListPage(stock),
		"batches picks":           batchStockPage(batches),
		"serials picks":           serialListPage(serials),
		"movements picks":         movementsPage(movements),
		"movement reverse picks":  movementDocument(reversed),
		"movement form picks":     movementFormPage(movementFormPicked("301")),
		"movement issue picks":    movementFormPage(movementFormPicked("201")),
		"counts picks":            invCountsPage(counts),
		"count entry picks":       invCountDocument(count),
		"materials picks":         materialsPage(list),
		"materials unlisted":      materialsPage(unlisted),
		"material form picks":     materialFormPage(form),
		"valuations picks":        valuationsPage(values),
		"valuation form picks":    valuationFormPage(valued),
		"valuation plant picks":   valuationFormPage(nowhere),
		"valuation class picks":   valuationDocumentPage(valuation),
		"plans picks":             MrpPlans(signedIn(), plans),
		"plan form picks":         MrpPlanFormPage(signedIn(), plan),
		"plan change picks":       MrpPlanFormPage(signedIn(), change),
		"mass change form picks":  NewMassChange(shell(), MassChangeForm{CSRF: "c", Key: "k", Groups: listedOf(LookupMaterialGroup, ds.Entry{Code: "BOLTS", Name: "Bolts"}), Statuses: listedOf(LookupPlantStatus, ds.Entry{Code: "NP", Name: "Not for purchase"})}),
		"outbound short picks":    outboundCloseShortForm(*short),
		"movement form no lists":  movementFormPage(movementFormFor("301", false)),
		"movement form unread":    movementFormPage(movementFormUnread()),
		"material form unread":    materialFormPage(materialFormUnread()),
		"valuation form unread":   valuationFormPage(valuationFormUnread()),
		"plan form unread":        MrpPlanFormPage(signedIn(), mrpFormUnread()),
		"materials filter unread": materialsPage(materialListUnread()),
	}
}

// movementFormUnread is the movement's form of a person who may not
// read the lists: every code typed, each saying so.
func movementFormUnread() MovementForm {
	f, typed := movementFormFor("301", false), unreadOf(LookupPlant)
	f.Picks = MovementPicks{Materials: typed, Plants: typed, Locations: typed, Centers: typed, Units: typed, Reasons: typed}
	return f
}

// materialFormUnread is the material's form of that person.
func materialFormUnread() MaterialForm {
	f := materialFormNew(false)
	f.Picks = MaterialFormPicks{Units: unreadOf(LookupUnit), Groups: unreadOf(LookupMaterialGroup)}
	return f
}

// valuationFormUnread is the valuation's form of that person.
func valuationFormUnread() ValuationForm {
	f := valuationFormOf(true)
	f.Materials, f.Classes = unreadOf(LookupMaterial), unreadOf(LookupValuationClass)
	return f
}

// mrpFormUnread is the plan's form of that person.
func mrpFormUnread() MrpPlanForm {
	f := mrpFormSample(false)
	f.MaterialList, f.AccountList = unreadOf(LookupMaterial), unreadOf(LookupAccount)
	return f
}

// materialListUnread is the materials' list of that person: the bar's
// fields as they were, without the hint.
func materialListUnread() MaterialList {
	l := materialList(true)
	l.Filters.Materials, l.Filters.Groups = unreadOf(LookupMaterial), unreadOf(LookupMaterialGroup)
	return l
}

// TestStockPicks: each field of a known list on the lane's screens is
// its pick list for a person who reads it: the materials and the
// accounts and cost centers of a company searched, the short lists
// drop-downs that keep what the field held; a filter offers every entry
// first; the movement's form names its company, which its plants,
// storage locations and cost centers are read for.
func TestStockPicks(t *testing.T) {
	all := stockPickComponents()
	for name, c := range map[string]struct {
		page, id, mode string
		wants          []string
	}{
		"stock material":          {"stock picks", "stock-material", ds.PickSearch, []string{`hx-get="/lookups/material"`}},
		"batches material":        {"batches picks", "batches-material", ds.PickSearch, nil},
		"serials material":        {"serials picks", "serials-material", ds.PickSearch, nil},
		"movements material":      {"movements picks", "movement-material", ds.PickSearch, nil},
		"movements reason":        {"movements picks", "movement-reason", ds.PickList, nil},
		"reversal reason":         {"movement reverse picks", "movement-reverse-reason", ds.PickList, nil},
		"movement center":         {"movement issue picks", "movement-center", ds.PickSearch, []string{`hx-get="/lookups/cost-center"`, `hx-include="#movement-company"`}},
		"movement to plant":       {"movement form picks", "movement-to-plant", ds.PickList, []string{`hx-include="#movement-company"`}},
		"movement to location":    {"movement form picks", "movement-to-location", ds.PickList, []string{`hx-get="/lookups/storage-location"`}},
		"movement reason":         {"movement form picks", "movement-reason", ds.PickList, nil},
		"movement line material":  {"movement form picks", "line-1-item_material", ds.PickSearch, []string{`hx-get="/lookups/material"`}},
		"movement line plant":     {"movement form picks", "line-1-item_plant", ds.PickList, []string{`hx-include="#movement-company"`}},
		"movement line location":  {"movement form picks", "line-1-item_location", ds.PickList, nil},
		"movement line unit":      {"movement form picks", "line-1-item_unit", ds.PickList, nil},
		"movement typed material": {"movement form unread", "line-1-item_material", ds.PickTyped, []string{`list="movement-materials"`}},
		"counts material":         {"counts picks", "invcount-material", ds.PickSearch, nil},
		"counts reason":           {"counts picks", "invcount-reason", ds.PickList, nil},
		"count entry reason":      {"count entry picks", "invcount-reason-2", ds.PickList, nil},
		"materials number":        {"materials picks", "materials-number", ds.PickSearch, nil},
		"materials group":         {"materials picks", "materials-group", ds.PickList, nil},
		"material base unit":      {"material form picks", "materialform-base-unit", ds.PickList, nil},
		"material group":          {"material form picks", "materialform-group", ds.PickList, nil},
		"material unit line":      {"material form picks", lineID(1, FieldMaterialFormUnitCode), ds.PickList, nil},
		"material typed unit":     {"material form unread", "materialform-base-unit", ds.PickTyped, nil},
		"valuations material":     {"valuations picks", "valuations-material", ds.PickSearch, nil},
		"valuation material":      {"valuation form picks", "valuation-material", ds.PickSearch, nil},
		"valuation class":         {"valuation form picks", "valuation-class", ds.PickList, nil},
		"valuation plant":         {"valuation plant picks", "valuation-plant-material", ds.PickSearch, nil},
		"valuation class change":  {"valuation class picks", "valuation-class-value", ds.PickList, nil},
		"plans material":          {"plans picks", "mrp-plans-material", ds.PickSearch, nil},
		"plan material":           {"plan form picks", "mrp-plan-" + FieldMaterial, ds.PickSearch, nil},
		"plan account":            {"plan form picks", "mrp-plan-" + FieldMrpAccount, ds.PickSearch, []string{`hx-get="/lookups/account"`, "legal_entity_id"}},
		"plan change account":     {"plan change picks", "mrp-plan-" + FieldMrpAccount, ds.PickSearch, nil},
		"plan typed account":      {"plan form unread", "mrp-plan-" + FieldMrpAccount, ds.PickTyped, nil},
		"mass change group":       {"mass change form picks", "mass-group", ds.PickList, nil},
		"mass change status":      {"mass change form picks", "mass-status", ds.PickList, nil},
		"shortfall reason":        {"outbound short picks", "outbound-close-short-code", ds.PickList, nil},
	} {
		t.Run(name, func(t *testing.T) {
			control := field(t, drawn(t, all[c.page]), c.id)
			if want := ds.PickAttr + `="` + c.mode + `"`; !strings.Contains(control, want) {
				t.Errorf("got %s, want %s", control, want)
			}
			for _, want := range c.wants {
				if !strings.Contains(control, want) {
					t.Errorf("got %s, want %s in it", control, want)
				}
			}
		})
	}
}

// TestStockPicksShown: what the pick lists show around their fields: a
// filter's drop-down offers every entry first and keeps the reason held;
// the movement's form asks its company first and draws no suggestions;
// the plan's form carries its company for the account's search; a number
// that is no entry of the materials is said and no row drawn; a bar of a
// person who may not read the lists says nothing of it, a form does.
func TestStockPicksShown(t *testing.T) {
	all := stockPickComponents()
	for name, c := range map[string]struct {
		page          string
		wants, wantNo []string
	}{
		"movements": {"movements picks", []string{`<option value="">All</option>`, `<option selected value="0010">0010 Damaged</option>`}, nil},
		"movement form": {"movement form picks", []string{`id="movement-company"`, `name="legal_entity_id"`, "Choose the company.", "P100/FG01 Finished goods"},
			[]string{`id="movement-materials"`, `id="movement-plants"`}},
		"plan form":        {"plan form picks", []string{`<input name="legal_entity_id" type="hidden" value="c1">`}, nil},
		"materials":        {"materials unlisted", []string{"Choose an entry from the list."}, []string{`href="/materials/1"`}},
		"materials unread": {"materials filter unread", []string{`id="materials-number"`}, []string{ds.PickAttr}},
		"movement unread":  {"movement form unread", []string{`id="movement-materials"`, ds.PickAttr + `="` + ds.PickTyped + `"`}, []string{`id="movement-company"`}},
		"valuation unread": {"valuation form unread", []string{ds.PickAttr + `="` + ds.PickTyped + `"`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			page := drawn(t, all[c.page])
			for _, want := range c.wants {
				if !strings.Contains(page, want) {
					t.Errorf("no %s in the page", want)
				}
			}
			for _, not := range c.wantNo {
				if strings.Contains(page, not) {
					t.Errorf("%s in the page, want none", not)
				}
			}
		})
	}
}
