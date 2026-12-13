package ui

// Lease contracts and lease runs (batch 122, lane leases; ADR-0073,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Lease.

// LeasesPath is the lease contracts' list, LeaseRunsPath the lease runs'.
const (
	LeasesPath    = "/leases"
	LeaseRunsPath = "/lease-runs"
)

// LeasePath is a lease contract's page.
func LeasePath(id string) string { return LeasesPath + "/" + id }

// LeaseRunPath is a lease run's page.
func LeaseRunPath(id string) string { return LeaseRunsPath + "/" + id }
