package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// hierData is what the hierarchies' tests find: the standard cost center
// hierarchy with its leaf, cost center CC100 placed at it, and the
// standard profit center hierarchy.
type hierData struct {
	cost, leaf, profit, cc string
}

// hierStack is the workspace in front of a configured tenant whose
// approver reads and requests center changes: company 2000's centers as
// fixture.Centers sets them up through the API, each in its kind's
// standard hierarchy.
func hierStack(t *testing.T) (*stack, *hierData) {
	t.Helper()
	d := &hierData{}
	s := newStack(t, stackOptions{permissions: fixture.JournalPermissions, seed: func(f fixture.Env) {
		c := f.Centers(t)
		d.cc = c.Cost.String()
		for kind, id := range map[string]*string{"cost_center": &d.cost, "profit_center": &d.profit} {
			page, _ := f.Must(200, "GET", "/v1/hierarchies?kind="+kind, "", "")
			*id = page["items"].([]any)[0].(map[string]any)["id"].(string)
		}
		tree, _ := f.Must(200, "GET", "/v1/hierarchies/"+d.cost, "", "")
		for _, n := range tree["nodes"].([]any) {
			if node := n.(map[string]any); node["code"] == "LEAF" {
				d.leaf = node["id"].(string)
			}
		}
	}})
	return s, d
}

// TestHierarchies: against the real API, the list finds both standard
// hierarchies; the cost centers' tree shows CC100 at its leaf; a node
// requested below the leaf waits for approval on its change's page and
// in the hierarchy's and the changes' lists; a new alternative
// hierarchy is created and CC100 requested at its root. Each route calls
// only the operations its inventory lists.
func TestHierarchies(t *testing.T) {
	t.Parallel()
	s, d := hierStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	get("GET /hierarchies", ui.HierarchiesPath, "STANDARD Standard Cost centers Standard", "STANDARD Standard Profit centers Standard", "New hierarchy")
	get("GET /hierarchies/{id}", ui.HierarchyPath(d.cost), "Hierarchy STANDARD", "LEAF Leaf · centers: 1", "CC100 Cost center hundred")
	get("GET /hierarchies/{id}/nodes/{node}", ui.HierarchyNodePath(d.cost, d.leaf), "Node LEAF", "CC100 Cost center hundred 2000")
	for _, verb := range []string{ui.HierNodeRename, ui.HierNodeMove, ui.HierNodeRemove} {
		get("GET /hierarchies/{id}/nodes/{node}/"+verb, ui.HierarchyNodeActPath(d.cost, d.leaf, verb), "The request")
	}

	add := ui.HierarchyNodeActPath(d.cost, d.leaf, ui.HierNodeAdd)
	form := get("GET /hierarchies/{id}/nodes/{node}/add", add, "Add a node").form(add)
	r := b.do(http.MethodPost, add, url.Values{"csrf_token": {field(form, "csrf_token")}, "if_match": {field(form, "if_match")},
		"idempotency_key": {field(form, "idempotency_key")}, "code": {"ops"}, "name": {"Operations"}, "reason": {"New team"}})
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=requested") {
		t.Fatalf("requested: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /hierarchies/{id}/nodes/{node}/add", rec.take())
	get("GET /center-changes/{id}", r.location(), "New node", "The change waits for a controller's approval", "Code OPS", "Hierarchy STANDARD",
		"Open the approval request")
	get("GET /hierarchies/{id}", ui.HierarchyPath(d.cost), "Waiting for approval", "New node")
	get("GET /center-changes", ui.CenterChangesFor(url.Values{ui.FieldHierarchy: {d.cost}}), "New node Hierarchy STANDARD Waiting for approval New team")

	newForm := get("GET /hierarchies/new", ui.NewHierarchyPath, "Create the hierarchy").form(ui.NewHierarchyPath)
	r = b.do(http.MethodPost, ui.NewHierarchyPath, url.Values{"csrf_token": {field(newForm, "csrf_token")},
		"idempotency_key": {field(newForm, "idempotency_key")}, "kind": {"cost_center"}, "code": {"alt"}, "name": {"Regions"}})
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=created") {
		t.Fatalf("created: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /hierarchies/new", rec.take())
	alt := strings.TrimSuffix(strings.TrimPrefix(r.location(), ui.HierarchiesPath+"/"), "?done=created")
	get("GET /hierarchies/{id}", r.location(), "Hierarchy ALT", "The hierarchy was created.", "Alternative")

	place := ui.HierarchyPlacePath(alt)
	pf := get("GET /hierarchies/{id}/place", place, "CC100 Cost center hundred · 2000", "Out of this hierarchy").form(place)
	var root string
	for _, o := range strings.Split(b.get(place).body, `<option value="`)[1:] {
		if v := strings.SplitN(o, `"`, 2)[0]; strings.Contains(o, "ALT Regions") {
			root = v
		}
	}
	rec.take()
	r = b.do(http.MethodPost, place, url.Values{"csrf_token": {field(pf, "csrf_token")}, "if_match": {field(pf, "if_match")},
		"idempotency_key": {field(pf, "idempotency_key")}, "center_id": {d.cc}, "node_id": {root}, "reason": {"Regional report"}})
	if r.status != http.StatusSeeOther {
		t.Fatalf("placed: got %d: %s", r.status, r.body)
	}
	inventoried(t, "POST /hierarchies/{id}/place", rec.take())
	get("GET /center-changes/{id}", r.location(), "Center placed", "Cost center CC100", fmt.Sprintf("Node %s", "ALT Regions"))
}
