package ui

// Collections: the collection worklist, the dunning runs with their
// notices, confirmation and cancellation, and the dispute cases with their
// resolution and closing (batch 119, lane collections; ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// Collection.

// CollectionsPath is the collection worklist, DunningPath the dunning
// runs' list, DisputesPath the dispute cases'.
const (
	CollectionsPath = "/collections"
	DunningPath     = "/dunning"
	DisputesPath    = "/disputes"
)

// DunningRunPath is a dunning run's page.
func DunningRunPath(id string) string { return DunningPath + "/" + id }

// DisputePath is a dispute case's page: the customer invoice it disputes
// links to it.
func DisputePath(id string) string { return DisputesPath + "/" + id }
