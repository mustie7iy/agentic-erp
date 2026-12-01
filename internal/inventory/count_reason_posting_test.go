package inventory_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// postReasons posts the document's differences at its version naming the
// reasons (item number, reason code) as it is posted, wanting status, and
// returns the answer.
func (e env) postReasons(t *testing.T, id string, status int, named ...[2]any) map[string]any {
	t.Helper()
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	items := make([]any, len(named))
	for i, n := range named {
		items[i] = map[string]any{"item_no": n[0], "reason_code": n[1]}
	}
	code, got, _ := e.Do("POST", counts+"/"+id+":postDifferences", mustJSON(t, map[string]any{"items": items}), tag)
	if code != status {
		t.Fatalf("post differences naming reasons: got %d %v, want %d", code, got, status)
	}
	return got
}

// reasonChanges are the audit records of the reasons named at the
// document's posting, as "item: former to reason" per item.
func (e env) reasonChanges(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	for _, a := range e.audits(t, id, "inventory.count_document.reason") {
		for _, it := range rows(t, a, "items") {
			former := "-"
			if it["former_reason_code"] != nil {
				former = fmt.Sprint(it["former_reason_code"])
			}
			out = append(out, fmt.Sprintf("%v %v: %s to %v", it["item_no"], it["material_number"], former, it["reason_code"]))
		}
	}
	return out
}

// TestCountReasonAtPosting (S2d4): the posting names a gain's reason its
// count named none for and replaces a loss's; each is kept with its
// item, shown on the read, carried onto the line of the 701 or 702 it
// posts and audited with the reason it replaced, by whom; an item it names
// no reason for keeps its count's. A posted document's reasons are not
// changed afterwards, and its material document is not reversed.
func TestCountReasonAtPosting(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	bolt, washer := mustMaterial(t, e), mustMaterial(t, e)
	id := e.count(t, e.bracket, bolt, washer)["id"].(string)
	e.enterReasons(t, id, 200, [3]string{"1", "7", "MISS"}, [3]string{"2", "0", ""}, [3]string{"3", "2", ""})
	posted := e.postReasons(t, id, 200, [2]any{1, "DMG"}, [2]any{3, "FOUND"})
	if posted["status"] != "posted" {
		t.Errorf("posted: got status %v, want posted", posted["status"])
	}
	if got, want := countReasonsOf(t, posted), "1 DMG Damaged []; 2 - []; 3 FOUND Found elsewhere []"; got != want {
		t.Errorf("posted reasons: got %s, want %s", got, want)
	}
	items := rows(t, posted, "items")
	for _, c := range []struct {
		name string
		item map[string]any
		want string
	}{{"the bracket's loss", items[0], "702: DMG Damaged"}, {"the washer's gain", items[2], "701: FOUND Found elsewhere"}} {
		doc, _ := e.Must(200, "GET", docs+"/"+c.item["material_document_id"].(string), "", "")
		if got := fmt.Sprintf("%v: %s", doc["movement_type"], reasons(t, doc)); got != c.want {
			t.Errorf("%s's material document: got %s, want %s", c.name, got, c.want)
		}
	}
	bracket, washerNo := items[0]["material_number"], items[2]["material_number"]
	want := fmt.Sprint([]string{fmt.Sprintf("1 %v: MISS to DMG", bracket), fmt.Sprintf("3 %v: - to FOUND", washerNo)})
	if got := fmt.Sprint(e.reasonChanges(t, id)); got != want {
		t.Errorf("the reasons' audit: got %s, want %s", got, want)
	}
	var actor uuid.UUID
	pgtest.Scan(t, `SELECT actor_id FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = 'inventory.count_document.reason'`,
		[]any{e.Tenant.ID, id}, &actor)
	if actor != e.Tenant.Human.ID {
		t.Errorf("who named them: got %s, want %s", actor, e.Tenant.Human.ID)
	}
	if got := e.postReasons(t, id, 409, [2]any{1, "MISS"}); got["code"] != "inventory.count_invalid_status" {
		t.Errorf("a posted document's reason changed: got %v, want inventory.count_invalid_status", got["code"])
	}
	// The count's document is not reversed, with a reason of its own or
	// without (S1c5's reversal reason meets S2d3's rule): a new count
	// corrects the stock.
	loss := items[0]["material_document_id"].(string)
	_, tag := e.Must(200, "GET", docs+"/"+loss, "", "")
	status, got, _ := e.Do("POST", docs+"/"+loss+":reverse", `{"reason_code": "DMG"}`, tag)
	if status != 409 {
		t.Errorf("the loss reversed naming a reason: got status %d, want 409", status)
	}
	if got["code"] != "inventory.reverse_count" {
		t.Errorf("the loss reversed naming a reason: got %v, want inventory.reverse_count", got["code"])
	}
}

