package leases_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// correct corrects the contract at the version and returns it with its
// ETag.
func (e env) correct(t *testing.T, id, version string, body map[string]any) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "PATCH", contracts+"/"+id, mustJSON(t, body), version)
}

// auditDetail is the detail of the contract's last audit record of the
// action.
func (e env) auditDetail(t *testing.T, id, action string) map[string]any {
	t.Helper()
	var raw []byte
	pgtest.Scan(t, `SELECT detail FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = $3 ORDER BY occurred_at DESC LIMIT 1`,
		[]any{e.Tenant.ID, id, action}, &raw)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestCorrectDraft (V092; ADR-0073 §10): a draft's rate is corrected
// without writing its payments again; its term, payment and timing are
// corrected with the payments written again as a new revision, the
// earlier ones kept and no longer read; each correction moves the
// version, is audited with the fields before and the reason, and is
// published with the names of the fields corrected and never the reason.
// The activation then posts the corrected schedule.
func TestCorrectDraft(t *testing.T) {
	e := setup(t)
	c := e.create(t, office)
	id := c["id"].(string)
	got, tag := e.correct(t, id, `"1"`, map[string]any{"annual_discount_rate_percent": "5.5"})
	fields(t, got, map[string]any{"version": float64(2), "annual_discount_rate_percent": "5.5", "payment_count": float64(36), "status": "draft"})
	if tag != `"2"` {
		t.Errorf("ETag: got %s, want \"2\"", tag)
	}
	got, _ = e.correct(t, id, `"2"`, map[string]any{"term_months": 24, "payment_amount": map[string]any{"amount": "900.00", "currency": "EUR"},
		"payment_timing": "arrears", "reason": "Entered from the offer, not the signed contract."})
	fields(t, got, map[string]any{"version": float64(3), "term_months": float64(24), "payment_timing": "arrears", "payment_count": float64(24),
		"end_date": "2027-12-31", "document_number": c["document_number"]})
	if got, want := amount(t, got, "total_payments"), "21600.00 EUR"; got != want {
		t.Errorf("total_payments: got %s, want %s", got, want)
	}
	payments := rows(t, got, "payments")
	if got, want := fmt.Sprintf("%v %v %v", len(payments), payments[0]["due_date"], payments[23]["due_date"]), "24 2026-01-31 2027-12-31"; got != want {
		t.Errorf("payments: got %s, want %s", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM leases.payment WHERE tenant_id = $1 AND contract_id = $2`, id); n != 60 {
		t.Errorf("payments kept: got %d, want 60 (36 superseded and 24)", n)
	}
	events := e.events(t, id)
	if len(events) != 3 {
		t.Fatalf("events: got %d, want 3", len(events))
	}
	if got, want := fmt.Sprint(events[1]["corrected_fields"], events[2]["corrected_fields"]),
		"[annual_discount_rate_percent] [term_months payment_amount payment_timing]"; got != want {
		t.Errorf("corrected fields: got %s, want %s", got, want)
	}
	if _, ok := events[2]["reason"]; ok {
		t.Error("event: got the reason, want none")
	}
	detail := e.auditDetail(t, id, "leases.contract.correct")
	if got, want := fmt.Sprint(detail["before"], " ", detail["reason"]),
		"map[payment_amount:map[amount:1000.00 currency:EUR] payment_timing:advance term_months:36] Entered from the offer, not the signed contract."; got != want {
		t.Errorf("audit: got %s, want %s", got, want)
	}
	active, _ := e.Must(200, "POST", contracts+"/"+id+":activate", "", `"3"`)
	s := e.schedule(t, id)
	if got, want := fmt.Sprintf("%v %d %s", active["status"], len(rows(t, s, "lines")), amount(t, s, "commencement_payment")), "active 24 0.00 EUR"; got != want {
		t.Errorf("activated: got %s, want %s", got, want)
	}
}

// TestCorrectNothing (V092): a correction sending the values the contract
// has changes nothing: the version stays and nothing is audited.
func TestCorrectNothing(t *testing.T) {
	e := setup(t)
	id := e.create(t, office)["id"].(string)
	got, tag := e.correct(t, id, `"1"`, map[string]any{"annual_discount_rate_percent": "6.000", "term_months": 36, "lessor_id": e.Supplier,
		"payment_amount": map[string]any{"amount": "1000.00", "currency": "EUR"}, "payment_frequency": "monthly", "payment_timing": "advance",
		"commencement_date": "2026-01-01", "cost_center_id": e.center})
	if got, want := fmt.Sprintf("%v %s", got["version"], tag), `1 "1"`; got != want {
		t.Errorf("version: got %s, want %s", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'leases.contract.correct'`); n != 0 {
		t.Errorf("audit records: got %d, want 0", n)
	}
}

// TestCorrectActive (V092; ADR-0073 §10): an active contract's cost center
// and lessor are corrected with a reason; the next run posts on the
// corrected cost center. A figure is refused naming its field, and so is
// a correction without a reason.
func TestCorrectActive(t *testing.T) {
	e := setup(t)
	id := e.create(t, yearly)["id"].(string)
	e.Must(200, "POST", contracts+"/"+id+":activate", "", `"1"`)
	sales := e.CostCenterFrom(t, e.DE, "CC-SALES", "2026-01-01", nil)
	got, _ := e.correct(t, id, `"2"`, map[string]any{"cost_center_id": sales, "lessor_id": e.Vendor, "annual_discount_rate_percent": "10.0",
		"reason": "The space is the sales team's, leased from the vendor."})
	fields(t, got, map[string]any{"version": float64(3), "status": "active", "cost_center_code": "CC-SALES", "lessor_id": e.Vendor.String()})
	events := e.events(t, id)
	fields(t, events[len(events)-1], map[string]any{"status": "active", "status_before": "active", "cost_center_id": sales.String()})
	if got, want := fmt.Sprint(events[len(events)-1]["corrected_fields"]), "[lessor_id cost_center_id]"; got != want {
		t.Errorf("corrected fields: got %s, want %s", got, want)
	}
	run, _ := e.Must(201, "POST", runs, fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 12}`, e.DE), "")
	if got, want := fmt.Sprint(rows(t, run, "postings")[0]["cost_center_code"]), "CC-SALES"; got != want {
		t.Errorf("the run's cost center: got %s, want %s", got, want)
	}
	cases := []struct {
		name  string
		body  map[string]any
		code  string
		field string
	}{
		{"its term", map[string]any{"term_months": 24, "reason": "r"}, "leases.terms_fixed_once_active", "term_months"},
		{"its commencement date", map[string]any{"commencement_date": "2026-02-01", "reason": "r"}, "leases.terms_fixed_once_active", "commencement_date"},
		{"its payment", map[string]any{"payment_amount": map[string]any{"amount": "90.00", "currency": "EUR"}, "reason": "r"},
			"leases.terms_fixed_once_active", "payment_amount"},
		{"its payment in another currency", map[string]any{"payment_amount": map[string]any{"amount": "100.00", "currency": "USD"}, "reason": "r"},
			"leases.terms_fixed_once_active", "payment_amount"},
		{"its frequency", map[string]any{"payment_frequency": "quarterly", "reason": "r"}, "leases.terms_fixed_once_active", "payment_frequency"},
		{"its timing", map[string]any{"payment_timing": "arrears", "reason": "r"}, "leases.terms_fixed_once_active", "payment_timing"},
		{"its rate", map[string]any{"annual_discount_rate_percent": "9", "reason": "r"}, "leases.terms_fixed_once_active", "annual_discount_rate_percent"},
		{"a rate that is no decimal, refused as at entry", map[string]any{"annual_discount_rate_percent": "ten", "reason": "r"}, "leases.invalid_discount_rate",
			"annual_discount_rate_percent"},
		{"a frequency not dividing the term, refused as at entry", map[string]any{"term_months": 10, "payment_frequency": "quarterly", "reason": "r"},
			"leases.frequency_not_dividing_term", "term_months"},
		{"without a reason", map[string]any{"cost_center_id": e.center}, "leases.reason_required", "reason"},
		{"a reason of white space", map[string]any{"cost_center_id": e.center, "reason": " "}, "request.validation_failed", "reason"},
		{"a cost center not in force today", map[string]any{"cost_center_id": e.CostCenterFrom(t, e.DE, "CC-LATER", "2999-01-01", nil), "reason": "r"},
			"leases.cost_center_invalid", "cost_center_id"},
		{"an unknown lessor", map[string]any{"lessor_id": uuid.New(), "reason": "r"}, "leases.lessor_not_usable", "lessor_id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status := 422
			if c.code == "leases.terms_fixed_once_active" {
				status = 409
			}
			got := e.Problem(status, c.code, "PATCH", contracts+"/"+id, mustJSON(t, c.body), `"3"`)
			if got := field(got); got != c.field {
				t.Errorf("field: got %v, want %s", got, c.field)
			}
		})
	}
	t.Run("an amount with three decimals", func(t *testing.T) {
		e.Problem(400, "request.invalid_amount", "PATCH", contracts+"/"+id, `{"payment_amount": {"amount": "1.001", "currency": "EUR"}}`, `"3"`)
	})
	read, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	if got, want := fmt.Sprintf("%v %v", read["version"], read["cost_center_code"]), "3 CC-SALES"; got != want {
		t.Errorf("after the refusals: got %s, want %s", got, want)
	}
	t.Run("its lessor alone", func(t *testing.T) {
		got, _ := e.correct(t, id, `"3"`, map[string]any{"lessor_id": e.Supplier, "reason": "The vendor was entered by mistake."})
		if got, want := fmt.Sprintf("%v %v %v", got["version"], got["lessor_id"], got["cost_center_code"]), fmt.Sprintf("4 %s CC-SALES", e.Supplier); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
}

// TestCorrectDraftRefusals (V092): a draft's corrected terms are refused
// as an entry's are, naming the field; the cost center is judged on a
// corrected commencement date; nothing changes.
func TestCorrectDraftRefusals(t *testing.T) {
	e := setup(t)
	id := e.create(t, office)["id"].(string)
	money := func(a, c string) map[string]any { return map[string]any{"amount": a, "currency": c} }
	cases := []struct {
		name   string
		body   map[string]any
		status int
		code   string
		field  any
	}{
		{"an unknown frequency", map[string]any{"payment_frequency": "weekly"}, 422, "leases.unknown_frequency", "payment_frequency"},
		{"an unknown timing", map[string]any{"payment_timing": "midway"}, 422, "leases.unknown_timing", "payment_timing"},
		{"a term the frequency does not divide", map[string]any{"payment_frequency": "quarterly", "term_months": 10}, 422,
			"leases.frequency_not_dividing_term", "term_months"},
		{"a rate that is no decimal", map[string]any{"annual_discount_rate_percent": "ten"}, 422, "leases.invalid_discount_rate", "annual_discount_rate_percent"},
		{"another currency", map[string]any{"payment_amount": money("10.00", "USD")}, 422, "leases.foreign_currency", "payment_amount.currency"},
		{"a payment of zero", map[string]any{"payment_amount": money("0.00", "EUR")}, 422, "leases.payment_not_positive", "payment_amount.amount"},
		{"an amount with three decimals", map[string]any{"payment_amount": money("1.001", "EUR")}, 400, "request.invalid_amount", "payment_amount.amount"},
		{"payments beyond an amount's range", map[string]any{"payment_amount": money("90000000000000000.00", "EUR")}, 422, "leases.amount_too_large",
			"payment_amount.amount"},
		{"a commencement before the cost center", map[string]any{"commencement_date": "2025-06-01"}, 422, "leases.cost_center_invalid", "cost_center_id"},
		{"another company's cost center", map[string]any{"cost_center_id": e.CostCenterFrom(t, e.US, "CC-US", "2026-01-01", nil)}, 422,
			"leases.cost_center_invalid", "cost_center_id"},
		{"a lessor blocked for posting", map[string]any{"lessor_id": e.blockedVendor(t)}, 422, "leases.lessor_not_usable", "lessor_id"},
		{"the company", map[string]any{"legal_entity_id": e.US}, 400, "request.invalid_body", nil},
		{"a reason of 501 characters", map[string]any{"reason": strings.Repeat("r", 501), "term_months": 12}, 400, "request.invalid_body", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.Problem(c.status, c.code, "PATCH", contracts+"/"+id, mustJSON(t, c.body), `"1"`)
			if got := field(got); got != c.field {
				t.Errorf("field: got %v, want %v", got, c.field)
			}
		})
	}
	t.Run("another version", func(t *testing.T) {
		e.Problem(412, "request.version_mismatch", "PATCH", contracts+"/"+id, `{"term_months": 12}`, `"7"`)
	})
	t.Run("another company's", func(t *testing.T) {
		e.As(e.Reader(t, "uma", e.US)).Problem(404, "request.not_found", "PATCH", contracts+"/"+id, `{"term_months": 12}`, `"1"`)
	})
	read, _ := e.Must(200, "GET", contracts+"/"+id, "", "")
	if got, want := fmt.Sprintf("%v %v", read["version"], read["payment_count"]), "1 36"; got != want {
		t.Errorf("after the refusals: got %s, want %s", got, want)
	}
}

// blockedVendor is the fixture's vendor, blocked for posting in company
// 2000.
func (e env) blockedVendor(t *testing.T) uuid.UUID {
	t.Helper()
	pgtest.Exec(t, `UPDATE partner.supplier_company SET is_posting_blocked = true, version = version + 1 WHERE tenant_id = $1 AND partner_id = $2`,
		e.Tenant.ID, e.Vendor)
	return e.Vendor
}
