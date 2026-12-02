package inventory_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
)

// recountDoc hands the document's items to a recount document at its
// version, wanting status, and returns the answer and its Location and
// ETag.
func (e env) recountDoc(t *testing.T, id string, status int, nos ...int) (map[string]any, http.Header) {
	t.Helper()
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	items := make([]any, len(nos))
	for i, no := range nos {
		items[i] = map[string]any{"item_no": no}
	}
	r := e.API.Do(apitest.Req{Method: "POST", Path: counts + "/" + id + ":createRecountDocument", Body: mustJSON(t, map[string]any{"items": items}),
		Tenant: e.Tenant.ID, As: e.Client.As, IfMatch: tag, Key: apitest.NewKey()})
	got := apitest.JSON(t, r)
	if r.Code != status {
		t.Fatalf("recount by a new document: got %d %v, want %d", r.Code, got, status)
	}
	return got, r.Header()
}

// links are a document's items as "no material: recount document number
// status", "-" for an item not handed over.
func links(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, d, "items") {
		link := "-"
		if n, ok := it["recount_document_number"]; ok {
			link = fmt.Sprintf("%v %v", n, it["recount_document_status"])
		}
		out = append(out, fmt.Sprintf("%v %v: %s", it["item_no"], it["material_number"], link))
	}
	return strings.Join(out, "; ")
}

// TestRecountByDocument (S2d5): counted items handed to a new count
// document linked to the first: the new one counts them from the same
// book, numbered from 1 in the first's order, the first naming it on
// each item handed over, each document naming the other; the posting
// block holds throughout; the first posts its other items only and the
// recount document the handed items' differences; both audited, each
// naming the other, and published as PhysicalInventoryRecountRequested.
func TestRecountByDocument(t *testing.T) {
	e := countSetup(t)
	bolt, washer := mustMaterial(t, e), mustMaterial(t, e)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket, bolt, washer}, "7", "2", "0")
	first := docNumber(t, e, id)
	got, header := e.recountDoc(t, id, 201, 3, 1)
	rid := got["id"].(string)
	b, w := e.number(t, bolt), e.number(t, washer)
	for _, c := range []struct{ name, got, want string }{
		{"location", header.Get("Location"), counts + "/" + rid},
		{"etag", header.Get("ETag"), `"1"`},
		{"status", fmt.Sprint(got["status"]), "counting"},
		{"recount of", fmt.Sprint(got["recount_of_id"], " ", got["recount_of_number"]), id + " " + first},
		{"items", countItems(t, got), fmt.Sprintf("1 %s 10 EA; 2 %s 0 EA", e.number(t, e.bracket), w)},
		{"its links", links(t, got), fmt.Sprintf("1 %s: -; 2 %s: -", e.number(t, e.bracket), w)},
	} {
		if c.got != c.want {
			t.Errorf("the recount document's %s: got %q, want %q", c.name, c.got, c.want)
		}
	}
	d, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	number := got["number"].(string)
	for _, c := range []struct{ name, got, want string }{
		{"links", links(t, d), fmt.Sprintf("1 %s: %s counting; 2 %s: -; 3 %s: %s counting", e.number(t, e.bracket), number, b, w, number)},
		{"status and version", fmt.Sprint(d["status"], " ", d["version"]), "counted 3"},
		{"counts kept", history(t, d), "1 #1 7 []; 2 #1 2 []; 3 #1 0 []"},
		{"recount of", fmt.Sprint(d["recount_of_id"]), "<nil>"},
	} {
		if c.got != c.want {
			t.Errorf("the first document's %s: got %q, want %q", c.name, c.got, c.want)
		}
	}
	e.blocked(t, number)
	for _, path := range []string{":recount", ":createRecountDocument"} {
		_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
		if code, p, _ := e.Do("POST", counts+"/"+id+path, `{"items": [{"item_no": 1}]}`, tag); code != 409 || p["code"] != "inventory.item_under_recount" {
			t.Errorf("%s of an item handed over: got %d %v, want 409 inventory.item_under_recount", path, code, p)
		}
	}
	posted := e.postDiffs(t, id, 200)
	if got, want := diffs(t, posted), "1 <nil> <nil> false; 2 2 2.00 true; 3 <nil> <nil> false"; got != want {
		t.Errorf("the first posted: got %s, want %s, the bolt's alone", got, want)
	}
	e.blocked(t, number)
	e.enter(t, rid, 200, [3]string{"1", "9", "EA"}, [3]string{"2", "0", "EA"})
	recounted := e.postDiffs(t, rid, 200)
	if got, want := diffs(t, recounted), "1 -1 -2.00 true; 2 0 0.00 false"; got != want {
		t.Errorf("the recount posted: got %s, want %s", got, want)
	}
	if got := e.stock(t, e.s1, ""); got != "9 EA" {
		t.Errorf("the bracket's stock: got %s, want 9 EA, the recount", got)
	}
	d, _ = e.Must(200, "GET", counts+"/"+id, "", "")
	if got, want := links(t, d), fmt.Sprintf("1 %s: %s posted; 2 %s: -; 3 %s: %s posted", e.number(t, e.bracket), number, b, w, number); got != want {
		t.Errorf("the first once the recount is posted: got %s, want %s", got, want)
	}
	e.recountDocRecords(t, id, rid, number)
}

