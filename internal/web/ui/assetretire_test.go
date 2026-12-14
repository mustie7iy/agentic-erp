package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// assetRetComponents are the lane assetretire's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func assetRetComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"AssetRetRetirements":         AssetRetRetirements(signedIn(), assetRetListOf(false)),
		"assetret retirements plain":  AssetRetRetirements(signedIn(), AssetRetList{}),
		"assetret retirements bad":    AssetRetRetirements(signedIn(), AssetRetList{Invalid: true}),
		"assetret retirements refuse": AssetRetRetirements(signedIn(), AssetRetList{Refusal: &r}),
		"AssetRetTransfers":           AssetRetTransfers(signedIn(), assetRetListOf(true)),
		"AssetRetDocument":            AssetRetDocument(signedIn(), assetRetRetirementOf(true)),
		"assetret retirement plain":   assetRetDocPage(assetRetRetirementOf(false)),
		"assetret transfer center":    assetRetDocPage(assetRetTransferOf(false)),
		"assetret transfer asset":     assetRetDocPage(assetRetTransferOf(true)),
		"AssetRetFormPage":            AssetRetFormPage(signedIn(), assetRetFormOf(false, true)),
		"assetret retire form plain":  assetRetFormPage(assetRetFormOf(false, false)),
		"assetret move form refused":  assetRetFormPage(assetRetFormOf(true, true)),
		"assetret move form plain":    assetRetFormPage(assetRetFormOf(true, false)),
		"assetret form barred":        assetRetFormPage(AssetRetForm{Barred: true}),
		"assetret move form barred":   assetRetFormPage(AssetRetForm{Transfer: true, Barred: true}),
		"AssetRetChooserPage":         AssetRetChooserPage(signedIn(), assetRetChooserOf(true)),
		"assetret chooser plain":      assetRetChooserPage(assetRetChooserOf(false)),
	}
}

// assetRetPress is the hydraulic press a page names.
var assetRetPress = AssetRetAsset{Number: "7", Description: "Hydraulic press", Path: FixedAssetPath("a1")}

// assetRetListOf is a list: two documents, one of each status, the one
// of a kind and status the workspace does not know, with a next page and
// the way to the form; transfers' when transfers.
func assetRetListOf(transfers bool) AssetRetList {
	half := &AssetRetShare{Percent: "50"}
	rows := []AssetRetRow{
		{Path: RetirementPath("q1"), Company: "2000", Posted: day, Asset: assetRetPress, Kind: Label{Key: i18n.AssetRetKindSale, Raw: "sale"},
			Status: Label{Key: i18n.AssetRetStatusPosted, Raw: "posted"}, Share: half, Proceeds: &Money{Amount: "4000.00", Currency: "EUR"}},
		{Path: RetirementPath("q2"), Company: "2000", Posted: day, Asset: assetRetPress, Kind: Label{Raw: "donation"}, Status: Label{Raw: "archived"},
			Share: &AssetRetShare{Full: true}, Proceeds: &Money{Amount: "0.00", Currency: "EUR"}},
	}
	if transfers {
		rows = []AssetRetRow{
			{Path: TransferPath("m1"), Company: "2000", Posted: day, Asset: assetRetPress, Kind: Label{Key: i18n.AssetRetKindCenter, Raw: "center"},
				Status: Label{Key: i18n.AssetRetStatusReversed, Raw: "reversed"}, To: "2000"},
			{Path: TransferPath("m2"), Company: "2000", Posted: day, Asset: assetRetPress, Kind: Label{Key: i18n.AssetRetKindAsset, Raw: "asset"},
				Status: Label{Key: i18n.AssetRetStatusPosted, Raw: "posted"}, To: "8", Share: &AssetRetShare{Cost: &Money{Amount: "300.00", Currency: "EUR"}}},
		}
	}
	return AssetRetList{Tabs: []StatusTab{{Label: i18n.AssetRetAll, Path: RetirementsPath, Current: true}}, New: NewRetirementFor("a1"),
		Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Rows: rows, More: RetirementsPath + "?page=t2"}
}

// assetRetLedgers are a document's two ledgers.
func assetRetLedgers(gain bool) []AssetRetLedger {
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	usd := func(a string) Money { return Money{Amount: a, Currency: "USD"} }
	l := AssetRetLedger{Code: "0L", Name: "Leading ledger", Share: "0.5", CatchUp: eur("-62.50"), Cost: eur("3750.00"), Accumulated: eur("0.00"),
		Residual: eur("0.00"), NetBook: eur("3750.00"), CatchUpDate: &day,
		Group: AssetRetGroup{CatchUp: usd("-45.63"), Cost: usd("2737.50"), Accumulated: usd("0.00"), NetBook: usd("2737.50")}}
	if gain {
		g, gg := eur("250.00"), usd("182.50")
		l.Gain, l.Group.Gain, l.CatchUpDate = &g, &gg, nil
	}
	return []AssetRetLedger{l}
}

