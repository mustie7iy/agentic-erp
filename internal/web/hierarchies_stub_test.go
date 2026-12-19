package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// hierPerms are every permission the hierarchies' pages hide by, with the
// companies' and the approvals'.
var hierPerms = []string{permReadCenters, permChangeCenters, permReadCompanies, permReadApprovals}

// hierIDs are a stubbed tenant's ids: the hierarchy, its root, a node
// below it and a leaf below that, two cost centers (one of them on no
// list), a profit center and a center change.
type hierIDs struct {
	me, hier, root, admin, leaf, cc, ghost, pc, change, request, company uuid.UUID
}

func newHierIDs() hierIDs {
	return hierIDs{me: uuid.New(), hier: uuid.New(), root: uuid.New(), admin: uuid.New(), leaf: uuid.New(), cc: uuid.New(), ghost: uuid.New(),
		pc: uuid.New(), change: uuid.New(), request: uuid.New(), company: uuid.New()}
}

// hierTreeJSON is the standard hierarchy of cost centers: its root, ADMIN
// below it holding cost center 1000 and one the lists do not hold, and
// LEAF below ADMIN.
func hierTreeJSON(id hierIDs, kind string) *gen.HierarchyTreeHeaders {
	return &gen.HierarchyTreeHeaders{ETag: gen.NewOptString(`"4"`), Response: gen.HierarchyTree{ID: id.hier, Version: 4, CreatedAt: stubDay, CreatedBy: id.me,
		UpdatedAt: stubDay, Kind: kind, Code: "STANDARD", Name: "Standard hierarchy", IsStandard: kind == "cost_center", RootNodeID: id.root,
		Nodes: []gen.HierarchyNode{{ID: id.root, Code: "STANDARD", Name: "Standard hierarchy", Level: 1, CenterIds: []uuid.UUID{}},
			{ID: id.admin, ParentID: gen.NewOptUUID(id.root), Code: "ADMIN", Name: "Administration", Position: 1, Level: 2, CenterIds: []uuid.UUID{id.cc, id.ghost}},
			{ID: id.leaf, ParentID: gen.NewOptUUID(id.admin), Code: "LEAF", Name: "Leaf", Position: 1, Level: 3, CenterIds: []uuid.UUID{id.pc}}}}}
}

// hierChangeJSON is a center change placing the cost center at ADMIN,
// asked for by the person, in the status.
func hierChangeJSON(id hierIDs, status string) *gen.CenterChange {
	return &gen.CenterChange{ID: id.change, Version: 2, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, UpdatedBy: gen.NewOptUUID(id.me),
		CostCenterID: gen.NewOptUUID(id.cc), HierarchyID: gen.NewOptUUID(id.hier), Kind: "place", Reason: "Belongs with administration",
		Status: status, WorkflowRequestID: gen.NewOptUUID(id.request), RequestedBy: id.me, Payload: gen.CenterChangePayload{
			"node_id": jx.Raw(fmt.Sprintf("%q", id.admin)), "position": jx.Raw("3"), "lock_actual_cost": jx.Raw("true"), "parent_id": jx.Raw("null"),
			"legal_entity_ids": jx.Raw(fmt.Sprintf(`[%q,"b"]`, id.company)), "note": jx.Raw(`"kept"`)}}
}

// hierProfitCenterJSON is the profit center PC1.
func hierProfitCenterJSON(id hierIDs) *gen.ProfitCenter {
	return &gen.ProfitCenter{ID: id.pc, Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, Code: "PC1", Name: "Region one",
		Responsible: "J", Status: "active", LegalEntityIds: []uuid.UUID{}}
}