// docNumber is a count document's number.
func docNumber(t *testing.T, e env, id string) string {
	t.Helper()
	d, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	return fmt.Sprint(d["number"])
}

// blocked wants the bracket's issue at S1 refused by the posting block,
// naming the recount document that holds it.
func (e env) blocked(t *testing.T, number string) {
	t.Helper()
	code, p, _ := e.Do("POST", docs, body(t, "201", e.item("1", "EA", map[string]any{"cost_center_id": e.c1})), "")
	if code != 409 || p["code"] != "inventory.posting_blocked" || !strings.Contains(fmt.Sprint(p["detail"]), number) {
		t.Errorf("an issue while the recount document is open: got %d %v, want 409 inventory.posting_blocked naming it", code, p)
	}
}

// recountDocRecords checks the audit records of a recount by a new
// document, each naming the other, and its PhysicalInventoryRecountRequested,
// conforming to the event contract.
func (e env) recountDocRecords(t *testing.T, id, rid, number string) {
	t.Helper()
	handed := e.audits(t, id, "inventory.count_document.recount_document")
	created := e.audits(t, rid, "inventory.count_document.create")
	if len(handed) != 1 || len(created) != 1 {
		t.Fatalf("audits: got %d handing over and %d created, want one each", len(handed), len(created))
	}
	var nos []string
	for _, it := range rows(t, handed[0], "recounted") {
		nos = append(nos, fmt.Sprint(it["item_no"]))
	}
	for _, c := range []struct{ name, got, want string }{
		{"the handing over's recount document", fmt.Sprint(handed[0]["recount_document_id"], " ", handed[0]["recount_document_number"]), rid + " " + number},
		{"the items handed over", strings.Join(nos, " "), "3 1"},
		{"the item's link", fmt.Sprint(rows(t, handed[0], "items")[0]["recount_document_number"]), number},
		{"the creation's first", fmt.Sprint(created[0]["recount_of"], " ", created[0]["recount_of_number"]), id + " " + docNumber(t, e, id)},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
	var got []string
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "inventory", Name: "physical_inventory_recount_requested"}) {
		if p["count_document_id"] == id {
			it := rows(t, p, "items")[1]
			got = append(got, fmt.Sprintf("%v %v %v item %v #%v %v", p["recount_document_id"], p["recount_document_number"], p["version"], it["item_no"],
				it["count_no"], it["counted_quantity"].(map[string]any)["value"]))
		}
	}
	if want := rid + " " + number + " 3 item 1 #1 7"; strings.Join(got, ", ") != want {
		t.Errorf("events: got %v, want %s", got, want)
	}
}

