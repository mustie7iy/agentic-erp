package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of controlling's master data forms (PO 2026-12-16,
// ADR-0052 As built 2026-12-16: the form ledger): a cost center's and a
// profit center's requests, segments, and the hierarchies with their
// nodes and places, each form filled in as its page draws it, sent wrong
// once and then right, its result read on the list, on the detail page
// and through the API. A request opens a center change that waits for a
// controller's approval (ADR-0050 §11): it is read back as the change
// the API holds, its reason on the center's and the changes' pages and
// what it asks for on the change's own page.

// centerChanges is what the API holds of the changes waiting at path (a
// listCenterChanges filtered to one center or hierarchy), each "kind
// reason payload", sorted and joined by commas: none before a request.
func centerChanges(t *testing.T, s stack, who pgtest.Actor, path string) string {
	t.Helper()
	return changesOfKind(t, s, who, path, "")
}

// changesOfKind is centerChanges of the kind alone ("": every kind).
func changesOfKind(t *testing.T, s stack, who pgtest.Actor, path, kind string) string {
	t.Helper()
	var out []string
	for _, c := range apiItems(t, s, who, path+"&status=pending") {
		if kind != "" && c["kind"] != kind {
			continue
		}
		if payload, ok := c["payload"].(map[string]any); ok && c["kind"] == "node_create" {
			delete(payload, "node_id") // the new node's, which the API chooses
		}
		if center, ok := c["cost_center_id"]; ok && c["kind"] == "place" {
			c["payload"] = fmt.Sprintf("center=%v %v", center, c["payload"])
		}
		out = append(out, fmt.Sprintf("%v %v %v", c["kind"], c["reason"], c["payload"]))
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// pendingChange is the page of the one change waiting at path (a
// listCenterChanges filtered to one center or hierarchy), or fails.
func pendingChange(t *testing.T, s stack, who pgtest.Actor, path string) string {
	t.Helper()
	items := apiItems(t, s, who, path+"&status=pending")
	if len(items) != 1 {
		t.Fatalf("GET %s: got %d changes pending, want 1", path, len(items))
	}
	return "/center-changes/" + fmt.Sprint(items[0]["id"])
}

// centerRequests is the stack of company 2000's three active cost
// centers with no change waiting (fixture.CostCenters: 1000 with profit
// center PC1, 2000 without one, 3000 locked for 2026's actual costs),
// signed in as the approver, a controller who requests changes.
type centerRequests struct {
	stack
	admin, sales, locked, profit string
}

func newCenterRequests(t *testing.T) centerRequests {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read")
	c := f.CostCenters(t, nil)
	return centerRequests{stack: stackFor(t, f.Tenant, f.Approver), admin: c.Admin.String(), sales: c.Sales.String(),
		locked: c.Locked.String(), profit: c.Profit.String()}
}

// TestRoundTripsOfCostCenterRequests: cost center 3000's new validity
// requested (refused first for an end that is no date), 1000's locks
// requested (refused first without a reason) and 2000 moved to profit
// center PC1 and category ADMIN (refused first for a category the
// configuration does not hold), each a change waiting for approval.
func TestRoundTripsOfCostCenterRequests(t *testing.T) {
	endToEnd(t)
	c := newCenterRequests(t)
	who := c.ten.Human
	v := visiting(t, c.stack)
	changesOf := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return centerChanges(t, c.stack, who, "/v1/center-changes?cost_center_id="+id)
		}
	}

	end := daysFromNow(400)
	locked := "/cost-centers/" + c.locked
	roundTrip(t, v, trip{route: "POST /cost-centers/{id}/redate", page: locked + "/redate", form: "center-request",
		wrong: map[string]string{"valid_to": "end of next year", "reason": "Office closes"}, field: "valid_to", right: map[string]string{"valid_to": end},
		read: changesOf(c.locked), want: "redate Office closes map[valid_from:2026-01-01 valid_to:" + end + "]",
		done: "Your request was sent for approval.", shown: []string{"Office closes"}, list: "/center-changes?cost_center_id=" + c.locked})
	shows(t, v.get(pendingChange(t, c.stack, who, "/v1/center-changes?cost_center_id="+c.locked)), end, "Office closes")

	from := daysFromNow(30)
	admin := "/cost-centers/" + c.admin
	roundTrip(t, v, trip{route: "POST /cost-centers/{id}/lock", page: admin + "/lock", form: "center-request",
		wrong: map[string]string{"valid_from": from, "lock_plan": "lock", "reason": ""}, field: "reason", right: map[string]string{"reason": "Plan frozen for the audit"},
		read: changesOf(c.admin), want: "lock Plan frozen for the audit map[lock_plan:true valid_from:" + from + "]",
		done: "Your request was sent for approval.", shown: []string{"Plan frozen for the audit"}, list: "/center-changes?cost_center_id=" + c.admin})
	shows(t, v.get(pendingChange(t, c.stack, who, "/v1/center-changes?cost_center_id="+c.admin)), from, "Plan frozen for the audit")

	moved := daysFromNow(60)
	sales := "/cost-centers/" + c.sales
	roundTrip(t, v, trip{route: "POST /cost-centers/{id}/move", page: sales + "/move", form: "center-request",
		wrong: map[string]string{"valid_from": moved, "profit_center_id": c.profit, "category": "LAB", "reason": "Sales joins PC1"}, field: "category",
		right: map[string]string{"category": "ADMIN"},
		read:  changesOf(c.sales), want: "move Sales joins PC1 map[category:ADMIN profit_center:map[id:" + c.profit + "] valid_from:" + moved + "]",
		done: "Your request was sent for approval.", shown: []string{"Sales joins PC1"}, list: "/center-changes?cost_center_id=" + c.sales})
	// The change's page names the move's profit center by its id alone
	// (as the API writes it, an object of its id).
	shows(t, v.get(pendingChange(t, c.stack, who, "/v1/center-changes?cost_center_id="+c.sales)), moved, "ADMIN", c.profit, "Sales joins PC1")
}

