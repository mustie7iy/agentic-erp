package ui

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
)

// HierarchyPath is a hierarchy's page with its tree.
func HierarchyPath(id string) string { return HierarchiesPath + "/" + id }

// HierarchyNodePath is a node's page in its hierarchy, with its centers.
func HierarchyNodePath(id, node string) string { return HierarchyPath(id) + "/nodes/" + node }

// CenterChangePath is a center change's page: what it changes and its
// approval request. The cost and profit centers' pages link to it.
func CenterChangePath(id string) string { return CenterChangesPath + "/" + id }