// assetRetRetirementOf is a retirement's page: posted, just posted and
// refused a reversal with a reason missing, open to reverse; or reversed,
// with nothing to do.
func assetRetRetirementOf(open bool) AssetRetDoc {
	r := refusal()
	d := AssetRetDoc{ID: "q1", Company: "2000", Asset: assetRetPress, Kind: Label{Key: i18n.AssetRetKindSale, Raw: "sale"},
		Status: Label{Key: i18n.AssetRetStatusPosted, Raw: "posted"}, Share: &AssetRetShare{Percent: "50"},
		Proceeds: &Money{Amount: "4000.00", Currency: "EUR"}, ProceedsGroup: &Money{Amount: "4347.83", Currency: "USD"}, ValueDate: day, Posted: day,
		At: day, Year: 2026, Period: 10, Text: "Half the press sold", By: Name{Text: "Avery"}, Ledgers: assetRetLedgers(true),
		Entries: []AssetRetEntry{{Ledger: "0L", Number: "100000042", Path: "/journal/entries/e1"}}}
	if open {
		d.Done, d.Refusal = i18n.AssetRetDonePosted, &r
		d.Reverse = &AssetRetReverseForm{Action: RetirementReversePath("q1"), CSRF: "c", ETag: `"1"`, Key: "k",
			Values: map[string]string{FieldAssetRetPostingDate: "2026-13-01"}, Errors: map[string]FormSaid{FieldAssetRetReason: {Key: i18n.ActionReasonNeeded}}}
		return d
	}
	d.Status, d.ReversedOn, d.ReversalReason = Label{Key: i18n.AssetRetStatusReversed, Raw: "reversed"}, &day, "The buyer withdrew."
	d.Entries[0].Reversal, d.Entries[0].ReversalPath = "100000043", "/journal/entries/e2"
	return d
}

// assetRetTransferOf is a transfer's page: a quarter to another asset of
// another class, open to reverse; or a center transfer that moved the
// profit center, from a center the person may not open to one without a
// cost center.
func assetRetTransferOf(toAsset bool) AssetRetDoc {
	d := AssetRetDoc{Transfer: true, ID: "m1", Company: "2000", Asset: assetRetPress, Status: Label{Key: i18n.AssetRetStatusPosted, Raw: "posted"},
		ValueDate: day, Posted: day, At: day, Year: 2026, Period: 10, By: Name{Text: "Avery"}, Ledgers: assetRetLedgers(false),
		Entries: []AssetRetEntry{{Ledger: "0L", Part: Label{Key: i18n.AssetRetPartCatchUp, Raw: "catch_up"}, Number: "100000050"},
			{Ledger: "0L", Part: Label{Raw: "extra"}, Number: "100000051", Path: "/journal/entries/e5"}}}
	if toAsset {
		d.Kind, d.Share = Label{Key: i18n.AssetRetKindAsset, Raw: "asset"}, &AssetRetShare{Percent: "25"}
		d.Receiver, d.ReceiverClass = &AssetRetAsset{Number: "8", Description: "Tool set", Path: FixedAssetPath("a2")}, "TOOLS"
		d.Reverse = &AssetRetReverseForm{Action: TransferReversePath("m1"), CSRF: "c", ETag: `"1"`, Key: "k"}
		return d
	}
	moved := true
	d.Kind, d.ProfitCenterChange = Label{Key: i18n.AssetRetKindCenter, Raw: "center"}, &moved
	d.From = &AssetRetCenters{CostCenter: "1000", CostCenterName: "Administration", ProfitCenter: "PC1", ProfitCenterName: "PC 1"}
	d.To = &AssetRetCenters{ProfitCenter: "PC2", ProfitCenterName: "PC 2", ProfitCenterPath: ProfitCenterPath("p2")}
	return d
}

// assetRetFormOf is a form for the press: refused, with what was typed
// wrong on its fields; or fresh, of an asset without a cost center,
// values or status. A transfer's when transfer.
func assetRetFormOf(transfer, refused bool) AssetRetForm {
	f := AssetRetForm{Transfer: transfer, CSRF: "c", Key: "k", Values: map[string]string{FieldAssetRetKind: "sale"},
		Asset: AssetRetFormAsset{ID: "a1", Asset: assetRetPress, Company: "2000", Class: "MACHINES", Status: Label{Key: i18n.AssetRetAssetActive,
			Raw: "active"}, CostCenter: "1000", CostCenterPath: "/cost-centers/c1", ProfitCenter: "PC1", Ledger: "0L", Currency: "EUR",
			Cost: &Money{Amount: "7500.00", Currency: "EUR"}, NetBook: &Money{Amount: "7187.50", Currency: "EUR"}},
		CostCenters: []Option{{Value: "2000", Text: "2000"}}, ProfitCenters: []Option{{Value: "PC2", Text: "PC2"}}}
	if transfer {
		f.Values[FieldAssetRetKind] = "asset"
	}
	if refused {
		r := refusal()
		f.Refusal = &r
		f.Values[FieldAssetRetPercent] = "150"
		f.Errors = map[string]FormSaid{FieldAssetRetPercent: {Key: i18n.AssetRetPercentInvalid}, FieldAssetRetReceiver: {Code: "assets.unknown"}}
		return f
	}
	f.Asset.CostCenter, f.Asset.Cost, f.Asset.Status = "", nil, Label{}
	return f
}