// hierStubs are the API's answers to the hierarchies' pages.
func hierStubs(t *testing.T, id hierIDs) *stubbed {
	t.Helper()
	list := gen.HierarchyPage{Items: []gen.Hierarchy{{ID: id.hier, Version: 4, CreatedAt: stubDay, UpdatedAt: stubDay, Kind: "cost_center", Code: "STANDARD",
		Name: "Standard hierarchy", IsStandard: true, RootNodeID: id.root}, {ID: uuid.New(), Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay,
		Kind: "segment", Code: "ALT", Name: "Regions", RootNodeID: uuid.New()}}, NextPageToken: gen.NewOptString("h2")}
	ccs := gen.CostCenterPage{Items: []gen.CostCenter{{ID: id.cc, Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, LegalEntityID: id.company, Code: "1000",
		Name: "Admin office", Responsible: "J", Status: "active", Periods: []gen.CostCenterPeriod{}}, {ID: uuid.New(), Version: 1, CreatedAt: stubDay,
		UpdatedAt: stubDay, LegalEntityID: uuid.New(), Code: "9000", Name: "Waiting", Responsible: "J", Status: "pending", Periods: []gen.CostCenterPeriod{}}}}
	pcs := gen.ProfitCenterPage{Items: []gen.ProfitCenter{{ID: id.pc, Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, Code: "PC1", Name: "Region one",
		Responsible: "J", Status: "active", LegalEntityIds: []uuid.UUID{}}}}
	changes := gen.CenterChangePage{Items: []gen.CenterChange{*hierChangeJSON(id, "pending"), {ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: id.me,
		UpdatedAt: stubDay, ProfitCenterID: gen.NewOptUUID(uuid.New()), Kind: "rekey", Reason: "r", Status: "parked", RequestedBy: id.me,
		Payload: gen.CenterChangePayload{}}}, NextPageToken: gen.NewOptString("c2")}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, materialMeJSON(id.me, hierPerms...)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(id.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/hierarchies":     answerOf(t, &list),
		"GET /v1/hierarchies/":    answerOf(t, &hierTreeJSON(id, "cost_center").Response),
		"GET /v1/cost-centers":    answerOf(t, &ccs),
		"GET /v1/cost-centers/":   answerOf(t, &ccs.Items[0]),
		"GET /v1/profit-centers":  answerOf(t, &pcs),
		"GET /v1/profit-centers/": answerOf(t, hierProfitCenterJSON(id)),
		"GET /v1/center-changes":  answerOf(t, &changes),
		"GET /v1/center-changes/": answerOf(t, hierChangeJSON(id, "pending")),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery Stone","kind":"human"}]}`, id.me)),
		"POST /v1/hierarchies":    answerOf(t, &list.Items[0]),
		"POST /v1/hierarchies/":   answerOf(t, hierChangeJSON(id, "pending")),
	}}
}

// hierRefusals are the API's refusals the pages explain.
var (
	hierDenied      = answer(403, problemJSON(403, "identity.permission_missing"))
	hierMissing     = answer(404, problemJSON(404, "request.not_found"))
	hierUnavailable = answer(503, problemJSON(503, "platform.unavailable"))
)

// TestHierListStubbed: the list sends every filter to the API, shows the
// hierarchies with a kind it does not know as it is, offers the next
// page, the changes and the new hierarchy's form, and refuses a filter
// of no valid form before the API; a refusal is said in the table's
// place, and a reader is offered no new hierarchy.
func TestHierListStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	_, b, _ := stubStack(t, st)
	q := url.Values{ui.FieldHierKind: {"cost_center"}, ui.FieldHierCode: {" standard "}, ui.FieldHierStandard: {"true"}, ui.FieldPage: {"h1"}}
	l := b.get(ui.HierarchiesFor(q)).page(t)
	holds(t, "the list", l.mainText(), "Hierarchies", "STANDARD Standard hierarchy Cost centers Standard", "ALT Regions segment Alternative",
		"New hierarchy", "Center changes")
	sent := st.asked("is_standard")
	for k, want := range map[string]string{"kind": "cost_center", "code": "STANDARD", "is_standard": "true", "page_token": "h1", "order_by": "code"} {
		if got := sent.Get(k); got != want {
			t.Errorf("the list's query %s: got %q, want %q", k, got, want)
		}
	}
	links := linksOf(l)
	for _, want := range []string{ui.HierarchyPath(id.hier.String()), ui.NewHierarchyPath, ui.CenterChangesPath, ui.HierarchiesFor(with(q, ui.FieldPage, "h2"))} {
		if !links[want] {
			t.Errorf("link %q: not on the list", want)
		}
	}
	b.get(ui.HierarchiesFor(url.Values{ui.FieldHierStandard: {"false"}}))
	if got := st.asked("is_standard").Get("is_standard"); got != "false" {
		t.Errorf("alternative: got is_standard %q, want false", got)
	}
	for name, query := range map[string]string{"code": "code=no+good", "standard": "standard=maybe", "kind": "kind=" + strings.Repeat("k", 21)} {
		r := b.get(ui.HierarchiesPath + "?" + query)
		status(t, name, r, http.StatusBadRequest)
		holds(t, name, r.page(t).mainText(), "The hierarchies could not be read")
	}
	st.routes["GET /v1/hierarchies"] = answer(400, problemJSON(400, "request.invalid_page_token"))
	status(t, "refused", b.get(ui.HierarchiesPath), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
	st.routes["GET /v1/hierarchies"] = answer(200, `{"items":[]}`)
	reader := b.get(ui.HierarchiesPath).page(t).mainText()
	holds(t, "a reader", reader, "No hierarchy matches.")
	if strings.Contains(reader, "New hierarchy") {
		t.Error("a reader: the list offers a new hierarchy")
	}
}

