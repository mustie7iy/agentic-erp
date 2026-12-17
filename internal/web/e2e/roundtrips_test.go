package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The pattern round trips of the form ledger (PO 2026-12-16, ADR-0052 As
// built 2026-12-16): forms of every kind a screen sends, each filled in
// as the page draws it, sent wrong once and then right, its result read
// on the list, on the detail page and through the API. The lanes that
// round-trip the remaining forms follow them.

// apiItems is a list's items as the API answers path to who, or fails.
func apiItems(t *testing.T, s stack, who pgtest.Actor, path string) []map[string]any {
	t.Helper()
	code, body := apiRead(t, s, who, path)
	if code != http.StatusOK {
		t.Fatalf("GET %s: got %d %v, want 200", path, code, body)
	}
	raw, _ := body["items"].([]any) // a page without items holds none
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// apiFields are the named fields of the API's answer to path, "name=value"
// joined by spaces, or the status when it is not 200.
func apiFields(t *testing.T, s stack, who pgtest.Actor, path string, names ...string) string {
	t.Helper()
	code, body := apiRead(t, s, who, path)
	if code != http.StatusOK {
		return fmt.Sprintf("status=%d", code)
	}
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, fmt.Sprintf("%s=%v", n, body[n]))
	}
	return strings.Join(parts, " ")
}

// TestRoundTripsOfAccess: an administrator's forms of access, a
// separation-of-duties rule (a create) and a permission granted to a role
// (a create under its parent), each sent with a permission no catalogue
// holds and then with one it holds.
func TestRoundTripsOfAccess(t *testing.T) {
	endToEnd(t)
	s := newAccessRoles(t)
	v := visiting(t, s.stack)
	rules := func(t *testing.T) string {
		t.Helper()
		n := 0
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/sod-rules") {
			if r["description"] == "Who posts invoices does not release payments" {
				n++
			}
		}
		return fmt.Sprintf("rules=%d", n)
	}
	roundTrip(t, v, trip{route: "POST /sod-rules/new", page: "/sod-rules/new", form: "sodrule-form",
		wrong: map[string]string{"permission_a": "no.such.permission", "permission_b": "payments.run.release", "description": "Who posts invoices does not release payments"},
		field: "permission_a", right: map[string]string{"permission_a": "payables.invoice.post"},
		read: rules, want: "rules=1", done: "Who posts invoices does not release payments",
		list: "/sod-rules", shown: []string{"payables.invoice.post", "payments.run.release"}})

	grants := func(t *testing.T) string {
		t.Helper()
		var codes []string
		for _, g := range apiItems(t, s.stack, s.ten.Human, "/v1/roles/"+s.role+"/permissions") {
			codes = append(codes, fmt.Sprint(g["permission_code"]))
		}
		return strings.Join(codes, ",")
	}
	roundTrip(t, v, trip{route: "POST /roles/{id}/permissions/new", page: "/roles/" + s.role + "/permissions/new", form: "accessrole-grant-form",
		wrong: map[string]string{"permission_code": "no.such.permission"}, field: "permission_code",
		right: map[string]string{"permission_code": "payables.invoice.read"},
		read:  grants, want: "grc.risk.read,payables.invoice.read", done: "payables.invoice.read",
		list: "/roles", detail: "/roles/" + s.role, shown: []string{"Payables clerk"}})
}

// TestRoundTripsOfASupplier: a supplier blocked from its page, an action
// with the reason a person types (refused without one).
func TestRoundTripsOfASupplier(t *testing.T) {
	endToEnd(t)
	s := newSuppliers(t, false)
	v := visiting(t, s.stack)
	vendor := supplierPage(s, true)
	status := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/business-partners/"+s.f.Vendor.String(), "status", "version")
	}
	name := apiFields(t, s.stack, s.ten.Human, "/v1/business-partners/"+s.f.Vendor.String(), "name")
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/block", page: vendor, form: "supplier-block",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Fraud alert"},
		read: status, want: "status=blocked version=2", done: "The supplier is blocked.",
		list: "/suppliers?status=blocked", detail: vendor, shown: []string{strings.TrimPrefix(name, "name=")}})
}

