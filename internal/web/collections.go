package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Collections: the collection worklist, the dunning runs with their
// notices, confirmation and cancellation, and the dispute cases with their
// resolution and closing (batch 119, lane collections; ADR-0052 §2,
// ADR-0065, ADR-0085). This file is the lane's: its routes, its inventory
// and the worklist; the dunning runs are in collections_dunning.go, the
// dispute cases in collections_disputes.go. Every amount is the API's: a
// notice's charges and interest as the run computed them, a case's
// amounts as it booked them; the workspace adds, nets and rounds nothing,
// applies no tax rule, and who may run, confirm, cancel, resolve and close
// is the API's to decide: the pages only hide what the person's
// permissions do not hold (advisory, ADR-0052 §7).

// The permissions the lane's screens hide by, each the x-permission of
// the operation it stands for. permCollectionStatements is
// receivables.invoice.read, a customer's account statement's, which the
// worklist's rows link to (the receivables lane declares its own).
const (
	permReadWorklist         = "collections.worklist.read"
	permReadDunning          = "collections.dunning.read"
	permRunDunning           = "collections.dunning.run"
	permReadDisputes         = "collections.dispute.read"
	permResolveDisputes      = "collections.dispute.resolve"
	permWriteDisputes        = "collections.dispute.write"
	permCollectionStatements = "receivables.invoice.read"
	collectionPageSize       = 25
)

// The values of the lane's open enumerations the catalog names, and the
// lists' tabs (every status first).
var (
	dunningStatuses = map[string]i18n.Key{"proposed": i18n.CollectionRunProposed, "confirmed": i18n.CollectionRunConfirmed,
		"cancelled": i18n.CollectionRunCancelled}
	dunningTabs     = []string{"", "proposed", "confirmed", "cancelled"}
	disputeStatuses = map[string]i18n.Key{"open": i18n.CollectionCaseOpen, "accepted": i18n.CollectionCaseAccepted,
		"rejected": i18n.CollectionCaseRejected}
	disputeTabs    = []string{"", "open", "accepted", "rejected"}
	resolutions    = map[string]i18n.Key{"credit_memo": i18n.CollectionCreditMemoResolution, "write_off": i18n.CollectionWriteOff}
	memoStatuses   = map[string]i18n.Key{"posted": i18n.CollectionMemoPosted, "reversed": i18n.CollectionMemoReversed}
	collectionDone = map[string]i18n.Key{"started": i18n.CollectionDoneStarted, "confirmed": i18n.CollectionDoneConfirmed,
		"cancelled": i18n.CollectionDoneCancelled, "resolved": i18n.CollectionDoneResolved, "closed": i18n.CollectionDoneClosed}
)

// collectionRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) collectionRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CollectionsPath, s.signedIn(s.collectionWorklist))
	route("GET "+ui.DunningPath, s.signedIn(s.dunningRuns))
	route("POST "+ui.DunningStartPath, s.signedIn(s.csrf(s.startDunningRun)))
	route("GET "+ui.DunningPath+"/{id}", s.signedIn(s.dunningRun))
	route("POST "+ui.DunningPath+"/{id}/"+ui.DunningConfirm, s.signedIn(s.csrf(s.dunningRunDecision(ui.DunningConfirm))))
	route("POST "+ui.DunningPath+"/{id}/"+ui.DunningCancel, s.signedIn(s.csrf(s.dunningRunDecision(ui.DunningCancel))))
	route("GET "+ui.DisputesPath, s.signedIn(s.disputeCases))
	route("GET "+ui.DisputesPath+"/{id}", s.signedIn(s.disputeCase))
	route("POST "+ui.DisputesPath+"/{id}/"+ui.DisputeResolve, s.signedIn(s.csrf(s.resolveDispute)))
	route("POST "+ui.DisputesPath+"/{id}/"+ui.DisputeClose, s.signedIn(s.csrf(s.closeDispute)))
}

// The reads of the lane's pages.
var (
	opDunningList = []Operation{opMe, opCompanies, opToday, {ID: "listDunningRuns", HiddenBy: permReadDunning}}
	opDunningRun  = []Operation{opMe, {ID: "getDunningRun", HiddenBy: permReadDunning}, {ID: "listDunningNotices", HiddenBy: permReadDunning}}
	opDispute     = []Operation{opMe, {ID: "getDisputeCase", HiddenBy: permReadDisputes}}
)

// collectionScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. Every write is
// a person's alone (x-agent: false).
var collectionScreens = map[string][]Operation{
	"GET /collections": {opMe, opCompanies, opToday, {ID: "getCollectionWorklist", HiddenBy: permReadWorklist}},
	"GET /dunning":     opDunningList,
	"POST /dunning/new": append([]Operation{{ID: "createDunningRun", HiddenBy: permRunDunning, HumanOnly: true}},
		opDunningList...),
	"GET /dunning/{id}": opDunningRun,
	"POST /dunning/{id}/confirm": append([]Operation{{ID: "confirmDunningRun", HiddenBy: permRunDunning, HumanOnly: true}},
		opDunningRun...),
	"POST /dunning/{id}/cancel": append([]Operation{{ID: "cancelDunningRun", HiddenBy: permRunDunning, HumanOnly: true}},
		opDunningRun...),
	"GET /disputes":      {opMe, opCompanies, {ID: "listDisputeCases", HiddenBy: permReadDisputes}},
	"GET /disputes/{id}": opDispute,
	"POST /disputes/{id}/resolve": append([]Operation{{ID: "resolveDisputeCase", HiddenBy: permResolveDisputes, HumanOnly: true}},
		opDispute...),
	"POST /disputes/{id}/close": append([]Operation{{ID: "closeDisputeCase", HiddenBy: permWriteDisputes, HumanOnly: true}},
		opDispute...),
}