// TestHierTreeStubbed: a hierarchy's page draws its tree with each node's
// centers by code, name and company (one the lists do not hold by its
// id), the changes waiting and the place form; a profit center
// hierarchy's centers link to their pages; a list that cannot be read
// leaves its part said or the centers by id; a reader is offered no form.
func TestHierTreeStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	s, b, _ := stubStack(t, st)
	path := ui.HierarchyPath(id.hier.String())
	p := b.get(path + "?done=created").page(t)
	holds(t, "the tree", p.mainText(), "Hierarchy STANDARD", "The hierarchy was created.", "Waiting for approval", "Center placed",
		"ADMIN Administration · centers: 2 · nodes below: 1", "1000 Admin office", "Company 2000", id.ghost.String(), "LEAF Leaf")
	if got := st.asked("hierarchy_id"); got.Get("status") != "pending" || got.Get("hierarchy_id") != id.hier.String() {
		t.Errorf("the waiting changes: got %v, want the hierarchy's pending ones", got)
	}
	links := linksOf(p)
	for _, want := range []string{ui.HierarchyPlacePath(id.hier.String()), ui.HierarchyNodePath(id.hier.String(), id.admin.String()),
		ui.CostCenterPath(id.cc.String()), ui.CenterChangePath(id.change.String()),
		ui.CenterChangesFor(url.Values{ui.FieldHierarchy: {id.hier.String()}})} {
		if !links[want] {
			t.Errorf("link %q: not on the tree", want)
		}
	}
	st.routes["GET /v1/center-changes"] = hierUnavailable
	st.routes["GET /v1/cost-centers"] = hierDenied
	p = b.get(path).page(t)
	holds(t, "parts refused", p.mainText(), "The changes waiting for approval could not be read", id.cc.String())
	holds(t, "logged", s.logs.String(), "listCenterChanges", "listCostCenters")
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &hierTreeJSON(id, "profit_center").Response)
	p = b.get(path).page(t)
	holds(t, "profit centers", p.mainText(), "PC1 Region one", "Profit centers", "Alternative")
	if !linksOf(p)[ui.ProfitCenterPath(id.pc.String())] {
		t.Error("profit centers: the center does not link to its page")
	}
	st.routes["GET /v1/profit-centers"] = hierUnavailable
	holds(t, "profit centers refused", b.get(path).page(t).mainText(), id.pc.String())
	bare := hierTreeJSON(id, "cost_center").Response
	bare.Nodes = []gen.HierarchyNode{}
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &bare)
	status(t, "no nodes", b.get(path), http.StatusOK)
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &hierTreeJSON(id, "segment").Response)
	holds(t, "a kind unknown", b.get(path).page(t).mainText(), "segment", id.cc.String())
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
	if linksOf(b.get(path).page(t))[ui.HierarchyPlacePath(id.hier.String())] {
		t.Error("a reader: the tree offers the place form")
	}
}

