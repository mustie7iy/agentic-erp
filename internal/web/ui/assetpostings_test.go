package ui

import (
	"maps"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// assetPostComponents are the lane assetpostings's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func assetPostComponents() map[string]templ.Component {
	r := refusal()
	out := lasPickComponents() // the lane's forms and filters with their pick lists (lookups_las_test.go)
	maps.Copy(out, map[string]templ.Component{
		"AssetPostAcquisitions":      AssetPostAcquisitions(signedIn(), assetPostAcqListOf(true)),
		"assetpost acq list plain":   AssetPostAcquisitions(signedIn(), AssetPostAcqList{}),
		"assetpost acq list invalid": AssetPostAcquisitions(signedIn(), AssetPostAcqList{Invalid: true}),
		"assetpost acq list refused": AssetPostAcquisitions(signedIn(), AssetPostAcqList{Refusal: &r}),
		"AssetPostClearing":          AssetPostClearing(signedIn(), assetPostClearingOf()),
		"assetpost clearing none":    AssetPostClearing(signedIn(), AssetPostClearingList{NoCompany: true}),
		"assetpost clearing year":    AssetPostClearing(signedIn(), AssetPostClearingList{Year: "26", YearErr: i18n.AssetPostYearInvalid}),
		"assetpost clearing refused": AssetPostClearing(signedIn(), AssetPostClearingList{Refusal: &r}),
		"AssetPostImpairments":       AssetPostImpairments(signedIn(), assetPostImpListOf()),
		"assetpost imp list refused": AssetPostImpairments(signedIn(), AssetPostImpList{Refusal: &r}),
		"AssetPostAcquisition":       AssetPostAcquisition(signedIn(), assetPostAcqDocOf(true)),
		"assetpost acq doc offset":   AssetPostAcquisition(signedIn(), assetPostAcqDocOf(false)),
		"AssetPostImpairment":        AssetPostImpairment(signedIn(), assetPostImpDocOf()),
		"AssetPostAcqFormPage":       AssetPostAcqFormPage(signedIn(), assetPostAcqFormOf(true)),
		"assetpost acq form offset":  AssetPostAcqFormPage(signedIn(), assetPostAcqFormOf(false)),
		"assetpost acq form barred":  AssetPostAcqFormPage(signedIn(), AssetPostAcqForm{Barred: true}),
		"AssetPostImpFormPage":       AssetPostImpFormPage(signedIn(), assetPostImpFormOf(true)),
		"assetpost imp form plain":   AssetPostImpFormPage(signedIn(), assetPostImpFormOf(false)),
		"assetpost imp form barred":  AssetPostImpFormPage(signedIn(), AssetPostImpForm{Barred: true}),
		"assetpost acq form bare":    AssetPostAcqFormPage(signedIn(), AssetPostAcqForm{}),
		"assetpost clearing used up": AssetPostClearing(signedIn(), AssetPostClearingList{Rows: []AssetPostClearingRow{{Posted: day, Line: 1}}}),
	})
	return out
}

// assetPostMachine is the milling machine of company 2000.
var assetPostMachine = AssetPostAsset{ID: "a1", Number: "100001", Description: "CNC milling machine", Company: "2000", Path: FixedAssetPath("a1")}

// assetPostCAD is an amount in Canadian dollars.
func assetPostCAD(amount string) Money { return Money{Amount: amount, Currency: "CAD"} }

// assetPostAcqListOf is a page of acquisitions, posted and reversed and
// one in a status the workspace does not know, with a next page, a date
// that is not one, and the way to the worklist; or none.
func assetPostAcqListOf(full bool) AssetPostAcqList {
	if !full {
		return AssetPostAcqList{}
	}
	return AssetPostAcqList{Tabs: []StatusTab{{Label: i18n.AssetPostAll, Path: AcquisitionsPath, Current: true}}, Worklist: ClearingItemsPath,
		Filters: AssetPostFilters{Companies: []Option{{Value: "c1", Text: "2000", Selected: true}}, From: "2026-13-01", FromErr: i18n.FilterDateInvalid},
		More:    AcquisitionsPath + "?page=p2",
		Rows: []AssetPostAcqRow{{Path: AcquisitionPath("q1"), Company: "2000", Asset: "100001", AssetText: "CNC milling machine", Origin: "AA-1",
			Posted: day, Valued: day, Amount: assetPostCAD("7000.00"), Status: Label{Key: i18n.AssetPostStatusPosted, Raw: "posted"}},
			{Path: AcquisitionPath("q2"), Company: "2000", Asset: "100002", Origin: "300000", Posted: day, Valued: day, Amount: assetPostCAD("-50.00"),
				Status: Label{Raw: "archived"}}}}
}

