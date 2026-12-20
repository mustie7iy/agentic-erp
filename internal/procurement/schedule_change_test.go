package procurement_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/procurement"
)

// A schedule line changed or deleted (V186, ADR-0070 §6): while it is
// scheduled, its date or quantity changes, or it is deleted and kept.

// linePath is the path of a line of the agreement at path.
func linePath(path string, no int) string {
	return fmt.Sprintf("%s/schedule-lines/%d", path, no)
}

func TestChangeScheduleLine(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	c, path := e.scheduled(t)
	l, tag := e.Must(200, "PATCH", linePath(path, 2), `{"delivery_date": "2026-07-20", "quantity": {"value": "12.5", "unit": "EA"}}`, `"1"`)
	if tag != `"2"` {
		t.Errorf("changed line's ETag: got %s, want \"2\"", tag)
	}
	want(t, "changed line", l, map[string]any{"line_no": float64(2), "contract_item_no": float64(1), "delivery_date": "2026-07-20", "status": "scheduled",
		"version": float64(2)})
	if got := fmt.Sprint(l["quantity"]); got != "map[unit:EA value:12.5]" {
		t.Errorf("changed line's quantity: got %s, want 12.5 EA", got)
	}
	if got := amountOf(t, l, "amount"); got != "62.50 EUR" {
		t.Errorf("changed line's value: got %s, want 62.50 EUR, 12.5 × 5.00", got)
	}
	t.Run("the date alone", func(t *testing.T) {
		l, _ := e.in(t).Must(200, "PATCH", linePath(path, 2), `{"delivery_date": "2026-07-25"}`, `"2"`)
		want(t, "line with its date changed", l, map[string]any{"delivery_date": "2026-07-25", "version": float64(3)})
		if got := fmt.Sprint(l["quantity"]); got != "map[unit:EA value:12.5]" {
			t.Errorf("quantity after the date alone changed: got %s, want 12.5 EA", got)
		}
	})
	t.Run("the quantity alone, of a line of another unit", func(t *testing.T) {
		l, _ := e.in(t).Must(200, "PATCH", linePath(path, 1), `{"quantity": {"value": "4", "unit": "BOX"}}`, `"1"`)
		want(t, "line with its quantity changed", l, map[string]any{"delivery_date": "2026-08-15", "version": float64(2)})
		if got := amountOf(t, l, "amount"); got != "60.00 EUR" {
			t.Errorf("value of 4 BOX at 30.00 per 2: got %s, want 60.00 EUR", got)
		}
	})
	t.Run("a patch that changes nothing", func(t *testing.T) {
		l, tag := e.in(t).Must(200, "PATCH", linePath(path, 2), `{"delivery_date": "2026-07-25", "quantity": {"value": "12.500", "unit": "EA"}}`, `"3"`)
		if tag != `"3"` {
			t.Errorf("ETag of a line left as it was: got %s, want \"3\"", tag)
		}
		want(t, "line left as it was", l, map[string]any{"version": float64(3)})
	})
	// The schedule lists the changes, and a call-off orders the line as changed.
	page, _ := e.Must(200, "GET", path+"/schedule-lines", "", "")
	if got, want := lines(t, page), "2 2026-07-25 12.5 EA 62.50 EUR, 1 2026-08-15 4 BOX 60.00 EUR"; got != want {
		t.Errorf("schedule after the changes: got %s, want %s", got, want)
	}
	called, _ := e.Must(200, "POST", callOff(path, 2), "", `"3"`)
	o, _ := e.Must(200, "GET", "/v1/purchase-orders/"+fmt.Sprint(called["purchase_order_id"]), "", "")
	item := orderItem(t, o, 0)
	if got := fmt.Sprintf("%v %v", item["delivery_date"], item["quantity"]); got != "2026-07-25 map[unit:EA value:12.5]" {
		t.Errorf("call-off order's item: got %s, want 12.5 EA due 2026-07-25", got)
	}
	// Recorded: three changes, each with the date and quantity before it; nothing for the patch that changed nothing.
	changed := events(t, e, "schedule_line_changed")
	var shown []string
	for _, ev := range changed {
		if ev["change"] == "changed" {
			shown = append(shown, fmt.Sprintf("%v: %v %v -> %v %v", ev["line_no"], ev["previous_delivery_date"], ev["previous_quantity"], ev["delivery_date"], ev["quantity"]))
		}
	}
	if got, want := strings.Join(shown, "; "), "2: 2026-07-01 map[unit:EA value:10] -> 2026-07-20 map[unit:EA value:12.5]; "+
		"2: 2026-07-20 map[unit:EA value:12.5] -> 2026-07-25 map[unit:EA value:12.5]; 1: 2026-08-15 map[unit:BOX value:3] -> 2026-08-15 map[unit:BOX value:4]"; got != want {
		t.Errorf("ScheduleLineChanged (changed): got %s, want %s", got, want)
	}
	want(t, "ScheduleLineChanged of the first change", changed[2], map[string]any{"schedule_line_id": l["id"], "contract_id": c["id"], "status": "scheduled",
		"legal_entity_code": "2000", "supplier_number": "BP90000001"})
	apitest.NeverPublished(t, e.Tenant, "procurement", tyrell)
	if n := audits(t, e, "procurement.schedule_line.update", id(l)); n != 2 {
		t.Errorf("procurement.schedule_line.update audit records of line 2: got %d, want 2", n)
	}
}