// collectionTabs are a list's statuses, each keeping the other filters.
func collectionTabs(q url.Values, statuses []string, known map[string]i18n.Key, list func(url.Values) string) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(statuses))
	for _, st := range statuses {
		k := known[st]
		if st == "" {
			k = i18n.InvoicesStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: list(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// chosenCompany is the company a page is for: the one its address names,
// else the only one the person may see; "" when it must be chosen.
func chosenCompany(named string, companies map[uuid.UUID]string) string {
	if named != "" || len(companies) != 1 {
		return named
	}
	for id := range companies {
		named = id.String()
	}
	return named
}

// collectionWorklist is the collection worklist of a company on a key
// date: the company's date today unless the address names one.
func (s *Server) collectionWorklist(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	company := chosenCompany(q.Get(ui.FieldCompany), companies)
	v := ui.CollectionWorklist{Companies: companyOptions(companies, company), KeyDate: strings.TrimSpace(q.Get(ui.FieldKeyDate)),
		Collector: q.Get(ui.FieldCollector), Statements: m.may(permCollectionStatements)}
	if v.KeyDate == "" && company != "" {
		v.KeyDate = s.today(r.Context(), m, company)
	}
	status := s.readWorklist(w, r, p, m, q, company, &v)
	if status == 0 {
		return
	}
	s.render(w, r, status, ui.Collections(s.page(i18n.CollectionTitle, ui.CollectionsPath, p, m), v))
}

// readWorklist reads the page of the worklist the filters ask for
// (getCollectionWorklist) into v and is the page's status; 0 when the
// answer is already written.
func (s *Server) readWorklist(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, company string, v *ui.CollectionWorklist) int {
	id, valid := idParam(company)
	day, dateErr := dateParam(v.KeyDate)
	v.KeyDateError = dateErr
	switch {
	case !valid || (v.Collector != "" && v.Collector != ui.CollectorMine):
		v.Invalid = true
		return http.StatusBadRequest
	case dateErr != "":
		// The filters show the date's error; nothing is read.
		v.Choose = true
		return http.StatusUnprocessableEntity
	case !id.Set || !day.Set:
		v.Choose = true
		return http.StatusOK
	}
	params := gen.GetCollectionWorklistParams{LegalEntityID: id.Value, KeyDate: day.Value, PageSize: gen.NewOptInt32(collectionPageSize)}
	setString(&params.Collector, v.Collector)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.GetCollectionWorklist(r.Context(), params)
	list, ok := res.(*gen.CollectionWorklist)
	if !ok {
		prob, show := s.refusal(w, r, p, "getCollectionWorklist", res, err)
		if !show {
			return 0
		}
		v.Refusal = explainIn(i18n.CollectionProblems, i18n.CollectionRefusedTitle, prob, m)
		return int(prob.Status)
	}
	v.Totals = &ui.CollectionTotals{Company: list.CompanyCode, CompanyName: list.CompanyName, KeyDate: list.KeyDate, Customers: list.CustomerCount,
		Open: moneyOf(list.OpenAmount), Overdue: moneyOf(list.OverdueAmount), Disputed: moneyOf(list.DisputedAmount), DisputeCases: list.OpenDisputeCases,
		Promised: moneyOf(list.PromisedAmount), Resubmissions: list.ResubmissionCount, ResubmissionsOwed: moneyOf(list.ResubmissionOverdueAmount)}
	for _, c := range list.Items {
		v.Rows = append(v.Rows, worklistRow(c))
	}
	// The next page keeps the key date the page was read for, the
	// company's today included, so it continues the same worklist.
	v.More = nextList(ui.CollectionsFor, with(with(q, ui.FieldCompany, company), ui.FieldKeyDate, v.KeyDate), list.NextPageToken)
	return http.StatusOK
}

// worklistRow is one customer of the worklist as the API gives it: its
// disputed and promised amounts only where it has open cases or promises.
func worklistRow(c gen.CollectionWorklistCustomer) ui.CollectionCustomer {
	row := ui.CollectionCustomer{ID: c.CustomerID.String(), Number: c.CustomerNumber, Name: c.CustomerName, Overdue: moneyOf(c.OverdueAmount),
		Open: moneyOf(c.OpenAmount), OldestDue: c.OldestDueDate, Level: c.DunningLevel, LastDunned: optionalDay(c.LastDunningDate),
		DisputeCases: c.OpenDisputeCases, BrokenPromises: c.BrokenPromises, LastContact: instantOf(c.LastContactedAt),
		Outcome: c.LastContactOutcomeName.Or(c.LastContactOutcome.Or("")), Collector: c.CollectorName.Or(""), CollectorActive: c.CollectorActive.Or(true)}
	if c.OpenDisputeCases > 0 {
		row.Disputed = new(moneyOf(c.DisputedAmount))
	}
	if c.OpenPromises > 0 {
		row.Promised = new(moneyOf(c.PromisedAmount))
	}
	return row
}

// optionalDay is a day the API may leave out, nil without one.
func optionalDay(d gen.OptDate) *time.Time {
	if v, ok := d.Get(); ok {
		return &v
	}
	return nil
}