// TestRecountByDocumentRejected (S2d5): a recount document whose
// differences are rejected posts nothing, the first's item settled with
// nothing posted and its material free to be counted again; a first
// document whose every item was handed over posts nothing of its own.
func TestRecountByDocumentRejected(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket}, "1")
	got, _ := e.recountDoc(t, id, 201, 1)
	rid := got["id"].(string)
	if posted := e.postDiffs(t, id, 200); posted["status"] != "posted" || diffs(t, posted) != "1 <nil> <nil> false" {
		t.Errorf("the first, its item handed over: got %v %s, want posted with nothing", posted["status"], diffs(t, posted))
	}
	e.enter(t, rid, 200, [3]string{"1", "2", "EA"})
	if p := e.postDiffs(t, rid, 200); p["status"] != "pending_approval" {
		t.Fatalf("the recount's 16.00: got %v, want pending_approval", p["status"])
	}
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		return inventory.Approvals{Endpoints: endpoints(t)}.Rejected(ctx, uuid.MustParse(rid), uuid.Nil, "")
	}); err != nil {
		t.Fatal(err)
	}
	d, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	if got, want := links(t, d), fmt.Sprintf("1 %s: %s rejected", e.number(t, e.bracket), got["number"]); got != want {
		t.Errorf("the first once the recount is rejected: got %s, want %s", got, want)
	}
	if got := e.stock(t, e.s1, ""); got != "10 EA" {
		t.Errorf("the stock: got %s, want 10 EA, nothing posted", got)
	}
	e.count(t, e.bracket)
}

// TestRecountByDocumentChained (S2d5): a recount document's item is
// handed on to another recount document as any count document's.
func TestRecountByDocumentChained(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket}, "7")
	got, _ := e.recountDoc(t, id, 201, 1)
	e.enter(t, got["id"].(string), 200, [3]string{"1", "8", "EA"})
	again, _ := e.recountDoc(t, got["id"].(string), 201, 1)
	if again["recount_of_id"] != got["id"] || countItems(t, again) != "1 "+e.number(t, e.bracket)+" 10 EA" {
		t.Errorf("the second recount document: got %v %s, want a recount of the first recount from the book of 10", again["recount_of_id"],
			countItems(t, again))
	}
}

// TestRecountByDocumentRefused: what a recount by a new document is
// refused for; nothing changes on the first.
func TestRecountByDocumentRefused(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	counting := e.count(t, e.bracket, mustMaterial(t, e))["id"].(string)
	e.enter(t, counting, 200, [3]string{"1", "10", "EA"})
	pending := e.counted(t, []string{mustMaterial(t, e)}, "50")
	e.postDiffs(t, pending, 200)
	for _, c := range []struct {
		name   string
		doc    string
		nos    []int
		status int
		code   string
		field  any
	}{
		{"no such item", counting, []int{3}, 422, "inventory.unknown_item", "items[0].item_no"},
		{"an item twice", counting, []int{1, 1}, 422, "inventory.duplicate_item", "items[1].item_no"},
		{"an item not counted", counting, []int{2}, 409, "inventory.item_not_counted", nil},
		{"a document pending approval", pending, []int{1}, 409, "inventory.count_invalid_status", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := e.recountDoc(t, c.doc, c.status, c.nos...)
			if got["code"] != c.code || field(got) != c.field {
				t.Errorf("got %v, want %s at %v", got, c.code, c.field)
			}
		})
	}
	body := `{"items": [{"item_no": 1}]}`
	if status, _, _ := e.Do("POST", counts+"/"+counting+":createRecountDocument", body, `"9"`); status != 412 {
		t.Errorf("a stale version: got %d, want 412", status)
	}
	outsider := e.Reader(t, "Outsider", e.US)
	if status, _, _ := e.As(outsider).Do("POST", counts+"/"+counting+":createRecountDocument", body, `"2"`); status != 404 {
		t.Errorf("another company's document: got %d, want 404", status)
	}
	if d, _ := e.Must(200, "GET", counts+"/"+counting, "", ""); history(t, d) != "1 #1 10 []; 2 #1 - []" || d["version"] != float64(2) {
		t.Errorf("after the refusals: got version %v %s, want version 2 unchanged", d["version"], history(t, d))
	}
	page, _ := e.Must(200, "GET", counts+"?material_id="+e.bracket, "", "")
	if n := len(rows(t, page, "items")); n != 1 {
		t.Errorf("the bracket's count documents: got %d, want 1, no recount document", n)
	}
	e.recountDoc(t, counting, 201, 1)
	if got := e.enter(t, counting, 409, [3]string{"1", "9", "EA"}); got["code"] != "inventory.item_under_recount" {
		t.Errorf("a count entered on an item handed over: got %v, want inventory.item_under_recount", got)
	}
}