func TestDeleteScheduleLine(t *testing.T) {
	e := setupIn2026(t)
	_, path := e.scheduled(t)
	l, tag := e.Must(200, "POST", linePath(path, 2)+":delete", "", `"1"`)
	if tag != `"2"` {
		t.Errorf("deleted line's ETag: got %s, want \"2\"", tag)
	}
	want(t, "deleted line", l, map[string]any{"line_no": float64(2), "status": "deleted", "version": float64(2), "purchase_order_id": nil})
	// Kept with its number: listed in its status, and the next line entered is numbered after it.
	next, _ := e.Must(201, "POST", path+"/schedule-lines", lineBody(1, "2026-09-01", "10", "EA"), "")
	want(t, "line entered after the deletion", next, map[string]any{"line_no": float64(3)})
	for query, want := range map[string]string{"": "2, 1, 3", "status=deleted": "2", "status=scheduled": "1, 3", "status=called_off": ""} {
		t.Run("listed with "+query, func(t *testing.T) {
			page, _ := e.in(t).Must(200, "GET", path+"/schedule-lines?"+query, "", "")
			if got := listed(t, page, "line_no"); got != want {
				t.Errorf("lines: got %s, want %s", got, want)
			}
		})
	}
	// Fixed: not called off, changed or deleted again, whatever the version.
	for name, c := range map[string]struct{ method, path, body string }{
		"called off":     {"POST", callOff(path, 2), ""},
		"changed":        {"PATCH", linePath(path, 2), `{"delivery_date": "2026-07-02"}`},
		"deleted again":  {"POST", linePath(path, 2) + ":delete", ""},
		"at the version": {"POST", linePath(path, 2) + ":delete", ""},
	} {
		t.Run(name, func(t *testing.T) {
			tag := `"1"`
			if name == "at the version" {
				tag = `"2"`
			}
			p := e.in(t).Problem(409, "procurement.schedule_line_deleted", c.method, c.path, c.body, tag)
			if got := fmt.Sprint(p["detail"]); !strings.Contains(got, "Schedule line 2 of scheduling agreement") {
				t.Errorf("detail: got %q, want the line named", got)
			}
		})
	}
	deleted := events(t, e, "schedule_line_changed")
	want(t, "ScheduleLineChanged of the deletion", deleted[2], map[string]any{"schedule_line_id": l["id"], "line_no": float64(2), "status": "deleted",
		"change": "deleted"})
	if _, ok := deleted[2]["previous_delivery_date"]; ok {
		t.Errorf("ScheduleLineChanged of the deletion: got previous_delivery_date %v, want none", deleted[2]["previous_delivery_date"])
	}
	if n := audits(t, e, "procurement.schedule_line.delete", id(l)); n != 1 {
		t.Errorf("procurement.schedule_line.delete audit records: got %d, want 1", n)
	}
}

