package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of finance's fixed-asset forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16: the form ledger): assets, their acquisitions,
// impairments, retirements and transfers with the reversals, the
// depreciation run, and leases with their runs, each form filled in as
// its page draws it, sent wrong once and then right, its result read on
// the list, on the detail page (or the audit history) and through the
// API. A form that is a button alone has its refusal waived
// (formledger_test.go's waived).

// apiList is the named fields of each item of the API's list at path, as
// who reads it, "name=value" joined by spaces, the items sorted and
// joined by commas.
func apiList(t *testing.T, s stack, who pgtest.Actor, path string, names ...string) string {
	t.Helper()
	var out []string
	for _, it := range apiItems(t, s, who, path) {
		parts := make([]string, 0, len(names))
		for _, n := range names {
			parts = append(parts, fmt.Sprintf("%s=%v", n, it[n]))
		}
		out = append(out, strings.Join(parts, " "))
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// TestRoundTripsOfAssetPostings: the remaining 200.00 of the clearing
// line acquired onto the lathe in part (refused first for an amount that
// is no number), that acquisition reversed with its reason (refused
// without one), and the lathe impaired (refused first for an amount that
// is no number).
func TestRoundTripsOfAssetPostings(t *testing.T) {
	endToEnd(t)
	s := newAssetPosting(t)
	who := s.ten.Human
	s.f.Tenant.Grant(t, "audit.event.read", s.f.Approver)
	v := visiting(t, s.stack)
	co := s.f.DE.String()
	acquisitions := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/asset-acquisitions", "amount", "value_date", "status")
	}
	roundTrip(t, v, trip{route: "POST /asset-acquisitions/new", page: "/asset-acquisitions/new?source=" + s.entry + "%3A1&legal_entity_id=" + co + "&currency=EUR",
		form: "assetpost-acq-form",
		wrong: map[string]string{"asset_number": s.number, "amount": "150,00.0", "value_date": "2026-05-12", "posting_date": "2026-05-12",
			"text": "Tooling for the lathe"}, field: "amount", right: map[string]string{"amount": "150.00"},
		read: acquisitions, want: "amount=map[amount:1000.00 currency:EUR] value_date=2026-05-10 status=posted,amount=map[amount:150.00 currency:EUR] value_date=2026-05-12 status=posted",
		done:  "The acquisition is posted",
		shown: []string{"150.00", "2026-05-12"}, list: "/asset-acquisitions", listed: []string{"150.00"}})

	var acq string
	for _, a := range apiItems(t, s.stack, who, "/v1/asset-acquisitions") {
		if fmt.Sprint(a["id"]) != s.acq {
			acq = fmt.Sprint(a["id"])
		}
	}
	if acq == "" {
		t.Fatal("no acquisition but the fixture's after the form's")
	}
	page := "/asset-acquisitions/" + acq
	roundTrip(t, v, trip{route: "POST /asset-acquisitions/{id}/reverse", page: page, form: "assetpost-reverse",
		wrong: map[string]string{"reason": "", "posting_date": "2026-05-20"}, field: "reason", right: map[string]string{"reason": "Tooling belongs to the press"},
		read: acquisitions, want: "amount=map[amount:1000.00 currency:EUR] value_date=2026-05-10 status=posted,amount=map[amount:150.00 currency:EUR] value_date=2026-05-12 status=reversed",
		done:   "The acquisition is reversed in every ledger",
		detail: auditOf(uuid.MustParse(acq)), shown: []string{"Tooling belongs to the press"}, list: "/asset-acquisitions?status=reversed", listed: []string{"150.00"}})

	impairments := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/asset-impairments", "kind", "amount")
	}
	imp := "/asset-impairments/new?asset=" + s.asset
	roundTrip(t, v, trip{route: "POST /asset-impairments/new", page: imp, form: "assetpost-imp-form",
		wrong: map[string]string{"amount": "forty", "text": "Water damage after the storm"},
		field: "amount", right: map[string]string{"amount": "40.00"},
		read: impairments, want: "kind=loss amount=map[amount:100.00 currency:EUR],kind=loss amount=map[amount:40.00 currency:EUR]", done: "The impairment is posted.",
		shown: []string{"40.00", "Water damage after the storm"}, list: "/asset-impairments", listed: []string{"40.00"}})
}

