package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of finance's payables forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16: the form ledger): suppliers, supplier invoices and
// payment runs, each form filled in as its page draws it, sent wrong once
// and then right, its result read on the list, on the detail page and
// through the API. A form that is a button alone has its refusal waived
// (formledger_test.go's waived).

// grant gives who permissions besides the stack's own, through a role of
// their own (once per tenant): the audit history's (audit.event.read),
// where the reasons and comments a document's page does not show are read
// back, as an auditor's would be, or one a step of the setup needs.
func grant(t *testing.T, ten pgtest.Tenant, who pgtest.Actor, permissions ...string) {
	t.Helper()
	role := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, 'granted', 'Granted', 'active', $3, $3)`,
		ten.ID, role, ten.Human.ID)
	for _, p := range permissions {
		pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $4)`, ten.ID, role, p, ten.Human.ID)
	}
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by) VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`,
		ten.ID, who.ID, role)
}

// apiSend is the API's answer to a write of body to path at the version
// ifMatch ("": none), as who, with a token of the stack's own provider
// (the fixture's no longer signs the tenant's people in once the stack is
// built): what the test sets up through the API after the stack is
// built. It fails unless the API answers code.
func apiSend(t *testing.T, s stack, who pgtest.Actor, code int, path, body, ifMatch string) map[string]any {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+s.is.TokenFor(t, authntest.User{Tenant: s.ten.ID, Subject: who.Subject}, uuid.NewString()))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	rec := httptest.NewRecorder()
	s.api.Handler.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("POST %s: %v in %s", path, err, rec.Body)
		}
	}
	if rec.Code != code {
		t.Fatalf("POST %s: got %d %v, want %d", path, rec.Code, out, code)
	}
	return out
}

// versionOf is the ETag of the API's resource at path, as who reads it.
func versionOf(t *testing.T, s stack, who pgtest.Actor, path string) string {
	t.Helper()
	code, body := apiRead(t, s, who, path)
	if code != http.StatusOK {
		t.Fatalf("GET %s: got %d %v, want 200", path, code, body)
	}
	return fmt.Sprintf(`"%v"`, body["version"])
}

// auditOf is the audit history's page of a document.
func auditOf(id fmt.Stringer) string { return "/reports/audit?object_id=" + id.String() }

// companyOf is the id of the stack's company of the code.
func companyOf(t *testing.T, s stack, code string) string {
	t.Helper()
	for _, e := range apiItems(t, s, s.ten.Human, "/v1/legal-entities?page_size=100") {
		if e["code"] == code {
			return fmt.Sprint(e["id"])
		}
	}
	t.Fatalf("no company %s", code)
	return ""
}

// TestRoundTripsOfSuppliers: a new supplier requested (refused first for
// a reconciliation account the chart does not hold) and a blocked
// supplier's unblocking requested with its reason (refused without one).
func TestRoundTripsOfSuppliers(t *testing.T) {
	endToEnd(t)
	s := newSuppliers(t, true)
	v := visiting(t, s.stack)
	tyrell := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/business-partners?page_size=100") {
			if p["name"] == "Tyrell Corporation" {
				out = append(out, fmt.Sprint(p["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /suppliers/new", page: "/suppliers/new", form: "supplier-form",
		wrong: map[string]string{"name": "Tyrell Corporation", "legal_entity_id": s.f.DE.String(), "reconciliation_account": "999999",
			"payment_term_code": "NT30", "country_code": "DE", "reason": "Onboarding"},
		field: "reconciliation_account", right: map[string]string{"reconciliation_account": "211000"},
		read: tyrell, want: "pending", done: "The supplier was requested.",
		list: "/suppliers?status=pending", shown: []string{"Tyrell Corporation"}})

	vendor := supplierPage(s, true)
	// The unblocking waits for approval: the partner stays blocked, and a
	// change of kind unblock holds the reason.
	held := func(t *testing.T) string {
		t.Helper()
		out := []string{apiFields(t, s.stack, s.ten.Human, "/v1/business-partners/"+s.f.Vendor.String(), "status")}
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/partner-changes?partner_id="+s.f.Vendor.String()) {
			out = append(out, fmt.Sprintf("%v %v %v", c["kind"], c["status"], c["reason"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/unblock", page: vendor, form: "supplier-unblock",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Cleared by the bank"},
		read: held, want: "status=blocked,block applied Fraud alert,unblock pending Cleared by the bank", done: "The unblocking was requested.",
		list: "/suppliers?status=blocked", detail: vendor, shown: []string{"Cleared by the bank"}, listed: []string{"BP90000002"}})
}

// TestRoundTripsOfInvoices: a parked invoice on an order matched (a
// button), held with its reason (refused without one), released with a
// comment (refused for one too long), posted on a date (refused for a
// date that is none) and reversed with its reason; another's figures
// changed (refused for an amount that is no number) and a third
// cancelled with its reason; and an agent's recommendation decided
// (refused for a comment too long).
func TestRoundTripsOfInvoices(t *testing.T) {
	endToEnd(t)
	s := newInvoices(t)
	v := visiting(t, s.stack)
	clean := invoicePath(s.clean)
	grant(t, s.f.Tenant, s.f.Approver, "audit.event.read")
	held := func(id fmt.Stringer, names ...string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.ten.Human, "/v1/supplier-invoices/"+id.String(), names...)
		}
	}
	state := held(s.clean, "status", "hold_reason", "version")
	roundTrip(t, v, trip{route: "POST /invoices/{id}/hold", page: clean, form: "act-hold",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Waiting for the supplier's price list"},
		read: state, want: "status=on_hold hold_reason=Waiting for the supplier's price list version=2", done: "The invoice is on hold.",
		list: "/invoices?status=on_hold", shown: []string{"Waiting for the supplier's price list"}, listed: []string{"INV-1"}})
	roundTrip(t, v, trip{route: "POST /invoices/{id}/release", page: clean, form: "act-release",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "Price list received"},
		read: state, want: "status=parked hold_reason=<nil> version=3", done: "The invoice is released from hold.",
		detail: auditOf(s.clean), shown: []string{"Price list received"}, list: "/invoices?status=parked", listed: []string{"INV-1"}})
	matches := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("matches=%d", len(apiItems(t, s.stack, s.ten.Human, "/v1/supplier-invoices/"+s.clean.String()+"/match-results")))
	}
	roundTrip(t, v, trip{route: "POST /invoices/{id}/match", page: clean, form: "act-match",
		read: matches, want: "matches=1", done: "The latest match is clean",
		list: "/invoices?status=parked", shown: []string{"Matched by"}, listed: []string{"INV-1"}})
	roundTrip(t, v, trip{route: "POST /invoices/{id}/post", page: clean, form: "act-post",
		wrong: map[string]string{"date": "31.03.2026"}, field: "date", right: map[string]string{"date": "2026-03-31"},
		read: held(s.clean, "status", "posting_date"), want: "status=posted posting_date=2026-03-31", done: "The invoice is posted.",
		list: "/invoices?status=posted", shown: []string{"2026-03-31"}, listed: []string{"INV-1"}})
	// The reversal is posted on the date typed.
	reversal := func(t *testing.T) string {
		t.Helper()
		code, inv := apiRead(t, s.stack, s.ten.Human, "/v1/supplier-invoices/"+s.clean.String())
		entry, ok := inv["reversal_entry_id"].(string)
		if code != 200 || !ok {
			return fmt.Sprintf("status=%v", inv["status"])
		}
		return fmt.Sprintf("status=%v ", inv["status"]) + apiFields(t, s.stack, s.ten.Human, "/v1/journal-entries/"+entry, "posting_date")
	}
	roundTrip(t, v, trip{route: "POST /invoices/{id}/reverse", page: clean, form: "act-reverse",
		wrong: map[string]string{"comment": "", "date": "2026-04-02"}, field: "comment", right: map[string]string{"comment": "Booked to the wrong supplier"},
		read: reversal, want: "status=reversed posting_date=2026-04-02", done: "The posting is reversed.",
		detail: auditOf(s.clean), shown: []string{"Booked to the wrong supplier"},
		list: "/invoices?status=reversed", listed: []string{"INV-1"}})

	edit := invoicePath(s.taxWrong) + "/edit"
	// The supplier's reference and figures as no other invoice of the
	// stack holds them, so the list shows what the form wrote.
	roundTrip(t, v, trip{route: "POST /invoices/{id}/edit", page: edit, form: edit, press: "invoice-send-button",
		wrong: map[string]string{"supplier_reference": "W-2-R", "tax_amount": "19.00.0", "gross_amount": "119.00"}, field: "tax_amount",
		right: map[string]string{"tax_amount": "19.00"},
		read:  held(s.taxWrong, "supplier_reference", "gross_amount", "tax_amount"),
		want:  "supplier_reference=W-2-R gross_amount=map[amount:119.00 currency:EUR] tax_amount=map[amount:19.00 currency:EUR]",
		done:  "The invoice is changed.", list: "/invoices?status=parked", shown: []string{"W-2-R", "119.00"}, listed: []string{"W-2-R"}})

	captured := invoicePath(s.captured)
	roundTrip(t, v, trip{route: "POST /invoices/{id}/cancel", page: captured, form: "act-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Sent twice by the supplier"},
		read: held(s.captured, "status"), want: "status=cancelled", done: "The invoice is cancelled.",
		detail: auditOf(s.captured), shown: []string{"Sent twice by the supplier"}, list: "/invoices?status=cancelled", listed: []string{"C-1"}})

	decided := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/recommendations/"+s.rec.String(), "outcome")
	}
	variance := invoicePath(s.variance)
	roundTrip(t, v, trip{route: "POST /invoices/{id}/recommendations/{rec}/decide", page: variance, form: variance + "/recommendations/" + s.rec.String() + "/decide",
		wrong: map[string]string{"outcome": "accepted", "comment": strings.Repeat("x", 2001)}, field: "comment",
		right: map[string]string{"comment": "Approved as the agent advised"},
		read:  decided, want: "outcome=accepted", done: "Your decision on the recommendation is recorded.",
		detail: auditOf(s.rec), shown: []string{"accepted", "Approved as the agent advised"}, list: "/invoices?status=on_hold", listed: []string{"INV-X"}})
}

// TestRoundTripsOfDownPayments: a paid down payment cleared against the
// supplier's final invoice, its box ticked (refused first for a date
// that is none, the box kept); the transfer entry it posts is listed on
// its date.
func TestRoundTripsOfDownPayments(t *testing.T) {
	endToEnd(t)
	s := newDownPayments(t)
	v := visiting(t, s.stack)
	requests := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/down-payment-requests?page_size=100") {
			out = append(out, fmt.Sprintf("%v %v", r["amount"], r["status"]))
		}
		return strings.Join(out, ",")
	}
	box := func(e ledger.Entry) string { return fmt.Sprintf("%d:%s:1", e.FiscalYear, e.ID) }
	page := invoicePath(s.invoice) + "/down-payments"
	roundTrip(t, v, trip{route: "POST /invoices/{id}/down-payments", page: page, form: page,
		wrong: map[string]string{"down_payment": box(s.small), "date": "20.03.2026"}, field: "date", right: map[string]string{"date": "2026-03-20"},
		read: requests, want: "map[amount:119.00 currency:EUR] cleared,map[amount:238.00 currency:EUR] paid", done: "The down payments are cleared against the invoice.",
		detail: "/journal/entries?legal_entity_id=" + companyOf(t, s.stack, "2000"), shown: []string{"2026-03-20", "119.00"},
		list: "/invoices?status=posted", listed: []string{"FIN-1"}})
}

// TestRoundTripsOfACapture: an invoice captured from its document, the
// file chosen with the form (refused at the file's field when none is),
// read by the extractor and entered as a parked invoice for a person to
// check.
func TestRoundTripsOfACapture(t *testing.T) {
	endToEnd(t)
	s := newCaptures(t)
	v := visiting(t, s.stack)
	scans := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, inv := range apiItems(t, s.stack, s.ten.Human, "/v1/supplier-invoices?page_size=100") {
			if inv["supplier_reference"] == "SCAN-7" {
				out = append(out, fmt.Sprintf("%v %v", inv["status"], inv["source"]))
			}
		}
		return strings.Join(out, ",")
	}
	document := upload{name: "invoice.pdf", contentType: "application/pdf", content: []byte("%PDF-1.7\n% the supplier's scanned invoice\n")}
	roundTrip(t, v, trip{route: "POST /invoices/capture", page: "/invoices/capture", form: "/invoices/capture",
		wrong: map[string]string{"legal_entity_id": s.f.DE.String()}, field: "file", right: map[string]string{}, files: map[string]upload{"file": document},
		read: scans, want: "parked capture", done: "SCAN-7",
		list: "/invoices?status=parked", shown: []string{"SCAN-7", "142.80"}})
}

// TestRoundTripsOfPaymentRuns: the releaser's decisions on payment runs.
// A proposal still waiting is cancelled from its progress (a button); a
// proposed run rejected with its reason (refused without one); the
// supplier's items proposed again and that run released with a comment
// (refused for one too long); and a released run's bank file sent to the
// bank (a button).
func TestRoundTripsOfPaymentRuns(t *testing.T) {
	endToEnd(t)
	s := newRuns(t, "")
	grant(t, s.f.Tenant, s.f.Approver, "audit.event.read")
	v := visiting(t, s.stack)
	status := func(id fmt.Stringer) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.ten.Human, "/v1/payment-runs/"+id.String(), "status")
		}
	}
	// Each run's number, as the lists show it.
	number := func(id fmt.Stringer) string {
		return strings.TrimPrefix(apiFields(t, s.stack, s.ten.Human, "/v1/payment-runs/"+id.String(), "document_number"), "document_number=")
	}
	// The proposal's operation is cancelled; the run it was building stays
	// as the operation left it.
	queued := runPage(s.queued)
	operation := strings.TrimPrefix(apiFields(t, s.stack, s.ten.Human, "/v1/payment-runs/"+s.queued.String(), "operation_id"), "operation_id=")
	cancelled := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/operations/"+operation, "status")
	}
	roundTrip(t, v, trip{route: "POST /payments/{id}/cancel", page: queued + "/progress", form: queued + "/cancel",
		read: cancelled, want: "status=cancelled", done: "The operation is cancelled.",
		detail: queued + "/progress", shown: []string{"Cancelled"}, list: "/payments?status=proposing", listed: []string{number(s.queued)}})

	proposed := runPage(s.proposed)
	roundTrip(t, v, trip{route: "POST /payments/{id}/reject", page: proposed, form: "run-reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Wrong house bank"},
		read: status(s.proposed), want: "status=rejected", done: "The run is rejected.",
		detail: auditOf(s.proposed), shown: []string{"Wrong house bank"}, list: "/payments?status=rejected", listed: []string{number(s.proposed)}})

	op := apiSend(t, s.stack, s.proposer, http.StatusAccepted, "/v1/payment-runs:propose", fmt.Sprintf(`{"legal_entity_id": %q, "house_bank_id": %q,
		"run_date": "2026-04-20", "due_by": "2026-04-20"}`, s.f.DE, s.f.HouseBank(t)), "")
	fixture.RunProposals(t)
	again := uuid.MustParse(strings.TrimPrefix(fmt.Sprint(op["resource"]), "/v1/payment-runs/"))
	roundTrip(t, v, trip{route: "POST /payments/{id}/release", page: runPage(again), form: "run-release",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "Checked against the bank's balance"},
		read: status(again), want: "status=releasing", done: "The release has started.",
		detail: auditOf(again), shown: []string{"Checked against the bank's balance"}, list: "/payments?status=releasing", listed: []string{number(again)}})

	files := apiItems(t, s.stack, s.ten.Human, "/v1/bank-files?payment_run_id="+s.released.String())
	if len(files) != 1 {
		t.Fatalf("the released run's bank files: got %d, want 1", len(files))
	}
	file := fmt.Sprint(files[0]["id"])
	sent := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/bank-files/"+file, "status")
	}
	released := runPage(s.released)
	roundTrip(t, v, trip{route: "POST /payments/{id}/transmit", page: released + "/files", form: "file-" + file,
		read: sent, want: "status=to_send", done: "The bank file is queued for the bank.",
		detail: released + "/files", shown: []string{"Queued for the bank"}, list: "/payments?status=released", listed: []string{number(s.released)}})
}

// TestRoundTripsOfAPaymentProposal: a run proposed by its proposer
// (refused first for a run date that is none), and, above its company's
// limit, the second approval of its release asked for again by the
// releaser once the first request was withdrawn (a button).
func TestRoundTripsOfAPaymentProposal(t *testing.T) {
	endToEnd(t)
	s := newRuns(t, "100.00")
	grant(t, s.f.Tenant, s.f.Approver, "workflow.request.cancel")
	s.signInAs(s.proposer)
	v := visiting(t, s.stack)
	proposals := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/payment-runs?page_size=100") {
			out = append(out, fmt.Sprintf("%v %v", r["run_date"], r["due_by"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /payments/propose", page: "/payments", form: "/payments/propose",
		wrong: map[string]string{"legal_entity_id": s.f.DE.String(), "house_bank_id": s.f.HouseBank(t).String(), "run_date": "16 April",
			"due_by": "2026-04-17"}, field: "run_date", right: map[string]string{"run_date": "2026-04-16"},
		read: proposals, want: "2026-04-16 2026-04-17", done: "The run is being proposed.",
		shown: []string{"2026-04-16", "2026-04-17"}, list: "/payments?status=proposing", listed: []string{"2026-04-16"}})
	fixture.RunProposals(t)

	// The releaser's release needs a second approval; asked for, then
	// withdrawn, it may be asked for again.
	runs := apiItems(t, s.stack, s.ten.Human, "/v1/payment-runs?page_size=100")
	if len(runs) != 1 {
		t.Fatalf("the runs proposed: got %d, want 1", len(runs))
	}
	run := fmt.Sprint(runs[0]["id"])
	path := "/v1/payment-runs/" + run
	apiSend(t, s.stack, s.f.Approver, http.StatusConflict, path+":release", "", versionOf(t, s.stack, s.f.Approver, path))
	apiSend(t, s.stack, s.f.Approver, http.StatusOK, path+":submit", "", versionOf(t, s.stack, s.f.Approver, path))
	approval := func(t *testing.T) map[string]any {
		t.Helper()
		_, body := apiRead(t, s.stack, s.f.Approver, path)
		a, _ := body["release_approval"].(map[string]any) // a run without one holds none
		return a
	}
	request := "/v1/approval-requests/" + fmt.Sprint(approval(t)["request_id"])
	apiSend(t, s.stack, s.f.Approver, http.StatusOK, request+":cancel", `{"comment": "The total is wrong"}`, versionOf(t, s.stack, s.f.Approver, request))
	asked := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.f.Approver, "/v1/approval-requests?object_id="+run) {
			out = append(out, fmt.Sprint(r["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	s.signInAs(s.f.Approver)
	v = visiting(t, s.stack)
	roundTrip(t, v, trip{route: "POST /payments/{id}/submit", page: "/payments/" + run, form: "run-submit",
		read: asked, want: "cancelled,pending", done: "The second approval is asked for.",
		shown: []string{"Waiting for approval"}, list: "/approvals?view=mine&status=pending", listed: []string{"Payment run release", "119.00"}})
}