// TestHierNodeStubbed: a node's page shows the subtree below it, its
// centers, its parent and every request form; the root has no parent and
// is neither moved nor removed; a reader is offered no form.
func TestHierNodeStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	_, b, _ := stubStack(t, st)
	h, n := id.hier.String(), id.admin.String()
	tree := hierTreeJSON(id, "cost_center").Response
	sub := tree
	sub.Nodes = tree.Nodes[1:]
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &sub)
	p := b.get(ui.HierarchyNodePath(h, n)).page(t)
	holds(t, "the node", p.mainText(), "Node ADMIN", "Administration", "Level 2", "1000 Admin office 2000", "LEAF Leaf", "Open the parent node")
	links := linksOf(p)
	for _, want := range []string{ui.HierarchyNodePath(h, id.root.String()), ui.HierarchyNodeActPath(h, n, ui.HierNodeAdd),
		ui.HierarchyNodeActPath(h, n, ui.HierNodeRename), ui.HierarchyNodeActPath(h, n, ui.HierNodeMove), ui.HierarchyNodeActPath(h, n, ui.HierNodeRemove),
		ui.HierarchyPlaceFor(h, n, ""), ui.HierarchyPath(h)} {
		if !links[want] {
			t.Errorf("link %q: not on the node", want)
		}
	}
	root := tree
	root.Nodes = tree.Nodes[:1]
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &root)
	p = b.get(ui.HierarchyNodePath(h, id.root.String())).page(t)
	holds(t, "the root", p.mainText(), "No center is placed at this node.", "No node is below this one.")
	links = linksOf(p)
	if links[ui.HierarchyNodeActPath(h, id.root.String(), ui.HierNodeMove)] || links[ui.HierarchyNodeActPath(h, id.root.String(), ui.HierNodeRemove)] {
		t.Error("the root: its move or removal is offered")
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
	if linksOf(b.get(ui.HierarchyNodePath(h, id.root.String())).page(t))[ui.HierarchyNodeActPath(h, id.root.String(), ui.HierNodeAdd)] {
		t.Error("a reader: the node offers a request")
	}
	st.routes["GET /v1/hierarchies/"] = answer(200, fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","kind":"cost_center","code":"S","name":"S","is_standard":true,"root_node_id":%q,"nodes":[]}`, id.hier, id.me, id.root))
	status(t, "no node", b.get(ui.HierarchyNodePath(h, n)), http.StatusServiceUnavailable)
}

// TestHierReadsRefused: a hierarchy or a node not found is 404, refused
// its refusal on a page of its own, unavailable 503, and an address
// whose id is none not found.
func TestHierReadsRefused(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	h, n := id.hier.String(), id.admin.String()
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
	}{
		"tree missing":      {"GET /v1/hierarchies/", hierMissing, ui.HierarchyPath(h), http.StatusNotFound, ""},
		"tree denied":       {"GET /v1/hierarchies/", hierDenied, ui.HierarchyPath(h), http.StatusForbidden, "The hierarchy could not be read"},
		"tree unavailable":  {"GET /v1/hierarchies/", hierUnavailable, ui.HierarchyPath(h), http.StatusServiceUnavailable, ""},
		"node missing":      {"GET /v1/hierarchies/", hierMissing, ui.HierarchyNodePath(h, n), http.StatusNotFound, ""},
		"node denied":       {"GET /v1/hierarchies/", hierDenied, ui.HierarchyNodePath(h, n), http.StatusForbidden, "The hierarchy could not be read"},
		"form tree missing": {"GET /v1/hierarchies/", hierMissing, ui.HierarchyNodeActPath(h, n, ui.HierNodeAdd), http.StatusNotFound, ""},
		"tree: who am I":    {"GET /v1/me", hierUnavailable, ui.HierarchyPath(h), http.StatusServiceUnavailable, ""},
		"node: who am I":    {"GET /v1/me", hierUnavailable, ui.HierarchyNodePath(h, n), http.StatusServiceUnavailable, ""},
		"list: who am I":    {"GET /v1/me", hierUnavailable, ui.HierarchiesPath, http.StatusServiceUnavailable, ""},
		"list unavailable":  {"GET /v1/hierarchies", hierUnavailable, ui.HierarchiesPath, http.StatusServiceUnavailable, ""},
		"tree: no id":       {"", nil, ui.HierarchyPath("x"), http.StatusNotFound, ""},
		"node: no id":       {"", nil, ui.HierarchyNodePath(h, "x"), http.StatusNotFound, ""},
		"form: no id":       {"", nil, ui.HierarchyNodeActPath(h, "x", ui.HierNodeAdd), http.StatusNotFound, ""},
		"place: no id":      {"", nil, ui.HierarchyPlacePath("x"), http.StatusNotFound, ""},
		"form: no node":     {"", nil, ui.HierarchyNodeActPath(h, uuid.NewString(), ui.HierNodeRename), http.StatusNotFound, ""},
		"form: root moved":  {"", nil, ui.HierarchyNodeActPath(h, id.root.String(), ui.HierNodeMove), http.StatusNotFound, ""},
		"form: who am I":    {"GET /v1/me", hierUnavailable, ui.HierarchyNodeActPath(h, n, ui.HierNodeAdd), http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := hierStubs(t, id)
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}

// hierPost posts a form with the token, the ETag and a key.
func hierPost(b *browser, token, path string, v url.Values) response {
	form := url.Values{"csrf_token": {token}, "if_match": {`"4"`}, "idempotency_key": {uuid.NewString()}}
	for k, vs := range v {
		form[k] = vs
	}
	return b.do(http.MethodPost, path, form)
}

// hierSentTo records what a write was sent: its path, If-Match, key and
// body, and answers with the body given.
func hierSentTo(sent *string, status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // a test's own stub
		*sent = r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(b) + " " + r.URL.Path
		answer(status, body)(w, r)
	}
}

// TestHierNewStubbed: the new hierarchy's form, refused to a person who
// may not request center changes (GET and POST, nothing read); what is
// wrong said before the API; created, the hierarchy's page; the API's
// refusal said with what was typed kept.
func TestHierNewStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	_, b, token := stubStack(t, st)
	var sent string
	st.routes["POST /v1/hierarchies"] = hierSentTo(&sent, 201, fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","kind":"profit_center","code":"ALT","name":"Regions","is_standard":false,"root_node_id":%q}`, id.hier, id.me, id.root))
	f := b.get(ui.NewHierarchyPath + "?kind=profit_center").page(t)
	holds(t, "the form", f.mainText(), "New hierarchy", "Create the hierarchy")
	if form := f.form(ui.NewHierarchyPath); field(form, "idempotency_key") == "" {
		t.Error("the form: no idempotency key")
	}
	key := uuid.NewString()
	r := hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"segment"}, "code": {"no good"}, "name": {strings.Repeat("n", 101)},
		"idempotency_key": {key}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	holds(t, "wrong", r.page(t).mainText(), "Correct these fields", "Choose cost centers or profit centers.", "Up to 24 capitals", "At most 100 characters.")
	if got := field(r.page(t).form(ui.NewHierarchyPath), "idempotency_key"); got != key {
		t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	if sent != "" {
		t.Errorf("wrong: the API was sent %q", sent)
	}
	holds(t, "empty", hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"cost_center"}}).page(t).mainText(), "Type a code.", "Type a name.")
	r = hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"profit_center"}, "code": {"alt"}, "name": {" Regions "}})
	if r.status != http.StatusSeeOther || r.location() != ui.HierarchyPath(id.hier.String())+"?done=created" {
		t.Fatalf("created: got %d to %q", r.status, r.location())
	}
	holds(t, "created: sent", sent, `"kind":"profit_center"`, `"code":"ALT"`, `"name":"Regions"`, `"is_standard":false`)
	st.routes["POST /v1/hierarchies"] = answer(409, `{"type":"about:blank","title":"Conflict","status":409,"code":"ledger.standard_hierarchy_exists","errors":[{"field":"is_standard","code":"x","message":"m"}]}`)
	r = hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"cost_center"}, "code": {"STD2"}, "name": {"Second"}, "is_standard": {"true"},
		"idempotency_key": {key}})
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	if got := field(p.form(ui.NewHierarchyPath), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	holds(t, "refused", p.mainText(), "The hierarchy was not created", "There is already a standard hierarchy of this kind")
	if form := p.form(ui.NewHierarchyPath); field(form, "code") != "STD2" || field(form, "name") != "Second" {
		t.Errorf("refused: the form lost what was typed")
	}
	st.routes["POST /v1/hierarchies"] = hierUnavailable
	status(t, "unavailable", hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"cost_center"}, "code": {"X"}, "name": {"X"}}),
		http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, ui.NewHierarchyPath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
	st.routes["GET /v1/hierarchies"] = hierUnavailable
	for name, r := range map[string]response{"GET": b.get(ui.NewHierarchyPath), "POST": hierPost(b, token, ui.NewHierarchyPath, url.Values{"kind": {"cost_center"}})} {
		status(t, "barred "+name, r, http.StatusForbidden)
		holds(t, "barred "+name, r.page(t).mainText(), "You may not request center changes")
	}
	st.routes["GET /v1/me"] = hierUnavailable
	status(t, "who am I", b.get(ui.NewHierarchyPath), http.StatusServiceUnavailable)
}

