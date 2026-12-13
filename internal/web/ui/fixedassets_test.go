package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// fixedAssetComponents are the lane fixedassets's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func fixedAssetComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"FixedAssets":                  FixedAssets(signedIn(), fixedAssetListOf(true)),
		"fixed assets plain":           fixedAssetsPage(fixedAssetListOf(false)),
		"fixed assets invalid":         fixedAssetsPage(FixedAssetList{Invalid: true}),
		"fixed assets refused":         fixedAssetsPage(FixedAssetList{Refusal: &r}),
		"fixed asset status unknown":   fixedAssetStatus(Label{Raw: "sold"}, "sold"),
		"FixedAsset":                   FixedAsset(signedIn(), fixedAssetPageOf("")),
		"fixed asset plain":            fixedAssetDocument(FixedAssetPage{Number: "2", Status: Label{Key: i18n.FixedAssetStatusCancelled}, State: "cancelled"}),
		"fixed asset schedule":         fixedAssetDocument(fixedAssetPageOf(FixedAssetViewSchedule)),
		"fixed asset schedule refused": fixedAssetDocument(FixedAssetPage{Number: "1", View: FixedAssetViewSchedule, ScheduleError: &r}),
		"fixed asset schedule wrong": fixedAssetDocument(FixedAssetPage{Number: "1", View: FixedAssetViewSchedule, Year: "x",
			YearError: i18n.FixedAssetYearInvalid}),
		"fixed asset schedule empty": fixedAssetDocument(FixedAssetPage{Number: "1", View: FixedAssetViewSchedule,
			Schedule: &FixedAssetSchedule{Ledger: "0L", Method: Label{Raw: "units"}}}),
		"fixed asset movements":         fixedAssetDocument(fixedAssetPageOf(FixedAssetViewMovements)),
		"fixed asset movements refused": fixedAssetDocument(FixedAssetPage{Number: "1", View: FixedAssetViewMovements, MovementsError: &r}),
		"fixed asset movements wrong": fixedAssetDocument(FixedAssetPage{Number: "1", View: FixedAssetViewMovements, Year: "x",
			YearError: i18n.FixedAssetYearInvalid}),
		"NewFixedAsset":             NewFixedAsset(signedIn(), fixedAssetNewOf(true)),
		"new fixed asset fresh":     newFixedAssetPage(fixedAssetNewOf(false)),
		"new fixed asset barred":    newFixedAssetPage(FixedAssetNew{Barred: true}),
		"ChangeFixedAsset":          ChangeFixedAsset(signedIn(), fixedAssetChangeOf(true)),
		"change fixed asset fresh":  changeFixedAssetPage(fixedAssetChangeOf(false)),
		"change fixed asset barred": changeFixedAssetPage(FixedAssetChange{Asset: "/fixed-assets/a1", Barred: true}),
	}
}

// fixedAssetListOf is the list: two assets, one capitalised with its
// value and one of a status the workspace does not know, filtered by
// company, class and cost center, for a person who may create one, with
// a next page; or a page without filters to choose and no asset.
func fixedAssetListOf(full bool) FixedAssetList {
	if !full {
		return FixedAssetList{}
	}
	eur := Money{Amount: "6000.00", Currency: "EUR"}
	return FixedAssetList{Tabs: []StatusTab{{Label: i18n.FixedAssetStatusActive, Path: FixedAssetsPath, Current: true}}, New: NewFixedAssetPath,
		More: "/fixed-assets?page=t2", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		Classes: []Option{{Value: "MACHINES", Text: "MACHINES Machinery", Selected: true}}, Centers: []Option{{Value: "k1", Text: "1000"}},
		Filters: FixedAssetFilters{Company: "c1", Class: "MACHINES", Number: "1"},
		Rows: []FixedAssetRow{{Path: "/fixed-assets/a1", Number: "1", Description: "Press", Company: "Acme GmbH", Class: "Machinery", Center: "1000",
			Capitalised: day, Value: &eur, Status: Label{Key: i18n.FixedAssetStatusActive}, State: "active"},
			{Path: "/fixed-assets/a2", Number: "2", Description: "Lathe", Status: Label{Raw: "sold"}, State: "sold"}}}
}

