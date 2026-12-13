package ui

// Allocation cycles, their runs and statistical key figures (batch 121,
// lane allocations; ADR-0064, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with Alloc.

// AllocationCyclesPath is the allocation cycles' list, AllocationRunsPath
// the runs', KeyFiguresPath the statistical key figures'.
const (
	AllocationCyclesPath = "/allocation-cycles"
	AllocationRunsPath   = "/allocation-runs"
	KeyFiguresPath       = "/key-figures"
)

// AllocationCyclePath is an allocation cycle's page with its runs.
func AllocationCyclePath(id string) string { return AllocationCyclesPath + "/" + id }

// AllocationRunPath is an allocation run's page.
func AllocationRunPath(id string) string { return AllocationRunsPath + "/" + id }

// KeyFigurePath is a statistical key figure's page with its values.
func KeyFigurePath(id string) string { return KeyFiguresPath + "/" + id }