// assetRetChooserOf asks which asset: with no asset of the number typed;
// or fresh.
func assetRetChooserOf(wrong bool) AssetRetChooser {
	c := AssetRetChooser{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}}
	if wrong {
		c.Transfer, c.Number, c.NumberError, c.CompanyError = true, "99", i18n.AssetRetAssetUnknown, i18n.AssetRetCompanyNeeded
	}
	return c
}

// TestAssetRetPaths: the lane's addresses.
func TestAssetRetPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"a retirement's reversal":  {RetirementReversePath("q1"), "/asset-retirements/q1/reverse"},
		"a transfer's reversal":    {TransferReversePath("m1"), "/asset-transfers/m1/reverse"},
		"an asset's retirements":   {RetirementsFor(url.Values{FieldAsset: {"a1"}, FieldStatus: {""}}), "/asset-retirements?asset=a1"},
		"a company's transfers":    {TransfersFor(url.Values{FieldCompany: {"c1"}}), "/asset-transfers?legal_entity_id=c1"},
		"the retirement for asset": {NewRetirementFor("a1"), "/asset-retirements/new?asset=a1"},
		"the transfer for asset":   {NewTransferFor("a1"), "/asset-transfers/new?asset=a1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestAssetRetForms: each form that posts sends its action the fields it
// names: the token, the asset or the If-Match of the document, and its
// own key.
func TestAssetRetForms(t *testing.T) {
	for name, tc := range map[string]struct {
		form   templ.Component
		id     string
		action string
		fields string
	}{
		"retire": {assetRetFormPage(assetRetFormOf(false, false)), "assetret-form", NewRetirementPath,
			"csrf_token asset idempotency_key kind proceeds share_percent share_cost value_date posting_date text"},
		"transfer": {assetRetFormPage(assetRetFormOf(true, false)), "assetret-form", NewTransferPath,
			"csrf_token asset idempotency_key kind cost_center profit_center to_asset_number share_percent share_cost value_date posting_date text"},
		"reverse": {assetRetDocPage(assetRetRetirementOf(true)), "assetret-reverse", RetirementReversePath("q1"),
			"csrf_token if_match idempotency_key reason posting_date"},
	} {
		t.Run(name, func(t *testing.T) {
			var form *html.Node
			for _, f := range elements(parse(t, locale(t), tc.form), "form") {
				if id, _ := attr(f, "id"); id == tc.id {
					form = f
				}
			}
			if form == nil {
				t.Fatalf("got no form %s", tc.id)
			}
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
		})
	}
}

// TestAssetRetPages: what each page says and links to in its states.
func TestAssetRetPages(t *testing.T) {
	for name, tc := range map[string]struct {
		page     templ.Component
		has, not []string
	}{
		"retirements": {AssetRetRetirements(signedIn(), assetRetListOf(false)), []string{`href="/asset-retirements/new?asset=a1"`,
			`href="/fixed-assets/a1"`, "50 % of cost", "All of it", "donation", "archived", "4,000.00"}, nil},
		"transfers": {AssetRetTransfers(signedIn(), assetRetListOf(true)), []string{`href="/asset-transfers/m2"`, "To another asset", "300.00"}, nil},
		"a retirement to reverse": {assetRetDocPage(assetRetRetirementOf(true)), []string{"It is posted", "erp-btn--danger", "Enter the reason.",
			"4,347.83", "182.50", `href="/journal/entries/e1"`, "Period 10 of 2026", "Half the press sold"}, nil},
		"a retirement reversed": {assetRetDocPage(assetRetRetirementOf(false)), []string{"The buyer withdrew.", `href="/journal/entries/e2"`},
			[]string{"assetret-reverse"}},
		"a center transfer": {assetRetDocPage(assetRetTransferOf(false)), []string{"Changed: the balances moved", `href="/profit-centers/p2"`,
			"Administration", "Depreciation catch-up", "extra"}, []string{"assetret-reverse"}},
		"an asset transfer": {assetRetDocPage(assetRetTransferOf(true)), []string{`href="/fixed-assets/a2"`, "TOOLS", "25 % of cost",
			"Posts a reversal of each ledger"}, nil},
		"the form refused": {assetRetFormPage(assetRetFormOf(true, true)), []string{"Enter a percentage above 0", `href="#assetret-percent"`,
			"assets.unknown", `href="/cost-centers/c1"`, "7,187.50", `list="assetret-centers"`}, nil},
		"barred":  {assetRetFormPage(AssetRetForm{Barred: true}), []string{"You may not post asset documents"}, []string{"<form"}},
		"chooser": {assetRetChooserPage(assetRetChooserOf(true)), []string{"No asset of this company has this number.", `method="get"`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.has {
				if !strings.Contains(got, want) {
					t.Errorf("got it without %q", want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("got %q on it, want it absent", not)
				}
			}
		})
	}
}