func TestScheduleLineChangeRefusals(t *testing.T) {
	e := setupIn2026(t)
	_, path := e.scheduled(t)
	e.Must(200, "POST", callOff(path, 1), "", "*")
	_, plainPath := e.activeContract(t)
	terminated, terminatedPath := e.scheduled(t)
	e.Must(200, "POST", terminatedPath+":terminate", `{"reason": "Supplier closed"}`, fmt.Sprintf(`"%v"`, terminated["version"]))
	// An agreement whose item costs the largest amount there is, with a line of one.
	big, _ := e.Must(201, "POST", "/v1/contracts", fmt.Sprintf(`{"kind": "scheduling_agreement", "legal_entity_id": %q, "supplier_id": %q, "currency": "EUR",
		"valid_from": "2026-01-01", "valid_to": "2026-12-31", "target_value": {"amount": "1.00", "currency": "EUR"}, "items": [
		{"material_key": "B", "description": "Plant", "unit_price": {"amount": %q, "currency": "EUR"}, "uom_code": "EA", "account_id": %q}]}`,
		e.DE, e.Supplier, largest, e.office), "")
	bigPath := "/v1/contracts/" + id(big)
	e.act(t, bigPath, "release", "")
	e.Must(201, "POST", bigPath+"/schedule-lines", lineBody(1, "2026-07-01", "1", "EA"), "")
	date := `{"delivery_date": "2026-07-02"}`
	for name, c := range map[string]struct {
		path, body, tag string
		status          int
		code, field     string
	}{
		"a contract of the kind contract": {linePath(plainPath, 1), date, "*", 409, "procurement.not_a_scheduling_agreement", ""},
		"a terminated agreement":          {linePath(terminatedPath, 2), date, "*", 409, "procurement.invalid_status", ""},
		"a line called off":               {linePath(path, 1), date, `"1"`, 409, "procurement.schedule_line_called_off", ""},
		"a line the agreement lacks":      {linePath(path, 3), date, "*", 404, "request.not_found", ""},
		"no contract with the id":         {linePath("/v1/contracts/"+uuid.NewString(), 1), date, "*", 404, "request.not_found", ""},
		"another version of the line":     {linePath(path, 2), date, `"7"`, 412, "request.version_mismatch", ""},
		"no version":                      {linePath(path, 2), date, "", 428, "request.precondition_required", ""},
		"the day before the validity":     {linePath(path, 2), `{"delivery_date": "2025-12-31"}`, "*", 422, "procurement.schedule_line_outside_validity", "delivery_date"},
		"the day after the validity":      {linePath(path, 2), `{"delivery_date": "2027-01-01"}`, "*", 422, "procurement.schedule_line_outside_validity", "delivery_date"},
		"another unit than the item's": {linePath(path, 2), `{"quantity": {"value": "1", "unit": "BOX"}}`, "*", 422, "procurement.invalid_contract_item",
			"contract_item_no"},
		"a quantity of zero":   {linePath(path, 2), `{"quantity": {"value": "0", "unit": "EA"}}`, "*", 422, "procurement.invalid_quantity", "quantity.value"},
		"a value out of range": {linePath(bigPath, 1), `{"quantity": {"value": "2", "unit": "EA"}}`, "*", 422, "procurement.amount_too_large", "quantity.value"},
		"an empty patch":       {linePath(path, 2), `{}`, "*", 400, "request.invalid_body", ""},
		"the item changed":     {linePath(path, 2), `{"contract_item_no": 2}`, "*", 400, "request.invalid_body", ""},
		"line number zero":     {linePath(path, 0), date, "*", 400, "request.invalid_parameter", "line_no"},
		"deleted, called off":  {linePath(path, 1) + ":delete", "", "*", 409, "procurement.schedule_line_called_off", ""},
		"deleted, terminated":  {linePath(terminatedPath, 2) + ":delete", "", "*", 409, "procurement.invalid_status", ""},
		"deleted, no version":  {linePath(path, 2) + ":delete", "", "", 428, "request.precondition_required", ""},
	} {
		t.Run(name, func(t *testing.T) {
			method := "PATCH"
			if strings.HasSuffix(c.path, ":delete") {
				method = "POST"
			}
			p := e.in(t).Problem(c.status, c.code, method, c.path, c.body, c.tag)
			if got := errorFields(p); got != c.field {
				t.Errorf("field errors: got %q (%v), want %q", got, p["errors"], c.field)
			}
		})
	}
	t.Run("a caller of another company", func(t *testing.T) {
		other := e.As(e.Reader(t, "Reader of 1000", e.US)).In(t)
		other.Problem(404, "request.not_found", "PATCH", linePath(path, 2), date, "*")
		other.Problem(404, "request.not_found", "POST", linePath(path, 2)+":delete", "", "*")
	})
	t.Run("a company no longer active", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE tenancy.legal_entity SET status = 'inactive', version = version + 1 WHERE id = $1`, e.DE)
		defer pgtest.Exec(t, `UPDATE tenancy.legal_entity SET status = 'active', version = version + 1 WHERE id = $1`, e.DE)
		e.in(t).Problem(422, "procurement.legal_entity_not_active", "PATCH", linePath(path, 2), date, "*")
		e.in(t).Problem(422, "procurement.legal_entity_not_active", "POST", linePath(path, 2)+":delete", "", "*")
	})
	t.Run("without the permission", func(t *testing.T) {
		pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'procurement.contract.manage'`, e.Tenant.ID)
		e.in(t).Problem(403, "identity.permission_missing", "PATCH", linePath(path, 2), date, "*")
		e.in(t).Problem(403, "identity.permission_missing", "POST", linePath(path, 2)+":delete", "", "*")
	})
	page, _ := e.Must(200, "GET", path+"/schedule-lines?line_no=2", "", "")
	if got := lines(t, page); got != "2 2026-07-01 10 EA 50.00 EUR" {
		t.Errorf("line 2 after the refusals: got %s, want it as entered", got)
	}
	if n := len(events(t, e, "schedule_line_changed")); n != 6 {
		t.Errorf("schedule_line_changed events after the refusals: got %d, want 6 (five lines entered, one called off)", n)
	}
}