// TestRoundTripsOfAssetRetirements: the press's sale of half reversed
// and the mill's transfer reversed, each with its reason (refused without
// one); then a quarter of the press sold (refused first for a share above
// 100 per cent) and the mill moved to cost center 2000 again (refused
// first for a posting date that is none).
func TestRoundTripsOfAssetRetirements(t *testing.T) {
	endToEnd(t)
	s := newAssetRetiring(t)
	who := s.ten.Human
	s.ten.Grant(t, "audit.event.read", who)
	v := visiting(t, s.stack)
	retirements := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/asset-retirements", "share_percent", "posting_date", "status", "text")
	}
	transfers := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/asset-transfers", "kind", "posting_date", "status")
	}
	retirement := "/asset-retirements/" + s.retirement.String()
	roundTrip(t, v, trip{route: "POST /asset-retirements/{id}/reverse", page: retirement, form: "assetret-reverse",
		wrong: map[string]string{"reason": "", "posting_date": "2026-07-20"}, field: "reason", right: map[string]string{"reason": "Buyer cancelled the purchase"},
		read: retirements, want: "share_percent=50 posting_date=2026-07-15 status=reversed text=Half the press sold", done: "It is reversed",
		detail: auditOf(s.retirement), shown: []string{"Buyer cancelled the purchase"}, list: "/asset-retirements?status=reversed", listed: []string{"700.00"}})
	transfer := "/asset-transfers/" + s.transfer.String()
	roundTrip(t, v, trip{route: "POST /asset-transfers/{id}/reverse", page: transfer, form: "assetret-reverse",
		wrong: map[string]string{"reason": "", "posting_date": "2026-08-20"}, field: "reason", right: map[string]string{"reason": "Showroom move postponed"},
		read: transfers, want: "kind=center posting_date=2026-08-10 status=reversed", done: "It is reversed",
		detail: auditOf(s.transfer), shown: []string{"Showroom move postponed"}, list: "/asset-transfers?status=reversed", listed: []string{"2026-08-10"}})

	roundTrip(t, v, trip{route: "POST /asset-retirements/new", page: "/asset-retirements/new?asset=" + s.press.String(), form: "assetret-form",
		wrong: map[string]string{"proceeds": "480.00", "share_percent": "150", "posting_date": "2026-09-15", "text": "A quarter sold to Weber KG"},
		field: "share_percent", right: map[string]string{"share_percent": "25"},
		read: retirements, want: "share_percent=25 posting_date=2026-09-15 status=posted text=A quarter sold to Weber KG,share_percent=50 posting_date=2026-07-15 status=reversed text=Half the press sold",
		done:  "It is posted",
		shown: []string{"A quarter sold to Weber KG", "480.00"}, list: "/asset-retirements?status=posted", listed: []string{"480.00"}})
	roundTrip(t, v, trip{route: "POST /asset-transfers/new", page: "/asset-transfers/new?asset=" + s.mill.String(), form: "assetret-form",
		wrong: map[string]string{"cost_center": "2000", "posting_date": "20.09.2026", "text": "Moved to the sales showroom"}, field: "posting_date",
		right: map[string]string{"posting_date": "2026-09-20"},
		read:  transfers, want: "kind=center posting_date=2026-08-10 status=reversed,kind=center posting_date=2026-09-20 status=posted", done: "It is posted",
		shown: []string{"2026-09-20", "2000"}, list: "/asset-transfers?status=posted", listed: []string{"2026-09-20"}})
}

