package ui

// Internal orders (batch 121, lane intorders; ADR-0064, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// IntOrder, its names too: Order… are Purchasing's and Sales'. An order's
// page links to its settlement by IntOrderSettlePath and
// IntOrderSettlementsPath (lane settlements' pages).

// InternalOrdersPath is the internal orders' list, NewInternalOrderPath
// the form of a new one.
const (
	InternalOrdersPath   = "/internal-orders"
	NewInternalOrderPath = InternalOrdersPath + "/new"
)

// InternalOrderPath is an internal order's page.
func InternalOrderPath(id string) string { return InternalOrdersPath + "/" + id }