// TestRecountByDocumentAndIssueAtOnce (S2d5): a goods issue of the material
// while its item is handed to a recount document finds the location held
// whichever commits first: by the first's open item before, by the
// recount's after, never neither.
func TestRecountByDocumentAndIssueAtOnce(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket}, "9")
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	issue := body(t, "201", e.item("1", "EA", map[string]any{"cost_center_id": e.c1}))
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		statuses[0], _, _ = e.Do("POST", counts+"/"+id+":createRecountDocument", `{"items": [{"item_no": 1}]}`, tag)
	}()
	go func() {
		defer wg.Done()
		statuses[1], _, _ = e.Do("POST", docs, issue, "")
	}()
	wg.Wait()
	if got := fmt.Sprint(statuses, " ", e.stock(t, e.s1, "")); got != "[201 409] 10 EA" {
		t.Errorf("a recount document and an issue at once: got %s, want [201 409] 10 EA", got)
	}
}

// TestRecountByDocumentReasonRefused (S2d5): a reason named at posting for
// an item handed to a recount document is refused: that document posts it.
func TestRecountByDocumentReasonRefused(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	bolt := mustMaterial(t, e)
	id := e.count(t, e.bracket, bolt)["id"].(string)
	e.enterReasons(t, id, 200, [3]string{"1", "7", "MISS"}, [3]string{"2", "0", ""})
	e.recountDoc(t, id, 201, 1)
	if got := e.postReasons(t, id, 409, [2]any{1, "DMG"}); got["code"] != "inventory.item_under_recount" {
		t.Errorf("a reason for an item handed over: got %v, want inventory.item_under_recount", got)
	}
}

// TestRecountByDocumentAndPostAtOnce: a recount by a new document and the
// posting of the first at its version at once: the first's row lock
// orders them, so one is done and the other refused at the version it
// read.
func TestRecountByDocumentAndPostAtOnce(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket}, "9")
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, path := range []string{":createRecountDocument", ":postDifferences"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := ""
			if path == ":createRecountDocument" {
				body = `{"items": [{"item_no": 1}]}`
			}
			statuses[i], _, _ = e.Do("POST", counts+"/"+id+path, body, tag)
		}()
	}
	wg.Wait()
	d, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	switch got := fmt.Sprint(statuses, " ", d["status"], " ", e.stock(t, e.s1, "")); got {
	case "[201 412] counted 10 EA", "[412 200] posted 9 EA":
	default:
		t.Errorf("a recount document and a posting at once: got %s, want [201 412] counted 10 EA or [412 200] posted 9 EA", got)
	}
}

// TestRecountByDocumentDatabaseFailures: every database error of a recount
// by a new document is answered as an error, none outside a unit of work.
func TestRecountByDocumentDatabaseFailures(t *testing.T) {
	e := countSetup(t)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	id := uuid.MustParse(e.counted(t, []string{e.bracket}, "9"))
	_, tag := e.Must(200, "GET", counts+"/"+id.String(), "", "")
	call := func(ctx context.Context) error {
		_, err := h.CreatePhysicalInventoryRecountDocument(ctx, &gen.PhysicalInventoryRecount{Items: []gen.PhysicalInventoryRecountInput{{ItemNo: 1}}},
			gen.CreatePhysicalInventoryRecountDocumentParams{ID: id, IfMatch: tag})
		return err
	}
	if err := call(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "recount by a new document", call)
}

// TestRecountByDocumentCountsDue (S2d5): the counts due hold a material
// while its recount document is open, and an item a posted document
// handed to a recount document is not that document's count: the recount
// rejected, the material was never counted.
func TestRecountByDocumentCountsDue(t *testing.T) {
	e := cycleSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 30))
	id := e.counted(t, []string{e.bracket}, "2")
	got, _ := e.recountDoc(t, id, 201, 1)
	e.postDiffs(t, id, 200)
	if due := e.dueOn(t, 0, gen.ListCycleCountsDueParams{}); due != "" {
		t.Errorf("while the recount document is open: got %q, want none due", due)
	}
	e.enter(t, got["id"].(string), 200, [3]string{"1", "2", "EA"})
	e.postDiffs(t, got["id"].(string), 200)
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		return inventory.Approvals{Endpoints: endpoints(t)}.Rejected(ctx, uuid.MustParse(got["id"].(string)), uuid.Nil, "")
	}); err != nil {
		t.Fatal(err)
	}
	if due, want := e.dueOn(t, 0, gen.ListCycleCountsDueParams{}), "S1 "+e.number(t, e.bracket)+" A never now"; due != want {
		t.Errorf("the recount rejected: got %q, want %q", due, want)
	}
}
