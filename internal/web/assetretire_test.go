package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// assetRetData is what the asset stack seeded: company 2000's presses,
// each of class MACHINES under cost center 1000, acquired for EUR
// 1,200.00 on 10 June 2026, by id and number; an outsider who may only
// read assets.
type assetRetData struct {
	f        fixture.Env
	press    uuid.UUID
	mill     uuid.UUID
	number   string
	outsider pgtest.Actor
}

// assetRetStack is the workspace in front of a configured tenant whose
// approver retires and transfers assets.
func assetRetStack(t *testing.T) (*stack, *assetRetData) {
	t.Helper()
	d := &assetRetData{}
	// fixture.CostCenters gives ledger.cost_center.read.
	perms := []string{permReadAssets, permPostAssets, "assets.asset.change", permReadEntries, "ledger.entry.post"}
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.AssetClasses, seed: func(f fixture.Env) {
		d.f = f
		c := f.CostCenters(t, fixture.AssetClasses)
		capital := f.Account(t, "2000", "100000")
		for _, id := range []*uuid.UUID{&d.press, &d.mill} {
			a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Hydraulic press",
				"cost_center_id": %q}`, f.DE, c.Admin), "")
			*id = uuid.MustParse(a["id"].(string))
			if d.number == "" {
				d.number = a["asset_number"].(string)
			}
			f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q,
				"amount": {"amount": "1200.00", "currency": "EUR"}, "posting_date": "2026-06-10"}`, *id, capital), "")
		}
		d.outsider = roleHolder(t, f, "outsider", permReadAssets, permReadCompanies)
	}})
	return s, d
}

// assetRetCount is how many of the asset's documents of the table
// (retirement or transfer) are posted, and how many reversed.
func assetRetCount(t *testing.T, f fixture.Env, table string, asset uuid.UUID) string {
	t.Helper()
	var posted, reversed int
	pgtest.Scan(t, `SELECT count(*) FILTER (WHERE status = 'posted'), count(*) FILTER (WHERE status = 'reversed') FROM `+
		`assets.`+table+` WHERE tenant_id = $1 AND asset_id = $2`, []any{f.Tenant.ID, asset}, &posted, &reversed)
	return fmt.Sprintf("%d posted, %d reversed", posted, reversed)
}

// TestAssetRetPages: against the real API, an accountant finds the press
// by its number, sells half of it through the form, sends the same form
// again and it posts once, finds the retirement on its page and reverses
// it; then moves the mill to cost center 2000 and reverses that; the
// lists show both. Each page calls only the operations its inventory
// lists and stays far below a page's weight. An outsider is barred.
func TestAssetRetPages(t *testing.T) {
	t.Parallel()
	s, d := assetRetStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()

	empty := b.get(ui.RetirementsPath)
	status(t, "no retirement yet", empty, http.StatusOK)
	holds(t, "no retirement yet", empty.page(t).mainText(), "No retirement here")
	inventoried(t, "GET /asset-retirements", rec.take())

	chosen := b.get(ui.NewRetirementPath + "?" + url.Values{ui.FieldCompany: {d.f.DE.String()}, ui.FieldAssetRetNumber: {d.number}}.Encode())
	if chosen.status != http.StatusSeeOther || chosen.location() != ui.NewRetirementFor(d.press.String()) {
		t.Fatalf("the asset chosen: got %d to %q, want 303 to its form", chosen.status, chosen.location())
	}
	inventoried(t, "GET /asset-retirements/new", rec.take())

	form := b.get(chosen.location())
	status(t, "the form", form, http.StatusOK)
	holds(t, "the form", form.page(t).mainText(), d.number, "1,200.00")
	inventoried(t, "GET /asset-retirements/new", rec.take())
	weigh(t, "the form", form)
	v := formValues(formByID(t, form.page(t), "assetret-form"))
	v.Set(ui.FieldAssetRetProceeds, "700.00")
	v.Set(ui.FieldAssetRetPercent, "50")
	v.Set(ui.FieldAssetRetPostingDate, "2026-07-15")
	var done string
	for _, try := range []string{"posted", "sent again"} {
		r := b.do(http.MethodPost, ui.NewRetirementPath, v)
		if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=posted") || (done != "" && r.location() != done) {
			t.Fatalf("%s: got %d to %q, want 303 to the one retirement", try, r.status, r.location())
		}
		done = r.location()
	}
	inventoried(t, "POST /asset-retirements/new", rec.take())
	if got := assetRetCount(t, d.f, "retirement", d.press); got != "1 posted, 0 reversed" {
		t.Errorf("the form sent twice: got %s, want one retirement", got)
	}

	posted := b.get(done)
	holds(t, "the retirement", posted.page(t).mainText(), "It is posted", "Sale", "50 % of cost", "700.00", "Period 7 of 2026")
	inventoried(t, "GET /asset-retirements/{id}", rec.take())
	weigh(t, "the retirement", posted)
	assetRetReversed(t, b, posted, "retirement")
	inventoried(t, "POST /asset-retirements/{id}/reverse", rec.take())
	if got := assetRetCount(t, d.f, "retirement", d.press); got != "0 posted, 1 reversed" {
		t.Errorf("reversed: got %s, want the retirement reversed", got)
	}

	assetRetMoved(t, b, rec, d)

	for route, path := range map[string]string{"GET /asset-retirements": ui.RetirementsFor(url.Values{ui.FieldCompany: {d.f.DE.String()}}),
		"GET /asset-transfers": ui.TransfersFor(url.Values{ui.FieldAsset: {d.mill.String()}})} {
		list := b.get(path)
		status(t, route, list, http.StatusOK)
		holds(t, route, list.page(t).mainText(), "Hydraulic press", "Reversed")
		inventoried(t, route, rec.take())
		weigh(t, route, list)
	}

	outsider := s.as(d.outsider)
	for _, path := range []string{ui.NewRetirementFor(d.press.String()), ui.NewTransferPath} {
		status(t, "the outsider at "+path, outsider.get(path), http.StatusForbidden)
	}
	status(t, "the outsider's retirement sent", outsider.do(http.MethodPost, ui.NewRetirementPath, url.Values{"csrf_token": {outsider.csrf()},
		"idempotency_key": {uuid.NewString()}, ui.FieldAsset: {d.press.String()}}), http.StatusForbidden)
	if strings.Contains(outsider.get(ui.RetirementsPath).body, ui.NewRetirementPath) {
		t.Error("the outsider's list: got the form offered")
	}
}

