package ui

// Profit centers and segments (batch 121, lane profitcenters; ADR-0050,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with ProfitCtr, its names too: ProfitCenter… are the journal's and
// the invoices' fields. Every request but a change of the texts is a
// center change that waits in Approvals (CenterChangePath).

// ProfitCentersPath is the profit centers' list, NewProfitCenterPath the
// form of a new one, SegmentsPath the segments' list.
const (
	ProfitCentersPath   = "/profit-centers"
	NewProfitCenterPath = ProfitCentersPath + "/new"
	SegmentsPath        = "/segments"
)

// ProfitCenterPath is a profit center's page.
func ProfitCenterPath(id string) string { return ProfitCentersPath + "/" + id }

// SegmentPath is a segment's page with its profit centers.
func SegmentPath(id string) string { return SegmentsPath + "/" + id }