// profitRequests is the stack of company 2000's profit centers PC10 of
// segment SEG1 (fixture.Centers) and PC20, PC30 and PC40 of none, each
// active with no change waiting, and segment SEG2, signed in as the
// approver, a controller who requests changes.
type profitRequests struct {
	stack
	us, de, seg1, seg2, pc10, pc20, pc30, pc40 string
}

func newProfitRequests(t *testing.T) profitRequests {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read"}, fixture.JournalPermissions...)...)
	c := f.Centers(t)
	center := func(code string) string {
		t.Helper()
		pc, _ := f.Must(201, "POST", "/v1/profit-centers", fmt.Sprintf(`{"code": %q, "name": "Profit center %s", "responsible": "Jane Doe",
			"legal_entity_ids": [%q], "valid_from": "2026-01-01", "reason": "r"}`, code, code, f.DE), "")
		f.Approve(t, pc["pending_change_id"].(string))
		return pc["id"].(string)
	}
	seg2, _ := f.Must(201, "POST", "/v1/segments", `{"code": "SEG2", "name": "Segment two"}`, "")
	return profitRequests{us: f.US.String(), de: f.DE.String(), seg1: c.Segment.String(), seg2: seg2["id"].(string), pc10: c.Profit.String(),
		pc20: center("PC20"), pc30: center("PC30"), pc40: center("PC40"), stack: stackFor(t, f.Tenant, f.Approver)}
}