// assetPostClearingOf is the worklist: an open line from a supplier
// invoice and a reversed manual line with an offer, and a next page.
func assetPostClearingOf() AssetPostClearingList {
	return AssetPostClearingList{Companies: []Option{{Value: "c1", Text: "2000", Selected: true}}, Year: "2026", More: ClearingItemsPath + "?page=c2",
		Tabs: []StatusTab{{Label: i18n.AssetPostShowOpen, Path: ClearingItemsPath, Current: true}},
		Rows: []AssetPostClearingRow{{Posted: day, Entry: AssetPostDoc{Number: "AA-1", Path: "/journal/entries/e1"}, Line: 2, Origin: "Tyrell LATHE-2",
			Account: "169000 Asset clearing", Amount: assetPostCAD("12000.00"), Used: assetPostCAD("7000.00"), Remaining: assetPostCAD("5000.00"),
			Assets: []AssetPostDoc{{Number: "100001", Path: AcquisitionPath("q1")}}, Acquire: AssetPostAcquireFrom("e1:2", "c1", "CAD", "")},
			{Posted: day, Entry: AssetPostDoc{Number: "SA-9"}, Line: 1, Context: Label{Key: i18n.AssetPostContextLedger, Raw: "ledger"},
				Account: "169000 Asset clearing", Amount: assetPostCAD("100.00"), Used: assetPostCAD("100.00"), Remaining: assetPostCAD("0.00"), Reversed: true,
				Offers: []AssetPostOffer{{Asset: "100001", Amount: assetPostCAD("-100.00"), Acquire: AssetPostAcquireFrom("e2:1", "c1", "CAD", "a1")}}},
			{Posted: day, Line: 3, Context: Label{Raw: "integration"}, Amount: assetPostCAD("1.00"),
				Used: assetPostCAD("1.00"), Remaining: assetPostCAD("0.00")}}}
}

// assetPostImpListOf is a page of impairments: a loss and a reversal.
func assetPostImpListOf() AssetPostImpList {
	return AssetPostImpList{Tabs: []StatusTab{{Label: i18n.AssetPostAll, Path: ImpairmentsPath, Current: true}},
		Rows: []AssetPostImpRow{{Path: ImpairmentPath("i1"), Company: "2000", Asset: "100001", AssetText: "CNC milling machine", Ledger: "0L", Posted: day,
			Kind: Label{Key: i18n.AssetPostKindLoss, Raw: "loss"}, Amount: assetPostCAD("1000.00"), Before: assetPostCAD("4958.33"),
			After: assetPostCAD("3958.33")}}}
}

// assetPostEntriesOf are an acquisition's entries in two ledgers, the
// first reversed.
func assetPostEntriesOf() []AssetPostEntry {
	return []AssetPostEntry{{Ledger: "0L", Entry: AssetPostDoc{Number: "AA-12", Path: "/journal/entries/e1"},
		Reversal: &AssetPostDoc{Number: "AA-13", Path: "/journal/entries/e2"}}, {Ledger: "2L", Entry: AssetPostDoc{Number: "AA-14"}}}
}

// assetPostAcqDocOf is an acquisition from a supplier invoice's line,
// just posted, with its reversal's form refused for a missing reason; or
// one against an offset account, reversed, with a refusal.
func assetPostAcqDocOf(fromLine bool) AssetPostAcqDoc {
	d := AssetPostAcqDoc{ID: "q1", Asset: assetPostMachine, Posted: day, Valued: day, At: day, Year: 2026, Amount: assetPostCAD("7000.00"),
		AmountLC: assetPostCAD("7000.00"), AmountGC: Money{Amount: "4800.00", Currency: "EUR"}, Entries: assetPostEntriesOf(), By: Name{Text: "Carla"}}
	if fromLine {
		d.Status, d.Done, d.Text = Label{Key: i18n.AssetPostStatusPosted, Raw: "posted"}, i18n.AssetPostDonePosted, "Two machines"
		d.Source = &AssetPostSource{Entry: AssetPostDoc{Number: "AA-1"}, Line: 2, Context: Label{Key: i18n.AssetPostContextPayables, Raw: "payables"},
			Invoice: "RE-7", Reference: "LATHE-2", Supplier: "Tyrell"}
		d.Reverse = &AssetPostReverseForm{Action: AcquisitionReversePath("q1"), CSRF: "c", ETag: `"1"`, Key: "k", ReasonErr: i18n.ActionReasonNeeded,
			Date: "x", DateErr: i18n.AssetPostDateInvalid}
		return d
	}
	r := refusal()
	d.Status, d.Offset, d.Refusal = Label{Key: i18n.AssetPostStatusReversed, Raw: "reversed"}, "3000 Share capital", &r
	d.Source = &AssetPostSource{Entry: AssetPostDoc{Number: "SA-1"}, Line: 1, Context: Label{Raw: "integration"}}
	d.ReversedOn, d.ReversalReason = &day, "Wrong machine"
	return d
}

