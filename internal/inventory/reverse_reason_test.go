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

// withReversalReasons is withReasons (S1c2) with the reversals' own
// reasons (S1c5): a scrapping's reversal (552) requires one of 0010
// Usable after all, an initial entry's (562) may name 0020 Entered in
// error, and a release from quality inspection (321) is reversed by a
// 322, which may name QI01 Inspection reopened.
func withReversalReasons(c *config.Config) {
	withReasons(c)
	c.Inventory.MovementTypes = append(c.Inventory.MovementTypes,
		config.MovementTypeReasons{MovementType: "552", ReasonRequired: true, Reasons: []config.MovementReason{{Code: "0010", Description: "Usable after all"}}},
		config.MovementTypeReasons{MovementType: "562", Reasons: []config.MovementReason{{Code: "0020", Description: "Entered in error"}}},
		config.MovementTypeReasons{MovementType: "322", Reasons: []config.MovementReason{{Code: "QI01", Description: "Inspection reopened"}}})
}

// reverse reverses the document at its version, with the request body.
func (e env) reverse(t *testing.T, d map[string]any, reqBody string, status int) map[string]any {
	t.Helper()
	path := docs + "/" + d["id"].(string)
	_, tag := e.Must(200, "GET", path, "", "")
	got, _ := e.Must(status, "POST", path+":reverse", reqBody, tag)
	return got
}

// ownReason is a document's own reason and its description, "-" when it
// names none.
func ownReason(d map[string]any) string {
	code, ok := d["reason_code"]
	if !ok {
		return "-"
	}
	return fmt.Sprintf("%v %v", code, d["reason_description"])
}

