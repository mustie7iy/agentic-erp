package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// hierComponents are the lane hierarchies's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func hierComponents() map[string]templ.Component {
	r := refusal()
	parts := map[string]templ.Component{
		"Hierarchies":                Hierarchies(signedIn(), hierList(true)),
		"hierarchies plain":          hierarchiesPage(hierList(false)),
		"hierarchies invalid":        hierarchiesPage(HierList{Invalid: true}),
		"hierarchies refused":        hierarchiesPage(HierList{Refusal: &r}),
		"HierDocument":               HierDocument(signedIn(), hierPage(true)),
		"hierarchy plain":            hierDocument(hierPage(false)),
		"hierarchy pending refused":  hierDocument(HierPage{Header: hierHead(), PendingRefused: true}),
		"HierNodeDocument":           HierNodeDocument(signedIn(), hierNodePage(true)),
		"hier node plain":            hierNodeDocument(hierNodePage(false)),
		"HierNewPage":                HierNewPage(signedIn(), HierNewForm{CSRF: "c", Key: "k", Values: map[string]string{FieldHierIsStandard: "true"}}),
		"hier new wrong":             hierNewPage(HierNewForm{Values: map[string]string{}, Errors: map[string]FormSaid{FieldHierCode: {Code: "x"}}, Refusal: &r}),
		"hier new barred":            hierNewPage(HierNewForm{Barred: true}),
		"hier form barred":           hierFormPage(HierForm{Verb: HierNodeAdd, Barred: true}),
		"CenterChanges":              CenterChanges(signedIn(), hierChangeList(true)),
		"center changes plain":       centerChangesPage(hierChangeList(false)),
		"center changes invalid":     centerChangesPage(HierChangeList{Invalid: true}),
		"center changes refused":     centerChangesPage(HierChangeList{Refusal: &r}),
		"CenterChangeDocument":       CenterChangeDocument(signedIn(), hierChangePage(true)),
		"center change plain":        centerChangeDocument(hierChangePage(false)),
		"center change rejected":     centerChangeDocument(HierChangePage{Change: hierChangeRow("rejected"), Decided: &day, DecidedBy: Name{Text: "Avery"}}),
		"center change applied":      centerChangeDocument(HierChangePage{Change: hierChangeRow("applied")}),
		"center change waiting":      centerChangeDocument(HierChangePage{Change: hierChangeRow("pending"), Request: "/approvals/1"}),
		"center change no subject":   centerChangeDocument(HierChangePage{Change: HierChangeRow{Kind: Label{Raw: "rekey"}, Status: Label{Raw: "x"}}}),
		"hier form place outside":    hierFormPage(hierForm(HierPlace, true)),
		"hier form place standard":   hierFormPage(hierForm(HierPlace, false)),
		"hier form remove refused":   hierFormPage(HierForm{Verb: HierNodeRemove, Header: hierHead(), NodeCode: "N1", Refusal: &r, Values: map[string]string{}}),
		"hier form unknown verb":     hierFormPage(HierForm{Verb: "split", Header: hierHead(), Values: map[string]string{}}),
		"hier asked none":            hierAskedFacts(nil),
		"hier standard alternative":  hierType(false),
		"hierarchies empty standard": hierarchiesPage(HierList{Standard: "false"}),
	}
	for _, verb := range []string{HierNodeAdd, HierNodeRename, HierNodeMove, HierNodeRemove} {
		parts["hier form "+verb] = hierFormPage(hierForm(verb, true))
	}
	return parts
}

// hierHead is a standard hierarchy of cost centers.
func hierHead() HierHeader {
	return HierHeader{Path: "/hierarchies/1", Code: "STANDARD", Name: "Standard", Kind: Label{Key: i18n.HierKindCost}, Standard: true}
}

// hierList is the hierarchies' list: a page with every filter, or none.
func hierList(full bool) HierList {
	l := HierList{Tabs: []StatusTab{{Label: i18n.HierKindAll, Path: HierarchiesPath, Current: true}}}
	if !full {
		return l
	}
	l.New, l.More, l.Code, l.Standard = true, "/hierarchies?page=p2", "STD", "true"
	l.Rows = []HierRow{{Path: "/hierarchies/1", Code: "STANDARD", Name: "Standard", Kind: Label{Key: i18n.HierKindCost}, Standard: true, Updated: day},
		{Path: "/hierarchies/2", Code: "ALT", Name: "Regions", Kind: Label{Raw: "segment"}, Updated: day}}
	return l
}

// hierTreeOf is a root with a node below holding two centers, one of
// them unknown to the person's lists, and a leaf below that.
func hierTreeOf() HierNode {
	leaf := HierNode{ID: "3", Path: "/hierarchies/1/nodes/3", Code: "LEAF", Name: "Leaf", Level: 3}
	admin := HierNode{ID: "2", Path: "/hierarchies/1/nodes/2", Code: "ADMIN", Name: "Administration", Level: 2, Children: []HierNode{leaf},
		Centers: []HierCenter{{Code: "1000", Name: "CC 1000", Company: "2000", Path: "/cost-centers/c1"}, {Code: "c2-id", Path: "/cost-centers/c2"}}}
	return HierNode{ID: "1", Path: "/hierarchies/1/nodes/1", Code: "STANDARD", Name: "Standard", Level: 1, Children: []HierNode{admin}}
}

// hierPage is a hierarchy's page with its waiting changes and place
// form, or its root alone.
func hierPage(full bool) HierPage {
	hp := HierPage{Header: hierHead(), Root: HierNode{Code: "STANDARD", Name: "Standard", Level: 1}, Changes: "/center-changes?hierarchy_id=1"}
	if full {
		hp.Root, hp.Place, hp.Done = hierTreeOf(), "/hierarchies/1/place", i18n.HierDoneCreated
		hp.Pending = []HierChangeRow{hierChangeRow("pending")}
	}
	return hp
}