// TestRoundTripsOfProfitCenters: profit center PC50 requested (refused
// first for a first day that is no date), PC20's texts changed (refused first
// without a name) and its assignment to company 1000 requested (refused
// first without a reason), PC30's new validity (refused first for an end
// that is no date), PC40's lock (refused first without a reason) and
// PC10's move to segment SEG2 (refused first without a reason), each
// request a change waiting for approval.
func TestRoundTripsOfProfitCenters(t *testing.T) {
	endToEnd(t)
	s := newProfitRequests(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	pc50 := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/profit-centers?code=PC50", "code", "name", "responsible", "status")
	}
	roundTrip(t, v, trip{route: "POST /profit-centers/new", page: "/profit-centers/new", form: "profitctr-form",
		wrong: map[string]string{"code": "PC50", "name": "North region", "responsible": "Kim Lee", "valid_from": "1 March", "legal_entity_ids": s.de,
			"segment_id": s.seg1, "reason": "New northern region"}, field: "valid_from", right: map[string]string{"valid_from": "2026-03-01"},
		read: pc50, want: "code=PC50 name=North region responsible=Kim Lee status=pending", done: "The profit center was requested.",
		shown: []string{"PC50", "North region", "New northern region"}, list: "/profit-centers?status=pending", listed: []string{"PC50", "North region"}})

	changesOf := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return centerChanges(t, s.stack, who, "/v1/center-changes?profit_center_id="+id)
		}
	}
	pc20 := "/profit-centers/" + s.pc20
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, who, "/v1"+pc20, "name", "responsible")
	}
	roundTrip(t, v, trip{route: "POST /profit-centers/{id}/edit", page: pc20 + "/edit", form: "profitctr-request",
		wrong: map[string]string{"name": "", "responsible": "Ola Berg"}, field: "name", right: map[string]string{"name": "Eastern stores"},
		read: texts, want: "name=Eastern stores responsible=Ola Berg", done: "The texts were saved.",
		shown: []string{"Eastern stores", "Ola Berg"}, list: "/profit-centers?code=PC20", listed: []string{"Eastern stores"}})
	roundTrip(t, v, trip{route: "POST /profit-centers/{id}/assign", page: pc20 + "/assign", form: "profitctr-request",
		wrong: map[string]string{"legal_entity_ids": s.us, "reason": ""}, field: "reason", right: map[string]string{"reason": "Stores open in the US"},
		read: changesOf(s.pc20), want: "assign Stores open in the US map[legal_entity_ids:[" + s.us + "]]", done: "Your request waits for approval.",
		shown: []string{"Stores open in the US"}, list: "/center-changes?profit_center_id=" + s.pc20})
	shows(t, v.get(pendingChange(t, s.stack, who, "/v1/center-changes?profit_center_id="+s.pc20)), s.us, "Stores open in the US")

	end := daysFromNow(400)
	pc30 := "/profit-centers/" + s.pc30
	roundTrip(t, v, trip{route: "POST /profit-centers/{id}/redate", page: pc30 + "/redate", form: "profitctr-request",
		wrong: map[string]string{"valid_to": "next year", "reason": "Region merges"}, field: "valid_to", right: map[string]string{"valid_to": end},
		read: changesOf(s.pc30), want: "redate Region merges map[valid_from:2026-01-01 valid_to:" + end + "]", done: "Your request waits for approval.",
		shown: []string{"Region merges"}, list: "/center-changes?profit_center_id=" + s.pc30})
	shows(t, v.get(pendingChange(t, s.stack, who, "/v1/center-changes?profit_center_id="+s.pc30)), end, "Region merges")

	from := daysFromNow(30)
	pc40 := "/profit-centers/" + s.pc40
	roundTrip(t, v, trip{route: "POST /profit-centers/{id}/lock", page: pc40 + "/lock", form: "profitctr-request",
		wrong: map[string]string{"valid_from": from, "locked": "true", "reason": ""}, field: "reason", right: map[string]string{"reason": "Stores sold"},
		read: changesOf(s.pc40), want: "lock Stores sold map[locked:true valid_from:" + from + "]", done: "Your request waits for approval.",
		shown: []string{"Stores sold"}, list: "/center-changes?profit_center_id=" + s.pc40})
	shows(t, v.get(pendingChange(t, s.stack, who, "/v1/center-changes?profit_center_id="+s.pc40)), from, "Stores sold")

	pc10 := "/profit-centers/" + s.pc10
	roundTrip(t, v, trip{route: "POST /profit-centers/{id}/move", page: pc10 + "/move", form: "profitctr-request",
		wrong: map[string]string{"segment_id": s.seg2, "reason": ""}, field: "reason", right: map[string]string{"reason": "Wholesale now"},
		read: changesOf(s.pc10), want: "move Wholesale now map[segment:map[id:" + s.seg2 + "]]", done: "Your request waits for approval.",
		shown: []string{"Wholesale now"}, list: "/center-changes?profit_center_id=" + s.pc10})
	shows(t, v.get(pendingChange(t, s.stack, who, "/v1/center-changes?profit_center_id="+s.pc10)), s.seg2, "Wholesale now")
}

