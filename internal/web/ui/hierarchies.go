package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Hierarchies of cost and profit centers and the center changes waiting in
// Approvals (batch 121, lane hierarchies; ADR-0050, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Hier.
//
// The center changes' list is at the top level, not under /hierarchies:
// /hierarchies/changes/{id} beside /hierarchies/{id}/place would both
// match /hierarchies/changes/place, which the mux refuses (batch 120).

// HierarchiesPath is the hierarchies' list, CenterChangesPath the center
// changes' (pending first).
const (
	HierarchiesPath   = "/hierarchies"
	CenterChangesPath = "/center-changes"
	// NewHierarchyPath is the form of a new hierarchy.
	NewHierarchyPath = HierarchiesPath + "/new"
)

// The segments of a hierarchy's request forms: placing a center at a node
// (after the hierarchy's address), and a node's four requests (after the
// node's).
const (
	HierPlace      = "place"
	HierNodeAdd    = "add"
	HierNodeRename = "rename"
	HierNodeMove   = "move"
	HierNodeRemove = "remove"
)

// The lane's query and form fields: a list's kind and standard filters, a
// change list's hierarchy (its centers' are FieldCostCenter and
// FieldProfitCenter), and the request forms' fields by the API's names.
const (
	FieldHierKind       = "kind"
	FieldHierStandard   = "standard"
	FieldHierarchy      = "hierarchy_id"
	FieldHierCode       = "code"
	FieldHierName       = "name"
	FieldHierIsStandard = "is_standard"
	FieldHierReason     = "reason"
	FieldHierPosition   = "position"
	FieldHierParent     = "parent_id"
	FieldHierCenter     = "center_id"
	FieldHierNode       = "node_id"
)

// HierChangeAll is the changes' tab of every status (the list opens on
// the waiting ones); HierOutside the place form's node that takes a center
// out of an alternative hierarchy.
const (
	HierChangeAll = "all"
	HierOutside   = "none"
)

// HierarchyPath is a hierarchy's page with its tree.
func HierarchyPath(id string) string { return HierarchiesPath + "/" + id }

// HierarchyNodePath is a node's page in its hierarchy, with its centers.
func HierarchyNodePath(id, node string) string { return HierarchyPath(id) + "/nodes/" + node }

// CenterChangePath is a center change's page: what it changes and its
// approval request. The cost and profit centers' pages link to it.
func CenterChangePath(id string) string { return CenterChangesPath + "/" + id }

// HierarchiesFor is the hierarchies' list with the query, "" values left
// out.
func HierarchiesFor(q url.Values) string { return listPath(HierarchiesPath, q) }

// CenterChangesFor is the center changes' list with the query: a center's
// (FieldCostCenter, FieldProfitCenter) or a hierarchy's (FieldHierarchy)
// changes, by status.
func CenterChangesFor(q url.Values) string { return listPath(CenterChangesPath, q) }

// HierarchyPlacePath is the form that places a center in the hierarchy.
func HierarchyPlacePath(id string) string { return HierarchyPath(id) + "/" + HierPlace }

// HierarchyPlaceFor is the place form with the node and the center
// chosen ("" for none).
func HierarchyPlaceFor(id, node, center string) string {
	return listPath(HierarchyPlacePath(id), url.Values{FieldHierNode: {node}, FieldHierCenter: {center}})
}

// HierarchyNodeActPath is one of a node's request forms (HierNodeAdd,
// HierNodeRename, HierNodeMove, HierNodeRemove).
func HierarchyNodeActPath(id, node, verb string) string {
	return HierarchyNodePath(id, node) + "/" + verb
}

// HierHeader is a hierarchy as a page's header shows it: its code, name,
// kind and whether it is its kind's standard one, linked to its page.
type HierHeader struct {
	Path, Code, Name string
	Kind             Label
	Standard         bool
}

// HierCenter is a center placed at a node: its code, name and company
// (a cost center's), linked to its page. A center the person's lists do
// not hold has its id as its code and no name.
type HierCenter struct {
	Code, Name, Company, Path string
}

// HierNode is a node of a tree with its centers and the nodes below it.
type HierNode struct {
	ID, Path, Code, Name string
	Level                int32
	Centers              []HierCenter
	Children             []HierNode
}

// HierSubject is what a center change changes: a cost or a profit center
// or a hierarchy (its kind's word), by code, linked to its page.
type HierSubject struct {
	Kind       i18n.Key
	Code, Path string
}

// HierChangeRow is a center change as a list shows it: its kind and
// status, what it changes, why, who asked for it and when, and when it
// was applied.
type HierChangeRow struct {
	Path     string
	Kind     Label
	Status   Label
	Subjects []HierSubject
	Reason   string
	By       Name
	Created  time.Time
	Applied  *time.Time
}