// TestRoundTripsOfCostCenters: a new cost center requested (a create that
// waits for a controller's approval) and a center's texts changed (an
// edit carrying the version the form was opened at).
func TestRoundTripsOfCostCenters(t *testing.T) {
	endToEnd(t)
	c := newCostCenters(t)
	v := visiting(t, c.stack)
	lab := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, cc := range apiItems(t, c.stack, c.ten.Human, "/v1/cost-centers?code=4000&status=pending") {
			if cc["code"] == "4000" {
				out = append(out, fmt.Sprintf("%v %v", cc["name"], cc["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /cost-centers/new", page: "/cost-centers/new?legal_entity_id=" + c.company, form: "center-form",
		wrong: map[string]string{"code": "4000", "name": "Research", "responsible": "Joe", "category": "LAB", "valid_from": "2026-01-01", "reason": "New lab"},
		field: "category", right: map[string]string{"category": "ADMIN"},
		read: lab, want: "Research pending", done: "It becomes active when a controller approves it.",
		list: "/cost-centers?status=all", shown: []string{"4000", "Research"}})

	admin := "/cost-centers/" + c.admin
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, c.stack, c.ten.Human, "/v1"+admin, "name", "responsible", "version")
	}
	roundTrip(t, v, trip{route: "POST /cost-centers/{id}/edit", page: admin + "/edit", form: "center-request",
		wrong: map[string]string{"name": "", "responsible": "Jane Doe"}, field: "name", right: map[string]string{"name": "Head office"},
		read: texts, want: "name=Head office responsible=Jane Doe version=4", done: "The texts were saved.",
		list: "/cost-centers", detail: admin, shown: []string{"Head office"}})
}

// TestRoundTripsBehindStepUp: the forms the API guards with a fresh
// sign-in with a second factor (ADR-0031 As built: step-up), a role
// granted to a person and the AI policy changed. Each is refused at a
// field first, then sent right: the workspace sends the person to sign in
// again and back to the form, kept and unsent, and they send it again.
func TestRoundTripsBehindStepUp(t *testing.T) {
	endToEnd(t)
	s := newSteppedUp(t)
	v := visiting(t, s.stack)
	roles := apiItems(t, s.stack, s.ten.Human, "/v1/roles")
	if len(roles) == 0 {
		t.Fatal("no role to grant")
	}
	role, roleName := fmt.Sprint(roles[0]["id"]), fmt.Sprint(roles[0]["name"])
	granted := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("assignments=%d", len(apiItems(t, s.stack, s.ten.Human, "/v1/role-assignments?principal_id="+s.person)))
	}
	user := "/users/" + s.person
	roundTrip(t, v, trip{route: "POST /users/{id}/roles/new", page: user + "/roles/new", form: "user-grant-form",
		wrong: map[string]string{"role_id": role, "valid_from": daysFromNow(60), "valid_to": daysFromNow(30)}, field: "valid_to",
		right: map[string]string{"valid_from": "", "valid_to": ""}, stepUp: true,
		read: granted, want: "assignments=1", done: "The role was granted.",
		detail: user, shown: []string{roleName}, list: "/users", listed: []string{"Sam Stepup"}})

	// A person of their own, signed in plainly: the step-up above is still
	// fresh for the first.
	v = visiting(t, s.stack)
	policy := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/ai-policy", "monthly_cap", "documents_to_models")
	}
	roundTrip(t, v, trip{route: "POST /ai-policy/edit", page: "/ai-policy/edit", form: "agentadmin-form",
		wrong: map[string]string{"monthly_cap": "lots"}, field: "monthly_cap", right: map[string]string{"monthly_cap": "500.00"}, stepUp: true,
		read: policy, want: "monthly_cap=map[amount:500.00 currency:USD] documents_to_models=true", done: "The AI policy was changed.",
		list: "/ai-policy", shown: []string{"500.00"}})
}