// TestHierRequestsStubbed: each request form holds what the node has, the
// hierarchy's ETag and its own key; sent, the API gets what was typed at
// that ETag and the change's page follows; what is wrong is said before
// the API; refused, the form is drawn again saying why with what was
// typed kept; a person who may not request one is told so with 403.
func TestHierRequestsStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	h, n := id.hier.String(), id.admin.String()
	done := ui.CenterChangePath(id.change.String()) + "?done=requested"
	for verb, tc := range map[string]struct {
		path     string
		form     string // what the GET form holds
		fields   url.Values
		sentWant []string
		wrong    url.Values
		wrongMsg string
	}{
		ui.HierNodeAdd: {ui.HierarchyNodeActPath(h, n, ui.HierNodeAdd), "Add a node",
			url.Values{"code": {"ops"}, "name": {"Operations"}, "position": {"2"}, "reason": {"New team"}},
			[]string{`"code":"OPS"`, `"name":"Operations"`, `"position":2`, `"reason":"New team"`, "/nodes/" + n + ":add"},
			url.Values{"code": {""}, "name": {"x"}, "position": {"-1"}, "reason": {strings.Repeat("r", 2001)}}, "A whole number from 0 to 100,000"},
		ui.HierNodeRename: {ui.HierarchyNodeActPath(h, n, ui.HierNodeRename), "Administration",
			url.Values{"name": {"Admin and finance"}, "reason": {"Merged"}}, []string{`"name":"Admin and finance"`, ":rename"},
			url.Values{"name": {""}, "reason": {""}}, "Say why: the approver reads it."},
		ui.HierNodeMove: {ui.HierarchyNodeActPath(h, n, ui.HierNodeMove), "STANDARD Standard hierarchy",
			url.Values{"parent_id": {id.root.String()}, "reason": {"Up"}}, []string{`"parent_id":"` + id.root.String() + `"`, ":move"},
			url.Values{"parent_id": {id.leaf.String()}, "reason": {"Down"}, "position": {"x"}}, "Choose the node to move it below."},
		ui.HierNodeRemove: {ui.HierarchyNodeActPath(h, n, ui.HierNodeRemove), "Request the removal",
			url.Values{"reason": {"Unused"}}, []string{`"reason":"Unused"`, ":remove"}, url.Values{}, "Say why"},
		ui.HierPlace: {ui.HierarchyPlaceFor(h, n, id.cc.String()), "1000 Admin office · 2000",
			url.Values{"center_id": {id.cc.String()}, "node_id": {id.leaf.String()}, "reason": {"Belongs"}},
			[]string{`"center_id":"` + id.cc.String() + `"`, `"node_id":"` + id.leaf.String() + `"`, ":place"},
			url.Values{"center_id": {"x"}, "node_id": {ui.HierOutside}, "reason": {"r"}}, "Choose a center."},
	} {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			st := hierStubs(t, id)
			_, b, token := stubStack(t, st)
			var sent string
			st.routes["POST /v1/hierarchies/"] = hierSentTo(&sent, 200, mustJSON(t, hierChangeJSON(id, "pending")))
			f := b.get(tc.path).page(t)
			holds(t, "the form", f.mainText(), tc.form, "The tree changes once a controller approves it")
			action := strings.SplitN(tc.path, "?", 2)[0]
			form := f.form(action)
			if field(form, "if_match") != `"4"` || field(form, "idempotency_key") == "" {
				t.Fatalf("the form: got If-Match %q, want the tree's ETag and a key", field(form, "if_match"))
			}
			r := hierPost(b, token, action, tc.fields)
			if r.status != http.StatusSeeOther || r.location() != done {
				t.Fatalf("sent: got %d to %q: %s", r.status, r.location(), r.body)
			}
			holds(t, "sent", sent, append([]string{`"4" `}, tc.sentWant...)...)
			sent = ""
			key := uuid.NewString()
			wrong := url.Values{"idempotency_key": {key}}
			for k, vs := range tc.wrong {
				wrong[k] = vs
			}
			r = hierPost(b, token, action, wrong)
			status(t, "wrong", r, http.StatusUnprocessableEntity)
			holds(t, "wrong", r.page(t).mainText(), "Correct these fields", tc.wrongMsg)
			if got := field(r.page(t).form(action), "idempotency_key"); got != key {
				t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
			}
			if sent != "" {
				t.Errorf("wrong: the API was sent %q", sent)
			}
			st.routes["POST /v1/hierarchies/"] = answer(412, `{"type":"about:blank","title":"Precondition failed","status":412,"code":"request.version_mismatch","errors":[{"field":"reason","code":"x","message":"m"},{"field":"other","code":"y","message":"m"}]}`)
			r = hierPost(b, token, action, tc.fields)
			status(t, "refused", r, http.StatusPreconditionFailed)
			p := r.page(t)
			holds(t, "refused", p.mainText(), "The request was not sent", "The hierarchy changed since this page was read")
			holds(t, "refused: the reason kept", text(p.form(action)), tc.fields.Get("reason"))
			st.routes["POST /v1/hierarchies/"] = hierUnavailable
			status(t, "unavailable", hierPost(b, token, action, tc.fields), http.StatusServiceUnavailable)
			status(t, "not the form", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
				http.StatusBadRequest)
			st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
			for name, r := range map[string]response{"GET": b.get(tc.path), "POST": hierPost(b, token, action, tc.fields)} {
				status(t, "barred "+name, r, http.StatusForbidden)
				holds(t, "barred "+name, r.page(t).mainText(), "You may not request center changes")
			}
		})
	}
}