// TestRoundTripsOfSegments: segment SEG3 created (refused first for a
// code of the wrong shape) and SEG2's name changed (refused first
// without one).
func TestRoundTripsOfSegments(t *testing.T) {
	endToEnd(t)
	s := newProfitRequests(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	segments := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/segments", "code", "name")
	}
	roundTrip(t, v, trip{route: "POST /segments/new", page: "/segments/new", form: "segment-form",
		wrong: map[string]string{"code": "SEG 3", "name": "Retail east"}, field: "code", right: map[string]string{"code": "SEG3"},
		read: segments, want: "code=SEG1 name=Segment one,code=SEG2 name=Segment two,code=SEG3 name=Retail east", done: "The segment was created.",
		shown: []string{"SEG3", "Retail east"}, list: "/segments"})
	seg2 := "/segments/" + s.seg2
	roundTrip(t, v, trip{route: "POST /segments/{id}/edit", page: seg2 + "/edit", form: "segment-form",
		wrong: map[string]string{"name": ""}, field: "name", right: map[string]string{"name": "Wholesale, Europe"},
		read: segments, want: "code=SEG1 name=Segment one,code=SEG2 name=Wholesale, Europe,code=SEG3 name=Retail east", done: "The segment's texts were saved.",
		shown: []string{"SEG2", "Wholesale, Europe"}, list: "/segments"})
}

// hierRequests is the stack of company 2000's centers in their kinds'
// standard hierarchies (fixture.Centers: cost center CC100 at the cost
// centers' leaf LEAF), and six empty nodes below the cost centers'
// root, each added and approved through the API, signed in as the
// approver, a controller who requests changes.
type hierRequests struct {
	stack
	cost, cc100 string
	nodes       map[string]string // by code
}

func newHierRequests(t *testing.T) hierRequests {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read"}, fixture.JournalPermissions...)...)
	c := f.Centers(t)
	page, _ := f.Must(200, "GET", "/v1/hierarchies?kind=cost_center", "", "")
	h := hierRequests{cost: page["items"].([]any)[0].(map[string]any)["id"].(string), cc100: c.Cost.String(), nodes: map[string]string{}}
	for _, code := range []string{"NORTH", "SOUTH", "EAST", "WEST", "CENTRAL", "SPARE"} {
		tree, tag := f.Must(200, "GET", "/v1/hierarchies/"+h.cost, "", "")
		ch, _ := f.Must(200, "POST", fmt.Sprintf("/v1/hierarchies/%s/nodes/%v:add", h.cost, tree["root_node_id"]),
			fmt.Sprintf(`{"code": %q, "name": "Region %s", "reason": "r"}`, code, code), tag)
		f.Approve(t, ch["id"].(string))
		h.nodes[code] = ch["payload"].(map[string]any)["node_id"].(string)
	}
	h.stack = stackFor(t, f.Tenant, f.Approver)
	return h
}

