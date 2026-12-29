package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Allocation cycles (assessment and distribution), their runs and reversals,
// and statistical key figures with their postings (batch 121, lane
// allocations; ADR-0064 §5 and its As built T60j, T60k, T60s, T60t;
// ADR-0085). A run posts to the ledger. This file is the lane's: its
// permissions, operations, routes and inventory, and what its pages share;
// the cycles are in allocations_cycles.go, a new cycle's form in
// allocations_cycleform.go, a run's form in allocations_run.go, the runs in
// allocations_runs.go and the key figures in allocations_keyfigures.go and
// allocations_post.go. routes.go and operations.go already call the routes
// and the inventory.
//
// Every amount is the API's (Money, in the company's currency), shown as it
// wrote it: the workspace adds, rounds and compares none. A run and a
// reversal post: each is a danger form with the cycle's ETag as If-Match and
// an idempotency key the form carries, so a resubmitted form replays the
// first answer and never posts twice. A form the workspace's own checks
// refuse keeps its key; one the API refuses gets a fresh one, since the API
// answers a key it has seen with its first answer.

// The permissions the lane's screens hide by, each the x-permission of the
// operation it stands for; a run's and a reversal's amounts also need
// ledger.entry.read (permReadEntries), which the API checks.
const (
	permAllocRead     = "controlling.allocation.read"
	permAllocWrite    = "controlling.allocation.write"
	permAllocRun      = "controlling.allocation.run"
	permAllocKeyRead  = "controlling.key_figure.read"
	permAllocKeyWrite = "controlling.key_figure.write"
)

// allocPageSize is how many rows a list or a page's table shows at a time.
const allocPageSize = 25

// The lane's operations.
var (
	opAllocCycle       = Operation{ID: "getAllocationCycle", HiddenBy: permAllocRead}
	opAllocCycles      = Operation{ID: "listAllocationCycles", HiddenBy: permAllocRead}
	opAllocRuns        = Operation{ID: "listAllocationRuns", HiddenBy: permAllocRead}
	opAllocRun         = Operation{ID: "getAllocationRun", HiddenBy: permAllocRead}
	opAllocKey         = Operation{ID: "getStatisticalKeyFigure", HiddenBy: permAllocKeyRead}
	opAllocKeys        = Operation{ID: "listStatisticalKeyFigures", HiddenBy: permAllocKeyRead}
	opAllocCenters     = Operation{ID: "listCostCenters", HiddenBy: permReadCenters}
	opAllocCenterFind  = Operation{ID: "listCostCenters", Lookup: true}
	opAllocAccountFind = Operation{ID: "listAccounts", Lookup: true}

	opAllocCycleForm = []Operation{opMe, opCompanies, opAllocCenters, opAccounts, opAllocKeys, opPickList}
	opAllocRunForm   = []Operation{opMe, opAllocCycle, opToday, opPickList}
	opAllocRunPage   = []Operation{opMe, opAllocRun, opAllocCycle, opNames}
	opAllocKeyForm   = []Operation{opMe, opCompanies, opPickList}
	opAllocPostForm  = []Operation{opMe, opAllocKey, opAllocCenters, opToday, opPickList}
)

// allocationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) allocationRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.AllocationCyclesPath, s.signedIn(s.allocCycleList))
	route("GET "+ui.NewAllocationCyclePath, s.signedIn(s.allocCycleNew))
	route("POST "+ui.NewAllocationCyclePath, s.signedIn(s.csrf(s.allocCycleCreate)))
	route("GET "+ui.AllocationCyclesPath+"/{id}", s.signedIn(s.allocCycleDocument))
	route("GET "+ui.AllocationCyclesPath+"/{id}/"+ui.AllocCycleRun, s.signedIn(s.allocRunNew))
	route("POST "+ui.AllocationCyclesPath+"/{id}/"+ui.AllocCycleRun, s.signedIn(s.csrf(s.allocRunPost)))
	route("GET "+ui.AllocationRunsPath, s.signedIn(s.allocRunList))
	route("GET "+ui.AllocationRunsPath+"/{id}", s.signedIn(s.allocRunDocument))
	route("POST "+ui.AllocationRunsPath+"/{id}/"+ui.AllocRunReverse, s.signedIn(s.csrf(s.allocRunReverse)))
	route("GET "+ui.KeyFiguresPath, s.signedIn(s.allocKeyList))
	route("GET "+ui.NewKeyFigurePath, s.signedIn(s.allocKeyNew))
	route("POST "+ui.NewKeyFigurePath, s.signedIn(s.csrf(s.allocKeyCreate)))
	route("GET "+ui.KeyFiguresPath+"/{id}", s.signedIn(s.allocKeyDocument))
	route("GET "+ui.KeyFiguresPath+"/{id}/"+ui.AllocKeyPost, s.signedIn(s.allocPostNew))
	route("POST "+ui.KeyFiguresPath+"/{id}/"+ui.AllocKeyPost, s.signedIn(s.csrf(s.allocPostSend)))
}

// allocScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var allocScreens = map[string][]Operation{
	"GET /allocation-cycles":     {opMe, opAllocCycles, opCompanies, opAllocCenters},
	"GET /allocation-cycles/new": opAllocCycleForm,
	"POST /allocation-cycles/new": slices.Concat([]Operation{{ID: "createAllocationCycle", HiddenBy: permAllocWrite, HumanOnly: true}},
		opAllocCycleForm, []Operation{opAllocCenterFind, opAllocAccountFind}),
	"GET /allocation-cycles/{id}":     {opMe, opAllocCycle, opAllocRuns, opCompanies},
	"GET /allocation-cycles/{id}/run": opAllocRunForm,
	"POST /allocation-cycles/{id}/run": slices.Concat([]Operation{{ID: "runAllocationCycle", HiddenBy: permAllocRun, HumanOnly: true}},
		opAllocRunForm),
	"GET /allocation-runs":      {opMe, opAllocRuns, opCompanies, opPickList},
	"GET /allocation-runs/{id}": opAllocRunPage,
	"POST /allocation-runs/{id}/reverse": slices.Concat([]Operation{{ID: "reverseAllocationRun", HiddenBy: permAllocRun, HumanOnly: true}},
		opAllocRunPage),
	"GET /key-figures":     {opMe, opAllocKeys, opCompanies},
	"GET /key-figures/new": opAllocKeyForm,
	"POST /key-figures/new": slices.Concat([]Operation{{ID: "createStatisticalKeyFigure", HiddenBy: permAllocKeyWrite, HumanOnly: true}},
		opAllocKeyForm),
	"GET /key-figures/{id}":      {opMe, opAllocKey, {ID: "listStatisticalKeyFigureValues", HiddenBy: permAllocKeyRead}, opCompanies, opToday, opPickList},
	"GET /key-figures/{id}/post": opAllocPostForm,
	"POST /key-figures/{id}/post": slices.Concat([]Operation{{ID: "createStatisticalKeyFigurePosting", HiddenBy: permAllocKeyWrite, HumanOnly: true}},
		opAllocPostForm, []Operation{opAllocCenterFind}),
}

// The words for a cycle's kind and its share basis (open enumerations: a
// value not listed is shown as the API wrote it).
var (
	allocKinds = map[string]i18n.Key{"distribution": i18n.AllocKindDistribution, "assessment": i18n.AllocKindAssessment}
	allocBases = map[string]i18n.Key{"fixed_percentages": i18n.AllocBasisPercentages, "statistical_key_figure": i18n.AllocBasisKeyFigure,
		"fixed_amounts": i18n.AllocBasisAmounts, "actual_values": i18n.AllocBasisActuals}
)

// allocPeriod is a fiscal year and period as typed: each a whole number in
// the API's range, else what is wrong with it.
type allocPeriod struct {
	year, period       int32
	yearErr, periodErr i18n.Key
}

// allocPeriodOf reads a fiscal year (1900 to 2999) and period (1 to 16)
// typed in a form or a query.
func allocPeriodOf(year, period string) allocPeriod {
	var p allocPeriod
	p.year, p.yearErr = allocNumber(year, 1900, 2999, i18n.AllocYearNeeded, i18n.AllocYearInvalid)
	p.period, p.periodErr = allocNumber(period, 1, 16, i18n.AllocPeriodNeeded, i18n.AllocPeriodInvalid)
	return p
}

// allocNumber is a whole number typed between lo and hi; needed when
// nothing was typed, invalid when it is none or out of the range.
func allocNumber(typed string, lo, hi int64, needed, invalid i18n.Key) (int32, i18n.Key) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return 0, needed
	}
	n, err := strconv.ParseInt(typed, 10, 32)
	if err != nil || n < lo || n > hi {
		return 0, invalid
	}
	return int32(n), "" // #nosec G115 -- checked to lie within lo..hi above
}

// allocOptNumber is a list filter's year or period: unset when empty; ok is
// false when it is no number in the range.
func allocOptNumber(typed string, lo, hi int64) (gen.OptInt32, bool) {
	n, err := allocNumber(typed, lo, hi, "", i18n.AllocPeriodInvalid)
	switch {
	case strings.TrimSpace(typed) == "":
		return gen.OptInt32{}, true
	case err != "":
		return gen.OptInt32{}, false
	}
	return gen.NewOptInt32(n), true
}

// allocNamed is a company's name by its id, the id when it cannot be named.
func allocNamed(companies map[string]string, id string) string {
	if name, ok := companies[id]; ok {
		return name
	}
	return id
}

// allocCompanies are the companies the person may see by their ids as the
// address holds them, and as a list's choices.
func (s *Server) allocCompanies(r *http.Request, m me, chosen string) (map[string]string, []ui.Option) {
	read := s.companies(r.Context(), m)
	out := make(map[string]string, len(read))
	for id, name := range read {
		out[id.String()] = name
	}
	return out, companyOptions(read, chosen)
}

// allocFieldErrors places the API's field errors of a refusal on the
// form's fields: each field the API names that the form knows (fields maps
// the API's name to the form's) is said beside it in the code's words.
func allocFieldErrors(prob gen.Problem, fields map[string]string, errs map[string]ui.FormSaid) map[string]ui.FormSaid {
	why := ui.FormSaid{Key: i18n.AllocProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := fields[fe.Field]; ok {
			if errs == nil {
				errs = map[string]ui.FormSaid{}
			}
			errs[name] = why
		}
	}
	return errs
}