// assetRetReversed reverses the document on the page through its form
// and sees it reversed.
func assetRetReversed(t *testing.T, b *browser, doc response, what string) {
	t.Helper()
	rv := formByID(t, doc.page(t), "assetret-reverse")
	v := formValues(rv)
	v.Set(ui.FieldAssetRetReason, "Posted in error")
	var r response
	for _, try := range []string{"reversed", "reversed again"} {
		// Sent again under its key, the reversal is the API's first answer,
		// not a second reversal (which it would refuse at the old ETag).
		if r = b.do(http.MethodPost, attrOf(rv, "action"), v); r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=reversed") {
			t.Fatalf("the %s %s: got %d to %q, want 303 to its page", what, try, r.status, r.location())
		}
	}
	holds(t, "the "+what+" reversed", b.get(r.location()).page(t).mainText(), "It is reversed", "Posted in error")
}

// assetRetMoved moves the mill to cost center 2000 in August through the
// form and reverses the transfer.
func assetRetMoved(t *testing.T, b *browser, rec *recorded, d *assetRetData) {
	t.Helper()
	form := b.get(ui.NewTransferFor(d.mill.String()))
	status(t, "the transfer's form", form, http.StatusOK)
	inventoried(t, "GET /asset-transfers/new", rec.take())
	v := formValues(formByID(t, form.page(t), "assetret-form"))
	v.Set(ui.FieldAssetRetCostCenter, "2000")
	v.Set(ui.FieldAssetRetPostingDate, "2026-08-10")
	var r response
	for _, try := range []string{"the transfer", "the transfer sent again"} {
		first := r.location()
		r = b.do(http.MethodPost, ui.NewTransferPath, v)
		if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=posted") || (first != "" && r.location() != first) {
			t.Fatalf("%s: got %d to %q, want 303 to the one transfer", try, r.status, r.location())
		}
	}
	inventoried(t, "POST /asset-transfers/new", rec.take())
	if got := assetRetCount(t, d.f, "transfer", d.mill); got != "1 posted, 0 reversed" {
		t.Errorf("the transfer sent twice: got %s, want one transfer", got)
	}
	moved := b.get(r.location())
	holds(t, "the transfer", moved.page(t).mainText(), "To other centers", "1000", "2000", "Period 8 of 2026")
	inventoried(t, "GET /asset-transfers/{id}", rec.take())
	weigh(t, "the transfer", moved)
	assetRetReversed(t, b, moved, "transfer")
	inventoried(t, "POST /asset-transfers/{id}/reverse", rec.take())
	if got := assetRetCount(t, d.f, "transfer", d.mill); got != "0 posted, 1 reversed" {
		t.Errorf("the transfer reversed: got %s, want it reversed", got)
	}
}