// TestRoundTripsOfAStatement: a bank statement uploaded, a file sent
// with the form (refused at the file's field when none is chosen).
func TestRoundTripsOfAStatement(t *testing.T) {
	endToEnd(t)
	b := newBank(t, false)
	v := visiting(t, b.stack)
	statements := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("statements=%d", len(apiItems(t, b.stack, b.ten.Human, "/v1/bank-statements")))
	}
	file := fixture.MT940("S2", "2", "957,25", "260417", "947,25", "260418", ":61:2604180418D10,00NCHGNONREF//C1\n")
	roundTrip(t, v, trip{route: "POST /bank/statements", page: "/bank", form: "/bank/statements",
		wrong: map[string]string{"format": "mt940"}, field: "file",
		files: map[string]upload{"file": {name: "s2.sta", contentType: "text/plain", content: []byte(file)}},
		read:  statements, want: "statements=2", done: "S2",
		list: "/bank", shown: []string{"S2"}})
}

// TestRoundTripsOfAParkedEntry: a parked journal entry changed (an edit
// of a document with lines, carrying the version it was opened at),
// refused first for an amount that is no number.
func TestRoundTripsOfAParkedEntry(t *testing.T) {
	endToEnd(t)
	j := newJournaling(t)
	j.signInAs(j.accountant)
	v := visiting(t, j.stack)
	entry := "/journal/parked/" + j.parked.String()
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, j.stack, j.accountant, "/v1/parked-journal-entries/"+j.parked.String(), "header_text", "version")
	}
	roundTrip(t, v, trip{route: "POST /journal/parked/{id}/edit", page: entry + "/edit", form: "entry-form", press: "entry-send-button",
		wrong: map[string]string{"header_text": "Paper and toner", "line_amount#1": "forty"}, field: "line_amount",
		right: map[string]string{"line_amount#1": "40.00"},
		read:  held, want: "header_text=Paper and toner version=2", done: "Paper and toner",
		list: "/journal", detail: entry, shown: []string{"Paper and toner"}})
}

// TestRoundTripsOfAPurchase: a requisition (a create with a line),
// refused first for a quantity that is no number.
func TestRoundTripsOfAPurchase(t *testing.T) {
	endToEnd(t)
	r := newRequisitions(t)
	v := visiting(t, r.stack)
	stands := func(t *testing.T) string {
		t.Helper()
		n := 0
		for _, q := range apiItems(t, r.stack, r.f.Approver, "/v1/requisitions") {
			if strings.Contains(fmt.Sprint(q["items"]), "Monitor stand") {
				n++
			}
		}
		return fmt.Sprintf("requisitions=%d", n)
	}
	needed := daysFromNow(30) // never a fixed day: a need date in the past is refused
	roundTrip(t, v, trip{route: "POST /purchasing/requisitions/new", page: r.newPath(), form: "requisition-form",
		wrong: map[string]string{"needed_by": needed, "pr_description": "Monitor stand", "pr_quantity": "two", "pr_unit": "EA", "pr_price": "50.00",
			"pr_account": "520000"}, field: "pr_quantity", right: map[string]string{"pr_quantity": "2"},
		read: stands, want: "requisitions=1", done: "Monitor stand",
		list: "/purchasing/requisitions", shown: []string{"Monitor stand"}, listed: []string{needed, "100.00 EUR"}})
}

// TestRoundTripsOfAMaterial: a new material requested, refused first for
// a unit of measure the ERP does not hold.
func TestRoundTripsOfAMaterial(t *testing.T) {
	endToEnd(t)
	m := newMaterialForms(t)
	v := visiting(t, m.stack)
	washers := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, m.stack, m.f.Approver, "/v1/materials?material_group=BOLTS") {
			if it["description"] == "Washer M8" {
				out = append(out, fmt.Sprint(it["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /materials/new", page: newMaterial, form: "materialform",
		wrong: map[string]string{"description": "Washer M8", "base_unit": "XYZ", "material_group": "BOLTS", "reason": "New part"}, field: "base_unit",
		right: map[string]string{"base_unit": "EA"},
		read:  washers, want: "pending", done: "Washer M8",
		list: "/materials", shown: []string{"Washer M8"}})
}
