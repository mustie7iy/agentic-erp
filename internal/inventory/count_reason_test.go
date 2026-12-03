package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// withCountReasons is valued with reasons for a count's differences
// (S2d3): a loss (702) requires one of MISS Missing and DMG Damaged, a
// gain (701) may name FOUND.
func withCountReasons(c *config.Config) {
	valued(c)
	c.Inventory = config.Inventory{MovementTypes: []config.MovementTypeReasons{
		{MovementType: "701", Reasons: []config.MovementReason{{Code: "FOUND", Description: "Found elsewhere"}}},
		{MovementType: "702", ReasonRequired: true, Reasons: []config.MovementReason{{Code: "MISS", Description: "Missing"},
			{Code: "DMG", Description: "Damaged"}}},
	}}
}

// enterReasons enters the counts (item number, quantity in EA, reason
// code or "" for none) of the document at its version, wanting status,
// and returns the answer.
func (e env) enterReasons(t *testing.T, id string, status int, entries ...[3]string) map[string]any {
	t.Helper()
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	items := make([]any, len(entries))
	for i, en := range entries {
		var no int
		if _, err := fmt.Sscan(en[0], &no); err != nil {
			t.Fatal(err)
		}
		item := map[string]any{"item_no": no, "quantity": map[string]any{"value": en[1], "unit": "EA"}}
		if en[2] != "" {
			item["reason_code"] = en[2]
		}
		items[i] = item
	}
	code, got, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": items}), tag)
	if code != status {
		t.Fatalf("enter counts: got %d %v, want %d", code, got, status)
	}
	return got
}

// countReasonsOf are a document's items as "no reason description
// [earlier counts' reasons]", "-" for none.
func countReasonsOf(t *testing.T, d map[string]any) string {
	t.Helper()
	named := func(m map[string]any) string {
		code, ok := m["reason_code"]
		if !ok {
			return "-"
		}
		return fmt.Sprintf("%v %v", code, m["reason_description"])
	}
	var out []string
	for _, it := range rows(t, d, "items") {
		var earlier []string
		for _, c := range rows(t, it, "earlier_counts") {
			earlier = append(earlier, named(c))
		}
		out = append(out, fmt.Sprintf("%v %s [%s]", it["item_no"], named(it), strings.Join(earlier, ", ")))
	}
	return strings.Join(out, "; ")
}

// TestCountReasons (S2d3): a count names a reason of the movement type its
// difference posts, kept with it, described by the read, set aside with
// it by a recount and named by the recount's event, and carried onto the
// line of the material document the difference posts; the list finds the
// document by an item's latest reason; the audit names it by code.
func TestCountReasons(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	bolt, washer := mustMaterial(t, e), mustMaterial(t, e)
	id := e.count(t, e.bracket, bolt, washer)["id"].(string)
	got := e.enterReasons(t, id, 200, [3]string{"1", "7", "MISS"}, [3]string{"2", "0", ""}, [3]string{"3", "2", ""})
	if want := "1 MISS Missing []; 2 - []; 3 - []"; countReasonsOf(t, got) != want {
		t.Errorf("entered: got %s, want %s", countReasonsOf(t, got), want)
	}
	if a := e.audits(t, id, "inventory.count_document.count"); len(a) != 1 || rows(t, a[0], "items")[0]["reason_code"] != "MISS" {
		t.Errorf("the entry's audit: got %v, want item 1 naming MISS", a)
	}
	recounted := e.recount(t, id, 200, 1)
	if want := "1 - [MISS Missing]; 2 - []; 3 - []"; countReasonsOf(t, recounted) != want {
		t.Errorf("recounted: got %s, want %s", countReasonsOf(t, recounted), want)
	}
	var named []any
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "inventory", Name: "physical_inventory_recount_requested"}) {
		if p["count_document_id"] == id {
			named = append(named, rows(t, p, "items")[0]["reason_code"])
		}
	}
	if fmt.Sprint(named) != "[MISS]" {
		t.Errorf("the recount's event: got reasons %v, want [MISS]", named)
	}
	e.enterReasons(t, id, 200, [3]string{"1", "8", "DMG"})
	posted := e.postDiffs(t, id, 200)
	if want := "1 DMG Damaged [MISS Missing]; 2 - []; 3 - []"; countReasonsOf(t, posted) != want {
		t.Errorf("posted: got %s, want %s", countReasonsOf(t, posted), want)
	}
	items := rows(t, posted, "items")
	for _, c := range []struct {
		name string
		item map[string]any
		want string
	}{{"the bracket's loss", items[0], "702: DMG Damaged"}, {"the washer's gain", items[2], "701: -"}} {
		doc, _ := e.Must(200, "GET", docs+"/"+c.item["material_document_id"].(string), "", "")
		if got := fmt.Sprintf("%v: %s", doc["movement_type"], reasons(t, doc)); got != c.want {
			t.Errorf("%s's material document: got %s, want %s", c.name, got, c.want)
		}
	}
	for _, c := range []struct{ reason, want string }{{"DMG", id}, {"MISS", ""}, {"NONE", ""}} {
		page, _ := e.Must(200, "GET", counts+"?reason_code="+c.reason, "", "")
		var ids []string
		for _, d := range rows(t, page, "items") {
			ids = append(ids, d["id"].(string))
		}
		if got := strings.Join(ids, " "); got != c.want {
			t.Errorf("the documents of reason %s: got %q, want %q", c.reason, got, c.want)
		}
	}
	if e.stock(t, e.s1, "") != "8 EA" {
		t.Errorf("the stock after posting: got %s, want 8 EA", e.stock(t, e.s1, ""))
	}
}