// assetPostImpDocOf is a loss just posted.
func assetPostImpDocOf() AssetPostImpDoc {
	return AssetPostImpDoc{Asset: assetPostMachine, Ledger: "0L Leading ledger", Text: "Damaged", Kind: Label{Key: i18n.AssetPostKindLoss, Raw: "loss"},
		Posted: day, Valued: day, At: day, Year: 2026, Period: 11, Amount: assetPostCAD("1000.00"), AmountGC: assetPostCAD("1000.00"),
		Before: assetPostCAD("4958.33"), After: assetPostCAD("3958.33"), Unimpaired: assetPostCAD("4958.33"),
		Entries: []AssetPostEntry{{Ledger: "0L", Entry: AssetPostDoc{Number: "AA-20"}}}, By: Name{Text: "Carla"}, Done: i18n.AssetPostDoneImpaired}
}

// assetPostAcqFormOf is the form from a line, without an asset chosen,
// refused with fields in error; or against an offset account for the
// machine.
func assetPostAcqFormOf(fromLine bool) AssetPostAcqForm {
	r := refusal()
	if fromLine {
		return AssetPostAcqForm{CSRF: "c", Key: "k", Source: "e1:2", SourcePath: "/journal/entries/e1", SourceLine: 2,
			Companies: []Option{{Value: "c1", Text: "2000", Selected: true}}, Values: map[string]string{FieldAssetPostNumber: "9"},
			Errors: map[string]FormSaid{FieldAssetPostNumber: {Key: i18n.AssetPostAssetUnknown}}, Refusal: &r}
	}
	asset := assetPostMachine
	return AssetPostAcqForm{CSRF: "c", Key: "k", Asset: &asset, Accounts: []Option{{Value: "300000", Text: "300000 Share capital"}},
		Values: map[string]string{FieldCurrency: "CAD"}}
}

// assetPostImpFormOf is the impairment's form refused with the amount
// missing; or a new one.
func assetPostImpFormOf(refused bool) AssetPostImpForm {
	f := AssetPostImpForm{CSRF: "c", ETag: `"3"`, Key: "k", Asset: assetPostMachine, Ledgers: []Option{{Value: "l1", Text: "0L Leading ledger"},
		{Value: "l2", Text: "2L Local GAAP"}}, Values: map[string]string{FieldAssetPostKind: "loss", FieldLedger: "l2"}}
	if refused {
		r := refusal()
		f.Errors, f.Refusal = map[string]FormSaid{FieldAssetPostAmount: {Key: i18n.EntryAmountNeeded}}, &r
	}
	return f
}

// TestAssetPostForms: the forms post with a danger and their own key,
// the acquisition's from a line naming the line and its entry, the
// impairment's with the asset's ETag and the ledger chosen; the
// worklist offers a reversed line's amount to its asset.
func TestAssetPostForms(t *testing.T) {
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"from a line": {AssetPostAcqFormPage(signedIn(), assetPostAcqFormOf(true)), []string{`value="e1:2"`, `idempotency_key" type="hidden" value="k"`,
			"erp-btn--danger", "No asset of the company has this number.", `href="/journal/entries/e1"`}},
		"offset": {AssetPostAcqFormPage(signedIn(), assetPostAcqFormOf(false)), []string{`list="assetpost-accounts"`, `"asset" type="hidden" value="a1"`,
			`value="CAD"`}},
		"impairment": {AssetPostImpFormPage(signedIn(), assetPostImpFormOf(false)), []string{`value="&#34;3&#34;"`, `action="/asset-impairments/new?asset=a1"`,
			`selected value="l2"`}},
		"worklist": {AssetPostClearing(signedIn(), assetPostClearingOf()), []string{"Take off asset 100001, up to",
			"source=e1%3A2", "Entry reversed"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("got no %q in the page", w)
				}
			}
		})
	}
}
