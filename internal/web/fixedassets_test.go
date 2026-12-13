package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestFixedAssets: against the real API, an asset accountant of a tenant
// with fixture.AssetClasses, whose press of company 2000 was capitalised
// for 1,200.00 EUR against the bank account on 10 January 2026, finds it
// active in the list, reads its values, its schedule of 2026 and its
// acquisition among its movements; creates a lathe, changes its
// description, useful life and depreciation start, and cancels it, its
// page saying each time what was done (the cancellation sent again is
// answered as it was); the list's cancelled tab shows it. Each route calls only what its inventory lists.
func TestFixedAssets(t *testing.T) {
	t.Parallel()
	var company, press string
	s := newStack(t, stackOptions{extend: fixture.AssetClasses, permissions: []string{permReadAssets, permFixedAssetChange, permPostAssets,
		"ledger.entry.post", permReadEntries}, seed: func(f fixture.Env) {
		company = f.DE.String()
		a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Press"}`, f.DE), "")
		press = fmt.Sprint(a["id"])
		f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q, "amount": {"amount": "1200.00",
			"currency": "EUR"}, "posting_date": "2026-01-10"}`, press, f.Account(t, "2000", "100000")), "")
	}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	read := func(what, path, pattern string) page {
		t.Helper()
		r := b.get(path)
		status(t, what, r, http.StatusOK)
		inventoried(t, "GET "+pattern, rec.take())
		return r.page(t)
	}
	list := read("the list", ui.FixedAssetsFor(url.Values{"legal_entity_id": {company}}), "/fixed-assets")
	holds(t, "the list", list.mainText(), "1 Press Acme GmbH Machinery and equipment", "2026-01-10", "1,200.00 EUR", "Active")
	pressPath := ui.FixedAssetPath(press)
	pressPage := read("the press", pressPath, "/fixed-assets/{id}")
	holds(t, "the press", pressPage.mainText(), "Active", "1,200.00 EUR", "Straight line", "120")
	byPress := url.Values{ui.FieldAsset: {press}}
	for _, list := range []string{ui.AcquisitionsFor(byPress), ui.ImpairmentsFor(byPress), ui.RetirementsFor(byPress), ui.TransfersFor(byPress),
		ui.DepreciationRunsFor(url.Values{ui.FieldCompany: {company}})} {
		if !links(pressPage)[list] {
			t.Errorf("the press: got no link to %s, want its documents' lists", list)
		}
	}
	holds(t, "its schedule", read("its schedule", pressPath+"?view=schedule&fiscal_year=2026", "/fixed-assets/{id}").mainText(), "10.00 EUR",
		"120.00 EUR")
	moves := read("its movements", pressPath+"?view=movements", "/fixed-assets/{id}")
	holds(t, "its movements", moves.mainText(), "Acquisition", "1,200.00 EUR")
	if !linked(moves, ui.AcquisitionsPath+"/") || !linked(moves, ui.EntriesPath+"/") {
		t.Error("its movements: got no link to the acquisition or its entry")
	}

	nf := read("the new asset's form", ui.NewFixedAssetPath, "/fixed-assets/new")
	created := sendInvCount(t, b, nf, ui.NewFixedAssetPath, url.Values{"legal_entity_id": {company}, "class_code": {"MACHINES"},
		"description": {"Lathe"}})
	if created.status != http.StatusSeeOther || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want the asset's page", created.status, created.location())
	}
	inventoried(t, "POST /fixed-assets/new", rec.take())
	lathe := strings.TrimSuffix(created.location(), "?done=created")
	lp := read("the lathe", created.location(), "/fixed-assets/{id}")
	holds(t, "the lathe", lp.mainText(), "The asset is created.", "Lathe", "Planned", "Cancel the asset")

	edit := read("the change form", lathe+"/edit", "/fixed-assets/{id}/edit")
	changed := sendInvCount(t, b, edit, lathe+"/edit", url.Values{"description": {"Lathe, hall 2"}, "depreciation_start": {"2026-03-01"},
		"method_1": {"straight_line"}, "life_1": {"96"}, "factor_1": {""}, "residual_1": {"0.00"}})
	if changed.status != http.StatusSeeOther || changed.location() != lathe+"?done=changed" {
		t.Fatalf("changed: got %d to %q, want the asset's page", changed.status, changed.location())
	}
	inventoried(t, "POST /fixed-assets/{id}/edit", rec.take())
	lp = read("changed", changed.location(), "/fixed-assets/{id}")
	holds(t, "changed", lp.mainText(), "The asset is changed.", "Lathe, hall 2", "96", "2026-03-01")

	cancelled := sendInvCount(t, b, lp, lathe+"/cancel", nil)
	if cancelled.status != http.StatusSeeOther || cancelled.location() != lathe+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q, want the asset's page", cancelled.status, cancelled.location())
	}
	inventoried(t, "POST /fixed-assets/{id}/cancel", rec.take())
	holds(t, "cancelled", read("cancelled", cancelled.location(), "/fixed-assets/{id}").mainText(), "The asset is cancelled.", "Cancelled")
	// The same form sent again (a double click, a reload) is the same
	// request under its key: the API answers it once more as it did.
	if again := sendInvCount(t, b, lp, lathe+"/cancel", nil); again.status != http.StatusSeeOther || again.location() != cancelled.location() {
		t.Errorf("sent again: got %d to %q, want the cancellation's answer again", again.status, again.location())
	}
	rec.take()
	holds(t, "the cancelled tab", read("the cancelled tab", ui.FixedAssetsFor(url.Values{"status": {"cancelled"}}), "/fixed-assets").mainText(),
		"Lathe, hall 2")
}

// TestFixedAssetStartPatch: the depreciation start the change form
// sends: none when it is as it was, null when it was cleared, the day
// typed, and a day that is none said on its field.
func TestFixedAssetStartPatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, typed, was string
		set, null        bool
		wrong            i18n.Key
	}{
		{"as it was", "2026-01-01", "2026-01-01", false, false, ""},
		{"cleared", "", "2026-01-01", true, true, ""},
		{"a day", "2026-02-01", "", true, false, ""},
		{"no day", "x", "", false, false, i18n.FixedAssetStartInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			errs := map[string]ui.FormSaid{}
			got := fixedAssetStartPatch(tc.typed, tc.was, errs)
			if got.Set != tc.set || got.Null != tc.null {
				t.Errorf("got set %v null %v, want set %v null %v", got.Set, got.Null, tc.set, tc.null)
			}
			if errs[ui.FieldFixedAssetStart].Key != tc.wrong {
				t.Errorf("got %q said, want %q", errs[ui.FieldFixedAssetStart].Key, tc.wrong)
			}
			if tc.set && !tc.null && got.Value.Format("2006-01-02") != tc.typed {
				t.Errorf("got %v sent, want %s", got.Value, tc.typed)
			}
		})
	}
}