// TestCountReasonRefused (S2d3): a count of a loss without a reason, which
// 702 requires, one not of its difference's type, one the configuration
// lacks, and a reason on a count equal to the book are refused naming the
// item's reason_code, the missing one naming the item and its difference;
// a gain, which requires none, is counted without one.
func TestCountReasonRefused(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.count(t, e.bracket, mustMaterial(t, e))["id"].(string)
	cases := []struct {
		name  string
		entry [3]string
		code  string
	}{
		{"a loss without a reason", [3]string{"1", "7", ""}, "inventory.movement_reason_required"},
		{"a loss naming a gain's reason", [3]string{"1", "7", "FOUND"}, "inventory.unknown_movement_reason"},
		{"a reason not configured", [3]string{"1", "11", "MISS"}, "inventory.unknown_movement_reason"},
		{"a reason on no difference", [3]string{"1", "10", "MISS"}, "inventory.reason_without_difference"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.enterReasons(t, id, 422, c.entry)
			if got["code"] != c.code || field(got) != "items[0].reason_code" {
				t.Errorf("got %v, want %s at items[0].reason_code", got, c.code)
			}
		})
	}
	t.Run("the missing reason names the item and its difference", func(t *testing.T) {
		got := fmt.Sprint(e.enterReasons(t, id, 422, [3]string{"1", "7", ""})["detail"])
		if want := "Item 1 of count document "; !strings.Contains(got, want) {
			t.Errorf("detail: got %q, want it to contain %q", got, want)
		}
		if want := "differs from its book (movement type 702), which requires a reason, given as items[0].reason_code"; !strings.Contains(got, want) {
			t.Errorf("detail: got %q, want it to contain %q", got, want)
		}
	})
	got := e.enterReasons(t, id, 200, [3]string{"1", "10", ""}, [3]string{"2", "3", ""})
	if want := "1 - []; 2 - []"; got["status"] != "counted" || countReasonsOf(t, got) != want {
		t.Errorf("no difference and a gain without reasons: got %v %s, want counted, %s", got["status"], countReasonsOf(t, got), want)
	}
}

// requireGainReasons makes the tenant's active configuration a new
// version in which a count's gain (701) requires a reason too, as an
// approved change would leave it.
func (e env) requireGainReasons(t *testing.T) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO config.config_version (tenant_id, id, number, document, hash, source, restored_from, activated_by)
		SELECT v.tenant_id, gen_random_uuid(), v.number + 1, jsonb_set(v.document, '{inventory,movement_types,0,reason_required}', 'true'), v.hash,
			'rollback', v.number, v.activated_by
		FROM config.config_version v JOIN config.active_version a ON a.tenant_id = v.tenant_id AND a.number = v.number WHERE v.tenant_id = $1`,
		e.Tenant.ID)
	pgtest.Exec(t, `UPDATE config.active_version SET number = number + 1, version = version + 1 WHERE tenant_id = $1`, e.Tenant.ID)
}

// TestCountReasonRequiredLater (S2d3): a gain counted without a reason
// while 701 required none is not posted once it requires one, which binds
// what is posted after; recounted with a reason, it is posted. Differences
// waiting for approval when the rule changes are posted by the approval as
// they were asked for.
func TestCountReasonRequiredLater(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	id := e.counted(t, []string{mustMaterial(t, e)}, "3")
	pending := e.counted(t, []string{mustMaterial(t, e)}, "50")
	if got := e.postDiffs(t, pending, 200); got["status"] != "pending_approval" {
		t.Fatalf("above the tolerance: got %v, want pending_approval", got["status"])
	}
	e.requireGainReasons(t)
	got := e.postDiffs(t, id, 422)
	if got["code"] != "inventory.movement_reason_required" || !strings.Contains(fmt.Sprint(got["detail"]), "Item 1 ") {
		t.Errorf("a gain without the reason now required: got %v, want inventory.movement_reason_required naming item 1", got)
	}
	e.recount(t, id, 200, 1)
	e.enterReasons(t, id, 200, [3]string{"1", "3", "FOUND"})
	if got := e.postDiffs(t, id, 200); got["status"] != "posted" || countReasonsOf(t, got) != "1 FOUND Found elsewhere [-]" {
		t.Errorf("recounted with a reason: got %v %s, want posted naming FOUND", got["status"], countReasonsOf(t, got))
	}
	e.Approve(t, pending)
	if after, _ := e.Must(200, "GET", counts+"/"+pending, "", ""); after["status"] != "posted" {
		t.Errorf("approved after the rule changed: got %v, want posted", after["status"])
	}
}

// TestCountReasonDatabaseFailures (S2d3): every database error of reading
// a document whose counts name reasons, and of entering a count with one,
// is answered as an error.
func TestCountReasonDatabaseFailures(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	named := e.count(t, e.bracket, mustMaterial(t, e))["id"].(string)
	e.enterReasons(t, named, 200, [3]string{"1", "7", "MISS"})
	_, tag := e.Must(200, "GET", counts+"/"+named, "", "")
	reason := "FOUND"
	calls := map[string]func(ctx context.Context) error{
		"get": func(ctx context.Context) error {
			_, err := h.GetPhysicalInventoryDocument(ctx, gen.GetPhysicalInventoryDocumentParams{ID: uuid.MustParse(named)})
			return err
		},
		"enter a count with a reason": func(ctx context.Context) error {
			_, err := h.EnterPhysicalInventoryCount(ctx, &gen.PhysicalInventoryCountEntry{Items: []gen.PhysicalInventoryCountInput{{ItemNo: gen.NewOptInt32(2),
				Quantity: gen.Quantity{Value: "1", Unit: "EA"}, ReasonCode: gen.NewOptString(reason)}}},
				gen.EnterPhysicalInventoryCountParams{ID: uuid.MustParse(named), IfMatch: tag})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