// TestCountReasonAtPostingRefused (S2d4): a reason named for an item the
// document lacks, for an item twice, of the other movement type, not
// configured, or for an item counted as its book is refused naming its
// field, changing nothing; a request the contract refuses is 400. The
// count's own reason named again changes nothing and is not audited.
func TestCountReasonAtPostingRefused(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.count(t, e.bracket, mustMaterial(t, e))["id"].(string)
	e.enterReasons(t, id, 200, [3]string{"1", "7", "MISS"}, [3]string{"2", "0", ""})
	before, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	cases := []struct {
		name  string
		named [][2]any
		code  string
		field string
	}{
		{"an item the document lacks", [][2]any{{3, "DMG"}}, "inventory.unknown_item", "items[0].item_no"},
		{"an item twice", [][2]any{{1, "DMG"}, {1, "MISS"}}, "inventory.duplicate_item", "items[1].item_no"},
		{"a gain's reason on a loss", [][2]any{{1, "FOUND"}}, "inventory.unknown_movement_reason", "items[0].reason_code"},
		{"a reason not configured", [][2]any{{1, "NONE"}}, "inventory.unknown_movement_reason", "items[0].reason_code"},
		{"a reason on no difference", [][2]any{{1, "DMG"}, {2, "MISS"}}, "inventory.reason_without_difference", "items[1].reason_code"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.postReasons(t, id, 422, c.named...)
			if got["code"] != c.code {
				t.Errorf("code: got %v, want %s", got["code"], c.code)
			}
			if field(got) != c.field {
				t.Errorf("field: got %s, want %s", field(got), c.field)
			}
		})
	}
	t.Run("no item", func(t *testing.T) {
		_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
		if code, got, _ := e.Do("POST", counts+"/"+id+":postDifferences", `{"items": []}`, tag); code != 400 {
			t.Errorf("got %d %v, want 400", code, got)
		}
	})
	after, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	if got, want := fmt.Sprint(after["version"], " ", countReasonsOf(t, after)), fmt.Sprint(before["version"], " ", countReasonsOf(t, before)); got != want {
		t.Errorf("after the refusals: got %s, want %s", got, want)
	}
	if got := e.postReasons(t, id, 200, [2]any{1, "MISS"}); countReasonsOf(t, got) != "1 MISS Missing []; 2 - []" {
		t.Errorf("the count's reason named again: got %s, want 1 MISS Missing []; 2 - []", countReasonsOf(t, got))
	}
	if got := e.reasonChanges(t, id); len(got) != 0 {
		t.Errorf("the audit of no change: got %v, want none", got)
	}
}

// TestCountReasonAtPostingRequired (S2d4): a gain counted without the
// reason its type now requires is posted once the posting names it; above
// the tolerance the reason named waits with the document and the approval
// posts it.
func TestCountReasonAtPostingRequired(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	id := e.counted(t, []string{mustMaterial(t, e)}, "3")
	pending := e.counted(t, []string{mustMaterial(t, e)}, "50")
	e.requireGainReasons(t)
	const named = "1 FOUND Found elsewhere []"
	got := e.postReasons(t, id, 200, [2]any{1, "FOUND"})
	if got["status"] != "posted" {
		t.Errorf("a required reason named at posting: got status %v, want posted", got["status"])
	}
	if r := countReasonsOf(t, got); r != named {
		t.Errorf("a required reason named at posting: got %s, want %s", r, named)
	}
	got = e.postReasons(t, pending, 200, [2]any{1, "FOUND"})
	if got["status"] != "pending_approval" {
		t.Fatalf("above the tolerance: got status %v, want pending_approval", got["status"])
	}
	if r := countReasonsOf(t, got); r != named {
		t.Errorf("above the tolerance: got %s, want %s", r, named)
	}
	e.Approve(t, pending)
	after, _ := e.Must(200, "GET", counts+"/"+pending, "", "")
	doc, _ := e.Must(200, "GET", docs+"/"+rows(t, after, "items")[0]["material_document_id"].(string), "", "")
	if got := fmt.Sprintf("%v %v: %s", after["status"], doc["movement_type"], reasons(t, doc)); got != "posted 701: FOUND Found elsewhere" {
		t.Errorf("approved: got %s, want posted 701: FOUND Found elsewhere", got)
	}
}

// TestCountReasonAtPostingDatabaseFailures (S2d4): every database error of
// posting differences naming a reason is answered as an error.
func TestCountReasonAtPostingDatabaseFailures(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	h := endpoints(t)
	id := e.counted(t, []string{mustMaterial(t, e)}, "3")
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post naming a reason", func(ctx context.Context) error {
		_, err := h.PostPhysicalInventoryDifferences(ctx, gen.NewOptPhysicalInventoryDifferencePosting(gen.PhysicalInventoryDifferencePosting{
			Items: []gen.PhysicalInventoryDifferenceReasonInput{{ItemNo: 1, ReasonCode: "FOUND"}}}),
			gen.PostPhysicalInventoryDifferencesParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
}
