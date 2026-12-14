package web

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// assetPostData is what the stack seeded: company 2000's machine, a
// manual entry of EUR 1,200.00 onto the asset clearing account (line 1)
// and an outsider who reads assets alone.
type assetPostData struct {
	f        fixture.Env
	asset    string
	entry    string
	outsider pgtest.Actor
}

// assetPostWithImpairments is the fixture's asset classes with
// MACHINES's impairment accounts in every company.
func assetPostWithImpairments(doc *config.Config) {
	fixture.AssetClasses(doc)
	for i := range doc.Companies {
		for j := range doc.Companies[i].AssetAccounts {
			a := &doc.Companies[i].AssetAccounts[j]
			a.ImpairmentLoss, a.ImpairmentReversal = "690000", "490000"
		}
	}
}

func assetPostStack(t *testing.T) (*stack, *assetPostData) {
	t.Helper()
	d := &assetPostData{}
	perms := []string{permReadAssets, permPostAssets, permReadEntries, "ledger.entry.post", permReadAccounts, "assets.asset.change"}
	s := newStack(t, stackOptions{permissions: perms, extend: assetPostWithImpairments, seed: func(f fixture.Env) {
		d.f = f
		c := f.CostCenters(t, assetPostWithImpairments)
		a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Lathe",
			"cost_center_id": %q}`, f.DE, c.Admin), "")
		d.asset = a["id"].(string)
		e, _ := f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
			"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "1200.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-1200.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "169000"), f.Account(t, "2000", "100000")), "")
		d.entry = e["id"].(string)
		d.outsider = roleHolder(t, f, "assetreader", permReadAssets, permReadCompanies)
	}})
	return s, d
}

// assetPostCount is the asset's acquisitions as "n posted, m reversed".
func assetPostCount(t *testing.T, f fixture.Env, asset string) string {
	t.Helper()
	var posted, reversed int
	pgtest.Scan(t, `SELECT count(*) FILTER (WHERE status = 'posted'), count(*) FILTER (WHERE status = 'reversed')
		FROM assets.acquisition WHERE tenant_id = $1 AND asset_id = $2`, []any{f.Tenant.ID, asset}, &posted, &reversed)
	return fmt.Sprintf("%d posted, %d reversed", posted, reversed)
}

// TestAssetPostPages: against the real API, an asset accountant finds
// the manual line on the worklist, acquires 1,000.00 of it onto the
// lathe through the form, sends the same form again and it posts once,
// reverses the acquisition on its page, acquires the whole line again,
// impairs the lathe by 100.00 in the leading ledger and finds both in
// their lists. Each page calls only the operations its inventory lists
// and stays far below a page's weight. An outsider is barred.
func TestAssetPostPages(t *testing.T) {
	t.Parallel()
	s, d := assetPostStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	company := d.f.DE.String()

	work := b.get(ui.ClearingItemsFor(url.Values{ui.FieldCompany: {company}}))
	status(t, "the worklist", work, http.StatusOK)
	holds(t, "the worklist", work.page(t).mainText(), "169000", "1,200.00 EUR", "Manual entry")
	inventoried(t, "GET /asset-clearing-items", rec.take())
	weigh(t, "the worklist", work)

	source := ui.AssetPostSourceOf(d.entry, 1)
	form := b.get(ui.AssetPostAcquireFrom(source, company, "EUR", ""))
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /asset-acquisitions/new", rec.take())
	v := formValues(form.page(t).form(ui.NewAcquisitionPath))
	v.Set(ui.FieldAsset, d.asset)
	v.Set(ui.FieldAssetPostAmount, "1000.00")
	var doc string
	for _, try := range []string{"posted", "sent again"} {
		r := b.do(http.MethodPost, ui.NewAcquisitionPath, v)
		if r.status != http.StatusSeeOther {
			t.Fatalf("%s: got %d, want 303 to the acquisition: %s", try, r.status, r.body)
		}
		if doc != "" && r.location() != doc {
			t.Errorf("%s: got %q, want the same acquisition %q", try, r.location(), doc)
		}
		doc = r.location()
	}
	inventoried(t, "POST /asset-acquisitions/new", rec.take())
	if got := assetPostCount(t, d.f, d.asset); got != "1 posted, 0 reversed" {
		t.Errorf("the form sent twice: got %s, want one acquisition", got)
	}

	posted := b.get(doc)
	holds(t, "posted", posted.page(t).mainText(), "The acquisition is posted", "1,000.00 EUR", "Lathe")
	inventoried(t, "GET /asset-acquisitions/{id}", rec.take())
	weigh(t, "the acquisition", posted)
	rv := formByID(t, posted.page(t), "assetpost-reverse")
	rvv := formValues(rv)
	rvv.Set(ui.FieldAssetPostReason, "Wrong asset")
	for _, try := range []string{"reversed", "reversed again"} {
		// Sent again under its key, the reversal is the API's first answer,
		// not a second reversal (which it would refuse at the old ETag).
		if reversed := b.do(http.MethodPost, attrOf(rv, "action"), rvv); reversed.status != http.StatusSeeOther {
			t.Fatalf("%s: got %d, want 303: %s", try, reversed.status, reversed.body)
		}
	}
	inventoried(t, "POST /asset-acquisitions/{id}/reverse", rec.take())
	if got := assetPostCount(t, d.f, d.asset); got != "0 posted, 1 reversed" {
		t.Errorf("reversed: got %s, want the acquisition reversed", got)
	}

	v.Set("idempotency_key", uuid.NewString())
	v.Del(ui.FieldAssetPostAmount)
	if r := b.do(http.MethodPost, ui.NewAcquisitionPath, v); r.status != http.StatusSeeOther {
		t.Fatalf("the whole line: got %d, want 303: %s", r.status, r.body)
	}
	rec.take()

	impForm := b.get(ui.NewImpairmentFor(d.asset))
	status(t, "the impairment's form", impForm, http.StatusOK)
	inventoried(t, "GET /asset-impairments/new", rec.take())
	iv := formValues(impForm.page(t).form(ui.NewImpairmentFor(d.asset)))
	iv.Set(ui.FieldAssetPostAmount, "100.00")
	var impaired response
	for _, try := range []string{"impaired", "impaired again"} {
		r := b.do(http.MethodPost, ui.NewImpairmentFor(d.asset), iv)
		if r.status != http.StatusSeeOther {
			t.Fatalf("%s: got %d, want 303: %s", try, r.status, r.body)
		}
		if impaired.location() != "" && r.location() != impaired.location() {
			t.Errorf("%s: got %q, want the same impairment %q", try, r.location(), impaired.location())
		}
		impaired = r
	}
	inventoried(t, "POST /asset-impairments/new", rec.take())
	imp := b.get(impaired.location())
	holds(t, "the impairment", imp.page(t).mainText(), "The impairment is posted.", "100.00 EUR", "Impairment loss")
	inventoried(t, "GET /asset-impairments/{id}", rec.take())

	for path, route := range map[string]string{ui.AcquisitionsFor(url.Values{ui.FieldCompany: {company}}): "GET /asset-acquisitions", ui.ImpairmentsFor(url.Values{ui.FieldCompany: {company}}): "GET /asset-impairments"} {
		list := b.get(path)
		status(t, route, list, http.StatusOK)
		holds(t, route, list.page(t).mainText(), "Lathe")
		inventoried(t, route, rec.take())
		weigh(t, route, list)
	}

	outsider := s.as(d.outsider)
	for _, path := range []string{ui.AssetPostAcquireFrom(source, company, "EUR", ""), ui.NewImpairmentFor(d.asset)} {
		status(t, "the outsider at "+path, outsider.get(path), http.StatusForbidden)
	}
	status(t, "the outsider's acquisition sent", outsider.do(http.MethodPost, ui.NewAcquisitionPath, assetPostForm(outsider.csrf(),
		ui.FieldSource, source, ui.FieldAsset, d.asset)), http.StatusForbidden)
}
