package ui

// Cost centers (batch 121, lane centers; ADR-0050, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Center. Every
// request but a change of the texts is a center change that waits in
// Approvals: the page links to it by CenterChangePath (lane hierarchies').

// CostCentersPath is the cost centers' list, NewCostCenterPath the form of
// a new one.
const (
	CostCentersPath   = "/cost-centers"
	NewCostCenterPath = CostCentersPath + "/new"
)

// CostCenterPath is a cost center's page.
func CostCenterPath(id string) string { return CostCentersPath + "/" + id }

// CostCenterEditPath is the form that changes a cost center's texts.
func CostCenterEditPath(id string) string { return CostCenterPath(id) + "/edit" }
