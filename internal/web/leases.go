package web

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Lease contracts as lessee (list, page with payments and schedule, new,
// correction, activation), lease runs and the lease liability's split
// into current and non-current (batch 122, lane leases; ADR-0073,
// ADR-0085; SAP RE-FX contract, IFRS 16-light). Activating a contract and
// a run post to the ledger. This file is the lane's: its routes, its
// permissions, its inventory and what its pages share. The list is in
// leases_list.go, a contract's page and its activation in leases_doc.go,
// the forms in leases_form.go, the runs in leases_runs.go, the split in
// leases_split.go. routes.go and operations.go already call both and
// need no further change.
//
// Every write sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never posts twice; a
// correction and an activation send the contract's ETag as If-Match. A
// form the screen's own checks refuse keeps its key; one the API refuses
// is drawn with a fresh key, since the API replays its refusal under the
// key it was sent (keptOrNew). Every figure is the API's: the pages add
// up nothing, and the discount rate is sent as the decimal string typed.

// leaseRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) leaseRoutes(route func(string, http.HandlerFunc)) {
	lease := ui.LeasesPath + "/{id}"
	route("GET "+ui.LeasesPath, s.signedIn(s.leaseList))
	route("GET "+ui.NewLeasePath, s.signedIn(s.leaseNew))
	route("POST "+ui.NewLeasePath, s.signedIn(s.csrf(s.leaseCreate)))
	route("GET "+lease, s.signedIn(s.leaseDoc))
	route("GET "+lease+"/"+ui.LeaseEdit, s.signedIn(s.leaseEditForm))
	route("POST "+lease+"/"+ui.LeaseEdit, s.signedIn(s.csrf(s.leaseCorrect)))
	route("POST "+lease+"/"+ui.LeaseActivate, s.signedIn(s.csrf(s.leaseActivate)))
	route("GET "+ui.LeaseRunsPath, s.signedIn(s.leaseRunList))
	route("GET "+ui.NewLeaseRunPath, s.signedIn(s.leaseRunNew))
	route("POST "+ui.NewLeaseRunPath, s.signedIn(s.csrf(s.leaseRunCreate)))
	route("GET "+ui.LeaseRunsPath+"/{id}", s.signedIn(s.leaseRunDoc))
	route("GET "+ui.LeaseSplitPath, s.signedIn(s.leaseSplit))
	s.leaseModRoutes(route)
}

// The x-permissions of the lane: reading contracts, runs and the split;
// entering and correcting a contract; activating one; running a period.
// The forms are refused and the actions hidden without them (advisory,
// ADR-0052 §7; the API decides).
const (
	permLeaseRead     = "leases.contract.read"
	permLeaseWrite    = "leases.contract.write"
	permLeaseActivate = "leases.contract.activate"
	permLeaseRunPost  = "leases.run.post"
)

// leaseScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A contract's
// page reads the contract and its schedule (what an activation posts);
// a form's write looks the lessor up by number and the cost center by
// code, each in its pick list for a person who reads it (opPickList),
// which the list's filter and a run's form read too (the fiscal years
// and periods). Every write is a person's alone (x-agent: false).
var leaseScreens = func() map[string][]Operation {
	write := func(id, perm string) Operation { return Operation{ID: id, HiddenBy: perm, HumanOnly: true} }
	contract := Operation{ID: "getLeaseContract", HiddenBy: permLeaseRead}
	page := []Operation{opMe, contract, {ID: "getLeaseSchedule", HiddenBy: permLeaseRead}}
	partners := Operation{ID: "listBusinessPartners", Lookup: true}
	centers := Operation{ID: "listCostCenters", Lookup: true}
	lease := ui.LeasesPath + "/{id}/"
	return map[string][]Operation{
		"GET " + ui.LeasesPath:              {opMe, {ID: "listLeaseContracts", HiddenBy: permLeaseRead}, opCompanies, partners, opPickList},
		"GET " + ui.NewLeasePath:            {opMe, opCompanies, opToday},
		"POST " + ui.NewLeasePath:           {write("createLeaseContract", permLeaseWrite), opMe, opCompanies, partners, centers, opPickList},
		"GET " + ui.LeasesPath + "/{id}":    page,
		"POST " + lease + ui.LeaseActivate:  append([]Operation{write("activateLeaseContract", permLeaseActivate)}, page...),
		"GET " + lease + ui.LeaseEdit:       {opMe, contract},
		"POST " + lease + ui.LeaseEdit:      {write("updateLeaseContract", permLeaseWrite), opMe, contract, partners, centers, opPickList},
		"GET " + ui.LeaseRunsPath:           {opMe, {ID: "listLeaseRuns", HiddenBy: permLeaseRead}, opCompanies, opNames},
		"GET " + ui.NewLeaseRunPath:         {opMe, opCompanies, opToday, opPickList},
		"POST " + ui.NewLeaseRunPath:        {write("createLeaseRun", permLeaseRunPost), opMe, opCompanies, opPickList},
		"GET " + ui.LeaseRunsPath + "/{id}": {opMe, {ID: "getLeaseRun", HiddenBy: permLeaseRead}, opNames},
		"GET " + ui.LeaseSplitPath:          {opMe, opCompanies, opToday, opLedgers, {ID: "getLeaseLiabilitySplit", HiddenBy: permLeaseRead}},
	}
}()

// leasePageSize is how many contracts, runs, payments, schedule lines,
// postings or split lines a page shows.
const leasePageSize = 25

// The open enumerations the catalog names: a contract's statuses, its
// payments' frequencies and timings; the notices of what was just done.
var (
	leaseStatuses    = map[string]i18n.Key{"draft": i18n.LeaseStatusDraft, "active": i18n.LeaseStatusActive}
	leaseFrequencies = map[string]i18n.Key{"monthly": i18n.LeaseMonthly, "quarterly": i18n.LeaseQuarterly, "yearly": i18n.LeaseYearly}
	leaseTimings     = map[string]i18n.Key{"advance": i18n.LeaseAdvance, "arrears": i18n.LeaseArrears}
	leaseDone        = map[string]i18n.Key{"created": i18n.LeaseDoneCreated, "corrected": i18n.LeaseDoneCorrected, "modified": i18n.LeaseModDone,
		"activated": i18n.LeaseDoneActivated, "posted": i18n.LeaseDonePosted}
)

// leaseWindow is the page of n lines (a contract's payments or schedule,
// a run's postings, a split's contracts, which the API answers whole)
// that the address's first line asks for: the lines from start to end,
// and the addresses of the previous and next pages, "" at either end. A
// first line that is no number in range is the first page.
func leaseWindow(n int, q url.Values, page func(url.Values) string) (start, end int, prev, next string) {
	from, err := strconv.Atoi(q.Get(ui.FieldLeaseFrom))
	if err != nil || from < 1 || from > n {
		from = 1
	}
	start, end = from-1, min(from-1+leasePageSize, n)
	q = without(q, "done")
	if start > 0 {
		prev = page(with(q, ui.FieldLeaseFrom, strconv.Itoa(max(start-leasePageSize, 0)+1)))
	}
	if end < n {
		next = page(with(q, ui.FieldLeaseFrom, strconv.Itoa(end+1)))
	}
	return start, end, prev, next
}

// leaseEntryOf is a journal entry a lease posted, linked to its page for
// a person who may read entries.
func leaseEntryOf(m me, id uuid.UUID, year int32, number string) ui.LeaseEntry {
	e := ui.LeaseEntry{Number: number, Year: year}
	if m.may(permReadEntries) {
		e.Path = entryPath(id)
	}
	return e
}

// leaseID is the address's contract or run id; ok is false, the page
// not found written, when it is none.
func (s *Server) leaseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}
