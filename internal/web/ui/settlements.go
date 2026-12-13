package ui

// Internal orders' settlement (batch 121, lane settlements; ADR-0064,
// ADR-0085): an order's settlements, the form that settles one order and
// the settlement runs, the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with Settle.
//
// The runs are at the top level, not under /internal-orders:
// /internal-orders/runs/{id} beside /internal-orders/{id}/settle would
// both match /internal-orders/runs/settle, which the mux refuses (batch
// 120).

// SettlementRunsPath is the settlement runs' list, NewSettlementRunPath
// the form that previews and starts one.
const (
	SettlementRunsPath   = "/settlement-runs"
	NewSettlementRunPath = SettlementRunsPath + "/new"
)

// SettlementRunPath is a settlement run's page with its orders.
func SettlementRunPath(id string) string { return SettlementRunsPath + "/" + id }

// IntOrderSettlePath is the form that settles an internal order for a
// period.
func IntOrderSettlePath(id string) string { return InternalOrderPath(id) + "/settle" }

// IntOrderSettlementsPath is an internal order's settlements.
func IntOrderSettlementsPath(id string) string { return InternalOrderPath(id) + "/settlements" }