// hierNodePage is a node's page with every form and a parent, or a
// root the person may not change.
func hierNodePage(full bool) HierNodePage {
	if !full {
		return HierNodePage{Header: hierHead(), Node: HierNode{Code: "STANDARD", Name: "Standard", Level: 1}}
	}
	return HierNodePage{Header: hierHead(), Node: hierTreeOf().Children[0], Parent: "/hierarchies/1/nodes/1", Add: "/a", Rename: "/r", Move: "/m",
		Remove: "/x", Place: "/p"}
}

// hierForm is a request form with every value typed and, when wrong,
// the summary of what is wrong.
func hierForm(verb string, wrong bool) HierForm {
	f := HierForm{Verb: verb, Action: "/hierarchies/1/place", CSRF: "c", ETag: `"4"`, Key: "k", Header: hierHead(), Back: "/hierarchies/1",
		Values:  map[string]string{FieldHierParent: "1", FieldHierCenter: "c1", FieldHierNode: HierOutside, FieldHierReason: "why"},
		Parents: []Option{{Value: "1", Text: "STANDARD Standard"}}, Nodes: []Option{{Value: "2", Text: "— ADMIN Administration"}},
		Centers: []Option{{Value: "c1", Text: "1000 CC 1000 · 2000"}}, Outside: wrong}
	if verb != HierPlace {
		f.NodeCode, f.NodeName, f.Back, f.Action = "ADMIN", "Administration", "/hierarchies/1/nodes/2", "/hierarchies/1/nodes/2/"+verb
	}
	if wrong {
		f.Errors = map[string]FormSaid{FieldHierReason: {Key: i18n.HierReasonNeeded}}
	}
	return f
}

// hierChangeRow is a change of a cost center placed in a hierarchy.
func hierChangeRow(status string) HierChangeRow {
	keys := map[string]i18n.Key{"pending": i18n.HierChangePending, "applied": i18n.HierChangeApplied, "rejected": i18n.HierChangeRejected}
	c := HierChangeRow{Path: "/center-changes/1", Kind: Label{Key: i18n.HierChangePlace}, Status: Label{Key: keys[status], Raw: status},
		Subjects: []HierSubject{{Kind: i18n.HierSubjectCost, Code: "1000", Path: "/cost-centers/c1"}, {Kind: i18n.HierSubjectHier, Code: "STANDARD",
			Path: "/hierarchies/1"}}, Reason: "Belongs with administration", By: Name{Text: "Avery Stone"}, Created: day}
	if status == "applied" {
		c.Applied = &day
	}
	return c
}

// hierChangeList is the changes' list of a hierarchy, or none.
func hierChangeList(full bool) HierChangeList {
	l := HierChangeList{Tabs: []StatusTab{{Label: i18n.HierChangePending, Path: CenterChangesPath, Current: true}}}
	if full {
		l.Filtered, l.Clear, l.More = true, CenterChangesPath, "/center-changes?page=p2"
		l.Rows = []HierChangeRow{hierChangeRow("pending"), hierChangeRow("applied")}
	}
	return l
}

// hierChangePage is a change just asked for, with every kind of value it
// asks for, or one asking for nothing.
func hierChangePage(full bool) HierChangePage {
	if !full {
		return HierChangePage{Change: hierChangeRow("pending")}
	}
	yes := true
	return HierChangePage{Change: hierChangeRow("pending"), Request: "/approvals/9", Requested: true, Asked: []HierAsked{
		{Field: Label{Key: i18n.HierAskedNode}, Text: "ADMIN Administration"}, {Field: Label{Key: i18n.HierAskedLockCost}, Yes: &yes},
		{Field: Label{Raw: "extra"}, None: true}, {Field: Label{Key: i18n.HierAskedPosition}, Text: "3"}}}
}

// TestHierRequestForm: a request posts the token, the hierarchy's ETag
// and its own key with what it asks for to the node's address; a removal
// asks for its reason alone and its button is a danger.
func TestHierRequestForm(t *testing.T) {
	for verb, want := range map[string]string{HierNodeAdd: "code name position reason", HierNodeRename: "name reason",
		HierNodeMove: "parent_id position reason", HierNodeRemove: "reason", HierPlace: "center_id node_id reason"} {
		t.Run(verb, func(t *testing.T) {
			f := hierForm(verb, false)
			form := find(parse(t, locale(t), hierFormPage(f)), "form")
			if got, _ := attr(form, "action"); got != f.Action {
				t.Errorf("action: got %q, want %q", got, f.Action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != "csrf_token if_match idempotency_key "+want {
				t.Errorf("fields: got %q, want the token, the ETag, the key and %s", got, want)
			}
			if values[FieldIfMatch] != `"4"` || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the hierarchy's ETag and the key", values)
			}
		})
	}
	html := markup(t, hierFormPage(hierForm(HierNodeRemove, false)))
	if !strings.Contains(html, "erp-btn--danger") {
		t.Error("the removal's button is no danger")
	}
}

// TestHierPaths: the lane's addresses are where the routes take them.
func TestHierPaths(t *testing.T) {
	for got, want := range map[string]string{
		HierarchyPlacePath("1"):                                    "/hierarchies/1/place",
		HierarchyPlaceFor("1", "2", ""):                            "/hierarchies/1/place?node_id=2",
		HierarchyNodeActPath("1", "2", HierNodeMove):               "/hierarchies/1/nodes/2/move",
		HierarchiesFor(url.Values{FieldHierKind: {"cost_center"}}): "/hierarchies?kind=cost_center",
		CenterChangesFor(url.Values{FieldHierarchy: {"1"}}):        "/center-changes?hierarchy_id=1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
