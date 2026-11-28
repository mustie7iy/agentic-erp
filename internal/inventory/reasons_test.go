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
)

// withReasons is valued with movement reasons (S1c2): a scrapping (551)
// requires one of 0001 Damaged and 0002 Expired, a transfer between
// storage locations (311) may name MOVE.
func withReasons(c *config.Config) {
	valued(c)
	c.Inventory = config.Inventory{MovementTypes: []config.MovementTypeReasons{
		{MovementType: "551", ReasonRequired: true, Reasons: []config.MovementReason{{Code: "0001", Description: "Damaged"},
			{Code: "0002", Description: "Expired"}}},
		{MovementType: "311", Reasons: []config.MovementReason{{Code: "MOVE", Description: "Store reorganised"}}},
	}}
}

// reasons are the document's lines' reason codes and descriptions, "-"
// for a line without one.
func reasons(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, l := range rows(t, d, "lines") {
		code, ok := l["reason_code"]
		if !ok {
			out = append(out, "-")
			continue
		}
		out = append(out, fmt.Sprintf("%v %v", code, l["reason_description"]))
	}
	return strings.Join(out, "; ")
}

// TestMovementReasons: an item names a reason of its movement type, on
// every line it posts, which the read describes and the event and audit
// name by code; a type that requires one refuses an item without it, a
// type with reasons that does not still posts one, and a type without
// any posts as before.
func TestMovementReasons(t *testing.T) {
	e := setupConfigured(t, withReasons, perms...)
	e.post(t, "561", e.item("100", "EA", nil))
	center := map[string]any{"cost_center_id": e.c1}
	scrapped := e.post(t, "551", e.item("2", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"}))
	id := scrapped["id"].(string)
	moved := e.post(t, "311", e.item("5", "EA", map[string]any{"to_storage_location_id": e.s2, "reason_code": "MOVE"}))
	plain := e.post(t, "311", e.item("5", "EA", map[string]any{"to_storage_location_id": e.s2}))
	issued := e.post(t, "201", e.item("1", "EA", center))
	read, _ := e.Must(200, "GET", docs+"/"+id, "", "")
	for _, w := range []struct{ name, got, want string }{
		{"the scrapping", reasons(t, scrapped), "0001 Damaged"},
		{"the scrapping read", reasons(t, read), "0001 Damaged"},
		{"a transfer's two lines", reasons(t, moved), "MOVE Store reorganised; MOVE Store reorganised"},
		{"a transfer without a reason", reasons(t, plain), "-; -"},
		{"an issue, of a type without reasons", reasons(t, issued), "-"},
		{"the stock", e.stock(t, e.s1, ""), "87 EA"},
	} {
		if w.got != w.want {
			t.Errorf("%s: got %q, want %q", w.name, w.got, w.want)
		}
	}
	events := e.events(t, id)
	if len(events) != 1 {
		t.Fatalf("events: got %d, want 1", len(events))
	}
	if got := rows(t, events[0], "lines")[0]["reason_code"]; got != "0001" {
		t.Errorf("event's reason: got %v, want 0001", got)
	}
	if _, ok := rows(t, events[0], "lines")[0]["reason_description"]; ok {
		t.Error("event: got a reason's description, want its code alone")
	}
	audits := e.audits(t, id, "inventory.material_document.post")
	if len(audits) != 1 {
		t.Fatalf("audits: got %d, want 1", len(audits))
	}
	if got := rows(t, audits[0], "lines")[0]["reason_code"]; got != "0001" {
		t.Errorf("audit's reason: got %v, want 0001", got)
	}
	if got := rows(t, e.events(t, plain["id"].(string))[0], "lines")[0]["reason_code"]; got != nil {
		t.Errorf("event of a transfer without a reason: got %v, want null", got)
	}
}

// TestMovementReasonRefused: an unknown reason, a reason of another
// movement type and a reason on a type without reasons are refused, as is
// a scrapping without one; nothing is posted.
func TestMovementReasonRefused(t *testing.T) {
	e := setupConfigured(t, withReasons, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	for _, c := range []struct {
		name, movementType string
		over               map[string]any
		code               string
	}{
		{"a scrapping without a reason", "551", map[string]any{"cost_center_id": e.c1}, "inventory.movement_reason_required"},
		{"an unknown reason", "551", map[string]any{"cost_center_id": e.c1, "reason_code": "9999"}, "inventory.unknown_movement_reason"},
		{"another type's reason", "551", map[string]any{"cost_center_id": e.c1, "reason_code": "MOVE"}, "inventory.unknown_movement_reason"},
		{"a reason on a type without reasons", "561", map[string]any{"reason_code": "0001"}, "inventory.unknown_movement_reason"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, got, _ := e.Do("POST", docs, body(t, c.movementType, e.item("1", "EA", c.over)), "")
			if status != 422 || got["code"] != c.code {
				t.Fatalf("got %d %v, want 422 %s", status, got, c.code)
			}
			if f := field(got); f != "items[0].reason_code" {
				t.Errorf("field: got %v, want items[0].reason_code", f)
			}
		})
	}
	t.Run("the second item without one", func(t *testing.T) {
		status, got, _ := e.Do("POST", docs, body(t, "551", e.item("1", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0002"}),
			e.item("1", "EA", map[string]any{"cost_center_id": e.c1})), "")
		if status != 422 || field(got) != "items[1].reason_code" {
			t.Errorf("got %d %v, want 422 naming items[1].reason_code", status, got)
		}
	})
	if got := e.stock(t, e.s1, ""); got != "10 EA" {
		t.Errorf("stock: got %s, want 10 EA, nothing posted", got)
	}
}

// TestMovementReasonNotConfigured: without the configuration's section an
// item names no reason and none is required, as before reasons existed.
func TestMovementReasonNotConfigured(t *testing.T) {
	e := setup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "551", e.item("1", "EA", map[string]any{"cost_center_id": e.c1}))
	status, got, _ := e.Do("POST", docs, body(t, "551", e.item("1", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"})), "")
	if status != 422 || got["code"] != "inventory.unknown_movement_reason" {
		t.Errorf("got %d %v, want 422 inventory.unknown_movement_reason", status, got)
	}
}

// TestMovementReasonReversed: a reversal carries its original's reasons,
// described by its original type's list, and a list filtered by a reason
// finds the document and its reversal, and nothing for a code no line
// names.
func TestMovementReasonReversed(t *testing.T) {
	e := setupConfigured(t, withReasons, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	scrapped := e.post(t, "551", e.item("2", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0002"}))
	e.post(t, "551", e.item("1", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"}))
	id := scrapped["id"].(string)
	_, tag := e.Must(200, "GET", docs+"/"+id, "", "")
	reversal, _ := e.Must(200, "POST", docs+"/"+id+":reverse", "", tag)
	if got, want := fmt.Sprintf("%v %s", reversal["movement_type"], reasons(t, reversal)), "552 0002 Expired"; got != want {
		t.Errorf("reversal: got %q, want %q", got, want)
	}
	if got := rows(t, e.events(t, reversal["id"].(string))[0], "lines")[0]["reason_code"]; got != "0002" {
		t.Errorf("reversal's event: got %v, want 0002", got)
	}
	for code, want := range map[string]string{"0002": "552 551", "0001": "551", "ZZZ": "", "": "552 551 551 561"} {
		t.Run("reason "+code, func(t *testing.T) {
			page, _ := e.Must(200, "GET", docs+"?reason_code="+code, "", "")
			var got []string
			for _, d := range rows(t, page, "items") {
				got = append(got, fmt.Sprint(d["movement_type"]))
			}
			if strings.Join(got, " ") != want {
				t.Errorf("got %v, want %s", got, want)
			}
		})
	}
	if got := e.stock(t, e.s1, ""); got != "9 EA" {
		t.Errorf("stock: got %s, want 9 EA", got)
	}
}

// TestMovementReasonFailures: reading a document whose line names a
// reason, and posting one, fail with each of their database statements
// in turn, the configuration's read of its reasons among them.
func TestMovementReasonFailures(t *testing.T) {
	e := setupConfigured(t, withReasons, perms...)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	scrapped := e.post(t, "551", e.item("1", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"}))
	id := uuid.MustParse(scrapped["id"].(string))
	material := uuid.MustParse(e.bracket)
	for name, call := range map[string]func(ctx context.Context) error{
		"get": func(ctx context.Context) error {
			_, err := h.GetMaterialDocument(ctx, gen.GetMaterialDocumentParams{ID: id})
			return err
		},
		"list by reason": func(ctx context.Context) error {
			_, err := h.ListMaterialDocuments(ctx, gen.ListMaterialDocumentsParams{ReasonCode: gen.NewOptString("0001")})
			return err
		},
		"post a scrapping": func(ctx context.Context) error {
			_, err := h.CreateMaterialDocument(ctx, &gen.MaterialDocumentCreate{MovementType: "551", Items: []gen.MaterialDocumentItemInput{{MaterialID: material,
				PlantID: e.p1, StorageLocationID: e.s1, Quantity: gen.Quantity{Value: "1", Unit: "EA"}, CostCenterID: gen.NewOptUUID(e.c1),
				ReasonCode: gen.NewOptString("0002")}}}, gen.CreateMaterialDocumentParams{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