// TestHierPlaceOutside: an alternative hierarchy's place form offers the
// way out of it, which is sent as no node; a standard one's does not.
func TestHierPlaceOutside(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	_, b, token := stubStack(t, st)
	path := ui.HierarchyPlacePath(id.hier.String())
	if strings.Contains(b.get(path).page(t).mainText(), "Out of this hierarchy") {
		t.Error("standard: the way out is offered")
	}
	st.routes["GET /v1/hierarchies/"] = answerOf(t, &hierTreeJSON(id, "profit_center").Response)
	holds(t, "alternative", b.get(path).page(t).mainText(), "Out of this hierarchy", "PC1 Region one")
	var sent string
	st.routes["POST /v1/hierarchies/"] = hierSentTo(&sent, 200, mustJSON(t, hierChangeJSON(id, "pending")))
	r := hierPost(b, token, path, url.Values{"center_id": {id.pc.String()}, "node_id": {ui.HierOutside}, "reason": {"Out"}})
	status(t, "out", r, http.StatusSeeOther)
	holds(t, "out: sent", sent, `"node_id":null`)
}

// TestCenterChangesStubbed: the changes' list asks for the waiting ones,
// the latest first, unless another status is chosen, of the center or
// hierarchy the address names; each change with what it changes by code
// and who asked for it; a filter of no valid form is refused before the
// API; a list of codes that cannot be read leaves its subjects by id.
func TestCenterChangesStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	s, b, _ := stubStack(t, st)
	l := b.get(ui.CenterChangesPath).page(t)
	holds(t, "the list", l.mainText(), "Center changes", "Center placed Cost center 1000", "Hierarchy STANDARD Waiting for approval", "Avery Stone",
		"rekey Profit center", "parked")
	if got := st.asked("status"); got.Get("status") != "pending" || got.Get("order_by") != "created_at desc" {
		t.Errorf("the list: got %v, want the pending ones, the latest first", got)
	}
	links := linksOf(l)
	for _, want := range []string{ui.CenterChangePath(id.change.String()), ui.CostCenterPath(id.cc.String()), ui.HierarchyPath(id.hier.String()),
		ui.CenterChangesFor(url.Values{ui.FieldPage: {"c2"}})} {
		if !links[want] {
			t.Errorf("link %q: not on the list", want)
		}
	}
	q := url.Values{ui.FieldStatus: {ui.HierChangeAll}, ui.FieldCostCenter: {id.cc.String()}, ui.FieldProfitCenter: {id.pc.String()},
		ui.FieldHierarchy: {id.hier.String()}}
	holds(t, "filtered", b.get(ui.CenterChangesFor(q)).page(t).mainText(), "These are the changes of one center or hierarchy.")
	if got := st.asked("cost_center_id"); got.Has("status") || got.Get("profit_center_id") != id.pc.String() || got.Get("hierarchy_id") != id.hier.String() {
		t.Errorf("filtered: got %v, want every status of the center and hierarchy", got)
	}
	b.get(ui.CenterChangesFor(url.Values{ui.FieldStatus: {"applied"}}))
	if got := st.asked("status").Get("status"); got != "applied" {
		t.Errorf("applied: got status %q", got)
	}
	for name, query := range map[string]string{"center": "cost_center_id=x", "status": "status=" + strings.Repeat("s", 21)} {
		status(t, name, b.get(ui.CenterChangesPath+"?"+query), http.StatusBadRequest)
	}
	for _, route := range []string{"GET /v1/cost-centers", "GET /v1/profit-centers", "GET /v1/hierarchies"} {
		st.routes[route] = hierUnavailable
	}
	holds(t, "codes refused", b.get(ui.CenterChangesPath).page(t).mainText(), id.cc.String(), id.hier.String())
	holds(t, "logged", s.logs.String(), "listHierarchies")
	st.routes["GET /v1/center-changes"] = answer(200, `{"items":[]}`)
	holds(t, "none", b.get(ui.CenterChangesPath).page(t).mainText(), "No center change matches.")
	st.routes["GET /v1/center-changes"] = hierDenied
	r := b.get(ui.CenterChangesPath)
	status(t, "refused", r, http.StatusForbidden)
	st.routes["GET /v1/center-changes"] = hierUnavailable
	status(t, "unavailable", b.get(ui.CenterChangesPath), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = hierUnavailable
	status(t, "who am I", b.get(ui.CenterChangesPath), http.StatusServiceUnavailable)
}