// TestRoundTripsOfHierarchies: an alternative hierarchy of cost centers
// created (refused first for a code of the wrong shape), and on the
// standard one a node added below NORTH (refused first for a position
// that is no number), SOUTH renamed (refused first without a name), EAST
// moved below WEST (refused first for a position below nought), CENTRAL
// removed (refused first without a reason) and CC100 placed at SPARE
// (refused first without a node), each request a change waiting for
// approval.
func TestRoundTripsOfHierarchies(t *testing.T) {
	endToEnd(t)
	s := newHierRequests(t)
	who := s.ten.Human
	v := visiting(t, s.stack)
	hierarchies := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/hierarchies?kind=cost_center", "code", "name", "is_standard")
	}
	roundTrip(t, v, trip{route: "POST /hierarchies/new", page: "/hierarchies/new", form: "hier-new",
		wrong: map[string]string{"kind": "cost_center", "code": "REGIONS 2", "name": "Sales regions"}, field: "code", right: map[string]string{"code": "REGIONS"},
		read: hierarchies, want: "code=REGIONS name=Sales regions is_standard=false,code=STANDARD name=Standard is_standard=true",
		done: "The hierarchy was created.", shown: []string{"REGIONS", "Sales regions"}, list: "/hierarchies"})

	tree := "/hierarchies/" + s.cost
	changes := "/v1/center-changes?hierarchy_id=" + s.cost
	ofKind := func(kind string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return changesOfKind(t, s.stack, who, changes, kind)
		}
	}
	listed := "/center-changes?hierarchy_id=" + s.cost
	waits := "The change waits for a controller's approval."
	north := tree + "/nodes/" + s.nodes["NORTH"]
	roundTrip(t, v, trip{route: "POST /hierarchies/{id}/nodes/{node}/add", page: north + "/add", form: "hier-add",
		wrong: map[string]string{"code": "NORTH-1", "name": "North coast", "position": "first", "reason": "Coast office opens"}, field: "position",
		right: map[string]string{"position": "1"},
		read:  ofKind("node_create"), want: "node_create Coast office opens map[code:NORTH-1 name:North coast parent_id:" + s.nodes["NORTH"] + " position:1]",
		done: waits, shown: []string{"NORTH-1", "North coast", "Coast office opens"}, list: listed, listed: []string{"Coast office opens"}})
	south := tree + "/nodes/" + s.nodes["SOUTH"]
	roundTrip(t, v, trip{route: "POST /hierarchies/{id}/nodes/{node}/rename", page: south + "/rename", form: "hier-rename",
		wrong: map[string]string{"name": "", "reason": "Islands join the south"}, field: "name", right: map[string]string{"name": "South and islands"},
		read: ofKind("node_rename"), want: "node_rename Islands join the south map[name:South and islands node_id:" + s.nodes["SOUTH"] + "]",
		done: waits, shown: []string{"South and islands", "Islands join the south"}, list: listed, listed: []string{"Islands join the south"}})
	east := tree + "/nodes/" + s.nodes["EAST"]
	roundTrip(t, v, trip{route: "POST /hierarchies/{id}/nodes/{node}/move", page: east + "/move", form: "hier-move",
		wrong: map[string]string{"parent_id": s.nodes["WEST"], "position": "-1", "reason": "East reports to the west"}, field: "position",
		right: map[string]string{"position": "2"},
		read:  ofKind("node_move"), want: "node_move East reports to the west map[node_id:" + s.nodes["EAST"] + " parent_id:" + s.nodes["WEST"] + " position:2]",
		done: waits, shown: []string{"WEST", "East reports to the west"}, list: listed, listed: []string{"East reports to the west"}})
	central := tree + "/nodes/" + s.nodes["CENTRAL"]
	roundTrip(t, v, trip{route: "POST /hierarchies/{id}/nodes/{node}/remove", page: central + "/remove", form: "hier-remove",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Central region closed"},
		read: ofKind("node_remove"), want: "node_remove Central region closed map[node_id:" + s.nodes["CENTRAL"] + "]",
		done: waits, shown: []string{"CENTRAL", "Central region closed"}, list: listed, listed: []string{"Central region closed"}})
	roundTrip(t, v, trip{route: "POST /hierarchies/{id}/place", page: tree + "/place", form: "hier-place",
		wrong: map[string]string{"center_id": s.cc100, "node_id": "", "reason": "Office moves to spare"}, field: "node_id",
		right: map[string]string{"node_id": s.nodes["SPARE"]},
		read:  ofKind("place"), want: "place Office moves to spare center=" + s.cc100 + " map[node_id:" + s.nodes["SPARE"] + "]",
		done: waits, shown: []string{"CC100", "SPARE", "Office moves to spare"}, list: listed, listed: []string{"Office moves to spare"}})
}