// fixedAssetPageOf is an asset in the view: planned, with its change,
// its cancellation and every posting's form, a ledger's values and two
// ledgers' terms (one booked, held for sale and changed in estimate);
// its schedule; or its movements (a reversal, a reversed one, one whose
// entry has no number, a catch-up without an entry and a document of a
// kind the workspace does not know).
func fixedAssetPageOf(view string) FixedAssetPage {
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	usd := func(a string) Money { return Money{Amount: a, Currency: "USD"} }
	fp := FixedAssetPage{Number: "1", Description: "Press", Company: "2000", Class: "MACHINES Machinery", Status: Label{Key: i18n.FixedAssetStatusPlanned},
		State: "planned", Center: "1000", CenterPath: "/cost-centers/k1", Capitalised: day, Path: "/fixed-assets/a1", View: view,
		Views: []StatusTab{{Label: i18n.FixedAssetViewOverview, Path: "/fixed-assets/a1", Current: view == ""}},
		Edit:  "/fixed-assets/a1/edit", Cancel: &FixedAssetAction{Action: "/fixed-assets/a1/cancel", CSRF: "c", ETag: `"3"`, Key: "k"},
		Acquire: "/asset-acquisitions/new?asset=a1", Impair: "/asset-impairments/new?asset=a1", Retire: "/asset-retirements/new?asset=a1",
		Transfer: "/asset-transfers/new?asset=a1", Ledgers: []Option{{Value: "l1", Text: "0L Leading", Selected: true}}, Year: "2026",
		Done: i18n.FixedAssetDoneCreated}
	switch view {
	case FixedAssetViewSchedule:
		fp.Schedule = &FixedAssetSchedule{Ledger: "0L Leading", Method: Label{Key: i18n.FixedAssetStraightLine}, Life: 120, Residual: eur("0.00"),
			Start: day, Periods: []FixedAssetPeriod{{Period: 1, Start: day, End: day, Planned: eur("50.00"), Booked: eur("50.00"), Value: eur("5950.00")}},
			Planned: eur("50.00"), Booked: eur("50.00")}
	case FixedAssetViewMovements:
		fp.Kinds = []FixedAssetChoice{{Value: "acquisition", Label: Label{Key: i18n.FixedAssetKindAcquisition}, Selected: true}}
		fp.MovementsMore = "/fixed-assets/a1?view=movements&movements_page=m2"
		fp.Movements = []FixedAssetMovement{
			{Seq: 1, Ledger: "0L", Kind: Label{Key: i18n.FixedAssetKindAcquisition}, Value: day, Posted: day, Cost: eur("6000.00"), Accumulated: eur("0.00"),
				Number: "AA-1", Entry: "/journal/e1", Document: "/asset-acquisitions/d1", Reversed: true},
			{Seq: 2, Ledger: "0L", Kind: Label{Key: i18n.FixedAssetKindAcquisition}, Value: day, Posted: day, Cost: eur("-6000.00"),
				Accumulated: eur("0.00"), Entry: "/journal/e2", Reverses: true},
			{Seq: 3, Ledger: "0L", Kind: Label{Raw: "revaluation"}, Value: day, Posted: day, Cost: eur("0.00"), Accumulated: eur("0.00")}}
	default:
		fp.Values = []FixedAssetValues{{Ledger: "0L", Cost: eur("6000.00"), CostGroup: usd("6500.00"), Accumulated: eur("-50.00"),
			AccumulatedGroup: usd("-54.17"), Net: eur("5950.00"), NetGroup: usd("6445.83")}}
		fp.Terms = []FixedAssetTerms{{Ledger: "0L", Method: Label{Key: i18n.FixedAssetStraightLine}, Life: 120, Residual: eur("0.00"), Booked: "01/2026",
			Start: day, Held: day}, {Ledger: "2L", Method: Label{Key: i18n.FixedAssetDeclining}, Life: 60, Factor: "2.5", Residual: eur("0.00")}}
		fp.Estimates = []FixedAssetEstimate{{Ledger: "0L", Year: 2026, Period: 6, Method: Label{Key: i18n.FixedAssetStraightLine}, Life: 96,
			Residual: eur("500.00")}}
	}
	return fp
}

// fixedAssetNewOf is the new asset's form with what is wrong and the
// API's refusal, or fresh.
func fixedAssetNewOf(wrong bool) FixedAssetNew {
	f := FixedAssetNew{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		Classes: []Option{{Value: "MACHINES", Text: "MACHINES Machinery"}}, Values: map[string]string{FieldCompany: "c1"}}
	if wrong {
		r := refusal()
		f.Refusal = &r
		f.Values[FieldFixedAssetCenter] = "9"
		f.Errors = map[string]FormSaid{FieldFixedAssetCenter: {Key: i18n.FixedAssetCenterUnknown}, FieldFixedAssetClass: {Key: i18n.FixedAssetClassNeeded}}
	}
	return f
}

// fixedAssetChangeOf is the change form of an asset with a booked ledger
// and an open one, with what is wrong and the API's refusal, or fresh.
func fixedAssetChangeOf(wrong bool) FixedAssetChange {
	f := FixedAssetChange{Asset: "/fixed-assets/a1", Number: "1", Action: "/fixed-assets/a1/edit", CSRF: "c", ETag: `"3"`, Key: "k",
		Ledgers: []FixedAssetLedger{{Code: "0L", Name: "Leading", Currency: "EUR", Booked: "01/2026"}, {Code: "2L", Name: "Local", Currency: "EUR"}},
		Values: map[string]string{FieldFixedAssetDescription: "Press", FixedAssetLineField(FieldFixedAssetMethod, 1): FixedAssetStraightLine,
			FixedAssetLineField(FieldFixedAssetMethod, 2): FixedAssetDeclining}}
	if wrong {
		r := refusal()
		f.Refusal = &r
		f.Errors = map[string]FormSaid{FixedAssetLineField(FieldFixedAssetFromPeriod, 1): {Key: i18n.FixedAssetFromNeeded},
			FieldFixedAssetDescription: {Key: i18n.FixedAssetNothingChanged}}
	}
	return f
}