// TestCenterChangeStubbed: a change's page says it was just asked for and
// waits for approval, links its request, its center and hierarchy by
// code, and shows what it asks for as the API wrote it, a node by its
// code and name; a decided change says who decided it; one that cannot
// be read is not found, refused or unavailable.
func TestCenterChangeStubbed(t *testing.T) {
	t.Parallel()
	id := newHierIDs()
	st := hierStubs(t, id)
	s, b, _ := stubStack(t, st)
	path := ui.CenterChangePath(id.change.String())
	p := b.get(path + "?done=requested").page(t)
	holds(t, "the change", p.mainText(), "Center change", "Requested The change waits for a controller's approval", "Cost center 1000",
		"Hierarchy STANDARD", "Node ADMIN Administration", "Locked for actual costs Yes", "Parent node None: out of the hierarchy", "Position 3",
		"Companies Acme GmbH, b", "note kept", "Belongs with administration", "Avery Stone")
	if !linksOf(p)[ui.ApprovalsPath+"/"+id.request.String()] {
		t.Error("the change: no link to its approval request")
	}
	holds(t, "waiting", b.get(path).page(t).mainText(), "A controller decides this change in Approvals.")
	segment := uuid.New()
	moved := hierChangeJSON(id, "pending")
	moved.Kind, moved.HierarchyID = "move", gen.OptUUID{}
	moved.Payload = gen.CenterChangePayload{"profit_center": jx.Raw(fmt.Sprintf(`{"id":%q}`, id.pc)), "segment": jx.Raw(`{"id":null}`)}
	st.routes["GET /v1/center-changes/"] = answerOf(t, moved)
	st.routes["GET /v1/segments/"] = answerOf(t, &gen.Segment{ID: segment, Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, Code: "SEG1",
		Name: "Segment one"})
	holds(t, "a move", b.get(path).page(t).mainText(), "Profit center PC1 Region one", "Segment None")
	moved.Payload = gen.CenterChangePayload{"segment": jx.Raw(fmt.Sprintf(`{"id":%q}`, segment)), "other": jx.Raw(`{"id":"x","more":1}`)}
	st.routes["GET /v1/center-changes/"] = answerOf(t, moved)
	holds(t, "a move to a segment", b.get(path).page(t).mainText(), "Segment SEG1 Segment one", `other {"id":"x","more":1}`)
	st.routes["GET /v1/segments/"], st.routes["GET /v1/profit-centers/"] = hierUnavailable, hierUnavailable
	holds(t, "a move unread", b.get(path).page(t).mainText(), "Segment "+segment.String())
	moved.Payload = gen.CenterChangePayload{"profit_center": jx.Raw(fmt.Sprintf(`{"id":%q}`, id.pc))}
	st.routes["GET /v1/center-changes/"] = answerOf(t, moved)
	holds(t, "a move's profit center unread", b.get(path).page(t).mainText(), "Profit center "+id.pc.String())
	holds(t, "logged", s.logs.String(), "getSegment")
	st.routes["GET /v1/profit-centers/"] = answerOf(t, hierProfitCenterJSON(id))
	rejected := hierChangeJSON(id, "rejected")
	rejected.CostCenterID, rejected.ProfitCenterID = gen.OptUUID{}, gen.NewOptUUID(id.pc)
	st.routes["GET /v1/center-changes/"] = answerOf(t, rejected)
	holds(t, "rejected", b.get(path).page(t).mainText(), "Rejected", "Profit center PC1")
	for _, route := range []string{"GET /v1/profit-centers/", "GET /v1/hierarchies/"} {
		st.routes[route] = hierUnavailable
	}
	holds(t, "subjects refused", b.get(path).page(t).mainText(), id.pc.String(), id.hier.String())
	st.routes["GET /v1/center-changes/"] = answerOf(t, hierChangeJSON(id, "applied"))
	st.routes["GET /v1/cost-centers/"] = hierUnavailable
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadCenters))
	p = b.get(path).page(t)
	holds(t, "applied", p.mainText(), id.cc.String())
	holds(t, "logged", s.logs.String(), "getCostCenter", "getProfitCenter", "getHierarchy")
	if linksOf(p)[ui.ApprovalsPath+"/"+id.request.String()] {
		t.Error("a person who may not read approvals: the request is linked")
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		status int
	}{"missing": {hierMissing, http.StatusNotFound}, "denied": {hierDenied, http.StatusForbidden}, "unavailable": {hierUnavailable, http.StatusServiceUnavailable}} {
		st.routes["GET /v1/center-changes/"] = tc.answer
		status(t, name, b.get(path), tc.status)
	}
	status(t, "no id", b.get(ui.CenterChangePath("x")), http.StatusNotFound)
	st.routes["GET /v1/me"] = hierUnavailable
	status(t, "who am I", b.get(path), http.StatusServiceUnavailable)
}