// TestReversalReason: a reversal names a reason of its own movement type
// (S1c5), which its document keeps beside its lines' original reasons,
// and its read describes, its event and audit record name by code and the
// list finds; the reasons of a stock type pair's reversal are its other's,
// and a reversal of a document that named none describes its own.
func TestReversalReason(t *testing.T) {
	e := setupConfigured(t, withReversalReasons, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	entry := e.post(t, "561", e.item("1", "EA", nil))
	scrapped := e.post(t, "551", e.item("2", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"}))
	reversal := e.reverse(t, scrapped, `{"reason_code": "0010"}`, 200)
	e.post(t, "322", e.item("1", "EA", nil))
	released := e.post(t, "321", e.item("1", "EA", nil))
	read, _ := e.Must(200, "GET", docs+"/"+reversal["id"].(string), "", "")
	for _, w := range []struct{ name, got, want string }{
		{"the reversal", fmt.Sprintf("%v %s; lines %s", reversal["movement_type"], ownReason(reversal), reasons(t, reversal)),
			"552 0010 Usable after all; lines 0001 Damaged"},
		{"the reversal read", ownReason(read), "0010 Usable after all"},
		{"the scrapping", ownReason(scrapped), "-"},
		{"an initial entry's reversal", ownReason(e.reverse(t, entry, `{"reason_code": "0020"}`, 200)), "0020 Entered in error"},
		{"a 321's reversal by a 322", ownReason(e.reverse(t, released, `{"reason_code": "QI01"}`, 200)), "QI01 Inspection reopened"},
	} {
		if w.got != w.want {
			t.Errorf("%s: got %q, want %q", w.name, w.got, w.want)
		}
	}
	event := e.events(t, reversal["id"].(string))[0]
	if got := fmt.Sprintf("%v %v", event["reason_code"], rows(t, event, "lines")[0]["reason_code"]); got != "0010 0001" {
		t.Errorf("the reversal's event: got %s, want its own 0010 and its line's 0001", got)
	}
	if _, ok := event["reason_description"]; ok {
		t.Error("the reversal's event: got a reason's description, want its code alone")
	}
	if got := e.audits(t, reversal["id"].(string), "inventory.material_document.reverse")[0]["reason_code"]; got != "0010" {
		t.Errorf("the reversal's audit: got %v, want 0010", got)
	}
	if got := e.events(t, scrapped["id"].(string))[0]["reason_code"]; got != nil {
		t.Errorf("the scrapping's event: got %v, want null", got)
	}
	for code, want := range map[string]string{"0010": "552", "0001": "552 551"} {
		t.Run("listed by "+code, func(t *testing.T) {
			page, _ := e.Must(200, "GET", docs+"?material_id="+e.bracket+"&reason_code="+code, "", "")
			var got []string
			for _, d := range rows(t, page, "items") {
				got = append(got, fmt.Sprint(d["movement_type"]))
			}
			if strings.Join(got, " ") != want {
				t.Errorf("got %v, want %s", got, want)
			}
		})
	}
}

// TestReversalReasonRefused: a reversal whose type requires a reason is
// refused without one, as is a reason its type does not have (its
// original's among them) and one on a type without reasons, each naming
// reason_code, and a code of another form is refused as the contract's;
// nothing is posted, and the document is reversed with one.
// A reversal of a type with reasons it does not require, and of a type
// without any, names none of its own, its lines their original's.
func TestReversalReasonRefused(t *testing.T) {
	e := setupConfigured(t, withReversalReasons, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	scrapped := e.post(t, "551", e.item("2", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"}))
	moved := e.post(t, "311", e.item("1", "EA", map[string]any{"to_storage_location_id": e.s2, "reason_code": "MOVE"}))
	for _, c := range []struct {
		name, body, code string
		d                map[string]any
	}{
		{"no body", "", "inventory.movement_reason_required", scrapped},
		{"no reason", `{}`, "inventory.movement_reason_required", scrapped},
		{"the original's reason", `{"reason_code": "0001"}`, "inventory.unknown_movement_reason", scrapped},
		{"another reversal type's reason", `{"reason_code": "0020"}`, "inventory.unknown_movement_reason", scrapped},
		{"a reason on a type without reasons", `{"reason_code": "MOVE"}`, "inventory.unknown_movement_reason", moved},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := e.reverse(t, c.d, c.body, 422)
			if got["code"] != c.code {
				t.Errorf("code: got %v, want %s", got["code"], c.code)
			}
			if field(got) != "reason_code" {
				t.Errorf("field: got %v, want reason_code", field(got))
			}
		})
	}
	t.Run("a code that is no code", func(t *testing.T) {
		_, tag := e.Must(200, "GET", docs+"/"+scrapped["id"].(string), "", "")
		status, got, _ := e.Do("POST", docs+"/"+scrapped["id"].(string)+":reverse", `{"reason_code": "usable after all"}`, tag)
		if status != 400 || got["code"] != "request.invalid_body" {
			t.Errorf("got %d %v, want 400 request.invalid_body", status, got["code"])
		}
	})
	if got := e.stock(t, e.s1, ""); got != "7 EA" {
		t.Errorf("the stock: got %s, want 7 EA, nothing reversed", got)
	}
	e.reverse(t, scrapped, `{"reason_code": "0010"}`, 200)
	back := e.reverse(t, moved, `{}`, 200)
	if got := fmt.Sprintf("%v %s; lines %s", back["movement_type"], ownReason(back), reasons(t, back)); got != "312 -; lines MOVE Store reorganised; MOVE Store reorganised" {
		t.Errorf("a transfer's reversal: got %q, want none of its own and its lines' MOVE", got)
	}
	if got := e.stock(t, e.s1, ""); got != "10 EA" {
		t.Errorf("the stock after the reversals: got %s, want 10 EA", got)
	}
}

// TestReversalReasonPostsNothing: a reversal's own reason changes neither
// its value nor its posting: two equal scrappings reversed, one naming a
// reason and one not, give back the same value through the same journal
// entry's accounts and amounts, and the valuation is the receipt's again.
func TestReversalReasonPostsNothing(t *testing.T) {
	e := setupConfigured(t, func(c *config.Config) {
		withReversalReasons(c)
		c.Inventory.MovementTypes[2].ReasonRequired = false // 552
	}, perms...)
	e.post(t, "561", e.item("10", "EA", map[string]any{"amount": amount("30.00")}))
	scrap := e.item("2", "EA", map[string]any{"cost_center_id": e.c1, "reason_code": "0001"})
	named := e.reverse(t, e.post(t, "551", scrap), `{"reason_code": "0010"}`, 200)
	plain := e.reverse(t, e.post(t, "551", scrap), "", 200)
	got, want := e.entry(t, named), e.entry(t, plain)
	if want == "none" {
		t.Errorf("the reversal naming no reason: got no journal entry, want one")
	}
	if got != want {
		t.Errorf("the reversal naming a reason: got %s, want %s as without one", got, want)
	}
	if got := e.valuation(t, e.bracket, e.p1); got != "10 EA 30.00 3.00/1" {
		t.Errorf("the valuation: got %s, want 10 EA 30.00 3.00/1", got)
	}
}

// TestReversalReasonFailures: a reversal naming a reason, and the read of
// it, fail with each of their database statements in turn, the
// configuration's read of the reasons among them.
func TestReversalReasonFailures(t *testing.T) {
	e := setupConfigured(t, withReversalReasons, perms...)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	entry := e.post(t, "561", e.item("1", "EA", nil))
	reversed := e.reverse(t, e.post(t, "561", e.item("1", "EA", nil)), `{"reason_code": "0020"}`, 200)
	id, read := uuid.MustParse(entry["id"].(string)), uuid.MustParse(reversed["id"].(string))
	_, tag := e.Must(200, "GET", docs+"/"+entry["id"].(string), "", "")
	for name, call := range map[string]func(ctx context.Context) error{
		"reverse naming a reason": func(ctx context.Context) error {
			_, err := h.ReverseMaterialDocument(ctx, gen.NewOptMaterialDocumentReversal(gen.MaterialDocumentReversal{ReasonCode: gen.NewOptString("0020")}),
				gen.ReverseMaterialDocumentParams{ID: id, IfMatch: tag})
			return err
		},
		"get a reversal naming one": func(ctx context.Context) error {
			_, err := h.GetMaterialDocument(ctx, gen.GetMaterialDocumentParams{ID: read})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