// TestRoundTripsOfFixedAssets: a new asset created (refused first without
// a description), the lathe's description and useful life changed
// (refused first for a life that is no number) and, still planned, the
// lathe cancelled (a button).
func TestRoundTripsOfFixedAssets(t *testing.T) {
	endToEnd(t)
	s := newFixedAssets(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	assets := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/assets?page_size=100", "description", "status")
	}
	var company string
	for _, c := range apiItems(t, s.stack, who, "/v1/legal-entities") {
		if c["code"] == "2000" {
			company = fmt.Sprint(c["id"])
		}
	}
	if company == "" {
		t.Fatal("no company 2000")
	}
	roundTrip(t, v, trip{route: "POST /fixed-assets/new", page: "/fixed-assets/new", form: "fixedasset-new",
		wrong: map[string]string{"legal_entity_id": company, "class_code": "MACHINES", "description": ""}, field: "description",
		right: map[string]string{"description": "Milling machine KX-5"},
		read:  assets, want: "description=Lathe status=planned,description=Milling machine KX-5 status=planned,description=Press status=active", done: "The asset is created.",
		shown: []string{"Milling machine KX-5"}, list: "/fixed-assets?status=planned"})

	lathe := strings.TrimPrefix(s.lathe, "/fixed-assets/")
	held := func(t *testing.T) string {
		t.Helper()
		code, a := apiRead(t, s.stack, who, "/v1/assets/"+lathe)
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		terms, _ := a["terms"].([]any) // an asset without terms holds none
		out := []string{fmt.Sprintf("%v %v", a["description"], a["status"])}
		for _, raw := range terms {
			if term, ok := raw.(map[string]any); ok {
				out = append(out, fmt.Sprintf("%v %v", term["ledger_code"], term["useful_life_months"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /fixed-assets/{id}/edit", page: s.lathe + "/edit", form: "fixedasset-form",
		wrong: map[string]string{"description": "Lathe, refurbished", "life_1": "eighty"}, field: "life_1", right: map[string]string{"life_1": "84"},
		read: held, want: "Lathe, refurbished planned,0L 84", done: "The asset is changed.",
		shown: []string{"Lathe, refurbished", "84"}, list: "/fixed-assets?status=planned", listed: []string{"Lathe, refurbished"}})
	roundTrip(t, v, trip{route: "POST /fixed-assets/{id}/cancel", page: s.lathe, form: "fixedasset-cancel",
		read: held, want: "Lathe, refurbished cancelled,0L 84", done: "The asset is cancelled.",
		shown: []string{"Lathe, refurbished"}, list: "/fixed-assets?status=cancelled", listed: []string{"Lathe, refurbished"}})
}

// TestRoundTripsOfLeases: a new contract entered (refused first for a
// term that is no number), the draft corrected with its reason (refused
// first for a payment that is no amount) and activated (a button), and
// February's lease run posted (refused first for a period that is none).
func TestRoundTripsOfLeases(t *testing.T) {
	endToEnd(t)
	s := newLeases(t)
	who := s.ten.Human
	// The lessor is typed by its supplier number, which the form looks up;
	// a correction's reason is read on the contract's audit history.
	s.ten.Grant(t, "partner.supplier.read", who)
	s.ten.Grant(t, "audit.event.read", who)
	v := visiting(t, s.stack)
	// Each contract as the API holds it, named for what it is (the
	// fixture's active one, its draft, the one the form enters): a
	// contract is numbered in the range of the fiscal year of the
	// company's day, which the calendar decides (documentNumber).
	active, draft := strings.TrimPrefix(s.active, "/leases/"), strings.TrimPrefix(s.draft, "/leases/")
	names := map[string]string{active: "active", draft: "draft"}
	contracts := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/lease-contracts?page_size=100") {
			name := names[fmt.Sprint(c["id"])]
			if name == "" {
				name = "entered"
			}
			out = append(out, fmt.Sprintf("%s: term_months=%v payment_amount=%v status=%v", name, c["term_months"], c["payment_amount"], c["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	lc0 := "active: term_months=36 payment_amount=map[amount:1000.00 currency:EUR] status=active"
	lc2 := "entered: term_months=24 payment_amount=map[amount:2450.00 currency:EUR] status=draft"
	roundTrip(t, v, trip{route: "POST /leases/new", page: "/leases/new", form: "lease-form",
		wrong: map[string]string{"legal_entity_id": s.company, "lessor": "BP90000001", "commencement_date": "2026-03-01", "term_months": "two years",
			"payment_amount": "2450.00", "annual_discount_rate_percent": "5", "cost_center": "CC-LEASE"}, field: "term_months",
		right: map[string]string{"term_months": "24"},
		read:  contracts, want: lc0 + ",draft: term_months=36 payment_amount=map[amount:1000.00 currency:EUR] status=draft," + lc2,
		done:  "The lease contract is entered as a draft.",
		shown: []string{"2,450.00"}, list: "/leases?status=draft", listed: []string{"2,450.00"}})
	for _, c := range apiItems(t, s.stack, who, "/v1/lease-contracts?page_size=100") {
		if id := fmt.Sprint(c["id"]); names[id] == "" {
			shows(t, v.get("/leases?status=draft"), documentNumber(t, s.stack, who, "/v1/lease-contracts/"+id))
		}
	}

	draftNumber := documentNumber(t, s.stack, who, "/v1/lease-contracts/"+draft)
	roundTrip(t, v, trip{route: "POST /leases/{id}/edit", page: s.draft + "/edit", form: "lease-form",
		wrong: map[string]string{"payment_amount": "eleven hundred", "reason": "Rent indexed from March"}, field: "payment_amount",
		right: map[string]string{"payment_amount": "1100.00"},
		read:  contracts, want: lc0 + ",draft: term_months=36 payment_amount=map[amount:1100.00 currency:EUR] status=draft," + lc2,
		done:   "The contract is corrected.",
		detail: auditOf(uuid.MustParse(draft)), shown: []string{"Rent indexed from March"},
		list: "/leases?status=draft", listed: []string{"1,100.00"}})
	roundTrip(t, v, trip{route: "POST /leases/{id}/activate", page: s.draft, form: "lease-activate",
		read: contracts, want: lc0 + ",draft: term_months=36 payment_amount=map[amount:1100.00 currency:EUR] status=active," + lc2,
		done: "The contract is active: its activation is posted.",
		list: "/leases?status=active", listed: []string{draftNumber}})

	runs := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/lease-runs?page_size=100", "fiscal_year", "fiscal_period", "contract_count")
	}
	roundTrip(t, v, trip{route: "POST /lease-runs/new", page: "/lease-runs/new?legal_entity_id=" + s.company, form: "lease-run-form",
		wrong: map[string]string{"fiscal_year": "2026", "period": "Feb"}, field: "period", right: map[string]string{"period": "2"},
		read: runs, want: "fiscal_year=2026 fiscal_period=1 contract_count=1,fiscal_year=2026 fiscal_period=2 contract_count=2", done: "The lease run is posted.",
		shown: []string{"2026-02-28"}, list: "/lease-runs", listed: []string{"2026-02-28"}})
}

// TestRoundTripsOfADepreciationRun: February's run started from its
// preview (a button: the preview's filter takes what is typed), the
// run's operation queued for the workflow.
func TestRoundTripsOfADepreciationRun(t *testing.T) {
	endToEnd(t)
	s := newDepreciating(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	runs := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/depreciation-runs?page_size=100", "fiscal_year", "period", "status")
	}
	roundTrip(t, v, trip{route: "POST /depreciation-runs/new", page: "/depreciation-runs/new?legal_entity_id=" + s.f.DE.String() + "&fiscal_year=2026&period=2",
		form: "deprrun-start", read: runs, want: "fiscal_year=2026 period=1 status=posted,fiscal_year=2026 period=2 status=queued", done: "The depreciation run is started.",
		list: "/depreciation-runs", listed: []string{"Period 2 of 2026"}})
}