// TestScheduleLineChangeNeedsLevelTwo: an agent at autonomy level 1
// neither changes nor deletes a line, as it enters none (ADR-0070
// default 8).
func TestScheduleLineChangeNeedsLevelTwo(t *testing.T) {
	e := setupIn2026(t)
	_, path := e.scheduled(t)
	e.Tenant.AllCompanies(t, e.Tenant.Agent)
	agent := e.As(e.Tenant.Agent)
	pgtest.Exec(t, `UPDATE identity.agent_profile SET autonomy_level = 1, version = version + 1 WHERE tenant_id = $1 AND principal_id = $2`, e.Tenant.ID, e.Tenant.Agent.ID)
	agent.Problem(403, "identity.autonomy_insufficient", "PATCH", linePath(path, 2), `{"delivery_date": "2026-07-02"}`, "*")
	agent.Problem(403, "identity.autonomy_insufficient", "POST", linePath(path, 2)+":delete", "", "*")
}

// changing changes line no of the contract through the handler, at the
// version tag; deleting deletes it so.
func changing(h *procurement.Endpoints, contract uuid.UUID, no int32, tag string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		_, err := h.UpdateScheduleLine(ctx, &gen.ScheduleLineUpdate{DeliveryDate: gen.NewOptDate(dateOf("2026-07-02")),
			Quantity: gen.NewOptQuantity(gen.Quantity{Value: "11", Unit: "EA"})}, gen.UpdateScheduleLineParams{ID: contract, LineNo: no, IfMatch: tag})
		return err
	}
}

func deleting(h *procurement.Endpoints, contract uuid.UUID, no int32, tag string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		_, err := h.DeleteScheduleLine(ctx, gen.DeleteScheduleLineParams{ID: contract, LineNo: no, IfMatch: tag})
		return err
	}
}

// TestScheduleLineChangesInTurn: writes of one line at once, each at the
// version its caller read, serialize on the contract's row lock. The
// second is told what the first did: a line deleted or called off is
// named so, a line changed answers that the caller's version is stale.
func TestScheduleLineChangesInTurn(t *testing.T) {
	e := setupIn2026(t)
	h := endpoints()
	h.Now = func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		first, second func(h *procurement.Endpoints, contract uuid.UUID, no int32, tag string) func(ctx context.Context) error
		want, status  string
	}{
		"a deletion, then a call-off": {deleting, calling, "procurement.schedule_line_deleted", "deleted"},
		"a call-off, then a deletion": {calling, deleting, "procurement.schedule_line_called_off", "called_off"},
		"a call-off, then a change":   {calling, changing, "procurement.schedule_line_called_off", "called_off"},
		"a change, then a deletion":   {changing, deleting, "request.version_mismatch", "scheduled"},
	} {
		t.Run(name, func(t *testing.T) {
			e := e.in(t)
			c2, path := e.scheduled(t)
			first, second := apitest.Serialized(t, e.Tenant, e.Tenant.Human, c.first(h, uuidOf(c2), 2, `"1"`), c.second(h, uuidOf(c2), 2, `"1"`))
			if first != nil {
				t.Fatalf("first write: %v", first)
			}
			if got := problem.From(second).Code; got != c.want {
				t.Errorf("second write: got %s (%v), want %s", got, second, c.want)
			}
			page, _ := e.Must(200, "GET", path+"/schedule-lines?line_no=2", "", "")
			if got := listed(t, page, "status"); got != c.status {
				t.Errorf("line 2's status: got %s, want %s", got, c.status)
			}
		})
	}
}

// TestScheduleLineChangeDatabaseFailures calls the change and the
// deletion outside a unit of work and with each of their database
// statements failing in turn.
func TestScheduleLineChangeDatabaseFailures(t *testing.T) {
	e := setupIn2026(t)
	h := endpoints()
	c, _ := e.scheduled(t)
	for name, call := range map[string]func(ctx context.Context) error{
		"change a schedule line": changing(h, uuidOf(c), 2, "*"),
		"delete a schedule line": deleting(h, uuidOf(c), 2, "*"),
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
